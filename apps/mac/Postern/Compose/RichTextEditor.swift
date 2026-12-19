import AppKit
import Observation
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// Owns the compose text view: the HTML going in and out, formatting commands for the
/// toolbar and the Format menu, pictures and dropped files.
@MainActor
@Observable
final class RichTextController: NSObject, NSTextViewDelegate {
    private(set) var isBold = false
    private(set) var isItalic = false
    private(set) var isUnderline = false
    private(set) var isStrike = false
    private(set) var listKind: ListKind?
    private(set) var quoteLevel = 0
    private(set) var style: RichTextStyle = .body
    /// The chosen colour at the selection ("#rrggbb"), nil for the default text colour.
    private(set) var colorHex: String?
    /// The text view has keyboard focus (the format bar shows what applies there).
    private(set) var isFocused = false

    enum ListKind { case bullet, numbered }

    /// The colours of the format bar's colour menu (Mail's palette, readable in light and dark).
    static let palette: [(name: String, hex: String)] = [
        (String(localized: "Red"), "#d93025"), (String(localized: "Orange"), "#e8710a"), (String(localized: "Yellow"), "#b58b00"),
        (String(localized: "Green"), "#188038"), (String(localized: "Blue"), "#1a73e8"), (String(localized: "Purple"), "#8430ce"),
        (String(localized: "Grey"), "#6b6b70"),
    ]

    @ObservationIgnored var onChange: (() -> Void)?
    /// The selection bar's Link button.
    @ObservationIgnored var onLink: (() -> Void)?
    @ObservationIgnored private lazy var selectionBar = SelectionFormatBar(editor: self)
    @ObservationIgnored var onFiles: (([URL], Bool) -> Void)?
    @ObservationIgnored var onImageData: ((Data, String) -> Void)?
    /// A file that arrived as data (a document scanned with an iPhone): attached, not inline.
    @ObservationIgnored var onFileData: ((Data, String, String) -> Void)?
    /// A picture already in the text that still has to be uploaded (pasted from another app).
    @ObservationIgnored var onUploadInline: ((InlineImageAttachment, Data) -> Void)?
    @ObservationIgnored var templates: () -> [MailTemplate] = { [] }
    /// A template was put in with its ;shortcut (the message takes its subject).
    @ObservationIgnored var onTemplate: ((MailTemplate) -> Void)?
    /// Fills a template's placeholders ({first name}, …); `{cursor}` becomes the marker given.
    @ObservationIgnored var fillTemplate: ((String, String) -> String)?
    /// Settings ▸ Reading & Sending ▸ Send with ↩.
    @ObservationIgnored var sendsOnReturn: () -> Bool = { false }
    @ObservationIgnored var onSend: (() -> Void)?
    @ObservationIgnored let textView: ComposeTextView
    @ObservationIgnored private var suppress = false

    static let baseFont = NSFont.systemFont(ofSize: 14)

