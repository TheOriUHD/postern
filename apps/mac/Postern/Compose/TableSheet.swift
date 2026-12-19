import PosternKit
import SwiftUI

/// The table sheet's start: a new table, or the selected one.
struct TableDraft: Identifiable {
    let id = UUID()
    var cells: [[String]]
    var header: Bool
    /// The table being edited; cells left as they were keep their formatting.
    var original: [[TableAttachment.Cell]] = []

    @MainActor
    init(editing table: TableAttachment?) {
        // Merged cells don't fit the grid: a new table then.
        if let rows = table?.rows, let width = rows.first?.count, width > 0,
           rows.allSatisfy({ $0.count == width && $0.allSatisfy { $0.colspan == 1 && $0.rowspan == 1 } }) {
            original = rows
            cells = rows.map { $0.map(\.text) }
            header = rows[0].allSatisfy(\.isHeader)
        } else {
            cells = Array(repeating: Array(repeating: "", count: 3), count: 3)
            header = false
        }
    }

    var table: TableAttachment {
        TableAttachment(rows: cells.enumerated().map { r, row in
            row.enumerated().map { c, text in
                let isHeader = header && r == 0
                if r < original.count, c < original[r].count, original[r][c].text == text {
                    var cell = original[r][c]
                    cell.isHeader = isHeader
                    return cell
                }
                return TableAttachment.Cell(html: RichTextHTML.escapeText(text), isHeader: isHeader)
            }
        })
    }
}

/// Rows, columns and the cells' text of a table to insert.
struct TableSheet: View {
    @State var draft: TableDraft
    let insert: (TableAttachment) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 16) {
                Stepper(value: Binding(get: { draft.cells.count }, set: setRows), in: 1...30) {
                    Text("Rows: \(draft.cells.count)").monospacedDigit()
                }
                Stepper(value: Binding(get: { draft.cells.first?.count ?? 1 }, set: setColumns), in: 1...10) {
                    Text("Columns: \(draft.cells.first?.count ?? 1)").monospacedDigit()
                }
                Toggle("Header Row", isOn: $draft.header)
            }
            ScrollView([.horizontal, .vertical]) {
                Grid(horizontalSpacing: 4, verticalSpacing: 4) {
                    ForEach(draft.cells.indices, id: \.self) { r in
                        GridRow {
                            ForEach(draft.cells[r].indices, id: \.self) { c in
                                TextField("", text: cell(r, c))
                                    .textFieldStyle(.roundedBorder)
                                    .fontWeight(draft.header && r == 0 ? .semibold : .regular)
                                    .frame(width: 120)
                            }
                        }
                    }
                }
                .padding(2)
            }
            .frame(height: 200)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button("Insert Table") {
                    insert(draft.table)
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
            }
        }
        .padding(16)
        .frame(width: 460)
    }

    // Safe while rows or columns are being taken away.
    private func cell(_ r: Int, _ c: Int) -> Binding<String> {
        Binding(get: { r < draft.cells.count && c < draft.cells[r].count ? draft.cells[r][c] : "" },
                set: { if r < draft.cells.count && c < draft.cells[r].count { draft.cells[r][c] = $0 } })
    }

    private func setRows(_ n: Int) {
        let width = draft.cells.first?.count ?? 1
        while draft.cells.count < n { draft.cells.append(Array(repeating: "", count: width)) }
        if draft.cells.count > n { draft.cells.removeLast(draft.cells.count - n) }
    }

    private func setColumns(_ n: Int) {
        for r in draft.cells.indices {
            while draft.cells[r].count < n { draft.cells[r].append("") }
            if draft.cells[r].count > n { draft.cells[r].removeLast(draft.cells[r].count - n) }
        }
    }
}
