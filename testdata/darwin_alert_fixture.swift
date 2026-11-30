import AppKit
import CoreFoundation
import Darwin

// Fixed progress bytes are diagnostics, never action/cleanup receipts.
private func report(_ number: UInt8, _ fd: Int32) {
    var byte = number
    while Darwin.write(fd, &byte, 1) != 1 {
        if errno != EINTR { Darwin._exit(37) }
    }
}

// Only this private, nonce-bearing non-input event starts a modal. Delegate
// every other event unchanged to the app; no event monitor or activation.
@MainActor
@objc(RobotGoOwnedAlertApplication)
private final class OwnedAlertApplication: NSApplication {
    var pendingStart: (event: NSEvent, check: AlertCheck)?

    override func sendEvent(_ event: NSEvent) {
        if let pending = pendingStart, event.type == .applicationDefined,
           event.windowNumber == 0, event.subtype == pending.event.subtype,
           event.data1 == pending.event.data1, event.data2 == pending.event.data2 {
            pendingStart = nil
            pending.check.present()
            return
        }
        super.sendEvent(event)
    }
}

@MainActor
private final class AlertCheck: NSObject, NSApplicationDelegate {
    let token: String
    let action: Int32 // 0: accept, 1: reject, 2: wait for owner loss, 3: abort, 4: Swift control
    let show: (() -> Int32)?
    let stageFD: Int32
    var lastStage: UInt8 = 0
    var verifiedPanel: NSWindow?
    var result: Int32 = 33
    // Both helpers are dedicated accessory apps. Supply their own default
    // alert icon without a Dock tile, a workspace lookup, or a system image.
    lazy var appIcon: NSImage? = {
        guard let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1, pixelsHigh: 1,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 4, bitsPerPixel: 32),
              let pixel = bitmap.bitmapData else { return nil }
        pixel[0] = 96; pixel[1] = 96; pixel[2] = 96; pixel[3] = 255
        let icon = NSImage(size: NSSize(width: 1, height: 1))
        icon.addRepresentation(bitmap)
        return icon
    }()

    init(_ token: String, _ action: Int32, _ show: (() -> Int32)?,
         _ stageFD: Int32) {
        self.token = token
        self.action = action
        self.show = show
        self.stageFD = stageFD
    }

    func stage(_ number: UInt8) {
        guard number > lastStage else { return }
        lastStage = number
        report(number, stageFD)
    }

    func applicationDidFinishLaunching(_ note: Notification) {
        guard let app = note.object as? OwnedAlertApplication,
              let pending = app.pendingStart, pending.check === self else { exit(34) }
        app.postEvent(pending.event, atStart: false)
    }

    @objc func inspect(_ timer: Timer) {
        stage(4)
        guard let panel = NSApp.modalWindow else { return }
        stage(5)
        guard panel.isVisible, let root = panel.contentView else { return }
        stage(6)
        // Recurse only inside the owned modal content view. Never look up
        // other applications/windows, send a keystroke, or use AX.
        var views = [root]
        var strings = Set<String>()
        var buttons = [NSButton]()
        while let view = views.popLast() {
            views.append(contentsOf: view.subviews)
            if let field = view as? NSTextField { strings.insert(field.stringValue) }
            if let text = view as? NSText { strings.insert(text.string) }
            if let button = view as? NSButton { buttons.append(button) }
        }
        let accepts = buttons.filter { $0.title == "Accept " + token }
        let rejects = buttons.filter { $0.title == "Reject " + token }
        guard strings.contains("Alert " + token), strings.contains("Message " + token),
              accepts.count == 1, rejects.count == 1 else { return }
        stage(7)
        guard (accepts + rejects).allSatisfy({
            $0.window === panel && $0.isEnabled && !$0.isHiddenOrHasHiddenAncestor
        }) else { return }
        timer.invalidate()
        stage(8)
        if action == 2 {
            FileHandle.standardOutput.write(Data("owned alert ready; no click\n".utf8))
            return
        }
        verifiedPanel = panel
        if action == 3 {
            NSApp.abortModal() // Only this verified modal in the one-purpose app.
        } else {
            (action == 1 ? rejects[0] : accepts[0]).performClick(nil)
        }
    }

    func present() {
        guard Thread.isMainThread, NSApp.isRunning, NSApp.modalWindow == nil else { exit(34) }
        guard let icon = appIcon, NSImage(named: NSImage.applicationIconName) === icon else { exit(42) }
        report(0x43, stageFD) // This process still resolves its own icon immediately before presentation.
        let inspect = Timer(timeInterval: 0.05, target: self, selector: #selector(AlertCheck.inspect(_:)),
                            userInfo: nil, repeats: true)
        RunLoop.main.add(inspect, forMode: .modalPanel)
        RunLoop.main.add(inspect, forMode: .common)
        // A one-shot observer distinguishes entry into the documented modal
        // mode from failure to invoke this timer. It performs no UI action.
        let fd = stageFD
        let mode = CFRunLoopMode(rawValue: RunLoop.Mode.modalPanel.rawValue as CFString)
        guard let observer = CFRunLoopObserverCreateWithHandler(nil, CFRunLoopActivity.entry.rawValue,
                false, 0, { _, _ in report(0x40, fd) }) else { exit(37) }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, mode)
        defer { CFRunLoopRemoveObserver(CFRunLoopGetMain(), observer, mode) }
        stage(3)
        let response: Int32
        #if ROBOTGO_STANDALONE_ALERT
        let alert = NSAlert()
        report(0x41, fd) // Native control returned from NSAlert.init.
        alert.messageText = "Alert " + token
        alert.informativeText = "Message " + token
        alert.addButton(withTitle: "Accept " + token)
        alert.addButton(withTitle: "Reject " + token).keyEquivalent = "\u{1b}"
        report(0x42, fd) // Configured; the next call is NSAlert.runModal.
        response = alert.runModal() == .alertFirstButtonReturn ? 1 : -1
        #else
        guard let show = show else { exit(38) }
        response = show() // Calls RobotGo.AlertE on this AppKit main thread.
        #endif
        inspect.invalidate()
        let expected: Int32 = action == 3 ? -1 : (action == 1 ? 0 : 1)
        if let panel = verifiedPanel, !panel.isVisible, NSApp.modalWindow == nil,
           response == expected { result = 0 }
        stage(9)
        // Returning from the private start event lets the outer loop see stop.
        NSApp.stop(nil)
    }
}

