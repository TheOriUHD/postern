import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// The list as a table with a header, like Mail's "Use Column Layout": one line per conversation,
/// columns that sort, move, resize and can be switched off from the header's menu. An
/// NSTableView, so 40,000 rows scroll as smoothly as any Mac table.
struct ColumnTable: NSViewRepresentable {
    enum Row: Equatable {
        /// "Pinned", "Today"…
        case header(String)
        case thread(ThreadSummary)

        var key: String {
            switch self {
            case .header(let t): "header:" + t
            case .thread(let t): t.rowKey
            }
        }
    }

    let model: WindowModel
    /// Another list (another place or order) starts at the top.
    let listId: ObjectIdentifier
    let rows: [Row]
    /// The setting's columns, and those this width shows.
    let columns: [ListColumn]
    let shown: [ListColumn]
    let selection: Set<ID>
    let cursor: ID?
    let sort: ListSort
    let order: ListOrder
    let sortable: Bool
    /// Sent and Drafts name the recipients.
    let recipients: Bool
    let highlight: String?
    let tags: [PosternKit.Tag]
    let mailboxes: [Mailbox]
    let listPower: Bool

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSScrollView {
        let c = context.coordinator
        let table = ColumnTableView()
        table.coordinator = c
        table.style = .inset
        table.rowSizeStyle = .custom
        table.rowHeight = 24
        table.intercellSpacing = NSSize(width: 8, height: 2)
        table.usesAlternatingRowBackgroundColors = true
        table.allowsMultipleSelection = true
        table.allowsEmptySelection = true
        table.allowsColumnReordering = true
        table.allowsColumnResizing = true
        table.allowsTypeSelect = false
        table.columnAutoresizingStyle = .noColumnAutoresizing
        table.floatsGroupRows = false
        table.setDraggingSourceOperationMask([.copy, .move], forLocal: true)
        table.setDraggingSourceOperationMask(.copy, forLocal: false)
        table.setAccessibilityIdentifier("threadList")
        table.setAccessibilityLabel(String(localized: "Conversations"))
        table.dataSource = c
        table.delegate = c
        table.target = c
        table.doubleAction = #selector(Coordinator.doubleClicked)

        let header = NSTableHeaderView()
        let menu = NSMenu()
        menu.delegate = c
        header.menu = menu
        table.headerView = header

        let scroll = NSScrollView()
        scroll.documentView = table
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.autohidesScrollers = true
        scroll.contentView.postsBoundsChangedNotifications = true
        scroll.contentView.postsFrameChangedNotifications = true
        c.table = table
        c.observe(scroll)
        c.apply(self)
        return scroll
    }

    func updateNSView(_ view: NSScrollView, context: Context) {
        context.coordinator.apply(self, animated: !context.transaction.disablesAnimations)
    }

    static func dismantleNSView(_ view: NSScrollView, coordinator: Coordinator) {
        NotificationCenter.default.removeObserver(coordinator)
    }

    // MARK: Coordinator

    @MainActor
    final class Coordinator: NSObject, NSTableViewDataSource, NSTableViewDelegate, NSMenuDelegate {
        private var view: ColumnTable
        weak var table: ColumnTableView?
        private var rows: [Row] = []
        /// Set while the table is changed from here: not the user's doing.
        private var applying = false
        private var hover: NSView?
        private(set) var hoveredRow = -1

        static let dot = NSUserInterfaceItemIdentifier("dot")
        private static let widthsKey = "listColumnWidths"
        private static let subjectMin: CGFloat = 120
        /// What Subject keeps before the other columns are narrowed.
        private static let subjectWish: CGFloat = 190

        init(_ view: ColumnTable) { self.view = view }

        private var model: WindowModel { view.model }