    override init() {
        // TextKit 1: list markers and attachments behave the way RichTextHTML expects.
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        storage.addLayoutManager(layout)
        let container = NSTextContainer(size: NSSize(width: 600, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        layout.addTextContainer(container)
        textView = ComposeTextView(frame: NSRect(x: 0, y: 0, width: 600, height: 200), textContainer: container)
        super.init()
        let tv = textView
        tv.controller = self
        tv.delegate = self
        tv.isRichText = true
        tv.importsGraphics = true
        tv.allowsUndo = true
        tv.isEditable = true
        tv.isSelectable = true
        tv.usesFindBar = true
        tv.isIncrementalSearchingEnabled = true
        tv.isContinuousSpellCheckingEnabled = true
        // Its own choice (Edit ▸ Spelling and Grammar ▸ Check Grammar With Spelling), kept for
        // every compose window; not tied to text replacement.
        tv.isGrammarCheckingEnabled = ComposeTextView.checksGrammar
        tv.isAutomaticSpellingCorrectionEnabled = NSSpellChecker.isAutomaticSpellingCorrectionEnabled
        tv.isAutomaticQuoteSubstitutionEnabled = NSSpellChecker.isAutomaticQuoteSubstitutionEnabled
        tv.isAutomaticDashSubstitutionEnabled = NSSpellChecker.isAutomaticDashSubstitutionEnabled
        tv.isAutomaticTextReplacementEnabled = NSSpellChecker.isAutomaticTextReplacementEnabled
        tv.isAutomaticLinkDetectionEnabled = true
        tv.usesFontPanel = false
        tv.usesRuler = false
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 6)
        tv.font = Self.baseFont
        tv.typingAttributes = Self.typing
        tv.linkTextAttributes = [.foregroundColor: NSColor.linkColor, .underlineStyle: NSUnderlineStyle.single.rawValue, .cursor: NSCursor.pointingHand]
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.autoresizingMask = [.width]
        tv.minSize = NSSize(width: 0, height: 120)
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        tv.setAccessibilityLabel(String(localized: "Message text"))
        tv.setAccessibilityIdentifier("compose.body")
        tv.registerForDraggedTypes([.fileURL, .png, .tiff, .URL, .string])
    }

    static var typing: [NSAttributedString.Key: Any] {
        [.font: baseFont, .foregroundColor: NSColor.textColor, .paragraphStyle: NSParagraphStyle.default]
    }

    // MARK: HTML in and out

    func setHTML(_ html: String, images: [String: (Data, Upload)]) {
        suppress = true
        defer { suppress = false }
        let text = editorText(html, images: images)
        textView.textStorage?.setAttributedString(text)
        textView.typingAttributes = Self.typing
        textView.undoManager?.removeAllActions()
        updateState()
    }

    func appendHTML(_ html: String, asQuote: Bool = false) {
        let text = editorText(html, images: [:])
        if asQuote {
            text.addAttribute(.posternQuote, value: 1, range: NSRange(location: 0, length: text.length))
            applyQuoteStyle(text)
        }
        guard let storage = textView.textStorage else { return }
        let sep = NSAttributedString(string: storage.length > 0 ? "\n" : "", attributes: Self.typing)
        let range = NSRange(location: storage.length, length: 0)
        let insert = NSMutableAttributedString(attributedString: sep)
        insert.append(text)
        if textView.shouldChangeText(in: range, replacementString: insert.string) {
            storage.replaceCharacters(in: range, with: insert)
            textView.didChangeText()
        }
    }

    /// HTML as editor text. Every picture stays: the draft's own uploads are shown from their
    /// data; others (web, `data:`, another draft's or a signature's) are kept as they came.
    private func editorText(_ html: String, images: [String: (Data, Upload)]) -> NSMutableAttributedString {
        let text = RichTextHTML.editorText(from: html, baseFont: Self.baseFont) { ref in
            guard let (data, upload) = images[ref.src] else { return nil }
            let att = makeAttachment(data, filename: upload.filename, width: ref.width)
            att.contentId = upload.contentId
            att.uploadId = upload.id
            att.alt = ref.alt
            return att
        }
        applyQuoteStyle(text)
        loadHubPictures(in: text)
        return text
    }

    /// Loads a signature picture from the Hub (set by the compose window).
    var loadPicture: ((ID) async -> Data?)?

    /// Signature pictures on the Hub (`/api/v1/uploads/<id>`) are kept by their address and
    /// show a placeholder; this swaps in the real picture once it is loaded.
    private func loadHubPictures(in text: NSAttributedString) {
        guard let load = loadPicture else { return }
        text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            guard let att = v as? InlineImageAttachment, att.uploadId == nil, let src = att.src,
                  let id = SignatureHTML.pictureIDs(in: src).first else { return }
            Task { @MainActor [weak self, weak att] in
                guard let data = await load(id), let att, let img = NSImage(data: data) else { return }
                att.image = img
                if att.width == nil, att.htmlWidth == nil {
                    let size = img.size.width > 480 ? NSSize(width: 480, height: img.size.height * 480 / img.size.width) : img.size
                    att.bounds = NSRect(origin: .zero, size: size)
                }
                if let tv = self?.textView, let lm = tv.layoutManager {
                    let all = NSRange(location: 0, length: tv.textStorage?.length ?? 0)
                    lm.invalidateLayout(forCharacterRange: all, actualCharacterRange: nil)
                    lm.invalidateDisplay(forCharacterRange: all)
                }
            }
        }
    }

    func html() -> String {
        guard let storage = textView.textStorage else { return DraftHTML.emptyBody }
        return RichTextHTML.html(from: storage)
    }

    func inlineUploadIds() -> [ID] {
        var out: [ID] = []
        textView.textStorage?.enumerateAttribute(.attachment, in: NSRange(location: 0, length: textView.textStorage?.length ?? 0)) { v, _, _ in
            if let a = v as? InlineImageAttachment, let id = a.uploadId { out.append(id) }
        }
        return out
    }

    func inlineUploadsPending() -> Bool {
        var pending = false
        textView.textStorage?.enumerateAttribute(.attachment, in: NSRange(location: 0, length: textView.textStorage?.length ?? 0)) { v, _, _ in
            if let a = v as? InlineImageAttachment, a.isUploading { pending = true }
        }
        return pending
    }

    // MARK: Pictures

    /// A picture shown at most `RichTextHTML.maxImageWidth` wide; it is sent with that width, so
    /// the recipient sees it as it is shown here.
    private func makeAttachment(_ data: Data, filename: String, width: Int? = nil) -> InlineImageAttachment {
        let att = InlineImageAttachment()
        att.filename = filename
        if let img = NSImage(data: data) {
            let maxW = RichTextHTML.maxImageWidth
            let want = width.map { min(CGFloat($0), maxW) } ?? min(img.size.width, maxW)
            let size = NSSize(width: want, height: img.size.height * want / max(1, img.size.width))
            att.image = img
            att.bounds = NSRect(origin: .zero, size: size)
            att.width = Int(size.width.rounded())
        }
        return att
    }

    func insertImage(_ data: Data, filename: String) -> InlineImageAttachment {
        let att = makeAttachment(data, filename: filename)
        att.isUploading = true
        let s = NSAttributedString(attachment: att)
        let range = textView.selectedRange()
        if textView.shouldChangeText(in: range, replacementString: "\u{FFFC}") {
            textView.textStorage?.replaceCharacters(in: range, with: s)
            textView.didChangeText()
        }
        return att
    }

