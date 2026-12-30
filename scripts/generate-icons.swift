import AppKit
import Foundation

guard CommandLine.arguments.count >= 2 else {
    fputs("Usage: generate-icons.swift <output-1024-png>\n", stderr)
    exit(1)
}

let outputPath = CommandLine.arguments[1]
let size: CGFloat = 1024

// Minimal SVG path parser supporting M/m, L/l, H/h, V/v, C/c, A/a, Z/z for exact ACP ribbon & star rendering.
func cgPathFromSVG(_ d: String) -> CGMutablePath {
    let path = CGMutablePath()
    let chars = Array(d)
    let n = chars.count
    var idx = 0

    func skipSep() {
        while idx < n {
            let c = chars[idx]
            if c == " " || c == "," || c == "\n" || c == "\r" || c == "\t" {
                idx += 1
            } else {
                break
            }
        }
    }

    func hasNumber() -> Bool {
        skipSep()
        if idx >= n { return false }
        let c = chars[idx]
        return (c >= "0" && c <= "9") || c == "-" || c == "+" || c == "."
    }

    func nextNumber() -> CGFloat {
        skipSep()
        let start = idx
        if idx < n && (chars[idx] == "-" || chars[idx] == "+") { idx += 1 }
        var seenDot = false
        while idx < n {
            let c = chars[idx]
            if c >= "0" && c <= "9" {
                idx += 1
            } else if c == "." && !seenDot {
                seenDot = true
                idx += 1
            } else {
                break
            }
        }
        return CGFloat(Double(String(chars[start..<idx])) ?? 0)
    }

    func nextFlag() -> Int {
        skipSep()
        if idx < n && (chars[idx] == "0" || chars[idx] == "1") {
            let v = chars[idx] == "1" ? 1 : 0
            idx += 1
            return v
        }
        return Int(nextNumber())
    }

    // SVG elliptical arc (rx, ry, rotDeg, largeArc, sweep, x, y) -> CGPath circular/elliptical arc
    func addSVGArc(x1: CGFloat, y1: CGFloat, rxIn: CGFloat, ryIn: CGFloat, rotDeg: CGFloat, largeArc: Int, sweep: Int, x2: CGFloat, y2: CGFloat) {
        if abs(x1 - x2) < 1e-6 && abs(y1 - y2) < 1e-6 { return }
        var rx = abs(rxIn), ry = abs(ryIn)
        if rx < 1e-6 || ry < 1e-6 {
            path.addLine(to: CGPoint(x: x2, y: y2))
            return
        }
        let phi = rotDeg * .pi / 180.0
        let cosP = cos(phi), sinP = sin(phi)
        let dx2 = (x1 - x2) / 2.0, dy2 = (y1 - y2) / 2.0
        let x1p = cosP * dx2 + sinP * dy2
        let y1p = -sinP * dx2 + cosP * dy2

        let rxSq = rx * rx, rySq = ry * ry
        let x1pSq = x1p * x1p, y1pSq = y1p * y1p
        let lambda = x1pSq / rxSq + y1pSq / rySq
        if lambda > 1.0 {
            let s = sqrt(lambda)
            rx *= s; ry *= s
        }

        let rx2 = rx * rx, ry2 = ry * ry
        let num = max(0, rx2 * ry2 - rx2 * y1pSq - ry2 * x1pSq)
        let den = rx2 * y1pSq + ry2 * x1pSq
        let coef = (largeArc == sweep ? -1.0 : 1.0) * sqrt(num / max(den, 1e-12))
        let cxp = coef * (rx * y1p / ry)
        let cyp = coef * (-ry * x1p / rx)

        let cx = cosP * cxp - sinP * cyp + (x1 + x2) / 2.0
        let cy = sinP * cxp + cosP * cyp + (y1 + y2) / 2.0

        func vecAngle(_ ux: CGFloat, _ uy: CGFloat, _ vx: CGFloat, _ vy: CGFloat) -> CGFloat {
            let dot = ux * vx + uy * vy
            let len = sqrt(ux * ux + uy * uy) * sqrt(vx * vx + vy * vy)
            var ang = acos(max(-1.0, min(1.0, dot / max(len, 1e-12))))
            if ux * vy - uy * vx < 0 { ang = -ang }
            return ang
        }

        let ux = (x1p - cxp) / rx, uy = (y1p - cyp) / ry
        let vx = (-x1p - cxp) / rx, vy = (-y1p - cyp) / ry
        let theta1 = vecAngle(1, 0, ux, uy)
        var dTheta = vecAngle(ux, uy, vx, vy)
        if sweep == 0 && dTheta > 0 { dTheta -= 2 * .pi }
        if sweep == 1 && dTheta < 0 { dTheta += 2 * .pi }

        // Approximate arc with cubic segments (at most 45 deg each)
        let segs = max(1, Int(ceil(abs(dTheta) / (.pi / 4.0))))
        let delta = dTheta / CGFloat(segs)
        let alpha = (4.0 / 3.0) * tan(delta / 4.0)
        var t = theta1
        for _ in 0..<segs {
            let t2 = t + delta
            let cosT1 = cos(t), sinT1 = sin(t)
            let cosT2 = cos(t2), sinT2 = sin(t2)
            let p1x = cosT1 - alpha * sinT1, p1y = sinT1 + alpha * cosT1
            let p2x = cosT2 + alpha * sinT2, p2y = sinT2 - alpha * cosT2

            func mapPt(_ px: CGFloat, _ py: CGFloat) -> CGPoint {
                let ex = rx * px, ey = ry * py
                return CGPoint(x: cosP * ex - sinP * ey + cx, y: sinP * ex + cosP * ey + cy)
            }
            path.addCurve(to: mapPt(cosT2, sinT2), control1: mapPt(p1x, p1y), control2: mapPt(p2x, p2y))
            t = t2
        }
    }

    var cur = CGPoint.zero
    var startPt = CGPoint.zero
    var cmd: Character = " "

    while idx < n {
        skipSep()
        if idx >= n { break }
        let c = chars[idx]
        if (c >= "A" && c <= "Z") || (c >= "a" && c <= "z") {
            cmd = c
            idx += 1
        }
        switch cmd {
        case "M", "m":
            let rel = (cmd == "m")
            let x = nextNumber() + (rel ? cur.x : 0)
            let y = nextNumber() + (rel ? cur.y : 0)
            cur = CGPoint(x: x, y: y)
            startPt = cur
            path.move(to: cur)
            cmd = rel ? "l" : "L"
        case "L", "l":
            let rel = (cmd == "l")
            while hasNumber() {
                let x = nextNumber() + (rel ? cur.x : 0)
                let y = nextNumber() + (rel ? cur.y : 0)
                cur = CGPoint(x: x, y: y)
                path.addLine(to: cur)
            }
        case "H", "h":
            let rel = (cmd == "h")
            while hasNumber() {
                let x = nextNumber() + (rel ? cur.x : 0)
                cur = CGPoint(x: x, y: cur.y)
                path.addLine(to: cur)
            }
        case "V", "v":
            let rel = (cmd == "v")
            while hasNumber() {
                let y = nextNumber() + (rel ? cur.y : 0)
                cur = CGPoint(x: cur.x, y: y)
                path.addLine(to: cur)
            }
        case "C", "c":
            let rel = (cmd == "c")
            while hasNumber() {
                let x1 = nextNumber() + (rel ? cur.x : 0)
                let y1 = nextNumber() + (rel ? cur.y : 0)
                let x2 = nextNumber() + (rel ? cur.x : 0)
                let y2 = nextNumber() + (rel ? cur.y : 0)
                let x = nextNumber() + (rel ? cur.x : 0)
                let y = nextNumber() + (rel ? cur.y : 0)
                cur = CGPoint(x: x, y: y)
                path.addCurve(to: cur, control1: CGPoint(x: x1, y: y1), control2: CGPoint(x: x2, y: y2))
            }
        case "A", "a":
            let rel = (cmd == "a")
            while hasNumber() {
                let rx = nextNumber()
                let ry = nextNumber()
                let rot = nextNumber()
                let largeArc = nextFlag()
                let sweep = nextFlag()
                let x = nextNumber() + (rel ? cur.x : 0)
                let y = nextNumber() + (rel ? cur.y : 0)
                addSVGArc(x1: cur.x, y1: cur.y, rxIn: rx, ryIn: ry, rotDeg: rot, largeArc: largeArc, sweep: sweep, x2: x, y2: y)
                cur = CGPoint(x: x, y: y)
            }
        case "Z", "z":
            path.closeSubpath()
            cur = startPt
        default:
            idx += 1
        }
    }
    return path
}

