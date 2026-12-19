import PosternKit
import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// The message text: a rich UITextView (TextKit 2) that reads and writes the HTML every Postern
/// editor shares (docs/dev/COMPOSE-HTML.md) through `RichTextHTML`, as the Mac's editor does.
/// It also owns the formatting commands of the format bar, the keyboard shortcuts, pictures in
/// the text, `;shortcut` templates and the plain-text mode.
@MainActor
@Observable
final class BodyEditor: NSObject, UITextViewDelegate {
    enum ListKind: Equatable { case bullet, numbered }

    // MARK: What the format bar shows (at the caret or the selection)

    private(set) var isBold = false
    private(set) var isItalic = false
    private(set) var isUnderline = false
    private(set) var isStrike = false
    private(set) var isCode = false
    private(set) var isCodeBlock = false
    private(set) var listKind: ListKind?
    private(set) var listDepth = 0
    private(set) var quoteLevel = 0
    private(set) var indentLevel = 0
    private(set) var style: RichTextStyle = .body
    private(set) var alignment: NSTextAlignment = .natural
    /// "#rrggbb" of the text colour and highlight at the caret, nil for none.
    private(set) var colorHex: String?
    private(set) var backgroundHex: String?
    /// The font stack and px size at the caret; nil = the message's default.
    private(set) var fontStack: String?
    private(set) var fontPx: Int?
    /// The link at the caret.
    private(set) var link: URL?
    /// The picture that is selected (or right before the caret): the format bar offers its size.
    private(set) var selectedImage: InlineImageAttachment?
    private(set) var isFocused = false
    /// The format panel stands in for the keyboard (Mail's Aa).
    private(set) var showsFormats = false
    /// A `;shortcut` being typed: the templates it could mean.
    private(set) var trigger: TemplateTrigger?
    /// Plain text (COMPOSE-HTML.md §7): no formatting, no pictures.
    private(set) var isPlain = false
    /// The user changed the text since it was loaded.
    private(set) var edited = false
    /// Counts changes, so views showing derived values (the placeholder) update.
    private(set) var revision = 0

    // MARK: Wiring

    @ObservationIgnored let textView: ComposeTextView
    /// The font the message is shown in: the sender's compose font (§5), never written to the HTML.
    @ObservationIgnored private(set) var baseFont: UIFont
    @ObservationIgnored var templates: () -> [MailTemplate] = { [] }
    /// A template went in (the message takes its subject when it has none).
    @ObservationIgnored var onTemplate: (MailTemplate) -> Void = { _ in }
    @ObservationIgnored var onChange: () -> Void = {}
    @ObservationIgnored var onFocus: (Bool) -> Void = { _ in }
    /// A picture went into the text and has to be uploaded (nil: pictures can't go in here).
    @ObservationIgnored var onUploadInline: ((InlineImageAttachment, Data) -> Void)?
    /// The bytes of one of this draft's uploads, to show it.
    @ObservationIgnored var loadUpload: (ID) async -> Data? = { _ in nil }
    @ObservationIgnored var onLinkRequest: () -> Void = {}
    /// Fills a template's placeholders (recipient, sender, date) before it goes in.
    @ObservationIgnored var fillTemplate: ((String) -> String)?
    /// Builds the format panel shown in place of the keyboard.
    @ObservationIgnored var formatPanel: (() -> UIViewController)?
    @ObservationIgnored private var formatHost: UIViewController?
    @ObservationIgnored private var suppress = false
    @ObservationIgnored private var shownWidth: CGFloat = 0

    /// Text colours of the format bar (Mail's palette, readable in light and dark).
    static let palette: [(name: String, hex: String)] = [
        (String(localized: "Red"), "#d93025"), (String(localized: "Orange"), "#e8710a"), (String(localized: "Yellow"), "#b58b00"),
        (String(localized: "Green"), "#188038"), (String(localized: "Blue"), "#1a73e8"), (String(localized: "Purple"), "#8430ce"),
        (String(localized: "Grey"), "#6b6b70"),
    ]
    /// Highlight colours.
    static let highlights: [(name: String, hex: String)] = [
        (String(localized: "Yellow"), "#fff2a8"), (String(localized: "Green"), "#c9f2c7"), (String(localized: "Blue"), "#cfe6ff"),
        (String(localized: "Pink"), "#ffd6e7"), (String(localized: "Orange"), "#ffe1c2"),
    ]
    /// Picture sizes (COMPOSE-HTML.md §3): the width sent, nil = actual size.
    static let imageSizes: [(name: String, width: Int?)] = [
        (String(localized: "Small"), 320), (String(localized: "Medium"), 640), (String(localized: "Large"), 1024), (String(localized: "Actual Size"), nil),
    ]

    override init() {
        // "Normal" follows the reader's text size (Dynamic Type); the menu sizes scale with it.
        ComposeFonts.normalPointSize = UIFont.preferredFont(forTextStyle: .body).pointSize
        baseFont = RichTextHTML.defaultBaseFont
        textView = ComposeTextView(usingTextLayoutManager: true)
        super.init()
        let tv = textView
        tv.controller = self
        tv.delegate = self
        tv.allowsEditingTextAttributes = true
        tv.font = baseFont
        tv.backgroundColor = .clear
        tv.isScrollEnabled = false
        tv.textContainerInset = UIEdgeInsets(top: 8, left: 0, bottom: 8, right: 0)
        tv.textContainer.lineFragmentPadding = 0
        tv.linkTextAttributes = [.foregroundColor: UIColor.link, .underlineStyle: NSUnderlineStyle.single.rawValue]
        tv.accessibilityLabel = String(localized: "Message")
        tv.accessibilityIdentifier = "compose.body"
        // Apple Intelligence Writing Tools, inline, with formatted results; they come back through
        // `writingToolsDidEnd` into the same attributes as everything else.
        tv.writingToolsBehavior = .complete
        tv.allowedWritingToolsResultOptions = [.plainText, .richText, .list]
        tv.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        tv.typingAttributes = typing
    }

    private var typing: [NSAttributedString.Key: Any] {
        [.font: baseFont, .foregroundColor: RichTextHTML.defaultTextColor, .paragraphStyle: NSParagraphStyle.default]
    }

    private var storage: NSTextStorage { textView.textStorage }
    private var fullRange: NSRange { NSRange(location: 0, length: storage.length) }

    // MARK: Text in and out

    /// Shows a draft's body. `uploads`: the draft's inline files, shown from their data.
    func setHTML(_ html: String, uploads: [Upload] = [], edited: Bool = false) {
        suppress = true
        defer { suppress = false }
        setPlainMode(false)
        textView.attributedText = editorText(html, uploads: uploads)
        textView.typingAttributes = typing
        textView.selectedRange = NSRange(location: 0, length: 0)
        textView.undoManager?.removeAllActions()
        self.edited = edited
        revision += 1
        refresh()
    }

