import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// The main window's content for each sign-in phase. Each mail window (or tab) opens at
/// `initial`, or where the window was when the app last quit.
struct MailWindowRoot: View {
    var initial: SidebarItem?
    @Environment(AppSession.self) private var session
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow

    var body: some View {
        Group {
            switch session.phase {
            case .ready:
                if let store = session.store {
                    MailWindow(store: store, engineOrigin: session.engineEndpoint?.url.absoluteString, initial: initial)
                        .id(ObjectIdentifier(store))
                }
            case .starting(let hub):
                VStack(spacing: 14) {
                    Image(nsImage: NSApp.applicationIconImage)
                        .resizable()
                        .frame(width: 72, height: 72)
                    ProgressView().controlSize(.small)
                    Text("Opening your mail…")
                        .font(.headline)
                    Text(URL(string: hub)?.host() ?? hub)
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .failed(let hub, let message):
                ContentUnavailableView {
                    Label("Couldn't Open Your Mail", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(message)
                    Text(URL(string: hub)?.host() ?? hub)
                } actions: {
                    Button("Try Again") { Task { await session.retry() } }
                        .keyboardShortcut(.defaultAction)
                    Button("Sign Out…") { DraftSafe.standard.removeAll(); Task { await session.signOut() } }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .signedOut:
                Color.clear
            }
        }
        .frame(minWidth: 1000, minHeight: 520)
        #if DEBUG
        .background(DevWindowSize())
        #endif
        .onAppear { ComposeRouter.shared.openWindow = openWindow }
        .onChange(of: session.phase, initial: true) { _, phase in
            if case .signedOut = phase {
                #if DEBUG
                if DevDemo.requested { return }
                #endif
                openWindow(id: WindowID.welcome)
                dismissWindow(id: WindowID.main)
            }
        }
    }
}

#if DEBUG
/// Development only: POSTERN_DEV_WINDOW=1280x800 gives the mail window that size in points, at
/// the top left of the screen, and POSTERN_DEV_APPEARANCE=light|dark the app that appearance
/// whatever the system uses (the App Store screenshots). POSTERN_DEV_ACTIVE=1 draws the windows as
/// active while the app stays in the background, so screenshots don't take over the screen.
private struct DevWindowSize: NSViewRepresentable {
    final class Sizer: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let look = ProcessInfo.processInfo.environment["POSTERN_DEV_APPEARANCE"] {
                NSApp.appearance = NSAppearance(named: look == "dark" ? .darkAqua : .aqua)
            }
            let parts = (ProcessInfo.processInfo.environment["POSTERN_DEV_WINDOW"] ?? "").split(separator: "x").compactMap { Double($0) }
            if ProcessInfo.processInfo.environment["POSTERN_DEV_ACTIVE"] != nil { Self.drawAsActive(window) }
            guard parts.count == 2, window != nil else { return }
            // After SwiftUI has placed the window.
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { [weak self] in
                guard let window = self?.window, let screen = window.screen else { return }
                let top = screen.visibleFrame.maxY
                window.setFrame(NSRect(x: screen.visibleFrame.minX, y: top - parts[1], width: parts[0], height: parts[1]), display: true)
            }
        }
    }
    func makeNSView(context: Context) -> Sizer { Sizer() }
    func updateNSView(_ view: Sizer, context: Context) {}
}

extension DevWindowSize.Sizer {
    private static var patched = false

    private static func tables(in view: NSView?) -> [NSTableView] {
        guard let view else { return [] }
        return (view as? NSTableView).map { [$0] } ?? view.subviews.flatMap { tables(in: $0) }
    }

    static func drawAsActive(_ window: NSWindow?) {
        if !patched {
            patched = true
            let yes: @convention(block) (AnyObject) -> Bool = { _ in true }
            for name in ["isKeyWindow", "isMainWindow", "hasKeyAppearance", "hasMainAppearance", "_hasKeyAppearance", "_hasMainAppearance",
                         "_hasActiveAppearance", "_hasActiveControls", "_hasActiveAppearanceIgnoringKeyFocus"] {
                if let m = class_getInstanceMethod(NSWindow.self, NSSelectorFromString(name)) { method_setImplementation(m, imp_implementationWithBlock(yes)) }
            }
            if let m = class_getInstanceMethod(NSApplication.self, #selector(getter: NSApplication.isActive)) { method_setImplementation(m, imp_implementationWithBlock(yes)) }
        }
        guard let window else { return }
        window.ignoresMouseEvents = true // no hover from wherever the pointer happens to be
        for delay in [0.5, 2.0, 4.0] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                if let list = tables(in: window.contentView).max(by: { $0.numberOfRows < $1.numberOfRows }) { window.makeFirstResponder(list) }
                NotificationCenter.default.post(name: NSApplication.didBecomeActiveNotification, object: NSApp)
                NotificationCenter.default.post(name: NSWindow.didBecomeMainNotification, object: window)
                NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: window)
            }
        }
    }
}
#endif

