import AppKit
import PosternKit
import SwiftUI

/// To, Cc and Bcc. Addresses are pills; what is being typed is a plain text field that sits
/// after them, or in a pill's place while that pill is edited. A click on a pill edits it, and
/// Backspace in an empty field turns the pill before it back into text.
struct RecipientField: View {
    @Binding var addresses: [Address]
    /// Typed but not an address yet. The model keeps it, so Send and Close can't lose it.
    @Binding var typed: String
    let api: APIClient
    var identifier: String = "compose.to"
    var focusOnAppear = false
    /// Marks addresses outside the sender's organisation (RecipientChecks).
    var isExternal: (String) -> Bool = { _ in false }

    /// Where the text field stands among the pills while one of them is edited.
    @State private var editing: Int?
    @State private var focusRequest = 0
    @State private var focused = false
    @State private var suggestions: [Address] = []
    @State private var highlighted: Int?

    private enum Item: Identifiable {
        case pill(Address)
        case input
        var id: String {
            switch self {
            case .pill(let a): "pill \(a.email.lowercased())"
            case .input: "input"
            }
        }
    }

    private var inputIndex: Int { min(editing ?? addresses.count, addresses.count) }

    private var items: [Item] {
        var out = addresses.map(Item.pill)
        out.insert(.input, at: inputIndex)
        return out
    }

    var body: some View {
        RecipientFlow {
            ForEach(items) { item in
                switch item {
                case .pill(let a):
                    RecipientPill(address: a, external: isExternal(a.email), edit: { edit(a) }, remove: { remove(a) })
                case .input:
                    RecipientInput(
                        text: typed, identifier: identifier, label: label, focusRequest: focusRequest,
                        changed: changed, command: command,
                        focus: { on in
                            focused = on
                            if !on { commit() }
                        }
                    )
                    .layoutValue(key: InputWidth.self, value: inputWidth)
                    .layoutValue(key: InputFills.self, value: inputIndex == addresses.count)
                }
            }
        }
        .contentShape(Rectangle())
        .onTapGesture { focusRequest += 1 }
        .anchorPreference(key: RecipientSuggestionKey.self, value: .bounds) { anchor in
            guard focused, !suggestions.isEmpty else { return [] }
            return [RecipientSuggestions(anchor: anchor, addresses: suggestions, highlighted: highlighted, pick: pick)]
        }
        .task(id: typed) { await suggest() }
        .onAppear { if focusOnAppear { focusRequest += 1 } }
    }

    private var label: String {
        switch identifier {
        case "compose.cc": String(localized: "Cc")
        case "compose.bcc": String(localized: "Bcc")
        default: String(localized: "field.to", defaultValue: "To")
        }
    }

    private var inputWidth: CGFloat {
        // Out of use, the empty field must not open a line of its own after the pills.
        if !focused && typed.isEmpty && !addresses.isEmpty { return 1 }
        let w = (typed as NSString).size(withAttributes: [.font: NSFont.systemFont(ofSize: NSFont.systemFontSize)]).width
        return max(ceil(w) + 12, inputIndex == addresses.count ? 90 : 30)
    }

    // MARK: Changes

    private func changed(_ new: String, pasted: Bool) {
        var new = new
        // Spaces in front of an address are never meant.
        while let first = new.unicodeScalars.first, CharacterSet.whitespacesAndNewlines.contains(first) || first == "\u{200B}" || first == "\u{FEFF}" {
            new.unicodeScalars.removeFirst()
        }
        typed = new
        guard !new.isEmpty else { return }
        let parsed = Recipients.parse(new)
        let valid = parsed.filter { Recipients.isAddress($0.email) }
        if pasted {
            // A pasted address, or a list of them, becomes pills at once.
            if !valid.isEmpty && (parsed.count > 1 || valid.count == parsed.count) { commit() }
            return
        }
        let quoted = new.filter { $0 == "\"" }.count % 2 == 1
        let angled = new.lastIndex(of: "<").map { new[$0...].contains(">") == false } ?? false
        if let last = new.last, !quoted, !angled {
            if last == "," || last == ";" || last.isNewline { commit() }
            else if last.isWhitespace, parsed.count == 1, valid.count == 1 { commit() }
        }
    }

