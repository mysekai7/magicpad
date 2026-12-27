import Foundation
import CoreImage
import CoreImage.CIFilterBuiltins
import CoreGraphics

public enum TerminalQRCode {
    public static func render(_ string: String) -> String? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(string.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage else { return nil }

        let ciContext = CIContext()
        guard let image = ciContext.createCGImage(output, from: output.extent) else { return nil }
        let width = image.width
        let height = image.height
        let border = 2
        let canvasWidth = width + border * 2
        let canvasHeight = height + border * 2
        var pixels = [UInt8](repeating: 255, count: canvasWidth * canvasHeight)

        guard let context = CGContext(
            data: &pixels,
            width: canvasWidth,
            height: canvasHeight,
            bitsPerComponent: 8,
            bytesPerRow: canvasWidth,
            space: CGColorSpaceCreateDeviceGray(),
            bitmapInfo: CGImageAlphaInfo.none.rawValue
        ) else { return nil }
        context.setFillColor(gray: 1, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: canvasWidth, height: canvasHeight))
        context.interpolationQuality = .none
        context.draw(image, in: CGRect(x: border, y: border, width: width, height: height))

        var lines = [String]()
        for topY in stride(from: 0, to: canvasHeight, by: 2) {
            let bottomY = topY + 1
            var line = String()
            for x in 0..<canvasWidth {
                let topIsLight = pixels[topY * canvasWidth + x] >= 128
                let bottomIsLight = bottomY < canvasHeight ? pixels[bottomY * canvasWidth + x] >= 128 : true
                line.append(topIsLight && bottomIsLight ? "█" : (topIsLight ? "▀" : (bottomIsLight ? "▄" : " ")))
            }
            lines.append(line)
        }
        return lines.joined(separator: "\n")
    }
}
