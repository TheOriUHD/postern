import PosternKit
import SwiftUI

/// Filter chips under the search (Gmail style): each writes its operator into the query and
/// searches again; an active chip is filled. The query stays the source of truth.
struct SearchChipBar: View {
    @Bindable var model: WindowModel
    @State private var asking: TextChip?
    @State private var typed = ""
    @State private var pickingDates = false

    enum TextChip: String, Identifiable {
        case from, to
        var id: String { rawValue }
    }

    private var q: String { model.activeSearch ?? "" }
    private var store: MailStore { model.store }

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                textChip(.from, title: String(localized: "From"))
                textChip(.to, title: String(localized: "search.chip.to", defaultValue: "To"))
                dateChip
                attachmentChip
                chip(SearchQuery.isUnread(q)) {
                    Button { model.applySearch(SearchQuery.settingUnread(!SearchQuery.isUnread(q), in: q)) } label: {
                        Label("Unread", systemImage: "envelope.badge")
                    }
                }
                folderChip
                if store.mailboxes.count > 1 { mailboxChip }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 5)
        }
        .controlSize(.small)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
        .alert(asking == .to ? "Mail To" : "Mail From", isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), presenting: asking) { chip in
            TextField("Name or address", text: $typed)
            Button("Search") { model.applySearch(SearchQuery.setting(chip.rawValue, to: typed, in: q)) }
            Button("Cancel", role: .cancel) {}
        }
        .sheet(isPresented: $pickingDates) { DateRangeSheet(model: model) }
    }

    // MARK: Chips

    private func textChip(_ c: TextChip, title: String) -> some View {
        let value = SearchQuery.value(of: c.rawValue, in: q)
        return chip(value != nil) {
            Menu {
                Button(c == .from ? "Choose Sender…" : "Choose Recipient…") {
                    typed = value ?? ""
                    asking = c
                }
                if value != nil {
                    Button("Clear") { model.applySearch(SearchQuery.setting(c.rawValue, to: nil, in: q)) }
                }
            } label: {
                Text(value.map { "\(title): \($0)" } ?? title)
            }
        }
    }

    private var dateChip: some View {
        let filter = SearchQuery.dateFilter(in: q)
        return chip(filter != .any) {
            Menu {
                Button("Any Time") { model.applySearch(SearchQuery.settingDate(.any, in: q)) }
                Button("Past Week") { model.applySearch(SearchQuery.settingDate(.pastWeek, in: q)) }
                Button("Past Month") { model.applySearch(SearchQuery.settingDate(.pastMonth, in: q)) }
                Button("Past Year") { model.applySearch(SearchQuery.settingDate(.pastYear, in: q)) }
                Divider()
                Button("Custom Range…") { pickingDates = true }
            } label: {
                Text(Self.dateTitle(filter))
            }
        }
    }

    static func dateTitle(_ f: SearchDateFilter) -> String {
        switch f {
        case .any: String(localized: "Any Time")
        case .pastWeek: String(localized: "Past Week")
        case .pastMonth: String(localized: "Past Month")
        case .pastYear: String(localized: "Past Year")
        case .range(let a?, let b?): "\(a) – \(b)"
        case .range(let a?, nil): String(localized: "After \(a)")
        case .range(nil, let b?): String(localized: "Before \(b)")
        case .range(nil, nil): String(localized: "Any Time")
        case .other(let raw): raw
        }
    }

    static let attachmentChoices: [(value: String, title: String)] = [
        ("attachment", String(localized: "Any Attachment")), ("pdf", String(localized: "PDFs")),
        ("document", String(localized: "Documents")), ("spreadsheet", String(localized: "Spreadsheets")),
        ("presentation", String(localized: "Presentations")), ("image", String(localized: "Images")),
    ]

    private var attachmentChip: some View {
        let current = SearchQuery.attachment(in: q)
        return chip(current != nil) {
            Menu {
                ForEach(Self.attachmentChoices, id: \.value) { c in
                    Button { model.applySearch(SearchQuery.settingAttachment(c.value, in: q)) } label: {
                        if current == c.value { Label(c.title, systemImage: "checkmark") } else { Text(c.title) }
                    }
                }
                if current != nil {
                    Divider()
                    Button("Clear") { model.applySearch(SearchQuery.settingAttachment(nil, in: q)) }
                }
            } label: {
                Label(current == nil || current == "attachment" ? String(localized: "Has Attachment")
                      : Self.attachmentChoices.first { $0.value == current }?.title ?? "", systemImage: "paperclip")
            }
        }
    }

    private var folderChip: some View {
        let current = SearchQuery.value(of: "in", in: q)
        let places: [(String, String)] = ["inbox", "sent", "archive", "drafts", "spam", "trash", "all"].map { v in
            (v, v == "drafts" ? String(localized: "Drafts") : SmartView.named(v)?.title ?? v)
        }
        var seen = Set<String>()
        let custom = store.folders.filter { $0.role == .custom && $0.selectable && !$0.hidden && seen.insert($0.path).inserted }
            .sorted { $0.path.localizedStandardCompare($1.path) == .orderedAscending }
        return chip(current != nil) {
            Menu {
                ForEach(places, id: \.0) { p in
                    Button(p.1) { model.applySearch(SearchQuery.setting("in", to: p.0, in: q)) }
                }
                if !custom.isEmpty {
                    Divider()
                    ForEach(custom) { f in
                        Button(f.shownPath) { model.applySearch(SearchQuery.setting("in", to: f.path, in: q)) }
                    }
                }
                if current != nil {
                    Divider()
                    Button("Clear") { model.applySearch(SearchQuery.setting("in", to: nil, in: q)) }
                }
            } label: {
                Label(current.map { c in places.first { $0.0 == c.lowercased() }?.1 ?? c } ?? String(localized: "Folder"), systemImage: "folder")
            }
        }
    }

    private var mailboxChip: some View {
        let current = SearchQuery.value(of: "mailbox", in: q)
        return chip(current != nil) {
            Menu {
                ForEach(store.mailboxes) { m in
                    Button(m.email) { model.applySearch(SearchQuery.setting("mailbox", to: m.email, in: q)) }
                }
                if current != nil {
                    Divider()
                    Button("Clear") { model.applySearch(SearchQuery.setting("mailbox", to: nil, in: q)) }
                }
            } label: {
                Label(current ?? String(localized: "Mailbox"), systemImage: "tray.2")
            }
        }
    }

    /// A chip: filled while its filter is in the query.
    @ViewBuilder
    private func chip(_ active: Bool, @ViewBuilder _ content: () -> some View) -> some View {
        if active {
            content().buttonStyle(.borderedProminent).menuStyle(.button).fixedSize()
        } else {
            content().buttonStyle(.bordered).menuStyle(.button).fixedSize()
        }
    }
}

