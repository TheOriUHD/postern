# Mac app: Settings parity with the web app

Every settings screen and option of the web app (`apps/web/src/features/settings`, the
`SETTINGS_SECTIONS` list), and where it lives in the native Mac app.

**Status: nothing is missing.** A few options work differently on a Mac, or don't apply there.
Each one is listed under "Done differently" or "Not applicable", with the reason. No screen falls
back to the Hub page in a sheet.

- **Where it lives.** Settings is a native `Settings` scene (Postern ▸ Settings…, ⌘,) with a
  System Settings-style sidebar and search, in 5 groups and 21 panes: the web's 20 plus This Mac.
  The rule editor and Hub administration are full pages on the web, so here they get their own
  windows.
- **Code.** `apps/mac/Postern/Settings/`. API and models are the `Settings*`, `Accounts*`,
  `Devices*`, `Rules*` and `Admin*` files in `apps/mac/PosternKit/Sources/`.
- **Tests.**
  - `PosternKit/Tests/SettingsModelTests.swift`: decoding of real Hub JSON and rule encoding.
  - `PosternKit/Tests/SettingsDevHubTests.swift`: every call end to end against a local dev Hub.
    It only accepts a loopback address.
- **Screenshots.** `apps/mac/build/screenshots/settings-*.png`.

Legend: **Done** = native and exercised against a development Hub (API-level test and/or seen
running). **Done differently** = native, but a different path than the web, with the reason.
**N/A** = does not apply to a Mac app, with the reason.

## You

### Account
| Option | Status |
|---|---|
| Name | Done |
| Sign-in email, needs the current password to change | Done |
| Change password: current, new (10+ characters), repeat; "signs out your other devices" | Done |
| Export my data (JSON, save panel) | Done |
| Sign out (this Mac) | Done |
| Delete account (password prompt, then sign out) | Done |

### Security
| Option | Status |
|---|---|
| Two-step sign-in: set up (QR, secret, 6-digit code), recovery codes (copy, "I saved them") | Done |
| Turn off two-step sign-in (password) | Done |
| Passkeys: list, remove | Done |
| Passkeys: add | **Done differently**: "Add a Passkey…" opens the Hub's Security page in the browser, and the list reloads when you come back. The reason: a WebAuthn passkey is bound to the Hub's domain (its RP ID). A native app may only create passkeys for a domain listed in its Associated Domains entitlement, backed by an `apple-app-site-association` file on that domain. Every self-hosted Hub has its own domain, which no build of the app can list. The button only shows when the Hub supports passkeys (`info.auth.passkeys`). |
| Recent activity (security events) | Done |

### Devices
| Option | Status |
|---|---|
| Signed-in devices: this Mac first, platform, last seen, IP | Done |
| Rename a device | Done |
| Sign a device out (confirm) | Done |
| Connect a device: code, QR code (CoreImage), countdown, copy link, new code | Done |
| Approve or deny a device's sign-in, with a password prompt when the Hub asks for it again (`reauth_required`) | Done, app-wide as on the web: the request arrives over the engine's WebSocket and opens a small "Sign-In Request" window wherever you are (or a notification when Postern is in the background). Deny is the default key. The Connect a Device sheet closes when the prompt appears. |

## Mail

### Mailboxes
| Option | Status |
|---|---|
| List with status, download progress, technical details | Done (polls every 5 s while open) |
| Color, sender name, notifications (default / all / VIPs / none) | Done |
| Pause / resume | Done |
| Download again (confirm) | Done |
| Update sign-in: password, JMAP token, Google/Microsoft | Done |
| Remove (confirm) | Done |
| Add a mailbox: provider tiles, address discovery, password + server settings, JMAP token, app-password help, done step with download progress, "Add another" | Done |
| Add with Google / Microsoft (OAuth) | **Done differently**, as in the desktop app: the provider's page opens in the default browser, and the app watches the mailbox list (every 3 s) until the mailbox appears. The Hub's OAuth callback is a web page on the Hub. Microsoft falls back to the device-code flow when the Hub has no browser sign-in for it. |
| Hub unreachable: plain message; manual server setup still offered | Done |

### Identities & signatures
| Option | Status |
|---|---|
| Addresses grouped by mailbox; name, reply-to (clearing it works) | Done |
| Signature: rich text editor (bold, italic, underline, link, list), Save / Revert | Done |
| Add an address (alias), make default, delete | Done |

### Digital signatures (S/MIME)

| Web feature | Mac |
| --- | --- |
| Add a .p12/.pfx file with its password; list, "Sign my messages", remove; expiry warnings | Done |
| "Signed" toggle in the composer when the From address has a certificate | Done |

### Spaces, Tags, Split inbox, Templates
| Option | Status |
|---|---|
| Spaces: add, rename, color, mailboxes, delete | Done |
| Tags: add, rename inline, color, conversation counts, delete (confirm) | Done |
| Split inbox: on/off, built-in tabs on/off, custom tabs (name + search), delete | Done |
| Templates: add, edit (name, shortcut, subject, rich body), delete | Done |

### Senders
| Option | Status |
|---|---|
| Filter (all / VIP / blocked / images / screener) with counts, search | Done |
| VIP, Blocked, Always show images, Let in / Screen out, Clear, Undo (6 s) | Done |

