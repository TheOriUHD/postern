import AppKit
import PosternKit
import SwiftUI

/// A calendar invitation in a message: when, where, who; Going / Maybe / Can't go with a note,
/// a new time or no reply; repeats; conflicts; Add to Calendar; for a cancellation, Remove from
/// calendar. The .ics attachment itself stays hidden.
struct InviteCardView: View {
    let message: Message
    let invite: CalendarInvite
    let model: WindowModel
    @State private var card: InviteCardModel?

    var body: some View {
        Group {
            if let card { InviteCardContent(card: card, message: message, model: model) } else { Color.clear.frame(height: 0) }
        }
        .onAppear {
            if card == nil {
                let store = model.store
                card = InviteCardModel(messageId: message.id, invite: invite, api: store.api) { try await store.run($0) }
            }
        }
    }
}

private struct InviteCardContent: View {
    @Bindable var card: InviteCardModel
    let message: Message
    let model: WindowModel
    private var invite: CalendarInvite { card.invite }

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            dateBadge
            VStack(alignment: .leading, spacing: 5) {
                HStack {
                    Text(invite.summary.isEmpty ? String(localized: "Invitation") : invite.summary).font(.headline)
                    if invite.isCanceled { chip(String(localized: "Canceled"), .red) }
                    if invite.counter { chip(String(localized: "New time proposed"), .orange) }
                }
                Text(timeText).font(.callout).foregroundStyle(.secondary)
                if let r = card.repeatText { Label(r, systemImage: invite.recurrenceId != nil ? "calendar.badge.clock" : "repeat").font(.callout).foregroundStyle(.secondary) }
                if let loc = invite.location { Label(loc, systemImage: "mappin.and.ellipse").font(.callout).foregroundStyle(.secondary) }
                if let org = invite.organizer { Text("Organizer: \(org.displayName)").font(.caption).foregroundStyle(.secondary) }
                if !invite.attendees.isEmpty {
                    let going = invite.attendees.filter { $0.status == "accepted" }.count
                    Text("\(invite.attendees.count) invited · \(going) going").font(.caption).foregroundStyle(.secondary)
                }
                conflictsRow
                if invite.isCanceled {
                    canceledActions
                } else {
                    if card.canAnswer { answers }
                    if card.noteShown { noteField }
                    if card.proposing { proposeForm }
                    if !card.inLocalCalendar {
                        Button { Task { show(await card.addToCalendar()) } } label: { Label("Add to Calendar", systemImage: "calendar.badge.plus") }
                            .buttonStyle(.link).font(.callout)
                    } else {
                        Label("In your calendar", systemImage: "checkmark.circle").font(.caption).foregroundStyle(.secondary)
                    }
                }
                if let e = card.error { Text(e).font(.callout).foregroundStyle(.red) }
            }
            Spacer(minLength: 0)
        }
        .padding(12)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("invite")
        .task { await card.loadConflicts() }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in
            Task { await card.loadConflicts() }
        }
    }

    private var dateBadge: some View {
        VStack(spacing: 0) {
            Text(invite.start.formatted(.dateTime.month(.abbreviated)).uppercased())
                .font(.system(size: 10, weight: .bold))
                .foregroundStyle(.white)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 2)
                .background(invite.isCanceled ? Color.secondary : Color.red)
            Text(invite.start.formatted(.dateTime.day()))
                .font(.system(size: 22, weight: .semibold))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 2)
        }
        .frame(width: 48)
        .background(Color(nsColor: .controlBackgroundColor))
        .clipShape(RoundedRectangle(cornerRadius: 7))
        .overlay(RoundedRectangle(cornerRadius: 7).strokeBorder(.separator))
    }

    private func chip(_ text: String, _ tint: Color) -> some View {
        Text(text).font(.caption.weight(.semibold)).foregroundStyle(tint)
            .padding(.horizontal, 6).background(Capsule().fill(tint.opacity(0.12)))
    }

    @ViewBuilder private var conflictsRow: some View {
        if let c = card.conflicts, !invite.isCanceled {
            if c.isConnected {
                if let e = c.error {
                    Label(e, systemImage: "calendar.badge.exclamationmark").font(.caption).foregroundStyle(.secondary)
                } else if c.conflicts.isEmpty {
                    Label("No conflicts", systemImage: "checkmark.circle.fill").font(.caption).foregroundStyle(.green)
                } else {
                    Label("Conflicts with: \(c.conflicts.map(\.text).joined(separator: ", "))", systemImage: "exclamationmark.triangle.fill")
                        .font(.caption).foregroundStyle(.orange)
                }
            }
            if card.canConnectHub || c.canConnect {
                Button("Connect Calendar") { connectCalendar() }
                    .buttonStyle(.link).font(.caption)
                    .help("Let Postern answer in your \(model.store.mailbox(message.mailboxId)?.providerLabel ?? "") calendar and show conflicts")
            }
        }
    }

    private var answers: some View {
        HStack(spacing: 6) {
            ForEach(InviteWords.answers, id: \.self) { a in rsvp(a) }
            Menu {
                Button(card.noteShown ? "Hide Note" : "Add a Note") { card.noteShown.toggle() }
                if !invite.isOrganizer(model.store.mailbox(message.mailboxId)?.email ?? "") {
                    Button("Propose New Time…") { card.proposing = true }
                }
                Toggle("Don't Send a Response", isOn: Binding(get: { !card.sendResponse }, set: { card.sendResponse = !$0 }))
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("More ways to answer")
            if card.busy { ProgressView().controlSize(.small) }
        }
        .padding(.top, 4)
        .disabled(card.busy)
    }

    private func rsvp(_ value: String) -> some View {
        let on = card.status == value
        return Button { Task { show(await card.respond(value)); await model.detail?.load() } } label: {
            HStack(spacing: 4) {
                if on { Image(systemName: "checkmark") }
                Text(InviteWords.answer(value))
            }
        }
        .buttonStyle(.bordered)
        .tint(on ? .accentColor : nil)
        .controlSize(.small)
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier("invite." + value)
    }

    private var noteField: some View {
        VStack(alignment: .leading, spacing: 4) {
            TextField("Add a note", text: $card.note, prompt: Text("A note for the organizer"), axis: .vertical)
                .lineLimit(1...4)
                .textFieldStyle(.roundedBorder)
            Text(card.sendResponse ? "Sent with your answer." : "Not sent: you chose not to send a response.").font(.caption).foregroundStyle(.secondary)
        }
        .frame(maxWidth: 380)
    }

    private var proposeForm: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Propose new time").font(.callout.weight(.semibold))
            DatePicker("Starts", selection: $card.proposeStart)
            DatePicker("Ends", selection: $card.proposeEnd)
            if !card.proposalValid { Text("The end has to be after the start.").font(.caption).foregroundStyle(.red) }
            HStack {
                Button("Cancel") { card.proposing = false }
                Button("Propose") { Task { show(await card.propose()); await model.detail?.load() } }
                    .buttonStyle(.borderedProminent)
                    .disabled(!card.proposalValid || card.busy)
            }
            .controlSize(.small)
        }
        .padding(8)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
        .frame(maxWidth: 380, alignment: .leading)
    }

    @ViewBuilder private var canceledActions: some View {
        if card.removed {
            Label("Removed from your calendar", systemImage: "checkmark.circle").font(.caption).foregroundStyle(.secondary)
        } else {
            Button { Task { show(await card.removeEvent()) } } label: { Label("Remove from Calendar", systemImage: "calendar.badge.minus") }
                .buttonStyle(.bordered).controlSize(.small)
                .disabled(card.busy)
                .padding(.top, 4)
        }
    }

    private func show(_ text: String?) {
        if let text { ToastCenter.shared.show(text) }
    }

    private func connectCalendar() {
        guard let mb = model.store.mailbox(message.mailboxId) else { return }
        Task {
            do {
                let r = try await model.store.api.mailboxGrant(mb.id, provider: mb.provider, email: mb.email, grants: ["calendar"])
                if let url = URL(string: r.authUrl) { NSWorkspace.shared.open(url) }
            } catch {
                ToastCenter.shared.show(String(localized: "Couldn't connect the calendar: \(error.localizedDescription)"))
            }
        }
    }

    private var timeText: String {
        if invite.allDay { return invite.start.formatted(date: .complete, time: .omitted) }
        let start = invite.start.formatted(date: .abbreviated, time: .shortened)
        guard let end = invite.end else { return start }
        let sameDay = Calendar.current.isDate(invite.start, inSameDayAs: end)
        return "\(start) – \(sameDay ? end.formatted(date: .omitted, time: .shortened) : end.formatted(date: .abbreviated, time: .shortened))"
    }
}