// Finalized C2-V5-S geometry: 4 concave quarter-circle arcs + G1-continuous tangent tip fillets (ratio = 0.04).
func roundedQuarterCircleStarSVG(cx: CGFloat, cy: CGFloat, rOuter: CGFloat, ratio: CGFloat) -> String {
    let C: CGFloat = 1.0
    let rt = ratio
    let y0 = C - sqrt(2 * C * rt + rt * rt)
    let scale = rOuter / (y0 + rt)
    let R = C * scale
    let r = rt * scale
    let Y0 = y0 * scale
    let Tx = (C * rt / (C + rt)) * scale
    let Ty = -(Y0 + (rt * (C - y0) / (C + rt)) * scale)
    func f(_ v: CGFloat) -> String { String(format: "%.3f", Double(v)) }
    return [
        "M \(f(cx - Tx)) \(f(cy + Ty))",
        "A \(f(r)) \(f(r)) 0 0 1 \(f(cx + Tx)) \(f(cy + Ty))",
        "A \(f(R)) \(f(R)) 0 0 0 \(f(cx - Ty)) \(f(cy - Tx))",
        "A \(f(r)) \(f(r)) 0 0 1 \(f(cx - Ty)) \(f(cy + Tx))",
        "A \(f(R)) \(f(R)) 0 0 0 \(f(cx + Tx)) \(f(cy - Ty))",
        "A \(f(r)) \(f(r)) 0 0 1 \(f(cx - Tx)) \(f(cy - Ty))",
        "A \(f(R)) \(f(R)) 0 0 0 \(f(cx + Ty)) \(f(cy + Tx))",
        "A \(f(r)) \(f(r)) 0 0 1 \(f(cx + Ty)) \(f(cy - Tx))",
        "A \(f(R)) \(f(R)) 0 0 0 \(f(cx - Tx)) \(f(cy + Ty))",
        "Z"
    ].joined(separator: " ")
}

