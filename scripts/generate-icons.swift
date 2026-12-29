import AppKit
import Foundation

guard CommandLine.arguments.count >= 2 else {
    fputs("Usage: generate-icons.swift <output-1024-png>\n", stderr)
    exit(1)
}

let outputPath = CommandLine.arguments[1]
let size: CGFloat = 1024

guard let rep = NSBitmapImageRep(
    bitmapDataPlanes: nil,
    pixelsWide: Int(size),
    pixelsHigh: Int(size),
    bitsPerSample: 8,
    samplesPerPixel: 4,
    hasAlpha: true,
    isPlanar: false,
    colorSpaceName: .deviceRGB,
    bytesPerRow: 0,
    bitsPerPixel: 0
) else {
    fputs("Failed to create bitmap rep\n", stderr)
    exit(1)
}

NSGraphicsContext.saveGraphicsState()
guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else {
    fputs("Failed to create graphics context\n", stderr)
    exit(1)
}
NSGraphicsContext.current = ctx
let cg = ctx.cgContext

// Clear background (macOS icon margin ~10%)
cg.clear(CGRect(x: 0, y: 0, width: size, height: size))

let inset: CGFloat = 96
let iconRect = CGRect(x: inset, y: inset, width: size - inset * 2, height: size - inset * 2)
let cornerRadius: CGFloat = 188
let squircle = NSBezierPath(roundedRect: iconRect, xRadius: cornerRadius, yRadius: cornerRadius)

// Soft drop shadow
cg.saveGState()
cg.setShadow(offset: CGSize(width: 0, height: -18), blur: 36, color: NSColor(calibratedWhite: 0, alpha: 0.28).cgColor)
NSColor(calibratedRed: 0.14, green: 0.36, blue: 0.88, alpha: 1.0).setFill()
squircle.fill()
cg.restoreGState()

// Clip to rounded icon body and draw deep blue-indigo gradient
cg.saveGState()
squircle.addClip()
let colors = [
    NSColor(calibratedRed: 0.08, green: 0.14, blue: 0.34, alpha: 1.0).cgColor,
    NSColor(calibratedRed: 0.15, green: 0.36, blue: 0.82, alpha: 1.0).cgColor,
    NSColor(calibratedRed: 0.24, green: 0.56, blue: 0.96, alpha: 1.0).cgColor,
] as CFArray
let colorSpace = CGColorSpaceCreateDeviceRGB()
if let grad = CGGradient(colorsSpace: colorSpace, colors: colors, locations: [0.0, 0.58, 1.0]) {
    cg.drawLinearGradient(
        grad,
        start: CGPoint(x: iconRect.minX, y: iconRect.minY),
        end: CGPoint(x: iconRect.maxX, y: iconRect.maxY),
        options: []
    )
}

// Subtle top highlight glow
let glowColors = [
    NSColor(calibratedWhite: 1.0, alpha: 0.24).cgColor,
    NSColor(calibratedWhite: 1.0, alpha: 0.0).cgColor,
] as CFArray
if let radial = CGGradient(colorsSpace: colorSpace, colors: glowColors, locations: [0.0, 1.0]) {
    let center = CGPoint(x: size * 0.5, y: size * 0.82)
    cg.drawRadialGradient(radial, startCenter: center, startRadius: 0, endCenter: center, endRadius: 460, options: [])
}
cg.restoreGState()

// Crisp inner hairline border
NSColor(calibratedWhite: 1.0, alpha: 0.22).setStroke()
let borderRect = iconRect.insetBy(dx: 3, dy: 3)
let borderPath = NSBezierPath(roundedRect: borderRect, xRadius: cornerRadius - 3, yRadius: cornerRadius - 3)
borderPath.lineWidth = 6
borderPath.stroke()

// Center 4-point Gemini spark (clean geometric curves)
let cx = size * 0.5
let cy = size * 0.5
let outerR: CGFloat = 250
let innerR: CGFloat = 68

let star = NSBezierPath()
star.move(to: CGPoint(x: cx, y: cy + outerR))
star.curve(to: CGPoint(x: cx + outerR, y: cy),
           controlPoint1: CGPoint(x: cx + innerR * 0.25, y: cy + innerR * 1.1),
           controlPoint2: CGPoint(x: cx + innerR * 1.1, y: cy + innerR * 0.25))
star.curve(to: CGPoint(x: cx, y: cy - outerR),
           controlPoint1: CGPoint(x: cx + innerR * 1.1, y: cy - innerR * 0.25),
           controlPoint2: CGPoint(x: cx + innerR * 0.25, y: cy - innerR * 1.1))
star.curve(to: CGPoint(x: cx - outerR, y: cy),
           controlPoint1: CGPoint(x: cx - innerR * 0.25, y: cy - innerR * 1.1),
           controlPoint2: CGPoint(x: cx - innerR * 1.1, y: cy - innerR * 0.25))
star.curve(to: CGPoint(x: cx, y: cy + outerR),
           controlPoint1: CGPoint(x: cx - innerR * 1.1, y: cy + innerR * 0.25),
           controlPoint2: CGPoint(x: cx - innerR * 0.25, y: cy + innerR * 1.1))
star.close()

cg.saveGState()
cg.setShadow(offset: CGSize(width: 0, height: -8), blur: 24, color: NSColor(calibratedRed: 0.04, green: 0.10, blue: 0.28, alpha: 0.35).cgColor)
NSColor.white.setFill()
star.fill()
cg.restoreGState()

// Subtle secondary accent dot (top-right) representing bridge/connection
let dotCenter = CGPoint(x: cx + 190, y: cy + 190)
let dotR: CGFloat = 34
let dotPath = NSBezierPath(ovalIn: CGRect(x: dotCenter.x - dotR, y: dotCenter.y - dotR, width: dotR * 2, height: dotR * 2))
NSColor(calibratedRed: 0.72, green: 0.90, blue: 1.0, alpha: 0.92).setFill()
dotPath.fill()

NSGraphicsContext.restoreGraphicsState()

guard let pngData = rep.representation(using: .png, properties: [:]) else {
    fputs("Failed to encode PNG\n", stderr)
    exit(1)
}

let outURL = URL(fileURLWithPath: outputPath)
try FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
try pngData.write(to: outURL)