    func remove(_ att: InlineImageAttachment) {
        guard let storage = textView.textStorage else { return }
        storage.enumerateAttribute(.attachment, in: NSRange(location: 0, length: storage.length), options: .reverse) { v, r, _ in
            if (v as? InlineImageAttachment) === att { storage.deleteCharacters(in: r) }
        }
    }

    // MARK: Formatting

    func focus() {
        textView.window?.makeFirstResponder(textView)
    }

    func toggleBold() { toggleTrait(.boldFontMask) }
    func toggleItalic() { toggleTrait(.italicFontMask) }

    private func toggleTrait(_ trait: NSFontTraitMask) {
        let fm = NSFontManager.shared
        let on: Bool
        switch trait {
        case .boldFontMask: on = !isBold
        default: on = !isItalic
        }
        apply { s, r in
            s.enumerateAttribute(.font, in: r) { v, sub, _ in
                let f = (v as? NSFont) ?? Self.baseFont
                s.addAttribute(.font, value: on ? fm.convert(f, toHaveTrait: trait) : fm.convert(f, toNotHaveTrait: trait), range: sub)
            }
        } typing: { attrs in
            let f = (attrs[.font] as? NSFont) ?? Self.baseFont
            attrs[.font] = on ? fm.convert(f, toHaveTrait: trait) : fm.convert(f, toNotHaveTrait: trait)
        }
    }

    func toggleUnderline() { toggleLine(.underlineStyle, on: !isUnderline) }
    func toggleStrike() { toggleLine(.strikethroughStyle, on: !isStrike) }

    private func toggleLine(_ key: NSAttributedString.Key, on: Bool) {
        apply { s, r in
            if on { s.addAttribute(key, value: NSUnderlineStyle.single.rawValue, range: r) } else { s.removeAttribute(key, range: r) }
        } typing: { attrs in
            attrs[key] = on ? NSUnderlineStyle.single.rawValue : nil
        }
    }

    /// Runs a change on the selection, or on the typing attributes when nothing is selected.
    private func apply(_ change: (NSTextStorage, NSRange) -> Void, typing: (inout [NSAttributedString.Key: Any]) -> Void) {
        let r = textView.selectedRange()
        if r.length == 0 {
            var t = textView.typingAttributes
            typing(&t)
            textView.typingAttributes = t
        } else if let s = textView.textStorage, textView.shouldChangeText(in: r, replacementString: nil) {
            s.beginEditing()
            change(s, r)
            s.endEditing()
            textView.didChangeText()
        }
        updateState()
    }

    func toggleList(_ kind: ListKind) {
        guard let s = textView.textStorage else { return }
        let ns = s.string as NSString
        let sel = textView.selectedRange()
        let paras = ns.paragraphRange(for: sel)
        let removing = listKind == kind
        let list = NSTextList(markerFormat: kind == .bullet ? .disc : .decimal, options: 0)
        guard textView.shouldChangeText(in: paras, replacementString: nil) else { return }
        s.beginEditing()
        // Walk paragraphs from the end so ranges stay valid while markers change length.
        var starts: [Int] = []
        var loc = paras.location
        repeat {
            let p = (s.string as NSString).paragraphRange(for: NSRange(location: loc, length: 0))
            starts.append(p.location)
            loc = NSMaxRange(p)
        } while loc < NSMaxRange(paras)
        var number = starts.count
        for start in starts.reversed() {
            let p = (s.string as NSString).paragraphRange(for: NSRange(location: start, length: 0))
            // Remove an existing marker ("\t•\t", "\t1.\t").
            let head = (s.string as NSString).substring(with: NSRange(location: p.location, length: min(16, p.length)))
            if let m = head.firstMatch(of: /^\t[^\t\n]{0,10}\t/) {
                s.deleteCharacters(in: NSRange(location: p.location, length: (String(m.output) as NSString).length))
            }
            let p2 = (s.string as NSString).paragraphRange(for: NSRange(location: start, length: 0))
            let style = ((p2.length > 0 ? s.attribute(.paragraphStyle, at: p2.location, effectiveRange: nil) : nil) as? NSParagraphStyle)?.mutableCopy() as? NSMutableParagraphStyle ?? NSMutableParagraphStyle()
            if removing {
                style.textLists = []
                style.headIndent = 0
                style.firstLineHeadIndent = 0
            } else {
                style.textLists = [list]
                style.headIndent = 28
                style.firstLineHeadIndent = 0
                style.tabStops = [NSTextTab(textAlignment: .right, location: 14), NSTextTab(textAlignment: .left, location: 28)]
                let marker = "\t\(list.marker(forItemNumber: number))\t"
                let attrs = p2.length > 0 ? s.attributes(at: p2.location, effectiveRange: nil) : Self.typing
                s.insert(NSAttributedString(string: marker, attributes: attrs), at: p2.location)
            }
            let p3 = (s.string as NSString).paragraphRange(for: NSRange(location: start, length: 0))
            s.addAttribute(.paragraphStyle, value: style, range: p3)
            number -= 1
        }
        s.endEditing()
        textView.didChangeText()
        var t = textView.typingAttributes
        if let p = s.length > 0 ? s.attribute(.paragraphStyle, at: min(textView.selectedRange().location, s.length - 1), effectiveRange: nil) : nil { t[.paragraphStyle] = p }
        textView.typingAttributes = t
        updateState()
    }

