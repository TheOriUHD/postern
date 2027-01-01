import PosternKit
import SwiftUI

/// Mailboxes, the list and the conversation: three columns on iPad and the open Duo, one
/// after the other on a phone.
struct MailRoot: View {
    @Binding var pendingMailto: MailtoLink?
    @State private var model: MailModel?
    @Environment(Toasts.self) private var toasts
    private let store: MailStore
    private let engineOrigin: String?

    init(store: MailStore, engineOrigin: String?, pendingMailto: Binding<MailtoLink?>) {
        self.store = store
        self.engineOrigin = engineOrigin
        _pendingMailto = pendingMailto
    }

    var body: some View {
        Group {
            if let model {
                MailColumns(model: model)
                    // A mailto: link in a message (or anywhere in the app) writes the mail here,
                    // not in the phone's default mail app.
                    .environment(\.openURL, OpenURLAction { url in
                        guard url.scheme?.lowercased() == "mailto", let link = MailtoLink.parse(url.absoluteString) else { return .systemAction }
                        model.present(ComposeRequest(kind: .mailto(link)))
                        return .handled
                    })
            } else {
                Color.clear
            }
        }
        .onAppear {
            guard model == nil else { return }
            let m = MailModel(store: store, engineOrigin: engineOrigin, toasts: toasts)
            m.start()
            model = m
            QuickStepCenter.shared.attach(store.api)
            takeMailto()
            // The first message opened doesn't wait for its web process.
            MailWebViews.prepare()
        }
        .onChange(of: pendingMailto) { takeMailto() }
        .tint(Color(hex: store.settings.accent))
        .focusedSceneValue(\.mailModel, model)
        .onChange(of: [store.settings.theme, store.settings.timeFormat], initial: true) { Appearance.apply(store.settings) }
    }

    private func takeMailto() {
        guard let link = pendingMailto, let model else { return }
        pendingMailto = nil
        model.present(ComposeRequest(kind: .mailto(link)))
    }
}

private struct MailColumns: View {
    @Bindable var model: MailModel
    // A phone starts in the Inbox, with Mailboxes one step back.
    @State private var compactColumn = NavigationSplitViewColumn.content
    // Not .automatic: the sidebar button then needs two taps the first time.
    @State private var columns = NavigationSplitViewVisibility.doubleColumn
    // Read outside the split view: its narrow columns report "compact" themselves.
    @Environment(\.horizontalSizeClass) private var width
    @Environment(AppSession.self) private var session
    @Environment(\.undoManager) private var undoManager
    @State private var relaying = false
    @State private var upright = false
    /// Upright on iPad there is no room for Mailboxes beside the list: they take the list's
    /// column instead of lying over it (the sidebar button swaps the two).
    @State private var placesInList = false

    /// Too little room beside Mailboxes for a table and a message next to each other.
    @State private var tight = false

    /// The column layout: Mailboxes, and one wide column that the list and the message share.
    private var stacked: ReadingPlace? {
        guard width == .regular, model.showsColumns else { return nil }
        // Drafts, Scheduled and Attachments have no message to show.
        switch model.shown {
        case .drafts, .scheduled, .attachments: return .instead
        default: break
        }
        return switch model.store.settings.readingPane {
        case "bottom": .below
        case "off": .instead
        default: tight ? .instead : .beside
        }
    }

