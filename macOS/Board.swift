import AppKit
import ImageIO
import UniformTypeIdentifiers

// Windows v1 uses top-left coordinates, centres and clockwise degrees.
struct Record: Codable, Equatable {
    var File: String
    var X, Y, W, H, Angle: Double

    var valid: Bool {
        File.hasPrefix("image-") && File.count > 6 && File.utf8.dropFirst(6).allSatisfy { (48...57).contains($0) }
            && [X,Y,W,H,Angle].allSatisfy(\.isFinite) && W > 0 && H > 0
    }

    var center: CGPoint { CGPoint(x: X, y: Y) }
    var radians: Double { Angle * .pi / 180 }
    func world(_ x: Double, _ y: Double) -> CGPoint {
        CGPoint(x: X + x*cos(radians) - y*sin(radians), y: Y + x*sin(radians) + y*cos(radians))
    }
    var corners: [CGPoint] {
        [world(-W/2,-H/2), world(W/2,-H/2), world(W/2,H/2), world(-W/2,H/2)]
    }
    var handle: CGPoint { world(0, -H/2 - 32) }
    func contains(_ p: CGPoint) -> Bool {
        let x = p.x-X, y = p.y-Y
        return abs(x*cos(radians) + y*sin(radians)) <= W/2 && abs(y*cos(radians) - x*sin(radians)) <= H/2
    }
}

struct Drag {
    enum Kind { case move, rotate, resize(CGPoint) }
    let original: Record
    let start: CGPoint
    let kind: Kind

    func update(_ p: CGPoint) -> Record {
        var r = original
        switch kind {
        case .move:
            r.X += p.x-start.x
            r.Y += p.y-start.y
        case .rotate:
            let delta = atan2(p.y-r.Y, p.x-r.X) - atan2(start.y-r.Y, start.x-r.X)
            let angle = (r.Angle + delta*180 / .pi + 360).truncatingRemainder(dividingBy: 360)
            let snap = (angle/90).rounded()*90
            r.Angle = abs(angle-snap) <= 6 ? snap.truncatingRemainder(dividingBy: 360) : angle
        case .resize(let anchor):
            let x = start.x-anchor.x, y = start.y-anchor.y
            guard x*x+y*y > 0 else { return r }
            let ratio = ((p.x-anchor.x)*x + (p.y-anchor.y)*y)/(x*x+y*y)
            let scale = max(24/r.W, 24/r.H, ratio)
            r.W *= scale
            r.H *= scale
            r.X = anchor.x + (r.X-anchor.x)*scale
            r.Y = anchor.y + (r.Y-anchor.y)*scale
        }
        return r
    }
}

struct Board: Codable, Equatable {
    var Version = 1
    var Images: [Record] = []
    func validate() throws {
        guard Version == 1, Images.allSatisfy(\.valid), Set(Images.map(\.File)).count == Images.count else {
            throw BoardError.invalidBoard
        }
    }
}

enum BoardError: LocalizedError {
    case invalidBoard, invalidImage, alreadyRunning, shortcut, copyFailed
    var errorDescription: String? {
        switch self {
        case .invalidBoard: return "Invalid or unsupported board. Saved files were not replaced."
        case .invalidImage: return "Cannot decode this image. Use a supported image up to 40 megapixels."
        case .alreadyRunning: return "Another instance has this board open."
        case .shortcut: return "Both Control-Option-L shortcuts must be available."
        case .copyFailed: return "Could not copy the image."
        }
    }
}

struct Raster {
    let image: CGImage
    let size: CGSize
    let type: UTType

    init(_ bytes: Data, preview: Bool = true) throws {
        guard let source = CGImageSourceCreateWithData(bytes as CFData, nil),
              let id = CGImageSourceGetType(source), let type = UTType(id as String),
              type.conforms(to: .image) else { throw BoardError.invalidImage }
        let index = CGImageSourceGetPrimaryImageIndex(source)
        guard let info = CGImageSourceCopyPropertiesAtIndex(source, index, nil) as? [CFString:Any],
              let w = info[kCGImagePropertyPixelWidth] as? Int,
              let h = info[kCGImagePropertyPixelHeight] as? Int,
              w > 0, h > 0, w <= 40_000_000/h else { throw BoardError.invalidImage }
        let rotated = (info[kCGImagePropertyOrientation] as? Int ?? 1) >= 5
        let size = CGSize(width: rotated ? h : w, height: rotated ? w : h)
        let scale = preview ? min(1, 1056/size.width, 594/size.height) : 1
        let options: [CFString:Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: max(1, Int((Double(max(w,h)) * scale).rounded()))
        ]
        guard let image = CGImageSourceCreateThumbnailAtIndex(source, index, options as CFDictionary),
              CGImageSourceGetStatusAtIndex(source, index) == .statusComplete else { throw BoardError.invalidImage }
        self.image = image
        self.type = type
        self.size = size
    }

    static func clipboardPNG(_ bytes: Data) throws -> Data {
        if bytes.starts(with: [137,80,78,71,13,10,26,10]) { return bytes }
        let full = try Raster(bytes, preview: false)
        guard let png = NSBitmapImageRep(cgImage: full.image).representation(using: .png, properties: [:]) else {
            throw BoardError.copyFailed
        }
        return png
    }
}

struct Store {
    let root: URL
    var metadata: URL { root.appendingPathComponent("board.json") }
    var images: URL { root.appendingPathComponent("images", isDirectory: true) }
    func url(_ name: String) -> URL { images.appendingPathComponent(name) }

    func restore() throws -> (Board, [String: Raster]) {
        let bytes: Data
        do { bytes = try Data(contentsOf: metadata) }
        catch CocoaError.fileReadNoSuchFile { return (Board(), [:]) }
        let board = try JSONDecoder().decode(Board.self, from: bytes)
        try board.validate()
        var decoded = [String: Raster]()
        for r in board.Images { decoded[r.File] = try Raster(Data(contentsOf: url(r.File))) }
        return (board, decoded)
    }

    func save(_ board: Board) throws {
        try board.validate()
        try JSONEncoder().encode(board).write(to: metadata, options: .atomic)
    }

    func add(_ bytes: Data) throws -> (String, Raster) {
        let raster = try Raster(bytes)
        try FileManager.default.createDirectory(at: images, withIntermediateDirectories: true)
        let name = "image-\(UInt64.random(in: 1...UInt64.max))"
        try bytes.write(to: url(name), options: .withoutOverwriting)
        return (name, raster)
    }

    func download(_ file: String, type: UTType, to folder: URL) throws {
        let bytes = try Data(contentsOf: url(file))
        let ext = type.preferredFilenameExtension ?? "img"
        for i in 0...9999 {
            let name = i == 0 ? "Lunaria" : "Lunaria (\(i))"
            do {
                try bytes.write(to: folder.appendingPathComponent(name).appendingPathExtension(ext), options: .withoutOverwriting)
                return
            } catch CocoaError.fileWriteFileExists { continue }
        }
        throw CocoaError(.fileWriteFileExists)
    }
}
