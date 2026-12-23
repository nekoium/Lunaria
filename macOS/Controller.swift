import AppKit
import Carbon.HIToolbox
import ServiceManagement

struct Mode {
    var editing = false
    var floating = false
    var hidden = false
    var level: NSWindow.Level {
        if floating { return .floating }
        let icons = CGWindowLevelForKey(.desktopIconWindow)
        return NSWindow.Level(rawValue: Int(icons) + (editing ? 1 : -1))
    }
    mutating func toggleEdit() { if !hidden { editing.toggle() } }
    mutating func togglePlacement() { if !hidden { floating.toggle() } }
    mutating func toggleHide() { hidden.toggle(); editing = false }
}

enum Source {
    case file(URL), bytes(Data)
    func read() throws -> Data {
        switch self {
        case .file(let url):
            guard try url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
                throw BoardError.invalidImage
            }
            return try Data(contentsOf: url)
        case .bytes(let data): return data
        }
    }
}

// Keep the two seed pods separated by negative space at menu-bar scale.
func statusIcon() -> NSImage {
    let image = NSImage(size: NSSize(width: 18, height: 18), flipped: true) { _ in
        NSColor.black.setFill()
        let rear = NSBezierPath()
        rear.move(to: CGPoint(x: 5.7, y: 10.4))
        rear.curve(to: CGPoint(x: 2.8, y: 1.6), controlPoint1: .init(x: 0.8, y: 9.3), controlPoint2: .init(x: -0.4, y: 3.9))
        rear.curve(to: CGPoint(x: 9.3, y: 4), controlPoint1: .init(x: 5, y: 0), controlPoint2: .init(x: 8, y: 1.5))
        rear.curve(to: CGPoint(x: 5.7, y: 10.4), controlPoint1: .init(x: 7, y: 5.4), controlPoint2: .init(x: 5.7, y: 7.9))
        rear.fill()

        let front = NSBezierPath()
        front.move(to: CGPoint(x: 8.9, y: 14.6))
        front.curve(to: CGPoint(x: 14.9, y: 4.6), controlPoint1: .init(x: 3.5, y: 8.6), controlPoint2: .init(x: 11.3, y: 1.9))
        front.curve(to: CGPoint(x: 10.3, y: 15), controlPoint1: .init(x: 19.4, y: 7.9), controlPoint2: .init(x: 16, y: 14.7))
        front.line(to: CGPoint(x: 10, y: 17))
        front.line(to: CGPoint(x: 8.5, y: 17))
        front.close()
        front.fill()
        return true
    }
    image.isTemplate = true
    return image
}

private struct CopyRequest {
    let file: String
    let handle: FileHandle
    let cut: Bool
}

@MainActor
final class Controller: NSObject, NSApplicationDelegate {
    let canvas = Canvas(frame: .zero)
    let panel = BoardPanel(contentRect: .zero, styleMask: [.borderless], backing: .buffered, defer: false)
    let store: Store
    private let testing: Bool
    private let privateClipboard: NSPasteboard?
    var clipboard: NSPasteboard { privateClipboard ?? .general }
    // Do not query the live pointer in an offscreen test.
    func pasteLocation() -> CGPoint {
        testing ? CGPoint(x: 2, y: 2) : canvas.convert(panel.mouseLocationOutsideOfEventStream, from: nil)
    }
    var testError: Error?
    private let imports = DispatchQueue(label: "Lunaria.imports", qos: .userInitiated)
    private var mode = Mode()
    private var status: NSStatusItem?
    private var shortcuts = [EventHotKeyRef]()
    private var previous: NSRunningApplication?
    private var lock: Int32 = -1
    private var copying = false
    private var pending: CopyRequest?
    private var deleted = Set<String>()
    private var dialog = false
    private var watcher: Timer?
    private var notified = false