/// Sidebar, conversation list and reading pane, with the toolbar, sheets and notices.
struct MailWindow: View {
    let store: MailStore
    let engineOrigin: String?
    @State private var model: WindowModel
    @State private var columns = NavigationSplitViewVisibility.all
    /// A window with room for a wide list next to the reading pane.
    @State private var wideWindow = false
    @State private var keys = KeyShortcutMonitor()
    @FocusState private var searchFocused: Bool
    @SceneStorage("sidebarItem") private var savedPlace: String?
    @SceneStorage("accountFilter") private var savedAccount: String?
    @Environment(\.undoManager) private var undoManager
    @Environment(\.openWindow) private var openWindow
    @Environment(\.controlActiveState) private var activeState

    init(store: MailStore, engineOrigin: String?, initial: SidebarItem? = nil) {
        self.store = store
        self.engineOrigin = engineOrigin
        _model = State(initialValue: WindowModel(store: store, engineOrigin: engineOrigin, restore: initial))
    }

    var body: some View {
        @Bindable var model = model
        splitView
        .onGeometryChange(for: Bool.self) { $0.size.width >= 1350 } action: { wideWindow = $0 }
        .navigationSplitViewStyle(.balanced)
        .navigationTitle(model.title)
        .navigationSubtitle(model.subtitle)
        .searchable(text: $model.searchText, placement: .toolbar, prompt: Text("Search"))
        .searchSuggestions {
            if model.searchText.isEmpty {
                // Recent searches on this Mac while the field is empty.
                if !model.recentSearches.isEmpty {
                    Section("Recent Searches") {
                        ForEach(model.recentSearches, id: \.self) { r in
                            Label(r, systemImage: "clock.arrow.circlepath").searchCompletion(r)
                        }
                    }
                    Button("Clear Recent Searches") { model.clearRecentSearches() }
                }
            } else {
                ForEach(model.suggestions, id: \.self) { s in
                    Label(s.label, systemImage: s.kind == "contact" || s.kind == "from" ? "person.crop.circle" : s.kind == "operator" ? "command" : "magnifyingglass")
                        .searchCompletion(Self.replacingLastToken(model.searchText, with: s.insert))
                }
            }
        }
        .searchFocused($searchFocused)
        .onSubmit(of: .search) { model.submitSearch() }
        .onChange(of: model.searchFocused) { _, want in
            if want {
                searchFocused = true
                model.searchFocused = false
            }
        }
        .toolbarRole(.editor)
        .overlay { ToastOverlay() }
        .overlay { MailBannerOverlay() }
        .sheet(item: $model.picker) { kind in PickerSheet(model: model, kind: kind) }
        .folderDialogs(model)
        .sheet(isPresented: $model.paletteShown) { CommandPalette(model: model) }
        .sheet(isPresented: $model.helpShown) { ShortcutsHelp(model: model) }
        .sheet(isPresented: $model.subscriptionsShown) { SubscriptionsSheet(model: model) }
        .sheet(item: $model.sourceMessage) { m in SourceView(message: m, api: store.api) }
        .sheet(isPresented: Binding(get: { store.locked && !store.unlockPromptHidden }, set: { if !$0 { store.unlockPromptHidden = true } })) {
            UnlockSheet(store: store)
        }
        .confirmationDialog(confirmTitle, isPresented: Binding(get: { model.confirmation != nil }, set: { if !$0 { model.confirmation = nil } }),
                            presenting: model.confirmation) { c in
            confirmActions(c)
        } message: { c in
            Text(Self.confirmMessage(c))
        }
        .focusOnlyByTab()
        .focusedSceneValue(\.windowModel, AppLock.shared.locked && AppLock.shared.enabled ? nil : model)
        .background(WindowAccessor { window in
            keys.attach(window: window, model: model)
            if model.undoManager == nil { model.undoManager = window.undoManager }
            window.tabbingIdentifier = "postern.mail"
            if let parent = TabRequest.parent, parent !== window {
                TabRequest.parent = nil
                parent.addTabbedWindow(window, ordered: .above)
                window.makeKeyAndOrderFront(nil)
            }
        })
        .onAppear {
            if let undoManager { model.undoManager = undoManager }
            model.start()
            WindowModel.active = model
            ComposeRouter.shared.openWindow = openWindow
            if let savedAccount, !savedAccount.isEmpty { model.accountFilter = savedAccount }
            if model.sidebar == .inbox, let raw = savedPlace, let data = raw.data(using: .utf8),
               let item = try? JSONDecoder().decode(SidebarItem.self, from: data), item != .inbox {
                model.go(to: item)
            }
            // Opened for a notification, the menu bar extra or Handoff.
            if let id = SystemIntegration.shared.takePendingThread() { model.openThread(id) }
        }
        .onChange(of: undoManager) { _, u in if let u { model.undoManager = u } }
        // A send that failed and is tried again says so, once per reason.
        .onChange(of: model.store.outbox) { old, new in
            guard activeState == .key else { return }
            for o in new where o.error != old.first(where: { $0.id == o.id })?.error {
                if let why = SendRecovery.notSentYet(o) { ToastCenter.shared.show(why, stays: .seconds(8)) }
            }
        }
        // Unsent text left by a quit or a crash.
        .task(id: store.identities.isEmpty) { await ComposeModel.recoverCopies(store) }
        // The mailboxes a Focus filter can choose from.
        .onChange(of: model.store.mailboxes.map(\.email), initial: true) { _, _ in FocusMailboxes.remember(model.store.mailboxes) }
        .onChange(of: activeState) { _, s in
            if s == .key { WindowModel.active = model }
        }
        .onChange(of: model.accountFilter) { _, id in savedAccount = id }
        .onChange(of: model.sidebar) { _, item in
            if let item, let data = try? JSONEncoder().encode(item) { savedPlace = String(data: data, encoding: .utf8) }
        }
        .onDisappear {
            keys.detach()
            model.close()
        }
    }

