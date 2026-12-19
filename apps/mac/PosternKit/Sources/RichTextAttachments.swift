import Foundation
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// A picture in the text of a message being written: uploaded inline and referenced as `cid:`,
/// or kept as it came (a web address or `data:` picture in a draft, template, signature or quote).
public final class InlineImageAttachment: NSTextAttachment {
    public var contentId: String?
    public var uploadId: ID?
    /// The picture's own source when it is not an upload of this message: written back unchanged.
    public var src: String?
    /// `width` it is sent with, in CSS pixels (Small 320, Medium 640, Large 1024; nil = actual size).
    public var width: Int?
    /// `height` as the source had it (written only together with `width`).
    public var height: Int?
    /// Still on its way to the Hub: sending waits for it.
    public var isUploading = false
    public var filename: String = "image.png"
    public var alt: String?
    public var altText: String { alt ?? (filename as NSString).deletingPathExtension }
    /// The size the source gave the picture (a signature picture keeps it through editing).
    public var htmlWidth: Int? { get { width } set { width = newValue } }
    public var htmlHeight: Int? { get { height } set { height = newValue } }
}

/// `<hr>`: a line across the text. The text view sizes it to the line's width.
public final class HorizontalRuleAttachment: NSTextAttachment {
    public static let height: CGFloat = 14

    override public var image: PlatformImage? {
        get { super.image ?? Self.lineImage }
        set { super.image = newValue }
    }

    override public func attachmentBounds(for textContainer: NSTextContainer?, proposedLineFragment lineFrag: CGRect, glyphPosition position: CGPoint, characterIndex charIndex: Int) -> CGRect {
        CGRect(x: 0, y: -3, width: Self.width(lineFrag), height: Self.height)
    }

    override public func attachmentBounds(for attributes: [NSAttributedString.Key: Any], location: any NSTextLocation, textContainer: NSTextContainer?, proposedLineFragment: CGRect, position: CGPoint) -> CGRect {
        CGRect(x: 0, y: -3, width: Self.width(proposedLineFragment), height: Self.height)
    }

    static func width(_ lineFrag: CGRect) -> CGFloat {
        lineFrag.width > 20 && lineFrag.width < 10_000 ? lineFrag.width - 8 : 400
    }

    nonisolated(unsafe) static let lineImage: PlatformImage = {
        let size = CGSize(width: 64, height: height)
        #if os(macOS)
        return NSImage(size: size, flipped: false) { rect in
            NSColor.separatorColor.setFill()
            NSRect(x: 0, y: rect.midY - 0.5, width: rect.width, height: 1).fill()
            return true
        }
        #else
        return UIGraphicsImageRenderer(size: size).image { _ in
            UIColor.separator.setFill()
            UIRectFill(CGRect(x: 0, y: size.height / 2 - 0.5, width: size.width, height: 1))
        }
        #endif
    }()
}

/// A table (COMPOSE-HTML.md §1): rows of cells with inline content. Shown as a drawn grid on Mac
/// and iOS alike (UIKit has no text tables); edited as a whole (Mac: Edit Table…).
public final class TableAttachment: NSTextAttachment {
    public struct Cell: Sendable, Hashable {
        /// Inline HTML of the subset (marks, links, `<br>`), as `RichTextHTML` writes it.
        public var html: String
        public var isHeader: Bool
        public var colspan: Int
        public var rowspan: Int
        /// "center", "right" or "justify"; nil = left.
        public var align: String?

        public init(html: String, isHeader: Bool = false, colspan: Int = 1, rowspan: Int = 1, align: String? = nil) {
            self.html = html
            self.isHeader = isHeader
            self.colspan = max(1, colspan)
            self.rowspan = max(1, rowspan)
            self.align = align
        }

        /// A cell holding plain text (lines become `<br>`).
        public init(text: String, isHeader: Bool = false) {
            self.init(html: text.split(separator: "\n", omittingEmptySubsequences: false).map { RichTextHTML.escapeText(String($0)) }.joined(separator: "<br>"), isHeader: isHeader)
        }

        /// The cell's text, lines separated by "\n".
        public var text: String { RichTextHTML.plainText(html) }
    }

