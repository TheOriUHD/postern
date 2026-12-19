import PosternKit
import SwiftUI

/// Settings › Hub Updates, for admins (web Settings › Admin › Updates, Mac Hub
/// Administration › Updates): the Hub's version, the newest one, "Update Now",
/// "Update Automatically" and the channel, or how to update by hand.
struct HubUpdatesScreen: View {
    let model: SettingsModel
    @State private var status: HubUpdateStatus?
    @State private var loadError: String?
    @State private var busy = false
    /// The version an install started from: once the Hub answers with another, it restarted.
    @State private var installingFrom: String?
    /// The Hub doesn't answer while it restarts into the new version.
    @State private var restarting = false

    var body: some View {
        Group {
            if let status {
                form(status)
            } else if let loadError {
                ContentUnavailableView {
                    Label("Couldn’t load the update status", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(loadError)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else {
                ProgressView()
            }
        }
        .navigationTitle("Hub Updates")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
        .refreshable { await load() }
        // Ask again every few seconds while something is under way.
        .task(id: pollKey) {
            guard pollKey != nil else { return }
            try? await Task.sleep(for: .seconds(3))
            await load()
        }
    }

    private var pollKey: String? {
        if installingFrom != nil { return "install-\(Date.now.timeIntervalSince1970)" }
        if let st = status, st.working { return "\(st.state)-\(Date.now.timeIntervalSince1970)" }
        return nil
    }

    private func form(_ st: HubUpdateStatus) -> some View {
        let v = HubUpdateView(st, future: Self.future)
        return Form {
            Section {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Version \(st.current)").font(.headline)
                    if restarting {
                        Label("Your Hub is restarting…", systemImage: "arrow.triangle.2.circlepath")
                            .foregroundStyle(.secondary)
                    } else {
                        Label { Text(v.text) } icon: {
                            Image(systemName: Self.symbol(v.tone)).foregroundStyle(Self.color(v.tone))
                        }
                        if let d = v.detail { Text(d).font(.callout).foregroundStyle(.secondary) }
                    }
                }
                .padding(.vertical, 2)
                if v.canUpdateNow && !restarting {
                    Button {
                        let from = st.current
                        run(String(localized: "The update didn’t start")) {
                            let next = try await model.store.api.adminInstallUpdate()
                            installingFrom = from
                            return next
                        }
                    } label: {
                        Label("Update Now", systemImage: "arrow.down.circle.fill")
                    }
                    .disabled(busy)
                }
                if st.available, let notes = st.latest?.notes, let url = URL(string: notes) {
                    Link(destination: url) { Label("What’s New", systemImage: "doc.text") }
                }
                Button {
                    run(String(localized: "Couldn’t check for updates")) { try await model.store.api.adminCheckUpdates() }
                } label: {
                    Label("Check Now", systemImage: "arrow.clockwise")
                }
                .disabled(busy || v.poll || restarting)
            } footer: {
                if let checked = st.checkedAt {
                    Text("Last checked \(checked.formatted(.relative(presentation: .named))).")
                }
            }

            Section {
                if v.showAuto {
                    Toggle("Update Automatically", isOn: Binding(get: { st.auto }, set: { on in
                        run(String(localized: "That wasn’t saved")) { try await model.store.api.adminSetUpdates(auto: on) }
                    }))
                    .disabled(!st.canInstall || busy)
                }
                Picker("Channel", selection: Binding(get: { st.channel }, set: { c in
                    run(String(localized: "That wasn’t saved")) { try await model.store.api.adminSetUpdates(channel: c) }
                })) {
                    Text("Stable").tag("stable")
                    Text("Beta").tag("beta")
                }
            } footer: {
                Text(v.showAuto
                    ? "New versions install when nobody is sending mail. Apps show that the Hub is updating. Beta gets new versions first; they can have rough edges."
                    : "Beta gets new versions first. They can have rough edges.")
            }

            if let how = v.howTo {
                Section {
                    Text(how).font(.callout.monospaced()).textSelection(.enabled)
                } header: {
                    Text("How to Update")
                } footer: {
                    Text("This Hub can’t update itself. To update it, do this on the machine it runs on.")
                }
            }
        }
    }

    private func run(_ failed: String, _ work: @escaping @MainActor () async throws -> HubUpdateStatus) {
        guard !busy else { return }
        busy = true
        Task {
            defer { busy = false }
            do { status = try await work() } catch { model.report("\(failed): \(error.localizedDescription)") }
        }
    }

    private func load() async {
        do {
            var st = try await model.store.api.adminUpdates()
            restarting = false
            loadError = nil
            if let from = installingFrom {
                if st.current != from {
                    installingFrom = nil
                    model.report(String(localized: "Your Hub now runs version \(st.current)."))
                    // The restarted Hub hasn't read the feed yet: ask, so it says "Up to date."
                    if st.latest == nil, let checked = try? await model.store.api.adminCheckUpdates() { st = checked }
                } else if st.state == "failed" || (st.state == "idle" && !st.available) {
                    installingFrom = nil
                }
            }
            status = st
        } catch {
            if installingFrom != nil {
                restarting = true  // down for its restart: keep asking
            } else if status == nil {
                loadError = error.localizedDescription
            }
        }
    }

    private static func future(_ d: Date) -> String { d.formatted(.relative(presentation: .named)) }

    private static func symbol(_ t: HubUpdateView.Tone) -> String {
        switch t {
        case .ok: "checkmark.circle.fill"
        case .warn: "exclamationmark.triangle.fill"
        case .error: "xmark.octagon.fill"
        case .muted: "arrow.down.circle"
        }
    }

    private static func color(_ t: HubUpdateView.Tone) -> Color {
        switch t {
        case .ok: .green
        case .warn: .orange
        case .error: .red
        case .muted: .secondary
        }
    }
}
