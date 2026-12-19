import PosternKit
import SwiftUI

/// What is offered under the search field: filters in plain words and recent searches to start
/// with, then the Hub's suggestions for the word being typed.
struct SearchSuggestionList: View {
    let model: MailModel
    @AppStorage(RecentSearches.key) private var recent = ""
    @State private var found: [SearchSuggestion] = []

    private static let filters = [
        (String(localized: "Unread"), "is:unread", "envelope.badge"), (String(localized: "Starred"), "is:starred", "star"),
        (String(localized: "With Attachments"), "has:attachment", "paperclip"), (String(localized: "From VIPs"), "is:vip", "crown"),
        (String(localized: "Last 7 Days"), "newer_than:7d", "calendar.badge.clock"), (String(localized: "Invitations"), "has:invite", "calendar"),
    ]

    static let recentKey = RecentSearches.key

    /// The operators worth knowing, with what they do: a value-less one ("body:") goes into the
    /// field to be completed, the others search at once.
    private static let operators = [
        (String(localized: "In the message text"), "body:", "text.alignleft"),
        (String(localized: "PDFs attached"), "has:pdf", "doc.richtext"),
        (String(localized: "Documents attached"), "has:document", "doc.text"),
        (String(localized: "Spreadsheets attached"), "has:spreadsheet", "tablecells"),
        (String(localized: "Presentations attached"), "has:presentation", "rectangle.on.rectangle"),
        (String(localized: "Pictures attached"), "has:image", "photo"),
    ]

    var body: some View {
        Group {
            // Once the results for this text are showing, nothing lies over them.
            if model.searchText != model.search {
                if model.searchText.isEmpty {
                    Section("Filters") {
                        ForEach(Self.filters, id: \.1) { title, term, symbol in
                            Button(title, systemImage: symbol) { run(term) }
                        }
                    }
                    Section("Search Operators") {
                        ForEach(Self.operators, id: \.1) { title, term, symbol in
                            Button { if term.hasSuffix(":") { model.searchText = term } else { run(term) } } label: {
                                Label { Text("\(title)  \(Text(term).foregroundStyle(.secondary))") } icon: { Image(systemName: symbol) }
                            }
                        }
                    }
                    if !recent.isEmpty {
                        Section("Recent") {
                            ForEach(recent.split(separator: "\n").map(String.init), id: \.self) { query in
                                Button(query, systemImage: "clock.arrow.circlepath") { run(query) }
                            }
                            Button("Clear Recent Searches", role: .destructive) { recent = "" }
                        }
                    }
                } else {
                    ForEach(localOperators, id: \.1) { title, term, symbol in
                        Button { apply(term) } label: { Label(term, systemImage: symbol) }
                    }
                    ForEach(found.filter { s in !localOperators.contains { $0.1 == s.insert } }, id: \.self) { s in
                        Button { apply(s.insert) } label: {
                            Label(s.label, systemImage: symbol(s.kind))
                        }
                    }
                }
            }
        }
        .task(id: model.searchText) {
            found = []
            let text = model.searchText
            guard !text.trimmingCharacters(in: .whitespaces).isEmpty else { return }
            try? await Task.sleep(for: .milliseconds(180))
            guard !Task.isCancelled, let r = try? await model.store.api.searchSuggestions(text) else { return }
            found = Array(r.prefix(8))
        }
    }

    /// The operators the typed word is the start of ("has:p" → has:pdf, has:presentation).
    private var localOperators: [(String, String, String)] {
        let last = (model.searchText.split(separator: " ", omittingEmptySubsequences: false).last.map(String.init) ?? "").lowercased()
        guard last.count >= 2 else { return [] }
        return Self.operators.filter { $0.1.hasPrefix(last) && $0.1 != last }
    }

    private func symbol(_ kind: String) -> String {
        switch kind {
        case "contact": "person"
        case "folder": "folder"
        case "tag": "tag"
        default: "line.3.horizontal.decrease"
        }
    }

    private func run(_ query: String) {
        model.searchText = query
        model.submitSearch()
    }

    /// Puts a suggestion in place of the word being typed.
    private func apply(_ insert: String) {
        var words = model.searchText.split(separator: " ", omittingEmptySubsequences: false).map(String.init)
        words[words.count - 1] = insert
        let next = words.joined(separator: " ")
        // "from:" still wants a value.
        if insert.hasSuffix(":") { model.searchText = next } else { run(next) }
    }
}
