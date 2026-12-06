import AppKit
import PosternKit
import SwiftUI

/// One recipient as a token in the field.
final class RecipientToken: NSObject {
    let address: Address
    init(_ a: Address) { address = a }

    var isValid: Bool { ComposeModel.isValidEmail(address.email) }

    /// "Pat Doe <pat@example.com>", "pat@example.com", "Pat <pat@x>" → Address.
    static func parse(_ raw: String) -> Address? {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines.union(CharacterSet(charactersIn: ",;")))
        guard !s.isEmpty else { return nil }
        if let m = s.wholeMatch(of: /\s*"?([^"<]*?)"?\s*<([^>]+)>\s*/) {
            let name = String(m.1).trimmingCharacters(in: .whitespaces)
            return Address(name: name.isEmpty ? nil : name, email: String(m.2).trimmingCharacters(in: .whitespaces))
        }
        return Address(name: nil, email: s)
    }
}

/// An NSTokenField that SwiftUI can measure. Asking a token field for its size or baseline while someone types
/// makes it turn the typed text into tokens (`_validateEditing`), which marks its size as changed, which makes SwiftUI
/// measure it again: a layout loop that froze the compose window as soon as the To field had focus.
final class RecipientTokenField: NSTokenField {
    private var measuring = false

    override func invalidateIntrinsicContentSize() {
        if !measuring { super.invalidateIntrinsicContentSize() }
    }

    /// The height the tokens wrap to at `width`; changes the field makes to itself meanwhile don't ask for a new layout.
    func height(forWidth width: CGFloat) -> CGFloat {
        measuring = true
        defer { measuring = false }
        return cell?.cellSize(forBounds: NSRect(x: 0, y: 0, width: width, height: .greatestFiniteMagnitude)).height ?? 22
    }
}

/// To, Cc and Bcc: an NSTokenField with contact suggestions from the engine (GET /contacts?q=).
struct RecipientField: NSViewRepresentable {
    @Binding var addresses: [Address]
    let api: APIClient
    var placeholder: String = ""
    var onFocus: (() -> Void)?
    var identifier: String = "compose.to"

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> RecipientTokenField {
        let f = RecipientTokenField()
        f.delegate = context.coordinator
        f.tokenStyle = .rounded
        f.isBordered = false
        f.drawsBackground = false
        f.focusRingType = .none
        f.font = .systemFont(ofSize: NSFont.systemFontSize)
        f.tokenizingCharacterSet = CharacterSet(charactersIn: ",;")
        f.completionDelay = 0.05
        f.placeholderString = placeholder
        f.cell?.wraps = true
        f.cell?.isScrollable = false
        f.lineBreakMode = .byWordWrapping
        f.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        f.objectValue = addresses.map(RecipientToken.init)
        f.setAccessibilityIdentifier(identifier)
        return f
    }

    /// Takes the offered width and is as tall as its tokens wrap to (RecipientTokenField says why it measures itself).
    func sizeThatFits(_ proposal: ProposedViewSize, nsView f: RecipientTokenField, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        return CGSize(width: width, height: max(22, ceil(f.height(forWidth: width))))
    }

