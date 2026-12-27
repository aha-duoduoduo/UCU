// AppKit drop & paste target fixture for cross-window drag and background file-paste tests.
// Accepts dragged files (.fileURL), dragged strings (.string), and Cmd+V pasted file URLs
// from NSPasteboard.general, displaying what arrived so accessibility sees the change too.
// Arguments: <state.json> <x> <y> <w> <h>, a global top-left frame. SIGUSR1 puts a
// second window of the kind, below the first, in front of it; the state names the one dropped on.
import AppKit

let args = CommandLine.arguments
let statePath = args[1]
let frame = (x: Double(args[2])!, y: Double(args[3])!, w: Double(args[4])!, h: Double(args[5])!)
var state: [String: Any] = ["droppedFiles": [String](), "droppedText": "", "droppedOn": "", "drops": 0, "pastedFiles": [String](), "entered": 0, "updated": 0]

func dump() {
    try? JSONSerialization.data(withJSONObject: state).write(to: URL(fileURLWithPath: statePath))
}

final class DropZone: NSView {
    let status = NSTextField(labelWithString: "Drop here")

    override init(frame: NSRect) {
        super.init(frame: frame)
        registerForDraggedTypes([.fileURL, .string])
        setAccessibilityElement(true)
        setAccessibilityRole(.group)
        setAccessibilityLabel("Drop zone")
        status.frame = NSRect(x: 12, y: frame.height / 2 - 14, width: frame.width - 24, height: 28)
        status.alignment = .center
        status.font = .systemFont(ofSize: 15)
        status.setAccessibilityLabel("Drop status")
        addSubview(status)
    }
    required init?(coder: NSCoder) { fatalError() }

    override var acceptsFirstResponder: Bool { true }
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        NSColor.systemBlue.withAlphaComponent(0.18).setFill()
        bounds.fill()
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        state["entered"] = (state["entered"] as! Int) + 1
        dump()
        return .copy
    }

    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
        state["updated"] = (state["updated"] as! Int) + 1
        dump()
        return .copy
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        let pb = sender.draggingPasteboard
        state["droppedOn"] = window?.title ?? ""
        state["drops"] = (state["drops"] as! Int) + 1
        if let urls = pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            let paths = urls.map { $0.path }
            state["droppedFiles"] = paths
            status.stringValue = "Dropped: " + urls.map { $0.lastPathComponent }.joined(separator: ", ")
            dump()
            return true
        }
        if let text = pb.string(forType: .string), !text.isEmpty {
            state["droppedText"] = text
            status.stringValue = "Dropped: " + text
            dump()
            return true
        }
        return false
    }

    @objc func paste(_ sender: Any?) {
        handlePaste()
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.modifierFlags.contains(.command), event.charactersIgnoringModifiers?.lowercased() == "v" {
            handlePaste()
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func keyDown(with event: NSEvent) {
        if event.modifierFlags.contains(.command), event.charactersIgnoringModifiers?.lowercased() == "v" {
            handlePaste()
            return
        }
        // Swallow other keys silently so tests never play the system alert sound.
    }

    private func handlePaste() {
        let pb = NSPasteboard.general
        if let urls = pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            let paths = urls.map { $0.path }
            state["pastedFiles"] = paths
            status.stringValue = "Pasted: " + urls.map { $0.lastPathComponent }.joined(separator: ", ")
            dump()
            return
        }
        if let text = pb.string(forType: .string), !text.isEmpty {
            state["droppedText"] = text
            status.stringValue = "Pasted text: " + text
            dump()
        }
    }
}

final class Delegate: NSObject, NSApplicationDelegate {
    var windows: [NSWindow] = []
    let second = DispatchSource.makeSignalSource(signal: SIGUSR1, queue: .main)

    func applicationDidFinishLaunching(_ n: Notification) {
        open("EvalDrop", y: frame.y)
        signal(SIGUSR1, SIG_IGN)
        second.setEventHandler { [unowned self] in
            if windows.count > 1 { windows[1].orderFrontRegardless() } else { open("Second drop", y: frame.y + frame.h + 40) }
        }
        second.resume()
        dump()
    }

    func open(_ title: String, y: Double) {
        let window = makeWindow(frame.x, y, frame.w, frame.h, [.titled])
        window.title = title
        let zone = DropZone(frame: NSRect(x: 16, y: 16, width: frame.w - 32, height: frame.h - 60))
        let root = NSView(frame: NSRect(x: 0, y: 0, width: frame.w, height: frame.h - 28))
        root.addSubview(zone)
        window.contentView = root
        window.makeFirstResponder(zone)
        window.orderFrontRegardless()
        windows.append(window)
    }
}

let app = NSApplication.shared
let delegate = Delegate()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