    /// Turns the typed text into pills where the text field stands.
    private func commit() {
        let parsed = Recipients.parse(typed)
        if !typed.isEmpty { typed = "" }
        let index = inputIndex
        editing = nil
        suggestions = []
        insert(parsed, at: index)
    }

    private func insert(_ new: [Address], at index: Int) {
        var have = Set(addresses.map { $0.email.lowercased() })
        let add = new.filter { have.insert($0.email.lowercased()).inserted }
        guard !add.isEmpty else { return }
        addresses.insert(contentsOf: add, at: min(index, addresses.count))
    }

    private func pick(_ a: Address) {
        let index = inputIndex
        typed = ""
        editing = nil
        suggestions = []
        insert([a], at: index)
        focusRequest += 1
    }

    private func edit(_ a: Address) {
        commit()
        guard let i = addresses.firstIndex(of: a) else { return }
        addresses.remove(at: i)
        editing = i
        typed = Recipients.text(for: a)
        focusRequest += 1
    }

    private func remove(_ a: Address) {
        guard let i = addresses.firstIndex(of: a) else { return }
        addresses.remove(at: i)
        if let e = editing, i < e { editing = e - 1 }
    }

    private func command(_ command: RecipientInput.Command) -> Bool {
        switch command {
        case .down, .up:
            guard !suggestions.isEmpty else { return false }
            let step = command == .down ? 1 : -1
            highlighted = ((highlighted ?? (step == 1 ? -1 : 0)) + step + suggestions.count) % suggestions.count
            return true
        case .accept, .tab:
            if let h = highlighted, suggestions.indices.contains(h) {
                pick(suggestions[h])
                return command == .accept
            }
            guard !typed.isEmpty else { return false }
            commit()
            return command == .accept
        case .escape:
            guard !suggestions.isEmpty else { return false }
            suggestions = []
            return true
        case .backspace:
            // Only reached with nothing typed: the pill before the cursor becomes text again.
            let i = inputIndex - 1
            guard i >= 0 else { return false }
            let a = addresses.remove(at: i)
            editing = i == addresses.count ? nil : i
            typed = Recipients.text(for: a)
            return true
        }
    }

    // MARK: Suggestions

    private func suggest() async {
        let q = typed.trimmingCharacters(in: .whitespaces)
        guard focused, !q.isEmpty, !q.contains("<") else {
            suggestions = []
            return
        }
        try? await Task.sleep(for: .milliseconds(120))
        guard !Task.isCancelled else { return }
        let found = (try? await api.contacts(matching: q)) ?? []
        guard !Task.isCancelled, focused else { return }
        let have = Set(addresses.map { $0.email.lowercased() })
        suggestions = Array(found.filter { !$0.blocked }
            .flatMap { c in c.emails.map { Address(name: c.name, email: $0) } }
            .filter { !have.contains($0.email.lowercased()) }
            .prefix(6))
        // A finished address stays what was typed, unless it is exactly a contact's.
        if Recipients.isAddress(q) {
            highlighted = suggestions.firstIndex { $0.email.lowercased() == q.lowercased() }
        } else {
            highlighted = suggestions.isEmpty ? nil : 0
        }
    }
}

private struct RecipientPill: View {
    let address: Address
    var external = false
    let edit: () -> Void
    let remove: () -> Void
    @State private var hovering = false

    private var valid: Bool { Recipients.isAddress(address.email) }
    private var title: String { address.name.flatMap { $0.isEmpty ? nil : $0 } ?? address.email }
    private var tint: Color { valid ? .accentColor : .red }
    private var outsider: Bool { valid && external }

