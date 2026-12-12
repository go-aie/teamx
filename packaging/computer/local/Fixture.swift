// A throwaway document. Only an explicit Save changes the copy.
import AppKit

final class Fixture: NSObject {
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 460, height: 216),
                          styleMask: [.titled, .closable], backing: .buffered, defer: false)
    let title = NSTextField(frame: NSRect(x: 24, y: 82, width: 412, height: 28))
    let marker = String(UUID().uuidString.prefix(8))
    let receipt = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("receipt.json")
    var saves = 0
    var opened = ""
    let opensFile = CommandLine.arguments.contains("--open-file")
    var events: [String] = []

    func record() throws {
        let row: [String: Any] = ["events": events, "title": window.title, "marker": marker, "saves": saves, "opened": opened]
        try JSONSerialization.data(withJSONObject: row).write(to: receipt, options: .atomic)
    }

    @objc func save() {
        saves += 1
        if opensFile {
            do {
                let url = URL(fileURLWithPath: title.stringValue)
                guard !title.stringValue.isEmpty, url.isFileURL else { throw NSError(domain:"fixture",code:1) }
                let content = try String(contentsOf: url, encoding: .utf8)
                guard content.hasPrefix("TEAMX_MIXED_") && content.count < 80 else { throw NSError(domain:"fixture",code:2) }
                opened = url.path
                title.stringValue = content
                window.title = content
            } catch { NSApp.terminate(nil); return }
        } else { window.title = title.stringValue }
        do { try record() } catch { NSApp.terminate(nil) }
    }

    func show() throws {
        window.title = "C6 Copy"
        window.isReleasedWhenClosed = false
        let label = NSTextField(labelWithString: opensFile ? "Open downloaded report.txt" : "Copy title → " + marker)
        label.font = .monospacedSystemFont(ofSize: 22, weight: .medium)
        label.sizeToFit()
        label.setFrameOrigin(NSPoint(x: 24, y: 146))
        let button = NSButton(title: opensFile ? "Open file" : "Save", target: self, action: #selector(save))
        button.keyEquivalent = "\r"
        button.frame = NSRect(x: 336, y: 24, width: 100, height: 32)
        for view in [label, title, button] { window.contentView?.addSubview(view) }
        NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp, .leftMouseDown, .leftMouseUp]) { [self] event in
            switch event.type {
            case .keyDown, .keyUp:
                guard event.keyCode == 0 || event.keyCode == 11 else { return event }
                events.append((event.keyCode == 0 ? "a" : "b") + (event.type == .keyDown ? "+" : "-"))
            case .leftMouseDown: events.append("mouse+")
            case .leftMouseUp: events.append("mouse-")
            default: break
            }
            do { try record() } catch { NSApp.terminate(nil) }
            return event
        }
        try record()
        if CommandLine.arguments.contains("--mouse") {
            // Place blank content under the stationary pointer. Never warp it.
            let point = NSEvent.mouseLocation
            window.setFrameOrigin(NSPoint(x: point.x - 220, y: point.y - 130))
            NSApp.activate(ignoringOtherApps: true)
        } else {
            window.center()
        }
        if CommandLine.arguments.contains("--manual") { NSApp.activate(ignoringOtherApps: true) }
        window.makeKeyAndOrderFront(nil)
        window.makeFirstResponder(title)
    }
}

let app = NSApplication.shared
app.setActivationPolicy(CommandLine.arguments.contains("--regular") ? .regular : .accessory)
let fixture = Fixture()
try fixture.show()
DispatchQueue.main.asyncAfter(deadline: .now() + 180) { NSApp.terminate(nil) }
app.run()