    /// Three columns with the reading pane on the right; with it below or off, the list and the
    /// conversation share the second column.
    @ViewBuilder
    private var splitView: some View {
        if model.readingPane == "right" {
            NavigationSplitView(columnVisibility: $columns) {
                SidebarView(model: model)
            } content: {
                // A table needs more room than rows.
                ThreadListView(model: model)
                    .navigationSplitViewColumnWidth(min: model.showsColumns ? (wideWindow ? 640 : 425) : 300, ideal: model.showsColumns ? 660 : 380,
                                                    max: model.showsColumns ? 1100 : 560)
            } detail: {
                // Without a floor the list keeps its width and the reading pane is what gives way:
                // sender names and the reply buttons were cut to a few letters.
                // The reading actions belong to this column: attached to the window they were laid
                // out leftwards over the list whenever they didn't fit next to the search field.
                detail
                    .navigationSplitViewColumnWidth(min: 400, ideal: 600)
                    .toolbar(id: "mail.v4") { MailToolbar(model: model) }
            }
        } else {
            NavigationSplitView(columnVisibility: $columns) {
                SidebarView(model: model)
            } detail: {
                Group {
                    if model.readingPane == "off" { replacingPane } else { bottomPane }
                }
                .navigationSplitViewColumnWidth(min: 500, ideal: 900)
                .toolbar(id: "mail.v4") { MailToolbar(model: model) }
            }
        }
    }

    /// Reading pane below the list, as Mail's column layout has it.
    @ViewBuilder
    private var bottomPane: some View {
        if model.isLocalList {
            ThreadListView(model: model)
        } else {
            BottomSplit {
                ThreadListView(model: model)
            } bottom: {
                detail
            }
        }
    }

    /// Reading pane off: the open conversation takes the list's place. The list stays underneath,
    /// keeping its place and the keyboard.
    private var replacingPane: some View {
        let opened = !model.isLocalList && model.selection.count == 1 && !model.marking && model.detail != nil
        return ZStack {
            ThreadListView(model: model)
                .opacity(opened ? 0 : 1)
                .allowsHitTesting(!opened)
                .accessibilityHidden(opened)
            if opened {
                detail
                    .toolbar {
                        ToolbarItem(placement: .navigation) {
                            Button { model.selection = [] } label: { Label("Back", systemImage: "chevron.backward") }
                                .help("Back to the List (Esc)")
                        }
                    }
            }
        }
    }

