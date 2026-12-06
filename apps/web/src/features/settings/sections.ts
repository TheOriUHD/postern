/**
 * The settings sections: one list for the settings navigation, the command palette and the
 * window title, so a section has the same name everywhere.
 */
export interface SettingsSection {
  id: string;
  label: string;
  group: "You" | "Mail" | "Rules" | "App" | "Hub";
  /** Only shown to Hub admins. */
  admin?: boolean;
  /** Extra words the command palette matches. */
  keywords?: string;
}

export const SETTINGS_SECTIONS: SettingsSection[] = [
  { id: "account", label: "Account", group: "You", keywords: "profile password export sign out" },
  { id: "security", label: "Security", group: "You", keywords: "two-step verification passkeys 2fa" },
  { id: "devices", label: "Devices", group: "You", keywords: "phone computer sessions" },
  { id: "mailboxes", label: "Mailboxes", group: "Mail", keywords: "accounts gmail outlook imap" },
  { id: "identities", label: "Identities & signatures", group: "Mail", keywords: "alias from address" },
  { id: "spaces", label: "Spaces", group: "Mail" },
  { id: "tags", label: "Tags", group: "Mail", keywords: "labels" },
  { id: "senders", label: "Senders", group: "Mail", keywords: "vip blocked block unblock images always show screener screened let in contacts" },
  { id: "splits", label: "Split inbox", group: "Mail", keywords: "tabs" },
  { id: "templates", label: "Templates", group: "Mail", keywords: "snippets canned replies" },
  { id: "rules", label: "Rules", group: "Rules", keywords: "filters conditions limits" },
  { id: "rule-activity", label: "Rule activity", group: "Rules", keywords: "log undo history test simulated" },
  { id: "captured", label: "Captured mail", group: "Rules", keywords: "capture kept restore eml" },
  { id: "rule-queue", label: "Sending queue", group: "Rules", keywords: "redirect forward outbound retry failed" },
  { id: "notifications", label: "Notifications", group: "App", keywords: "push sound quiet hours default mail app desktop options tray login" },
  { id: "appearance", label: "Appearance", group: "App", keywords: "theme dark light density color" },
  { id: "reading", label: "Reading & sending", group: "App", keywords: "images undo send swipe" },
  { id: "shortcuts", label: "Keyboard shortcuts", group: "App", keywords: "keys hotkeys" },
  { id: "ai", label: "AI assist", group: "App" },
  { id: "admin", label: "Admin", group: "Hub", admin: true, keywords: "users invites hub updates version upgrade" },
];
