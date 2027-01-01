import PosternKit
import SwiftUI

/// Filter chips above the results (Gmail style): each one writes its operator into the search
/// and runs it again; a chip in use is filled. The search text stays the source of truth.
struct SearchChipRow: View {
    let model: MailModel
    @State private var asking: String?
    @State private var typed = ""
    @State private var pickingDates = false

    private var q: String { model.search ?? "" }
    private var store: MailStore { model.store }

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 8) {
                textChip("from", title: String(localized: "From"))
                textChip("to", title: String(localized: "search.chip.to", defaultValue: "To"))
                dateChip
                attachmentChip
                FilterChip(title: String(localized: "Unread"), selected: SearchQuery.isUnread(q)) {
                    model.applySearch(SearchQuery.settingUnread(!SearchQuery.isUnread(q), in: q))
                }
                folderChip
                if store.mailboxes.count > 1 { mailboxChip }
            }
            .padding(.horizontal, 16)
        }
        .scrollIndicators(.hidden)
        .alert(asking == "to" ? "Mail To" : "Mail From", isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), presenting: asking) { op in
            TextField("Name or address", text: $typed)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Search") { model.applySearch(SearchQuery.setting(op, to: typed, in: q)) }
            Button("Cancel", role: .cancel) {}
        }
        .sheet(isPresented: $pickingDates) { DateRangeSheet(model: model) }
    }

    private func textChip(_ op: String, title: String) -> some View {
        let value = SearchQuery.value(of: op, in: q)
        return Menu {
            Button(op == "from" ? "Choose Sender…" : "Choose Recipient…", systemImage: "person") {
                typed = value ?? ""
                asking = op
            }
            if value != nil {
                Button("Remove Filter", systemImage: "xmark", role: .destructive) { model.applySearch(SearchQuery.setting(op, to: nil, in: q)) }
            }
        } label: {
            ChipLabel(title: value.map { "\(title): \($0)" } ?? title, selected: value != nil)
        }
    }

    private var dateChip: some View {
        let filter = SearchQuery.dateFilter(in: q)
        return Menu {
            Button("Any Time") { model.applySearch(SearchQuery.settingDate(.any, in: q)) }
            Button("Past Week") { model.applySearch(SearchQuery.settingDate(.pastWeek, in: q)) }
            Button("Past Month") { model.applySearch(SearchQuery.settingDate(.pastMonth, in: q)) }
            Button("Past Year") { model.applySearch(SearchQuery.settingDate(.pastYear, in: q)) }
            Button("Custom Range…", systemImage: "calendar") { pickingDates = true }
        } label: {
            ChipLabel(title: Self.dateTitle(filter), selected: filter != .any)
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

    static let attachmentChoices: [(value: String, title: String, symbol: String)] = [
        ("attachment", String(localized: "Any Attachment"), "paperclip"), ("pdf", String(localized: "PDFs"), "doc.richtext"),
        ("document", String(localized: "Documents"), "doc.text"), ("spreadsheet", String(localized: "Spreadsheets"), "tablecells"),
        ("presentation", String(localized: "Presentations"), "rectangle.on.rectangle"), ("image", String(localized: "Images"), "photo"),
    ]

    private var attachmentChip: some View {
        let current = SearchQuery.attachment(in: q)
        return Menu {
            Picker("Attachment", selection: Binding(get: { current }, set: { model.applySearch(SearchQuery.settingAttachment($0, in: q)) })) {
                ForEach(Self.attachmentChoices, id: \.value) { c in
                    Label(c.title, systemImage: c.symbol).tag(String?.some(c.value))
                }
            }
            if current != nil {
                Button("Remove Filter", systemImage: "xmark", role: .destructive) { model.applySearch(SearchQuery.settingAttachment(nil, in: q)) }
            }
        } label: {
            ChipLabel(title: current == nil || current == "attachment" ? String(localized: "Has Attachment")
                      : Self.attachmentChoices.first { $0.value == current }?.title ?? "", selected: current != nil)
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
        return Menu {
            ForEach(places, id: \.0) { p in
                Button(p.1) { model.applySearch(SearchQuery.setting("in", to: p.0, in: q)) }
            }
            if !custom.isEmpty {
                Section {
                    ForEach(custom) { f in
                        Button(f.shownPath, systemImage: "folder") { model.applySearch(SearchQuery.setting("in", to: f.path, in: q)) }
                    }
                }
            }
            if current != nil {
                Button("Remove Filter", systemImage: "xmark", role: .destructive) { model.applySearch(SearchQuery.setting("in", to: nil, in: q)) }
            }
        } label: {
            ChipLabel(title: current.map { c in places.first { $0.0 == c.lowercased() }?.1 ?? c } ?? String(localized: "Folder"), selected: current != nil)
        }
    }

    private var mailboxChip: some View {
        let current = SearchQuery.value(of: "mailbox", in: q)
        return Menu {
            ForEach(store.mailboxes) { m in
                Button(m.email) { model.applySearch(SearchQuery.setting("mailbox", to: m.email, in: q)) }
            }
            if current != nil {
                Button("Remove Filter", systemImage: "xmark", role: .destructive) { model.applySearch(SearchQuery.setting("mailbox", to: nil, in: q)) }
            }
        } label: {
            ChipLabel(title: current ?? String(localized: "Mailbox"), selected: current != nil)
        }
    }
}

/// A chip that opens a menu: looks like FilterChip, with a small chevron.
private struct ChipLabel: View {
    let title: String
    let selected: Bool

    var body: some View {
        HStack(spacing: 4) {
            Text(title).lineLimit(1)
            Image(systemName: "chevron.down").font(.caption2.weight(.semibold))
        }
        .font(.subheadline.weight(selected ? .semibold : .regular))
        .foregroundStyle(selected ? AnyShapeStyle(.white) : AnyShapeStyle(.primary))
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(selected ? AnyShapeStyle(Color.accentColor) : AnyShapeStyle(Color(uiColor: .tertiarySystemFill)), in: Capsule())
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// Date chip ▸ Custom Range…: the first and last day, both included.
private struct DateRangeSheet: View {
    let model: MailModel
    @Environment(\.dismiss) private var dismiss
    @State private var from = Calendar.current.date(byAdding: .month, value: -1, to: Date()) ?? Date()
    @State private var to = Date()

    var body: some View {
        NavigationStack {
            Form {
                DatePicker("From", selection: $from, in: ...to, displayedComponents: .date)
                DatePicker("To", selection: $to, in: from..., displayedComponents: .date)
            }
            .navigationTitle("Custom Range")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel", role: .cancel) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Search") {
                        model.applySearch(SearchQuery.settingDate(SearchQuery.range(from: from, to: to), in: model.search ?? ""))
                        dismiss()
                    }
                }
            }
        }
        .presentationDetents([.medium])
    }
}

/// "This list" or "All mail" under the search field (bug O6), where the two differ.
struct SearchScopes: ViewModifier {
    @Bindable var model: MailModel

    func body(content: Content) -> some View {
        if model.searchHasScope {
            content.searchScopes($model.searchScope, activation: .onSearchPresentation) {
                Text(model.title).tag(SearchScope.here)
                Text("All mail").tag(SearchScope.all)
            }
        } else {
            content
        }
    }
}

/// Under the results: "Search on server", then what the mail servers found that the list
/// doesn't show, and a note for each mailbox that couldn't search.
struct ServerSearchRows<Rows: View>: View {
    let model: MailModel
    let extras: SearchExtras
    @ViewBuilder let rows: ([ThreadSummary]) -> Rows

    var body: some View {
        switch extras.server {
        case .idle:
            Button { Task { await extras.searchServer() } } label: {
                Label("Search on Server", systemImage: "server.rack")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .listRowSeparator(.hidden)
            .selectionDisabled()
        case .searching:
            HStack(spacing: 8) {
                ProgressView()
                Text("Searching your mail servers…").foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity)
            .listRowSeparator(.hidden)
            .selectionDisabled()
        case .failed(let message):
            VStack(spacing: 6) {
                Text("Couldn't search on the server: \(message)").font(.footnote).foregroundStyle(.secondary)
                Button("Try Again") { Task { await extras.searchServer() } }
            }
            .frame(maxWidth: .infinity)
            .listRowSeparator(.hidden)
            .selectionDisabled()
        case .done(_, let problems):
            let more = extras.serverOnly(excluding: model.list.threads)
            Section {
                if more.isEmpty {
                    Text("The servers found nothing that isn't listed already.")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .selectionDisabled()
                } else {
                    rows(more)
                }
                ForEach(problems) { p in
                    Label(note(p), systemImage: p.status == .failed ? "exclamationmark.triangle" : "info.circle")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .selectionDisabled()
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