## Rules

| Option | Status |
|---|---|
| Rules list: on/off, order (up/down), edit, delete, summary in words, Test badge | Done |
| Alerts that need you, with Dismiss and links to the right pane | Done |
| Limits and storage: per rule/day, per mailbox/day, pause after (a minute), pause for, removed-mail retention, activity retention, time zone | Done |
| **Rule editor** (own window): name, Live / Test (with notes), mailboxes | Done |
| Conditions (When / Except when, all/any): address, text, header (with suggestions; "is present" sends no value), has attachments, size, time received (weekdays, from/to, over-midnight note), is a reply, sent automatically; unknown kinds kept as they are | Done |
| Advanced: match with a search | Done |
| Steps: archive, move, copy, trash, spam, delete (permanent, with the retention note), capture, mark read/unread, flag/unflag, add tag, category, notify, notify with a message, redirect, forward, reply, webhook; "only one step can take the message out of its folder" | Done |
| Skip the rules below this one | Done |
| Live test against recent mail (debounced), show all | Done |
| Save / Save and apply to mail I already have (simulated in Test) | Done |
| Hub field errors placed on the row ("conditions.1.value: …") | Done |
| Rule activity: per rule or all, outcome filters, undo, show older | Done (also in the editor's Activity tab) |
| Captured mail: kinds, read, put back, delete, download .eml | Done |
| Sending queue: Needs you / Not sent yet / All, stages, retry, change recipients, restore, download .eml | Done |
| Alert channels (ntfy, Discord, Gotify): save, test, remove secret | Done (under Notifications, as on the web) |

## App

### Notifications
| Option | Status |
|---|---|
| Notify me about (all / VIPs / nothing), quiet hours (start, end), sender and subject on phones | Done |
| Notifications on this Mac, sound | Done (per-device settings) |
| Banners and alerts | Done: opens System Settings ▸ Notifications |
| Notifications in this browser (web push) | **N/A**: web push is for browsers. A Mac app's notifications come from the engine through macOS. |
| Default mail app | Done: the row uses `NSWorkspace.setDefaultApplication(at:toOpenURLsWithScheme: "mailto")`. The app declares `mailto` (`CFBundleURLTypes`) and opens those links as a filled New Message. |

### Appearance, Reading & sending, Keyboard shortcuts, AI assist
| Option | Status |
|---|---|
| Theme, accent color, density, reading pane, time format | Done |
| Mark as read, pictures in messages, after archiving, split inbox (+ choose the tabs), screener, fold read messages | Done |
| Swipe left / right | Done |
| Undo send, send with, default reply | Done |
| Keep a full copy of my mail on my Hub | Done |
| Single-key shortcuts; change / remove / reset each shortcut, with a key recorder and conflict check | Done |
| AI assist: provider, model, web address, API key (kept on the Hub), show AI buttons | Done (shown when the Hub offers AI) |

### Desktop app options (the web wrapper's dialog)
| Option | Status |
|---|---|
| Opening at login | Done: This Mac ▸ Open at login (`SMAppService`, sandbox-safe) |
| Spelling | **N/A as a setting**: every Mac text view follows Edit ▸ Spelling and Grammar. |
| Menu bar / tray icon | Done: This Mac ▸ Show in the menu bar (off by default): unread count, the newest unread mail, New Message, Get New Mail. Plus This Mac ▸ Dock badge (unread in Inbox, or off). |
| Quick-compose global shortcut | Done: This Mac ▸ Quick compose shortcut (off by default; ⌃⌥⌘N, with a key recorder). Carbon `RegisterEventHotKey`, which works in the sandbox and needs no Accessibility permission; if another app holds the combination, the pane says so. |

### This Mac (Mac only)
Hub address and name, signed-in account, this Mac's device name, mail engine status and
version, changes waiting for the Hub, open at login, Dock badge, menu bar, quick compose
shortcut, sign out.

## Hub (admins)

| Option | Status |
|---|---|
| Summary in Settings: status, warnings, "Open Hub Administration…" | Done |
| **Hub Administration** (own window): status | Done |
| Your Hub: name, who may register | Done |
| People: list, reset password (shows the temporary password), enable/disable, make admin/member, delete | Done. Changing the role and deleting are beyond the web, which the Hub API supports. |
| Invites: create (email optional, role), copy link, revoke | Done |
| Google & Microsoft sign-in setup (client ID, secret, tenant, redirect URI to copy) | Done |
| Mailbox health table (owner, status, lag, messages) | Done |

## What the engine or the Hub can't do (yet)

- **The Hub must be reachable.** The engine forwards Settings calls to the Hub
  (`hub/internal/clientmode/proxy.go`). When the Hub is unreachable they answer
  `503 provider_error`, and the app says so in words. Settings can't be changed offline. Only
  `/rules/test` and `/rules/{id}/apply` run in the engine itself.
- **Passkeys.** They can't be created in the app without a per-Hub Associated Domain (see Security).
- **Locked out after 5 wrong passwords a minute** (Hub limiter). The app shows the Hub's own
  message ("Too many attempts…").
- **Reply-to.** The web can't clear Reply-to: it sends `undefined`, and the Hub only clears on
  `""`. The Mac app sends `""`. This is worth fixing in the web.
