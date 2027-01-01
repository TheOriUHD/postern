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
    /// Behind the last column: the header's menu of columns.
    static let trail: CGFloat = 24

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
        case .from: 90
        case .subject: 120
        case .tags: 56
        case .date: 80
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
        let room = total - inset * 2 - trail - dotWidth - spacing * CGFloat(columns.count)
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

/// The header: tap to sort, drag a column to another place, drag its edge to resize; the button at
/// its end chooses the columns.
struct ColumnHeader: View {
    let model: MailModel
    /// The setting's columns, and those this width shows.
    let columns: [ListColumn]
    let shown: [ListColumn]
    let widths: [ListColumn: CGFloat]
    let selecting: Bool
    @AppStorage(ColumnList.widthsKey) private var stored = ""
    @State private var resizeStart: CGFloat?
    /// The column in the hand, and the order it would leave behind.
    @State private var lifted: Lifted?
    @GestureState private var touching: ListColumn?

    private struct Lifted: Equatable {
        let column: ListColumn
        /// The finger's place in the row of columns.
        var x: CGFloat
        var order: [ListColumn]
    }

    private static let space = "columnHeader"

    private var order: [ListColumn] { lifted?.order ?? shown }

    var body: some View {
        HStack(spacing: ColumnList.spacing) {
            // Unread: the column of the dots.
            Image(systemName: "circle")
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(.secondary)
                .frame(width: ColumnList.dotWidth, alignment: .leading)
                .accessibilityLabel("Unread")
            HStack(spacing: ColumnList.spacing) {
                ForEach(order) { column in
                    cell(column)
                        .frame(width: widths[column], alignment: .leading)
                        .overlay(alignment: .trailing) { if lifted == nil { handle(column) } }
                }
            }
            .coordinateSpace(name: Self.space)
            .overlay(alignment: .leading) { hand }
            ColumnMenu(model: model, columns: columns)
        }
        .padding(.leading, ColumnList.inset + (selecting ? 40 : 0))
        .padding(.trailing, ColumnList.inset - ColumnList.spacing)
        .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
        .background(Color(uiColor: .systemBackground))
        .overlay(alignment: .bottom) { Divider() }
        .sensoryFeedback(.selection, trigger: lifted?.order) { _, new in new != nil }
        .onChange(of: touching) { if touching == nil, lifted != nil { drop() } }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("columnHeader")
    }

    private func title(_ column: ListColumn) -> String { column.title(recipients: model.view == "sent") }

    private func sorted(_ column: ListColumn) -> Bool { model.listPower && column.sort == model.store.settings.sortBy }

    private func label(_ column: ListColumn) -> some View {
        HStack(spacing: 3) {
            if let symbol = column.symbol {
                Image(systemName: symbol)
            } else {
                Text(title(column)).lineLimit(1)
            }
            if sorted(column) { Image(systemName: model.store.settings.sortOrder == .asc ? "chevron.up" : "chevron.down").font(.caption2.weight(.bold)) }
        }
        .font(.footnote.weight(sorted(column) ? .semibold : .medium))
        .foregroundStyle(sorted(column) ? .primary : .secondary)
    }

    private func cell(_ column: ListColumn) -> some View {
        let gap = lifted?.column == column
        return label(column)
            .opacity(gap ? 0 : 1)
            .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
            // Where the column in the hand would go.
            .background {
                if gap { RoundedRectangle(cornerRadius: Radius.control).fill(.tint.opacity(0.16)).padding(.horizontal, -Gap.xs).padding(.vertical, Gap.xxs) }
            }
            .contentShape(Rectangle())
            .hoverEffect(.highlight, isEnabled: lifted == nil)
            .gesture(press(column))
            .accessibilityElement()
            .accessibilityLabel(title(column))
            .accessibilityAddTraits(.isButton)
            .accessibilityValue(sorted(column) ? (model.store.settings.sortOrder == .asc ? String(localized: "Sorted ascending") : String(localized: "Sorted descending")) : "")
            .accessibilityAction { sort(column) }
            .accessibilityAction(named: Text("Move Left")) { step(column, -1) }
            .accessibilityAction(named: Text("Move Right")) { step(column, 1) }
    }

