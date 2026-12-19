import AppKit
import PosternKit
import SwiftUI

/// A small rich-text editor for signatures and templates: bold, italic, underline, links and
/// lists, stored as HTML (PosternKit's RichTextHTML, the same conversion the composer uses).
@MainActor
@Observable
final class SettingsRichTextModel {
    fileprivate weak var textView: NSTextView?
    private(set) var html: String
    private(set) var revision = 0
    /// Changed since the last load.
    private(set) var edited = false

    init(html: String) { self.html = html }

    func load(_ html: String) {
        self.html = html
        edited = false
        revision += 1
    }

    fileprivate func changed(_ tv: NSTextView) {
        edited = true
        html = tv.string.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "" : RichTextHTML.html(from: tv.attributedString())
    }

    func toggleTrait(_ trait: NSFontTraitMask) {
        guard let tv = textView else { return }
        let fm = NSFontManager.shared
        let range = tv.selectedRange()
        let sample = range.length > 0 ? (tv.textStorage?.attribute(.font, at: range.location, effectiveRange: nil) as? NSFont) : (tv.typingAttributes[.font] as? NSFont)
        let has = sample.map { fm.traits(of: $0).contains(trait) } ?? false
        apply(tv) { font in has ? fm.convert(font, toNotHaveTrait: trait) : fm.convert(font, toHaveTrait: trait) }
    }

    func toggleUnderline() {
        guard let tv = textView, let storage = tv.textStorage else { return }
        let range = tv.selectedRange()
        if range.length == 0 {
            let on = (tv.typingAttributes[.underlineStyle] as? Int ?? 0) != 0
            tv.typingAttributes[.underlineStyle] = on ? 0 : NSUnderlineStyle.single.rawValue
            return
        }
        let on = (storage.attribute(.underlineStyle, at: range.location, effectiveRange: nil) as? Int ?? 0) != 0
        if tv.shouldChangeText(in: range, replacementString: nil) {
            storage.addAttribute(.underlineStyle, value: on ? 0 : NSUnderlineStyle.single.rawValue, range: range)
            tv.didChangeText()
        }
    }

    func addLink() {
        guard let tv = textView, let storage = tv.textStorage else { return }
        let range = tv.selectedRange()
        let alert = NSAlert()
        alert.messageText = String(localized: "Add a link")
        alert.informativeText = range.length > 0 ? String(localized: "The selected text links to this address.") : String(localized: "Select the text to link first, or the address is inserted as is.")
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 280, height: 24))
        field.placeholderString = "https://example.com"
        alert.accessoryView = field
        alert.addButton(withTitle: String(localized: "Add Link"))
        alert.addButton(withTitle: String(localized: "Cancel"))
        alert.window.initialFirstResponder = field
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        var s = field.stringValue.trimmingCharacters(in: .whitespaces)
        guard !s.isEmpty else { return }
        if !s.contains(":") { s = s.contains("@") ? "mailto:\(s)" : "https://\(s)" }
        guard let url = URL(string: s) else { return }
        if range.length > 0 {
            if tv.shouldChangeText(in: range, replacementString: nil) {
                storage.addAttribute(.link, value: url, range: range)
                tv.didChangeText()
            }
        } else {
            let text = NSAttributedString(string: field.stringValue, attributes: tv.typingAttributes.merging([.link: url]) { $1 })
            if tv.shouldChangeText(in: range, replacementString: text.string) {
                storage.replaceCharacters(in: range, with: text)
                tv.didChangeText()
            }
        }
    }

    /// Plain text at the caret (template placeholders).
    func insertText(_ text: String) {
        guard let tv = textView else { return }
        let range = tv.selectedRange()
        if tv.shouldChangeText(in: range, replacementString: text) {
            tv.textStorage?.replaceCharacters(in: range, with: NSAttributedString(string: text, attributes: tv.typingAttributes))
            tv.didChangeText()
            tv.setSelectedRange(NSRange(location: range.location + (text as NSString).length, length: 0))
        }
        tv.window?.makeFirstResponder(tv)
    }

    func insertList() {
        guard let tv = textView else { return }
        let range = tv.selectedRange()
        let ns = tv.string as NSString
        let para = ns.paragraphRange(for: range)
        let list = NSTextList(markerFormat: .disc, options: 0)
        let style = NSMutableParagraphStyle()
        style.textLists = [list]
        if tv.shouldChangeText(in: para, replacementString: nil) {
            let lines = ns.substring(with: para).components(separatedBy: "\n")
            let out = NSMutableAttributedString()
            for (i, line) in lines.enumerated() where !(i == lines.count - 1 && line.isEmpty) {
                let attrs = tv.typingAttributes.merging([.paragraphStyle: style]) { $1 }
                out.append(NSAttributedString(string: "\t\(list.marker(forItemNumber: i + 1))\t\(line)" + (i < lines.count - 1 ? "\n" : ""), attributes: attrs))
            }
            tv.textStorage?.replaceCharacters(in: para, with: out)
            tv.didChangeText()
        }
    }

    private func apply(_ tv: NSTextView, _ convert: (NSFont) -> NSFont) {
        let range = tv.selectedRange()
        if range.length == 0 {
            if let f = tv.typingAttributes[.font] as? NSFont { tv.typingAttributes[.font] = convert(f) }
            return
        }
        guard let storage = tv.textStorage, tv.shouldChangeText(in: range, replacementString: nil) else { return }
        storage.enumerateAttribute(.font, in: range) { v, r, _ in
            let f = v as? NSFont ?? .systemFont(ofSize: NSFont.systemFontSize)
            storage.addAttribute(.font, value: convert(f), range: r)
        }
        tv.didChangeText()
    }
}

