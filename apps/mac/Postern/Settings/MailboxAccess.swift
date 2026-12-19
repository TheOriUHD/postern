import AppKit
import PosternKit
import SwiftUI

/// "More access" of a Google or Microsoft mailbox: contacts, cloud links for large files and
/// shared mailboxes, each asked for only when turned on (a new consent in the browser, as when
/// the mailbox signs in again).
struct MailboxMoreAccess: View {
    var mailbox: AccountsMailbox
    @Environment(SettingsStore.self) private var store
    @State private var action = SettingsAction()
    @State private var openedBrowser = false
    @State private var addingShared = false
    @State private var syncing = false

    private var isMicrosoft: Bool { mailbox.provider == "microsoft" }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("More access").font(.callout.weight(.semibold))
            ForEach(mailbox.extras.available, id: \.self) { extra in
                row(extra)
            }
            if openedBrowser {
                Label("Finish in your browser. This list follows by itself.", systemImage: "safari")
                    .font(.caption).foregroundStyle(.secondary)
            }
            SettingsFieldError(message: action.error)
            Text(isMicrosoft ? "Postern asks Microsoft for this access only when you turn it on." : "Postern asks Google for this access only when you turn it on.")
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("mailbox.moreAccess")
        .sheet(isPresented: $addingShared) { AddSharedMailboxSheet(parent: mailbox) }
    }

    @ViewBuilder
    private func row(_ extra: String) -> some View {
        let on = mailbox.extras.has(extra)
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title(extra))
                if on, extra == MailboxExtras.contacts, let c = mailbox.contacts {
                    Text(contactsLine(c)).font(.caption).foregroundStyle(c.error == nil ? Color.secondary : Color.orange)
                }
            }
            Spacer()
            if on {
                if extra == MailboxExtras.contacts {
                    Button("Sync Now") { sync() }
                        .controlSize(.small)
                        .disabled(syncing)
                }
                if extra == MailboxExtras.sharedMailboxes, isMicrosoft, store.hub?.has(MailCapability.sharedMailboxes) == true {
                    Button("Add Shared Mailbox…") { addingShared = true }
                        .controlSize(.small)
                }
                Label("On", systemImage: "checkmark.circle.fill")
                    .foregroundStyle(.green)
                    .font(.callout)
            } else {
                Button("Allow…") { allow(extra) }
                    .controlSize(.small)
                    .disabled(action.busy)
                    .accessibilityLabel(Text("Allow \(title(extra))"))
            }
        }
    }

    private func title(_ extra: String) -> String {
        switch extra {
        case MailboxExtras.contacts: String(localized: "Contacts (read only)")
        case MailboxExtras.cloudFiles: isMicrosoft ? String(localized: "OneDrive links for large files") : String(localized: "Google Drive links for large files")
        case MailboxExtras.sharedMailboxes: String(localized: "Shared mailboxes")
        default: extra
        }
    }

    private func contactsLine(_ c: MailboxContactsState) -> String {
        if let e = c.error { return e }
        let n = c.count == 1 ? String(localized: "1 contact") : String(localized: "\(c.count) contacts")
        guard let at = c.syncedAt else { return n }
        return String(localized: "\(n) · synced \(SettingsDate.relative(at))")
    }

    /// A new consent for everything wanted: what's granted plus this one.
    private func allow(_ extra: String) {
        let wanted = Array(Set(mailbox.extras.granted + [extra])).sorted()
        action.run(fallback: String(localized: "Couldn't open the sign-in page. Try again.")) {
            let r = try await store.api.mailboxOAuthExtras(provider: isMicrosoft ? "microsoft" : "gmail", mailboxId: mailbox.id,
                                                           extras: wanted, loginHint: mailbox.email)
            if let url = URL(string: r.authUrl) { NSWorkspace.shared.open(url) }
            openedBrowser = true
        }
    }

    private func sync() {
        syncing = true
        action.run(fallback: String(localized: "The contacts weren't synced. Try again.")) {
            defer { syncing = false }
            try await store.api.syncMailboxContacts(mailbox.id)
            await store.reloadMailboxes()
        }
    }
}

