import { I18nManager } from "react-native";

import { getLanguage } from "@/lib/i18n";

/**
 * The words of Postern+ (sign-in through the browser, the Account section, account deletion) in
 * English and German (informal "du"), as a small typed catalog next to lib/i18n; the language
 * is the one lib/i18n chose.
 *
 * `%@` stands for an argument (a date), filled in order by `plusT`.
 */
export type UiLanguage = "en" | "de";

const en = {
  // Welcome / connect
  continueWithPlus: "Continue with Postern+",
  continueWith: "Continue with",
  plusSubtitle: "We host your Hub. Sign in with your browser.",
  useOwnHub: "Use my own Hub",
  or: "or",
  waitingForBrowser: "Waiting for you to sign in in your browser…",
  settingUpMail: "Setting up your mail…",
  cancel: "Cancel",
  // Sign-in errors
  deniedTitle: "Sign-in cancelled",
  deniedDetail: "You didn't allow Postern on this device. Sign in again whenever you like.",
  notFinishedTitle: "Sign-in didn't finish",
  stateMismatchDetail: "The answer from the browser didn't match this request. Try again.",
  unknownHubDetail: "The sign-in pointed to an unknown Hub. Try again.",
  expiredDetail: "This sign-in has expired. Start again from the app.",
  offlineTitle: "Couldn't reach Postern+",
  offlineDetail: "Check your internet connection and try again.",
  timeoutDetail: "The browser didn't answer in time. Try again.",
  otherDetail: "Try again.",
  // Account section
  account: "Account",
  plan: "Plan",
  status: "Status",
  statusTrial: "Free trial until %@",
  statusActive: "Active",
  statusActiveRenews: "Active, renews on %@",
  statusPastDue: "Payment due",
  statusCanceledOn: "Ends on %@",
  statusCanceled: "Canceled",
  statusReadOnly: "Read-only",
  readOnlyNote: "Syncing is paused. Manage your account to continue.",
  memberRow: "Member of a family plan",
  manageAccount: "Manage account",
  manageAccountFootnote: "Opens your Postern+ account in the browser.",
  deleteAccount: "Delete account",
  leaveFamilyPlan: "Leave family plan",
  // Delete confirmation
  deleteOwnerTitle: "Delete your Postern+ account?",
  deleteOwnerBody:
    "Your Hub stops right away. Your mailboxes, settings and the mail stored on it are deleted, and backups are erased within 30 days. Family members lose access too. Your mail at your providers, like Gmail, isn't touched.",
  deleteOwnerButton: "Delete account",
  deleteMemberTitle: "Leave the family plan?",
  deleteMemberBody:
    "Your user on this Hub is deleted with its mailboxes and settings. The rest of the family keeps using Postern+. Your mail at your providers isn't touched.",
  deleteMemberButton: "Leave",
  // Step-up
  stepUpTitle: "Confirm it's you",
  stepUpPassword: "Enter your password to continue.",
  passwordField: "Password",
  stepUpCode: "Enter a code from your authenticator app, or finish in your browser.",
  codeField: "2FA code",
  stepUpBrowser: "Finish deleting your account in your browser.",
  confirm: "Confirm",
  continueInBrowser: "Continue in browser",
  // Done
  deletedOwnerTitle: "Account deleted",
  deletedOwnerBody: "Your Hub has stopped and everything is deleted by %@. We've emailed you a confirmation. You're now signed out.",
  deletedMemberTitle: "You left the family plan",
  deletedMemberBody: "Your user is deleted by %@. You're now signed out.",
  deleteErrorTitle: "Couldn't delete your account",
  ok: "OK",
} as const;

export type PlusCopyKey = keyof typeof en;