    /// Body, Heading or Subheading for the paragraphs of the selection.
    func setStyle(_ new: RichTextStyle) {
        guard let s = textView.textStorage else { return }
        let paras = (s.string as NSString).paragraphRange(for: textView.selectedRange())
        if paras.length == 0 {
            var t = textView.typingAttributes
            t[.font] = new.font(base: Self.baseFont)
            t[.posternHeading] = new == .body ? nil : new.rawValue
            textView.typingAttributes = t
            updateState()
            return
        }
        guard textView.shouldChangeText(in: paras, replacementString: nil) else { return }
        s.beginEditing()
        s.enumerateAttribute(.font, in: paras) { v, r, _ in
            let f = (v as? NSFont) ?? Self.baseFont
            let italic = NSFontManager.shared.traits(of: f).contains(.italicFontMask)
            var font = new.font(base: Self.baseFont)
            if italic { font = NSFontManager.shared.convert(font, toHaveTrait: .italicFontMask) }
            s.addAttribute(.font, value: font, range: r)
        }
        if new == .body { s.removeAttribute(.posternHeading, range: paras) } else { s.addAttribute(.posternHeading, value: new.rawValue, range: paras) }
        s.endEditing()
        textView.didChangeText()
        var t = textView.typingAttributes
        t[.font] = new.font(base: Self.baseFont)
        t[.posternHeading] = new == .body ? nil : new.rawValue
        textView.typingAttributes = t
        updateState()
    }

    /// Colours the selection (or what is typed next); nil goes back to the default colour.
    func setColor(_ hex: String?) {
        let color = hex.flatMap(NSColor.init(posternHex:))
        apply { s, r in
            if let hex, let color {
                s.addAttribute(.foregroundColor, value: color, range: r)
                s.addAttribute(.posternColor, value: hex, range: r)
            } else {
                s.removeAttribute(.posternColor, range: r)
                s.addAttribute(.foregroundColor, value: NSColor.textColor, range: r)
            }
        } typing: { attrs in
            attrs[.foregroundColor] = color ?? NSColor.textColor
            attrs[.posternColor] = color == nil ? nil : hex
        }
    }

    /// The format bar's Quote button: quotes the paragraphs, or unquotes them.
    func toggleQuote() {
        changeQuoteLevel(quoteLevel > 0 ? -quoteLevel : 1)
    }

    func changeQuoteLevel(_ delta: Int) {
        guard let s = textView.textStorage else { return }
        let paras = (s.string as NSString).paragraphRange(for: textView.selectedRange())
        var level = max(0, min(4, (textView.typingAttributes[.posternQuote] as? Int ?? 0) + delta))
        // An empty line at the end has no characters: only what is typed next changes.
        if paras.length > 0 {
            guard textView.shouldChangeText(in: paras, replacementString: nil) else { return }
            s.beginEditing()
            var loc = paras.location
            repeat {
                let p = (s.string as NSString).paragraphRange(for: NSRange(location: loc, length: 0))
                let level = max(0, min(4, ((p.length > 0 ? s.attribute(.posternQuote, at: p.location, effectiveRange: nil) : nil) as? Int ?? 0) + delta))
                if level == 0 { s.removeAttribute(.posternQuote, range: p) } else { s.addAttribute(.posternQuote, value: level, range: p) }
                loc = NSMaxRange(p)
            } while loc < NSMaxRange(paras)
            applyQuoteStyle(s, in: paras)
            s.endEditing()
            textView.didChangeText()
            level = quoteLevelAt(textView.selectedRange().location)
        }
        var t = textView.typingAttributes
        RichTextHTML.setTypingQuote(&t, level: level)
        textView.typingAttributes = t
        textView.updateInsertionPointStateAndRestartTimer(true)
        textView.needsDisplay = true
        updateState()
    }

    /// Quote blocks look like Mail's: indented, in the secondary colour.
    private func applyQuoteStyle(_ s: NSMutableAttributedString, in range: NSRange? = nil) {
        let r = range ?? NSRange(location: 0, length: s.length)
        s.enumerateAttribute(.posternQuote, in: r) { v, sub, _ in
            let level = v as? Int ?? 0
            let style = ((sub.length > 0 ? s.attribute(.paragraphStyle, at: sub.location, effectiveRange: nil) : nil) as? NSParagraphStyle)?.mutableCopy() as? NSMutableParagraphStyle ?? NSMutableParagraphStyle()
            if style.textLists.isEmpty {
                style.headIndent = CGFloat(level) * 14
                style.firstLineHeadIndent = CGFloat(level) * 14
            }
            s.addAttribute(.paragraphStyle, value: style, range: sub)
            s.enumerateAttribute(.posternColor, in: sub) { c, run, _ in
                if c == nil { s.addAttribute(.foregroundColor, value: level > 0 ? NSColor.secondaryLabelColor : NSColor.textColor, range: run) }
            }
        }
    }

    private func quoteLevelAt(_ loc: Int) -> Int {
        guard let s = textView.textStorage, s.length > 0 else { return 0 }
        return s.attribute(.posternQuote, at: min(loc, s.length - 1), effectiveRange: nil) as? Int ?? 0
    }

