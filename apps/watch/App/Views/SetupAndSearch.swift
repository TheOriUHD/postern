import SwiftUI

/// Not signed in: the phone connects the watch (Settings ▸ Apple Watch in Postern on iPhone, or
/// the request this screen sends).
struct SetupView: View {
    private let model = AppModel.shared

    var body: some View {
        ScrollView {
            VStack(spacing: 8) {
                HStack(spacing: 8) {
                    Image("Logo")
                        .resizable()
                        .scaledToFit()
                        .frame(width: 34, height: 34)
                        .clipShape(Circle())
                        .accessibilityHidden(true)
                    Text(String(localized: "Postern"))
                        .font(.title3.weight(.semibold))
                }
                if let notice = model.setupNotice {
                    Text(notice)
                        .font(.footnote)
                        .foregroundStyle(.orange)
                        .multilineTextAlignment(.center)
                }
                Text(message)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                if model.setupRequested {
                    ProgressView()
                        .padding(.top, 4)
                } else {
                    Button {
                        Task { await model.requestSetup() }
                    } label: {
                        Label(String(localized: "Connect"), systemImage: "iphone")
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(.accentColor)
                    .disabled(model.phoneState?.signedIn == false)
                    .padding(.top, 4)
                }
            }
            .padding(.horizontal, 4)
        }
    }

    private var message: String {
        if model.setupRequested {
            return model.phoneReachable ? String(localized: "Confirm on your iPhone.") : String(localized: "Open Postern on your iPhone to finish.")
        }
        if model.phoneState?.signedIn == false {
            return String(localized: "Sign in to Postern on your iPhone first.")
        }
        return String(localized: "Connect this watch to your Hub from Postern on your iPhone.")
    }
}

/// Search by voice or Scribble: one query, one list of results.
struct SearchView: View {
    @State private var query = ""
    @State private var results: [ThreadSummary]?
    @State private var searching = false
    @State private var failed = false
    private let model = AppModel.shared

    var body: some View {
        List {
            TextFieldLink(prompt: Text(String(localized: "Search Mail"))) {
                Label(query.isEmpty ? String(localized: "Search") : query, systemImage: "magnifyingglass")
                    .foregroundStyle(Color.accentColor)
                    .lineLimit(1)
            } onSubmit: { text in
                query = text.trimmingCharacters(in: .whitespacesAndNewlines)
                Task { await search() }
            }
            if searching {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            } else if failed {
                Text(String(localized: "Search didn't work. Try again."))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .listRowBackground(Color.clear)
            } else if let results {
                if results.isEmpty {
                    Text(String(localized: "No results"))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .listRowBackground(Color.clear)
                }
                ForEach(results) { t in
                    NavigationLink(value: t) { ThreadRow(thread: t) }
                }
            }
        }
        .navigationTitle(String(localized: "Search"))
        .task {
            if case .search(let words) = DevScreen.current, results == nil, !words.isEmpty {
                query = words
                await search()
            }
        }
    }

    private func search() async {
        guard !query.isEmpty, let api = model.api else { return }
        // A slow earlier search must not replace the answer to a later one.
        let asked = query
        searching = true
        failed = false
        do {
            let found = try await api.threads(view: "search", search: asked, limit: 20).0.threads
            guard asked == query else { return }
            results = found
        } catch {
            guard asked == query else { return }
            failed = true
        }
        searching = false
    }
}
