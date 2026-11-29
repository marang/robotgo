import AppKit
import CoreGraphics

final class CapturePatternView: NSView {
    override var isFlipped: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        let width = bounds.width / 2
        let height = bounds.height / 2
        let colors: [NSColor] = [
            NSColor(srgbRed: 1, green: 0, blue: 0, alpha: 1),
            NSColor(srgbRed: 0, green: 1, blue: 0, alpha: 1),
            NSColor(srgbRed: 0, green: 0, blue: 1, alpha: 1),
            NSColor(srgbRed: 1, green: 1, blue: 0, alpha: 1),
        ]
        for (index, color) in colors.enumerated() {
            color.setFill()
            NSBezierPath(rect: NSRect(x: CGFloat(index % 2) * width,
                                      y: CGFloat(index / 2) * height,
                                      width: width, height: height)).fill()
        }
    }
}

struct CaptureRegion: Codable, Equatable {
    let x: Int
    let y: Int
    let width: Int
    let height: Int
    let scale: Double
}

enum VisibilityError: String, Error {
    case hidden, windowList, missingWindow, invalidBounds, outsideDisplay, foregroundBounds, occluded, screenCovered, dockOverlay, moved
}

// macOS 15 and 26 hosted Macs both register this full-display Dock surface.
// A diagnostic capture of it was fully transparent. Still require the owned
// window to be in front, using the normal visibility check with no exclusions.
let hostedDockOverlayLayer = 2006
let environment = ProcessInfo.processInfo.environment
let hostedFixture = environment["GITHUB_ACTIONS"] == "true" &&
    environment["RUNNER_ENVIRONMENT"] == "github-hosted" && environment["GITHUB_REPOSITORY"] == "marang/robotgo"

func isHostedDockOverlay(_ entry: [String: Any], bounds: CGRect, display: CGRect) -> Bool {
    guard hostedFixture, bounds == display,
          (entry[kCGWindowLayer as String] as? NSNumber)?.intValue == hostedDockOverlayLayer,
          let pid = (entry[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value,
          let owner = NSRunningApplication(processIdentifier: pid) else { return false }
    return owner.bundleIdentifier == "com.apple.dock" &&
        owner.bundleURL?.path == "/System/Library/CoreServices/Dock.app"
}

func visibleRegion(_ window: NSWindow) throws -> CaptureRegion {
    guard window.isVisible else { throw VisibilityError.hidden }
    guard let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements],
                                                   kCGNullWindowID) as? [[String: Any]] else {
        throw VisibilityError.windowList
    }
    guard let index = windows.firstIndex(where: {
              ($0[kCGWindowNumber as String] as? NSNumber)?.intValue == window.windowNumber &&
              ($0[kCGWindowOwnerPID as String] as? NSNumber)?.intValue == Int(ProcessInfo.processInfo.processIdentifier)
          }) else { throw VisibilityError.missingWindow }
    guard let raw = windows[index][kCGWindowBounds as String] as? [String: Any],
          let frame = CGRect(dictionaryRepresentation: raw as CFDictionary) else { throw VisibilityError.invalidBounds }
    let interior = frame.insetBy(dx: 16, dy: 16).integral
    guard interior.width == 224, interior.height == 160 else { throw VisibilityError.invalidBounds }
    let display = CGDisplayBounds(CGMainDisplayID())
    guard display.contains(interior) else { throw VisibilityError.outsideDisplay }
    var occluded = false
    var dockOverlay = false
    for entry in windows.prefix(index) {
        if (entry[kCGWindowAlpha as String] as? NSNumber)?.doubleValue == 0 { continue }
        guard let raw = entry[kCGWindowBounds as String] as? [String: Any],
              let bounds = CGRect(dictionaryRepresentation: raw as CFDictionary),
              bounds.minX.isFinite, bounds.minY.isFinite,
              bounds.maxX.isFinite, bounds.maxY.isFinite else { throw VisibilityError.foregroundBounds }
        if bounds.contains(display) {
            guard isHostedDockOverlay(entry, bounds: bounds, display: display) else {
                throw VisibilityError.screenCovered
            }
            dockOverlay = true
        } else {
            occluded = occluded || bounds.intersects(interior)
        }
    }
    if dockOverlay { throw occluded ? VisibilityError.screenCovered : VisibilityError.dockOverlay }
    if occluded { throw VisibilityError.occluded }
    return CaptureRegion(x: Int(interior.minX), y: Int(interior.minY),
                         width: Int(interior.width), height: Int(interior.height), scale: window.backingScaleFactor)
}

func reply(_ message: String) {
    FileHandle.standardOutput.write(Data((message + "\n").utf8))
}