    func addLink(_ url: URL) {
        let r = textView.selectedRange()
        guard let s = textView.textStorage else { return }
        if r.length == 0 {
            let text = NSAttributedString(string: url.absoluteString, attributes: Self.typing.merging([.link: url]) { $1 })
            if textView.shouldChangeText(in: r, replacementString: text.string) {
                s.replaceCharacters(in: r, with: text)
                textView.didChangeText()
            }
        } else if textView.shouldChangeText(in: r, replacementString: nil) {
            s.addAttribute(.link, value: url, range: r)
            textView.didChangeText()
        }
    }

    func removeLink() {
        let r = textView.selectedRange()
        guard r.length > 0, let s = textView.textStorage, textView.shouldChangeText(in: r, replacementString: nil) else { return }
        s.removeAttribute(.link, range: r)
        textView.didChangeText()
    }

    var selectedLink: URL? {
        guard let s = textView.textStorage, s.length > 0 else { return nil }
        let loc = min(textView.selectedRange().location, s.length - 1)
        return s.attribute(.link, at: loc, effectiveRange: nil) as? URL
    }

    var selectedText: String {
        (textView.string as NSString).substring(with: textView.selectedRange())
    }

    func clearFormatting() {
        apply { s, r in
            s.setAttributes(Self.typing, range: r)
        } typing: { attrs in
            attrs = Self.typing
        }
    }

    /// Marks where {cursor} was while the template's text is read (a private-use character).
    static let cursorMarker = "\u{E000}"

    /// Puts a template's text in at the caret, pictures included, with its placeholders filled
    /// in; the caret goes where the template says {cursor}, else after the inserted text.
    func insertTemplate(_ t: MailTemplate) {
        let html = fillTemplate?(t.html, Self.cursorMarker) ?? t.html
        let text = editorText(html, images: [:])
        var caret: Int?
        let found = (text.string as NSString).range(of: Self.cursorMarker)
        if found.location != NSNotFound {
            caret = found.location
            text.replaceCharacters(in: found, with: "")
            // Any further markers (a template with {cursor} twice) go too.
            var more = (text.string as NSString).range(of: Self.cursorMarker)
            while more.location != NSNotFound {
                text.replaceCharacters(in: more, with: "")
                more = (text.string as NSString).range(of: Self.cursorMarker)
            }
        }
        let r = textView.selectedRange()
        if textView.shouldChangeText(in: r, replacementString: text.string) {
            textView.textStorage?.replaceCharacters(in: r, with: text)
            textView.didChangeText()
            textView.setSelectedRange(NSRange(location: r.location + (caret ?? text.length), length: 0))
        }
        onTemplate?(t)
    }

    // MARK: Pasted content

    /// HTML from another app (a web page, Word, Pages): read like a draft, so what shows is what
    /// is sent. nil when it has nothing to insert.
    func pastedText(html: String) -> NSAttributedString? {
        let text = editorText(html, images: [:])
        return text.length > 0 ? text : nil
    }

