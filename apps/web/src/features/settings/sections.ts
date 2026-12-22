/**
 * The settings sections: one list for the settings navigation, the command palette and the
 * window title, so a section has the same name everywhere.
 */
import { N_ } from "../../lib/i18n";
export interface SettingsSection {
  id: string;
  label: string;
  group: "You" | "Mail" | "Rules" | "App" | "Hub";
  /** Only shown to Hub admins. */
  admin?: boolean;
  /** Extra words the command palette matches. */
  keywords?: string;
}

/** Names of the navigation groups ("group" below), translated where they are shown. */
export const SETTINGS_GROUP_NAMES = [N_("You"), N_("Mail"), N_("Rules"), N_("App"), N_("Hub")] as const;

export const SETTINGS_SECTIONS: SettingsSection[] = [
  { id: "account", label: N_("Account"), group: "You", keywords: "profile password export sign out language sprache deutsch english" },
  { id: "security", label: N_("Security"), group: "You", keywords: "two-step verification passkeys 2fa" },
  { id: "devices", label: N_("Devices"), group: "You", keywords: "phone computer sessions" },
  { id: "mailboxes", label: N_("Mailboxes"), group: "Mail", keywords: "accounts gmail outlook imap" },
  { id: "identities", label: N_("Identities & signatures"), group: "Mail", keywords: "alias from address" },
  { id: "certificates", label: N_("Digital signatures"), group: "Mail", keywords: "digital signature signatures smime s/mime p12 pfx zertifikat signatur signieren" },
  { id: "spaces", label: N_("Spaces"), group: "Mail" },
  { id: "tags", label: N_("Tags"), group: "Mail", keywords: "labels" },
  { id: "senders", label: N_("Senders"), group: "Mail", keywords: "vip blocked block unblock images always show screener screened let in contacts" },
  { id: "subscriptions", label: N_("Subscriptions"), group: "Mail", keywords: "newsletters mailing lists unsubscribe manage archive block abos abbestellen" },
  { id: "splits", label: N_("Split inbox"), group: "Mail", keywords: "tabs" },
  { id: "templates", label: N_("Templates"), group: "Mail", keywords: "snippets canned replies" },
  { id: "import-export", label: N_("Import and export"), group: "Mail", keywords: "mbox eml thunderbird takeout backup migrate move importieren exportieren" },
  { id: "out-of-office", label: N_("Out of office"), group: "Mail", keywords: "vacation away holiday automatic reply responder abwesenheit urlaub" },
  { id: "rules", label: N_("Rules"), group: "Rules", keywords: "filters conditions limits" },
  { id: "rule-activity", label: N_("Rule activity"), group: "Rules", keywords: "log undo history test simulated" },
  { id: "captured", label: N_("Captured mail"), group: "Rules", keywords: "capture kept restore eml" },
  { id: "rule-queue", label: N_("Sending queue"), group: "Rules", keywords: "redirect forward outbound retry failed" },
  { id: "rule-import", label: N_("Switching to Postern"), group: "Rules", keywords: "import gmail filters sieve thunderbird signatures export migrate" },
  { id: "notifications", label: N_("Notifications"), group: "App", keywords: "push sound quiet hours default mail app desktop options tray login people only chime bell ping replies folder" },
  { id: "appearance", label: N_("Appearance"), group: "App", keywords: "theme dark light density color" },
  { id: "reading", label: N_("Reading & sending"), group: "App", keywords: "images undo send swipe tracking links utm phishing report external recipients organisation confirm before sending bcc" },
  { id: "shortcuts", label: N_("Keyboard shortcuts"), group: "App", keywords: "keys hotkeys" },
  { id: "ai", label: N_("AI assist"), group: "App" },
  { id: "admin", label: N_("Admin"), group: "Hub", admin: true, keywords: "users invites hub updates version upgrade" },
];
