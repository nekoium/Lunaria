import AppKit
import Carbon.HIToolbox

// A destination callback fixture, not a system drag or a mouse event tap.
@MainActor
private final class Drop: NSObject, NSDraggingInfo {
    let draggingDestinationWindow: NSWindow?
    let draggingPasteboard = NSPasteboard.withUniqueName()
    var draggingSourceOperationMask: NSDragOperation = .copy
    let draggingLocation: NSPoint
    var draggedImageLocation: NSPoint { draggingLocation }
    nonisolated var draggedImage: NSImage? { nil }
    var draggingSource: Any? { nil }
    var draggingSequenceNumber: Int { 1 }
    var draggingFormation: NSDraggingFormation = .none
    var animatesToDestination = false
    var numberOfValidItemsForDrop = 1
    var springLoadingHighlight: NSSpringLoadingHighlight { .none }
    init(_ canvas: Canvas, at point: CGPoint) {
        draggingDestinationWindow = canvas.window
        draggingLocation = canvas.convert(point, to: nil)
    }
    func slideDraggedImage(to screenPoint: NSPoint) {}
    func resetSpringLoading() {}
    func enumerateDraggingItems(options: NSDraggingItemEnumerationOptions, for view: NSView?,
                                classes: [AnyClass], searchOptions: [NSPasteboard.ReadingOptionKey: Any] = [:],
                                using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {}
}

@MainActor
func interactionSmoke(_ controller: Controller, file: URL, png: Data) throws {
    let canvas = controller.canvas, panel = controller.panel, pasteboard = controller.clipboard
    struct Failed: LocalizedError {
        let line: Int
        var errorDescription: String? { "interaction check at line \(line)" }
    }
    func expect(_ ok: Bool, line: Int = #line) throws {
        guard ok, !panel.isVisible, !panel.isKeyWindow, controller.testError == nil else { throw Failed(line: line) }
    }
    func wait(_ condition: () -> Bool, line: Int = #line) throws {
        let limit = Date().addingTimeInterval(5)
        while !condition(), Date() < limit { RunLoop.current.run(until: Date().addingTimeInterval(0.01)) }
        try expect(condition(), line: line)
    }
    func hotkey(_ id: UInt32) throws {
        var event: EventRef?
        try expect(CreateEvent(nil, OSType(kEventClassKeyboard), UInt32(kEventHotKeyPressed), 0, 0, &event) == noErr)
        defer { ReleaseEvent(event) }
        var key = EventHotKeyID(signature: 0x4c554e41, id: id)
        try expect(SetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID),
                                     MemoryLayout<EventHotKeyID>.size, &key) == noErr)
        try expect(SendEventToEventTarget(event, GetApplicationEventTarget()) == noErr)
    }
    func key(_ code: UInt16, _ chars: String, _ flags: NSEvent.ModifierFlags = []) throws {
        let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags, timestamp: 0,
                                    windowNumber: panel.windowNumber, context: nil, characters: chars,
                                    charactersIgnoringModifiers: chars, isARepeat: false, keyCode: code)!
        if flags.isEmpty { canvas.keyDown(with: event) }
        else { try expect(panel.performKeyEquivalent(with: event)) }
    }
    func mouse(_ type: NSEvent.EventType, _ point: CGPoint) {
        let event = NSEvent.mouseEvent(with: type, location: canvas.convert(point, to: nil), modifierFlags: [],
                                       timestamp: 0, windowNumber: panel.windowNumber, context: nil,
                                       eventNumber: 1, clickCount: 1, pressure: 1)!
        switch type {
        case .leftMouseDown: canvas.mouseDown(with: event)
        case .leftMouseDragged: canvas.mouseDragged(with: event)
        default: canvas.mouseUp(with: event)
        }
    }
    NSApp.delegate = controller
    defer { NSApp.delegate = nil }
    try controller.registerShortcuts()
    try hotkey(2)
    try wait { panel.level == .floating }
    try expect(panel.ignoresMouseEvents && !panel.canBecomeKey)
    try hotkey(1)
    try wait { canvas.editing }
    try expect(panel.canBecomeKey && !panel.ignoresMouseEvents && panel.makeFirstResponder(canvas))
    try hotkey(2)
    try wait { panel.level.rawValue == Int(CGWindowLevelForKey(.desktopIconWindow)) + 1 }
    try expect(canvas.editing && panel.level.rawValue < NSWindow.Level.normal.rawValue)
    print("PASS local Carbon hotkey dispatch, hidden NSPanel levels and mouse/key policy")

    let p = CGPoint(x: 180, y: 160)
    let drop = Drop(canvas, at: p)
    defer { drop.draggingPasteboard.releaseGlobally() }
    try expect(drop.draggingPasteboard.writeObjects([file as NSURL]))
    drop.draggingSourceOperationMask = .move
    try expect(canvas.draggingEntered(drop).isEmpty && !canvas.performDragOperation(drop))
    drop.draggingSourceOperationMask = .copy
    try expect(canvas.draggingEntered(drop) == .copy && canvas.performDragOperation(drop))
    try wait { canvas.board.Images.count == 1 }
    try expect(canvas.board.Images[0].center == p)
    let moved = CGPoint(x: 260, y: 230)
    mouse(.leftMouseDown, p)
    mouse(.leftMouseDragged, moved)
    mouse(.leftMouseUp, moved)
    try expect(try controller.store.restore().0.Images[0].center == moved)
    try key(8, "c", .command)
    try wait { pasteboard.data(forType: .png) == png }
    try expect(pasteboard.data(forType: .fileURL) == nil)
    try key(9, "v", .command)
    try wait { canvas.board.Images.count == 2 }
    try expect(canvas.board.Images.last?.center == CGPoint(x: 80, y: 40))
    try key(7, "x", .command)
    try wait { canvas.board.Images.count == 1 }
    try expect(pasteboard.data(forType: .png) == png)
    mouse(.leftMouseDown, moved)
    mouse(.leftMouseUp, moved)
    try key(51, "\u{7f}")
    try expect(try controller.store.restore().0.Images.isEmpty)
    try key(48, "\t", .control)
    try expect(!canvas.editing && panel.ignoresMouseEvents && !canvas.performDragOperation(drop))
    try hotkey(1)
    try wait { canvas.editing }
    try key(53, "\u{1b}")
    try expect(!canvas.editing && panel.ignoresMouseEvents)
    pasteboard.clearContents()
    print("PASS private file drop callback, NSEvent move/save, panel Cmd-C/V/X, Delete, Ctrl-Tab and Esc")
}