    /// Makes text just pasted or dropped sendable as it shows: fonts and backgrounds become the
    /// editor's (colours, bold, italic, links and lists stay); pictures are uploaded inline;
    /// web pictures are shown (and sent as links to the same address).
    /// `normalize`: false for text already read by `pastedText`.
    func adoptPasted(_ range: NSRange, normalize: Bool) {
        guard let s = textView.textStorage, range.length > 0, NSMaxRange(range) <= s.length,
              textView.shouldChangeText(in: range, replacementString: nil) else { return }
        suppress = true
        s.beginEditing()
        if normalize {
            RichTextHTML.normalizePasted(s, in: range, baseFont: Self.baseFont)
            applyQuoteStyle(s, in: range)
        }
        var uploads: [(InlineImageAttachment, Data)] = []
        var remote: [InlineImageAttachment] = []
        var replace: [(NSRange, InlineImageAttachment?)] = []
        s.enumerateAttribute(.attachment, in: range) { v, r, _ in
            guard let a = v as? NSTextAttachment else { return }
            if let inline = a as? InlineImageAttachment {
                if let src = inline.src, src.lowercased().hasPrefix("data:"), let data = Self.decodeDataURL(src) {
                    // Embedded pictures go up as uploads: kept as data: they'd bloat the draft.
                    inline.src = nil
                    uploads.append((inline, data))
                } else if inline.src?.lowercased().hasPrefix("http") == true {
                    remote.append(inline)
                }
                return
            }
            // A picture from RTF / RTFD (Pages, TextEdit, Notes, this editor's own copy).
            guard let raw = a.fileWrapper?.regularFileContents ?? a.contents ?? a.image?.tiffRepresentation, let img = NSImage(data: raw) else {
                replace.append((r, nil))
                return
            }
            let name = a.fileWrapper?.preferredFilename ?? "image.png"
            let ext = (name as NSString).pathExtension.lowercased()
            var data = raw, filename = name
            if !["png", "jpg", "jpeg", "gif"].contains(ext) {
                guard let tiff = img.tiffRepresentation, let png = NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]) else {
                    replace.append((r, nil))
                    return
                }
                data = png
                filename = (name as NSString).deletingPathExtension + ".png"
            }
            let inline = makeAttachment(data, filename: filename)
            replace.append((r, inline))
            uploads.append((inline, data))
        }
        for (r, inline) in replace.reversed() {
            if let inline { s.addAttribute(.attachment, value: inline, range: r) } else { s.replaceCharacters(in: r, with: "") }
        }
        s.endEditing()
        // Same event as the paste: one Undo takes both back.
        textView.didChangeText()
        suppress = false
        for (att, data) in uploads {
            att.isUploading = true
            onUploadInline?(att, data)
        }
        for att in remote { loadRemote(att) }
        onChange?()
    }

    private static func decodeDataURL(_ src: String) -> Data? {
        guard let comma = src.firstIndex(of: ","), src[..<comma].lowercased().hasSuffix(";base64") else { return nil }
        return Data(base64Encoded: String(src[src.index(after: comma)...]), options: .ignoreUnknownCharacters)
    }

    /// Shows a pasted web picture (the user pasted it from that page: the request is theirs).
    private func loadRemote(_ att: InlineImageAttachment) {
        guard let src = att.src, let url = URL(string: src) else { return }
        Task { [weak self] in
            guard let (data, _) = try? await URLSession.shared.data(from: url), let img = NSImage(data: data), let self else { return }
            let maxW = RichTextHTML.maxImageWidth
            let w = att.width.map { min(CGFloat($0), maxW) } ?? min(img.size.width, maxW)
            att.image = img
            att.bounds = NSRect(origin: .zero, size: NSSize(width: w, height: img.size.height * w / max(1, img.size.width)))
            att.width = Int(w.rounded())
            if let s = self.textView.textStorage {
                s.enumerateAttribute(.attachment, in: NSRange(location: 0, length: s.length)) { v, r, stop in
                    if (v as? InlineImageAttachment) === att {
                        self.textView.layoutManager?.invalidateLayout(forCharacterRange: r, actualCharacterRange: nil)
                        stop.pointee = true
                    }
                }
            }
            self.onChange?()
        }
    }

    // MARK: Tables and emoji

    /// The table that is selected (a click on it selects it), to edit it in the table sheet.
    var selectedTable: TableAttachment? {
        let r = textView.selectedRange()
        guard r.length == 1, let s = textView.textStorage, NSMaxRange(r) <= s.length else { return nil }
        return s.attribute(.attachment, at: r.location, effectiveRange: nil) as? TableAttachment
    }

    /// A table alone in its paragraph (it replaces the selection).
    func insertTable(_ table: TableAttachment) {
        guard let s = textView.textStorage else { return }
        let r = textView.selectedRange()
        let ns = s.string as NSString
        let text = NSMutableAttributedString()
        if r.location > 0, ns.character(at: r.location - 1) != 0x0A { text.append(NSAttributedString(string: "\n", attributes: Self.typing)) }
        let att = NSMutableAttributedString(attachment: table)
        att.addAttributes(Self.typing, range: NSRange(location: 0, length: att.length))
        text.append(att)
        if NSMaxRange(r) >= ns.length || ns.character(at: NSMaxRange(r)) != 0x0A { text.append(NSAttributedString(string: "\n", attributes: Self.typing)) }
        if textView.shouldChangeText(in: r, replacementString: text.string) {
            s.replaceCharacters(in: r, with: text)
            textView.didChangeText()
            textView.setSelectedRange(NSRange(location: r.location + text.length, length: 0))
            textView.typingAttributes = Self.typing
        }
        focus()
        updateState()
    }

    /// The system's Emoji & Symbols picker, typing into the message.
    func showEmojiPicker() {
        focus()
        NSApp.orderFrontCharacterPalette(nil)
    }

    // MARK: Selection bar

    /// Shows the small format bar at a selection, hides it otherwise. Not while the mouse is
    /// still dragging (the text view asks again after mouse up).
    func updateSelectionBar() {
        guard NSEvent.pressedMouseButtons == 0 else { return }
        selectionBar.update(textView)
    }

    func hideSelectionBar() { selectionBar.hide() }

    // MARK: Delegate

    func textDidChange(_ notification: Notification) {
        guard !suppress else { return }
        onChange?()
    }

    func textViewDidChangeSelection(_ notification: Notification) {
        updateState()
        if textView.selectedRange().length == 0 { hideSelectionBar() } else { updateSelectionBar() }
    }

    func textView(_ textView: NSTextView, shouldChangeTextIn range: NSRange, replacementString: String?) -> Bool {
        // Typing or deleting dismisses the bar; formatting (no new string) keeps it.
        if replacementString != nil { hideSelectionBar() }
        return true
    }

    func textView(_ textView: NSTextView, doCommandBy selector: Selector) -> Bool {
        // ";shortcut" then Tab (or Return) inserts a template; the ";" must start a word.
        if selector == #selector(NSResponder.insertTab(_:)) || selector == #selector(NSResponder.insertNewline(_:)) {
            let loc = textView.selectedRange().location
            let before = (textView.string as NSString).substring(with: NSRange(location: max(0, loc - 40), length: min(40, loc)))
            if let hit = ComposeText.templateAtCaret(before, templates: templates(), shortcut: \.shortcut) {
                textView.setSelectedRange(NSRange(location: loc - hit.length, length: hit.length))
                insertTemplate(hit.template)
                return true
            }
        }
        // Send with ↩: Return sends, Shift-Return (or Option-Return) starts a new line.
        if selector == #selector(NSResponder.insertNewline(_:)), sendsOnReturn(), !textView.hasMarkedText(),
           !(NSApp.currentEvent?.modifierFlags.contains(.shift) ?? false) {
            onSend?()
            return true
        }
        // Return at the end of a heading goes on in body text (as in the web editor).
        if selector == #selector(NSResponder.insertNewline(_:)), style != .body, textView.selectedRange().length == 0 {
            let ns = textView.string as NSString
            let loc = textView.selectedRange().location
            let p = ns.paragraphRange(for: NSRange(location: loc, length: 0))
            let atEnd = loc >= NSMaxRange(p) - ((p.length > 0 && ns.character(at: NSMaxRange(p) - 1) == 0x0A) ? 1 : 0)
            if atEnd {
                var body = textView.typingAttributes
                body[.font] = Self.baseFont
                body[.posternHeading] = nil
                textView.insertText(NSAttributedString(string: "\n", attributes: body), replacementRange: textView.selectedRange())
                textView.typingAttributes = body
                updateState()
                return true
            }
        }
        // Backspace at the start of an empty quoted line takes the quote off.
        if selector == #selector(NSResponder.deleteBackward(_:)), quoteLevel > 0, textView.selectedRange().length == 0 {
            let ns = textView.string as NSString
            let loc = textView.selectedRange().location
            let p = ns.paragraphRange(for: NSRange(location: loc, length: 0))
            if loc == p.location, ns.substring(with: p).trimmingCharacters(in: .newlines).isEmpty {
                changeQuoteLevel(-quoteLevel)
                return true
            }
        }
        // Return on an empty list item ends the list, as in Mail.
        if selector == #selector(NSResponder.insertNewline(_:)), listKind != nil {
            let ns = textView.string as NSString
            let p = ns.paragraphRange(for: textView.selectedRange())
            let content = ns.substring(with: p).trimmingCharacters(in: .newlines)
            if content.wholeMatch(of: /\t[^\t]{0,10}\t/) != nil {
                toggleList(listKind!)
                return true
            }
        }
        return false
    }

    func textView(_ textView: NSTextView, clickedOnLink link: Any, at charIndex: Int) -> Bool {
        // Links in the text being written are edited, not followed.
        true
    }

    private func updateState() {
        let tv = textView
        let attrs: [NSAttributedString.Key: Any]
        if tv.selectedRange().length > 0, let s = tv.textStorage, s.length > 0 {
            attrs = s.attributes(at: min(tv.selectedRange().location, s.length - 1), effectiveRange: nil)
        } else {
            attrs = tv.typingAttributes
        }
        let traits = (attrs[.font] as? NSFont).map { NSFontManager.shared.traits(of: $0) } ?? []
        isBold = traits.contains(.boldFontMask)
        isItalic = traits.contains(.italicFontMask)
        isUnderline = (attrs[.underlineStyle] as? Int ?? 0) != 0
        isStrike = (attrs[.strikethroughStyle] as? Int ?? 0) != 0
        let lists = (attrs[.paragraphStyle] as? NSParagraphStyle)?.textLists ?? []
        listKind = lists.last.map { RichTextHTMLIsOrdered($0) ? .numbered : .bullet }
        quoteLevel = attrs[.posternQuote] as? Int ?? 0
        style = (attrs[.posternHeading] as? Int).flatMap(RichTextStyle.init(rawValue:)) ?? .body
        colorHex = attrs[.posternColor] as? String
        isFocused = tv.window?.firstResponder === tv
    }

    /// Called by the text view when it gains or loses keyboard focus.
    func focusChanged() {
        updateState()
        if !isFocused { hideSelectionBar() }
    }
}