/// Date chip ▸ Custom Range…: the first and last day, both included.
private struct DateRangeSheet: View {
    let model: WindowModel
    @Environment(\.dismiss) private var dismiss
    @State private var from = Calendar.current.date(byAdding: .month, value: -1, to: Date()) ?? Date()
    @State private var to = Date()

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Custom Range").font(.headline)
            Form {
                DatePicker("From", selection: $from, in: ...to, displayedComponents: .date)
                DatePicker("To", selection: $to, in: from..., displayedComponents: .date)
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }
                Button("Search") {
                    let q = model.activeSearch ?? ""
                    model.applySearch(SearchQuery.settingDate(SearchQuery.range(from: from, to: to), in: q))
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 320)
    }
}

/// "Save Search…" in the search bar: keeps the search as a saved search in the sidebar.
struct SaveSearchButton: View {
    let model: WindowModel
    @State private var asking = false
    @State private var name = ""

    var body: some View {
        Button {
            name = model.activeSearch ?? ""
            asking = true
        } label: {
            Label("Save Search…", systemImage: "folder.badge.plus")
        }
        .help("Keep this search in the sidebar")
        .alert("Save Search", isPresented: $asking) {
            TextField("Name", text: $name)
            Button("Save") {
                let n = name.trimmingCharacters(in: .whitespaces)
                if !n.isEmpty { Task { await model.saveSearch(named: n) } }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("It shows in the sidebar under Saved Searches, with its unread count.")
        }
    }
}

/// Under the results: "Search on Server", then what the mail servers found that this Mac
/// doesn't show yet, and a note for each mailbox that couldn't search.
struct ServerSearchSection<Rows: View>: View {
    let model: WindowModel
    let extras: SearchExtras
    @ViewBuilder let rows: ([ThreadSummary]) -> Rows

    var body: some View {
        switch extras.server {
        case .idle:
            HStack {
                Spacer()
                Button("Search on Server") { Task { await extras.searchServer() } }
                    .help("Ask your mail servers too, for mail older than what the Hub keeps")
                Spacer()
            }
            .padding(.vertical, 4)
            .listRowSeparator(.hidden)
        case .searching:
            HStack(spacing: 8) {
                Spacer()
                ProgressView().controlSize(.small)
                Text("Searching your mail servers…").foregroundStyle(.secondary)
                Spacer()
            }
            .padding(.vertical, 4)
            .listRowSeparator(.hidden)
        case .failed(let message):
            HStack {
                Text("Couldn't search on the server: \(message)").foregroundStyle(.secondary)
                Spacer()
                Button("Try Again") { Task { await extras.searchServer() } }
            }
            .listRowSeparator(.hidden)
        case .done(_, let problems):
            let more = extras.serverOnly(excluding: model.list.threads)
            Section {
                if more.isEmpty {
                    Text("The servers found nothing that isn't listed already.").foregroundStyle(.secondary).listRowSeparator(.hidden)
                } else {
                    rows(more)
                }
                ForEach(problems) { p in
                    Label(note(p), systemImage: p.status == .failed ? "exclamationmark.triangle" : "info.circle")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .listRowSeparator(.hidden)
                }
            } header: {
                Text("On the Server")
            }
        }
    }

    private func note(_ p: ServerSearchResult.MailboxStatus) -> String {
        let name = model.store.mailbox(p.mailboxId)?.title ?? p.mailboxId
        if p.status == .unsupported { return String(localized: "\(name) can't be searched on its server.") }
        return p.error.map { String(localized: "Couldn't search \(name): \($0)") } ?? String(localized: "Couldn't search \(name).")
    }
}

/// Under the column table: "Search on Server" and how it went.
struct ServerSearchBar: View {
    let extras: SearchExtras

    var body: some View {
        HStack(spacing: 8) {
            switch extras.server {
            case .idle:
                Button("Search on Server") { Task { await extras.searchServer() } }
                    .help("Ask your mail servers too, for mail older than what the Hub keeps")
            case .searching:
                ProgressView().controlSize(.small)
                Text("Searching your mail servers…").foregroundStyle(.secondary)
            case .failed(let message):
                Text("Couldn't search on the server: \(message)").foregroundStyle(.secondary).lineLimit(2)
                Button("Try Again") { Task { await extras.searchServer() } }
            case .done(let threads, _):
                if threads.isEmpty { Text("The servers found nothing that isn't listed already.").foregroundStyle(.secondary) }
            }
        }
        .controlSize(.small)
        .frame(maxWidth: .infinity)
        .padding(.vertical, 5)
    }
}
