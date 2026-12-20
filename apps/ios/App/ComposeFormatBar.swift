import PosternKit
import SwiftUI
import UIKit

/// Above the keyboard while the message text is being written: the formats used most, and
/// Aa for all of them (like Mail's format sheet).
struct FormatBar: View {
    let editor: BodyEditor
    let showFormats: () -> Void
    let editLink: (() -> Void)?
    /// nil: pictures can't go in here (a template).
    let insertPhoto: (() -> Void)?
    let takePhoto: (() -> Void)?

    var body: some View {
        HStack(spacing: 0) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 2) {
                    FormatButton(title: "Format", symbol: "textformat", on: editor.showsFormats, action: showFormats)
                    Divider().frame(height: 22).padding(.horizontal, 4)
                    FormatButton(title: "Bold", symbol: "bold", on: editor.isBold, action: editor.toggleBold)
                    FormatButton(title: "Italic", symbol: "italic", on: editor.isItalic, action: editor.toggleItalic)
                    FormatButton(title: "Underline", symbol: "underline", on: editor.isUnderline, action: editor.toggleUnderline)
                    FormatButton(title: "Strikethrough", symbol: "strikethrough", on: editor.isStrike, action: editor.toggleStrike)
                    Divider().frame(height: 22).padding(.horizontal, 4)
                    FormatButton(title: "Bulleted List", symbol: "list.bullet", on: editor.listKind == .bullet) { editor.toggleList(.bullet) }
                    FormatButton(title: "Numbered List", symbol: "list.number", on: editor.listKind == .numbered) { editor.toggleList(.numbered) }
                    FormatButton(title: "Outdent", symbol: "decrease.indent", on: false, action: editor.outdent)
                        .disabled(editor.listKind == nil && editor.indentLevel == 0)
                    FormatButton(title: "Indent", symbol: "increase.indent", on: false, action: editor.indent)
                    FormatButton(title: "Quote", symbol: "text.quote", on: editor.quoteLevel > 0, action: editor.toggleQuote)
                    Divider().frame(height: 22).padding(.horizontal, 4)
                    if let editLink {
                        FormatButton(title: editor.link == nil ? "Add Link" : "Edit Link", symbol: "link", on: editor.link != nil, action: editLink)
                    }
                    if let img = editor.selectedImage {
                        Menu {
                            ForEach(BodyEditor.imageSizes, id: \.name) { s in
                                Button {
                                    editor.setImageWidth(img, s.width)
                                } label: {
                                    if img.width == s.width { Label(s.name, systemImage: "checkmark") } else { Text(s.name) }
                                }
                            }
                            Button("Remove Picture", systemImage: "trash", role: .destructive) { editor.remove(img) }
                        } label: {
                            FormatIcon(symbol: "photo.badge.checkmark", on: true)
                        }
                        .accessibilityLabel("Picture Size")
                    }
                    if let insertPhoto {
                        FormatButton(title: "Insert Photo", symbol: "photo", on: false, action: insertPhoto)
                    }
                    if let takePhoto {
                        FormatButton(title: "Take Photo", symbol: "camera", on: false, action: takePhoto)
                    }
                }
                .padding(.horizontal, 10)
            }
            Divider().frame(height: 22)
            Button {
                editor.textView.resignFirstResponder()
            } label: {
                FormatIcon(symbol: "keyboard.chevron.compact.down", on: false)
            }
            .accessibilityLabel("Hide Keyboard")
            .padding(.horizontal, 6)
        }
        .padding(.vertical, 6)
        // Only down to the bottom edge: on the iPhone Duo the side buttons sit in the right-hand safe area and the bar must stop at them.
        .background(.bar, ignoresSafeAreaEdges: .bottom)
    }
}

private struct FormatButton: View {
    let title: LocalizedStringKey
    let symbol: String
    let on: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) { FormatIcon(symbol: symbol, on: on) }
            .accessibilityLabel(title)
            .accessibilityAddTraits(on ? .isSelected : [])
    }
}

