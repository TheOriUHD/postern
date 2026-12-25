import PosternKit
import SwiftUI
import UIKit

/// The column layout on iPad ("Use Column Layout", as in Mail on the Mac): a header over the
/// same list, one line per conversation. Selection, swipes, menus and dragging are the list's.
enum ColumnList {
    /// Phones never show columns.
    @MainActor static var available: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    static let widthsKey = "listColumnWidths"
    static let dotWidth: CGFloat = 12
    static let spacing: CGFloat = 8
    /// The rows' own margin, which the header matches.
    static let inset: CGFloat = 12

    static func standard(_ c: ListColumn) -> CGFloat {
        switch c {
        case .flag, .attachment: 18
        case .from: 160
        case .subject: 220
        case .tags: 90
        case .date: 124
        case .mailbox: 130
        case .size: 68
        }
    }

    static func smallest(_ c: ListColumn) -> CGFloat {
        switch c {
        case .flag, .attachment: 18
        case .from: 100
        case .subject: 130
        case .tags: 56
        case .date: 88
        case .mailbox: 80
        case .size: 56
        }
    }

    static func stored(_ text: String) -> [String: Double] {
        (try? JSONDecoder().decode([String: Double].self, from: Data(text.utf8))) ?? [:]
    }

    static func encoded(_ widths: [String: Double]) -> String {
        (try? String(decoding: JSONEncoder().encode(widths), as: UTF8.self)) ?? ""
    }

    /// Each column's width in a list this wide: Subject takes what is left; where that is too
    /// little, the others give way together.
    static func widths(_ columns: [ListColumn], total: CGFloat, stored: [String: Double]) -> [ListColumn: CGFloat] {
        var out: [ListColumn: CGFloat] = [:]
        for c in columns where c != .subject { out[c] = max(smallest(c), stored[c.rawValue].map { CGFloat($0) } ?? standard(c)) }
        let room = total - inset * 2 - dotWidth - spacing * CGFloat(columns.count)
        var left = room - out.values.reduce(0, +)
        let wish: CGFloat = 180
        if left < wish {
            let slack = out.reduce(0) { $0 + $1.value - smallest($1.key) }
            if slack > 0 {
                let share = min(1, (wish - left) / slack)
                for (c, w) in out { out[c] = floor(w - (w - smallest(c)) * share) }
                left = room - out.values.reduce(0, +)
            }
        }
        out[.subject] = max(smallest(.subject), left)
        return out
    }
}

/// The header: tap to sort, drag to move a column, drag its edge to resize, hold (or
/// secondary-click) to choose the columns.
struct ColumnHeader: View {
    let model: MailModel
    /// The setting's columns, and those this width shows.
    let columns: [ListColumn]
    let shown: [ListColumn]
    let widths: [ListColumn: CGFloat]
    let selecting: Bool
    @AppStorage(ColumnList.widthsKey) private var stored = ""
    @State private var dragStart: CGFloat?

    var body: some View {
        HStack(spacing: ColumnList.spacing) {
            Color.clear.frame(width: ColumnList.dotWidth, height: 1)
            ForEach(shown) { column in
                cell(column)
                    .frame(width: widths[column], alignment: .leading)
                    .overlay(alignment: .trailing) { handle(column) }
            }
        }
        .padding(.leading, ColumnList.inset + (selecting ? 40 : 0))
        .padding(.trailing, ColumnList.inset)
        .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
        .contentShape(Rectangle())
        .contextMenu { menu }
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
        .clipped()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("columnHeader")
    }

