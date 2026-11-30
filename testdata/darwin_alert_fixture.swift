import AppKit

@MainActor
private final class AlertCheck: NSObject {
    let token: String
    let action: Int32 // 0: accept, 1: reject, 2: wait for owner loss, 3: abort modal
    let show: @convention(c) () -> Int32
    let report: @convention(c) (Int32) -> Void
    var lastStage: Int32 = 0
    var verifiedPanel: NSWindow?
    var result: Int32 = 33

    init(_ token: String, _ action: Int32, _ show: @escaping @convention(c) () -> Int32,
         _ report: @escaping @convention(c) (Int32) -> Void) {
        self.token = token
        self.action = action
        self.show = show
        self.report = report
    }

    func stage(_ number: Int32) {
        guard number > lastStage else { return }
        lastStage = number
        report(number)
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

    @objc func present(_ timer: Timer) {
        guard Thread.isMainThread, NSApp.isRunning, NSApp.modalWindow == nil else { exit(34) }
        let inspect = Timer(timeInterval: 0.05, target: self, selector: #selector(AlertCheck.inspect(_:)),
                            userInfo: nil, repeats: true)
        RunLoop.main.add(inspect, forMode: .modalPanel)
        RunLoop.main.add(inspect, forMode: .common)
        stage(3)
        let response = show() // Calls RobotGo.AlertE on this AppKit main thread.
        inspect.invalidate()
        let expected: Int32 = action == 3 ? -1 : (action == 1 ? 0 : 1)
        if let panel = verifiedPanel, !panel.isVisible, NSApp.modalWindow == nil,
           response == expected { result = 0 }
        stage(9)
        // NSApplication.stop alone can wait for another event. Wake only
        // this application's queue with an application-defined (non-input) event.
        NSApp.stop(nil)
        if let wake = NSEvent.otherEvent(with: .applicationDefined, location: .zero,
                modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
                subtype: 0, data1: 0, data2: 0) {
            NSApp.postEvent(wake, atStart: true)
        }
    }
}

// Loaded by a disposable Go test child. All actions target that child's own
// verified modal or one of its identified buttons.
@_cdecl("robotgo_test_owned_alert")
@MainActor
public func ownedAlert(_ tokenCString: UnsafePointer<CChar>, _ action: Int32,
                       _ show: @escaping @convention(c) () -> Int32,
                       _ report: @escaping @convention(c) (Int32) -> Void) -> Int32 {
    guard Thread.isMainThread, (0...3).contains(action) else { return 31 }
    report(1)
    let application = NSApplication.shared
    // Accessory apps may display an alert, without a Dock icon, menu or
    // forcibly activating another process's desktop.
    guard application.setActivationPolicy(.accessory) else { return 32 }

    let check = AlertCheck(String(cString: tokenCString), action, show, report)
    let present = Timer(timeInterval: 0.01, target: check, selector: #selector(AlertCheck.present(_:)),
                        userInfo: nil, repeats: false)
    RunLoop.main.add(present, forMode: .default)
    check.stage(2)
    application.run()
    return check.result
}