let acpRibbonSVG = "M130.75 0c5.428 0 10.297 2.81 13.011 7.512l14.214 24.618-.013-.006c2.599 4.504 2.707 9.933.28 14.514-2.618 4.944-7.862 8.014-13.679 8.014h-31.811c-.452 0-.873-.242-1.103-.636a1.268 1.268 0 0 1 0-1.275l3.919-6.78c.223-.394.65-.636 1.102-.636h28.288a5.622 5.622 0 0 0 4.925-2.848 5.615 5.615 0 0 0 0-5.69L135.669 12.17a5.621 5.621 0 0 0-4.925-2.848 5.621 5.621 0 0 0-4.925 2.848l-14.214 24.618a6.269 6.269 0 0 0-.319.644c-.019.05-.044.096-.069.14l-9.493 16.445-.823 1.312-2.529 4.39a1.27 1.27 0 0 1-1.103.636h-7.83c-.452 0-.873-.241-1.102-.636-.23-.395-.23-.88 0-1.275l2.188-3.79H66.803c-3.32 0-6.454-1.122-8.818-3.168a17.141 17.141 0 0 1-3.394-3.96 1.261 1.261 0 0 1-.091-.136L34.2 12.189a5.622 5.622 0 0 0-4.925-2.85 5.621 5.621 0 0 0-4.924 2.85L10.137 36.806a5.615 5.615 0 0 0 0 5.69 5.63 5.63 0 0 0 4.925 2.84h29.862a1.276 1.276 0 0 1 1.102 1.912l-3.912 6.778a1.27 1.27 0 0 1-1.102.638H14.495c-3.32 0-6.454-1.128-8.817-3.173-5.906-5.103-7.36-12.883-3.62-19.362L16.267 7.505C18.872 3 23.517.198 28.697.007 28.88 0 29.052 0 29.23 0c5.378 0 10.45 3.007 13.246 7.85l12.986 22.373L68.58 7.506C71.186 3 75.83.198 81.01.006 81.196 0 81.369 0 81.547 0c4.453 0 8.71 2.04 11.672 5.588.337.408.388.981.127 1.446l-3.765 6.6a1.268 1.268 0 0 1-2.205.007l-.847-1.465a5.623 5.623 0 0 0-4.926-2.849 5.622 5.622 0 0 0-4.924 2.849L62.464 36.794a5.614 5.614 0 0 0 0 5.69 5.628 5.628 0 0 0 4.925 2.841H95.91L117.76 7.486C120.474 2.804 125.335 0 130.75 0Z"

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
cg.setAllowsAntialiasing(true)
cg.setShouldAntialias(true)
cg.clear(CGRect(x: 0, y: 0, width: size, height: size))