    private func cell(_ column: ListColumn) -> some View {
        let sort = model.store.settings.sortBy
        let order = model.store.settings.sortOrder
        let sorted = model.listPower && column.sort == sort
        let title = column.title(recipients: model.view == "sent")
        return Button {
            guard model.listPower, let by = column.sort else { return }
            model.sort(by: by, order: sorted ? (order == .asc ? .desc : .asc) : by.naturalOrder)
        } label: {
            HStack(spacing: 3) {
                if let symbol = column.symbol {
                    Image(systemName: symbol)
                } else {
                    Text(title).lineLimit(1)
                }
                if sorted { Image(systemName: order == .asc ? "chevron.up" : "chevron.down").font(.caption2.weight(.bold)) }
            }
            .font(.footnote.weight(sorted ? .semibold : .medium))
            .foregroundStyle(sorted ? .primary : .secondary)
            .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .hoverEffect(.highlight)
        .accessibilityLabel(title)
        .accessibilityValue(sorted ? (order == .asc ? String(localized: "Sorted ascending") : String(localized: "Sorted descending")) : "")
        .draggable(column.rawValue)
        .dropDestination(for: String.self) { items, _ in
            guard let from = items.first.flatMap(ListColumn.init(rawValue:)), from != column,
                  var order = Optional(shown), let a = order.firstIndex(of: from), let b = order.firstIndex(of: column) else { return false }
            order.remove(at: a)
            order.insert(from, at: b)
            model.setColumns(ColumnLayout.reordered(order, in: columns))
            return true
        }
    }

    /// Between two columns: drag to resize the one on the left (Subject's edge gives to the next).
    @ViewBuilder
    private func handle(_ column: ListColumn) -> some View {
        let target = column == .subject ? shown.drop { $0 != .subject }.dropFirst().first : column
        if let target, target != .flag, target != .attachment, column != shown.last {
            let sign: CGFloat = column == .subject ? -1 : 1
            Rectangle()
                .fill(Color(.separator))
                .frame(width: 1, height: 16)
                .frame(width: 20, height: 32)
                .contentShape(Rectangle())
                .hoverEffect(.highlight)
                .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
                    .onChanged { value in
                        let start = dragStart ?? widths[target] ?? ColumnList.standard(target)
                        dragStart = start
                        var all = ColumnList.stored(stored)
                        all[target.rawValue] = Double(max(ColumnList.smallest(target), min(400, start + sign * value.translation.width)))
                        stored = ColumnList.encoded(all)
                    }
                    .onEnded { _ in dragStart = nil })
                .offset(x: 10 + ColumnList.spacing / 2)
                .accessibilityLabel("Resize column")
                .accessibilityValue(target.title())
                .accessibilityAdjustableAction { direction in
                    var all = ColumnList.stored(stored)
                    let w = widths[target] ?? ColumnList.standard(target)
                    all[target.rawValue] = Double(max(ColumnList.smallest(target), w + (direction == .increment ? 20 : -20)))
                    stored = ColumnList.encoded(all)
                }
        }
    }

    @ViewBuilder
    private var menu: some View {
        Section("Show Columns") {
            ForEach(ListColumn.standard + [.size]) { c in
                Toggle(c.title(recipients: model.view == "sent"), isOn: Binding(get: { columns.contains(c) },
                                                                               set: { _ in model.setColumns(ColumnLayout.toggled(c, in: columns)) }))
                    .disabled(c == .subject)
            }
        }
        Button("Reset Columns", systemImage: "arrow.counterclockwise") {
            stored = ""
            model.setColumns(ListColumn.standard)
        }
    }
}

/// One conversation on one line.
struct ColumnRow: View {
    let thread: ThreadSummary
    let store: MailStore
    let view: String
    let columns: [ListColumn]
    let widths: [ListColumn: CGFloat]
    var highlight: [String] = []