    init(store: Store, testing: Bool = false) {
        self.testing = testing
        #if ISOLATED_DEMO
        privateClipboard = NSPasteboard.withUniqueName()
        #else
        privateClipboard = testing ? NSPasteboard.withUniqueName() : nil
        #endif
        self.store = store
        super.init()
        canvas.controller = self
        canvas.registerForDraggedTypes([.fileURL, .png, .tiff])
        panel.contentView = canvas
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.hidesOnDeactivate = false
        panel.isFloatingPanel = false
        panel.animationBehavior = .none
        panel.collectionBehavior = [.canJoinAllSpaces, .stationary, .ignoresCycle, .fullScreenAuxiliary]
        panel.ignoresMouseEvents = true
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        do {
            try FileManager.default.createDirectory(at: store.root, withIntermediateDirectories: true)
            lock = open(store.root.appendingPathComponent(".lock").path, O_CREAT | O_RDWR, 0o600)
            guard lock >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
            guard flock(lock, LOCK_EX | LOCK_NB) == 0 else { throw BoardError.alreadyRunning }
            (canvas.board, canvas.rasters) = try store.restore()
            #if ISOLATED_DEMO
            // Never displace another instance's shortcuts. Keep the menu usable.
            do { try registerShortcuts() } catch {
                for key in shortcuts { UnregisterEventHotKey(key) }
                shortcuts.removeAll()
            }
            #else
            try registerShortcuts()
            #endif
            status = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
            if let button = status?.button {
                button.image = statusIcon()
                button.toolTip = statusTitle
                button.target = self
                button.action = #selector(clicked)
                button.sendAction(on: [.leftMouseUp,.rightMouseUp])
            }
            apply()
        } catch {
            report(error)
            NSApp.terminate(nil)
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        canvas.finishDrag()
        watcher?.invalidate()
        for key in shortcuts { UnregisterEventHotKey(key) }
        #if ISOLATED_DEMO
        clipboard.releaseGlobally()
        #endif
        if lock >= 0 { close(lock) }
    }

    func registerShortcuts() throws {
        var event = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        let result = InstallEventHandler(GetApplicationEventTarget(), { _, event, _ in
            var key = EventHotKeyID()
            let status = GetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID),
                                           nil, MemoryLayout<EventHotKeyID>.size, nil, &key)
            guard status == noErr else { return status }
            guard key.signature == 0x4c554e41, key.id == 1 || key.id == 2 else { return OSStatus(eventNotHandledErr) }
            let edit = key.id == 1
            DispatchQueue.main.async {
                guard let app = NSApp.delegate as? Controller, !app.dialog else { return }
                if edit { app.toggleEdit() } else { app.togglePlacement() }
            }
            return noErr
        }, 1, &event, nil, nil)
        guard result == noErr else { throw BoardError.shortcut }
        // In smoke mode exercise the same local handler without claiming system shortcuts.
        if testing { return }
        for id in 1...2 {
            let flags = controlKey | optionKey | (id == 2 ? shiftKey : 0)
            var reference: EventHotKeyRef?
            let hotkey = EventHotKeyID(signature: 0x4c554e41, id: UInt32(id))
            guard RegisterEventHotKey(UInt32(kVK_ANSI_L), UInt32(flags), hotkey, GetApplicationEventTarget(), 0, &reference) == noErr,
                  let reference else { throw BoardError.shortcut }
            shortcuts.append(reference)
        }
    }

    func applicationDidChangeScreenParameters(_ notification: Notification) { apply() }

    func focus() {
        guard !testing, mode.editing else { return }
        if !NSApp.isActive {
            previous = NSWorkspace.shared.frontmostApplication
            NSApp.activate(ignoringOtherApps: true)
        }
        panel.makeKey()
        panel.makeFirstResponder(canvas)
    }

    // No Accessibility API or screen capture. Only inspect bounds of visible
    // ordinary windows belonging to the foreground app on the primary screen.
    private func covered() -> Bool {
        guard !testing, !mode.floating, mode.editing, !dialog, !canvas.dragging, NSEvent.pressedMouseButtons == 0,
              let screen = NSScreen.screens.first,
              let app = NSApp.isActive ? previous : NSWorkspace.shared.frontmostApplication,
              !app.isTerminated, !app.isHidden,
              let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly,.excludeDesktopElements], kCGNullWindowID) as? [[String:Any]] else { return false }
        let visible = screen.visibleFrame
        let target = CGRect(x: visible.minX, y: screen.frame.maxY-visible.maxY, width: visible.width, height: visible.height).insetBy(dx: 2, dy: 2)
        for window in windows where window[kCGWindowOwnerPID as String] as? Int32 == app.processIdentifier {
            guard window[kCGWindowLayer as String] as? Int == 0,
                  let bounds = window[kCGWindowBounds as String] as? NSDictionary,
                  let rect = CGRect(dictionaryRepresentation: bounds) else { continue }
            return rect.contains(target)
        }
        return false
    }

    private func apply() {
        guard let screen = NSScreen.screens.first else { panel.orderOut(nil); return }
        if covered() { mode.editing = false }
        let changed = canvas.editing != mode.editing
        panel.ignoresMouseEvents = !mode.editing
        panel.level = mode.level
        panel.setFrame(screen.frame, display: true)
        if changed || mode.hidden { canvas.edit(mode.editing, animate: !mode.hidden) }
        if testing { return }
        watcher?.invalidate()
        if mode.hidden { panel.orderOut(nil) } else { panel.orderFrontRegardless() }
        if mode.editing {
            if changed && NSEvent.pressedMouseButtons == 0 { focus() }
            if !mode.floating {
                watcher = Timer.scheduledTimer(withTimeInterval: 0.4, repeats: true) { [weak self] _ in
                    MainActor.assumeIsolated {
                        if let self, self.covered() { self.toggleEdit() }
                    }
                }
            }
        } else if changed {
            if NSApp.isActive { previous?.activate(options: []) }
            previous = nil
        }
    }

    @objc func toggleEdit() { mode.toggleEdit(); apply() }
    @objc func togglePlacement() { mode.togglePlacement(); apply() }
    @objc func toggleHide() { mode.toggleHide(); apply() }
    @objc private func quit() { NSApp.terminate(nil) }

    private var statusTitle: String {
        #if ISOLATED_DEMO
        return shortcuts.isEmpty ? "Lunaria Demo (shortcuts unavailable)" : "Lunaria Demo"
        #else
        return "Lunaria"
        #endif
    }

    @objc private func clicked(_ sender: NSStatusBarButton) {
        if NSApp.currentEvent?.type != .rightMouseUp && NSApp.currentEvent?.modifierFlags.contains(.control) != true {
            toggleEdit()
            return
        }
        let menu = NSMenu()
        menu.autoenablesItems = false
        func add(_ label: String, _ action: Selector, enabled: Bool = true, checked: Bool = false) {
            let item = menu.addItem(withTitle: label, action: action, keyEquivalent: "")
            item.target = self
            item.isEnabled = enabled
            item.state = checked ? .on : .off
        }
        add("Add Image…", #selector(choose), enabled: !mode.hidden)
        add(mode.editing ? "Finish editing   ⌃⌥L" : "Edit board   ⌃⌥L", #selector(toggleEdit), enabled: !mode.hidden)
        add(mode.floating ? "Return to desktop   ⌃⌥⇧L" : "Float above apps   ⌃⌥⇧L", #selector(togglePlacement), enabled: !mode.hidden)
        add("Hide Lunaria", #selector(toggleHide), checked: mode.hidden)
        #if !ISOLATED_DEMO
        let state = SMAppService.mainApp.status
        add(state == .requiresApproval ? "Start at login (Approval required)" : "Start at login",
            #selector(login), checked: state == .enabled || state == .requiresApproval)
        #endif
        menu.addItem(.separator())
        add("Quit", #selector(quit))
        menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.maxY), in: sender)
    }

    #if !ISOLATED_DEMO
    @objc private func login() {
        do {
            let service = SMAppService.mainApp
            if service.status == .enabled || service.status == .requiresApproval { try service.unregister() }
            else { try service.register() }
        } catch { report(error) }
    }

    #endif

    @objc private func choose() {
        guard !mode.hidden else { return }
        dialog = true
        let picker = NSOpenPanel()
        picker.allowsMultipleSelection = true
        let files = picker.runModal() == .OK ? picker.urls : []
        dialog = false
        if !files.isEmpty && !mode.editing { toggleEdit() }
        for file in files { enqueue(.file(file), at: nil) }
    }

    func enqueue(_ source: Source, at point: CGPoint?) {
        imports.async { [store] in
            let slow = DispatchWorkItem { [weak self] in
                MainActor.assumeIsolated {
                    guard let self, !self.notified else { return }
                    self.notified = true
                    self.status?.button?.title = "…"
                    self.status?.button?.toolTip = "Loading image…"
                }
            }
            DispatchQueue.main.asyncAfter(deadline: .now()+1, execute: slow)
            let result = Result { try store.add(source.read()) }
            slow.cancel()
            DispatchQueue.main.async {
                self.status?.button?.title = ""
                self.status?.button?.toolTip = self.statusTitle
                do {
                    let (name, raster) = try result.get()
                    self.canvas.insert(name, raster, at: point)
                } catch { self.report(error) }
            }
        }
    }

    func copySelection(cut: Bool) {
        guard let file = canvas.selected else { return }
        do {
            let request = CopyRequest(file: file, handle: try FileHandle(forReadingFrom: store.url(file)), cut: cut)
            if copying { pending = request } else { prepare(request) }
        } catch { report(error) }
    }

    private func prepare(_ request: CopyRequest) {
        copying = true
        DispatchQueue.global(qos: .userInitiated).async {
            let result = Result { try Raster.clipboardPNG(request.handle.readToEnd() ?? Data()) }
            DispatchQueue.main.async {
                if let next = self.pending {
                    self.pending = nil
                    self.prepare(next)
                    return
                }
                self.copying = false
                do {
                    let bytes = try result.get()
                    self.clipboard.clearContents()
                    guard self.clipboard.setData(bytes, forType: .png) else { throw BoardError.copyFailed }
                    if request.cut { self.remove(request.file) }
                } catch { self.report(error) }
            }
        }
    }

    func download(_ file: String) {
        guard let raster = canvas.rasters[file] else { return }
        do {
            #if ISOLATED_DEMO
            let folder = store.root.appendingPathComponent("Downloads", isDirectory: true)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            #else
            let folder = try FileManager.default.url(for: .downloadsDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
            #endif
            try store.download(file, type: raster.type, to: folder)
        } catch { report(error) }
    }

    func remove(_ file: String) {
        guard canvas.rasters.removeValue(forKey: file) != nil else { return }
        canvas.board.Images.removeAll { $0.File == file }
        if canvas.selected == file { canvas.selected = nil; canvas.finishDrag() }
        deleted.insert(file)
        canvas.needsDisplay = true
        persist()
    }

    func persist() {
        do {
            try store.save(canvas.board)
            for file in deleted {
                try FileManager.default.removeItem(at: store.url(file))
                deleted.remove(file)
            }
        } catch { report(error) }
    }

    private func report(_ error: Error) {
        if testing { testError = error; return }
        let wasDialog = dialog
        dialog = true
        NSAlert(error: error).runModal()
        dialog = wasDialog
    }
}
