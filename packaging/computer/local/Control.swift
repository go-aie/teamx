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

final class MonitorTint: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        NSColor.windowBackgroundColor.withAlphaComponent(0.68).setFill()
        dirtyRect.fill()
    }
}

guard mode == "monitor" else { exit(2) }
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let iconData = ProcessInfo.processInfo.environment["TEAMX_MONITOR_ICON"]
let panel = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 300, height: 48),
                    styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
panel.title = "TeamX · 电脑操作"
panel.level = .statusBar
panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
panel.isMovableByWindowBackground = true
panel.hidesOnDeactivate = false
panel.isOpaque = false
panel.backgroundColor = .clear
panel.hasShadow = true
let surface = NSVisualEffectView(frame: NSRect(origin: .zero, size: panel.frame.size))
surface.material = .popover
surface.state = .active
surface.blendingMode = .behindWindow
surface.wantsLayer = true
surface.layer?.cornerRadius = 14
// Clip the behind-window blur as well as the foreground layer.
surface.maskImage = NSImage(size: surface.bounds.size, flipped: false) { rect in
    NSColor.black.setFill()
    NSBezierPath(roundedRect: rect, xRadius: 14, yRadius: 14).fill()
    return true
}
surface.layer?.masksToBounds = true
surface.layer?.borderWidth = 1
surface.layer?.borderColor = NSColor.gray.withAlphaComponent(0.18).cgColor
surface.toolTip = message
panel.contentView = surface
surface.addSubview(MonitorTint(frame: surface.bounds))

let logo = NSImageView(frame: NSRect(x: 14, y: 12, width: 24, height: 24))
logo.image = iconData.flatMap { Data(base64Encoded: $0) }.flatMap { NSImage(data: $0) }
    ?? NSImage(systemSymbolName: "desktopcomputer", accessibilityDescription: "TeamX")
logo.setAccessibilityLabel("TeamX")
surface.addSubview(logo)

let status = NSTextField(labelWithString: iconData == nil ? "正在使用这台 Mac" : "正在连接这台 Mac")
status.font = .systemFont(ofSize: 14, weight: .medium)
status.textColor = .labelColor
status.toolTip = message
status.setAccessibilityHelp(message)
status.frame = NSRect(x: 50, y: 14, width: 166, height: 20)
surface.addSubview(status)
let separator = NSBox(frame: NSRect(x: 217, y: 15, width: 1, height: 18))
separator.boxType = .separator
surface.addSubview(separator)

let handler = Stop()
let button = NSButton(title: "立即停止", target: handler, action: #selector(Stop.stop))
button.bezelStyle = .recessed
button.showsBorderOnlyWhileMouseInside = true
button.font = .systemFont(ofSize: 13, weight: .medium)
button.contentTintColor = NSColor(name: nil) { appearance in
    appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
        ? NSColor(srgbRed: 1, green: 0.64, blue: 0.60, alpha: 1)
        : NSColor(srgbRed: 0.64, green: 0.27, blue: 0.24, alpha: 1)
}
button.frame = NSRect(x: 222, y: 5, width: 72, height: 38)
button.toolTip = "立即停止这台 Mac 上所有成员的电脑操作"
surface.addSubview(button)

@MainActor func updateStatus(_ state: String) {
    switch state {
    case "browser_confirming": status.stringValue = "等待浏览器授权"
    case "browser_running": status.stringValue = "正在使用 Chrome"
    case "browser_paused": status.stringValue = "你已接手 Chrome"
    case "confirming": status.stringValue = "等待 Mac 授权"
    case "confirm_or_running": status.stringValue = "正在使用这台 Mac"
    case "waiting": status.stringValue = "等待下一步操作"
    default: break
    }
}

guard let frame = NSScreen.main?.visibleFrame else { exit(2) }
panel.setFrameOrigin(NSPoint(x: (frame.midX - panel.frame.width / 2).rounded(), y: frame.minY + 22))
let animate = !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
panel.alphaValue = animate ? 0 : 1
panel.orderFrontRegardless()
if animate {
    NSAnimationContext.runAnimationGroup { context in
        context.duration = 0.15
        panel.animator().alphaValue = 1
    }
}
// Older callers send only the initial identity line and close stdin.
if iconData != nil {
    DispatchQueue.global().async {
        while let state = readLine() {
            DispatchQueue.main.async { updateStatus(state) }
        }
        DispatchQueue.main.async {
            if !animate { exit(0) }
            panel.ignoresMouseEvents = true
            NSAnimationContext.runAnimationGroup({ context in
                context.duration = 0.12
                panel.animator().alphaValue = 0
            }, completionHandler: { exit(0) })
        }
    }
}
for event in [NSWorkspace.willSleepNotification, NSWorkspace.sessionDidResignActiveNotification, NSWorkspace.screensDidSleepNotification] {
    NSWorkspace.shared.notificationCenter.addObserver(forName: event, object: nil, queue: .main) { _ in exit(1) }
}
let parent = getppid()
Timer.scheduledTimer(withTimeInterval: 0.25, repeats: true) { _ in
    if getppid() != parent || !desktop() || !panel.isVisible { exit(1) }
}
FileHandle.standardOutput.write(Data("ready\n".utf8))
app.run()