const de: Record<PlusCopyKey, string> = {
  continueWithPlus: "Weiter mit Postern+",
  continueWith: "Weiter mit",
  plusSubtitle: "Wir hosten deinen Hub. Melde dich im Browser an.",
  useOwnHub: "Eigenen Hub verwenden",
  or: "oder",
  waitingForBrowser: "Warte auf deine Anmeldung im Browser …",
  settingUpMail: "Deine E-Mails werden eingerichtet …",
  cancel: "Abbrechen",
  deniedTitle: "Anmeldung abgebrochen",
  deniedDetail: "Du hast Postern auf diesem Gerät nicht zugelassen. Du kannst dich jederzeit erneut anmelden.",
  notFinishedTitle: "Anmeldung nicht abgeschlossen",
  stateMismatchDetail: "Die Antwort aus dem Browser passt nicht zu dieser Anfrage. Versuch es noch einmal.",
  unknownHubDetail: "Die Anmeldung verweist auf einen unbekannten Hub. Versuch es noch einmal.",
  expiredDetail: "Diese Anmeldung ist abgelaufen. Starte sie noch einmal in der App.",
  offlineTitle: "Postern+ ist nicht erreichbar",
  offlineDetail: "Prüf deine Internetverbindung und versuch es noch einmal.",
  timeoutDetail: "Der Browser hat nicht rechtzeitig geantwortet. Versuch es noch einmal.",
  otherDetail: "Versuch es noch einmal.",
  account: "Konto",
  plan: "Tarif",
  status: "Status",
  statusTrial: "Kostenloser Testzeitraum bis %@",
  statusActive: "Aktiv",
  statusActiveRenews: "Aktiv, verlängert sich am %@",
  statusPastDue: "Zahlung ausstehend",
  statusCanceledOn: "Endet am %@",
  statusCanceled: "Gekündigt",
  statusReadOnly: "Nur lesen",
  readOnlyNote: "Die Synchronisierung ist pausiert. Verwalte dein Konto, um weiterzumachen.",
  memberRow: "Mitglied eines Familientarifs",
  manageAccount: "Konto verwalten",
  manageAccountFootnote: "Öffnet dein Postern+-Konto im Browser.",
  deleteAccount: "Konto löschen",
  leaveFamilyPlan: "Familientarif verlassen",
  deleteOwnerTitle: "Dein Postern+-Konto löschen?",
  deleteOwnerBody:
    "Dein Hub wird sofort gestoppt. Deine Postfächer, Einstellungen und die dort gespeicherten E-Mails werden gelöscht, Backups innerhalb von 30 Tagen. Auch Familienmitglieder verlieren den Zugang. Deine E-Mails bei deinen Anbietern, etwa Gmail, bleiben unberührt.",
  deleteOwnerButton: "Konto löschen",
  deleteMemberTitle: "Familientarif verlassen?",
  deleteMemberBody:
    "Dein Benutzer auf diesem Hub wird mit seinen Postfächern und Einstellungen gelöscht. Der Rest der Familie nutzt Postern+ weiter. Deine E-Mails bei deinen Anbietern bleiben unberührt.",
  deleteMemberButton: "Verlassen",
  stepUpTitle: "Bestätige, dass du es bist",
  stepUpPassword: "Gib dein Passwort ein, um fortzufahren.",
  passwordField: "Passwort",
  stepUpCode: "Gib einen Code aus deiner Authenticator-App ein oder schließ den Vorgang im Browser ab.",
  codeField: "2FA-Code",
  stepUpBrowser: "Schließ das Löschen deines Kontos im Browser ab.",
  confirm: "Bestätigen",
  continueInBrowser: "Im Browser fortfahren",
  deletedOwnerTitle: "Konto gelöscht",
  deletedOwnerBody: "Dein Hub ist gestoppt, und bis zum %@ wird alles gelöscht. Wir haben dir eine Bestätigung per E-Mail geschickt. Du bist jetzt abgemeldet.",
  deletedMemberTitle: "Du hast den Familientarif verlassen",
  deletedMemberBody: "Dein Benutzer wird bis zum %@ gelöscht. Du bist jetzt abgemeldet.",
  deleteErrorTitle: "Konto konnte nicht gelöscht werden",
  ok: "OK",
};

const CATALOG: Record<UiLanguage, Record<PlusCopyKey, string>> = { en, de };

/** The device's preferred locale ("de-DE", "en-US"), best effort. */
export function deviceLocale(): string {
  try {
    // Android reports the system locale here; Intl below covers the rest.
    const constants = (I18nManager as unknown as { getConstants?: () => { localeIdentifier?: string | null } }).getConstants?.();
    const id = constants?.localeIdentifier;
    if (id) return id.replace(/_/g, "-");
  } catch {
    /* fall back to Intl */
  }
  try {
    return Intl.DateTimeFormat().resolvedOptions().locale || "en";
  } catch {
    return "en";
  }
}

/** German when the device prefers German, else English. */
export function languageFor(locale: string): UiLanguage {
  return /^de\b/i.test(locale.trim()) ? "de" : "en";
}

/** The language the Postern+ words are shown in: the app's (lib/i18n, chosen once per launch). */
export function uiLanguage(): UiLanguage {
  return getLanguage() === "de" ? "de" : "en";
}

/** A string of the catalog in `lang` (default: the UI language), `%@` replaced by `args` in order. */
export function plusT(key: PlusCopyKey, args: readonly string[] = [], lang: UiLanguage = uiLanguage()): string {
  let i = 0;
  return CATALOG[lang][key].replace(/%@/g, () => args[i++] ?? "");
}

/** A date in the medium style of the UI language ("19 Dec 2026" / "19.12.2026"), or "" when invalid. */
export function formatPlusDate(iso: string | undefined, lang: UiLanguage = uiLanguage()): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const device = deviceLocale();
  // The device's own regional variant when it matches the UI language (en-GB, de-AT), else the language.
  const locale = languageFor(device) === lang ? device : lang;
  try {
    return new Intl.DateTimeFormat(locale, { dateStyle: "medium" }).format(d);
  } catch {
    return new Intl.DateTimeFormat(lang, { year: "numeric", month: "short", day: "numeric" }).format(d);
  }
}
