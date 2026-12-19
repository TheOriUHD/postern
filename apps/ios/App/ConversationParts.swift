import PosternKit
import SwiftUI

/// A calendar invitation in a message: Going / Maybe / Can't go (with a note, a new time or no
/// reply), repeats, conflicts, Add to Calendar, and Remove from calendar for a cancellation.
struct InviteCard: View {
    let model: MailModel
    let message: Message
    let invite: CalendarInvite
    @State private var card: InviteCardModel?

    var body: some View {
        Group {
            if let card { InviteCardBody(card: card, model: model, message: message) }
        }
        .onAppear {
            if card == nil {
                let store = model.store
                card = InviteCardModel(messageId: message.id, invite: invite, api: store.api) { try await store.run($0) }
            }
        }
    }
}

private struct InviteCardBody: View {
    @Bindable var card: InviteCardModel
    let model: MailModel
    let message: Message
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var phase
    private var invite: CalendarInvite { card.invite }

    private var when: String {
        if invite.allDay { return invite.start.formatted(.dateTime.weekday(.wide).month(.wide).day()) }
        guard let end = invite.end else { return MailDate.long(invite.start) }
        return "\(MailDate.long(invite.start)) – \(MailDate.time(end))"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    Text(invite.summary.isEmpty ? String(localized: "Invitation") : invite.summary)
                        .fontWeight(.semibold)
                        .strikethrough(invite.isCanceled)
                    Text(when).font(.subheadline).foregroundStyle(.secondary)
                    if let r = card.repeatText {
                        Label(r, systemImage: invite.recurrenceId != nil ? "calendar.badge.clock" : "repeat").font(.footnote).foregroundStyle(.secondary)
                    }
                    if let place = invite.location { Text(place).font(.footnote).foregroundStyle(.secondary).lineLimit(2) }
                    if let o = invite.organizer { Text("Organizer: \(o.displayName)").font(.footnote).foregroundStyle(.secondary) }
                    if invite.counter { Text("New time proposed").font(.footnote.weight(.semibold)).foregroundStyle(.orange) }
                }
            } icon: {
                Image(systemName: "calendar").foregroundStyle(invite.isCanceled ? AnyShapeStyle(.red) : AnyShapeStyle(.tint))
            }
            conflicts
            if invite.isCanceled {
                Text("Canceled").font(.footnote.weight(.semibold)).foregroundStyle(.red)
                if card.removed {
                    Label("Removed from your calendar", systemImage: "checkmark.circle").font(.footnote).foregroundStyle(.secondary)
                } else {
                    Button("Remove from Calendar", systemImage: "calendar.badge.minus") { Task { show(await card.removeEvent()) } }
                        .buttonStyle(.bordered)
                        .disabled(card.busy)
                }
            } else {
                if card.canAnswer {
                    HStack(spacing: 8) {
                        ForEach(InviteWords.answers, id: \.self) { value in
                            let on = card.status == value
                            Button {
                                Task { show(await card.respond(value)); await model.detail?.load() }
                            } label: {
                                Label(InviteWords.answer(value), systemImage: "checkmark")
                                    .labelStyle(AnswerLabel(chosen: on))
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.bordered)
                            .accessibilityAddTraits(on ? .isSelected : [])
                        }
                        Menu("More ways to answer", systemImage: "ellipsis") {
                            Button(card.noteShown ? "Hide Note" : "Add a Note", systemImage: "text.bubble") { card.noteShown.toggle() }
                            if !invite.isOrganizer(model.store.mailbox(message.mailboxId)?.email ?? "") {
                                Button("Propose New Time…", systemImage: "clock.arrow.2.circlepath") { card.proposing = true }
                            }
                            Toggle("Don’t Send a Response", isOn: Binding(get: { !card.sendResponse }, set: { card.sendResponse = !$0 }))
                        }
                        .labelStyle(.iconOnly)
                        .buttonStyle(.bordered)
                    }
                    .disabled(card.busy)
                    if card.noteShown {
                        TextField("Add a note", text: $card.note, prompt: Text("A note for the organizer"), axis: .vertical)
                            .lineLimit(1...4)
                            .textFieldStyle(.roundedBorder)
                    }
                    if !card.sendResponse {
                        Text("Not sent: you chose not to send a response.").font(.footnote).foregroundStyle(.secondary)
                    }
                    if card.proposing { proposeForm }
                }
                if card.inLocalCalendar {
                    Label("In your calendar", systemImage: "checkmark.circle").font(.footnote).foregroundStyle(.secondary)
                } else {
                    Button("Add to Calendar", systemImage: "calendar.badge.plus") { Task { show(await card.addToCalendar()) } }
                        .font(.subheadline)
                }
            }
            if let e = card.error { Text(e).font(.footnote).foregroundStyle(.red) }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
        .task { await card.loadConflicts() }
        .onChange(of: phase) { _, p in if p == .active { Task { await card.loadConflicts() } } }
    }

    @ViewBuilder private var conflicts: some View {
        if let c = card.conflicts, !invite.isCanceled {
            if c.isConnected {
                if let e = c.error {
                    Label(e, systemImage: "calendar.badge.exclamationmark").font(.footnote).foregroundStyle(.secondary)
                } else if c.conflicts.isEmpty {
                    Label("No conflicts", systemImage: "checkmark.circle.fill").font(.footnote).foregroundStyle(.green)
                } else {
                    Label("Conflicts with: \(c.conflicts.map(\.text).joined(separator: ", "))", systemImage: "exclamationmark.triangle.fill")
                        .font(.footnote).foregroundStyle(.orange)
                }
            }
            if card.canConnectHub || c.canConnect {
                Button("Connect Calendar", systemImage: "calendar") { connect() }.font(.footnote)
            }
        }
    }

    private var proposeForm: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Propose new time").font(.subheadline.weight(.semibold))
            DatePicker("Starts", selection: $card.proposeStart)
            DatePicker("Ends", selection: $card.proposeEnd)
            if !card.proposalValid { Text("The end has to be after the start.").font(.footnote).foregroundStyle(.red) }
            HStack {
                Button("Cancel") { card.proposing = false }
                Spacer()
                Button("Propose") { Task { show(await card.propose()); await model.detail?.load() } }
                    .buttonStyle(.borderedProminent)
                    .disabled(!card.proposalValid || card.busy)
            }
        }
        .padding(10)
        .background(Color(uiColor: .tertiarySystemBackground), in: RoundedRectangle(cornerRadius: 10))
    }

    private func show(_ text: String?) {
        if let text { model.toasts.show(text) }
    }

    private func connect() {
        guard let mb = model.store.mailbox(message.mailboxId) else { return }
        Task {
            do {
                try await MailboxGrant.open(model.store.api, mailboxId: mb.id, provider: mb.provider, email: mb.email, grants: ["calendar"], openURL: openURL)
            } catch {
                model.toasts.show(String(localized: "Couldn't connect the calendar: \(error.localizedDescription)"))
            }
        }
    }
}