    /// "invoice fr" + "from:fred@x.test " → "invoice from:fred@x.test ".
    static func replacingLastToken(_ text: String, with insert: String) -> String {
        guard let r = text.range(of: #"\S*$"#, options: .regularExpression) else { return insert }
        return text.replacingCharacters(in: r, with: insert)
    }

    @ViewBuilder
    private var detail: some View {
        if let d = model.detail {
            ConversationView(detail: d, model: model)
                .id(d.threadId)
        } else if model.selection.count > 1 {
            MultiSelectionView(model: model)
        } else {
            VStack(spacing: 10) {
                Image(systemName: "envelope.open")
                    .font(.system(size: 44, weight: .thin))
                    .foregroundStyle(.tertiary)
                Text("No Conversation Selected")
                    .font(.title3.weight(.medium))
                    .foregroundStyle(.secondary)
                if !model.list.threads.isEmpty {
                    Text("Press J or K to move through the list, or ⌘K for every command.")
                        .font(.callout)
                        .faintText()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color(nsColor: .textBackgroundColor))
        }
    }

    private var confirmTitle: String { model.confirmation.map(Self.confirmTitle) ?? "" }

    static func confirmTitle(_ c: PendingConfirmation) -> String {
        switch c {
        case .deleteForever(let ids): ids.count == 1 ? String(localized: "Delete this conversation forever?") : String(localized: "Delete \(ids.count) conversations forever?")
        case .unsubscribe: String(localized: "Unsubscribe from this mailing list?")
        case .block(let email): String(localized: "Block \(email)?")
        case .reportPhishing: String(localized: "Report this message as phishing?")
        case .empty(let view, let count):
            switch (view == "trash", count) {
            case (true, 1?): String(localized: "Permanently delete the conversation in Trash?")
            case (true, let n?): String(localized: "Permanently delete all \(n) conversations in Trash?")
            case (true, nil): String(localized: "Permanently delete everything in Trash?")
            case (false, 1?): String(localized: "Permanently delete the conversation in Junk?")
            case (false, let n?): String(localized: "Permanently delete all \(n) conversations in Junk?")
            case (false, nil): String(localized: "Permanently delete everything in Junk?")
            }
        case .cleanUp(_, let n): n == 1 ? String(localized: "Move 1 message to Trash?") : String(localized: "Move \(n) messages to Trash?")
        }
    }

    static func confirmMessage(_ c: PendingConfirmation) -> String {
        switch c {
        case .deleteForever, .empty: String(localized: "This can't be undone.")
        case .unsubscribe(_, let m): String(localized: "Postern asks \(m.from.email) to stop sending to you.")
        case .block: String(localized: "Their mail goes straight to Junk from now on. You can unblock them in Settings.")
        case .reportPhishing(_, let reported):
            reported ? String(localized: "It moves to Junk and is reported.") : String(localized: "It moves to Junk.")
        case .cleanUp(_, let n): n == 1 ? String(localized: "Its text is quoted in a later message.") : String(localized: "Their text is quoted in later messages.")
        }
    }

    @ViewBuilder
    private func confirmActions(_ c: PendingConfirmation) -> some View { Self.confirmActions(c, model: model) }

    @ViewBuilder
    static func confirmActions(_ c: PendingConfirmation, model: WindowModel) -> some View {
        switch c {
        case .deleteForever(let ids):
            Button("Delete Forever", role: .destructive) { model.deleteForever(ids) }
        case .unsubscribe(let t, _):
            // Archiving only for mail in the Inbox: in Trash or the archive it stays where it is.
            if t.inInbox {
                Button("Unsubscribe and Archive") { model.unsubscribe(t, archive: true) }
                Button("Unsubscribe Only") { model.unsubscribe(t, archive: false) }
            } else {
                Button("Unsubscribe") { model.unsubscribe(t, archive: false) }
            }
        case .block(let email):
            Button("Block", role: .destructive) { model.block(email) }
        case .reportPhishing(let ids, _):
            Button("Report Phishing", role: .destructive) { model.reportPhishing(ids) }
        case .empty(let view, _):
            Button(view == "trash" ? "Empty Trash" : "Empty Junk", role: .destructive) { model.empty(view) }
        case .cleanUp(let id, _):
            Button("Move to Trash", role: .destructive) { model.cleanUp(id) }
        }
        Button("Cancel", role: .cancel) {}
    }
}

/// The list above and the conversation below, with a divider to drag. Where it was is kept on
/// this Mac.
private struct BottomSplit<Top: View, Bottom: View>: View {
    @ViewBuilder let top: Top
    @ViewBuilder let bottom: Bottom
    @AppStorage("readingPaneShare") private var share = 0.45

    var body: some View {
        GeometryReader { geo in
            let height = geo.size.height
            let listHeight = min(max(height * share, 140), max(140, height - 200))
            VStack(spacing: 0) {
                top.frame(height: listHeight)
                Rectangle()
                    .fill(Color(nsColor: .separatorColor))
                    .frame(height: 1)
                    .overlay {
                        Color.clear
                            .frame(height: 9)
                            .contentShape(Rectangle())
                            .pointerStyle(.rowResize)
                            .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .named("readingSplit"))
                                .onChanged { share = min(0.85, max(0.15, $0.location.y / height)) })
                    }
                    .zIndex(1)
                    .accessibilityElement()
                    .accessibilityLabel("Reading pane size")
                    .accessibilityValue(share.formatted(.percent.precision(.fractionLength(0))))
                    .accessibilityAdjustableAction { share = min(0.85, max(0.15, share + ($0 == .increment ? 0.05 : -0.05))) }
                bottom.frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .coordinateSpace(name: "readingSplit")
        }
    }
}

/// Several conversations selected: what they are and what can be done to all of them.
private struct MultiSelectionView: View {
    let model: WindowModel