/// Add shared mailbox…: the address (and a name) of a Microsoft shared or delegated mailbox the
/// signed-in account can open.
struct AddSharedMailboxSheet: View {
    var parent: AccountsMailbox
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var email = ""
    @State private var name = ""
    @State private var action = SettingsAction()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Add shared mailbox").font(.headline)
            Text("A shared or delegated mailbox that \(parent.email) can open. It signs in with that account.")
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Form {
                TextField("Address", text: $email, prompt: Text(verbatim: "team@example.com"))
                TextField("Name", text: $name, prompt: Text("Optional"))
            }
            .formStyle(.columns)
            SettingsFieldError(message: action.error)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Add", action: add)
                    .keyboardShortcut(.defaultAction)
                    .disabled(email.trimmingCharacters(in: .whitespaces).isEmpty || action.busy)
            }
        }
        .padding(20)
        .frame(width: 420)
    }

    private func add() {
        let e = email.trimmingCharacters(in: .whitespaces)
        guard SettingsEmail.isValid(e) else {
            action.error = String(localized: "Enter a full email address, for example name@example.com.")
            return
        }
        action.run(fallback: String(localized: "The shared mailbox wasn't added. Try again.")) {
            let mb = try await store.api.addSharedMailbox(via: parent.id, email: e, displayName: name.trimmingCharacters(in: .whitespaces))
            store.noteMailbox(mb)
            await store.reloadMailboxes()
            dismiss()
        }
    }
}

/// Find addresses…: the send-as addresses the provider knows for a mailbox, with Add for the ones
/// that aren't identities yet.
struct FindAddressesSheet: View {
    var mailbox: AccountsMailbox
    var added: () async -> Void
    @Environment(SettingsStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var result: SettingsLoad<DiscoveredAliases> = .loading
    @State private var addedNow: Set<String> = []
    @State private var action = SettingsAction()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Addresses of \(mailbox.email)").font(.headline)
            switch result {
            case .loading:
                ProgressView().controlSize(.small).frame(maxWidth: .infinity, minHeight: 60)
            case .failed(let m):
                Text(m).foregroundStyle(.secondary)
            case .loaded(let r):
                if !r.supported {
                    Text("This provider doesn't list extra addresses. Add one by hand.")
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                } else if r.aliases.isEmpty {
                    Text("No other addresses found.").foregroundStyle(.secondary)
                } else {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 8) {
                            ForEach(r.aliases) { a in aliasRow(a) }
                        }
                    }
                    .frame(maxHeight: 320)
                }
            }
            SettingsFieldError(message: action.error)
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 460)
        .task {
            do { result = .loaded(try await store.api.discoverAliases(mailboxId: mailbox.id)) } catch { result = .failed(SettingsErrorText.describe(error)) }
        }
    }

    private func aliasRow(_ a: DiscoveredAlias) -> some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text(a.name.map { "\($0) <\(a.email)>" } ?? a.email)
                if !a.verified {
                    Text("Not verified by the provider").font(.caption).foregroundStyle(.orange)
                }
            }
            Spacer()
            if a.hasIdentity || addedNow.contains(a.id) {
                Label("Added", systemImage: "checkmark").foregroundStyle(.secondary).font(.callout)
            } else {
                Button("Add") { add(a) }
                    .controlSize(.small)
                    .disabled(action.busy)
            }
        }
    }

    private func add(_ a: DiscoveredAlias) {
        action.run(fallback: String(localized: "The address wasn't added. Try again.")) {
            _ = try await store.api.createIdentity(mailboxId: mailbox.id, email: a.email, name: a.name ?? "")
            addedNow.insert(a.id)
            await added()
        }
    }
}