    /// One touch does it all: let go at once and it sorts; move and the column comes along.
    private func press(_ column: ListColumn) -> some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .named(Self.space))
            .updating($touching) { _, state, _ in state = column }
            .onChanged { value in
                if lifted == nil {
                    guard abs(value.translation.width) > 6, shown.count > 1 else { return }
                    withAnimation(.snappy(duration: 0.18)) { lifted = Lifted(column: column, x: value.location.x, order: shown) }
                }
                lifted?.x = value.location.x
                let next = target(for: column, at: value.location.x)
                if next != lifted?.order { withAnimation(.snappy(duration: 0.22)) { lifted?.order = next } }
            }
            .onEnded { value in
                if lifted != nil { drop() } else if abs(value.translation.width) <= 6, abs(value.translation.height) < 24 { sort(column) }
            }
    }

    /// The order with `column` under the finger: it goes behind every column whose middle it passed.
    private func target(for column: ListColumn, at x: CGFloat) -> [ListColumn] {
        var rest = shown.filter { $0 != column }
        var edge: CGFloat = 0
        var at = 0
        for c in rest {
            let w = widths[c] ?? 0
            if x > edge + w / 2 { at += 1 }
            edge += w + ColumnList.spacing
        }
        rest.insert(column, at: at)
        return rest
    }

    private func drop() {
        guard let lifted else { return }
        withAnimation(.snappy(duration: 0.22)) {
            if lifted.order != shown { model.setColumns(ColumnLayout.reordered(lifted.order, in: columns)) }
            self.lifted = nil
        }
    }

    /// The title in the hand, over the row.
    @ViewBuilder
    private var hand: some View {
        if let lifted {
            label(lifted.column)
                .foregroundStyle(.primary)
                .padding(.horizontal, Gap.m)
                .frame(height: 32)
                .background(Color(uiColor: .secondarySystemBackground), in: Capsule())
                .overlay { Capsule().strokeBorder(.tint, lineWidth: 1) }
                .shadow(color: .black.opacity(0.25), radius: 8, y: 3)
                .fixedSize()
                .frame(width: 0)
                .offset(x: lifted.x)
                .transition(.scale(scale: 0.9).combined(with: .opacity))
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        }
    }

    private func sort(_ column: ListColumn) {
        guard model.listPower, let by = column.sort else { return }
        model.sort(by: by, order: sorted(column) ? (model.store.settings.sortOrder == .asc ? .desc : .asc) : by.naturalOrder)
    }

    private func step(_ column: ListColumn, _ by: Int) {
        guard let i = shown.firstIndex(of: column), shown.indices.contains(i + by) else { return }
        var next = shown
        next.swapAt(i, i + by)
        model.setColumns(ColumnLayout.reordered(next, in: columns))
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
                        let start = resizeStart ?? widths[target] ?? ColumnList.standard(target)
                        resizeStart = start
                        var all = ColumnList.stored(stored)
                        // Never wider than Subject can give.
                        let room = (widths[.subject] ?? 0) - ColumnList.smallest(.subject) + (widths[target] ?? 0)
                        let wish = min(400, max(room, ColumnList.smallest(target)), start + sign * value.translation.width)
                        all[target.rawValue] = Double(max(ColumnList.smallest(target), wish))
                        stored = ColumnList.encoded(all)
                    }
                    .onEnded { _ in resizeStart = nil })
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
}

/// Which columns show: the button at the header's end.
struct ColumnMenu: View {
    let model: MailModel
    let columns: [ListColumn]
    @AppStorage(ColumnList.widthsKey) private var stored = ""