    var body: some View {
        let n = model.selection.count
        VStack(spacing: 16) {
            ZStack {
                ForEach(0..<3, id: \.self) { i in
                    RoundedRectangle(cornerRadius: 8)
                        .fill(Color(nsColor: .controlBackgroundColor))
                        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(.separator))
                        .frame(width: 120, height: 84)
                        .rotationEffect(.degrees(Double(i - 1) * 6))
                        .shadow(color: .black.opacity(0.06), radius: 3, y: 1)
                }
                Image(systemName: "envelope.fill").font(.largeTitle).foregroundStyle(Color.accentColor)
            }
            .padding(.bottom, 6)
            Text("\(n) Conversations Selected").font(.title2.weight(.semibold))
            HStack(spacing: 8) {
                if model.canArchive { Button { model.archive() } label: { Label("Archive", systemImage: "archivebox") } }
                Button { model.trash() } label: { Label("Trash", systemImage: "trash") }
                Button { model.toggleRead() } label: {
                    Label(model.selectionHasUnread ? "Mark as Read" : "Mark as Unread", systemImage: model.selectionHasUnread ? "envelope.open" : "envelope.badge")
                }
                Button { model.picker = .move(model.selection) } label: { Label("Move…", systemImage: "folder") }
                Menu {
                    ThreadActionsMenu(model: model, ids: model.selection)
                } label: {
                    Label("More", systemImage: "ellipsis.circle")
                }
                .fixedSize()
            }
            .controlSize(.large)
            Button("Deselect All") { model.selection = [] }
                .buttonStyle(.link)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(nsColor: .textBackgroundColor))
    }
}

/// The message's original text (headers and MIME), with Copy and Save as .eml.
struct SourceView: View {
    let message: Message
    let api: APIClient
    @Environment(\.dismiss) private var dismiss
    @State private var data: Data?
    @State private var error: String?

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Message Source").font(.headline)
                    Text(message.subject).font(.callout).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
                Button("Copy") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(text, forType: .string)
                }
                .disabled(data == nil)
                Button("Save as .eml…") { save() }.disabled(data == nil)
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding(14)
            Divider()
            if let error {
                ContentUnavailableView("Couldn't Load the Source", systemImage: "exclamationmark.triangle", description: Text(error))
            } else if data == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView([.vertical, .horizontal]) {
                    Text(text)
                        .font(.system(size: 11.5, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(14)
                }
            }
        }
        .frame(width: 820, height: 600)
        .task {
            do { data = try await api.rawMessage(message.id) } catch { self.error = error.localizedDescription }
        }
    }

    private var text: String {
        guard let data else { return "" }
        let limited = data.prefix(2_000_000)
        return String(data: limited, encoding: .utf8) ?? String(decoding: limited, as: UTF8.self)
    }

    private func save() {
        guard let data else { return }
        let panel = NSSavePanel()
        panel.allowedContentTypes = [UTType(filenameExtension: "eml") ?? .data]
        let base = AttachmentFiles.safeName(message.subject.isEmpty ? "message" : String(message.subject.prefix(60)))
        panel.nameFieldStringValue = base + ".eml"
        if panel.runModal() == .OK, let url = panel.url {
            do { try data.write(to: url) } catch { ToastCenter.shared.show(String(localized: "Couldn't save: \(error.localizedDescription)")) }
        }
    }
}

