import AppKit
import Darwin

// Only this private, nonce-bearing non-input event starts a modal. Delegate
// every other event unchanged to the app; no event monitor or activation.
@MainActor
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
    let show: @convention(c) () -> Int32
    let stageFD: Int32
    var lastStage: UInt8 = 0
    var verifiedPanel: NSWindow?
    var result: Int32 = 33

    init(_ token: String, _ action: Int32, _ show: @escaping @convention(c) () -> Int32,
         _ stageFD: Int32) {
        self.token = token
        self.action = action
        self.show = show
        self.stageFD = stageFD
    }

    func stage(_ number: UInt8) {
        guard number > lastStage else { return }
        lastStage = number
        var byte = number
        while Darwin.write(stageFD, &byte, 1) != 1 {
            if errno != EINTR { exit(37) }
        }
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
        let inspect = Timer(timeInterval: 0.05, target: self, selector: #selector(AlertCheck.inspect(_:)),
                            userInfo: nil, repeats: true)
        RunLoop.main.add(inspect, forMode: .modalPanel)
        RunLoop.main.add(inspect, forMode: .common)
        stage(3)
        let response: Int32
        if action == 4 {
            // Native control only: same inspector, buttons, run loop and deadline.
            // Its result is never a receipt for the RobotGo public API.
            let alert = NSAlert()
            alert.messageText = "Alert " + token
            alert.informativeText = "Message " + token
            alert.addButton(withTitle: "Accept " + token)
            alert.addButton(withTitle: "Reject " + token).keyEquivalent = "\u{1b}"
            response = alert.runModal() == .alertFirstButtonReturn ? 1 : -1
        } else {
            response = show() // Calls RobotGo.AlertE on this AppKit main thread.
        }
        inspect.invalidate()
        let expected: Int32 = action == 3 ? -1 : (action == 1 ? 0 : 1)
        if let panel = verifiedPanel, !panel.isVisible, NSApp.modalWindow == nil,
           response == expected { result = 0 }
        stage(9)
        // Returning from the private start event lets the outer loop see stop.
        NSApp.stop(nil)
    }
}

// Loaded by a disposable Go test child. All actions target that child's own
// verified modal or one of its identified buttons.
@_cdecl("robotgo_test_owned_alert")
@MainActor
public func ownedAlert(_ tokenCString: UnsafePointer<CChar>, _ action: Int32,
                       _ show: @escaping @convention(c) () -> Int32,
                       _ stageFD: Int32) -> Int32 {
    let token = String(cString: tokenCString)
    guard Thread.isMainThread, (0...4).contains(action),
          let nonce = UInt64(token, radix: 16) else { return 31 }
    let check = AlertCheck(token, action, show, stageFD)
    check.stage(1)
    guard let application = OwnedAlertApplication.shared as? OwnedAlertApplication else { return 32 }
    // Accessory apps may display an alert, without a Dock icon, menu or
    // forcibly activating another process's desktop.
    guard application.setActivationPolicy(.accessory) else { return 32 }

    guard let start = NSEvent.otherEvent(with: .applicationDefined, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil, subtype: 0x5247,
            data1: Int(Int32(bitPattern: UInt32(nonce >> 32))),
            data2: Int(Int32(bitPattern: UInt32(truncatingIfNeeded: nonce)))) else { return 32 }
    application.pendingStart = (start, check)
    application.delegate = check
    check.stage(2)
    application.run()
    return check.result
}
