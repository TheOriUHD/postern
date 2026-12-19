import PosternKit
import SwiftUI

/// A calendar invitation in a message, with the answer.
struct InviteCard: View {
    let model: MailModel
    let message: Message
    let invite: CalendarInvite
    /// What was just tapped, until the message says so itself.
    @State private var chosen: String?

    private static let answers = [("accepted", String(localized: "Accept")), ("tentative", String(localized: "Maybe")), ("declined", String(localized: "Decline"))]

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
                    if let place = invite.location { Text(place).font(.footnote).foregroundStyle(.secondary).lineLimit(2) }
                    if let o = invite.organizer { Text("Organizer: \(o.displayName)").font(.footnote).foregroundStyle(.secondary) }
                }
            } icon: {
                Image(systemName: "calendar").foregroundStyle(invite.isCanceled ? AnyShapeStyle(.red) : AnyShapeStyle(.tint))
            }
            if invite.isCanceled {
                Text("This event was canceled.").font(.footnote).foregroundStyle(.red)
            } else if invite.canRespond {
                HStack(spacing: 8) {
                    ForEach(Self.answers, id: \.0) { value, title in
                        let on = (chosen ?? invite.myStatus) == value
                        Button {
                            respond(value, title)
                        } label: {
                            Label(title, systemImage: "checkmark")
                                .labelStyle(AnswerLabel(chosen: on))
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.bordered)
                        .accessibilityAddTraits(on ? .isSelected : [])
                    }
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(uiColor: .secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14))
    }

    private func respond(_ value: String, _ title: String) {
        chosen = value
        Task {
            do {
                try await model.store.perform([.inviteRespond(messageId: message.id, response: value)])
                model.toasts.show(String(localized: "Replied “\(title)”"))
            } catch {
                chosen = nil
                model.toasts.show(String(localized: "Your reply couldn’t be sent: \(error.localizedDescription)"))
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