    var body: some View {
        adaptiveSplit
        // Columns sit side by side and push each other aside; never one lying over another
        // (the automatic style lays Mailboxes over the list when the iPad is upright).
        .navigationSplitViewStyle(.balanced)
        .onChange(of: columns) {
            guard stacked == nil, upright, width == .regular, columns == .all else { return }
            columns = .doubleColumn
            placesInList.toggle()
        }
        .onChange(of: upright) { if !upright { placesInList = false } }
        // Upright, the list lies over the conversation and iOS starts with it off screen,
        // which leaves "Pick one from the list" with no list in sight. So it slides in when
        // nothing is open, and out again once something is picked.
        .onChange(of: model.openThread) {
            // (With the list in the same column there is nothing to slide away.)
            if stacked == nil, upright, width == .regular, model.openThread != nil { columns = .detailOnly }
        }
        .onGeometryChange(for: Bool.self) { $0.size.height > $0.size.width } action: { tall in
            let turnedBack = upright && !tall
            upright = tall
            if turnedBack, width == .regular { columns = .doubleColumn }
            guard stacked == nil, tall, width == .regular, model.openThread == nil else { return }
            Task {
                try? await Task.sleep(for: .milliseconds(300))
                columns = .detailOnly
                try? await Task.sleep(for: .milliseconds(50))
                columns = .doubleColumn
            }
        }
        // On the open Duo, Mailboxes gets out of the way once a place is picked.
        .onChange(of: model.picks) {
            if columns == .all { columns = .doubleColumn }
            placesInList = false
        }
        // Unfolding needs two repairs. iOS can come back with the list column hidden. And
        // folded, search and the actions on a conversation live in a side toolbar that
        // never hands them back: they return once their column has been without them for
        // a moment.
        .onChange(of: width) {
            guard width == .regular else { return }
            Task {
                try? await Task.sleep(for: .milliseconds(500))
                if columns == .detailOnly { columns = .doubleColumn }
                relaying = true
                try? await Task.sleep(for: .milliseconds(100))
                relaying = false
            }
        }
        #if DEBUG
        .task { await DevShots.show(model, column: $compactColumn, columns: $columns, wide: width == .regular) }
        #endif
        .modifier(SessionBridges(model: model) { compactColumn = .detail })
        .modifier(LinkHandling(model: model) { compactColumn = .detail })
        // A hardware keyboard: the menu bar and ⌘ overlay act on this window; j, k, e … as on the web.
        .focusedSceneValue(\.mailModel, model)
        .background { SingleKeyButtons(model: model) }
        .onChange(of: undoManager, initial: true) { model.undoManager = undoManager }
        .sheet(isPresented: $model.showingPalette) {
            CommandPalette(model: model)
                .presentationDetents([.large])
        }
        .sheet(isPresented: $model.showingShortcuts) {
            ShortcutsHelp(model: model)
        }
        .sheet(item: $model.composing, onDismiss: model.composeClosed) { request in
            ComposeSheet(mail: model, request: request, owner: session.draftOwner(model.store))
                .modifier(ToastOverlay())
        }
        .sheet(item: $model.personCard) { p in
            SenderCard(model: model, person: p.address, message: p.message)
                .presentationDetents([.medium, .large])
                .presentationDragIndicator(.visible)
                .modifier(ToastOverlay())
        }
        .sheet(item: $model.picker) { picker in
            PickerSheet(model: model, picker: picker)
                .modifier(ToastOverlay())
        }
        .folderDialogs(model)
        .sheet(isPresented: $model.showingSettings) {
            SettingsView(model: model)
        }
        .sheet(isPresented: $model.showingSubscriptions) {
            SubscriptionsView(model: model)
                .modifier(ToastOverlay())
        }
        .confirmationDialog("Delete forever?", isPresented: Binding(get: { model.confirmDelete != nil }, set: { if !$0 { model.confirmDelete = nil } }), titleVisibility: .visible) {
            Button("Delete Forever", role: .destructive) {
                if let ids = model.confirmDelete { model.deleteForever(ids) }
            }
        } message: {
            Text("This can’t be undone.")
        }
        .alert("Report Phishing", isPresented: Binding(get: { model.confirmPhishing != nil }, set: { if !$0 { model.confirmPhishing = nil } }), presenting: model.confirmPhishing) { report in
            Button("Report", role: .destructive) { model.reportPhishing(report.ids) }
            Button("Cancel", role: .cancel) {}
        } message: { report in
            Text(report.message)
        }
        .confirmationDialog(model.confirmEmpty == "spam" ? "Empty Spam?" : "Empty Trash?",
                            isPresented: Binding(get: { model.confirmEmpty != nil }, set: { if !$0 { model.confirmEmpty = nil } }),
                            titleVisibility: .visible, presenting: model.confirmEmpty) { v in
            Button(v == "spam" ? "Empty Spam" : "Empty Trash", role: .destructive) { model.empty(v) }
        } message: { v in
            Text(emptyMessage(v))
        }
    }