// Flip Y so coordinates match SVG top-left origin (0..1024, 0..1024) 1:1.
cg.translateBy(x: 0, y: size)
cg.scaleBy(x: 1, y: -1)

let iconRect = CGRect(x: 88, y: 88, width: 848, height: 848)
let squircle = CGPath(roundedRect: iconRect, cornerWidth: 192, cornerHeight: 192, transform: nil)
let colorSpace = CGColorSpaceCreateDeviceRGB()

// 1. Subtle drop shadow under squircle
cg.saveGState()
cg.setShadow(offset: CGSize(width: 0, height: 14), blur: 30, color: CGColor(colorSpace: colorSpace, components: [0.06, 0.09, 0.16, 0.24])!)
cg.addPath(squircle)
cg.setFillColor(CGColor(colorSpace: colorSpace, components: [0.973, 0.980, 0.988, 1.0])!)
cg.fillPath()
cg.restoreGState()

// 2. Clipped C2 68/32 dual-tone body: top #F8FAFC (576px), bottom pure deep navy #0C2340 (272px)
cg.saveGState()
cg.addPath(squircle)
cg.clip()
cg.setFillColor(CGColor(colorSpace: colorSpace, components: [0.973, 0.980, 0.988, 1.0])!)
cg.fill(CGRect(x: 88, y: 88, width: 848, height: 576))
cg.setFillColor(CGColor(colorSpace: colorSpace, components: [0.047, 0.137, 0.251, 1.0])!)
cg.fill(CGRect(x: 88, y: 664, width: 848, height: 272))
cg.restoreGState()

// 3. Outer subtle border (rgba(15,23,42,0.14), 6px)
cg.saveGState()
let borderPath = CGPath(roundedRect: CGRect(x: 92, y: 92, width: 840, height: 840), cornerWidth: 188, cornerHeight: 188, transform: nil)
cg.addPath(borderPath)
cg.setStrokeColor(CGColor(colorSpace: colorSpace, components: [0.059, 0.090, 0.165, 0.14])!)
cg.setLineWidth(6)
cg.strokePath()
cg.restoreGState()

// 4. C2-V5-S 4-quarter-circle star with G1-continuous 0.04 tangent tip fillets, pure blue gradient (#38BDF8 -> #2563EB -> #1D4ED8)
let starPath = cgPathFromSVG(roundedQuarterCircleStarSVG(cx: 512, cy: 376, rOuter: 224, ratio: 0.04))
cg.saveGState()
cg.addPath(starPath)
cg.clip()
let starColors = [
    CGColor(colorSpace: colorSpace, components: [0.220, 0.741, 0.973, 1.0])!, // #38BDF8 (bright sky blue)
    CGColor(colorSpace: colorSpace, components: [0.145, 0.388, 0.922, 1.0])!, // #2563EB (vivid royal blue)
    CGColor(colorSpace: colorSpace, components: [0.114, 0.306, 0.847, 1.0])!, // #1D4ED8 (deep cobalt blue)
] as CFArray
if let grad = CGGradient(colorsSpace: colorSpace, colors: starColors, locations: [0.0, 0.50, 1.0]) {
    let bb = starPath.boundingBox
    cg.drawLinearGradient(
        grad,
        start: CGPoint(x: bb.minX + bb.width * 0.1, y: bb.minY),
        end: CGPoint(x: bb.minX + bb.width * 0.9, y: bb.maxY),
        options: [.drawsBeforeStartLocation, .drawsAfterEndLocation]
    )
}
cg.restoreGState()

// 5. Crisp white official ACP interlocked ribbon centered in bottom 32% band
let acpPath = cgPathFromSVG(acpRibbonSVG)
cg.saveGState()
cg.translateBy(x: 278, y: 718)
cg.scaleBy(x: 2.92, y: 2.92)
cg.addPath(acpPath)
cg.setFillColor(CGColor(colorSpace: colorSpace, components: [1.0, 1.0, 1.0, 1.0])!)
cg.fillPath()
cg.restoreGState()

NSGraphicsContext.restoreGraphicsState()

guard let pngData = rep.representation(using: .png, properties: [:]) else {
    fputs("Failed to encode PNG\n", stderr)
    exit(1)
}

let outURL = URL(fileURLWithPath: outputPath)
try FileManager.default.createDirectory(at: outURL.deletingLastPathComponent(), withIntermediateDirectories: true)
try pngData.write(to: outURL)