    /// Rows of cells; changing them redraws the table.
    public var rows: [[Cell]] = [] { didSet { changed() } }
    /// Widest the table is drawn, in points.
    public var maxWidth: CGFloat = RichTextHTML.maxImageWidth { didSet { changed() } }
    /// Text size the grid is drawn with.
    public var fontSize: CGFloat = 13 { didSet { changed() } }
    private var cached: (image: PlatformImage, size: CGSize)?

    public convenience init(rows: [[Cell]]) {
        self.init(data: nil, ofType: nil)
        self.rows = rows
        changed()
    }

    /// An empty grid, the first row as headers.
    public static func empty(rows: Int, columns: Int) -> TableAttachment {
        let r = max(1, rows), c = max(1, columns)
        return TableAttachment(rows: (0..<r).map { i in (0..<c).map { _ in Cell(html: "", isHeader: i == 0 && r > 1) } })
    }

    /// `<table><tbody>…</tbody></table>`, bare (the Hub adds borders at send, §6).
    public var html: String {
        var out = "<table><tbody>"
        for row in rows {
            out += "<tr>"
            for cell in row {
                let tag = cell.isHeader ? "th" : "td"
                out += "<\(tag)"
                if cell.colspan > 1 { out += #" colspan="\#(cell.colspan)""# }
                if cell.rowspan > 1 { out += #" rowspan="\#(cell.rowspan)""# }
                if let a = cell.align, ["center", "right", "justify"].contains(a) { out += #" style="text-align:\#(a)""# }
                out += ">\(cell.html)</\(tag)>"
            }
            out += "</tr>"
        }
        return out + "</tbody></table>"
    }

    /// Draw again (after a change of appearance).
    public func redraw() { changed() }

    /// The Mac's text view draws an attachment through its cell; overriding `image` alone leaves
    /// the table invisible while writing.
    private func changed() {
        cached = nil
        #if os(macOS)
        guard Thread.isMainThread else { return }
        let drawn = render().image
        nonisolated(unsafe) let table = self
        MainActor.assumeIsolated { table.attachmentCell = NSTextAttachmentCell(imageCell: drawn) }
        #endif
    }

    override public var image: PlatformImage? {
        get { render().image }
        set { super.image = newValue }
    }

    override public var bounds: CGRect {
        get { CGRect(origin: CGPoint(x: 0, y: -4), size: render().size) }
        set { super.bounds = newValue }
    }

    override public func attachmentBounds(for textContainer: NSTextContainer?, proposedLineFragment lineFrag: CGRect, glyphPosition position: CGPoint, characterIndex charIndex: Int) -> CGRect {
        bounds
    }

    override public func attachmentBounds(for attributes: [NSAttributedString.Key: Any], location: any NSTextLocation, textContainer: NSTextContainer?, proposedLineFragment: CGRect, position: CGPoint) -> CGRect {
        bounds
    }

    private func render() -> (image: PlatformImage, size: CGSize) {
        if let cached { return cached }
        let layout = TableLayout(rows: rows, fontSize: fontSize, maxWidth: maxWidth)
        let size = layout.size
        #if os(macOS)
        let image = NSImage(size: size, flipped: true) { _ in
            layout.draw(text: .textColor, border: .tertiaryLabelColor, headerFill: NSColor.labelColor.withAlphaComponent(0.06))
            return true
        }
        #else
        let image = UIGraphicsImageRenderer(size: size).image { _ in
            layout.draw(text: .label, border: .tertiaryLabel, headerFill: UIColor.label.withAlphaComponent(0.06))
        }
        #endif
        cached = (image, size)
        return (image, size)
    }
}

/// Where each cell of a table goes, and drawing it.
struct TableLayout: Sendable {
    struct Placed: Sendable {
        var row: Int, col: Int
        var cell: TableAttachment.Cell
        var text: String
    }

    var placed: [Placed] = []
    var colWidths: [CGFloat] = []
    var rowHeights: [CGFloat] = []
    var fontSize: CGFloat
    static let padX: CGFloat = 6, padY: CGFloat = 3

    var size: CGSize { CGSize(width: max(20, colWidths.reduce(0, +) + 1), height: max(14, rowHeights.reduce(0, +) + 1)) }

    init(rows: [[TableAttachment.Cell]], fontSize: CGFloat, maxWidth: CGFloat) {
        self.fontSize = fontSize
        struct Key: Hashable { var r: Int, c: Int }
        var taken = Set<Key>()
        var cols = 0, nrows = rows.count
        for (r, row) in rows.enumerated() {
            var c = 0
            for cell in row {
                while taken.contains(Key(r: r, c: c)) { c += 1 }
                placed.append(Placed(row: r, col: c, cell: cell, text: cell.text))
                for dr in 0..<cell.rowspan { for dc in 0..<cell.colspan { taken.insert(Key(r: r + dr, c: c + dc)) } }
                c += cell.colspan
                cols = max(cols, c)
                nrows = max(nrows, r + cell.rowspan)
            }
        }
        cols = max(1, cols)
        nrows = max(1, nrows)
        // Column widths from single-column cells, at most 220 pt each, scaled to fit.
        var widths = [CGFloat](repeating: 40, count: cols)
        for p in placed where p.cell.colspan == 1 {
            let w = Self.measure(p.text, header: p.cell.isHeader, size: fontSize, width: .greatestFiniteMagnitude).width
            widths[p.col] = max(widths[p.col], min(220, w.rounded(.up)) + 2 * Self.padX)
        }
        let total = widths.reduce(0, +)
        if total > maxWidth { widths = widths.map { max(24, $0 * maxWidth / total) } }
        colWidths = widths
        let line = Self.measure("X", header: false, size: fontSize, width: .greatestFiniteMagnitude).height
        var heights = [CGFloat](repeating: line.rounded(.up) + 2 * Self.padY, count: nrows)
        for p in placed where p.cell.rowspan == 1 {
            let w = colWidths[p.col..<min(cols, p.col + p.cell.colspan)].reduce(0, +) - 2 * Self.padX
            let h = Self.measure(p.text, header: p.cell.isHeader, size: fontSize, width: max(10, w)).height
            heights[p.row] = max(heights[p.row], h.rounded(.up) + 2 * Self.padY)
        }
        rowHeights = heights
    }

    static func attributed(_ text: String, header: Bool, size: CGFloat, color: PlatformColor? = nil, align: String? = nil) -> NSAttributedString {
        let p = NSMutableParagraphStyle()
        p.alignment = align == "center" ? .center : align == "right" ? .right : align == "justify" ? .justified : .natural
        p.lineBreakMode = .byWordWrapping
        var attrs: [NSAttributedString.Key: Any] = [.font: PlatformFont.systemFont(ofSize: size, weight: header ? .semibold : .regular), .paragraphStyle: p]
        if let color { attrs[.foregroundColor] = color }
        return NSAttributedString(string: text.isEmpty ? " " : text, attributes: attrs)
    }

    static func measure(_ text: String, header: Bool, size: CGFloat, width: CGFloat) -> CGSize {
        attributed(text, header: header, size: size).boundingRect(with: CGSize(width: width, height: .greatestFiniteMagnitude), options: [.usesLineFragmentOrigin, .usesFontLeading], context: nil).size
    }

    func rect(_ p: Placed) -> CGRect {
        let x = colWidths[..<min(colWidths.count, p.col)].reduce(0, +)
        let y = rowHeights[..<min(rowHeights.count, p.row)].reduce(0, +)
        let w = colWidths[min(colWidths.count, p.col)..<min(colWidths.count, p.col + p.cell.colspan)].reduce(0, +)
        let h = rowHeights[min(rowHeights.count, p.row)..<min(rowHeights.count, p.row + p.cell.rowspan)].reduce(0, +)
        return CGRect(x: x + 0.5, y: y + 0.5, width: w, height: h)
    }

    /// Draws into the current context, top-left origin.
    func draw(text: PlatformColor, border: PlatformColor, headerFill: PlatformColor) {
        for p in placed {
            let r = rect(p)
            if p.cell.isHeader {
                headerFill.setFill()
                #if os(macOS)
                r.fill()
                #else
                UIRectFill(r)
                #endif
            }
            border.setStroke()
            #if os(macOS)
            let path = NSBezierPath(rect: r)
            #else
            let path = UIBezierPath(rect: r)
            #endif
            path.lineWidth = 1
            path.stroke()
            Self.attributed(p.text, header: p.cell.isHeader, size: fontSize, color: text, align: p.cell.align)
                .draw(with: r.insetBy(dx: Self.padX, dy: Self.padY), options: [.usesLineFragmentOrigin, .usesFontLeading], context: nil)
        }
    }
}
