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
    case hidden, windowList, missingWindow, invalidBounds, outsideDisplay, foregroundBounds, occluded, screenCovered, moved
}

struct DisplayCover {
    let owner: String
    let layer: String
    let opacity: String
    let frame: String
    let windowID: UInt32?
    let region: CGRect

    init(entry: [String: Any], bounds: CGRect, display: CGRect, region: CGRect) {
        let pid = (entry[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value
        let bundle = pid.flatMap { NSRunningApplication(processIdentifier: $0)?.bundleIdentifier }
        let name = entry[kCGWindowOwnerName as String] as? String
        if pid == ProcessInfo.processInfo.processIdentifier {
            owner = "fixture"
        } else {
            // Report fixed system labels only. The raw name and PID stay in memory.
            switch (bundle, name) {
            case ("com.apple.loginwindow", _), (_, "loginwindow"): owner = "loginwindow"
            case ("com.apple.ScreenSaver.Engine", _), ("com.apple.screensaver.agent", _),
                 (_, "ScreenSaverEngine"): owner = "screensaver"
            case ("com.apple.dock", _), (_, "Dock"): owner = "dock"
            case ("com.apple.WindowManager", _), (_, "WindowManager"): owner = "window-manager"
            case ("com.apple.controlcenter", _), (_, "Control Center"): owner = "control-center"
            case (_, "Window Server"), (_, "WindowServer"): owner = "window-server"
            default: owner = "unknown"
            }
        }
        layer = (entry[kCGWindowLayer as String] as? NSNumber).map { String($0.intValue) } ?? "missing"
        if let alpha = (entry[kCGWindowAlpha as String] as? NSNumber)?.doubleValue,
           alpha.isFinite, alpha >= 0, alpha <= 1 {
            opacity = alpha == 1 ? "full-alpha" : "partial-alpha"
        } else {
            opacity = "unknown"
        }
        frame = bounds == display ? "display" : "larger"
        windowID = (entry[kCGWindowNumber as String] as? NSNumber)?.uint32Value
        self.region = region
    }
}

var lastDisplayCover: DisplayCover? = nil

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
    for entry in windows.prefix(index) {
        if (entry[kCGWindowAlpha as String] as? NSNumber)?.doubleValue == 0 { continue }
        guard let raw = entry[kCGWindowBounds as String] as? [String: Any],
              let bounds = CGRect(dictionaryRepresentation: raw as CFDictionary),
              bounds.minX.isFinite, bounds.minY.isFinite,
              bounds.maxX.isFinite, bounds.maxY.isFinite else { throw VisibilityError.foregroundBounds }
        if bounds.contains(display) {
            lastDisplayCover = DisplayCover(entry: entry, bounds: bounds, display: display, region: interior)
            throw VisibilityError.screenCovered
        }
        occluded = occluded || bounds.intersects(interior)
    }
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
    var diagnostic = "capture fixture: outcome=\(result) elapsedMs=\(elapsed) " +
        "screenCoveredSeen=\(screenCovered) displayActive=\(CGDisplayIsActive(display) != 0) " +
        "displayAsleep=\(CGDisplayIsAsleep(display) != 0)"
    if let cover = lastDisplayCover {
        diagnostic += " coverOwner=\(cover.owner) coverLayer=\(cover.layer) " +
            "coverOpacity=\(cover.opacity) coverFrame=\(cover.frame)"
    }
    FileHandle.standardError.write(Data((diagnostic + "\n").utf8))
}

func collectCoverScreenshot() {
    let environment = ProcessInfo.processInfo.environment
    guard environment["ROBOTGO_COVER_DIAGNOSTIC"] == "1", let cover = lastDisplayCover,
          let windowID = cover.windowID, windowID != kCGNullWindowID else { return }
    let child = Process()
    child.executableURL = URL(fileURLWithPath: "/bin/bash")
    let region = cover.region
    let crop = "\(Int(region.minX)),\(Int(region.minY)),\(Int(region.width)),\(Int(region.height))"
    child.arguments = ["scripts/robotgo-cover-diagnostic.sh", String(windowID), crop]
    child.standardOutput = FileHandle.standardError
    child.standardError = FileHandle.nullDevice
    do {
        try child.run()
        child.waitUntilExit()
    } catch {
        FileHandle.standardError.write(Data("could not start cover diagnostic\n".utf8))
    }
}

func announceWhenVisible(candidate: Int, previous: CaptureRegion?) {
    guard !stopping else { return }
    let sample = Result { try visibleRegion(window) }
    let now = DispatchTime.now()
    let reason: VisibilityError
    let clearRegion: CaptureRegion?
    switch sample {
    case .failure(let error):
        reason = (error as? VisibilityError) ?? .invalidBounds
        clearRegion = nil
        if reason == .screenCovered && !screenCovered &&
            ProcessInfo.processInfo.environment["ROBOTGO_COVER_EARLY"] == "1" {
            collectCoverScreenshot()
        }
        screenCovered = screenCovered || reason == .screenCovered
    case .success(let region):
        reason = .moved
        clearRegion = region
    }

    let deadline = screenCovered ? coveredDeadline : ordinaryDeadline
    guard now < deadline else {
        reportStartup(reason.rawValue, at: now)
        if reason == .screenCovered { collectCoverScreenshot() }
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
            reply("unsafe:" + ((error as? VisibilityError)?.rawValue ?? "invalidBounds"))
        }
    }
}

DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(100)) {
    announceWhenVisible(candidate: 0, previous: nil)
}
application.run()
