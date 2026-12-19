import PosternKit
import SwiftUI

/// Quick Steps (manual rules) on iPhone and iPad: in the conversation's menus and on ⌃⌘1–9
/// with an iPad keyboard. They run on the open conversation; the toast offers Undo.
@MainActor
@Observable
final class QuickStepCenter {
    static let shared = QuickStepCenter()

    private(set) var rules: [Rule] = []
    @ObservationIgnored private var api: APIClient?
    @ObservationIgnored private var observer: NSObjectProtocol?

    var quickSteps: [Rule] { QuickSteps.list(rules) }
    var toolbarSteps: [Rule] { QuickSteps.toolbar(rules) }

    func attach(_ api: APIClient) {
        self.api = api
        if observer == nil {
            observer = NotificationCenter.default.addObserver(forName: .posternRulesChanged, object: nil, queue: .main) { _ in
                Task { @MainActor in await QuickStepCenter.shared.reload() }
            }
        }
        Task { await reload() }
    }

    func reload() async {
        guard let api else { return }
        if let list = try? await api.rules() { rules = list }
    }

    func run(_ rule: Rule, on ids: Set<ID>, toasts: Toasts) {
        guard !ids.isEmpty, let api else { return }
        let started = Date().addingTimeInterval(-2)
        Task {
            do {
                let result = try await api.runRule(rule.id, .threads(Array(ids)))
                let text = QuickSteps.doneText(rule, result)
                if result.simulated == true || result.matched == 0 {
                    toasts.show(text)
                } else {
                    toasts.show(text, undo: { Task { await Self.undo(rule, since: started, threads: ids, api: api, toasts: toasts) } })
                }
            } catch {
                toasts.show(String(localized: "\(rule.name) didn't run: \(error.localizedDescription)"))
            }
        }
    }

    private static func undo(_ rule: Rule, since: Date, threads: Set<ID>, api: APIClient, toasts: Toasts) async {
        do {
            let page = try await api.ruleActivity(ruleId: rule.id, limit: 200)
            let entries = page.items.filter { a in
                a.undoable && a.undoneAt == nil && (a.createdAt ?? .distantPast) >= since && (a.threadId.map(threads.contains) ?? true)
            }
            guard !entries.isEmpty else {
                toasts.show(String(localized: "There's nothing to undo. See Rule Activity in Settings."))
                return
            }
            for a in entries { _ = try await api.undoRuleActivity(a.id) }
            toasts.show(String(localized: "Undone: \(rule.name)"))
        } catch {
            toasts.show(RuleWords.undoFailure(error).text)
        }
    }
}

/// The Quick Steps as menu items for a conversation.
struct QuickStepsMenu: View {
    let ids: Set<ID>
    let toasts: Toasts
    private var center: QuickStepCenter { .shared }

    var body: some View {
        ForEach(center.quickSteps) { r in
            Button(r.name, systemImage: QuickSteps.symbol(r)) { center.run(r, on: ids, toasts: toasts) }
        }
    }
}

extension FocusedValues {
    /// The mail model of the window in front (iPad keyboard commands).
    @Entry var mailModel: MailModel?
}

/// Quick Steps on ⌃⌘1–9 (iPad keyboard, and the iPad menu bar).
struct QuickStepCommands: Commands {
    @FocusedValue(\.mailModel) private var model

    var body: some Commands {
        CommandMenu("Quick Steps") {
            let center = QuickStepCenter.shared
            if center.quickSteps.isEmpty { Text("No Quick Steps yet") }
            ForEach(center.quickSteps) { r in
                let open = model?.openThread
                let button = Button(r.name) {
                    if let model, let open { center.run(r, on: [open], toasts: model.toasts) }
                }
                .disabled(open == nil)
                if let n = r.quickStep?.shortcut {
                    button.keyboardShortcut(KeyEquivalent(Character(String(n))), modifiers: [.control, .command])
                } else {
                    button
                }
            }
        }
    }
}