        func observe(_ scroll: NSScrollView) {
            let n = NotificationCenter.default
            n.addObserver(self, selector: #selector(scrolled), name: NSView.boundsDidChangeNotification, object: scroll.contentView)
            n.addObserver(self, selector: #selector(resized), name: NSView.frameDidChangeNotification, object: scroll.contentView)
            guard let table else { return }
            n.addObserver(self, selector: #selector(columnResized(_:)), name: NSTableView.columnDidResizeNotification, object: table)
            n.addObserver(self, selector: #selector(columnMoved), name: NSTableView.columnDidMoveNotification, object: table)
        }

        // MARK: Updating

        func apply(_ next: ColumnTable, animated: Bool = true) {
            guard let table else { return }
            let old = view
            view = next
            applying = true
            defer { applying = false }

            let columnsChanged = table.tableColumns.isEmpty || old.shown != next.shown || old.recipients != next.recipients || old.sortable != next.sortable
            if columnsChanged { setUpColumns(table) }
            let descriptors = next.sortable ? [NSSortDescriptor(key: next.sort.rawValue, ascending: next.order == .asc)] : []
            if table.sortDescriptors.first?.key != descriptors.first?.key || table.sortDescriptors.first?.ascending != descriptors.first?.ascending {
                table.sortDescriptors = descriptors
            }
            let restyle = columnsChanged || old.tags != next.tags || old.mailboxes != next.mailboxes || old.highlight != next.highlight || old.listPower != next.listPower
            if old.listId != next.listId {
                hideHover()
                rows = next.rows
                table.reloadData()
                table.scroll(NSPoint(x: 0, y: -(table.headerView?.frame.height ?? 0)))
                if let scroll = table.enclosingScrollView { scroll.reflectScrolledClipView(scroll.contentView) }
            } else {
                update(table, to: next.rows, restyle: restyle, animated: animated)
            }
            syncSelection(table, moved: old.selection != next.selection || old.cursor != next.cursor)
            if old.cursor != next.cursor { refreshRowViews(table) }
            if columnsChanged { fitSubject() }
        }

        /// Small changes slide rows in and out, as the list does; large ones are just drawn.
        private func update(_ table: NSTableView, to next: [Row], restyle: Bool, animated: Bool) {
            let old = rows
            if old == next {
                if restyle { table.reloadData() }
                return
            }
            hideHover()
            let oldKeys = old.map(\.key), newKeys = next.map(\.key)
            rows = next
            if oldKeys != newKeys {
                // Only the part between the common start and end is compared.
                var start = 0
                while start < oldKeys.count, start < newKeys.count, oldKeys[start] == newKeys[start] { start += 1 }
                var end = 0
                while end < oldKeys.count - start, end < newKeys.count - start, oldKeys[oldKeys.count - 1 - end] == newKeys[newKeys.count - 1 - end] { end += 1 }
                let a = oldKeys[start..<(oldKeys.count - end)], b = newKeys[start..<(newKeys.count - end)]
                guard a.count <= 200, b.count <= 200 else {
                    table.reloadData()
                    return
                }
                let diff = Array(b).difference(from: Array(a))
                var removed = IndexSet(), inserted = IndexSet()
                for change in diff {
                    switch change {
                    case .remove(let i, _, _): removed.insert(start + i)
                    case .insert(let i, _, _): inserted.insert(start + i)
                    }
                }
                let animate = animated && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
                table.beginUpdates()
                table.removeRows(at: removed, withAnimation: animate ? [.effectFade, .slideLeft] : [])
                table.insertRows(at: inserted, withAnimation: animate ? .effectFade : [])
                table.endUpdates()
            }
            // What stayed may have changed (read, flag, colour, risk).
            let before = Dictionary(old.map { ($0.key, $0) }, uniquingKeysWith: { a, _ in a })
            var changed = IndexSet()
            for (i, row) in next.enumerated() where restyle || before[row.key] != row { changed.insert(i) }
            table.reloadData(forRowIndexes: changed, columnIndexes: IndexSet(integersIn: 0..<table.numberOfColumns))
            refreshRowViews(table)
        }

        private func syncSelection(_ table: NSTableView, moved: Bool) {
            var want = IndexSet()
            if !view.selection.isEmpty {
                for (i, row) in rows.enumerated() {
                    if case .thread(let t) = row, view.selection.contains(t.rowKey) { want.insert(i) }
                }
            }
            if table.selectedRowIndexes != want {
                table.selectRowIndexes(want, byExtendingSelection: false)
                // J / K and the menu move the selection: keep it in sight.
                if want.count == 1, let i = want.first { table.scrollRowToVisible(i) }
            }
            if moved, let cursor = view.cursor, let i = rows.firstIndex(where: { $0.key == cursor }) { table.scrollRowToVisible(i) }
        }

        private func refreshRowViews(_ table: NSTableView) {
            table.enumerateAvailableRowViews { row, i in
                if let r = row as? ColumnRowView, rows.indices.contains(i) { style(r, at: i) }
            }
        }

        // MARK: Columns

        private var storedWidths: [String: Double] {
            get { UserDefaults.standard.dictionary(forKey: Self.widthsKey) as? [String: Double] ?? [:] }
            set { UserDefaults.standard.set(newValue, forKey: Self.widthsKey) }
        }

        private static func width(_ c: ListColumn) -> (standard: CGFloat, min: CGFloat, max: CGFloat) {
            switch c {
            case .flag, .attachment: (16, 16, 16)
            case .from: (160, 100, 400)
            case .subject: (260, subjectMin, 4000)
            case .tags: (90, 58, 300)
            case .date: (120, 108, 220)
            case .mailbox: (150, 90, 260)
            case .size: (64, 48, 120)
            }
        }

        private static func header(_ symbol: String, _ title: String, size: CGFloat) -> NSAttributedString {
            guard let image = NSImage(systemSymbolName: symbol, accessibilityDescription: title) else { return NSAttributedString() }
            let attachment = NSTextAttachment()
            attachment.image = image.withSymbolConfiguration(.init(pointSize: size, weight: .medium))
            let text = NSMutableAttributedString(attachment: attachment)
            text.addAttribute(.foregroundColor, value: NSColor.headerTextColor, range: NSRange(location: 0, length: text.length))
            return text
        }

        private func setUpColumns(_ table: NSTableView) {
            for c in table.tableColumns.reversed() { table.removeTableColumn(c) }
            let dot = NSTableColumn(identifier: Self.dot)
            dot.width = 10
            dot.minWidth = 10
            dot.maxWidth = 10
            dot.resizingMask = []
            // The unread dots have a column too: a hollow one names it.
            dot.headerCell = UnreadHeaderCell(textCell: "")
            dot.headerCell.setAccessibilityLabel(String(localized: "Unread"))
            dot.headerToolTip = String(localized: "Unread")
            table.addTableColumn(dot)
            let widths = storedWidths
            for c in view.shown {
                let column = NSTableColumn(identifier: NSUserInterfaceItemIdentifier(c.rawValue))
                let w = Self.width(c)
                column.minWidth = w.min
                column.maxWidth = w.max
                column.width = preferredWidth(c, widths)
                column.resizingMask = w.min == w.max ? [] : .userResizingMask
                let title = c.title(recipients: view.recipients)
                if let symbol = c.symbol {
                    column.headerCell.attributedStringValue = Self.header(symbol, title, size: 10)
                } else {
                    column.title = title
                }
                column.headerToolTip = title
                if view.sortable, let sort = c.sort {
                    column.sortDescriptorPrototype = NSSortDescriptor(key: sort.rawValue, ascending: sort.naturalOrder == .asc)
                }
                table.addTableColumn(column)
            }
        }

        /// Subject takes the width the other columns leave. In a list too narrow for their
        /// widths the others give way together, down to their smallest.
        private func fitSubject() {
            guard let table, let scroll = table.enclosingScrollView,
                  let subject = table.tableColumns.first(where: { $0.identifier.rawValue == ListColumn.subject.rawValue }) else { return }
            let available = scroll.contentSize.width
            guard available > 0 else { return }
            let was = applying
            applying = true
            defer { applying = was }
            let others = table.tableColumns.compactMap { c -> (NSTableColumn, ListColumn)? in
                guard c !== subject, let kind = ListColumn(rawValue: c.identifier.rawValue), c.minWidth < c.maxWidth else { return nil }
                return (c, kind)
            }
            let widths = storedWidths
            for (c, kind) in others { c.width = preferredWidth(kind, widths) }
            subject.width = Self.subjectWish
            table.tile()
            let lead = table.rect(ofColumn: 0).minX
            var spare = available - (table.rect(ofColumn: table.numberOfColumns - 1).maxX + lead)
            if spare < 0 {
                let slack = others.reduce(0) { $0 + ($1.0.width - $1.0.minWidth) }
                if slack > 0 {
                    let share = min(1, -spare / slack)
                    for (c, _) in others {
                        let cut = floor((c.width - c.minWidth) * share)
                        c.width -= cut
                        spare += cut
                    }
                }
            }
            subject.width = max(Self.subjectMin, floor(subject.width + spare))
            table.sizeToFit()
            // The inset style pads a little more than the columns say: never scroll sideways for that.
            let over = table.frame.width - available
            if over > 0, subject.width - over >= Self.subjectMin {
                subject.width -= ceil(over)
                table.sizeToFit()
            }
            // Sideways scrolling only where the columns really don't fit, even at their smallest.
            let wider = table.frame.width > scroll.contentSize.width + 1
            scroll.hasHorizontalScroller = wider
            scroll.horizontalScrollElasticity = wider ? .automatic : .none
        }

        private func preferredWidth(_ c: ListColumn, _ widths: [String: Double]) -> CGFloat {
            let w = Self.width(c)
            return widths[c.rawValue].map { min(w.max, max(w.min, CGFloat($0))) } ?? w.standard
        }

        @objc private func resized() {
            hideHover()
            fitSubject()
        }

        @objc private func columnResized(_ note: Notification) {
            guard !applying, let table, let column = note.userInfo?["NSTableColumn"] as? NSTableColumn,
                  let old = note.userInfo?["NSOldWidth"] as? CGFloat else { return }
            hideHover()
            applying = true
            // Dragging Subject's edge gives or takes width from its neighbour.
            if column.identifier.rawValue == ListColumn.subject.rawValue,
               let i = table.tableColumns.firstIndex(of: column), table.tableColumns.indices.contains(i + 1) {
                let next = table.tableColumns[i + 1]
                next.width = min(next.maxWidth, max(next.minWidth, next.width - (column.width - old)))
            }
            applying = false
            fitSubject()
            var widths = storedWidths
            for c in table.tableColumns where c.identifier != Self.dot && c.identifier.rawValue != ListColumn.subject.rawValue && c.resizingMask != [] {
                widths[c.identifier.rawValue] = Double(c.width)
            }
            storedWidths = widths
        }

        @objc private func columnMoved() {
            guard !applying, let table else { return }
            let order = table.tableColumns.compactMap { ListColumn(rawValue: $0.identifier.rawValue) }
            save(ColumnLayout.reordered(order, in: view.columns))
        }

        /// The dot stays first.
        func tableView(_ tableView: NSTableView, shouldReorderColumn columnIndex: Int, toColumn newColumnIndex: Int) -> Bool {
            columnIndex != 0 && newColumnIndex != 0
        }

        private func save(_ columns: [ListColumn]) {
            guard columns != view.columns else { return }
            model.setColumns(columns)
        }

        func menuNeedsUpdate(_ menu: NSMenu) {
            menu.removeAllItems()
            for c in ListColumn.standard + [.size] {
                let item = NSMenuItem(title: c.title(recipients: view.recipients), action: c == .subject ? nil : #selector(toggleColumn(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = c.rawValue
                item.state = view.columns.contains(c) ? .on : .off
                menu.addItem(item)
            }
            menu.addItem(.separator())
            let reset = NSMenuItem(title: String(localized: "Reset Columns"), action: #selector(resetColumns), keyEquivalent: "")
            reset.target = self
            menu.addItem(reset)
        }

        @objc private func toggleColumn(_ item: NSMenuItem) {
            guard let c = (item.representedObject as? String).flatMap(ListColumn.init(rawValue:)) else { return }
            save(ColumnLayout.toggled(c, in: view.columns))
        }

        @objc private func resetColumns() {
            UserDefaults.standard.removeObject(forKey: Self.widthsKey)
            if view.columns == ListColumn.standard, let table {
                applying = true
                setUpColumns(table)
                table.reloadData()
                applying = false
                fitSubject()
            } else {
                save(ListColumn.standard)
            }
        }

        func tableView(_ tableView: NSTableView, sortDescriptorsDidChange oldDescriptors: [NSSortDescriptor]) {
            guard !applying, let d = tableView.sortDescriptors.first, let sort = d.key.flatMap(ListSort.init(rawValue:)) else { return }
            model.setSort(sort, order: d.ascending ? .asc : .desc)
        }

        // MARK: Rows

        func numberOfRows(in tableView: NSTableView) -> Int { rows.count }

        func tableView(_ tableView: NSTableView, isGroupRow row: Int) -> Bool {
            if rows.indices.contains(row), case .header = rows[row] { return true }
            return false
        }

        func tableView(_ tableView: NSTableView, heightOfRow row: Int) -> CGFloat {
            if rows.indices.contains(row), case .header = rows[row] { return 22 }
            return tableView.rowHeight
        }

        func tableView(_ tableView: NSTableView, shouldSelectRow row: Int) -> Bool { !self.tableView(tableView, isGroupRow: row) }

        func tableView(_ tableView: NSTableView, rowViewForRow row: Int) -> NSTableRowView? {
            let view = ColumnRowView()
            style(view, at: row)
            return view
        }

        private func style(_ rowView: ColumnRowView, at i: Int) {
            guard rows.indices.contains(i), case .thread(let t) = rows[i] else {
                rowView.tint = nil
                rowView.marked = false
                return
            }
            rowView.tint = t.color
            rowView.marked = view.cursor == t.rowKey
            let id: Set<ID> = [t.rowKey]
            let model = self.model
            let inInbox = !["archive", "trash", "spam", "sent"].contains(model.query.view)
            // The same actions for VoiceOver as under the pointer.
            rowView.setAccessibilityCustomActions([
                NSAccessibilityCustomAction(name: inInbox ? String(localized: "Archive") : String(localized: "Move to Inbox")) {
                    MainActor.assumeIsolated { inInbox ? model.archive(id) : model.moveToInbox(id) }
                    return true
                },
                NSAccessibilityCustomAction(name: String(localized: "Move to Trash")) { MainActor.assumeIsolated { model.trash(id) }; return true },
                NSAccessibilityCustomAction(name: t.flagged ? String(localized: "Unstar") : String(localized: "Star")) { MainActor.assumeIsolated { model.toggleFlag(id) }; return true },
                NSAccessibilityCustomAction(name: t.isUnread ? String(localized: "Mark as Read") : String(localized: "Mark as Unread")) { MainActor.assumeIsolated { model.toggleRead(id) }; return true },
            ])
        }

        func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
            guard rows.indices.contains(row) else { return nil }
            switch rows[row] {
            case .header(let title):
                let id = NSUserInterfaceItemIdentifier("header")
                let cell = tableView.makeView(withIdentifier: id, owner: nil) as? ColumnCell ?? ColumnCell(identifier: id)
                cell.show(title, font: .systemFont(ofSize: 11, weight: .semibold), color: .secondaryLabelColor)
                return cell
            case .thread(let t):
                guard let tableColumn else { return nil }
                let id = tableColumn.identifier
                if id.rawValue == ListColumn.tags.rawValue {
                    let cell = tableView.makeView(withIdentifier: id, owner: nil) as? TagsCell ?? TagsCell(identifier: id)
                    let tags = t.tagIds.compactMap { tag in view.tags.first { $0.id == tag } }
                    cell.show(tags.map { ($0.name, NSColor($0.swiftColor)) })
                    return cell
                }
                let cell = tableView.makeView(withIdentifier: id, owner: nil) as? ColumnCell ?? ColumnCell(identifier: id)
                if id == Self.dot {
                    cell.show("", image: t.isUnread ? Self.symbol("circle.fill", 8) : nil, tint: .controlAccentColor,
                              label: t.isUnread ? String(localized: "Unread") : "")
                } else if let column = ListColumn(rawValue: id.rawValue) {
                    fill(cell, column, t)
                }
                return cell
            }
        }

        private static func symbol(_ name: String, _ size: CGFloat) -> NSImage? {
            NSImage(systemSymbolName: name, accessibilityDescription: nil)?.withSymbolConfiguration(.init(pointSize: size, weight: .medium))
        }

        private func fill(_ cell: ColumnCell, _ column: ListColumn, _ t: ThreadSummary) {
            let unread = t.isUnread
            let font = NSFont.systemFont(ofSize: 13, weight: unread ? .semibold : .regular)
            switch column {
            case .flag:
                let color = view.listPower ? NSColor(Color(hex: FlagColors.hex(t.flagColor)) ?? .orange) : .systemOrange
                cell.show("", image: t.flagged ? Self.symbol(view.listPower ? "flag.fill" : "star.fill", 11) : nil, tint: color,
                          label: !t.flagged ? "" : view.listPower ? String(localized: "Flagged \(FlagColors.name(t.flagColor))") : String(localized: "Starred"))
            case .attachment:
                cell.show("", image: t.hasAttachments ? Self.symbol("paperclip", 11) : nil, tint: .secondaryLabelColor,
                          label: t.hasAttachments ? String(localized: "Has attachments") : "")
            case .from:
                let name = view.recipients ? recipientNames(t) : senderNames(t)
                var image: NSImage?
                var tint = NSColor.secondaryLabelColor
                var label = ""
                if let risk = t.risk {
                    image = Self.symbol(risk.symbol, 11)
                    tint = risk == .dangerous ? .systemRed : ColumnCell.suspicious
                    label = risk.word
                }
                cell.show(name, font: font, image: image, tint: tint, label: label,
                          count: t.messageCount > 1 && !t.isMessageRow ? "\(t.messageCount)" : nil)
                cell.toolTip = t.risk.map { "\($0.word) · \(name)" } ?? name
            case .subject:
                let subject = t.subject.isEmpty ? String(localized: "(No Subject)") : t.subject
                let text = NSMutableAttributedString()
                if t.draftCount > 0 {
                    text.append(NSAttributedString(string: String(localized: "Draft") + "  ", attributes: [.foregroundColor: NSColor.systemRed, .font: NSFont.systemFont(ofSize: 11, weight: .semibold)]))
                }
                let body = NSMutableAttributedString(string: subject, attributes: [.font: font, .foregroundColor: NSColor.labelColor])
                if let q = view.highlight {
                    let lower = subject.lowercased() as NSString
                    for term in SearchQuery.highlightTerms(q) where !term.isEmpty {
                        let r = lower.range(of: term.lowercased())
                        if r.location != NSNotFound, NSMaxRange(r) <= body.length { body.addAttribute(.backgroundColor, value: NSColor.systemYellow.withAlphaComponent(0.35), range: r) }
                    }
                }
                text.append(body)
                var marks: [(String, NSColor)] = []
                if t.pinned { marks.append(("pin.fill", .systemOrange)) }
                if t.muted { marks.append(("bell.slash.fill", .secondaryLabelColor)) }
                if t.notifyReplies && !t.muted { marks.append(("bell.fill", .secondaryLabelColor)) }
                if t.followUpAt != nil { marks.append(("arrowshape.turn.up.backward.badge.clock", .systemPurple)) }
                if t.snoozedUntil != nil { marks.append(("clock.fill", .systemPurple)) }
                // In a list too narrow for their columns.
                if t.flagged, view.columns.contains(.flag), !view.shown.contains(.flag) {
                    if let c = t.flagColor { marks.append(("flag.fill", Color(hex: FlagColors.hex(c)).map { NSColor($0) } ?? .systemOrange)) } else { marks.append(("star.fill", .systemOrange)) }
                }
                if t.hasAttachments, view.columns.contains(.attachment), !view.shown.contains(.attachment) { marks.append(("paperclip", .secondaryLabelColor)) }
                cell.show(text, marks: marks, swatch: view.selection.contains(t.rowKey) ? t.color.flatMap { Color(hex: FlagColors.hex($0)) }.map { NSColor($0) } : nil)
                var spoken = [subject]
                if let color = t.color { spoken.append(String(localized: "Color: \(FlagColors.name(color))")) }
                cell.textField?.setAccessibilityLabel(spoken.joined(separator: ", "))
                cell.toolTip = subject
            case .date:
                let date = t.snoozedUntil.flatMap { $0 > Date() ? $0 : nil } ?? t.sortKey
                cell.show(MailDate.short(date), font: .monospacedDigitSystemFont(ofSize: 13, weight: unread ? .semibold : .regular),
                          color: .secondaryLabelColor)
                cell.toolTip = date.formatted(date: .complete, time: .shortened)
            case .mailbox:
                let box = t.mailboxIds.first.flatMap { id in view.mailboxes.first { $0.id == id } }
                cell.show(box?.title ?? "", font: .systemFont(ofSize: 13), color: .secondaryLabelColor,
                          image: box == nil ? nil : Self.symbol("circle.fill", 8), tint: box.map { NSColor($0.swiftColor) } ?? .clear)
                cell.toolTip = box?.title
            case .size:
                cell.show(t.size.map(ByteSize.label) ?? "", font: .monospacedDigitSystemFont(ofSize: 13, weight: .regular),
                          color: .secondaryLabelColor, alignment: .right)
            case .tags:
                break
            }
        }

        private var me: Set<String> { Set(model.store.mailboxes.map { $0.email.lowercased() }) }

        private func senderNames(_ t: ThreadSummary) -> String {
            let me = self.me
            var seen = Set<String>()
            let unique = t.participants.map { $0.shortName(me: me, meLabel: String(localized: "me")) }.filter { seen.insert($0).inserted }
            if unique.count <= 1 { return t.lastFrom.displayName }
            if unique.count <= 3 { return unique.joined(separator: ", ") }
            return "\(unique[0]) … \(unique.suffix(2).joined(separator: ", "))"
        }

        private func recipientNames(_ t: ThreadSummary) -> String {
            t.recipientNames(own: me).joined(separator: ", ")
        }

        // MARK: Selection, opening, keys, menu

        func tableViewSelectionDidChange(_ notification: Notification) {
            guard !applying, let table else { return }
            let keys = Set(table.selectedRowIndexes.compactMap { i -> ID? in
                if rows.indices.contains(i), case .thread(let t) = rows[i] { return t.rowKey }
                return nil
            })
            if model.selection != keys { model.selection = keys }
            if table.selectedRowIndexes.count > 1 { hideHover() }
        }

        private func key(at row: Int) -> ID? {
            guard rows.indices.contains(row), case .thread(let t) = rows[row] else { return nil }
            return t.rowKey
        }

        @objc func doubleClicked() {
            guard let table, let key = key(at: table.clickedRow) else { return }
            open(key)
        }

        /// Double-click or Return opens the conversation in its own window, as in Mail.
        func open(_ key: ID) {
            model.selection = [key]
            if model.query.view != "drafts" { MessageWindows.open(.thread(key)) }
        }

        func keyDown(_ event: NSEvent) -> Bool {
            switch event.keyCode {
            case 36, 76:
                guard model.selection.count == 1, let key = model.selection.first else { return true }
                open(key)
                return true
            case 51, 117:
                if model.canTrash { model.trash() }
                return true
            default:
                return false
            }
        }

        func menu(forRow row: Int) -> NSMenu? {
            guard let key = key(at: row) else { return nil }
            let ids: Set<ID> = model.selection.contains(key) ? model.selection : [key]
            return NSHostingMenu(rootView: ThreadActionsMenu(model: model, ids: ids))
        }

        // MARK: Drag, swipe

        func tableView(_ tableView: NSTableView, pasteboardWriterForRow row: Int) -> (any NSPasteboardWriting)? {
            guard rows.indices.contains(row), case .thread(let t) = rows[row] else { return nil }
            return ThreadPromise.make(key: t.rowKey, threadId: t.id, subject: t.subject, api: model.store.api)
        }

        func tableView(_ tableView: NSTableView, rowActionsForRow row: Int, edge: NSTableView.RowActionEdge) -> [NSTableViewRowAction] {
            guard rows.indices.contains(row), case .thread(let t) = rows[row] else { return [] }
            let settings = model.store.settings
            let right = edge == .leading
            let long = settings.swipeAction(right: right, long: true)
            let short = settings.swipeAction(right: right, long: false)
            return (long == short ? [long] : [long, short]).compactMap { swipe($0, t) }
        }

        private func swipe(_ action: String, _ t: ThreadSummary) -> NSTableViewRowAction? {
            let id: Set<ID> = [t.rowKey]
            let model = self.model
            func make(_ title: String, _ symbol: String, _ color: NSColor, style: NSTableViewRowAction.Style = .regular, _ run: @escaping @MainActor () -> Void) -> NSTableViewRowAction {
                let a = NSTableViewRowAction(style: style, title: title) { [weak table] _, _ in
                    MainActor.assumeIsolated {
                        table?.rowActionsVisible = false
                        run()
                    }
                }
                a.backgroundColor = color
                a.image = NSImage(systemSymbolName: symbol, accessibilityDescription: title)
                return a
            }
            switch action {
            case "archive" where !["archive", "trash", "spam", "sent"].contains(model.query.view):
                return make(String(localized: "Archive"), "archivebox", .systemIndigo) { model.archive(id) }
            case "trash":
                return make(String(localized: "Trash"), "trash", .systemRed) { model.trash(id) }
            case "read":
                return make(t.isUnread ? String(localized: "Read") : String(localized: "Unread"), t.isUnread ? "envelope.open" : "envelope.badge", .systemBlue) { model.toggleRead(id) }
            case "flag":
                return make(t.flagged ? String(localized: "Unstar") : String(localized: "Star"), t.flagged ? "star.slash" : "star", .systemOrange) { model.toggleFlag(id) }
            case "snooze":
                return make(String(localized: "Snooze"), "clock", .systemPurple) { model.picker = .snooze(id) }
            default:
                return nil
            }
        }

        // MARK: Hover, scrolling

        /// Archive, Trash, Flag and Read at the end of the row under the pointer.
        func hover(row: Int) {
            guard row != hoveredRow else { return }
            hideHover()
            guard let table, model.selection.count <= 1, rows.indices.contains(row), case .thread(let t) = rows[row] else { return }
            let host = NSHostingView(rootView: HoverButtons(model: model, thread: t))
            let size = host.fittingSize
            let rect = table.rect(ofRow: row)
            let right = min(rect.maxX, table.visibleRect.maxX) - 14
            host.frame = NSRect(x: right - size.width, y: rect.midY - size.height / 2, width: size.width, height: size.height)
            table.addSubview(host)
            hover = host
            hoveredRow = row
        }

        func hideHover() {
            hover?.removeFromSuperview()
            hover = nil
            hoveredRow = -1
        }

        @objc private func scrolled() {
            hideHover()
            guard let table else { return }
            let range = table.rows(in: table.visibleRect)
            guard range.length > 0 else { return }
            let visible = (range.location..<NSMaxRange(range)).compactMap { key(at: $0) }
            model.visibleThreadIds = Set(visible)
            if NSMaxRange(range) >= rows.count - 10 { loadMore() }
        }

        func tableView(_ tableView: NSTableView, didAdd rowView: NSTableRowView, forRow row: Int) {
            if row >= rows.count - 3 { loadMore() }
            if let key = key(at: row) { model.visibleThreadIds.insert(key) }
        }

        private func loadMore() {
            let list = model.list
            guard list.hasMore else { return }
            Task { await list.loadMore() }
        }
    }
}

/// NSTableView with the list's keys, context menu and hover.
final class ColumnTableView: NSTableView {
    weak var coordinator: ColumnTable.Coordinator?
    private var tracking: NSTrackingArea?

    override func keyDown(with event: NSEvent) {
        if coordinator?.keyDown(event) != true { super.keyDown(with: event) }
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        // super marks the clicked row (the ring around it).
        _ = super.menu(for: event)
        return coordinator?.menu(forRow: row(at: convert(event.locationInWindow, from: nil)))
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let tracking { removeTrackingArea(tracking) }
        let area = NSTrackingArea(rect: .zero, options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self)
        addTrackingArea(area)
        tracking = area
    }

    override func mouseMoved(with event: NSEvent) {
        super.mouseMoved(with: event)
        coordinator?.hover(row: row(at: convert(event.locationInWindow, from: nil)))
    }

    override func mouseExited(with event: NSEvent) {
        super.mouseExited(with: event)
        coordinator?.hideHover()
    }
}

/// A conversation's colour tints the whole row; a ring marks the row X is on.
final class ColumnRowView: NSTableRowView {
    var tint: Int? { didSet { if tint != oldValue { needsDisplay = true } } }
    var marked = false { didSet { if marked != oldValue { needsDisplay = true } } }

    override func drawBackground(in dirtyRect: NSRect) {
        super.drawBackground(in: dirtyRect)
        if let tint, !isSelected, let color = Color(hex: FlagColors.hex(tint)) {
            let dark = effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            NSColor(color).withAlphaComponent(FlagColors.rowTintOpacity(tint, dark: dark)).setFill()
            NSBezierPath(roundedRect: bounds.insetBy(dx: 10, dy: 0.5), xRadius: 5, yRadius: 5).fill()
        }
        if marked {
            NSColor.controlAccentColor.setStroke()
            let ring = NSBezierPath(roundedRect: bounds.insetBy(dx: 11, dy: 1.5), xRadius: 5, yRadius: 5)
            ring.lineWidth = 2
            ring.stroke()
        }
    }
}

/// Symbol, text and (for the sender) the message count, on one line.
final class ColumnCell: NSTableCellView {
    /// Orange that stays readable on white.
    static let suspicious = NSColor(name: nil) { a in
        a.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? .systemOrange : NSColor(srgbRed: 0.73, green: 0.35, blue: 0, alpha: 1)
    }

    private let icon = NSImageView()
    private let label = NSTextField(labelWithString: "")
    private let count = NSTextField(labelWithString: "")
    private let trailing = NSTextField(labelWithString: "")
    private var tint = NSColor.secondaryLabelColor
    private var color = NSColor.labelColor
    private var rich: NSAttributedString?
    private var marks: [(String, NSColor)] = []
    private var swatch: NSColor?

    init(identifier: NSUserInterfaceItemIdentifier) {
        super.init(frame: .zero)
        self.identifier = identifier
        for f in [label, count, trailing] {
            f.lineBreakMode = .byTruncatingTail
            f.cell?.truncatesLastVisibleLine = true
            f.maximumNumberOfLines = 1
            addSubview(f)
        }
        count.font = .monospacedDigitSystemFont(ofSize: 11, weight: .regular)
        icon.imageScaling = .scaleNone
        addSubview(icon)
        textField = label
    }

    required init?(coder: NSCoder) { nil }

    func show(_ text: String, font: NSFont = .systemFont(ofSize: 13), color: NSColor = .labelColor, image: NSImage? = nil,
              tint: NSColor = .secondaryLabelColor, label accessibility: String = "", count number: String? = nil,
              alignment: NSTextAlignment = .natural) {
        rich = nil
        marks = []
        swatch = nil
        label.font = font
        label.stringValue = text
        label.alignment = alignment
        label.setAccessibilityLabel(text.isEmpty ? accessibility : nil)
        self.color = color
        self.tint = tint
        icon.image = image
        icon.isHidden = image == nil
        icon.setAccessibilityLabel(accessibility)
        icon.toolTip = accessibility.isEmpty ? nil : accessibility
        count.stringValue = number ?? ""
        count.isHidden = number == nil
        toolTip = accessibility.isEmpty ? nil : accessibility
        recolor()
    }

    func show(_ text: NSAttributedString, marks: [(String, NSColor)], swatch: NSColor?) {
        rich = text
        self.marks = marks
        self.swatch = swatch
        color = .labelColor
        label.alignment = .natural
        icon.isHidden = true
        count.isHidden = true
        recolor()
    }

    private var emphasized: Bool { backgroundStyle == .emphasized }

    override var backgroundStyle: NSView.BackgroundStyle {
        didSet { recolor() }
    }

    private func recolor() {
        let on = NSColor.alternateSelectedControlTextColor
        icon.contentTintColor = emphasized ? on : tint
        count.textColor = emphasized ? on.withAlphaComponent(0.8) : .secondaryLabelColor
        if let rich {
            let s = NSMutableAttributedString(attributedString: rich)
            if emphasized {
                s.addAttribute(.foregroundColor, value: on, range: NSRange(location: 0, length: s.length))
                s.removeAttribute(.backgroundColor, range: NSRange(location: 0, length: s.length))
            }
            let p = NSMutableParagraphStyle()
            p.lineBreakMode = .byTruncatingTail
            s.addAttribute(.paragraphStyle, value: p, range: NSRange(location: 0, length: s.length))
            label.attributedStringValue = s
        } else {
            label.textColor = emphasized ? on : color
        }
        let m = NSMutableAttributedString()
        if let swatch {
            m.append(mark("square.fill", emphasized ? .white : swatch))
        }
        for (name, color) in marks { m.append(mark(name, emphasized ? on : color)) }
        trailing.attributedStringValue = m
        trailing.isHidden = m.length == 0
        needsLayout = true
    }

    private func mark(_ symbol: String, _ color: NSColor) -> NSAttributedString {
        let a = NSTextAttachment()
        a.image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)?
            .withSymbolConfiguration(.init(pointSize: 10, weight: .regular).applying(.init(paletteColors: [color])))
        let s = NSMutableAttributedString(string: " ")
        s.append(NSAttributedString(attachment: a))
        return s
    }

    override func layout() {
        super.layout()
        let h = bounds.height
        func height(_ f: NSTextField) -> CGFloat { ceil(f.intrinsicContentSize.height) }
        var x: CGFloat = 0
        var width = bounds.width
        if !icon.isHidden {
            let w: CGFloat = label.stringValue.isEmpty ? width : 16
            icon.frame = NSRect(x: 0, y: 0, width: w, height: h)
            x = w + 3
            width -= x
        }
        let extra = trailing.isHidden ? 0 : ceil(trailing.attributedStringValue.size().width) + 5
        let number = count.isHidden ? 0 : ceil(count.intrinsicContentSize.width) + 3
        var room = max(0, width - extra - (number > 0 ? number + 5 : 0))
        // The count sits right after the sender.
        // (Measured from the string: the field's own size lags behind on a reused cell.)
        if number > 0 { room = min(room, ceil(label.attributedStringValue.size().width) + 5) }
        label.frame = NSRect(x: x, y: (h - height(label)) / 2, width: room, height: height(label))
        count.frame = NSRect(x: x + room + 5, y: (h - height(count)) / 2, width: number, height: height(count))
        trailing.frame = NSRect(x: bounds.width - extra, y: (h - height(trailing)) / 2, width: extra, height: height(trailing))
    }
}

/// Tag capsules, as many as fit.
final class TagsCell: NSTableCellView {
    private var tags: [(String, NSColor)] = []

    init(identifier: NSUserInterfaceItemIdentifier) {
        super.init(frame: .zero)
        self.identifier = identifier
        setAccessibilityElement(true)
        setAccessibilityRole(.staticText)
    }

    required init?(coder: NSCoder) { nil }

    func show(_ tags: [(String, NSColor)]) {
        self.tags = tags
        toolTip = tags.isEmpty ? nil : tags.map(\.0).joined(separator: ", ")
        setAccessibilityLabel(toolTip ?? "")
        needsDisplay = true
    }

    override var backgroundStyle: NSView.BackgroundStyle { didSet { needsDisplay = true } }

    override func draw(_ dirtyRect: NSRect) {
        var x: CGFloat = 0
        let font = NSFont.systemFont(ofSize: 10, weight: .medium)
        let selected = backgroundStyle == .emphasized
        let p = NSMutableParagraphStyle()
        p.lineBreakMode = .byTruncatingTail
        for (name, color) in tags {
            let ink = selected ? NSColor.alternateSelectedControlTextColor : color
            let attributes: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: ink, .paragraphStyle: p]
            let size = (name as NSString).size(withAttributes: attributes)
            let width = min(ceil(size.width) + 10, bounds.width - x)
            if width < min(36, ceil(size.width) + 10) { break }
            let rect = NSRect(x: x, y: (bounds.height - 15) / 2, width: width, height: 15)
            (selected ? NSColor.white.withAlphaComponent(0.2) : color.withAlphaComponent(0.15)).setFill()
            NSBezierPath(roundedRect: rect, xRadius: 7.5, yRadius: 7.5).fill()
            (name as NSString).draw(in: NSRect(x: x + 5, y: rect.minY + (15 - ceil(size.height)) / 2, width: width - 10, height: ceil(size.height)), withAttributes: attributes)
            x += width + 3
        }
    }
}

/// What a dragged row carries: the conversation for the sidebar, and for Finder and other apps
/// the newest message as an .eml file.
final class ThreadPromise: NSFilePromiseProvider {
    private var key = ""
    private var source: Source?

    private final class Source: NSObject, NSFilePromiseProviderDelegate, @unchecked Sendable {
        let threadId: ID
        let subject: String
        let api: APIClient

        init(threadId: ID, subject: String, api: APIClient) {
            self.threadId = threadId
            self.subject = subject
            self.api = api
        }

        func filePromiseProvider(_ filePromiseProvider: NSFilePromiseProvider, fileNameForType fileType: String) -> String {
            MessageExport.fileName(subject: subject, ext: "eml")
        }

        func filePromiseProvider(_ filePromiseProvider: NSFilePromiseProvider, writePromiseTo url: URL, completionHandler: @escaping (Error?) -> Void) {
            nonisolated(unsafe) let done = completionHandler
            let api = api, threadId = threadId
            Task {
                do {
                    let d = try await api.thread(threadId)
                    guard let m = d.messages.last(where: { !$0.isDraft }) ?? d.messages.last else { throw CancellationError() }
                    try await api.rawMessage(m.id).write(to: url, options: .atomic)
                    done(nil)
                } catch {
                    done(error)
                }
            }
        }
    }

    @MainActor
    static func make(key: ID, threadId: ID, subject: String, api: APIClient) -> ThreadPromise {
        let source = Source(threadId: threadId, subject: subject, api: api)
        let p = ThreadPromise(fileType: (UTType(filenameExtension: "eml") ?? .data).identifier, delegate: source)
        p.key = key
        p.source = source
        return p
    }

    override func writableTypes(for pasteboard: NSPasteboard) -> [NSPasteboard.PasteboardType] {
        super.writableTypes(for: pasteboard) + [.string]
    }

    override func writingOptions(forType type: NSPasteboard.PasteboardType, pasteboard: NSPasteboard) -> NSPasteboard.WritingOptions {
        type == .string ? [] : super.writingOptions(forType: type, pasteboard: pasteboard)
    }

    override func pasteboardPropertyList(forType type: NSPasteboard.PasteboardType) -> Any? {
        type == .string ? ThreadDrag.encode(key) : super.pasteboardPropertyList(forType: type)
    }
}

/// The unread column is as narrow as its dots, narrower than a header cell's own margins allow for a symbol (it was
/// cut in half): this one draws a ring of the dots' size, right above them.
private final class UnreadHeaderCell: NSTableHeaderCell {
    override func drawInterior(withFrame frame: NSRect, in controlView: NSView) {
        let size: CGFloat = 7
        let ring = NSBezierPath(ovalIn: NSRect(x: frame.midX - size / 2, y: frame.midY - size / 2, width: size, height: size))
        ring.lineWidth = 1.2
        NSColor.headerTextColor.setStroke()
        ring.stroke()
    }
}