    var body: some View {
        Button(action: edit) {
            HStack(spacing: 3) {
                if outsider { Image(systemName: "building.2").font(.system(size: 9)).foregroundStyle(.orange) }
                Text(title)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .padding(.horizontal, 8)
            .frame(height: 20)
            .foregroundStyle(valid ? AnyShapeStyle(.primary) : AnyShapeStyle(.red))
            .background(tint.opacity(hovering ? 0.28 : 0.16), in: Capsule())
            .overlay(Capsule().strokeBorder(outsider ? Color.orange.opacity(0.85) : tint.opacity(valid ? 0.28 : 0.7), lineWidth: outsider ? 1.25 : 1))
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(!valid ? String(localized: "\(address.email) doesn't look like an email address. Click to fix it.")
              : outsider ? String(localized: "\(address.email) is outside your organisation") : address.email)
        .accessibilityLabel((address.name.map { "\($0), \(address.email)" } ?? address.email) + (outsider ? String(localized: ", outside your organisation") : ""))
        .accessibilityHint("Edits this address")
        .contextMenu {
            Section(address.email) {
                Button("Edit Address", action: edit)
                Button("Copy Address") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(address.email, forType: .string)
                }
                Button("Remove", role: .destructive, action: remove)
            }
        }
    }
}

// MARK: - Text field

private struct RecipientInput: NSViewRepresentable {
    enum Command { case accept, tab, escape, backspace, up, down }

    let text: String
    let identifier: String
    let label: String
    let focusRequest: Int
    let changed: (String, Bool) -> Void
    let command: (Command) -> Bool
    let focus: (Bool) -> Void

    final class Field: NSTextField {
        var onFocus: (() -> Void)?
        override func becomeFirstResponder() -> Bool {
            let ok = super.becomeFirstResponder()
            if ok {
                // Not the whole text selected: typing after a click would replace it.
                currentEditor()?.selectedRange = NSRange(location: (stringValue as NSString).length, length: 0)
                onFocus?()
            }
            return ok
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> Field {
        let f = Field()
        f.delegate = context.coordinator
        f.isBordered = false
        f.drawsBackground = false
        f.focusRingType = .none
        f.font = .systemFont(ofSize: NSFont.systemFontSize)
        f.cell?.isScrollable = true
        f.cell?.wraps = false
        f.isAutomaticTextCompletionEnabled = false
        f.stringValue = text
        f.setAccessibilityIdentifier(identifier)
        f.setAccessibilityLabel(label)
        let coordinator = context.coordinator
        f.onFocus = { [weak coordinator] in
            DispatchQueue.main.async { coordinator?.parent.focus(true) }
        }
        return f
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: Field, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 90, height: 17)
    }

    func updateNSView(_ f: Field, context: Context) {
        let c = context.coordinator
        c.parent = self
        if f.stringValue != text {
            if let editor = f.currentEditor() {
                editor.string = text
                editor.selectedRange = NSRange(location: (text as NSString).length, length: 0)
            } else {
                f.stringValue = text
            }
        }
        c.length = (text as NSString).length
        if c.focusRequest != focusRequest {
            c.focusRequest = focusRequest
            // After this update: the field may just have moved or only now be in its window.
            DispatchQueue.main.async {
                guard let window = f.window else { return }
                if f.currentEditor() == nil { window.makeFirstResponder(f) }
                f.currentEditor()?.selectedRange = NSRange(location: (f.stringValue as NSString).length, length: 0)
            }
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: RecipientInput
        var focusRequest = 0
        var length = 0

        init(_ p: RecipientInput) { parent = p }

        func controlTextDidChange(_ obj: Notification) {
            guard let f = obj.object as? NSTextField else { return }
            if let editor = f.currentEditor() as? NSTextView, editor.hasMarkedText() { return }
            let new = f.stringValue
            // More than one character at once is a paste or a drop.
            let pasted = (new as NSString).length - length > 1
            length = (new as NSString).length
            parent.changed(new, pasted)
        }

        func controlTextDidEndEditing(_ obj: Notification) {
            parent.focus(false)
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
            switch selector {
            case #selector(NSResponder.insertNewline(_:)): parent.command(.accept)
            case #selector(NSResponder.insertTab(_:)): parent.command(.tab)
            case #selector(NSResponder.cancelOperation(_:)): parent.command(.escape)
            case #selector(NSResponder.moveUp(_:)): parent.command(.up)
            case #selector(NSResponder.moveDown(_:)): parent.command(.down)
            case #selector(NSResponder.deleteBackward(_:)): textView.string.isEmpty && parent.command(.backspace)
            default: false
            }
        }
    }
}

// MARK: - Layout

private struct InputWidth: LayoutValueKey { static let defaultValue: CGFloat = 0 }
private struct InputFills: LayoutValueKey { static let defaultValue = false }

/// Pills and the text field in rows; the field at the end takes the rest of its row.
private struct RecipientFlow: Layout {
    private let spacing: CGFloat = 4
    private let row: CGFloat = 22
    private let gap: CGFloat = 3