private struct FormatIcon: View {
    let symbol: String
    let on: Bool

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 17, weight: .medium))
            .frame(width: 40, height: 36)
            .foregroundStyle(on ? Color.accentColor : Color.primary)
            .background(on ? Color.accentColor.opacity(0.15) : .clear, in: RoundedRectangle(cornerRadius: 8))
            .contentShape(.rect)
    }
}

/// Aa: every format, in place of the keyboard (the text and the selection stay visible).
struct FormatSheet: View {
    let editor: BodyEditor

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    styles
                    HStack(spacing: 8) {
                        SheetToggle(title: "Bold", symbol: "bold", on: editor.isBold, action: editor.toggleBold)
                        SheetToggle(title: "Italic", symbol: "italic", on: editor.isItalic, action: editor.toggleItalic)
                        SheetToggle(title: "Underline", symbol: "underline", on: editor.isUnderline, action: editor.toggleUnderline)
                        SheetToggle(title: "Strikethrough", symbol: "strikethrough", on: editor.isStrike, action: editor.toggleStrike)
                        SheetToggle(title: "Code", symbol: "chevron.left.forwardslash.chevron.right", on: editor.isCode, action: editor.toggleCode)
                    }
                    fonts
                    colors(title: "Text Color", palette: BodyEditor.palette, current: editor.colorHex, set: editor.setColor)
                    colors(title: "Highlight", palette: BodyEditor.highlights, current: editor.backgroundHex, set: editor.setHighlight)
                    alignment
                    HStack(spacing: 8) {
                        SheetToggle(title: "Bulleted List", symbol: "list.bullet", on: editor.listKind == .bullet) { editor.toggleList(.bullet) }
                        SheetToggle(title: "Numbered List", symbol: "list.number", on: editor.listKind == .numbered) { editor.toggleList(.numbered) }
                        SheetToggle(title: "Outdent", symbol: "decrease.indent", on: false, action: editor.outdent)
                        SheetToggle(title: "Indent", symbol: "increase.indent", on: false, action: editor.indent)
                    }
                    HStack(spacing: 8) {
                        SheetToggle(title: "Decrease Quote Level", symbol: "decrease.quotelevel", on: false) { editor.changeQuoteLevel(-1) }
                            .disabled(editor.quoteLevel == 0)
                        SheetToggle(title: "Increase Quote Level", symbol: "increase.quotelevel", on: editor.quoteLevel > 0) { editor.changeQuoteLevel(1) }
                        SheetToggle(title: "Code Block", symbol: "curlybraces.square", on: editor.isCodeBlock, action: editor.toggleCodeBlock)
                        SheetToggle(title: "Clear Formatting", symbol: "textformat.characters.dottedunderline", on: false, action: editor.clearFormatting)
                    }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 14)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(uiColor: .systemGroupedBackground))
    }

    private var styles: some View {
        HStack(spacing: 8) {
            ForEach([RichTextStyle.title, .heading, .subheading, .body], id: \.self) { s in
                Button {
                    editor.setStyle(s)
                } label: {
                    Text(s.title)
                        .font(Font(s.font(base: UIFont.preferredFont(forTextStyle: .body)).withSize(s == .body ? 15 : s == .subheading ? 16 : s == .heading ? 18 : 20)))
                        .lineLimit(1)
                        .minimumScaleFactor(0.7)
                        .frame(maxWidth: .infinity, minHeight: 40)
                        .background(editor.style == s ? Color.accentColor.opacity(0.15) : Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 10))
                        .foregroundStyle(editor.style == s ? Color.accentColor : .primary)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(editor.style == s ? .isSelected : [])
            }
        }
    }

    private var fonts: some View {
        HStack(spacing: 8) {
            Menu {
                Button {
                    editor.setFont(nil)
                } label: {
                    if editor.fontStack == nil { Label("Default Font", systemImage: "checkmark") } else { Text("Default Font") }
                }
                ForEach(ComposeFonts.families) { f in
                    Button {
                        editor.setFont(f.stack)
                    } label: {
                        if editor.fontStack == f.stack { Label(f.name, systemImage: "checkmark") } else { Text(f.name) }
                    }
                }
            } label: {
                HStack {
                    Text(fontName).lineLimit(1)
                    Spacer()
                    Image(systemName: "chevron.up.chevron.down").font(.caption)
                }
                .padding(.horizontal, 12)
                .frame(minHeight: 40)
                .background(Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 10))
            }
            .accessibilityLabel("Font")
            .accessibilityValue(fontName)
            Picker("Size", selection: Binding(get: { editor.fontPx ?? 0 }, set: { editor.setSize($0 == 0 ? nil : $0) })) {
                ForEach(ComposeFonts.sizes) { s in Text(s.name).tag(s.px ?? 0) }
                if let px = editor.fontPx, !ComposeFonts.sizes.contains(where: { $0.px == px }) {
                    Text("Other").tag(px)
                }
            }
            .pickerStyle(.menu)
            .frame(minHeight: 40)
            .background(Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 10))
        }
    }

    private var fontName: String {
        guard let stack = editor.fontStack else { return String(localized: "Default Font") }
        return ComposeFonts.family(stack: stack)?.name ?? ComposeFonts.families(in: stack).first ?? stack
    }

    private func colors(title: LocalizedStringKey, palette: [(name: String, hex: String)], current: String?, set: @escaping (String?) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.subheadline).foregroundStyle(.secondary)
            HStack(spacing: 10) {
                Button { set(nil) } label: {
                    Circle()
                        .strokeBorder(Color.secondary, lineWidth: 1)
                        .overlay { Image(systemName: "slash.circle").foregroundStyle(.secondary) }
                        .frame(width: 32, height: 32)
                        .overlay { if current == nil { Circle().strokeBorder(Color.accentColor, lineWidth: 3).padding(-4) } }
                }
                .accessibilityLabel("None")
                ForEach(palette, id: \.hex) { c in
                    Button { set(c.hex) } label: {
                        Circle()
                            .fill(Color(hex: c.hex))
                            .frame(width: 32, height: 32)
                            .overlay { if current == c.hex { Circle().strokeBorder(Color.accentColor, lineWidth: 3).padding(-4) } }
                    }
                    .accessibilityLabel(c.name)
                    .accessibilityAddTraits(current == c.hex ? .isSelected : [])
                }
            }
            .buttonStyle(.plain)
        }
    }

    private var alignment: some View {
        Picker("Alignment", selection: Binding(get: { editor.alignment == .natural ? .left : editor.alignment }, set: { editor.setAlignment($0 == .left ? .natural : $0) })) {
            Label("Left", systemImage: "text.alignleft").tag(NSTextAlignment.left)
            Label("Center", systemImage: "text.aligncenter").tag(NSTextAlignment.center)
            Label("Right", systemImage: "text.alignright").tag(NSTextAlignment.right)
            Label("Justify", systemImage: "text.justify").tag(NSTextAlignment.justified)
        }
        .pickerStyle(.segmented)
        .labelStyle(.iconOnly)
    }
}

private struct SheetToggle: View {
    let title: LocalizedStringKey
    let symbol: String
    let on: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 18, weight: .medium))
                .frame(maxWidth: .infinity, minHeight: 40)
                .foregroundStyle(on ? Color.accentColor : .primary)
                .background(on ? Color.accentColor.opacity(0.15) : Color(uiColor: .secondarySystemFill), in: RoundedRectangle(cornerRadius: 10))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(title)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

extension BodyEditor {
    /// The format panel for `toggleFormats`.
    func useFormatPanel() {
        formatPanel = { [unowned self] in
            let host = UIHostingController(rootView: FormatSheet(editor: self))
            host.sizingOptions = []
            return host
        }
    }
}