func RichTextHTMLIsOrdered(_ l: NSTextList) -> Bool {
    switch l.markerFormat {
    case .decimal, .lowercaseAlpha, .uppercaseAlpha, .lowercaseRoman, .uppercaseRoman: true
    default: false
    }
}

/// The text view: pasted and dropped pictures become inline images, other files attachments.
final class ComposeTextView: NSTextView {
    weak var controller: RichTextController?

    /// Grammar checking in compose windows (on until the user turns it off in Edit ▸ Spelling and Grammar).
    static var checksGrammar: Bool {
        get { UserDefaults.standard.object(forKey: "composeChecksGrammar") as? Bool ?? true }
        set { UserDefaults.standard.set(newValue, forKey: "composeChecksGrammar") }
    }

    override func toggleGrammarChecking(_ sender: Any?) {
        super.toggleGrammarChecking(sender)
        Self.checksGrammar = isGrammarCheckingEnabled
    }

    override func mouseDown(with event: NSEvent) {
        controller?.hideSelectionBar()
        // Returns after the drag has ended.
        super.mouseDown(with: event)
        controller?.updateSelectionBar()
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        controller?.hideSelectionBar()
        super.viewWillMove(toWindow: newWindow)
    }

    override func becomeFirstResponder() -> Bool {
        let ok = super.becomeFirstResponder()
        DispatchQueue.main.async { [weak self] in self?.controller?.focusChanged() }
        return ok
    }