    private func frames(width: CGFloat, subviews: Subviews) -> [CGRect] {
        var x: CGFloat = 0, y: CGFloat = 0
        return subviews.map { view in
            let wanted = view[InputWidth.self]
            var size = wanted > 0 ? CGSize(width: min(wanted, width), height: 17) : view.sizeThatFits(.unspecified)
            size.width = min(size.width, width)
            if x > 0 && x + size.width > width {
                x = 0
                y += row + gap
            }
            if view[InputFills.self] { size.width = max(size.width, width - x) }
            let frame = CGRect(x: x, y: y + (row - size.height) / 2, width: size.width, height: size.height)
            x += size.width + spacing
            return frame
        }
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 300
        let bottom = frames(width: width, subviews: subviews).map(\.maxY).max() ?? row
        return CGSize(width: width, height: max(row, ceil(bottom / row) > 1 ? bottom + 2 : row))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, f) in zip(subviews, frames(width: bounds.width, subviews: subviews)) {
            view.place(at: CGPoint(x: bounds.minX + f.minX, y: bounds.minY + f.minY), proposal: ProposedViewSize(f.size))
        }
    }

    /// A fixed first line, so SwiftUI never asks the AppKit field for its baseline.
    func explicitAlignment(of guide: VerticalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGFloat? {
        guide == .firstTextBaseline ? bounds.minY + 16 : nil
    }
}

// MARK: - Suggestions

struct RecipientSuggestions {
    let anchor: Anchor<CGRect>
    let addresses: [Address]
    let highlighted: Int?
    let pick: (Address) -> Void
}

struct RecipientSuggestionKey: PreferenceKey {
    static var defaultValue: [RecipientSuggestions] { [] }
    static func reduce(value: inout [RecipientSuggestions], nextValue: () -> [RecipientSuggestions]) {
        value += nextValue()
    }
}

extension View {
    /// Draws the contact suggestions of the recipient fields inside this view above everything in it.
    func recipientSuggestions() -> some View {
        overlayPreferenceValue(RecipientSuggestionKey.self) { all in
            GeometryReader { proxy in
                if let s = all.first {
                    let field = proxy[s.anchor]
                    RecipientSuggestionList(suggestions: s)
                        .frame(width: min(max(field.width, 260), 380))
                        .offset(x: field.minX, y: field.maxY + 5)
                }
            }
        }
    }
}

private struct RecipientSuggestionList: View {
    let suggestions: RecipientSuggestions
    @State private var hovered: Int?

    var body: some View {
        VStack(spacing: 1) {
            ForEach(Array(suggestions.addresses.enumerated()), id: \.offset) { i, a in
                let on = i == (hovered ?? suggestions.highlighted)
                Button { suggestions.pick(a) } label: {
                    VStack(alignment: .leading, spacing: 0) {
                        if let name = a.name, !name.isEmpty {
                            Text(name).lineLimit(1)
                            Text(a.email).font(.caption).foregroundStyle(on ? AnyShapeStyle(.white.opacity(0.85)) : AnyShapeStyle(.secondary)).lineLimit(1)
                        } else {
                            Text(a.email).lineLimit(1)
                        }
                    }
                    .foregroundStyle(on ? AnyShapeStyle(.white) : AnyShapeStyle(.primary))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 9)
                    .padding(.vertical, 4)
                    .background(on ? Color.accentColor : .clear, in: RoundedRectangle(cornerRadius: 6))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .onHover { inside in hovered = inside ? i : (hovered == i ? nil : hovered) }
            }
        }
        .padding(5)
        .background(Color(nsColor: .controlBackgroundColor), in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.separator))
        .shadow(color: .black.opacity(0.22), radius: 10, y: 4)
    }
}
