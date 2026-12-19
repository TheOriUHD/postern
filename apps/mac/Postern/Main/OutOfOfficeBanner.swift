import PosternKit
import SwiftUI

/// Which mailboxes answer automatically right now (out-of-office), for the mail list's banner.
@MainActor
@Observable
final class OutOfOfficeStatus {
    static let shared = OutOfOfficeStatus()

    struct Active: Identifiable, Equatable {
        let id: ID
        let email: String
        let until: Date?
        let state: OutOfOffice
    }

    private(set) var active: [Active] = []
    @ObservationIgnored private var loadedAt: Date?
    @ObservationIgnored private var observer: NSObjectProtocol?

    func load(_ store: MailStore, force: Bool = false) async {
        if observer == nil {
            observer = NotificationCenter.default.addObserver(forName: .posternOutOfOfficeChanged, object: nil, queue: .main) { _ in
                Task { @MainActor in OutOfOfficeStatus.shared.loadedAt = nil }
            }
        }
        if !force, let loadedAt, Date().timeIntervalSince(loadedAt) < 300 { return }
        loadedAt = Date()
        var out: [Active] = []
        for m in store.mailboxes {
            guard let o = try? await store.api.outOfOffice(mailboxId: m.id), o.active else { continue }
            out.append(Active(id: m.id, email: m.email, until: o.end, state: o))
        }
        active = out
    }

    func turnOff(_ a: Active, store: MailStore) async {
        var input = a.state.input
        input.enabled = false
        do {
            _ = try await store.api.updateOutOfOffice(mailboxId: a.id, input)
            active.removeAll { $0.id == a.id }
            ToastCenter.shared.show(String(localized: "Out of office is off for \(a.email)"))
        } catch {
            ToastCenter.shared.show(String(localized: "Out of office wasn't turned off: \(error.localizedDescription)"))
        }
    }
}

/// "Out of office is on for <mailbox> until <date>" with Turn Off, over the mail list.
struct OutOfOfficeBanner: View {
    let store: MailStore
    private var status: OutOfOfficeStatus { .shared }

    var body: some View {
        VStack(spacing: 0) {
            ForEach(status.active) { a in
                HStack(spacing: 8) {
                    Image(systemName: "airplane").foregroundStyle(.teal)
                    Text(text(a)).font(.callout).lineLimit(2)
                    Spacer(minLength: 4)
                    Button("Turn Off") { Task { await status.turnOff(a, store: store) } }
                        .controlSize(.small)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(Color.teal.opacity(0.1))
                Divider()
            }
        }
        .task(id: store.mailboxes.map(\.id)) { await status.load(store) }
        .onReceive(NotificationCenter.default.publisher(for: .posternOutOfOfficeChanged)) { _ in
            Task { await status.load(store, force: true) }
        }
    }

    private func text(_ a: OutOfOfficeStatus.Active) -> String {
        if let until = a.until {
            return String(localized: "Out of office is on for \(a.email) until \(until.formatted(date: .abbreviated, time: .shortened))")
        }
        return String(localized: "Out of office is on for \(a.email)")
    }
}
