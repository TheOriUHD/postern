import { app } from "electron";

/**
 * The few words the desktop shell shows itself (app menu, tray, dock menu).
 * English text is the key; everything else is the web app's own and follows
 * its language setting. The shell follows the system language, because the
 * menu exists before any account is loaded. Standard roles (Cut, Copy, Quit…)
 * are translated by Electron itself.
 */
const DE: Record<string, string> = {
  "Check for Updates…": "Nach Updates suchen …",
  "Desktop App Options…": "Optionen der Desktop-App …",
  "Default Mail App": "Standard-Mail-App",
  "Use a Different Hub…": "Anderen Hub verwenden …",
  "Settings…": "Einstellungen …",
  "Settings": "Einstellungen",
  "File": "Ablage",
  "New Message": "Neue E-Mail",
  "New Window": "Neues Fenster",
  "Print…": "Drucken …",
  "Edit": "Bearbeiten",
  "Find": "Suchen",
  "Search Mail": "Mails durchsuchen",
  "Find on Page…": "Auf der Seite suchen …",
  "Find Next": "Nächster Treffer",
  "Find Previous": "Vorheriger Treffer",
  "Speech": "Sprachausgabe",
  "View": "Darstellung",
  "Command Palette…": "Befehlspalette …",
  "Show or Hide Sidebar": "Seitenleiste ein- oder ausblenden",
  "Actual Size": "Originalgröße",
  "Zoom In": "Vergrößern",
  "Zoom Out": "Verkleinern",
  "Go": "Gehe zu",
  "Back": "Zurück",
  "Forward": "Vorwärts",
  "Inbox": "Posteingang",
  "Next Conversation": "Nächste Unterhaltung",
  "Previous Conversation": "Vorherige Unterhaltung",
  "Message": "Nachricht",
  "Reply": "Antworten",
  "Reply All": "Allen antworten",
  "Main Window": "Hauptfenster",
  "Postern Documentation": "Postern-Dokumentation",
  "Setting Up a Hub": "Einen Hub einrichten",
  "Report an Issue": "Problem melden",
  "Open Log Folder": "Protokollordner öffnen",
  "Not connected": "Nicht verbunden",
  "No unread mail": "Keine ungelesenen Mails",
  "Show Postern": "Postern anzeigen",
  "Quit Postern": "Postern beenden",
  "Restart to Update to {version}": "Neu starten, um auf {version} zu aktualisieren",
  "Postern: {n} unread": "Postern: {n} ungelesen",
  "{n} unread": "{n} ungelesen",
};

export function shellLanguage(): "de" | "en" {
  const l = (process.env.POSTERN_LANG || app.getLocale() || "en").toLowerCase();
  return l.startsWith("de") ? "de" : "en";
}

/** Translates a shell label; `{name}` placeholders are filled from `vars`. */
export function tr(en: string, vars?: Record<string, string | number>): string {
  let s = shellLanguage() === "de" ? (DE[en] ?? en) : en;
  if (vars) for (const [k, v] of Object.entries(vars)) s = s.split(`{${k}}`).join(String(v));
  return s;
}

/** Test hook: the keys a German menu needs. */
export const DESKTOP_DE_KEYS: readonly string[] = Object.keys(DE);