    /// Shows plain text (a plain-text draft, or after Make Plain Text).
    func setPlain(_ text: String, edited: Bool = false) {
        suppress = true
        defer { suppress = false }
        setPlainMode(true)
        textView.attributedText = NSAttributedString(string: text, attributes: typing)
        textView.typingAttributes = typing
        textView.selectedRange = NSRange(location: 0, length: 0)
        textView.undoManager?.removeAllActions()
        self.edited = edited
        revision += 1
        refresh()
    }

    private func setPlainMode(_ plain: Bool) {
        isPlain = plain
        textView.allowsEditingTextAttributes = !plain
        textView.allowedWritingToolsResultOptions = plain ? [.plainText] : [.plainText, .richText, .list]
    }

    /// The body as the shared HTML (COMPOSE-HTML.md).
    func html() -> String { RichTextHTML.html(from: storage) }

    /// The text without formatting (plain mode: the body as written).
    var plainString: String { textView.text ?? "" }

    var isEmpty: Bool {
        _ = revision
        return plainString.trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: "\u{FFFC}"))).isEmpty && !hasAttachments
    }

    private var hasAttachments: Bool {
        var found = false
        storage.enumerateAttribute(.attachment, in: fullRange) { v, _, stop in
            if v != nil { found = true; stop.pointee = true }
        }
        return found
    }

    /// Anything Make Plain Text would lose: styles, links, lists, quotes, pictures.
    var hasFormatting: Bool {
        guard !isPlain, storage.length > 0 else { return false }
        return html() != RichTextHTML.html(fromPlainText: plainString)
    }

    /// The uploads the text shows (its pictures sent inline).
    func inlineUploadIds() -> [ID] {
        var out: [ID] = []
        storage.enumerateAttribute(.attachment, in: fullRange) { v, _, _ in
            if let a = v as? InlineImageAttachment, let id = a.uploadId, !out.contains(id) { out.append(id) }
        }
        return out
    }

    var inlineUploadsPending: Bool {
        _ = revision
        var pending = false
        storage.enumerateAttribute(.attachment, in: fullRange) { v, _, stop in
            if (v as? InlineImageAttachment)?.isUploading == true { pending = true; stop.pointee = true }
        }
        return pending
    }

    /// HTML as editor text: the draft's own pictures from their uploads, every other one kept as
    /// it came (a web address, a `data:` picture).
    private func editorText(_ html: String, uploads: [Upload]) -> NSMutableAttributedString {
        var loads: [(InlineImageAttachment, ID)] = []
        let text = RichTextHTML.editorText(from: html, baseFont: baseFont) { ref in
            guard ref.src.lowercased().hasPrefix("cid:"), let att = RichTextHTML.keptImage(ref) else { return nil }
            let cid = String(ref.src.dropFirst(4))
            if let u = uploads.first(where: { $0.contentId == cid }) {
                att.uploadId = u.id
                att.filename = u.filename
                loads.append((att, u.id))
            }
            return att
        }
        applyQuoteStyle(text)
        fit(text)
        for (att, id) in loads {
            Task { [weak self] in
                guard let self, let data = await self.loadUpload(id), let img = UIImage(data: data) else { return }
                att.image = img
                att.bounds = CGRect(origin: .zero, size: self.fitted(RichTextHTML.displaySize(width: att.width, height: att.height, natural: img.size)))
                self.relayout(att)
            }
        }
        return text
    }

    /// Puts HTML at the end (the signature, edited for this message).
    func appendHTML(_ html: String) {
        let text = editorText(html, uploads: [])
        guard text.length > 0 else { return }
        let insert = NSMutableAttributedString()
        if storage.length > 0 { insert.append(NSAttributedString(string: "\n", attributes: typing)) }
        insert.append(text)
        replace(NSRange(location: storage.length, length: 0), with: isPlain ? NSAttributedString(string: insert.string, attributes: typing) : insert)
    }

    // MARK: The sender's font

    /// Shows the text in another sender's compose font (it is applied by the Hub at send).
    func setBaseFont(_ font: UIFont) {
        guard font != baseFont else { return }
        baseFont = font
        if isPlain {
            storage.addAttribute(.font, value: font, range: fullRange)
        } else if storage.length > 0 {
            suppress = true
            storage.beginEditing()
            RichTextHTML.restyle(storage, base: font)
            storage.endEditing()
            suppress = false
        }
        var t = textView.typingAttributes
        t[.font] = runFont(t)
        textView.typingAttributes = t
        textView.invalidateIntrinsicContentSize()
    }

    // MARK: Inline formatting

    func toggleBold() { setTraits(bold: !isBold) }
    func toggleItalic() { setTraits(italic: !isItalic) }
    func toggleUnderline() { setLine(.underlineStyle, on: !isUnderline) }
    func toggleStrike() { setLine(.strikethroughStyle, on: !isStrike) }

    private func setTraits(bold: Bool? = nil, italic: Bool? = nil) {
        guard !isPlain else { return }
        apply { s, r in
            s.enumerateAttribute(.font, in: r) { v, sub, _ in
                let f = v as? UIFont ?? self.baseFont
                s.addAttribute(.font, value: Self.font(f, bold: bold, italic: italic), range: sub)
            }
        } typing: { t in
            t[.font] = Self.font(t[.font] as? UIFont ?? self.baseFont, bold: bold, italic: italic)
        }
    }

    static func font(_ f: UIFont, bold: Bool?, italic: Bool?) -> UIFont {
        var traits = f.fontDescriptor.symbolicTraits
        if let bold { if bold { traits.insert(.traitBold) } else { traits.remove(.traitBold) } }
        if let italic { if italic { traits.insert(.traitItalic) } else { traits.remove(.traitItalic) } }
        guard let d = f.fontDescriptor.withSymbolicTraits(traits) else { return f }
        return UIFont(descriptor: d, size: f.pointSize)
    }

    private func setLine(_ key: NSAttributedString.Key, on: Bool) {
        guard !isPlain else { return }
        apply { s, r in
            if on { s.addAttribute(key, value: NSUnderlineStyle.single.rawValue, range: r) } else { s.removeAttribute(key, range: r) }
        } typing: { t in
            t[key] = on ? NSUnderlineStyle.single.rawValue : nil
        }
    }

    func toggleCode() { setRunAttribute(.posternCode, isCode ? nil : true) }

    /// Text colour; nil goes back to the default.
    func setColor(_ hex: String?) {
        guard !isPlain else { return }
        let color = hex.flatMap(ComposeColor.color)
        apply { s, r in
            if let hex, let color {
                s.addAttribute(.posternColor, value: hex, range: r)
                s.addAttribute(.foregroundColor, value: color, range: r)
            } else {
                s.removeAttribute(.posternColor, range: r)
                s.addAttribute(.foregroundColor, value: RichTextHTML.defaultTextColor, range: r)
                self.applyQuoteStyle(s, in: r)
            }
        } typing: { t in
            t[.posternColor] = color == nil ? nil : hex
            t[.foregroundColor] = color ?? RichTextHTML.defaultTextColor
        }
    }

    /// Highlight; nil removes it.
    func setHighlight(_ hex: String?) {
        guard !isPlain else { return }
        let color = hex.flatMap(ComposeColor.color)
        apply { s, r in
            if let hex, let color {
                s.addAttribute(.posternBackground, value: hex, range: r)
                s.addAttribute(.backgroundColor, value: color, range: r)
            } else {
                s.removeAttribute(.posternBackground, range: r)
                s.removeAttribute(.backgroundColor, range: r)
            }
        } typing: { t in
            t[.posternBackground] = color == nil ? nil : hex
            t[.backgroundColor] = color
        }
    }

    /// A font of the menu (its CSS stack), nil for the message's default.
    func setFont(_ stack: String?) { setRunAttribute(.posternFontFamily, stack) }

    /// A size of the menu in px, nil for Normal.
    func setSize(_ px: Int?) { setRunAttribute(.posternFontSize, px) }

    /// Sets a run attribute that changes how the text is drawn (family, size, code), then redraws.
    private func setRunAttribute(_ key: NSAttributedString.Key, _ value: Any?) {
        guard !isPlain else { return }
        apply { s, r in
            if let value { s.addAttribute(key, value: value, range: r) } else { s.removeAttribute(key, range: r) }
            RichTextHTML.restyle(s, range: r, base: self.baseFont)
        } typing: { t in
            t[key] = value
            t[.font] = self.runFont(t)
        }
    }

    /// Takes every text style off the selection (or what is typed next); paragraphs stay.
    func clearFormatting() {
        guard !isPlain else { return }
        let inline: [NSAttributedString.Key] = [.posternColor, .posternBackground, .posternFontFamily, .posternFontSize, .posternCode, .posternScript,
                                                .underlineStyle, .strikethroughStyle, .backgroundColor, .baselineOffset]
        apply { s, r in
            for k in inline { s.removeAttribute(k, range: r) }
            s.enumerateAttribute(.font, in: r) { v, sub, _ in
                s.addAttribute(.font, value: Self.font(v as? UIFont ?? self.baseFont, bold: false, italic: false), range: sub)
            }
            s.addAttribute(.foregroundColor, value: RichTextHTML.defaultTextColor, range: r)
            RichTextHTML.restyle(s, range: r, base: self.baseFont)
            self.applyQuoteStyle(s, in: r)
        } typing: { t in
            for k in inline { t[k] = nil }
            t[.foregroundColor] = RichTextHTML.defaultTextColor
            t[.font] = Self.font(self.runFont(t), bold: false, italic: false)
        }
    }

    /// The font typed text gets from its attributes.
    private func runFont(_ t: [NSAttributedString.Key: Any]) -> UIFont {
        let f = t[.font] as? UIFont ?? baseFont
        let heading = t[.posternHeading] as? Int ?? 0
        return RichTextHTML.runFont(t, heading: heading, codeBlock: t[.posternCodeBlock] as? Bool ?? false,
                                    bold: heading == 0 && ComposeFonts.isBold(f), italic: ComposeFonts.isItalic(f), base: baseFont)
    }

    /// Runs a change on the selection, or on the typing attributes when nothing is selected.
    private func apply(_ change: @escaping (NSTextStorage, NSRange) -> Void, typing: (inout [NSAttributedString.Key: Any]) -> Void) {
        let r = textView.selectedRange
        if r.length == 0 {
            var t = textView.typingAttributes
            typing(&t)
            textView.typingAttributes = t
            refresh()
        } else {
            edit(r) { s in change(s, r) }
        }
    }

    // MARK: Paragraphs

    /// Body, Title, Heading or Subheading for the paragraphs of the selection.
    func setStyle(_ new: RichTextStyle) {
        paragraphs { s, p in
            // A heading's weight is the heading's, not bold: body text after it is regular.
            if p.length > 0, (s.attribute(.posternHeading, at: p.location, effectiveRange: nil) as? Int ?? 0) != 0 {
                s.enumerateAttributes(in: p) { attrs, r, _ in
                    let f = attrs[.font] as? UIFont ?? self.baseFont
                    s.addAttribute(.font, value: RichTextHTML.runFont(attrs, heading: 0, codeBlock: false, bold: false,
                                                                      italic: ComposeFonts.isItalic(f), base: self.baseFont), range: r)
                }
            }
            if new == .body { s.removeAttribute(.posternHeading, range: p) } else { s.addAttribute(.posternHeading, value: new.rawValue, range: p) }
        } typing: { t in
            if (t[.posternHeading] as? Int ?? 0) != 0 {
                let f = t[.font] as? UIFont ?? self.baseFont
                t[.font] = RichTextHTML.runFont(t, heading: 0, codeBlock: false, bold: false, italic: ComposeFonts.isItalic(f), base: self.baseFont)
            }
            t[.posternHeading] = new == .body ? nil : new.rawValue
        }
    }

    func setAlignment(_ a: NSTextAlignment) {
        paragraphs { s, p in
            let style = self.paragraphStyle(s, at: p.location).mutableCopy() as! NSMutableParagraphStyle
            style.alignment = a
            s.addAttribute(.paragraphStyle, value: style, range: p)
        } typing: { t in
            let style = (t[.paragraphStyle] as? NSParagraphStyle ?? .default).mutableCopy() as! NSMutableParagraphStyle
            style.alignment = a
            t[.paragraphStyle] = style
        }
    }

    func toggleCodeBlock() {
        let on = !isCodeBlock
        paragraphs { s, p in
            if on { s.addAttribute(.posternCodeBlock, value: true, range: p) } else { s.removeAttribute(.posternCodeBlock, range: p) }
        } typing: { t in
            t[.posternCodeBlock] = on ? true : nil
        }
    }

    /// Bulleted or numbered list on, or off when the paragraphs already are one.
    func toggleList(_ kind: ListKind) {
        let removing = listKind == kind
        var shared: [Int: NSTextList] = [:]
        paragraphs(joinLists: !removing) { s, p in
            var lists = self.paragraphStyle(s, at: p.location).textLists
            if removing {
                lists = []
            } else if lists.isEmpty {
                lists = [self.list(kind, depth: 1, before: p.location, in: s, shared: &shared)]
            } else {
                lists[lists.count - 1] = self.list(kind, depth: lists.count, before: p.location, in: s, shared: &shared)
            }
            self.setLists(lists, s, p)
        } typing: { t in
            let style = (t[.paragraphStyle] as? NSParagraphStyle ?? .default).mutableCopy() as! NSMutableParagraphStyle
            style.textLists = removing ? [] : [NSTextList(markerFormat: Self.marker(kind, depth: 1), options: 0)]
            t[.paragraphStyle] = style
        }
    }

    /// ⌘] / Tab in a list: one level deeper (a nested list), or a paragraph indent.
    func indent() {
        var shared: [Int: NSTextList] = [:]
        paragraphs { s, p in
            var lists = self.paragraphStyle(s, at: p.location).textLists
            if lists.isEmpty {
                let level = min(RichTextHTML.maxIndent, (s.attribute(.posternIndent, at: p.location, effectiveRange: nil) as? Int ?? 0) + 1)
                s.addAttribute(.posternIndent, value: level, range: p)
            } else if lists.count < 6 {
                let kind: ListKind = Self.isOrdered(lists.last!) ? .numbered : .bullet
                lists.append(self.list(kind, depth: lists.count + 1, before: p.location, in: s, shared: &shared))
                self.setLists(lists, s, p)
            }
        } typing: { t in
            t[.posternIndent] = min(RichTextHTML.maxIndent, (t[.posternIndent] as? Int ?? 0) + 1)
        }
    }

    /// ⌘[ / Shift-Tab: one level out of a nested list (or out of the list), or less indent.
    func outdent() {
        paragraphs { s, p in
            var lists = self.paragraphStyle(s, at: p.location).textLists
            if lists.isEmpty {
                let level = (s.attribute(.posternIndent, at: p.location, effectiveRange: nil) as? Int ?? 0) - 1
                if level > 0 { s.addAttribute(.posternIndent, value: level, range: p) } else { s.removeAttribute(.posternIndent, range: p) }
            } else {
                lists.removeLast()
                self.setLists(lists, s, p)
            }
        } typing: { t in
            let level = (t[.posternIndent] as? Int ?? 0) - 1
            t[.posternIndent] = level > 0 ? level : nil
        }
    }

    /// Quote level up (+1) or down (-1), like Mail's Format ▸ Quote Level.
    func changeQuoteLevel(_ delta: Int) {
        paragraphs { s, p in
            let level = max(0, min(4, (s.attribute(.posternQuote, at: p.location, effectiveRange: nil) as? Int ?? 0) + delta))
            if level == 0 { s.removeAttribute(.posternQuote, range: p) } else { s.addAttribute(.posternQuote, value: level, range: p) }
        } typing: { t in
            RichTextHTML.setTypingQuote(&t, level: max(0, min(4, (t[.posternQuote] as? Int ?? 0) + delta)))
        }
    }

    func toggleQuote() { changeQuoteLevel(quoteLevel > 0 ? -quoteLevel : 1) }

    private static func marker(_ kind: ListKind, depth: Int) -> NSTextList.MarkerFormat {
        switch kind {
        case .numbered: RichTextHTML.dotted([.decimal, .lowercaseAlpha, .lowercaseRoman][(depth - 1) % 3])
        case .bullet: [.disc, .circle, .square][(depth - 1) % 3]
        }
    }

    static func isOrdered(_ l: NSTextList) -> Bool {
        RichTextHTML.isOrdered(l)
    }

    /// The list object for a paragraph: the one of the paragraph before at that depth when it is
    /// the same kind (numbering goes on), else one shared by this change.
    private func list(_ kind: ListKind, depth: Int, before location: Int, in s: NSTextStorage, shared: inout [Int: NSTextList]) -> NSTextList {
        if let l = shared[depth], Self.isOrdered(l) == (kind == .numbered) { return l }
        if location > 0 {
            let prev = paragraphStyle(s, at: location - 1).textLists
            if prev.count >= depth, Self.isOrdered(prev[depth - 1]) == (kind == .numbered) {
                shared[depth] = prev[depth - 1]
                return prev[depth - 1]
            }
        }
        let l = NSTextList(markerFormat: Self.marker(kind, depth: depth), options: 0)
        shared[depth] = l
        return l
    }

    private func setLists(_ lists: [NSTextList], _ s: NSTextStorage, _ p: NSRange) {
        let style = paragraphStyle(s, at: p.location).mutableCopy() as! NSMutableParagraphStyle
        style.textLists = lists
        s.addAttribute(.paragraphStyle, value: style, range: p)
    }

    private func paragraphStyle(_ s: NSAttributedString, at location: Int) -> NSParagraphStyle {
        guard s.length > 0 else { return .default }
        return s.attribute(.paragraphStyle, at: min(location, s.length - 1), effectiveRange: nil) as? NSParagraphStyle ?? .default
    }

    /// Runs a change on every paragraph of the selection, then lays them out again. With nothing
    /// to change (an empty message), it changes what is typed next.
    private func paragraphs(joinLists: Bool = false, _ change: @escaping (NSTextStorage, NSRange) -> Void, typing: (inout [NSAttributedString.Key: Any]) -> Void) {
        guard !isPlain else { return }
        let sel = textView.selectedRange
        let ns = storage.string as NSString
        let paras = ns.paragraphRange(for: sel)
        guard paras.length > 0 else {
            var t = textView.typingAttributes
            typing(&t)
            t[.font] = runFont(t)
            let style = RichTextHTML.paragraphStyle(quote: t[.posternQuote] as? Int ?? 0, indent: t[.posternIndent] as? Int ?? 0,
                                                    lists: (t[.paragraphStyle] as? NSParagraphStyle)?.textLists ?? [],
                                                    alignment: (t[.paragraphStyle] as? NSParagraphStyle)?.alignment ?? .natural)
            t[.paragraphStyle] = style
            textView.typingAttributes = t
            refresh()
            return
        }
        edit(paras) { s in
            var loc = paras.location
            repeat {
                let p = (s.string as NSString).paragraphRange(for: NSRange(location: loc, length: 0))
                change(s, p)
                loc = NSMaxRange(p)
            } while loc < NSMaxRange(paras)
            RichTextHTML.applyParagraphLayout(s, range: paras)
            RichTextHTML.restyle(s, range: paras, base: self.baseFont)
            self.applyQuoteStyle(s, in: paras)
        }
        // What is typed next continues the paragraph as it is now.
        var t = textView.typingAttributes
        let at = min(textView.selectedRange.location, max(0, storage.length - 1))
        if storage.length > 0 {
            let a = storage.attributes(at: at, effectiveRange: nil)
            for k in [NSAttributedString.Key.paragraphStyle, .posternQuote, .posternHeading, .posternIndent, .posternCodeBlock] { t[k] = a[k] }
            if let f = a[.font] { t[.font] = f }
            t[.font] = runFont(t)
            if t[.posternColor] == nil {
                t[.foregroundColor] = (t[.posternQuote] as? Int ?? 0) > 0 ? UIColor.secondaryLabel : RichTextHTML.defaultTextColor
            }
        }
        textView.typingAttributes = t
        refresh()
    }

    /// Quote paragraphs are shown in the secondary colour, like quotes in Mail.
    private func applyQuoteStyle(_ s: NSMutableAttributedString, in range: NSRange? = nil) {
        let r = range ?? NSRange(location: 0, length: s.length)
        guard r.length > 0, NSMaxRange(r) <= s.length else { return }
        let paras = (s.string as NSString).paragraphRange(for: r)
        s.enumerateAttributes(in: paras) { a, run, _ in
            guard a[.attachment] == nil, a[.posternColor] == nil, a[.link] == nil else { return }
            let quoted = (a[.posternQuote] as? Int ?? 0) > 0
            s.addAttribute(.foregroundColor, value: quoted ? UIColor.secondaryLabel : RichTextHTML.defaultTextColor, range: run)
        }
    }

    // MARK: Links

    /// Links the selection, or puts the address in as a link; inside a link, changes its address.
    func setLink(_ url: URL, text: String? = nil) {
        guard !isPlain else { return }
        let sel = textView.selectedRange
        if sel.length == 0, let r = linkRange(at: sel.location) {
            edit(r) { s in s.addAttribute(.link, value: url, range: r) }
        } else if sel.length == 0 {
            var attrs = textView.typingAttributes
            attrs[.link] = url
            let label = (text?.isEmpty == false ? text! : url.absoluteString.replacingOccurrences(of: "mailto:", with: ""))
            replace(sel, with: NSAttributedString(string: label, attributes: attrs))
        } else {
            edit(sel) { s in s.addAttribute(.link, value: url, range: sel) }
        }
    }

    func removeLink() {
        let sel = textView.selectedRange
        guard let r = sel.length > 0 ? sel : linkRange(at: sel.location) else { return }
        edit(r) { s in
            s.removeAttribute(.link, range: r)
            self.applyQuoteStyle(s, in: r)
        }
    }

    var selectedText: String {
        let r = textView.selectedRange
        guard NSMaxRange(r) <= storage.length else { return "" }
        return (storage.string as NSString).substring(with: r)
    }

    private func linkRange(at location: Int) -> NSRange? {
        guard storage.length > 0 else { return nil }
        for loc in [location, location - 1] where loc >= 0 && loc < storage.length {
            var r = NSRange()
            if storage.attribute(.link, at: loc, longestEffectiveRange: &r, in: fullRange) != nil { return r }
        }
        return nil
    }

    // MARK: Pictures

    /// Puts a picture in at the caret and uploads it (sent inline, as `cid:`). Wide pictures
    /// start at Medium; the size can be changed on the picture.
    @discardableResult
    func insertImage(_ data: Data, filename: String) -> InlineImageAttachment? {
        guard !isPlain, let upload = onUploadInline, let img = UIImage(data: data) else { return nil }
        let att = InlineImageAttachment()
        att.filename = filename
        att.image = img
        let pixels = img.size.width * img.scale
        att.width = pixels > 640 ? 640 : nil
        att.bounds = CGRect(origin: .zero, size: fitted(RichTextHTML.displaySize(width: att.width, natural: img.size)))
        att.isUploading = true
        var attrs = textView.typingAttributes
        attrs[.attachment] = att
        replace(textView.selectedRange, with: NSAttributedString(string: "\u{FFFC}", attributes: attrs))
        upload(att, data)
        return att
    }

    /// Small, Medium, Large or Actual Size (nil) for a picture.
    func setImageWidth(_ att: InlineImageAttachment, _ width: Int?) {
        att.width = width
        att.height = nil
        att.bounds = CGRect(origin: .zero, size: fitted(RichTextHTML.displaySize(width: width, natural: att.image?.size)))
        relayout(att)
        markChanged()
    }

    func remove(_ att: InlineImageAttachment) {
        guard let r = range(of: att) else { return }
        replace(r, with: NSAttributedString())
    }

    /// The upload finished (or failed: the picture is taken out again).
    func uploaded(_ att: InlineImageAttachment) {
        revision += 1
        markChanged()
    }

    private func range(of att: NSTextAttachment) -> NSRange? {
        var found: NSRange?
        storage.enumerateAttribute(.attachment, in: fullRange) { v, r, stop in
            if (v as? NSTextAttachment) === att { found = r; stop.pointee = true }
        }
        return found
    }

    /// Redraws one picture after its image or size changed.
    private func relayout(_ att: NSTextAttachment) {
        guard let r = range(of: att) else { return }
        suppress = true
        storage.beginEditing()
        storage.addAttribute(.attachment, value: att, range: r)
        storage.endEditing()
        suppress = false
        textView.invalidateIntrinsicContentSize()
    }

    /// A picture's size on screen: as wide as it is sent, at most as wide as the text.
    private func fitted(_ size: CGSize) -> CGSize {
        let maxW = shownWidth > 40 ? shownWidth - 2 : 340
        guard size.width > maxW else { return size }
        return CGSize(width: maxW, height: size.height * maxW / size.width)
    }

    private func fit(_ s: NSAttributedString) {
        s.enumerateAttribute(.attachment, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            guard let a = v as? InlineImageAttachment else { return }
            a.bounds = CGRect(origin: .zero, size: fitted(RichTextHTML.displaySize(width: a.width, height: a.height, natural: a.image?.size)))
        }
    }

    /// The text view got a new width (rotation, iPad split view): pictures fit it again.
    fileprivate func widthChanged(_ width: CGFloat) {
        guard abs(width - shownWidth) > 1 else { return }
        shownWidth = width
        guard storage.length > 0 else { return }
        fit(storage)
        suppress = true
        storage.beginEditing()
        storage.edited(.editedAttributes, range: fullRange, changeInLength: 0)
        storage.endEditing()
        suppress = false
    }

    /// Pictures that came in by paste, drop or Writing Tools become uploads of this message;
    /// `data:` pictures too (a draft doesn't carry them). Other attachments are taken out.
    private func adoptAttachments(in range: NSRange? = nil) {
        let r = range ?? fullRange
        guard r.length > 0, NSMaxRange(r) <= storage.length else { return }
        var uploads: [(InlineImageAttachment, Data)] = []
        var replace: [(NSRange, InlineImageAttachment?)] = []
        storage.enumerateAttribute(.attachment, in: r) { v, sub, _ in
            guard let a = v as? NSTextAttachment else { return }
            if a is HorizontalRuleAttachment || a is TableAttachment { return }
            if let inline = a as? InlineImageAttachment {
                if let src = inline.src, src.lowercased().hasPrefix("data:"), let data = Self.decodeDataURL(src), onUploadInline != nil {
                    inline.src = nil
                    inline.isUploading = true
                    uploads.append((inline, data))
                }
                return
            }
            guard !isPlain, onUploadInline != nil,
                  let raw = a.contents ?? a.fileWrapper?.regularFileContents ?? a.image?.pngData(), let img = UIImage(data: raw) else {
                replace.append((sub, nil))
                return
            }
            let inline = InlineImageAttachment()
            inline.filename = a.fileWrapper?.preferredFilename ?? "image.png"
            inline.image = img
            inline.width = img.size.width * img.scale > 640 ? 640 : nil
            inline.bounds = CGRect(origin: .zero, size: fitted(RichTextHTML.displaySize(width: inline.width, natural: img.size)))
            inline.isUploading = true
            replace.append((sub, inline))
            uploads.append((inline, raw))
        }
        guard !replace.isEmpty || !uploads.isEmpty else { return }
        suppress = true
        storage.beginEditing()
        for (sub, inline) in replace.reversed() {
            if let inline { storage.addAttribute(.attachment, value: inline, range: sub) } else { storage.replaceCharacters(in: sub, with: "") }
        }
        storage.endEditing()
        suppress = false
        for (att, data) in uploads { onUploadInline?(att, data) }
    }

    private static func decodeDataURL(_ src: String) -> Data? {
        guard let comma = src.firstIndex(of: ","), src[..<comma].lowercased().hasSuffix(";base64") else { return nil }
        return Data(base64Encoded: String(src[src.index(after: comma)...]), options: .ignoreUnknownCharacters)
    }

    // MARK: Templates

    /// Puts a template in at the caret; while a `;shortcut` is typed, in its place.
    func insertTemplate(_ t: MailTemplate) {
        let source = fillTemplate?(t.html) ?? t.html
        var range = textView.selectedRange
        if let trigger, range.length == 0, range.location >= trigger.length {
            range = NSRange(location: range.location - trigger.length, length: trigger.length)
        }
        let text: NSAttributedString = isPlain
            ? NSAttributedString(string: RichTextHTML.plainText(source).trimmingCharacters(in: .newlines), attributes: textView.typingAttributes)
            : fragment(editorText(source, uploads: []), replacing: range)
        trigger = nil
        replace(range, with: text)
        onTemplate(t)
    }

    /// Puts plain text in at the caret (a template placeholder), in the text's current style.
    func insertText(_ string: String) {
        replace(textView.selectedRange, with: NSAttributedString(string: string, attributes: textView.typingAttributes))
    }

    /// Formatted text going in at `range`: several paragraphs (a list, say) end their own line,
    /// so the text after the caret stays a paragraph of its own instead of joining the last one.
    private func fragment(_ s: NSMutableAttributedString, replacing range: NSRange) -> NSMutableAttributedString {
        let text = trimmedTrailingNewline(s)
        let end = NSMaxRange(range)
        let ns = storage.string as NSString
        if text.string.contains("\n"), end < ns.length, ns.character(at: end) != 0x0A,
           let last = text.length > 0 ? text.attributes(at: text.length - 1, effectiveRange: nil) : nil {
            text.append(NSAttributedString(string: "\n", attributes: last))
        }
        return text
    }

    private func trimmedTrailingNewline(_ s: NSMutableAttributedString) -> NSMutableAttributedString {
        while s.length > 0, (s.string as NSString).character(at: s.length - 1) == 0x0A { s.deleteCharacters(in: NSRange(location: s.length - 1, length: 1)) }
        return s
    }

    /// Reads the text before the caret for a `;shortcut`.
    private func updateTrigger() {
        guard textView.isFirstResponder, textView.selectedRange.length == 0, textView.markedTextRange == nil else {
            if trigger != nil { trigger = nil }
            return
        }
        let loc = textView.selectedRange.location
        let start = max(0, loc - 40)
        let before = (storage.string as NSString).substring(with: NSRange(location: start, length: loc - start))
        let found = TemplateTrigger.find(before: before, templates: templates())
        if found != trigger { trigger = found }
    }

    // MARK: Pasting

    /// Pasted HTML (Safari, Mail, Excel) read like a draft, so what shows is what is sent.
    fileprivate func paste(html: String) {
        let text = editorText(html, uploads: [])
        guard text.length > 0 else { return }
        replace(textView.selectedRange, with: fragment(text, replacing: textView.selectedRange))
        adoptAttachments()
    }

    /// Text pasted or dropped by UIKit itself (RTF, Notes, Pages): brought to the shared styles.
    fileprivate func adoptPasted(_ range: NSRange) {
        guard range.length > 0, NSMaxRange(range) <= storage.length else { return }
        if isPlain {
            storage.setAttributes(typing, range: range)
            return
        }
        suppress = true
        storage.beginEditing()
        RichTextHTML.normalizePasted(storage, in: range, baseFont: baseFont)
        applyQuoteStyle(storage, in: range)
        storage.endEditing()
        suppress = false
        adoptAttachments(in: range)
        fit(storage)
        markChanged()
    }

    // MARK: Editing with undo

    /// Changes the text in `range` as one undoable step.
    private func edit(_ range: NSRange, _ change: (NSTextStorage) -> Void) {
        let paras = (storage.string as NSString).paragraphRange(for: range)
        let before = storage.attributedSubstring(from: paras)
        let length = storage.length
        let selection = textView.selectedRange
        suppress = true
        storage.beginEditing()
        change(storage)
        storage.endEditing()
        suppress = false
        let after = NSRange(location: paras.location, length: paras.length + storage.length - length)
        registerUndo(range: after, restore: before, selection: selection)
        textView.selectedRange = selection
        markChanged()
    }

    /// Replaces text (inserting, deleting) as one undoable step; the caret goes after it.
    private func replace(_ range: NSRange, with text: NSAttributedString) {
        guard NSMaxRange(range) <= storage.length else { return }
        let before = storage.attributedSubstring(from: range)
        let selection = textView.selectedRange
        suppress = true
        storage.beginEditing()
        storage.replaceCharacters(in: range, with: text)
        storage.endEditing()
        suppress = false
        registerUndo(range: NSRange(location: range.location, length: text.length), restore: before, selection: selection)
        textView.selectedRange = NSRange(location: range.location + text.length, length: 0)
        markChanged()
    }

    private func registerUndo(range: NSRange, restore: NSAttributedString, selection: NSRange) {
        guard let undo = textView.undoManager else { return }
        undo.registerUndo(withTarget: self) { editor in
            MainActor.assumeIsolated {
                guard NSMaxRange(range) <= editor.storage.length else { return }
                let current = editor.storage.attributedSubstring(from: range)
                let now = editor.textView.selectedRange
                editor.suppress = true
                editor.storage.beginEditing()
                editor.storage.replaceCharacters(in: range, with: restore)
                editor.storage.endEditing()
                editor.suppress = false
                editor.registerUndo(range: NSRange(location: range.location, length: restore.length), restore: current, selection: now)
                editor.textView.selectedRange = NSRange(location: min(selection.location, editor.storage.length), length: 0)
                editor.markChanged()
            }
        }
    }

    private func markChanged() {
        edited = true
        revision += 1
        textView.invalidateIntrinsicContentSize()
        refresh()
        onChange()
    }

    // MARK: Delegate

    func textViewDidChange(_ view: UITextView) {
        guard !suppress else { return }
        edited = true
        revision += 1
        view.invalidateIntrinsicContentSize()
        updateTrigger()
        onChange()
    }

    func textViewDidChangeSelection(_ view: UITextView) {
        guard !suppress else { return }
        typeAsParagraph()
        updateTrigger()
        refresh()
    }

    /// At the start of a line UIKit types with the previous line's attributes (a heading's bold
    /// size after it): the line's own paragraph format is used instead, and an empty last line
    /// after a heading or code block is body text.
    private func typeAsParagraph() {
        let sel = textView.selectedRange
        guard sel.length == 0, sel.location > 0 else { return }
        let p = (storage.string as NSString).paragraphRange(for: NSRange(location: sel.location, length: 0))
        guard sel.location == p.location else { return }
        var t = textView.typingAttributes
        let wasHeading = (t[.posternHeading] as? Int ?? 0) != 0
        if p.length > 0 {
            let own = storage.attributes(at: p.location, effectiveRange: nil)
            for k in [NSAttributedString.Key.posternHeading, .posternCodeBlock, .posternQuote, .posternQuotePlain, .posternIndent, .paragraphStyle] {
                t[k] = own[k]
            }
        } else {
            t[.posternHeading] = nil
            t[.posternCodeBlock] = nil
        }
        let heading = t[.posternHeading] as? Int ?? 0
        let f = t[.font] as? UIFont ?? baseFont
        t[.font] = RichTextHTML.runFont(t, heading: heading, codeBlock: t[.posternCodeBlock] as? Bool ?? false,
                                        bold: heading == 0 && !wasHeading && ComposeFonts.isBold(f), italic: ComposeFonts.isItalic(f), base: baseFont)
        textView.typingAttributes = t
    }

    /// Aa: the format panel in place of the keyboard, and back.
    func toggleFormats() {
        if showsFormats {
            showsFormats = false
            textView.inputView = nil
            formatHost = nil
        } else if let make = formatPanel {
            let host = make()
            let height = min(360, max(300, (textView.window?.bounds.height ?? 800) * 0.4))
            host.view.frame = CGRect(x: 0, y: 0, width: textView.window?.bounds.width ?? 400, height: height)
            host.view.autoresizingMask = [.flexibleWidth]
            formatHost = host
            textView.inputView = host.view
            showsFormats = true
        }
        if !textView.isFirstResponder { textView.becomeFirstResponder() }
        textView.reloadInputViews()
    }

    func textViewDidBeginEditing(_ view: UITextView) {
        isFocused = true
        onFocus(true)
        refresh()
    }

    func textViewDidEndEditing(_ view: UITextView) {
        isFocused = false
        if showsFormats {
            showsFormats = false
            textView.inputView = nil
            formatHost = nil
        }
        onFocus(false)
        updateTrigger()
    }

    func textView(_ view: UITextView, shouldChangeTextIn range: NSRange, replacementText replacement: String) -> Bool {
        // ;shortcut then Tab or Return puts the template in.
        if replacement == "\t" || replacement == "\n", range.length == 0, let t = trigger?.exact {
            insertTemplate(t)
            return false
        }
        guard !isPlain, range.length == 0 else { return true }
        // Tab in a list nests the item (Shift-Tab is a key command).
        if replacement == "\t", listKind != nil {
            indent()
            return false
        }
        if replacement == "\n" {
            let ns = storage.string as NSString
            let p = ns.paragraphRange(for: range)
            let content = ns.substring(with: p).trimmingCharacters(in: .newlines)
            // Return on an empty list item, quote line or indented line steps out of it, as in Mail.
            if content.isEmpty, listKind != nil || quoteLevel > 0 || indentLevel > 0 {
                if listKind != nil || indentLevel > 0 { outdent() } else { changeQuoteLevel(-1) }
                return false
            }
            // Return at the end of a heading or code block goes on in body text.
            let atEnd = range.location >= NSMaxRange(p) - ((p.length > 0 && ns.character(at: NSMaxRange(p) - 1) == 0x0A) ? 1 : 0)
            if atEnd, style != .body || (isCodeBlock && content.isEmpty) {
                replace(range, with: NSAttributedString(string: "\n", attributes: textView.typingAttributes))
                let next = (storage.string as NSString).paragraphRange(for: NSRange(location: textView.selectedRange.location, length: 0))
                if next.length > 0 {
                    suppress = true
                    storage.removeAttribute(.posternHeading, range: next)
                    storage.removeAttribute(.posternCodeBlock, range: next)
                    RichTextHTML.restyle(storage, range: next, base: baseFont)
                    suppress = false
                }
                var body = textView.typingAttributes
                body[.posternHeading] = nil
                body[.posternCodeBlock] = nil
                body[.font] = runFont(body)
                textView.typingAttributes = body
                refresh()
                return false
            }
        }
        return true
    }

    func textViewWritingToolsDidEnd(_ view: UITextView) {
        // Results arrive as UIKit text (fonts, lists): brought to the shared styles, like a paste.
        adoptPasted(fullRange)
    }

    func textView(_ view: UITextView, menuConfigurationFor item: UITextItem, defaultMenu: UIMenu) -> UITextItem.MenuConfiguration? {
        guard case .textAttachment(let a) = item.content, let att = a as? InlineImageAttachment else { return nil }
        return UITextItem.MenuConfiguration(menu: imageMenu(att))
    }

    func textView(_ view: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? {
        if let att = image(in: range) { return UIMenu(children: suggestedActions + [imageMenu(att)]) }
        guard !isPlain, range.length > 0 else { return nil }
        // Bold, Italic and Underline right in the selection's menu.
        let format = UIMenu(options: .displayInline, children: [
            UIAction(title: String(localized: "Bold"), image: UIImage(systemName: "bold"), state: isBold ? .on : .off) { [weak self] _ in self?.toggleBold() },
            UIAction(title: String(localized: "Italic"), image: UIImage(systemName: "italic"), state: isItalic ? .on : .off) { [weak self] _ in self?.toggleItalic() },
            UIAction(title: String(localized: "Underline"), image: UIImage(systemName: "underline"), state: isUnderline ? .on : .off) { [weak self] _ in self?.toggleUnderline() },
        ])
        return UIMenu(children: [format] + suggestedActions)
    }

    /// Picture Size, and Remove.
    func imageMenu(_ att: InlineImageAttachment) -> UIMenu {
        let sizes = Self.imageSizes.map { s in
            UIAction(title: s.name, state: att.width == s.width ? .on : .off) { [weak self] _ in self?.setImageWidth(att, s.width) }
        }
        let remove = UIAction(title: String(localized: "Remove Picture"), image: UIImage(systemName: "trash"), attributes: .destructive) { [weak self] _ in self?.remove(att) }
        return UIMenu(title: String(localized: "Picture Size"), image: UIImage(systemName: "photo"), children: [UIMenu(options: .displayInline, children: sizes), remove])
    }

    private func image(in range: NSRange) -> InlineImageAttachment? {
        guard storage.length > 0 else { return nil }
        let r = range.length > 0 ? range : NSRange(location: max(0, range.location - 1), length: range.location > 0 ? 1 : 0)
        guard r.length > 0, r.length <= 2, NSMaxRange(r) <= storage.length else { return nil }
        var found: InlineImageAttachment?
        storage.enumerateAttribute(.attachment, in: r) { v, _, stop in
            if let a = v as? InlineImageAttachment { found = a; stop.pointee = true }
        }
        return found
    }

    // MARK: State

    private func refresh() {
        let sel = textView.selectedRange
        let attrs: [NSAttributedString.Key: Any]
        if sel.length > 0, storage.length > 0 {
            attrs = storage.attributes(at: min(sel.location, storage.length - 1), effectiveRange: nil)
        } else {
            attrs = textView.typingAttributes
        }
        let f = attrs[.font] as? UIFont ?? baseFont
        let heading = attrs[.posternHeading] as? Int ?? 0
        set(\.isBold, heading == 0 && ComposeFonts.isBold(f))
        set(\.isItalic, ComposeFonts.isItalic(f))
        set(\.isUnderline, (attrs[.underlineStyle] as? Int ?? 0) != 0)
        set(\.isStrike, (attrs[.strikethroughStyle] as? Int ?? 0) != 0)
        set(\.isCode, attrs[.posternCode] as? Bool == true)
        set(\.isCodeBlock, attrs[.posternCodeBlock] as? Bool == true)
        let paragraph = attrs[.paragraphStyle] as? NSParagraphStyle
        let lists = paragraph?.textLists ?? []
        set(\.listKind, lists.last.map { Self.isOrdered($0) ? .numbered : .bullet })
        set(\.listDepth, lists.count)
        set(\.alignment, paragraph?.alignment ?? .natural)
        set(\.quoteLevel, attrs[.posternQuote] as? Int ?? 0)
        set(\.indentLevel, attrs[.posternIndent] as? Int ?? 0)
        set(\.style, RichTextStyle(rawValue: heading) ?? .body)
        set(\.colorHex, attrs[.posternColor] as? String)
        set(\.backgroundHex, attrs[.posternBackground] as? String)
        set(\.fontStack, attrs[.posternFontFamily] as? String)
        set(\.fontPx, attrs[.posternFontSize] as? Int)
        set(\.link, sel.length == 0 ? linkRange(at: sel.location).flatMap { storage.attribute(.link, at: $0.location, effectiveRange: nil) as? URL } : attrs[.link] as? URL)
        let img = image(in: sel)
        if img !== selectedImage { selectedImage = img }
    }

    /// Writes an observed property only when it changes (fewer redraws of the format bar).
    private func set<T: Equatable>(_ path: ReferenceWritableKeyPath<BodyEditor, T>, _ value: T) {
        if self[keyPath: path] != value { self[keyPath: path] = value }
    }
}