let application = NSApplication.shared
application.setActivationPolicy(.accessory)
guard let mainScreen = NSScreen.screens.first else { exit(1) }
let size = CGSize(width: 256, height: 192)
let available = mainScreen.visibleFrame
let left = ceil(available.minX)
let right = floor(available.maxX - size.width)
let bottom = ceil(available.minY)
let top = floor(available.maxY - size.height)
guard left <= right, bottom <= top else { exit(1) }
let centerX = floor((left + right) / 2)
let centerY = floor((bottom + top) / 2)
let candidates = [
    CGPoint(x: centerX, y: centerY),
    CGPoint(x: left, y: centerY), CGPoint(x: right, y: centerY),
    CGPoint(x: centerX, y: bottom), CGPoint(x: centerX, y: top),
    CGPoint(x: left, y: bottom), CGPoint(x: right, y: bottom),
    CGPoint(x: left, y: top), CGPoint(x: right, y: top),
].reduce(into: [CGPoint]()) { points, point in
    if !points.contains(point) { points.append(point) }
}
let frame = CGRect(origin: candidates[0], size: size)
let window = NSWindow(contentRect: frame, styleMask: .borderless, backing: .buffered, defer: false)
window.isOpaque = true
window.hasShadow = false
window.ignoresMouseEvents = true
window.level = .screenSaver
window.collectionBehavior = [.canJoinAllSpaces, .stationary]
window.contentView = CapturePatternView(frame: CGRect(origin: .zero, size: frame.size))
window.orderFrontRegardless()
window.display()

let startup = DispatchTime.now()
let ordinaryDeadline = startup + .seconds(6)
// Leave time for the two capture checks within the Go fixture's 35-second deadline.
let coveredDeadline = startup + .seconds(22)
var screenCovered = false
var placedAboveDock = false
var stopping = false
var readyRegion: CaptureRegion? = nil

func stop() {
    stopping = true
    FileHandle.standardInput.readabilityHandler = nil
    window.orderOut(nil)
    application.terminate(nil)
}

func reportStartup(_ result: String, at now: DispatchTime) {
    let elapsed = (now.uptimeNanoseconds - startup.uptimeNanoseconds) / 1_000_000
    let display = CGMainDisplayID()
    let diagnostic = "capture fixture: outcome=\(result) elapsedMs=\(elapsed) " +
        "screenCoveredSeen=\(screenCovered) displayActive=\(CGDisplayIsActive(display) != 0) " +
        "displayAsleep=\(CGDisplayIsAsleep(display) != 0) placedAboveDock=\(placedAboveDock)\n"
    FileHandle.standardError.write(Data(diagnostic.utf8))
}

func announceWhenVisible(candidate: Int, previous: CaptureRegion?) {
    guard !stopping else { return }
    let sample = Result { try visibleRegion(window) }
    let now = DispatchTime.now()
    var reason: VisibilityError
    let clearRegion: CaptureRegion?
    switch sample {
    case .failure(let error):
        reason = (error as? VisibilityError) ?? .invalidBounds
        if reason == .dockOverlay {
            let level = hostedDockOverlayLayer + 1
            let display = CGMainDisplayID()
            if !placedAboveDock && now < coveredDeadline &&
                level < Int(CGShieldingWindowLevel()) &&
                CGDisplayIsActive(display) != 0 && CGDisplayIsAsleep(display) == 0 {
                window.level = NSWindow.Level(rawValue: level)
                window.orderFrontRegardless()
                placedAboveDock = true
            }
            reason = .screenCovered
        }
        clearRegion = nil
        screenCovered = screenCovered || reason == .screenCovered
    case .success(let region):
        reason = .moved
        clearRegion = region
    }

    let deadline = screenCovered ? coveredDeadline : ordinaryDeadline
    guard now < deadline else {
        reportStartup(reason.rawValue, at: now)
        reply("unsafe:" + reason.rawValue)
        stop()
        return
    }

    if let region = clearRegion, previous == region {
        guard let data = try? JSONEncoder().encode(region) else {
            reply("unsafe:invalidBounds")
            stop()
            return
        }
        readyRegion = region
        if screenCovered { reportStartup("visible", at: now) }
        reply(String(decoding: data, as: UTF8.self))
        return
    }

    let next: Int
    if reason == .occluded {
        // Reposition the synthetic window for partial obstructions only.
        next = (candidate + 1) % candidates.count
        window.setFrameOrigin(candidates[next])
        window.orderFrontRegardless()
    } else {
        next = candidate
        if reason == .hidden || reason == .missingWindow { window.orderFrontRegardless() }
    }
    let interval: DispatchTimeInterval = reason == .screenCovered ? .milliseconds(250) : .milliseconds(100)
    DispatchQueue.main.asyncAfter(deadline: min(now + interval, deadline)) {
        announceWhenVisible(candidate: next, previous: clearRegion)
    }
}

FileHandle.standardInput.readabilityHandler = { handle in
    let request = handle.availableData
    if request.isEmpty { handle.readabilityHandler = nil }
    DispatchQueue.main.async {
        guard !stopping else { return }
        if request.isEmpty {
            stop()
            return
        }
        do {
            guard request == Data("check\n".utf8), let region = readyRegion,
                  try visibleRegion(window) == region else { throw VisibilityError.moved }
            reply("ready")
        } catch {
            let reason = (error as? VisibilityError) ?? .invalidBounds
            reply("unsafe:" + (reason == .dockOverlay ? VisibilityError.screenCovered : reason).rawValue)
        }
    }
}

DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(100)) {
    announceWhenVisible(candidate: 0, previous: nil)
}
application.run()