    var body: some View {
        Menu {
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
        } label: {
            Image(systemName: "slider.horizontal.3")
                .font(.footnote.weight(.medium))
                .foregroundStyle(.tint)
                .frame(width: ColumnList.trail, height: 32)
                .contentShape(Rectangle())
        }
        .hoverEffect(.highlight)
        .accessibilityLabel("Columns")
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
    /// Marks whose column has no room here.
    var beside: Set<ListColumn> = []
    @Environment(\.backgroundProminence) private var prominence

    var body: some View {
        HStack(spacing: ColumnList.spacing) {
            Circle()
                .fill(thread.isUnread ? (prominence == .increased ? .white : Color.accentColor) : .clear)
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
        case .flag: flag
        case .attachment: paperclip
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
                if beside.contains(.flag) { flag }
                if beside.contains(.attachment) { paperclip }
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

    @ViewBuilder
    private var flag: some View {
        if thread.flagged {
            if let c = thread.flagColor {
                Image(systemName: "flag.fill").font(.caption).foregroundStyle(Color(hex: FlagColors.hex(c)))
            } else {
                Image(systemName: "star.fill").font(.caption).foregroundStyle(Color.star)
            }
        }
    }

    @ViewBuilder
    private var paperclip: some View {
        if thread.hasAttachments { Image(systemName: "paperclip").font(.caption).foregroundStyle(.secondary) }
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

/// Where an open message goes in the column layout.
enum ReadingPlace: Equatable {
    /// Beside the list.
    case beside
    /// Under it.
    case below
    /// The list has all the room; the message takes its place.
    case instead
}

/// The list and the open message with a divider to drag. The list is the same view in every
/// arrangement, so it keeps its place when the window or the setting changes.
struct ReadingSplit<List: View, Reader: View>: View {
    let place: ReadingPlace
    @ViewBuilder let list: List
    @ViewBuilder let message: Reader
    @AppStorage("readingPaneShare") private var below = ReadingSplitSize.below
    @AppStorage("readingPaneShareBeside") private var beside = ReadingSplitSize.beside

    var body: some View {
        GeometryReader { geo in
            let sideways = place == .beside
            let total = sideways ? geo.size.width : geo.size.height
            let listMin = sideways ? ReadingSplitSize.listMin : 200
            let messageMin: CGFloat = sideways ? ReadingSplitSize.messageMin : 260
            let size = min(max(total * (sideways ? beside : below), listMin), max(listMin, total - messageMin))
            let layout = sideways ? AnyLayout(HStackLayout(spacing: 0)) : AnyLayout(VStackLayout(spacing: 0))
            layout {
                list.frame(width: sideways ? size : nil, height: place == .below ? size : nil)
                if place != .instead {
                    divider(sideways: sideways, total: total, listMin: listMin, messageMin: messageMin)
                    message.frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .coordinateSpace(name: "readingSplit")
        }
    }

    private func divider(sideways: Bool, total: CGFloat, listMin: CGFloat, messageMin: CGFloat) -> some View {
        func set(_ at: CGFloat) {
            let share = Double(min(max(at, listMin), max(listMin, total - messageMin)) / max(total, 1))
            if sideways { beside = share } else { below = share }
        }
        return Rectangle()
            .fill(Color(.separator))
            .frame(width: sideways ? 1 : nil, height: sideways ? nil : 1)
            .overlay {
                Capsule()
                    .fill(.tertiary)
                    .frame(width: sideways ? 5 : 44, height: sideways ? 44 : 5)
                    .frame(width: sideways ? 24 : 120, height: sideways ? 120 : 24)
                    .contentShape(Rectangle())
                    .hoverEffect(.highlight)
                    .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .named("readingSplit"))
                        .onChanged { set(sideways ? $0.location.x : $0.location.y) })
                    // Back to the usual division.
                    .onTapGesture(count: 2) {
                        withAnimation(.snappy) { if sideways { beside = ReadingSplitSize.beside } else { below = ReadingSplitSize.below } }
                    }
                    .accessibilityElement()
                    .accessibilityIdentifier("readingDivider")
                    .accessibilityLabel("Reading pane size")
                    .accessibilityValue((sideways ? beside : below).formatted(.percent.precision(.fractionLength(0))))
                    .accessibilityAdjustableAction { set(total * ((sideways ? beside : below) + ($0 == .increment ? 0.05 : -0.05))) }
            }
            .zIndex(1)
    }
}

enum ReadingSplitSize {
    static let below = 0.45
    static let beside = 0.5
    /// A table never gets narrower than its smallest columns, a message never too narrow to read.
    static let listMin = CGFloat(ColumnLayout.tableMinWidth)
    static let messageMin: CGFloat = 380
    /// Less room than this: the message takes the list's place instead.
    static let besideMin = listMin + messageMin + 1
}
