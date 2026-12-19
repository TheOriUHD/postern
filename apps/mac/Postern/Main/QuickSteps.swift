import PosternKit
import SwiftUI

/// Quick Steps (manual rules) for the mail windows: loaded from the Hub, run on the selection,
/// with Undo from the rule's activity log.
@MainActor
@Observable
final class QuickStepCenter {
    static let shared = QuickStepCenter()

    private(set) var rules: [Rule] = []
    @ObservationIgnored private var api: APIClient?
    @ObservationIgnored private var observer: NSObjectProtocol?

    var quickSteps: [Rule] { QuickSteps.list(rules) }
    var toolbarSteps: [Rule] { QuickSteps.toolbar(rules) }

    /// Loads once per store; later calls only refresh.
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

    func forShortcut(_ n: Int) -> Rule? { QuickSteps.forShortcut(n, in: rules) }

    /// Runs a Quick Step on the selected conversations; the toast offers Undo for what it did.
    func run(_ rule: Rule, model: WindowModel) {
        let ids = Array(model.selection)
        guard !ids.isEmpty, let api else { return }
        let started = Date().addingTimeInterval(-2)
        Task {
            do {
                let result = try await api.runRule(rule.id, .threads(ids))
                let text = QuickSteps.doneText(rule, result)
                if result.simulated == true || result.matched == 0 {
                    ToastCenter.shared.show(text)
                    return
                }
                ToastCenter.shared.show(text) {
                    await Self.undo(rule, since: started, threads: Set(ids), api: api)
                }
            } catch {
                ToastCenter.shared.show(String(localized: "\(rule.name) didn't run: \(SettingsErrorText.describe(error))"))
            }
        }
    }

    /// Undoes what the run did, entry by entry from the rule's activity log.
    private static func undo(_ rule: Rule, since: Date, threads: Set<ID>, api: APIClient) async {
        do {
            let page = try await api.ruleActivity(ruleId: rule.id, limit: 200)
            let entries = page.items.filter { a in
                a.undoable && a.undoneAt == nil && (a.createdAt ?? .distantPast) >= since && (a.threadId.map(threads.contains) ?? true)
            }
            guard !entries.isEmpty else {
                ToastCenter.shared.show(String(localized: "There's nothing to undo. See Rule Activity in Settings."))
                return
            }
            for a in entries { _ = try await api.undoRuleActivity(a.id) }
            ToastCenter.shared.show(String(localized: "Undone: \(rule.name)"))
        } catch {
            ToastCenter.shared.show(RuleWords.undoFailure(error).text)
        }
    }
}

/// The reading toolbar's Quick Steps: a button per toolbar Quick Step and a menu of all.
struct QuickStepsToolbarContent: View {
    let model: WindowModel
    @Environment(\.openWindow) private var openWindow
    private var center: QuickStepCenter { .shared }

    var body: some View {
        HStack(spacing: 0) {
            ForEach(center.toolbarSteps) { r in
                Button { center.run(r, model: model) } label: { Label(r.name, systemImage: QuickSteps.symbol(r)) }
                    .help(r.quickStep?.shortcut.map { String(localized: "\(r.name) (⌃⌘\($0))") } ?? r.name)
                    .disabled(!model.hasSelection)
            }
            Menu {
                QuickStepsMenuItems(model: model, shortcuts: false)
            } label: {
                Label("Quick Steps", systemImage: "bolt")
            }
            .menuIndicator(.hidden)
            .help("Quick Steps")
        }
        .labelStyle(.iconOnly)
    }
}

/// The Quick Steps as menu items (toolbar menu, Message ▸ Quick Steps with ⌃⌘1–9).
struct QuickStepsMenuItems: View {
    let model: WindowModel?
    var shortcuts: Bool
    @Environment(\.openWindow) private var openWindow
    private var center: QuickStepCenter { .shared }

    var body: some View {
        let steps = center.quickSteps
        if steps.isEmpty {
            Text("No Quick Steps yet")
        }
        ForEach(steps) { r in
            let button = Button { if let model { center.run(r, model: model) } } label: { Label(r.name, systemImage: QuickSteps.symbol(r)) }
                .disabled(!(model?.hasSelection ?? false))
            if shortcuts, let n = r.quickStep?.shortcut {
                button.keyboardShortcut(KeyEquivalent(Character(String(n))), modifiers: [.control, .command])
            } else {
                button
            }
        }
        Divider()
        Button("New Quick Step…") { openWindow(id: SettingsWindowID.rule, value: RuleWindowTarget(ruleId: nil, quickStep: true)) }
    }
}