struct SettingsRichTextEditor: View {
    var model: SettingsRichTextModel
    var minHeight: CGFloat = 120

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 2) {
                tool("bold", "Bold") { model.toggleTrait(.boldFontMask) }
                tool("italic", "Italic") { model.toggleTrait(.italicFontMask) }
                tool("underline", "Underline") { model.toggleUnderline() }
                Divider().frame(height: 14).padding(.horizontal, 4)
                tool("link", "Add a link") { model.addLink() }
                tool("list.bullet", "Bulleted list") { model.insertList() }
                Spacer()
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            Divider()
            SettingsRichTextView(model: model)
                .frame(minHeight: minHeight)
        }
        .background(Color(nsColor: .textBackgroundColor))
        .clipShape(RoundedRectangle(cornerRadius: 6))
        .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
    }

    private func tool(_ symbol: String, _ help: LocalizedStringKey, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: symbol).frame(width: 22, height: 18) }
            .buttonStyle(.borderless)
            .help(help)
            .accessibilityLabel(help)
    }
}

private struct SettingsRichTextView: NSViewRepresentable {
    var model: SettingsRichTextModel

    func makeCoordinator() -> Coordinator { Coordinator(model: model) }

    func makeNSView(context: Context) -> NSScrollView {
        let scroll = NSTextView.scrollableTextView()
        scroll.drawsBackground = false
        scroll.borderType = .noBorder
        let tv = scroll.documentView as! NSTextView
        tv.isRichText = true
        tv.allowsUndo = true
        tv.importsGraphics = false
        tv.isAutomaticLinkDetectionEnabled = true
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 6, height: 8)
        tv.font = .systemFont(ofSize: NSFont.systemFontSize)
        tv.typingAttributes = [.font: NSFont.systemFont(ofSize: NSFont.systemFontSize), .foregroundColor: NSColor.textColor]
        tv.delegate = context.coordinator
        model.textView = tv
        context.coordinator.load(into: tv)
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? NSTextView else { return }
        model.textView = tv
        if context.coordinator.revision != model.revision { context.coordinator.load(into: tv) }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        let model: SettingsRichTextModel
        var revision = -1
        init(model: SettingsRichTextModel) { self.model = model }

        func load(into tv: NSTextView) {
            revision = model.revision
            let (text, _) = RichTextHTML.attributedString(from: model.html.isEmpty ? "<p></p>" : model.html)
            tv.textStorage?.setAttributedString(text)
        }

        func textDidChange(_ n: Notification) {
            guard let tv = n.object as? NSTextView else { return }
            model.changed(tv)
        }
    }
}
