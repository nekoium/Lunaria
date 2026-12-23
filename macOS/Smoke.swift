import AppKit
import ImageIO
import UniformTypeIdentifiers

private struct Failure: LocalizedError {
    let line: Int
    var errorDescription: String? { "check at Smoke.swift:\(line)" }
}

@MainActor
func smokeTest() throws {
    func check(_ condition: Bool, line: Int = #line) throws {
        guard condition else { throw Failure(line: line) }
    }
    func wait(_ condition: () -> Bool, line: Int = #line) throws {
        let deadline = Date().addingTimeInterval(8)
        while !condition(), Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        try check(condition(), line: line)
    }
    let fm = FileManager.default
    let root = fm.temporaryDirectory.appendingPathComponent("lunaria-\(UUID().uuidString)", isDirectory: true)
    try fm.createDirectory(at: root, withIntermediateDirectories: false)
    defer { try? fm.removeItem(at: root) }
    let store = Store(root: root)
    try check(try store.restore().0 == Board())
    let controller = Controller(store: store, testing: true)
    let canvas = controller.canvas, panel = controller.panel
    try check(!panel.isVisible && panel.ignoresMouseEvents)
    controller.toggleEdit()
    try check(!panel.ignoresMouseEvents && canvas.editing && panel.level.rawValue < 0)
    controller.togglePlacement()
    try check(canvas.editing && panel.level == .floating)
    controller.toggleHide()
    controller.toggleEdit()
    controller.togglePlacement()
    try check(!canvas.editing && panel.ignoresMouseEvents && panel.level == .floating)
    controller.toggleHide()
    try check(!canvas.editing && panel.level == .floating)
    controller.togglePlacement()
    try check(panel.level.rawValue < Int(CGWindowLevelForKey(.desktopIconWindow)))
    print("PASS hidden panel: desktop, floating, editing, temporary hide")

    let context = CGContext(data: nil, width: 160, height: 80, bitsPerComponent: 8, bytesPerRow: 0,
                            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    context.setFillColor(NSColor.systemBlue.cgColor)
    context.fill(CGRect(x: 0, y: 0, width: 160, height: 80))
    let rep = NSBitmapImageRep(cgImage: context.makeImage()!)
    let png = rep.representation(using: .png, properties: [:])!
    let jpg = rep.representation(using: .jpeg, properties: [:])!
    for format in [NSBitmapImageRep.FileType.tiff, .bmp, .gif] {
        guard let bytes = rep.representation(using: format, properties: [:]) else { throw Failure(line: #line) }
        try check(try Raster(bytes).size == CGSize(width: 160, height: 80))
    }
    let heic = NSMutableData()
    if let writer = CGImageDestinationCreateWithData(heic, UTType.heic.identifier as CFString, 1, nil) {
        CGImageDestinationAddImage(writer, context.makeImage()!, nil)
        if CGImageDestinationFinalize(writer) {
            try check(try Raster(heic as Data).size == CGSize(width: 160, height: 80))
            print("PASS synthetic HEIC round trip")
        } else { print("SKIP system HEIC encoder unavailable") }
    } else { print("SKIP system HEIC encoder unavailable") }
    for path in CommandLine.arguments.dropFirst(2) {
        let bytes = try Data(contentsOf: URL(fileURLWithPath: path))
        let raster = try Raster(bytes)
        try check(raster.size == CGSize(width: 4, height: 2))
        let pixel = NSBitmapImageRep(cgImage: raster.image).colorAt(x: 0, y: 0)?.usingColorSpace(.sRGB)
        try check((pixel?.redComponent ?? 0) > 0.8 && (pixel?.greenComponent ?? 1) < 0.25)
    }
    try check((try? Raster(Data([0,1,2]))) == nil)
    print("PASS still and first-frame decoding, \(CommandLine.arguments.count - 2) external fixtures, invalid bytes")
    let file = root.appendingPathComponent("fixture.jpg")
    try png.write(to: file)
    controller.toggleEdit()
    controller.enqueue(.file(file), at: CGPoint(x: 200, y: 200))
    controller.toggleHide()
    try wait { canvas.board.Images.count == 1 }
    try fm.removeItem(at: file)
    try check(!canvas.editing && !panel.isVisible)
    controller.toggleHide()
    controller.toggleEdit()
    let first = canvas.board.Images[0]
    try check(first.W == 160 && first.H == 80)
    canvas.begin(first.center)
    controller.enqueue(.bytes(jpg), at: CGPoint(x: 500, y: 500))
    try wait { canvas.board.Images.count == 2 }
    canvas.move(CGPoint(x: 250, y: 210))
    canvas.finishDrag()
    try check(canvas.board.Images[0].X == 250 && canvas.selected == first.File)
    let moved = canvas.board.Images[0]
    canvas.begin(moved.corners[2])
    canvas.move(moved.world(160,80))
    canvas.finishDrag()
    let resized = canvas.board.Images[0]
    try check(resized.W == 240 && resized.H == 120 && resized.corners[0] == moved.corners[0])
    canvas.begin(resized.handle)
    canvas.move(resized.world(90,2))
    canvas.finishDrag()
    try check(canvas.board.Images[0].Angle == 90)
    canvas.begin(resized.center)
    canvas.finishDrag()
    try check(canvas.board.Images.last?.File == first.File)
    let restored = try store.restore()
    try check(restored.0 == canvas.board && restored.1.count == 2)
    let bitmap = canvas.bitmapImageRepForCachingDisplay(in: canvas.bounds)!
    canvas.cacheDisplay(in: canvas.bounds, to: bitmap)
    try check(bitmap.colorAt(x: Int(resized.X)*bitmap.pixelsWide/Int(canvas.bounds.width),
                             y: Int(resized.Y)*bitmap.pixelsHigh/Int(canvas.bounds.height))?.alphaComponent ?? 0 > 0.9)
    print("PASS async import, drag isolation, resize, snap, ordering, offscreen render, restart")

    try store.download(first.File, type: .png, to: root)
    try store.download(first.File, type: .png, to: root)
    try check(try Data(contentsOf: root.appendingPathComponent("Lunaria (1).png")) == png)
    let second = canvas.board.Images[0].File
    canvas.selected = second
    controller.copySelection(cut: true)
    canvas.selected = first.File
    controller.copySelection(cut: true)
    canvas.selected = second
    try wait { controller.testClipboard != nil }
    try check(controller.testClipboard == png && canvas.selected == second)
    try check(!fm.fileExists(atPath: store.url(first.File).path) && canvas.board.Images.count == 1)
    controller.testClipboard = nil
    controller.copySelection(cut: false)
    try wait { controller.testClipboard != nil }
    try check(try Raster(controller.testClipboard!).size == CGSize(width: first.W, height: first.H))
    try check(controller.testError == nil && !panel.isVisible)
    print("PASS collision-safe download, latest cut, PNG pass-through, JPEG conversion, exact deletion")

    let v1 = Data(#"{"Version":1,"Images":[{"File":"image-42","X":25,"Y":60,"W":32,"H":80,"Angle":33}]}"#.utf8)
    try png.write(to: store.url("image-42"))
    try v1.write(to: store.metadata)
    let windows = try store.restore().0
    try check(windows.Images[0].Angle == 33)
    var broken = windows
    broken.Images[0].File = "../outside"
    do { try store.save(broken); throw Failure(line: #line) } catch BoardError.invalidBoard {}
    var duplicate = windows
    duplicate.Images.append(windows.Images[0])
    do { try store.save(duplicate); throw Failure(line: #line) } catch BoardError.invalidBoard {}
    try check(try Data(contentsOf: store.metadata) == v1)
    try fm.removeItem(at: store.url("image-42"))
    try check((try? store.restore()) == nil)
    try Data("bad".utf8).write(to: store.metadata)
    try check((try? store.restore()) == nil)
    try check(try Data(contentsOf: store.metadata) == Data("bad".utf8))
    print("PASS Windows v1 fixture, invalid save, missing image, corrupt metadata preserved")
}
