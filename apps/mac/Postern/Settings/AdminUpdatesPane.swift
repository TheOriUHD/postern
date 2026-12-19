import PosternKit
import SwiftUI

/// Hub Administration › Updates (web Settings › Admin › Updates): the Hub's version, the
/// newest one, "Update now", "Update automatically" and the channel; how to update by hand
/// when the Hub can't do it itself.
struct AdminUpdatesPane: View {
    @Environment(SettingsStore.self) private var store
    @State private var status: SettingsLoad<HubUpdateStatus> = .loading
    @State private var action = SettingsAction()
    /// The version an install started from: once the Hub answers with another, it restarted.
    @State private var installingFrom: String?
    /// The Hub doesn't answer while it restarts into the new version.
    @State private var restarting = false
    @State private var note: String?

    var body: some View {
        Group {
            switch status {
            case .loading: SettingsPaneLoading()
            case .failed(let m) where !restarting: SettingsLoadFailed(message: m) { await load() }
            case .failed: SettingsPaneLoading()
            case .loaded(let st): form(st)
            }
        }
        .task { await load() }
        // Ask again every few seconds while something is under way.
        .task(id: pollKey) {
            guard pollKey != nil else { return }
            try? await Task.sleep(for: .seconds(3))
            await load()
        }
    }

    private var pollKey: String? {
        if installingFrom != nil { return "install-\(Date.now.timeIntervalSince1970)" }
        if case .loaded(let st) = status, st.working { return "\(st.state)-\(Date.now.timeIntervalSince1970)" }
        return nil
    }

    @ViewBuilder private func form(_ st: HubUpdateStatus) -> some View {
        let v = HubUpdateView(st, future: Self.future)
        Form {
            Section {
                LabeledContent {
                    HStack {
                        Button("Check Now") { act { try await store.api.adminCheckUpdates() } }
                            .disabled(action.busy || v.poll)
                        if v.canUpdateNow {
                            Button("Update Now") {
                                let from = st.current
                                act(fallback: String(localized: "The update didn't start.")) {
                                    let next = try await store.api.adminInstallUpdate()
                                    installingFrom = from
                                    return next
                                }
                            }
                            .buttonStyle(.borderedProminent)
                            .disabled(action.busy)
                        }
                    }
                } label: {
                    Text("Version \(st.current)").font(.headline)
                    if restarting {
                        Text("Your Hub is restarting…")
                    } else {
                        Label { Text(v.text) } icon: { Image(systemName: Self.symbol(v.tone)).foregroundStyle(Self.color(v.tone)) }
                        if let d = v.detail { Text(d) }
                        if st.available, let notes = st.latest?.notes, let url = URL(string: notes) { Link("What's New", destination: url) }
                    }
                }
                if let e = action.error { SettingsFieldError(message: e) } else if let note { Label(note, systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.callout) }
            }
            Section {
                if v.showAuto {
                    Toggle(isOn: Binding(get: { st.auto }, set: { on in act(fallback: String(localized: "That wasn't saved.")) { try await store.api.adminSetUpdates(auto: on) } })) {
                        Text("Update automatically")
                        Text("New versions install when nobody is sending mail. Apps show that the Hub is updating.")
                    }
                    .disabled(!st.canInstall || action.busy)
                }
                Picker(selection: Binding(get: { st.channel }, set: { c in act(fallback: String(localized: "That wasn't saved.")) { try await store.api.adminSetUpdates(channel: c) } })) {
                    Text("Stable").tag("stable")
                    Text("Beta").tag("beta")
                } label: {
                    Text("Channel")
                    Text("Beta gets new versions first. They can have rough edges.")
                }
                .pickerStyle(.segmented)
                if let checked = st.checkedAt {
                    LabeledContent("Last checked", value: checked.formatted(.relative(presentation: .named)))
                }
            }
            if let how = v.howTo {
                Section {
                    Text(how).font(.body.monospaced()).textSelection(.enabled)
                } header: {
                    Text("How to update")
                } footer: {
                    Text("This Hub can't update itself. To update it, do this on the machine it runs on.")
                }
            }
        }
        .formStyle(.grouped)
    }

    private func act(fallback: String = String(localized: "Couldn't check for updates."), _ work: @escaping @MainActor () async throws -> HubUpdateStatus) {
        note = nil
        action.run(fallback: fallback) { status = .loaded(try await work()) }
    }

    private func load() async {
        do {
            var st = try await store.api.adminUpdates()
            restarting = false
            if let from = installingFrom {
                if st.current != from {
                    installingFrom = nil
                    note = String(localized: "Your Hub now runs version \(st.current).")
                    // The restarted Hub hasn't read the feed yet: ask, so it says "Up to date."
                    if st.latest == nil, let checked = try? await store.api.adminCheckUpdates() { st = checked }
                } else if st.state == "failed" || (st.state == "idle" && !st.available) {
                    installingFrom = nil
                }
            }
            status = .loaded(st)
        } catch {
            if installingFrom != nil {
                restarting = true  // the Hub is down for its restart: keep asking
            } else {
                status = .failed(SettingsErrorText.describe(error))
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