/// The given answer carries a check mark.
private struct AnswerLabel: LabelStyle {
    let chosen: Bool

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 4) {
            if chosen { configuration.icon }
            configuration.title
        }
        .fontWeight(chosen ? .semibold : .regular)
    }
}

/// First mail from someone the screener hasn't been told about.
struct ScreenerBanner: View {
    let model: MailModel
    let sender: Address

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label("First mail from \(sender.email)", systemImage: "person.crop.circle.badge.questionmark")
                .fontWeight(.semibold)
            Text("Allow to let future mail into your inbox, or block to send it to Spam.")
                .font(.footnote)
                .foregroundStyle(.secondary)
            HStack(spacing: 8) {
                Button { decide("allow", String(localized: "Mail from \(sender.email) now reaches your inbox")) } label: { Text("Allow").frame(maxWidth: .infinity) }
                Button(role: .destructive) { decide("block", String(localized: "Mail from \(sender.email) now goes to Spam")) } label: { Text("Block").frame(maxWidth: .infinity) }
            }
            .buttonStyle(.bordered)
        }
        .padding(16)
        .background(.tint.opacity(0.08))
    }

    private func decide(_ decision: String, _ note: String) {
        model.act([.senderScreen(email: sender.email, decision: decision)], note: note)
    }
}
