import PosternKit
import SwiftUI

// Mailbox settings for provider extras: More access (contacts, cloud links, shared mailboxes),
// adding a Microsoft shared mailbox, and the mailbox's sending addresses (delegation, Find addresses).

extension SettingsModel {
    /// "Shared · via anna@contoso.com" for a shared or delegated mailbox.
    func sharedSubtitle(_ m: AccountsMailbox) -> String? {
        guard let parent = m.sharedVia else { return nil }
        let email = mailboxes.first { $0.id == parent }?.email ?? parent
        return String(localized: "Shared · via \(email)")
    }

    func loadIdentities() async {
        do { identities = try await store.api.identities() } catch { report(String(localized: "Couldn’t load your addresses: \(error.localizedDescription)")) }
    }
}

/// Optional access the provider can give: on, or "Allow…" (a new consent that asks for it too).
struct MoreAccessSection: View {
    let model: SettingsModel
    let mailbox: AccountsMailbox
    /// The provider's consent page, shown by the mailbox screen.
    @Binding var consent: URL?
    @State private var asking: String?
    @State private var syncing = false

    var body: some View {
        if !mailbox.extras.available.isEmpty {
            Section {
                ForEach(mailbox.extras.available, id: \.self) { extra in
                    row(extra)
                }
            } header: {
                Text("More access")
            } footer: {
                Text(mailbox.provider == "microsoft" ? "Postern asks Microsoft for this access only when you turn it on." : "Postern asks Google for this access only when you turn it on.")
            }
        }
    }

    @ViewBuilder
    private func row(_ extra: String) -> some View {
        let label = MoreAccess.label(extra, provider: mailbox.provider)
        if mailbox.extras.has(extra) {
            LabeledContent(label) { Text("On") }
            if extra == MailboxExtras.contacts, let state = mailbox.contacts {
                VStack(alignment: .leading, spacing: 4) {
                    if let synced = state.syncedAt {
                        Text("\(state.count) contacts · synced \(synced.formatted(.relative(presentation: .named)))")
                    } else {
                        Text("\(state.count) contacts")
                    }
                    if let error = state.error { Text(error).foregroundStyle(.red) }
                }
                .font(.footnote)
                .foregroundStyle(.secondary)
                Button("Sync Now", systemImage: "arrow.clockwise") { sync() }
                    .disabled(syncing)
            }
        } else {
            LabeledContent(label) {
                if asking == extra {
                    ProgressView()
                } else {
                    Button("Allow…") { allow(extra) }
                }
            }
        }
    }

    private func allow(_ extra: String) {
        asking = extra
        Task {
            defer { asking = nil }
            do {
                consent = try await MoreAccess.consentURL(model.store.api, provider: mailbox.provider, mailboxId: mailbox.id, email: mailbox.email,
                                                          granted: mailbox.extras.granted, adding: extra)
            } catch {
                model.report(error.localizedDescription)
            }
        }
    }

    private func sync() {
        syncing = true
        Task {
            defer { syncing = false }
            do {
                try await model.store.api.syncMailboxContacts(mailbox.id)
                model.report(String(localized: "Reading your contacts again"))
                try? await Task.sleep(for: .seconds(2))
                await model.load()
            } catch {
                model.report(String(localized: "Couldn’t sync the contacts: \(error.localizedDescription)"))
            }
        }
    }
}

/// "Add Shared Mailbox…" for a Microsoft mailbox allowed to open shared mailboxes.
struct AddSharedMailboxButton: View {
    let model: SettingsModel
    let mailbox: AccountsMailbox
    @State private var asking = false
    @State private var email = ""
    @State private var name = ""
    @State private var busy = false

    var body: some View {
        Button("Add Shared Mailbox…", systemImage: "person.2") {
            email = ""
            name = ""
            asking = true
        }
        .disabled(busy)
        .alert("Add Shared Mailbox", isPresented: $asking) {
            TextField("Address", text: $email)
                .keyboardType(.emailAddress)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            TextField("Name (optional)", text: $name)
            Button("Add") { add() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("A shared mailbox, or someone else’s mailbox you were given access to.")
        }
    }

    private func add() {
        let address = email.trimmingCharacters(in: .whitespaces)
        guard Recipients.isAddress(address) else {
            model.report(String(localized: "\(address) doesn’t look like an email address."))
            return
        }
        busy = true
        Task {
            defer { busy = false }
            do {
                let added = try await model.store.api.addSharedMailbox(via: mailbox.id, email: address, displayName: name.trimmingCharacters(in: .whitespaces))
                model.report(String(localized: "\(added.email) was added"))
                await model.load()
                await model.store.pull()
            } catch {
                model.report(String(localized: "Couldn’t add it: \(error.localizedDescription)"))
            }
        }
    }
}

/// The addresses this mailbox sends from: how each one sends (Microsoft delegation) and Find addresses.
struct MailboxAddresses: View {
    let model: SettingsModel
    let mailbox: AccountsMailbox

