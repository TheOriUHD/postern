/**
 * Postern+ strings (sign-in button, Settings → Account, deleting the account), keyed by their
 * English text like every catalog (see ../i18n.ts). German: informal "du"; "Postern+" and the
 * plan names are never translated.
 */
export const plusDe: Record<string, string> = {
  // sign-in
  "Continue with Postern+": "Weiter mit Postern+",
  "We host your Hub. Sign in with your browser.": "Wir hosten deinen Hub. Melde dich im Browser an.",
  // Settings → Account
  Plan: "Tarif",
  Status: "Status",
  "Free trial until {date}": "Kostenloser Testzeitraum bis {date}",
  "Free trial": "Kostenloser Testzeitraum",
  Active: "Aktiv",
  "Active, renews on {date}": "Aktiv, verlängert sich am {date}",
  "Payment due": "Zahlung ausstehend",
  "Ends on {date}": "Endet am {date}",
  Canceled: "Gekündigt",
  "Read-only": "Nur lesen",
  "Syncing is paused. Manage your account to continue.": "Die Synchronisierung ist pausiert. Verwalte dein Konto, um weiterzumachen.",
  "Member of a family plan": "Mitglied eines Familientarifs",
  "Manage account": "Konto verwalten",
  "Opens your Postern+ account in the browser.": "Öffnet dein Postern+-Konto im Browser.",
  "Delete account": "Konto löschen",
  "Leave family plan": "Familientarif verlassen",
  // deleting: confirmation
  "Delete your Postern+ account?": "Dein Postern+-Konto löschen?",
  "Your Hub stops right away. Your mailboxes, settings and the mail stored on it are deleted, and backups are erased within 30 days. Family members lose access too. Your mail at your providers, like Gmail, isn't touched.":
    "Dein Hub wird sofort gestoppt. Deine Postfächer, Einstellungen und die dort gespeicherten E-Mails werden gelöscht, Backups innerhalb von 30 Tagen. Auch Familienmitglieder verlieren den Zugang. Deine E-Mails bei deinen Anbietern, etwa Gmail, bleiben unberührt.",
  "Leave the family plan?": "Familientarif verlassen?",
  "Your user on this Hub is deleted with its mailboxes and settings. The rest of the family keeps using Postern+. Your mail at your providers isn't touched.":
    "Dein Benutzer auf diesem Hub wird mit seinen Postfächern und Einstellungen gelöscht. Der Rest der Familie nutzt Postern+ weiter. Deine E-Mails bei deinen Anbietern bleiben unberührt.",
  Leave: "Verlassen",
  // deleting: step-up
  "Confirm it's you": "Bestätige, dass du es bist",
  "Enter your password to continue.": "Gib dein Passwort ein, um fortzufahren.",
  Password: "Passwort",
  "Enter a code from your authenticator app, or finish in your browser.": "Gib einen Code aus deiner Authenticator-App ein oder schließ den Vorgang im Browser ab.",
  "2FA code": "2FA-Code",
  "Finish deleting your account in your browser.": "Schließ das Löschen deines Kontos im Browser ab.",
  Confirm: "Bestätigen",
  "Continue in browser": "Im Browser fortfahren",
  Cancel: "Abbrechen",
  // deleting: done / failed
  "Account deleted": "Konto gelöscht",
  "Your Hub has stopped and everything is deleted by {date}. We've emailed you a confirmation. You're now signed out.":
    "Dein Hub ist gestoppt, und bis zum {date} wird alles gelöscht. Wir haben dir eine Bestätigung per E-Mail geschickt. Du bist jetzt abgemeldet.",
  "You left the family plan": "Du hast den Familientarif verlassen",
  "Your user is deleted by {date}. You're now signed out.": "Dein Benutzer wird bis zum {date} gelöscht. Du bist jetzt abgemeldet.",
  "Couldn't delete your account": "Konto konnte nicht gelöscht werden",
  Done: "Fertig",
  "Try again": "Versuch es noch einmal",
  or: "oder",
};
