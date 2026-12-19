---
description: Answer calendar invitations in Postern with Going, Maybe or Can't go, add a note, propose a new time, see conflicts, and keep your Google or Outlook calendar up to date.
sidebar: Calendar invitations
---

# Calendar invitations

When a message carries a calendar invitation, Postern shows it as a card above the message: the
title, when and where, the organizer and who else is invited. The `.ics` attachment that carries
it is not shown separately.

## Answering

Choose **Going**, **Maybe** or **Can't go**. A short note confirms it, for example "Answered:
Going", and adds "Updated your calendar" when Postern also changed the event in your calendar
(see [Your calendar](#your-calendar)).

Under the buttons:

| Option | What it does |
|---|---|
| **Add a note** | A short text that goes to the organizer with your answer. |
| **Propose new time** | Pick a new start and end (they start out as the invitation's). The organizer gets your proposal; your answer is **Maybe**, or **Can't go** if you choose so. |
| **Don't send a response** | Records your answer (and changes your calendar) without telling the organizer. |

The answer goes to the organizer from the address that received the invitation. If you organised
the event yourself, nothing is sent.

### Repeating events

A repeating event shows **Repeats** with a short summary such as "Every week". Answering it answers
the whole series. When the organizer sends an invitation for one date only, the card says **One
occurrence**, and your answer is about that date alone.

### Cancelled events

When the organizer cancels, the card says **Canceled**. **Remove from calendar** takes the event out
of your calendar. Nothing is sent to the organizer.

## Your calendar

Postern is not a calendar app, but for Gmail, Google Workspace and Outlook mailboxes it can work
with the calendar that belongs to the mailbox:

- **Your answer shows in Google Calendar or Outlook.** Postern answers in the calendar itself, as
  if you had clicked there, and the calendar tells the organizer. An invitation that isn't in
  your Google Calendar yet is added when you say **Going** or **Maybe**.
- **Conflicts.** Under the buttons the card says **Conflicts with:** and the events at the same
  time, or **No conflicts**. It also lists your other events that day.
- **Propose new time** in Outlook goes through Outlook, so the organizer can accept it there with
  one click. Google Calendar has no such function: Postern sends the proposal as a standard
  calendar message, which Outlook, Apple Calendar and Google Calendar understand.

For this, the mailbox must allow Postern to use its calendar. If it doesn't yet, the card shows
**Connect calendar**. It opens Google's or Microsoft's sign-in page, which asks for calendar access
in addition to mail; after you agree, you're back in Postern. Mail keeps working either way: without
calendar access, Postern answers by email, as any mail app does, and your calendar shows your
answer once it has received it.

Mailboxes that are not Google or Microsoft (IMAP, Fastmail and other JMAP providers) always answer
by email. The Mac, iPhone and iPad apps check conflicts in the calendars on the device instead.

## Add to Calendar

**Add to Calendar** puts the event in a calendar on your device:

| App | What happens |
|---|---|
| Mac, iPhone, iPad | Postern asks for access to your calendars once, then adds the event to your default calendar, repeating if the invitation repeats. **Remove from calendar** on a cancelled event also removes the event added this way. |
| Web | Downloads `invite.ics`. Open it with your calendar app. |
| Windows | Opens the invitation in your default calendar app. |

## For administrators

**Connect calendar** asks Google or Microsoft for one more permission: Google Calendar
(`calendar.events`) or the Outlook calendar (`Calendars.ReadWrite`). Hubs that use their own Google
or Microsoft app registration must allow these scopes there first; see
[Gmail](../providers/gmail.md#optional-calendar-and-mailbox-settings) and
[Microsoft](../providers/microsoft.md#3-add-the-permissions). Without them, the sign-in page
refuses the request and Postern keeps answering by email.