    private var mine: [SettingsIdentity] {
        model.identities.filter { $0.mailboxId == mailbox.id }.sorted { $0.sortOrder < $1.sortOrder }
    }

    var body: some View {
        Form {
            Section {
                ForEach(mine) { i in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(i.name.isEmpty ? i.email : i.name)
                        if !i.name.isEmpty { Text(i.email).font(.footnote).foregroundStyle(.secondary) }
                    }
                    if delegable(i) {
                        Picker("Sending", selection: Binding(get: { i.delegation ?? "sendAs" }, set: { setDelegation(i, $0) })) {
                            Text("Send as").tag("sendAs")
                            Text("Send on behalf of").tag("onBehalf")
                        }
                    }
                }
            } footer: {
                if mine.contains(where: delegable) {
                    Text("“Send on behalf of” shows recipients that you sent it for the mailbox’s owner.")
                }
            }
            if model.store.can(MailCapability.aliasDiscovery) {
                Section {
                    NavigationLink("Find Addresses…") { FindAddresses(model: model, mailbox: mailbox) }
                }
            }
        }
        .navigationTitle("Addresses")
        .task { await model.loadIdentities() }
    }

    /// Microsoft addresses that aren't the mailbox's own sign-in: a shared mailbox, a delegate.
    private func delegable(_ i: SettingsIdentity) -> Bool {
        mailbox.provider == "microsoft" && (mailbox.sharedVia != nil || i.email.caseInsensitiveCompare(mailbox.email) != .orderedSame)
    }

    private func setDelegation(_ i: SettingsIdentity, _ value: String) {
        guard let index = model.identities.firstIndex(where: { $0.id == i.id }) else { return }
        let before = model.identities[index]
        model.identities[index].delegation = value
        Task {
            do {
                let saved = try await model.store.api.setIdentityDelegation(i.id, value)
                if let j = model.identities.firstIndex(where: { $0.id == i.id }) { model.identities[j] = saved }
                await model.store.pull()
            } catch {
                if let j = model.identities.firstIndex(where: { $0.id == i.id }) { model.identities[j] = before }
                model.report(String(localized: "That couldn’t be saved: \(error.localizedDescription)"))
            }
        }
    }
}

/// The send-as addresses the provider knows for this mailbox, to add as sending addresses.
private struct FindAddresses: View {
    let model: SettingsModel
    let mailbox: AccountsMailbox
    @State private var found: DiscoveredAliases?
    @State private var problem: String?
    @State private var adding: String?
    @State private var added: Set<String> = []

    var body: some View {
        List {
            if let found {
                if !found.supported {
                    Text("This provider doesn’t list extra addresses. Add one by hand.").foregroundStyle(.secondary)
                } else if found.aliases.isEmpty {
                    Text("No other addresses found.").foregroundStyle(.secondary)
                } else {
                    ForEach(found.aliases) { a in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(a.email)
                                if let n = a.name { Text(n).font(.footnote).foregroundStyle(.secondary) }
                                if !a.verified { Text("Not verified by the provider").font(.footnote).foregroundStyle(.orange) }
                            }
                            Spacer()
                            if a.hasIdentity || added.contains(a.id) {
                                Image(systemName: "checkmark").foregroundStyle(.secondary).accessibilityLabel("Added")
                            } else if adding == a.id {
                                ProgressView()
                            } else {
                                Button("Add") { add(a) }.buttonStyle(.bordered)
                            }
                        }
                    }
                }
            } else if let problem {
                Text(problem).foregroundStyle(.secondary)
            } else {
                HStack { Spacer(); ProgressView(); Spacer() }
            }
        }
        .navigationTitle("Find Addresses")
        .task {
            do { found = try await model.store.api.discoverAliases(mailboxId: mailbox.id) } catch { problem = error.localizedDescription }
        }
    }

    private func add(_ a: DiscoveredAlias) {
        adding = a.id
        Task {
            defer { adding = nil }
            do {
                _ = try await model.store.api.createIdentity(mailboxId: mailbox.id, email: a.email, name: a.name ?? mailbox.displayName)
                added.insert(a.id)
                await model.loadIdentities()
                await model.store.pull()
            } catch {
                model.report(String(localized: "Couldn’t add it: \(error.localizedDescription)"))
            }
        }
    }
}