    override func resignFirstResponder() -> Bool {
        let ok = super.resignFirstResponder()
        DispatchQueue.main.async { [weak self] in self?.controller?.focusChanged() }
        return ok
    }

    override var readablePasteboardTypes: [NSPasteboard.PasteboardType] {
        [.fileURL, .png, .tiff, Self.jpeg, .pdf] + super.readablePasteboardTypes
    }

    static let jpeg = NSPasteboard.PasteboardType(UTType.jpeg.identifier)
    private static let deviceTypes: [NSPasteboard.PasteboardType] = [.png, .tiff, jpeg, .pdf]

    /// Continuity Camera (File ▸ Insert from iPhone or iPad, the context menu, the composer's
    /// iPhone button): photos and sketches go into the text, scanned documents are attached.
    override func validRequestor(forSendType sendType: NSPasteboard.PasteboardType?, returnType: NSPasteboard.PasteboardType?) -> Any? {
        if let returnType, Self.deviceTypes.contains(returnType), isEditable, sendType == nil || sendType == .string || sendType == .rtf {
            return self
        }
        return super.validRequestor(forSendType: sendType, returnType: returnType)
    }

    override func readSelection(from pboard: NSPasteboard, type: NSPasteboard.PasteboardType) -> Bool {
        if handleFiles(pboard, inlineImages: true) { return true }
        guard let controller, let storage = textStorage else { return super.readSelection(from: pboard, type: type) }
        // Rich content becomes what the editor sends, so nothing shows that would be dropped.
        if type != .string, let html = pboard.string(forType: .html), let text = controller.pastedText(html: html) {
            let r = rangeForUserTextChange
            guard r.location != NSNotFound, shouldChangeText(in: r, replacementString: text.string) else { return false }
            storage.replaceCharacters(in: r, with: text)
            didChangeText()
            setSelectedRange(NSRange(location: r.location + text.length, length: 0))
            controller.adoptPasted(NSRange(location: r.location, length: text.length), normalize: false)
            return true
        }
        let sel = rangeForUserTextChange
        let lengthBefore = storage.length
        let ok = super.readSelection(from: pboard, type: type)
        if ok, type != .string, sel.location != NSNotFound {
            let inserted = storage.length - lengthBefore + sel.length
            if inserted > 0 { controller.adoptPasted(NSRange(location: sel.location, length: inserted), normalize: true) }
        }
        return ok
    }

    override func paste(_ sender: Any?) {
        if handleFiles(NSPasteboard.general, inlineImages: true) { return }
        super.paste(sender)
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        if handleFiles(sender.draggingPasteboard, inlineImages: true) { return true }
        return super.performDragOperation(sender)
    }

    /// Files: pictures go inline, everything else is attached. Bare image data (a screenshot
    /// copied to the clipboard) goes inline as a PNG.
    private func handleFiles(_ pb: NSPasteboard, inlineImages: Bool) -> Bool {
        guard let controller else { return false }
        if let urls = pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            let images = urls.filter { UTType(filenameExtension: $0.pathExtension)?.conforms(to: .image) == true }
            let others = urls.filter { !images.contains($0) }
            if inlineImages, !images.isEmpty { controller.onFiles?(images, true) }
            if !others.isEmpty || !inlineImages { controller.onFiles?(inlineImages ? others : urls, false) }
            return true
        }
        if pb.types?.contains(.string) == true || pb.types?.contains(.rtf) == true || pb.types?.contains(.html) == true { return false }
        if let pdf = pb.data(forType: .pdf), pb.types?.contains(.png) != true, pb.types?.contains(.tiff) != true {
            controller.onFileData?(pdf, String(localized: "Scan") + ".pdf", "application/pdf")
            return true
        }
        if let jpeg = pb.data(forType: Self.jpeg) {
            controller.onImageData?(jpeg, "image.jpg")
            return true
        }
        if let data = pb.data(forType: .png) {
            controller.onImageData?(data, "image.png")
            return true
        }
        if let tiff = pb.data(forType: .tiff), let rep = NSBitmapImageRep(data: tiff), let png = rep.representation(using: .png, properties: [:]) {
            controller.onImageData?(png, "image.png")
            return true
        }
        return false
    }
}

/// The editor in SwiftUI: scrolls in a compose window, grows with its text inline.
struct RichTextEditor: NSViewRepresentable {
    let controller: RichTextController
    var minHeight: CGFloat = 160

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder
        scroll.documentView = controller.textView
        controller.textView.frame = NSRect(x: 0, y: 0, width: scroll.contentSize.width, height: max(minHeight, scroll.contentSize.height))
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {}
}

extension NSColor {
    /// "#rrggbb" in sRGB.
    convenience init?(posternHex hex: String) {
        guard hex.wholeMatch(of: /#[0-9a-fA-F]{6}/) != nil, let v = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        self.init(srgbRed: CGFloat((v >> 16) & 0xff) / 255, green: CGFloat((v >> 8) & 0xff) / 255, blue: CGFloat(v & 0xff) / 255, alpha: 1)
    }
}
