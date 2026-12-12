import AppKit
import LocalAuthentication

func desktop() -> Bool {
    guard let session = CGSessionCopyCurrentDictionary() as? [String: Any] else { return false }
    return session[kCGSessionOnConsoleKey as String] as? Bool == true &&
        session[kCGSessionLoginDoneKey as String] as? Bool == true &&
        session["CGSSessionScreenIsLocked"] as? Bool != true
}

guard CommandLine.arguments.count == 2, desktop() else { exit(2) }
let mode = CommandLine.arguments[1]
if mode == "status" { exit(0) }
guard let line = readLine(), let data = Data(base64Encoded: line),
      let message = String(data: data, encoding: .utf8), !message.isEmpty else { exit(2) }

if mode == "confirm" {
    let auth = LAContext()
    auth.touchIDAuthenticationAllowableReuseDuration = 0
    auth.localizedCancelTitle = "拒绝"
    auth.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: message) { ok, _ in
        exit(ok && desktop() ? 0 : 1)
    }
    dispatchMain()
}

final class Stop: NSObject {
    @objc func stop() {
        let root: URL
        if let path = ProcessInfo.processInfo.environment["TEAMX_LOCAL_STOP_ROOT"], path.hasPrefix("/") {
            root = URL(fileURLWithPath: path, isDirectory: true).appendingPathComponent("STOP")
        } else {
            root = FileManager.default.homeDirectoryForCurrentUser
                .appendingPathComponent("Library/Application Support/TeamX/LocalComputer/STOP")
        }
        do { try Data().write(to: root, options: .atomic) } catch { NSSound.beep() }
        exit(1)
    }
}

guard mode == "monitor" else { exit(2) }
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let panel = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 390, height: 54),
                    styleMask: [.nonactivatingPanel, .titled], backing: .buffered, defer: false)
panel.title = "TeamX · 正在申请或使用这台 Mac"
panel.level = .statusBar
panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
panel.isMovableByWindowBackground = true
let who = NSTextField(labelWithString: message)
who.frame = NSRect(x: 14, y: 16, width: 252, height: 22)
who.lineBreakMode = .byTruncatingMiddle
who.toolTip = message
let handler = Stop()
let button = NSButton(title: "立即停止", target: handler, action: #selector(Stop.stop))
button.frame = NSRect(x: 270, y: 10, width: 110, height: 32)
panel.contentView?.addSubview(who)
panel.contentView?.addSubview(button)
guard let frame = NSScreen.main?.visibleFrame else { exit(2) }
panel.setFrameTopLeftPoint(NSPoint(x: frame.maxX - 406, y: frame.maxY - 12))
panel.orderFrontRegardless()
for event in [NSWorkspace.willSleepNotification, NSWorkspace.sessionDidResignActiveNotification, NSWorkspace.screensDidSleepNotification] {
    NSWorkspace.shared.notificationCenter.addObserver(forName: event, object: nil, queue: .main) { _ in exit(1) }
}
let parent = getppid()
Timer.scheduledTimer(withTimeInterval: 0.25, repeats: true) { _ in
    if getppid() != parent || !desktop() || !panel.isVisible { exit(1) }
}
FileHandle.standardOutput.write(Data("ready\n".utf8))
app.run()
