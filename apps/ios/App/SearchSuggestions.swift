import PosternKit
import SwiftUI

/// What is offered under the search field: filters in plain words and recent searches to start
/// with, then the Hub's suggestions for the word being typed.
struct SearchSuggestionList: View {
    let model: MailModel
    @AppStorage("recentSearches") private var recent = ""
    @State private var found: [SearchSuggestion] = []

    private static let filters = [
        (String(localized: "Unread"), "is:unread", "envelope.badge"), (String(localized: "Starred"), "is:starred", "star"),
        (String(localized: "With Attachments"), "has:attachment", "paperclip"), (String(localized: "From VIPs"), "is:vip", "crown"),
        (String(localized: "Last 7 Days"), "newer_than:7d", "calendar.badge.clock"), (String(localized: "Invitations"), "has:invite", "calendar"),
    ]

    static let recentKey = "recentSearches"

    /// Newest first, one per line, at most eight.
    static func remember(_ query: String) {
        let old = (UserDefaults.standard.string(forKey: recentKey) ?? "").split(separator: "\n").map(String.init)
        let list = [query] + old.filter { $0 != query }
        UserDefaults.standard.set(list.prefix(8).joined(separator: "\n"), forKey: recentKey)
    }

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
                    if !recent.isEmpty {
                        Section("Recent") {
                            ForEach(recent.split(separator: "\n").map(String.init), id: \.self) { query in
                                Button(query, systemImage: "clock.arrow.circlepath") { run(query) }
                            }
                            Button("Clear Recent Searches", role: .destructive) { recent = "" }
                        }
                    }
                } else {
                    ForEach(found, id: \.self) { s in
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