/// The window's toolbar; every item can be moved or removed (View ▸ Customize Toolbar…).
/// It sits on the reading column (New Message is the list column's, as in Apple Mail).
/// The default set is Apple Mail's: Archive, Trash, Junk | Reply, Reply All,
/// Forward | Star | More. Move, Tag, Snooze, Read, Pin, Mute, Get Mail and the palette are in
/// the customise palette, the More menu and the Message menu. (The toolbar id carries a version
/// so a new default set replaces a saved one from an older build.)
struct MailToolbar: CustomizableToolbarContent {
    let model: WindowModel

    var body: some CustomizableToolbarContent {
        ToolbarItem(id: "checkMail", placement: .primaryAction) {
            Button { Task { await model.refresh() } } label: { Label("Get Mail", systemImage: "arrow.clockwise") }
                .help("Check for New Mail (⇧⌘N)")
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "file", placement: .primaryAction) {
            HStack(spacing: 0) {
                Button { model.archive() } label: { Label("Archive", systemImage: "archivebox") }
                    .help("Archive (E)")
                    .disabled(!model.canArchive)
                Button { model.trash() } label: { Label("Trash", systemImage: "trash") }
                    .help("Move to Trash (⌘⌫)")
                    .disabled(!model.canTrash)
                Button { model.spam() } label: { Label("Junk", systemImage: "xmark.bin") }
                    .help("Move to Junk (⇧⌘J)")
                    .disabled(!model.hasSelection)
            }
            .labelStyle(.iconOnly)
        }

        if #available(macOS 26.0, *) { ToolbarSpacer(.fixed, placement: .primaryAction) }

        ToolbarItem(id: "reply", placement: .primaryAction) {
            HStack(spacing: 0) {
                Button { model.reply(.reply) } label: { Label("Reply", systemImage: "arrowshape.turn.up.left") }
                    .help("Reply (⌘R)")
                Button { model.reply(.replyAll) } label: { Label("Reply All", systemImage: "arrowshape.turn.up.left.2") }
                    .help("Reply All (⇧⌘R)")
                Button { model.reply(.forward) } label: { Label("Forward", systemImage: "arrowshape.turn.up.right") }
                    .help("Forward (⇧⌘F)")
            }
            .labelStyle(.iconOnly)
            .disabled(model.detail == nil)
        }

        if #available(macOS 26.0, *) { ToolbarSpacer(.fixed, placement: .primaryAction) }

        ToolbarItem(id: "move", placement: .primaryAction) {
            Menu {
                let recent = FolderModel.recentTargets(FolderModel.readRecents(), in: model.store.folders)
                if !recent.isEmpty {
                    Section("Recent") {
                        ForEach(recent) { f in
                            let title: String = model.store.mailboxes.count > 1 ? "\(f.shownPath) – \(model.store.mailbox(f.mailboxId)?.title ?? "")" : f.shownPath
                            Button(title) {
                                model.move(model.selection, to: f)
                            }
                        }
                    }
                }
                // Every mailbox: moving to another one copies the mail there (the Hub does it).
                ForEach(model.store.mailboxes) { mb in
                    Section(model.store.mailboxes.count > 1 ? mb.title : "") {
                        ForEach(model.store.folderTree(mailbox: mb.id).map(\.folder).filter(FolderModel.isMoveTarget)) { f in
                            Button(f.shownPath) { model.move(model.selection, to: f) }
                        }
                    }
                }
                Divider()
                Button("New Folder…") {
                    let home = model.selectedThreads.first?.mailboxIds.first ?? model.store.mailboxes.first?.id
                    if let home { model.folderDialog = .create(mailboxId: home, parentId: nil, moving: model.selection) }
                }
                Button("Other Folder…") { model.picker = .move(model.selection) }
            } label: {
                Label("Move", systemImage: "folder")
            } primaryAction: {
                model.picker = .move(model.selection)
            }
            .help("Move to a Folder (V)")
            .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "tag", placement: .primaryAction) {
            Menu {
                ForEach(model.store.tags) { tag in
                    let has = model.selectedThreads.allSatisfy { $0.tagIds.contains(tag.id) } && !model.selectedThreads.isEmpty
                    Button { model.setTag(model.selection, tag: tag, add: !has) } label: {
                        if has { Label(tag.name, systemImage: "checkmark") } else { Text(tag.name) }
                    }
                }
                Divider()
                Button("New Tag…") { model.picker = .tag(model.selection) }
            } label: {
                Label("Tag", systemImage: "tag")
            }
            .help("Tag (L)")
            .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "snooze", placement: .primaryAction) {
            Menu {
                ForEach(TimePresets.snooze(times: model.store.settings.snoozeTimes), id: \.label) { p in
                    Button { model.snooze(model.selection, until: p.date) } label: {
                        Text("\(p.label) – \(p.date.formatted(.dateTime.weekday(.abbreviated).hour().minute()))")
                    }
                }
                Divider()
                Button("Pick Date & Time…") { model.picker = .snooze(model.selection) }
            } label: {
                Label("Snooze", systemImage: "clock")
            } primaryAction: {
                model.picker = .snooze(model.selection)
            }
            .help("Snooze (H)")
            .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "read", placement: .primaryAction) {
            Button { model.toggleRead() } label: {
                Label(model.selectionHasUnread ? "Mark as Read" : "Mark as Unread",
                      systemImage: model.selectionHasUnread ? "envelope.open" : "envelope.badge")
            }
            .help(model.selectionHasUnread ? "Mark as Read (⇧⌘U)" : "Mark as Unread (⇧⌘U)")
            .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "quickSteps", placement: .primaryAction) {
            QuickStepsToolbarContent(model: model)
        }

        ToolbarItem(id: "star", placement: .primaryAction) {
            Button { model.toggleFlag() } label: {
                Label(model.selectionAllFlagged ? "Unstar" : "Star", systemImage: model.selectionAllFlagged ? "star.fill" : "star")
            }
            .help("Star (S)")
            .disabled(!model.hasSelection)
        }

        ToolbarItem(id: "more", placement: .primaryAction) {
            Menu {
                ThreadActionsMenu(model: model, ids: model.selection)
            } label: {
                Label("More", systemImage: "ellipsis.circle")
            }
            .menuIndicator(.hidden)
            .help("More Actions")
            .disabled(!model.hasSelection)
        }

        ToolbarItem(id: "pin", placement: .primaryAction) {
            Button { model.togglePin() } label: { Label("Pin", systemImage: "pin") }
                .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "mute", placement: .primaryAction) {
            Button { model.toggleMute() } label: { Label("Mute", systemImage: "bell.slash") }
                .disabled(!model.hasSelection)
        }
        .defaultCustomization(.hidden)

        ToolbarItem(id: "palette", placement: .primaryAction) {
            Button { model.paletteShown = true } label: { Label("Commands", systemImage: "command") }
                .help("Command Palette (⌘K)")
        }
        .defaultCustomization(.hidden)
    }
}

extension FocusedValues {
    @Entry var windowModel: WindowModel?
}

/// Hands the hosting NSWindow to SwiftUI code once it is in a window.
struct WindowAccessor: NSViewRepresentable {
    let onWindow: @MainActor (NSWindow) -> Void

    func makeNSView(context: Context) -> NSView {
        let v = AccessorView()
        v.onWindow = onWindow
        return v
    }

    func updateNSView(_ nsView: NSView, context: Context) {}

    private final class AccessorView: NSView {
        var onWindow: (@MainActor (NSWindow) -> Void)?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let window { onWindow?(window) }
        }
    }
}

extension WindowModel {
    /// Opens a place in a new tab of this window.
    func openInNewTab(_ item: SidebarItem) {
        NSApp.keyWindow.map { TabRequest.parent = $0 }
        ComposeRouter.shared.openWindow?(id: WindowID.main, value: item)
    }
}

/// The window a new tab joins (set just before opening it).
@MainActor
enum TabRequest {
    static weak var parent: NSWindow?
}