// Both directly executed helpers must actually resolve their private bundle.
@MainActor
private func runOwnedAlert(_ token: String, _ action: Int32, _ show: (() -> Int32)?,
                           _ stageFD: Int32) -> Int32 {
    let env = ProcessInfo.processInfo.environment
    guard let expected = env["ROBOTGO_TEST_OWNED_ALERT_BUNDLE_ID"],
          Bundle.main.bundleIdentifier == expected,
          Bundle.main.object(forInfoDictionaryKey: "LSUIElement") as? Bool == true,
          Thread.isMainThread, token.utf8.count == 16,
          let nonce = UInt64(token, radix: 16) else { return 31 }
    // Nothing AppKit may exec should inherit this fixture's lease/receipts.
    for fd in [STDIN_FILENO, STDOUT_FILENO, stageFD] {
        guard fcntl(fd, F_SETFD, FD_CLOEXEC) != -1 else { return 37 }
    }
    let check = AlertCheck(token, action, show, stageFD)
    check.stage(1)
    // NSAlert resolves its default app icon during initialization. On some
    // Intel runner images the generic icon path blocks in IconServices.
    // Register before +sharedApplication and retain through the modal loop.
    guard let icon = check.appIcon, icon.setName(NSImage.applicationIconName) else { return 42 }
    defer { _ = icon.setName(nil) }
    // Both the standalone binary and the dylib register the same stable ObjC
    // name in their respective child. Do not accept a generic NSApplication:
    // it cannot handle this fixture's private start event.
    guard Bundle.main.object(forInfoDictionaryKey: "NSPrincipalClass") as? String ==
              NSStringFromClass(OwnedAlertApplication.self),
          let application = OwnedAlertApplication.shared as? OwnedAlertApplication else { return 39 }
    // Accessory apps may display an alert, without a Dock icon, menu or
    // forcibly activating another process's desktop.
    if application.activationPolicy() != .accessory {
        guard application.setActivationPolicy(.accessory),
              application.activationPolicy() == .accessory else { return 40 }
    }

    guard let start = NSEvent.otherEvent(with: .applicationDefined, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil, subtype: 0x5247,
            data1: Int(Int32(bitPattern: UInt32(nonce >> 32))),
            data2: Int(Int32(bitPattern: UInt32(truncatingIfNeeded: nonce)))) else { return 41 }
    application.pendingStart = (start, check)
    application.delegate = check
    check.stage(2)
    application.run()
    return check.result
}

#if ROBOTGO_STANDALONE_ALERT
// Real Swift executable: no Go runtime, dylib entry point or Go callback.
@main
private struct SwiftAlertControl {
    @MainActor static func main() {
        let args = CommandLine.arguments
        guard args.count == 3, args[1] == "--robotgo-standalone-alert-control",
              ProcessInfo.processInfo.environment["ROBOTGO_REQUIRE_DARWIN_ALERT_INTEGRATION"] == "1"
            else { Darwin._exit(21) }
        DispatchQueue.global().async {
            var byte: UInt8 = 0
            while true {
                let n = Darwin.read(STDIN_FILENO, &byte, 1)
                if n < 0 && errno == EINTR { continue }
                Darwin._exit(n == 0 ? 22 : 36)
            }
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + 15) { Darwin._exit(60) }
        let result = runOwnedAlert(args[2], 4, nil, 3)
        guard result == 0 else { Darwin._exit(result) }
        FileHandle.standardOutput.write(Data("owned Swift control dismissed\n".utf8))
    }
}
#else
@_cdecl("robotgo_test_owned_alert")
@MainActor
public func ownedAlert(_ tokenCString: UnsafePointer<CChar>, _ action: Int32,
                       _ show: @escaping @convention(c) () -> Int32,
                       _ stageFD: Int32) -> Int32 {
    guard (0...3).contains(action) else { return 21 }
    return runOwnedAlert(String(cString: tokenCString), action, { show() }, stageFD)
}
#endif
