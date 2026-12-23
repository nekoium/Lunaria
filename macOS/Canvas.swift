import AppKit

final class BoardPanel: NSPanel {
    override var canBecomeKey: Bool { !ignoresMouseEvents }
    override var canBecomeMain: Bool { false }
}

final class Canvas: NSView {
    var board = Board()
    var rasters = [String: Raster]()
    var selected: String? { didSet { needsDisplay = true } }
    private var drag: Drag?
    private var fade: Timer?
    private var opacity = 0.0
    private(set) var editing = false
    weak var controller: Controller?
    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { editing }
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { editing }
    var dragging: Bool { drag != nil }

    func edit(_ enabled: Bool, animate: Bool) {
        if !enabled { finishDrag(); selected = nil }
        editing = enabled
        needsDisplay = true
        fade?.invalidate()
        let target = enabled ? 144.0/255 : 0
        guard animate, !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion else {
            opacity = target
            return
        }
        let from = opacity, start = CACurrentMediaTime()
        fade = Timer.scheduledTimer(withTimeInterval: 1/60, repeats: true) { [weak self] timer in
            let t = min(1, (CACurrentMediaTime()-start)/(enabled ? 0.15 : 0.09))
            self?.opacity = target + (from-target)*(1-t)*(1-t)
            self?.needsDisplay = true
            if t == 1 || self == nil { timer.invalidate() }
        }
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let context = NSGraphicsContext.current?.cgContext else { return }
        context.clear(dirtyRect)
        NSColor(srgbRed: 232/255, green: 235/255, blue: 245/255, alpha: opacity).setFill()
        bounds.fill()
        context.interpolationQuality = .high
        for r in board.Images {
            guard let image = rasters[r.File]?.image else { continue }
            context.saveGState()
            context.translateBy(x: r.X, y: r.Y)
            context.rotate(by: r.radians)
            context.scaleBy(x: 1, y: -1)
            context.draw(image, in: CGRect(x: -r.W/2, y: -r.H/2, width: r.W, height: r.H))
            context.restoreGState()
        }
        guard editing, let r = board.Images.first(where: { $0.File == selected }) else { return }
        let outline = NSBezierPath()
        for (i, p) in r.corners.enumerated() {
            if i == 0 { outline.move(to: p) } else { outline.line(to: p) }
        }
        outline.close()
        outline.move(to: r.world(0,-r.H/2))
        outline.line(to: r.handle)
        NSColor.controlAccentColor.setStroke()
        outline.lineWidth = 2
        outline.stroke()
        NSColor.white.setFill()
        for p in r.corners + [r.handle] {
            let dot = NSBezierPath(ovalIn: NSRect(x: p.x-6, y: p.y-6, width: 12, height: 12))
            dot.fill()
            dot.lineWidth = 2
            dot.stroke()
        }
    }

    func insert(_ name: String, _ raster: Raster, at point: CGPoint?) {
        let offset = CGFloat(board.Images.count % 5)*24
        let scale = min(1, bounds.width*0.55/raster.size.width, bounds.height*0.55/raster.size.height)
        let w = raster.size.width*scale, h = raster.size.height*scale
        let x = min(bounds.width-w/2, max(w/2, point?.x ?? bounds.midX+offset))
        let y = min(bounds.height-h/2, max(h/2, point?.y ?? bounds.midY+offset))
        rasters[name] = raster
        board.Images.append(Record(File: name, X: x, Y: y, W: w, H: h, Angle: 0))
        if editing && !dragging { selected = name }
        needsDisplay = true
        controller?.persist()
    }

    func begin(_ p: CGPoint) {
        guard editing else { return }
        func near(_ q: CGPoint) -> Bool { hypot(p.x-q.x, p.y-q.y) <= 12 }
        if let r = board.Images.first(where: { $0.File == selected }) {
            if near(r.handle) {
                drag = Drag(original: r, start: p, kind: .rotate)
                return
            }
            if let i = r.corners.firstIndex(where: near) {
                drag = Drag(original: r, start: p, kind: .resize(r.corners[(i+2)%4]))
                return
            }
        }
        selected = nil
        guard let i = board.Images.lastIndex(where: { $0.contains(p) }) else { return }
        let r = board.Images.remove(at: i)
        board.Images.append(r)
        selected = r.File
        drag = Drag(original: r, start: p, kind: .move)
        if i != board.Images.count-1 { controller?.persist() }
    }

    func move(_ p: CGPoint) {
        guard let drag, let i = board.Images.firstIndex(where: { $0.File == drag.original.File }) else { return }
        board.Images[i] = drag.update(p)
        needsDisplay = true
    }

    func finishDrag() {
        guard drag != nil else { return }
        drag = nil
        controller?.persist()
    }

    override func mouseDown(with event: NSEvent) {
        controller?.focus()
        begin(convert(event.locationInWindow, from: nil))
    }
    override func mouseDragged(with event: NSEvent) { move(convert(event.locationInWindow, from: nil)) }
    override func mouseUp(with event: NSEvent) { finishDrag() }
    override func rightMouseDown(with event: NSEvent) {
        let p = convert(event.locationInWindow, from: nil)
        guard editing, let r = board.Images.last(where: { $0.contains(p) }) else { return }
        selected = r.File
        let menu = NSMenu()
        let item = menu.addItem(withTitle: "Download", action: #selector(download), keyEquivalent: "")
        item.target = self
        item.representedObject = r.File
        NSMenu.popUpContextMenu(menu, with: event, for: self)
    }
    @objc private func download(_ sender: NSMenuItem) {
        if let file = sender.representedObject as? String { controller?.download(file) }
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard editing else { return false }
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if flags == .command {
            switch event.charactersIgnoringModifiers?.lowercased() {
            case "v":
                guard let controller else { return false }
                return receive(controller.clipboard, at: controller.pasteLocation())
            case "c": controller?.copySelection(cut: false); return true
            case "x": controller?.copySelection(cut: true); return true
            default: break
            }
        }
        if flags == .control && event.keyCode == 48 { controller?.toggleEdit(); return true }
        return super.performKeyEquivalent(with: event)
    }
    override func keyDown(with event: NSEvent) {
        guard editing else { return }
        switch event.keyCode {
        case 53: controller?.toggleEdit()
        case 51,117: if let selected { controller?.remove(selected) }
        default: super.keyDown(with: event)
        }
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
        guard editing, sender.draggingSourceOperationMask.contains(.copy),
              sender.draggingPasteboard.availableType(from: [.fileURL, .png, .tiff]) != nil else { return [] }
        return .copy
    }
    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        guard draggingEntered(sender) == .copy else { return false }
        let result = receive(sender.draggingPasteboard, at: convert(sender.draggingLocation, from: nil))
        DispatchQueue.main.async { self.controller?.focus() }
        return result
    }
    private func receive(_ pasteboard: NSPasteboard, at p: CGPoint) -> Bool {
        if let files = pasteboard.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly:true]) as? [URL], !files.isEmpty {
            for url in files { controller?.enqueue(.file(url), at: p) }
            return true
        }
        if let data = pasteboard.data(forType: .png) ?? pasteboard.data(forType: .tiff) {
            controller?.enqueue(.bytes(data), at: p)
            return true
        }
        return false
    }
}
