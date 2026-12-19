import PosternKit
import SwiftUI

/// Settings ▸ Composing: the font and size new mail starts in, for each address you send from.
/// It lives on the Hub, so every device writes in the same font (COMPOSE-HTML.md §5).
struct ComposeSettings: View {
    let model: SettingsModel
    @State private var identities: [SettingsIdentity] = []
    @State private var loaded = false

    var body: some View {
        Form {
            ForEach(groups, id: \.title) { group in
                Section {
                    ForEach(group.identities) { identity in
                        ComposeFontRow(identity: identity) { font, size in
                            await save(identity, font: font, size: size)
                        }
                    }
                } header: {
                    Text(group.title)
                }
            }
            if loaded && identities.isEmpty {
                Text("Add a mailbox to choose the font you write in.")
                    .foregroundStyle(.secondary)
            }
        }
        .overlay {
            if !loaded { ProgressView() }
        }
        .navigationTitle("Composing")
        .task { await load() }
    }

    private var groups: [(title: String, identities: [SettingsIdentity])] {
        let mailboxes = model.store.mailboxes
        var out: [(title: String, identities: [SettingsIdentity])] = []
        for mb in mailboxes {
            let ids = identities.filter { $0.mailboxId == mb.id }.sorted { $0.sortOrder < $1.sortOrder }
            if !ids.isEmpty { out.append((mb.title, ids)) }
        }
        let known = Set(mailboxes.map(\.id))
        let rest = identities.filter { !known.contains($0.mailboxId) }
        if !rest.isEmpty { out.append((String(localized: "Other Addresses"), rest)) }
        return out
    }

    private func load() async {
        do {
            identities = try await model.store.api.identities()
        } catch {
            model.report(String(localized: "Couldn’t load your addresses: \(error.localizedDescription)"))
        }
        loaded = true
    }

    /// Saves one address's font; the composer picks it up from the store at once.
    private func save(_ identity: SettingsIdentity, font: String?, size: Int?) async {
        guard let i = identities.firstIndex(where: { $0.id == identity.id }) else { return }
        let before = identities[i]
        identities[i].composeFont = font
        identities[i].composeFontSize = size
        do {
            // "" and 0 clear back to the app's default.
            identities[i] = try await model.store.api.updateIdentity(identity.id, composeFont: font ?? "", composeFontSize: size ?? 0)
            await model.store.pull()
        } catch {
            identities[i] = before
            model.report(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
        }
    }
}

/// One address: Font and Size menus, and a line of text in what they pick.
private struct ComposeFontRow: View {
    let identity: SettingsIdentity
    let save: (String?, Int?) async -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(identity.name.isEmpty ? identity.email : identity.name)
            if !identity.name.isEmpty {
                Text(identity.email).font(.footnote).foregroundStyle(.secondary)
            }
        }
        Picker("Font", selection: Binding(get: { identity.composeFont ?? "" }, set: { key in
            Task { await save(key.isEmpty ? nil : key, identity.composeFontSize) }
        })) {
            Text("Default Font").tag("")
            ForEach(ComposeFonts.families) { f in Text(f.name).tag(f.key) }
        }
        Picker("Size", selection: Binding(get: { identity.composeFontSize ?? 0 }, set: { px in
            Task { await save(identity.composeFont, px == 0 ? nil : px) }
        })) {
            ForEach(ComposeFonts.sizes) { s in Text(s.name).tag(s.px ?? 0) }
        }
        Text("The quick brown fox jumps over the lazy dog.")
            .font(Font(ComposeFonts.baseFont(key: identity.composeFont, px: identity.composeFontSize,
                                             system: UIFont.preferredFont(forTextStyle: .body))))
            .foregroundStyle(.secondary)
            .accessibilityLabel("Preview")
    }
}