    @ViewBuilder
    private var adaptiveSplit: some View {
        if let stacked {
            NavigationSplitView(columnVisibility: $columns, preferredCompactColumn: $compactColumn) {
                MailboxesView(model: model, wide: true).modifier(SwipeAway { columns = .detailOnly })
            } detail: {
                NavigationStack {
                    ReadingSplit(place: stacked) { listColumn } message: { conversation }
                        .onGeometryChange(for: Bool.self) { $0.size.width < ReadingSplitSize.besideMin } action: { tight = $0 }
                        .navigationDestination(isPresented: Binding(get: { stacked == .instead && model.openThread != nil },
                                                                    set: { if !$0, stacked == .instead { model.selectedRow = nil; model.openThread = nil } })) {
                            conversation
                        }
                }
            }
        } else {
            NavigationSplitView(columnVisibility: $columns, preferredCompactColumn: $compactColumn) {
                MailboxesView(model: model, wide: width == .regular).modifier(SwipeAway(enabled: width == .regular) { columns = .doubleColumn })
            } content: {
                listColumn
            } detail: {
                conversation
            }
        }
    }

    /// The middle column: the list of the place picked.
    private var listColumn: some View {
        Group {
            if placesInList && stacked == nil {
                MailboxesView(model: model, wide: true)
            } else {
            switch model.shown {
            case .drafts: DraftsView(model: model)
            case .scheduled: ScheduledView(model: model)
            case .attachments: AttachmentsView(model: model) { compactColumn = .detail }
            default:
                if relaying {
                    Color.clear.navigationTitle(model.title)
                } else {
                    ThreadListView(model: model, wide: width == .regular, place: stacked)
                }
            }
            }
        }
        // As a side column the title stays small; left to itself it flips to large
        // after selecting.
        .navigationBarTitleDisplayMode(width == .regular ? .inline : .automatic)
    }

    @ViewBuilder
    private var conversation: some View {
        if relaying {
            Color.clear
        } else if let detail = model.detail {
            ConversationView(model: model, detail: detail)
                .id(detail.threadId)
        } else {
            ContentUnavailableView("No conversation open", systemImage: "envelope.open", description: Text("Pick one from the list."))
        }
    }

    /// "Permanently delete all 12 conversations in Trash? This can’t be undone."
    private func emptyMessage(_ v: String) -> String {
        let spam = v == "spam"
        let list = model.list
        let counted = model.store.counts.views[v]?.total ?? 0
        let n = counted > 0 ? counted : list.hasMore ? nil : model.conversations(Set(list.threads.map(\.rowKey))).count
        switch n {
        case 1?:
            return spam ? String(localized: "Permanently delete the conversation in Spam? This can’t be undone.")
                : String(localized: "Permanently delete the conversation in Trash? This can’t be undone.")
        case let n? where n > 1:
            return spam ? String(localized: "Permanently delete all \(n) conversations in Spam? This can’t be undone.")
                : String(localized: "Permanently delete all \(n) conversations in Trash? This can’t be undone.")
        default:
            return spam ? String(localized: "Permanently delete everything in Spam? This can’t be undone.")
                : String(localized: "Permanently delete everything in Trash? This can’t be undone.")
        }
    }
}

/// Mailboxes swiped to the left makes room, as in every app with a sidebar. (From the left edge it
/// comes back: iOS does that.)
private struct SwipeAway: ViewModifier {
    var enabled = true
    let hide: () -> Void

    func body(content: Content) -> some View {
        content.simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { value in
            let t = value.translation, far = value.predictedEndTranslation.width
            if t.width < -40, far < -120, abs(t.height) < abs(t.width) / 2 { withAnimation { hide() } }
        }, isEnabled: enabled)
    }
}