    func updateNSView(_ f: RecipientTokenField, context: Context) {
        context.coordinator.parent = self
        let current = (f.objectValue as? [Any])?.compactMap { ($0 as? RecipientToken)?.address } ?? []
        if current != addresses, f.currentEditor() == nil {
            f.objectValue = addresses.map(RecipientToken.init)
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTokenFieldDelegate {
        var parent: RecipientField
        private var cache: [String: [Contact]] = [:]
        private var pending: String?

        init(_ p: RecipientField) { parent = p }

        func controlTextDidChange(_ obj: Notification) { sync(obj.object as? NSTokenField) }
        func controlTextDidEndEditing(_ obj: Notification) {
            guard let f = obj.object as? NSTokenField else { return }
            // Commit what was typed but not tokenized yet.
            sync(f, commitTyped: true)
        }
        func controlTextDidBeginEditing(_ obj: Notification) { parent.onFocus?() }

        private func sync(_ f: NSTokenField?, commitTyped: Bool = false) {
            guard let f else { return }
            var out: [Address] = []
            for item in (f.objectValue as? [Any]) ?? [] {
                if let t = item as? RecipientToken { out.append(t.address) }
                else if commitTyped, let s = item as? String { out += s.split(whereSeparator: { ",;\n".contains($0) }).compactMap { RecipientToken.parse(String($0)) } }
            }
            var seen = Set<String>()
            out = out.filter { seen.insert($0.email.lowercased()).inserted }
            if out != parent.addresses { parent.addresses = out }
            if commitTyped { f.objectValue = out.map(RecipientToken.init) }
        }

        func tokenField(_ tokenField: NSTokenField, representedObjectForEditing editingString: String) -> Any? {
            RecipientToken.parse(editingString).map(RecipientToken.init) ?? editingString
        }

        func tokenField(_ tokenField: NSTokenField, displayStringForRepresentedObject representedObject: Any) -> String? {
            guard let t = representedObject as? RecipientToken else { return representedObject as? String }
            if let n = t.address.name, !n.isEmpty { return n }
            return t.address.email
        }

        func tokenField(_ tokenField: NSTokenField, editingStringForRepresentedObject representedObject: Any) -> String? {
            guard let t = representedObject as? RecipientToken else { return representedObject as? String }
            if let n = t.address.name, !n.isEmpty { return "\(n) <\(t.address.email)>" }
            return t.address.email
        }

        func tokenField(_ tokenField: NSTokenField, styleForRepresentedObject representedObject: Any) -> NSTokenField.TokenStyle {
            (representedObject as? RecipientToken)?.isValid == false ? .plainSquared : .rounded
        }

        func tokenField(_ tokenField: NSTokenField, hasMenuForRepresentedObject representedObject: Any) -> Bool {
            representedObject is RecipientToken
        }

        func tokenField(_ tokenField: NSTokenField, menuForRepresentedObject representedObject: Any) -> NSMenu? {
            guard let t = representedObject as? RecipientToken else { return nil }
            let m = NSMenu()
            let header = NSMenuItem(title: t.address.email, action: nil, keyEquivalent: "")
            header.isEnabled = false
            m.addItem(header)
            if !t.isValid {
                let bad = NSMenuItem(title: String(localized: "This address doesn't look right"), action: nil, keyEquivalent: "")
                bad.isEnabled = false
                m.addItem(bad)
            }
            m.addItem(.separator())
            let copy = NSMenuItem(title: String(localized: "Copy Address"), action: #selector(copyAddress(_:)), keyEquivalent: "")
            copy.target = self
            copy.representedObject = t.address.email
            m.addItem(copy)
            return m
        }

        @objc func copyAddress(_ sender: NSMenuItem) {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(sender.representedObject as? String ?? "", forType: .string)
        }

        func tokenField(_ tokenField: NSTokenField, tooltipForRepresentedObject representedObject: Any) -> String? {
            (representedObject as? RecipientToken)?.address.email
        }

        /// Suggestions come from the cache; a miss asks the engine and re-opens the list.
        func tokenField(_ tokenField: NSTokenField, completionsForSubstring substring: String, indexOfToken tokenIndex: Int, indexOfSelectedItem selectedIndex: UnsafeMutablePointer<Int>?) -> [Any]? {
            let q = substring.trimmingCharacters(in: .whitespaces)
            guard q.count >= 1, !q.contains(where: { ",;\n".contains($0) }) else { return [] }
            selectedIndex?.pointee = -1
            if let hit = cache[q.lowercased()] {
                return hit.filter { !$0.blocked }.flatMap { c in
                    c.emails.map { e in c.name.map { "\($0) <\(e)>" } ?? e }
                }.prefix(8).map { $0 as Any }
            }
            fetch(q, field: tokenField)
            // Meanwhile: the best match among shorter queries already answered.
            let prefix = cache.keys.filter { q.lowercased().hasPrefix($0) }.max { $0.count < $1.count }
            return prefix.flatMap { cache[$0] }?.filter { c in
                c.emails.contains { $0.lowercased().contains(q.lowercased()) } || (c.name?.lowercased().contains(q.lowercased()) ?? false)
            }.flatMap { c in c.emails.map { e in c.name.map { "\($0) <\(e)>" } ?? e } }.prefix(8).map { $0 as Any } ?? []
        }

        private func fetch(_ q: String, field: NSTokenField) {
            guard pending != q.lowercased() else { return }
            pending = q.lowercased()
            let api = parent.api
            Task { [weak self, weak field] in
                try? await Task.sleep(for: .milliseconds(120))
                guard let self, self.pending == q.lowercased() else { return }
                let found = (try? await api.contacts(matching: q)) ?? []
                self.cache[q.lowercased()] = found
                self.pending = nil
                // Still typing the same thing: show the list now.
                if let field, let editor = field.currentEditor() as? NSTextView, !found.isEmpty {
                    let typed = (editor.string as NSString)
                    if typed.length > 0, typed.lowercased.hasSuffix(q.lowercased()) { editor.complete(nil) }
                }
            }
        }
    }
}
