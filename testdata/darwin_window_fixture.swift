import AppKit
import Carbon
import CoreGraphics

final class CloseObserver: NSObject, NSWindowDelegate {
    private(set) var closed = false

    func windowWillClose(_ notification: Notification) {
        closed = true
    }
}

struct WindowState: Encodable {
    let active: Bool
    let visible: Bool
    let minimized: Bool
    let closed: Bool
    let keyDown: Bool
    let keyUp: Bool
}

func pointerVisibility(_ window: NSWindow, _ point: CGPoint) -> String {
    guard NSApp.isActive && window.isVisible && !window.isMiniaturized else { return "inactive" }
    guard let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements],
                                                   kCGNullWindowID) as? [[String: Any]],
          let index = windows.firstIndex(where: {
              ($0[kCGWindowNumber as String] as? NSNumber)?.intValue == window.windowNumber &&
              ($0[kCGWindowOwnerPID as String] as? NSNumber)?.intValue == Int(ProcessInfo.processInfo.processIdentifier)
          }) else { return "missing" }
    func bounds(_ entry: [String: Any]) -> CGRect? {
        guard let raw = entry[kCGWindowBounds as String] as? [String: Any],
              let rect = CGRect(dictionaryRepresentation: raw as CFDictionary),
              rect.minX.isFinite, rect.minY.isFinite, rect.maxX.isFinite, rect.maxY.isFinite else { return nil }
        return rect
    }
    guard let frame = bounds(windows[index]), frame.contains(point) else { return "outside" }
    for entry in windows.prefix(index) {
        if (entry[kCGWindowAlpha as String] as? NSNumber)?.doubleValue == 0 { continue }
        guard let frame = bounds(entry) else { return "invalid-bounds" }
        if frame.contains(point) { return "occluded" }
    }
    return "owned"
}

let application = NSApplication.shared
guard application.setActivationPolicy(.regular), let screen = NSScreen.screens.first else { exit(1) }
let size = CGSize(width: 280, height: 160)
let frame = CGRect(x: floor(screen.visibleFrame.midX - size.width / 2),
                   y: floor(screen.visibleFrame.midY - size.height / 2),
                   width: size.width, height: size.height)
guard screen.visibleFrame.contains(frame) else { exit(1) }

let window = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .miniaturizable],
                      backing: .buffered, defer: false)
let observer = CloseObserver()
window.title = "RobotGo AX Window Fixture"
window.delegate = observer
window.isRestorable = false
window.isReleasedWhenClosed = false
window.tabbingMode = .disallowed
if CommandLine.arguments.contains("--pointer-target") { window.level = .screenSaver }
window.orderFrontRegardless()
window.makeMain()
window.display()

var keyDown = false
var keyUp = false
guard let monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp], handler: { event in
    guard event.keyCode == UInt16(kVK_F12) else { return event }
    if event.type == .keyDown {
        keyDown = true
    } else if keyDown {
        keyUp = true
    }
    return nil
}) else { exit(1) }

FileHandle.standardInput.readabilityHandler = { handle in
    let request = handle.availableData
    if request.isEmpty { handle.readabilityHandler = nil }
    DispatchQueue.main.async {
        if request.isEmpty {
            NSEvent.removeMonitor(monitor)
            if !observer.closed { window.close() }
            application.terminate(nil)
        } else if request == Data("state\n".utf8) {
            let state = WindowState(active: application.isActive, visible: window.isVisible,
                                    minimized: window.isMiniaturized, closed: observer.closed,
                                    keyDown: keyDown, keyUp: keyUp)
            guard var reply = try? JSONEncoder().encode(state) else { exit(1) }
            reply.append(10)
            FileHandle.standardOutput.write(reply)
        } else if request == Data("activate\n".utf8) {
            guard #available(macOS 14.0, *) else { exit(1) }
            application.activate()
            FileHandle.standardOutput.write(Data("requested\n".utf8))
        } else {
            guard let command = String(data: request, encoding: .utf8) else { exit(1) }
            let parts = command.split(whereSeparator: \.isWhitespace)
            if parts.count == 2, parts[0] == "yield" {
                guard #available(macOS 14.0, *), let pid = Int32(parts[1]),
                      let peer = NSRunningApplication(processIdentifier: pid),
                      let ownIdentifier = Bundle.main.bundleIdentifier,
                      let peerIdentifier = peer.bundleIdentifier, let peerBundle = peer.bundleURL,
                      Set([ownIdentifier, peerIdentifier]) == ["com.izoone.robotgo.test.window",
                                                               "com.izoone.robotgo.test.focus"],
                      peerBundle.deletingLastPathComponent().resolvingSymlinksInPath() ==
                        Bundle.main.bundleURL.deletingLastPathComponent().resolvingSymlinksInPath()
                else { exit(1) }
                let active = application.isActive
                if active { application.yieldActivation(to: peer) }
                FileHandle.standardOutput.write(Data((active ? "yielded\n" : "inactive\n").utf8))
                return
            }
            guard parts.count == 3, parts[0] == "point",
                  let x = Int(parts[1]), let y = Int(parts[2]) else { exit(1) }
            let reply = pointerVisibility(window, CGPoint(x: CGFloat(x), y: CGFloat(y))) + "\n"
            FileHandle.standardOutput.write(Data(reply.utf8))
        }
    }
}

application.run()