    var body: some View {
        HStack(spacing: ColumnList.spacing) {
            Circle()
                .fill(thread.isUnread ? Color.accentColor : .clear)
                .frame(width: 9, height: 9)
                .frame(width: ColumnList.dotWidth, alignment: .leading)
            ForEach(columns) { column in
                // Wrapped, so an empty cell (no flag) still keeps its column's width.
                HStack(spacing: 0) { cell(column) }.frame(width: widths[column], alignment: .leading)
            }
        }
        .font(.subheadline)
        .fontWeight(thread.isUnread ? .semibold : .regular)
        .lineLimit(1)
        .frame(maxWidth: .infinity, minHeight: 34, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(spoken)
    }

    @ViewBuilder
    private func cell(_ column: ListColumn) -> some View {
        switch column {
        case .flag:
            if thread.flagged {
                if let c = thread.flagColor {
                    Image(systemName: "flag.fill").font(.caption).foregroundStyle(Color(hex: FlagColors.hex(c)))
                } else {
                    Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star)
                }
            }
        case .attachment:
            if thread.hasAttachments { Image(systemName: "paperclip").font(.caption).foregroundStyle(.secondary) }
        case .from:
            HStack(spacing: 4) {
                if let risk = thread.risk { RiskMark(level: risk, showsWord: false) }
                Text(names).truncationMode(.tail)
                if thread.messageCount > 1 {
                    Text("\(thread.messageCount)").font(.footnote).fontWeight(.regular).foregroundStyle(.secondary).fixedSize()
                }
            }
        case .subject:
            HStack(spacing: 4) {
                if thread.draftCount > 0 { Text("Draft").font(.caption.weight(.semibold)).foregroundStyle(.red).fixedSize() }
                Text(SearchHighlight.attributed(subject, terms: highlight) { a, r in a[r].backgroundColor = .yellow.opacity(0.35) })
                if thread.pinned { Image(systemName: "pin.fill").font(.caption2).foregroundStyle(.orange) }
                if thread.muted { Image(systemName: "speaker.slash").font(.caption2).foregroundStyle(.secondary) }
                if thread.snoozedUntil != nil { Image(systemName: "clock").font(.caption2).foregroundStyle(.purple) }
                if thread.followUpAt != nil { Image(systemName: "bell").font(.caption2).foregroundStyle(.orange) }
            }
        case .tags:
            HStack(spacing: 4) {
                if let tag = thread.tagIds.first.flatMap({ store.tag($0) }) {
                    Chip(text: tag.name, color: Color(hex: tag.color))
                    if thread.tagIds.count > 1 { Text(verbatim: "+\(thread.tagIds.count - 1)").font(.caption).foregroundStyle(.secondary) }
                }
            }
        case .date:
            Text(MailDate.short(thread.sortKey)).monospacedDigit().foregroundStyle(.secondary)
        case .mailbox:
            if let box = thread.mailboxIds.first.flatMap({ store.mailbox($0) }) {
                HStack(spacing: 5) {
                    Circle().fill(Color(hex: box.color)).frame(width: 7, height: 7)
                    Text(box.title).foregroundStyle(.secondary)
                }
            }
        case .size:
            Text(thread.size.map(ByteSize.label) ?? "").monospacedDigit().foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .trailing)
        }
    }

    private var subject: String { thread.subject.isEmpty ? String(localized: "(no subject)") : thread.subject }

    private var names: String {
        let me = Set(store.mailboxes.map { $0.email.lowercased() } + store.identities.map { $0.email.lowercased() })
        if view == "sent" { return thread.recipientNames(own: me).joined(separator: ", ") }
        var out: [String] = []
        for a in thread.participants {
            let n = me.contains(a.email.lowercased()) ? String(localized: "me") : a.displayName
            if !out.contains(n) { out.append(n) }
        }
        return out.isEmpty ? thread.lastFrom.displayName : out.joined(separator: ", ")
    }

    private var spoken: String {
        var parts = [names, subject, MailDate.short(thread.sortKey)]
        if thread.isUnread { parts.insert(String(localized: "Unread"), at: 0) }
        if let risk = thread.risk { parts.insert(risk.word, at: 0) }
        if thread.flagged { parts.append(thread.flagColor.map { String(localized: "Flagged \(FlagColors.name($0))") } ?? String(localized: "Star")) }
        if thread.hasAttachments { parts.append(String(localized: "Has attachments")) }
        if let color = thread.color { parts.append(String(localized: "Color: \(FlagColors.name(color))")) }
        return parts.joined(separator: ", ")
    }
}

/// The list above and the conversation below, with a divider to drag (iPad, "Bottom").
struct BottomSplit<Top: View, Bottom: View>: View {
    @ViewBuilder let top: Top
    @ViewBuilder let bottom: Bottom
    @AppStorage("readingPaneShare") private var share = 0.45

    var body: some View {
        GeometryReader { geo in
            let height = geo.size.height
            VStack(spacing: 0) {
                top.frame(height: min(max(height * share, 200), max(200, height - 260)))
                Divider()
                    .overlay {
                        Capsule()
                            .fill(.tertiary)
                            .frame(width: 44, height: 5)
                            .frame(width: 120, height: 24)
                            .contentShape(Rectangle())
                            .hoverEffect(.highlight)
                            .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .named("readingSplit"))
                                .onChanged { share = min(0.75, max(0.2, $0.location.y / height)) })
                            .accessibilityElement()
                            .accessibilityLabel("Reading pane size")
                            .accessibilityValue(share.formatted(.percent.precision(.fractionLength(0))))
                            .accessibilityAdjustableAction { share = min(0.75, max(0.2, share + ($0 == .increment ? 0.05 : -0.05))) }
                    }
                    .zIndex(1)
                bottom.frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .coordinateSpace(name: "readingSplit")
        }
    }
}