/// The text view: Bold, Italic and Underline (edit menu, ⌘B ⌘I ⌘U) go through the editor;
/// ⌘K adds a link, ⌘] and ⌘[ (and Shift-Tab in lists) indent; pasted HTML and pictures go in
/// the way they are sent.
final class ComposeTextView: UITextView {
    weak var controller: BodyEditor?

    override func toggleBoldface(_ sender: Any?) { controller?.toggleBold() }
    override func toggleItalics(_ sender: Any?) { controller?.toggleItalic() }
    override func toggleUnderline(_ sender: Any?) { controller?.toggleUnderline() }

    override var keyCommands: [UIKeyCommand]? {
        guard controller?.isPlain == false else { return super.keyCommands }
        let mine = [
            UIKeyCommand(title: String(localized: "Add Link"), action: #selector(addLinkCommand), input: "k", modifierFlags: .command),
            UIKeyCommand(title: String(localized: "Indent"), action: #selector(indentCommand), input: "]", modifierFlags: .command),
            UIKeyCommand(title: String(localized: "Outdent"), action: #selector(outdentCommand), input: "[", modifierFlags: .command),
            UIKeyCommand(title: String(localized: "Increase Quote Level"), action: #selector(quoteCommand), input: "'", modifierFlags: .command),
            UIKeyCommand(title: String(localized: "Decrease Quote Level"), action: #selector(unquoteCommand), input: "'", modifierFlags: [.command, .alternate]),
            UIKeyCommand(title: String(localized: "Strikethrough"), action: #selector(strikeCommand), input: "x", modifierFlags: [.command, .shift]),
            UIKeyCommand(title: String(localized: "Outdent"), action: #selector(shiftTabCommand), input: "\t", modifierFlags: .shift),
        ]
        mine.last?.wantsPriorityOverSystemBehavior = true
        mine.last?.attributes = .hidden
        return (super.keyCommands ?? []) + mine
    }

    @objc private func addLinkCommand() { controller?.onLinkRequest() }
    @objc private func indentCommand() { controller?.indent() }
    @objc private func outdentCommand() { controller?.outdent() }
    @objc private func quoteCommand() { controller?.changeQuoteLevel(1) }
    @objc private func unquoteCommand() { controller?.changeQuoteLevel(-1) }
    @objc private func strikeCommand() { controller?.toggleStrike() }
    @objc private func shiftTabCommand() {
        guard let c = controller else { return }
        if c.listKind != nil || c.indentLevel > 0 { c.outdent() }
    }

    /// Backspace at the start of a list item, quote or indented line takes it out a level first.
    override func deleteBackward() {
        if let c = controller, !c.isPlain, selectedRange.length == 0 {
            let ns = (text ?? "") as NSString
            let p = ns.paragraphRange(for: NSRange(location: selectedRange.location, length: 0))
            if selectedRange.location == p.location, c.listKind != nil || c.quoteLevel > 0 || c.indentLevel > 0 {
                if c.listKind != nil || c.indentLevel > 0 { c.outdent() } else { c.changeQuoteLevel(-1) }
                return
            }
        }
        super.deleteBackward()
    }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        if action == #selector(paste(_:)), UIPasteboard.general.hasImages { return true }
        return super.canPerformAction(action, withSender: sender)
    }

    override func paste(_ sender: Any?) {
        guard let c = controller else { return super.paste(sender) }
        let pb = UIPasteboard.general
        if c.isPlain {
            if let s = pb.string { insertText(s) }
            return
        }
        // HTML first: a table from Excel or Numbers stays a table, not a picture of one.
        if let data = pb.data(forPasteboardType: UTType.html.identifier), let html = String(data: data, encoding: .utf8), !html.isEmpty {
            c.paste(html: html)
            return
        }
        if pb.hasImages, !pb.hasStrings, !pb.contains(pasteboardTypes: [UTType.rtf.identifier, UTType.flatRTFD.identifier]) {
            for (i, item) in pb.itemProviders.enumerated() {
                for type in [UTType.png, .jpeg, .heic, .gif, .image] where item.hasItemConformingToTypeIdentifier(type.identifier) {
                    let name = "Image \(i + 1).\(type.preferredFilenameExtension ?? "png")"
                    item.loadDataRepresentation(forTypeIdentifier: type.identifier) { data, _ in
                        guard let data else { return }
                        Task { @MainActor in _ = c.insertImage(data, filename: name) }
                    }
                    break
                }
            }
            return
        }
        let start = selectedRange.location
        super.paste(sender)
        c.adoptPasted(NSRange(location: start, length: max(0, selectedRange.location - start)))
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        controller?.widthChanged(bounds.width - textContainerInset.left - textContainerInset.right)
    }
}

/// The message text in SwiftUI.
struct BodyInput: UIViewRepresentable {
    let editor: BodyEditor
    let wantsFocus: Bool
    var minHeight: CGFloat = 180

    func makeUIView(context: Context) -> ComposeTextView { editor.textView }

    func updateUIView(_ view: ComposeTextView, context: Context) {
        view.isUserInteractionEnabled = context.environment.isEnabled
        if wantsFocus, !view.isFirstResponder {
            Task { @MainActor in
                if wantsFocus { view.becomeFirstResponder() }
            }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: ComposeTextView, context: Context) -> CGSize? {
        let width = proposal.width ?? 320
        let height = uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        return CGSize(width: width, height: max(height, minHeight))
    }
}
