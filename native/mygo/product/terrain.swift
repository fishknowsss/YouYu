// SPDX-License-Identifier: GPL-3.0-only
import AppKit
import WebKit

// Render at the target scale, including on a Retina build machine.
@MainActor final class SpriteWindow: NSWindow {
    override var backingScaleFactor: CGFloat { 1 }
}

// Only the build tool uses WebKit. Render individual assets without
// controls, page layout, text or window chrome.
@MainActor final class Terrain: NSObject, WKNavigationDelegate {
    let frame = NSRect(x: 0, y: 0, width: Int(CommandLine.arguments[3])!, height: Int(CommandLine.arguments[4])!)
    let sprites = CommandLine.arguments[5] == "sprites"
    let transparent = ["alpha", "sprites"].contains(CommandLine.arguments[5])
    let canvas = WKWebView()
    let output = CommandLine.arguments[2]
    var window: NSWindow!

    func run() throws {
        window = sprites
            ? SpriteWindow(contentRect: frame, styleMask: [.borderless], backing: .buffered, defer: false)
            : NSWindow(contentRect: frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.ignoresMouseEvents = true
        canvas.navigationDelegate = self
        canvas.frame = frame
        window.contentView = canvas
        if transparent { canvas.setValue(false, forKey: "drawsBackground") }
        canvas.loadHTMLString(try String(contentsOfFile: CommandLine.arguments[1], encoding: .utf8), baseURL: nil)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if sprites {
            webView.callAsyncJavaScript("return await window.spriteFrames", arguments: [:], in: nil, in: .page) { result in
                do {
                    guard let layout = try result.get() as? String else { fatalError("Missing sprite layout") }
                    try layout.write(toFile: self.output + ".json", atomically: true, encoding: .utf8)
                    self.render(1)
                } catch { fatalError(error.localizedDescription) }
            }
            return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) { self.render(1) }
    }

    func render(_ factor: Int) {
        let config = WKSnapshotConfiguration()
        config.rect = frame
        config.snapshotWidth = NSNumber(value: Double(frame.width) * Double(factor) / Double(window.backingScaleFactor))
        canvas.takeSnapshot(with: config) { image, error in
            guard let cg = image?.cgImage(forProposedRect: nil, context: nil, hints: nil),
                  cg.width == Int(self.frame.width) * factor, cg.height == Int(self.frame.height) * factor else {
                fatalError("WebKit terrain at \(factor)x: \(String(describing: image)), \(String(describing: error))")
            }
            let bitmap = NSBitmapImageRep(cgImage: cg)
            let png = bitmap.representation(using: .png, properties: [:])!
            do {
                try png.write(to: URL(fileURLWithPath: "\(self.output)-\(factor).png"))
            } catch { fatalError(error.localizedDescription) }
            if factor == 1 && !self.transparent { self.render(2) } else { exit(0) }
        }
    }
}

@main struct BakeTerrain {
    @MainActor static func main() throws {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)
        let terrain = Terrain()
        try terrain.run()
        withExtendedLifetime(terrain) { app.run() }
    }
}
