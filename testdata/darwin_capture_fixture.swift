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
    for entry in windows.prefix(index) {
        if (entry[kCGWindowAlpha as String] as? NSNumber)?.doubleValue == 0 { continue }
        guard let raw = entry[kCGWindowBounds as String] as? [String: Any],
              let bounds = CGRect(dictionaryRepresentation: raw as CFDictionary),
              bounds.minX.isFinite, bounds.minY.isFinite,
              bounds.maxX.isFinite, bounds.maxY.isFinite else { throw VisibilityError.foregroundBounds }
        if bounds.intersects(interior) {
            throw bounds.contains(display) ? VisibilityError.screenCovered : VisibilityError.occluded
        }
    }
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

func announceWhenVisible(_ remaining: Int, candidate: Int) {
    do {
        let region = try visibleRegion(window)
        let data = try JSONEncoder().encode(region)
        reply(String(decoding: data, as: UTF8.self))
        FileHandle.standardInput.readabilityHandler = { handle in
            let request = handle.availableData
            if request.isEmpty { handle.readabilityHandler = nil }
            DispatchQueue.main.async {
                if request.isEmpty {
                    window.orderOut(nil)
                    application.terminate(nil)
                } else {
                    do {
                        guard request == Data("check\n".utf8), try visibleRegion(window) == region else {
                            throw VisibilityError.moved
                        }
                        reply("ready")
                    } catch {
                        reply("unsafe:" + ((error as? VisibilityError)?.rawValue ?? "invalidBounds"))
                    }
                }
            }
        }
    } catch {
        if remaining > 0 {
            let next: Int
            if (error as? VisibilityError) == .occluded {
                // Move only the synthetic window and recheck all foreground windows at the new position.
                next = (candidate + 1) % candidates.count
                window.setFrameOrigin(candidates[next])
            } else {
                next = candidate
            }
            window.orderFrontRegardless()
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(100)) {
                announceWhenVisible(remaining - 1, candidate: next)
            }
        } else {
            reply("unsafe:" + ((error as? VisibilityError)?.rawValue ?? "invalidBounds"))
            window.orderOut(nil)
            application.terminate(nil)
        }
    }
}

DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(100)) {
    announceWhenVisible(50, candidate: 0)
}
application.run()
