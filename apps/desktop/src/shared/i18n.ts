/**
 * Every text the desktop app shows itself (menus, tray, dialogs, notifications, its own pages).
 * The English text is the key; everything else is the web app's own. Standard menu roles need a
 * label too: Electron's built-in ones are English only.
 *
 * No imports: used by the main process, the app's own pages and `node --test`. Each side says
 * where the language comes from (main/i18n.ts, renderer/local-api.ts); without that it is English.
 * test/i18n.test.mjs fails when a text has no German entry here.
 */
export type ShellLanguage = "de" | "en";

export const DE: Readonly<Record<string, string>> = {
  // ── menus, tray, dock ──
  "Check for Updates…": "Nach Updates suchen …",
  "Desktop App Options…": "Optionen der Desktop-App …",
  "Desktop App Options": "Optionen der Desktop-App",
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
  "Start Speaking": "Vorlesen starten",
  "Stop Speaking": "Vorlesen beenden",
  "View": "Darstellung",
  "Command Palette…": "Befehlspalette …",
  "Show or Hide Sidebar": "Seitenleiste ein- oder ausblenden",
  "Actual Size": "Originalgröße",
  "Zoom In": "Vergrößern",
  "Zoom Out": "Verkleinern",
  "Toggle Full Screen": "Vollbild ein- oder ausschalten",
  "Reload": "Neu laden",
  "Toggle Developer Tools": "Entwicklerwerkzeuge ein- oder ausblenden",
  "Go": "Gehe zu",
  "Back": "Zurück",
  "Forward": "Vorwärts",
  "message|Forward": "Weiterleiten",
  "Inbox": "Posteingang",
  "Next Conversation": "Nächste Unterhaltung",
  "Previous Conversation": "Vorherige Unterhaltung",
  "Message": "Nachricht",
  "Reply": "Antworten",
  "Reply All": "Allen antworten",
  "Window": "Fenster",
  "Minimize": "Im Dock ablegen",
  "window|Minimize": "Minimieren",
  "Zoom": "Zoomen",
  "Bring All to Front": "Alle nach vorne bringen",
  "Close Window": "Fenster schließen",
  "Main Window": "Hauptfenster",
  "Help": "Hilfe",
  "Postern Documentation": "Postern-Dokumentation",
  "Setting Up a Hub": "Einen Hub einrichten",
  "Report an Issue": "Problem melden",
  "Open Log Folder": "Protokollordner öffnen",
  "About Postern": "Über Postern",
  "Services": "Dienste",
  "Hide Postern": "Postern ausblenden",
  "Hide Others": "Andere ausblenden",
  "Show All": "Alle einblenden",
  "Quit Postern": "Postern beenden",
  "Undo": "Widerrufen",
  "Redo": "Wiederholen",
  "Cut": "Ausschneiden",
  "Copy": "Kopieren",
  "Paste": "Einsetzen",
  "Paste and Match Style": "Ohne Formatierung einsetzen",
  "Delete": "Löschen",
  "Select All": "Alles auswählen",
  "Not connected": "Nicht verbunden",
  "No unread mail": "Keine ungelesenen Mails",
  "Show Postern": "Postern anzeigen",
  "Restart to Update to {version}": "Neu starten, um auf {version} zu aktualisieren",
  "Postern: {n} unread": "Postern: {n} ungelesen",
  "{n} unread": "{n} ungelesen",
  "Postern is free software. See the project page for its license.": "Postern ist freie Software. Die Lizenz steht auf der Projektseite.",

  // ── context menu ──
  "No suggestions": "Keine Vorschläge",
  "Add to Dictionary": "Zum Wörterbuch hinzufügen",
  "New Message to {to}": "Neue E-Mail an {to}",
  "Copy Email Address": "E-Mail-Adresse kopieren",
  "Open Link in Browser": "Link im Browser öffnen",
  "Copy Link Address": "Link-Adresse kopieren",
  "Copy Image": "Bild kopieren",
  "Save Image As…": "Bild speichern unter …",
  "Spelling Languages": "Sprachen der Rechtschreibprüfung",
  "Look Up “{text}”": "„{text}“ nachschlagen",
  "Inspect Element": "Element untersuchen",

  // ── buttons ──
  "Cancel": "Abbrechen",
  "OK": "OK",
  "Later": "Später",
  "Keep": "Behalten",
  "Remove": "Entfernen",
  "Remove…": "Entfernen …",
  "Remove Copy": "Kopie entfernen",
  "Leave": "Verlassen",
  "Stay": "Bleiben",
  "Wait": "Warten",
  "Open Download Page": "Download-Seite öffnen",
  "Restart Now": "Jetzt neu starten",
  "Try again": "Erneut versuchen",
  "Details": "Details",

  // ── windows ──
  "Leave without saving?": "Verlassen, ohne zu speichern?",
  "Something on this page isn't saved yet.": "Auf dieser Seite ist noch etwas nicht gespeichert.",
  "This window had a problem and was reloaded.": "Dieses Fenster hatte ein Problem und wurde neu geladen.",
  "This window isn't responding": "Dieses Fenster reagiert nicht",
  "You can wait for it, or reload it. Reloading may lose text that wasn't saved yet.": "Du kannst warten oder es neu laden. Beim Neuladen kann noch nicht gespeicherter Text verloren gehen.",
  "Your Hub on this computer isn't answering": "Dein Hub auf diesem Computer antwortet nicht",
  "It usually comes back on its own within a few seconds.": "Meist ist er nach ein paar Sekunden von selbst wieder da.",
  "Your Hub isn't answering": "Dein Hub antwortet nicht",
  "The server in front of your Hub answered, but your Hub didn't. It may be stopped or restarting.": "Der Server vor deinem Hub hat geantwortet, dein Hub aber nicht. Vielleicht ist er angehalten oder startet neu.",
  "Your Hub on this computer stopped": "Dein Hub auf diesem Computer wurde beendet",
  "It stopped several times in a row, so it won't start again on its own. Try again; if this keeps happening, the log folder has the details.":
    "Er wurde mehrmals nacheinander beendet und startet deshalb nicht mehr von selbst. Versuche es erneut. Wenn das öfter passiert, stehen die Details im Protokollordner.",

  // ── starting and connecting ──
  "Connecting to {hub}…": "Verbindung zu {hub} wird aufgebaut …",
  "Connecting to your Hub…": "Verbindung zu deinem Hub wird aufgebaut …",
  "Starting your Hub on this computer…": "Dein Hub auf diesem Computer wird gestartet …",
  "Starting Postern…": "Postern wird gestartet …",
  "Your Hub is taking a while to answer…": "Dein Hub braucht etwas länger für die Antwort …",
  "This is taking longer than usual…": "Das dauert länger als sonst …",
  "Postern is restarting…": "Postern startet neu …",
  "This only takes a moment. Nothing you wrote is lost.": "Das dauert nur einen Moment. Nichts, was du geschrieben hast, geht verloren.",
  "Your Hub on this computer is restarting…": "Dein Hub auf diesem Computer startet neu …",
  "Opening {name}…": "{name} wird geöffnet …",
  "Getting your mail on this computer ready.": "Deine Mails auf diesem Computer werden vorbereitet.",
  "Getting your mail on this computer ready…": "Deine Mails auf diesem Computer werden vorbereitet …",
  "Sign in to {name}": "Bei {name} anmelden",
  "Sign in to your Hub": "Bei deinem Hub anmelden",
  "Opening the sign-in window…": "Das Anmeldefenster wird geöffnet …",
  "Use the sign-in window. Confirm your email for Cloudflare Access first, then sign in to your Hub as usual.":
    "Nutze das Anmeldefenster. Bestätige zuerst deine E-Mail-Adresse für Cloudflare Access und melde dich dann wie gewohnt bei deinem Hub an.",
  "Use the sign-in window. Your password or single sign-on works as usual.": "Nutze das Anmeldefenster. Passwort und Single Sign-on funktionieren wie gewohnt.",
  "Passkeys work here too.": "Passkeys funktionieren hier auch.",
  "If a passkey prompt doesn't appear in that window, sign in with your password or single sign-on instead.":
    "Wenn in diesem Fenster keine Passkey-Abfrage erscheint, melde dich mit Passwort oder Single Sign-on an.",
  "Finishing sign-in…": "Anmeldung wird abgeschlossen …",
  "Just a moment.": "Einen Moment.",
  "Signed in": "Angemeldet",
  "This computer": "Dieser Computer",
  "Postern on {name}": "Postern auf {name}",
  "attachment": "Anhang",

  // ── start-up failures ──
  "This computer's disk is full": "Der Speicher dieses Computers ist voll",
  "Postern needs free space for the mail it keeps on this computer. Free up some space, then try again.":
    "Postern braucht freien Speicher für die Mails auf diesem Computer. Gib etwas Platz frei und versuche es erneut.",
  "The mail kept on this computer is damaged": "Die Mails auf diesem Computer sind beschädigt",
  "Postern can't open its copy of your mail. Your mail itself is safe with your mail provider. Choose “Use a different Hub”, remove this Hub from the list and connect again to download a fresh copy.":
    "Postern kann seine Kopie deiner Mails nicht öffnen. Die Mails selbst liegen sicher bei deinem Anbieter. Wähle „Anderen Hub verwenden“, entferne diesen Hub aus der Liste und verbinde dich neu, um eine frische Kopie zu laden.",
  "Postern couldn't start": "Postern konnte nicht starten",
  "Another copy of Postern may still be running on this computer. Quit it (or restart this computer), then try again.":
    "Vielleicht läuft Postern auf diesem Computer noch ein zweites Mal. Beende es (oder starte den Computer neu) und versuche es erneut.",
  "{hub} couldn't be checked": "{hub} konnte nicht geprüft werden",
  "Your Hub couldn't be checked": "Dein Hub konnte nicht geprüft werden",
  "Its certificate isn't trusted on this computer (self-signed, expired or for another name). Postern never skips that check.":
    "Diesem Computer ist sein Zertifikat nicht vertrauenswürdig (selbst signiert, abgelaufen oder für einen anderen Namen). Postern überspringt diese Prüfung nie.",
  "Postern couldn't reach {hub}": "Postern konnte {hub} nicht erreichen",
  "Postern couldn't reach your Hub": "Postern konnte deinen Hub nicht erreichen",
  "The first start on this computer needs your Hub. Check that you're online — and on your VPN or Tailscale, if your Hub needs it — then try again.":
    "Beim ersten Start auf diesem Computer wird dein Hub gebraucht. Prüfe, ob du online bist und, falls nötig, im VPN oder Tailscale. Versuche es dann erneut.",
  "Postern can't use its folder on this computer": "Postern kann seinen Ordner auf diesem Computer nicht nutzen",
  "It isn't allowed to read or write the files it keeps there. The log folder has the exact file and reason.":
    "Postern darf die Dateien dort nicht lesen oder schreiben. Die genaue Datei und der Grund stehen im Protokollordner.",
  "This copy of Postern can't keep mail on this computer": "Diese Version von Postern kann keine Mails auf diesem Computer speichern",
  "Choose “Don't keep mail on this computer” to use your Hub's web app instead.": "Wähle „Keine Mails auf diesem Computer speichern“, um stattdessen die Web-App deines Hubs zu nutzen.",
  "Postern is incomplete": "Postern ist unvollständig",
  "A part of the app is missing. Install Postern again.": "Ein Teil der App fehlt. Installiere Postern neu.",
  "This computer blocked Postern": "Dieser Computer hat Postern blockiert",
  "A part of the app wasn't allowed to run. Install Postern again; on a Mac, open it once from the Applications folder and allow it.":
    "Ein Teil der App durfte nicht starten. Installiere Postern neu. Auf einem Mac öffne es einmal aus dem Programme-Ordner und erlaube es.",
  "Postern is taking too long to start": "Postern braucht zu lange zum Starten",
  "It wasn't ready after {seconds} seconds. Try again; if this keeps happening, the log folder has the details.":
    "Nach {seconds} Sekunden war es noch nicht bereit. Versuche es erneut. Wenn das öfter passiert, stehen die Details im Protokollordner.",
  "Postern keeps stopping": "Postern wird immer wieder beendet",
  "It stopped several times in a row, so it won't try again on its own. Try again; if this keeps happening, the log folder has the details.":
    "Es wurde mehrmals nacheinander beendet und versucht es deshalb nicht mehr von selbst. Versuche es erneut. Wenn das öfter passiert, stehen die Details im Protokollordner.",
  "Something stopped it while it was starting. Try again; if this keeps happening, the log folder has the details.":
    "Etwas hat den Start abgebrochen. Versuche es erneut. Wenn das öfter passiert, stehen die Details im Protokollordner.",
  "The Hub on this computer didn't start": "Der Hub auf diesem Computer konnte nicht starten",
  "Try again; if this keeps happening, the log folder has the details.": "Versuche es erneut. Wenn das öfter passiert, stehen die Details im Protokollordner.",

  // ── signed out, removing data ──
  "You were signed out of {name}": "Du wurdest von {name} abgemeldet",
  "Your Hub ended this computer's session, so the mail kept on this computer was removed. Sign in again to get it back.":
    "Dein Hub hat die Sitzung dieses Computers beendet. Deshalb wurden die Mails auf diesem Computer entfernt. Melde dich wieder an, um sie zurückzubekommen.",
  "Signed out of {name}": "Von {name} abgemeldet",
  "The mail kept on this computer was removed. Sign in again whenever you like.": "Die Mails auf diesem Computer wurden entfernt. Melde dich jederzeit wieder an.",
  "This computer isn't signed in anymore.": "Dieser Computer ist nicht mehr angemeldet.",
  "Your saved sign-in couldn't be read": "Deine gespeicherte Anmeldung konnte nicht gelesen werden",
  "This computer's key storage didn't let Postern open it (this can happen after an update, or if you chose “Deny”). Sign in to {name} again.":
    "Der Schlüsselspeicher dieses Computers hat Postern den Zugriff verweigert. Das kann nach einem Update passieren oder wenn du „Ablehnen“ gewählt hast. Melde dich wieder bei {name} an.",
  "Sign in to write to {to}": "Melde dich an, um an {to} zu schreiben",
  "Sign in to write your message": "Melde dich an, um deine E-Mail zu schreiben",
  "Postern opens a new message as soon as you're connected.": "Postern öffnet eine neue E-Mail, sobald du verbunden bist.",
  "Remove {name} from this computer?": "{name} von diesem Computer entfernen?",
  "This signs this computer out of {name} and deletes the mail kept on this computer for it ({size}).":
    "Dadurch wird dieser Computer von {name} abgemeldet, und die hier gespeicherten Mails dazu werden gelöscht ({size}).",
  "This signs this computer out of {name}.": "Dadurch wird dieser Computer von {name} abgemeldet.",
  "This deletes the mail kept on this computer for it ({size}).": "Dadurch werden die hier gespeicherten Mails dazu gelöscht ({size}).",
  "Anything not yet sent from this computer, such as messages written while offline, is lost.":
    "Was von diesem Computer noch nicht gesendet wurde, etwa offline geschriebene Mails, geht verloren.",
  "Your mail stays with your mail provider and on your other devices.": "Deine Mails bleiben bei deinem Anbieter und auf deinen anderen Geräten.",
  "Remove the mail kept on this computer?": "Mails auf diesem Computer entfernen?",
  "You're now using {name} without keeping mail on this computer. The copy from before ({size}) is still here. Anything in it not yet sent from this computer, such as messages written while offline, is lost. Your mail stays with your mail provider either way.":
    "Du nutzt {name} jetzt, ohne Mails auf diesem Computer zu speichern. Die alte Kopie ({size}) ist noch da. Was daraus noch nicht gesendet wurde, etwa offline geschriebene Mails, geht beim Entfernen verloren. Deine Mails bleiben in jedem Fall bei deinem Anbieter.",
  "Remove the mail kept on this computer for {name}?": "Mails zu {name} auf diesem Computer entfernen?",
  "This frees {size}. Anything not yet sent from this computer, such as messages written while offline, is lost. Your mail stays with your mail provider and on your other devices; Postern downloads it again if you connect to {name} this way later.":
    "Das gibt {size} frei. Was von diesem Computer noch nicht gesendet wurde, etwa offline geschriebene Mails, geht verloren. Deine Mails bleiben bei deinem Anbieter und auf deinen anderen Geräten. Postern lädt sie erneut, wenn du dich später wieder so mit {name} verbindest.",
  "The mail kept on this computer for {name} couldn't be deleted": "Die Mails zu {name} auf diesem Computer konnten nicht gelöscht werden",
  "This computer is signed out of it. Quit Postern, open it again and remove the Hub once more; the log folder has the details.":
    "Dieser Computer ist davon abgemeldet. Beende Postern, öffne es wieder und entferne den Hub noch einmal. Die Details stehen im Protokollordner.",
  "No Hub chosen yet": "Noch kein Hub ausgewählt",
  "Choose “Use a different Hub” to connect to one.": "Wähle „Anderen Hub verwenden“, um dich mit einem zu verbinden.",
  "Cancelled": "Abgebrochen",
  "This copy of Postern can't run a Hub": "Diese Version von Postern kann keinen Hub betreiben",
  "It doesn't include one. Set a Hub up on a server instead, then enter its address here.": "Sie enthält keinen. Richte stattdessen einen Hub auf einem Server ein und gib hier seine Adresse ein.",

  // ── checking a Hub ──
  "Check the address": "Prüfe die Adresse",
  "Enter the address of your Hub, for example https://mail.example.com.": "Gib die Adresse deines Hubs ein, zum Beispiel https://mail.example.com.",
  "The address can't contain spaces.": "Die Adresse darf keine Leerzeichen enthalten.",
  "That doesn't look like a web address.": "Das sieht nicht nach einer Webadresse aus.",
  "Use an http:// or https:// address.": "Nutze eine Adresse mit http:// oder https://.",
  "The address needs a host name.": "Die Adresse braucht einen Servernamen.",
  "Leave the user name and password out of the address.": "Lass Benutzername und Passwort aus der Adresse weg.",
  "Your Hub's certificate isn't trusted": "Dem Zertifikat deines Hubs wird nicht vertraut",
  "{host} showed a certificate this computer doesn't trust (self-signed, expired or for another name). Postern never skips that check. Give your Hub a certificate from Let's Encrypt or Tailscale, or add your own certificate authority to this computer's trusted certificates.":
    "{host} hat ein Zertifikat gezeigt, dem dieser Computer nicht vertraut (selbst signiert, abgelaufen oder für einen anderen Namen). Postern überspringt diese Prüfung nie. Gib deinem Hub ein Zertifikat von Let's Encrypt oder Tailscale, oder füge deine eigene Zertifizierungsstelle zu den vertrauenswürdigen Zertifikaten dieses Computers hinzu.",
  "Couldn't find {host}": "{host} wurde nicht gefunden",
  "Check the spelling. If your Hub is only reachable over Tailscale or a VPN, make sure it's connected.":
    "Prüfe die Schreibweise. Wenn dein Hub nur über Tailscale oder ein VPN erreichbar ist, prüfe, ob die Verbindung steht.",
  "{host} didn't answer in time": "{host} hat nicht rechtzeitig geantwortet",
  "Your Hub may be starting up, or the network is slow. Try again in a moment.": "Vielleicht startet dein Hub gerade oder das Netzwerk ist langsam. Versuche es gleich noch einmal.",
  "You're offline": "Du bist offline",
  "Connect to the internet (or your home network) and try again.": "Verbinde dich mit dem Internet (oder deinem Heimnetz) und versuche es erneut.",
  "The port of {host} is blocked": "Der Port von {host} ist gesperrt",
  "Postern, like web browsers, refuses a few ports for security reasons, such as 25, 110 or 6000. Run your Hub on another port, for example 8080.":
    "Wie Webbrowser lehnt Postern aus Sicherheitsgründen einige Ports ab, etwa 25, 110 oder 6000. Betreibe deinen Hub auf einem anderen Port, zum Beispiel 8080.",
  "Couldn't reach {host}": "{host} ist nicht erreichbar",
  "Is your Hub running, and is this computer on the same network, VPN or Tailscale network? Check the port, too (a Hub uses 8080 unless set up otherwise).":
    "Läuft dein Hub, und ist dieser Computer im selben Netzwerk, VPN oder Tailscale-Netz? Prüfe auch den Port (ein Hub nutzt 8080, wenn nichts anderes eingestellt ist).",
  "Couldn't connect to {host}": "Verbindung zu {host} nicht möglich",
  "Something went wrong on the way to your Hub. Check the address and your connection, then try again.":
    "Auf dem Weg zu deinem Hub ist etwas schiefgegangen. Prüfe Adresse und Verbindung und versuche es erneut.",
  "{host} isn't a Postern Hub": "{host} ist kein Postern-Hub",
  "The server answered, but it has no Postern API. Check the address and port.": "Der Server hat geantwortet, hat aber keine Postern-API. Prüfe Adresse und Port.",
  "The server answered, but not with Hub information. Check the address and port.": "Der Server hat geantwortet, aber nicht mit Hub-Daten. Prüfe Adresse und Port.",
  "{host} asks for a password first": "{host} verlangt zuerst ein Passwort",
  "A web server in front of your Hub wants a user name and password before it lets anyone through. Postern can't sign in to that kind of lock. Protect your Hub with Tailscale, a VPN or Cloudflare Access instead, or turn that password prompt off for it.":
    "Ein Webserver vor deinem Hub verlangt Benutzername und Passwort, bevor er jemanden durchlässt. So eine Sperre kann Postern nicht öffnen. Schütze deinen Hub stattdessen mit Tailscale, einem VPN oder Cloudflare Access, oder schalte die Passwortabfrage für ihn ab.",
  "{host} answered with an error": "{host} hat mit einem Fehler geantwortet",
  "Your Hub, or a web server in front of it, isn't working right now. If this keeps happening, check that server's settings.":
    "Dein Hub oder ein Webserver davor funktioniert gerade nicht. Wenn das öfter passiert, prüfe die Einstellungen dieses Servers.",
  "Your Hub is newer than this app": "Dein Hub ist neuer als diese App",
  "Your Hub is too old for this app": "Dein Hub ist zu alt für diese App",
  "Update Postern on this computer, then connect again.": "Aktualisiere Postern auf diesem Computer und verbinde dich dann erneut.",
  "Update your Hub, then connect again.": "Aktualisiere deinen Hub und verbinde dich dann erneut.",

  // ── sign-in ──
  "Couldn't finish signing in": "Die Anmeldung konnte nicht abgeschlossen werden",
  "Your Hub didn't answer. Check your connection and try again.": "Dein Hub hat nicht geantwortet. Prüfe deine Verbindung und versuche es erneut.",
  "Cloudflare Access turned this computer away": "Cloudflare Access hat diesen Computer abgewiesen",
  "Your Hub is protected by Cloudflare Access, and the pass it gave this computer wasn't accepted. Whoever runs your Hub needs to check its Cloudflare Access service token and policy.":
    "Dein Hub ist mit Cloudflare Access geschützt, und der Zugang für diesen Computer wurde nicht angenommen. Wer deinen Hub betreibt, muss Service-Token und Richtlinie in Cloudflare Access prüfen.",
  "Your Hub is protected by Cloudflare Access, but it didn't give this computer a pass for it. Whoever runs your Hub needs to set up a Cloudflare Access service token for it.":
    "Dein Hub ist mit Cloudflare Access geschützt, hat diesem Computer aber keinen Zugang gegeben. Wer deinen Hub betreibt, muss dafür ein Service-Token in Cloudflare Access einrichten.",
  "Your Hub didn't accept the sign-in. Try signing in again.": "Dein Hub hat die Anmeldung nicht angenommen. Melde dich noch einmal an.",
  "Your Hub answered, but without a sign-in for this computer. Update your Hub and try again.":
    "Dein Hub hat geantwortet, aber ohne Anmeldung für diesen Computer. Aktualisiere deinen Hub und versuche es erneut.",
  "Sign-in timed out": "Zeit für die Anmeldung abgelaufen",
  "The sign-in window was open for a long time. Try again.": "Das Anmeldefenster war lange offen. Versuche es erneut.",
  "Sign-in cancelled": "Anmeldung abgebrochen",
  "You didn't allow Postern on this computer. Connect again whenever you like.": "Du hast Postern auf diesem Computer nicht erlaubt. Verbinde dich jederzeit neu.",
  "The answer from the sign-in page didn't match this request. Try again.": "Die Antwort der Anmeldeseite passte nicht zu dieser Anfrage. Versuche es erneut.",
  "The sign-in page sent an incomplete answer. Try again.": "Die Anmeldeseite hat eine unvollständige Antwort gesendet. Versuche es erneut.",
  "The sign-in window was closed before you finished.": "Das Anmeldefenster wurde geschlossen, bevor du fertig warst.",
  "Your Hub kept opening your mailbox instead of asking to connect this computer. Try again; if it keeps happening, update your Hub.":
    "Dein Hub hat immer wieder dein Postfach geöffnet, statt nach der Verbindung dieses Computers zu fragen. Versuche es erneut. Wenn das öfter passiert, aktualisiere deinen Hub.",
  "Couldn't open the Cloudflare Access sign-in page": "Die Anmeldeseite von Cloudflare Access ließ sich nicht öffnen",
  "Check your internet connection and try again.": "Prüfe deine Internetverbindung und versuche es erneut.",
  "Couldn't open your Hub's sign-in page": "Die Anmeldeseite deines Hubs ließ sich nicht öffnen",
  "Check that your Hub is reachable from this computer, then try again.": "Prüfe, ob dein Hub von diesem Computer aus erreichbar ist, und versuche es erneut.",

  // ── Postern+ ──
  "Waiting for you to sign in in your browser…": "Warte auf deine Anmeldung im Browser …",
  "Setting up your mail…": "Deine Mails werden eingerichtet …",
  "Sign-in didn't finish": "Anmeldung nicht abgeschlossen",
  "You didn't allow Postern on this device. Sign in again whenever you like.": "Du hast Postern auf diesem Gerät nicht erlaubt. Melde dich jederzeit neu an.",
  "The answer from the browser didn't match this request. Try again.": "Die Antwort aus dem Browser passte nicht zu dieser Anfrage. Versuche es erneut.",
  "The sign-in pointed to an unknown Hub. Try again.": "Die Anmeldung hat auf einen unbekannten Hub verwiesen. Versuche es erneut.",
  "This sign-in has expired. Start again from the app.": "Diese Anmeldung ist abgelaufen. Starte sie erneut in der App.",
  "Couldn't reach Postern+": "Postern+ ist nicht erreichbar",
  "The browser didn't answer in time. Try again.": "Der Browser hat nicht rechtzeitig geantwortet. Versuche es erneut.",
  "Try again.": "Versuche es erneut.",
  "The browser sent an incomplete answer. Try again.": "Der Browser hat eine unvollständige Antwort gesendet. Versuche es erneut.",
  "Your browser couldn't be opened. Check that a default browser is set, then try again.": "Dein Browser ließ sich nicht öffnen. Prüfe, ob ein Standardbrowser eingestellt ist, und versuche es erneut.",

  // ── unlocking ──
  "Postern isn't running on this computer right now. Try again in a moment.": "Postern läuft gerade nicht auf diesem Computer. Versuche es gleich noch einmal.",
  "Enter your password.": "Gib dein Passwort ein.",
  "Postern on this computer didn't answer. Try again.": "Postern auf diesem Computer hat nicht geantwortet. Versuche es erneut.",
  "That password doesn't unlock your data.": "Dieses Passwort entsperrt deine Daten nicht.",
  "Your data couldn't be unlocked. Try again.": "Deine Daten konnten nicht entsperrt werden. Versuche es erneut.",

  // ── files and downloads ──
  "Save As": "Speichern unter",
  "The file couldn't be downloaded.": "Die Datei konnte nicht heruntergeladen werden.",
  "Couldn't download {name}": "{name} konnte nicht heruntergeladen werden",
  "Check your connection and try again.": "Prüfe deine Verbindung und versuche es erneut.",
  "Downloaded {name}": "{name} heruntergeladen",
  "Click to show it in its folder.": "Klicke, um die Datei im Ordner zu zeigen.",
  "This file can't be opened from here.": "Diese Datei lässt sich von hier nicht öffnen.",
  "This file is already being opened.": "Diese Datei wird schon geöffnet.",

  // ── default mail app, options ──
  "Choose Postern in Windows Settings": "Wähle Postern in den Windows-Einstellungen",
  "Windows asks you to confirm your default mail app yourself. Settings is opening: under “Email” (or the link type MAILTO), choose Postern.":
    "Die Standard-Mail-App musst du in Windows selbst bestätigen. Die Einstellungen werden geöffnet: Wähle unter „E-Mail“ (oder dem Linktyp MAILTO) Postern.",
  "Postern couldn't be made the default mail app": "Postern konnte nicht als Standard-Mail-App festgelegt werden",
  "Your computer didn't accept the change. Set the default mail app in your system settings instead.":
    "Dein Computer hat die Änderung nicht angenommen. Lege die Standard-Mail-App in den Systemeinstellungen fest.",
  "Another app is already using this shortcut. Choose another one.": "Eine andere App nutzt diesen Kurzbefehl schon. Wähle einen anderen.",
  "Postern is still running": "Postern läuft weiter",
  "It keeps watching for new mail. Open it from its icon near the clock; to change this, see Desktop App Options.":
    "Es achtet weiter auf neue Mails. Öffne es über das Symbol neben der Uhr. Ändern kannst du das in den Optionen der Desktop-App.",

  // ── keyboard shortcuts ──
  "Ctrl": "Strg",
  "Shift": "Umschalt",
  "Press a key together with at least two of Ctrl, Alt, Shift and the Command or Windows key.": "Drücke eine Taste zusammen mit mindestens zwei von Strg, Alt, Umschalt und der Befehls- oder Windows-Taste.",
  "Add Ctrl, Alt or the Command or Windows key: this shortcut works in every app, so it can't be a key you type.":
    "Nimm Strg, Alt oder die Befehls- bzw. Windows-Taste dazu. Der Kurzbefehl gilt in jeder App und darf deshalb keine normale Tippeingabe sein.",
  "Shortcuts with the Windows key belong to the system. Choose another one.": "Kurzbefehle mit der Windows-Taste gehören dem System. Wähle einen anderen.",
  "Use at least two of Ctrl, Alt, Shift and Command: with one, this would take over a shortcut other apps use.":
    "Nutze mindestens zwei von Strg, Alt, Umschalt und Befehlstaste. Mit nur einer würdest du Kurzbefehle anderer Apps übernehmen.",
  "Your computer already uses this shortcut. Choose another one.": "Dein Computer nutzt diesen Kurzbefehl schon. Wähle einen anderen.",
  "Postern's own menus already use this shortcut. Choose another one.": "Die Menüs von Postern nutzen diesen Kurzbefehl schon. Wähle einen anderen.",
  "Ctrl+Alt with a letter or number is how Windows types characters like µ, @ or € (AltGr). Choose another one.":
    "Mit Strg+Alt und Buchstabe oder Zahl tippt Windows Zeichen wie µ, @ oder € (AltGr). Wähle einen anderen.",
  "Your computer or other apps already use this shortcut. Choose another one.": "Dein Computer oder andere Apps nutzen diesen Kurzbefehl schon. Wähle einen anderen.",

  // ── updates ──
  "This is a development copy.": "Dies ist eine Entwicklungsversion.",
  "Automatic updates are switched off on this computer.": "Automatische Updates sind auf diesem Computer ausgeschaltet.",
  "Use Postern for your system's own app; it updates itself.": "Nutze die Postern-App für dein System. Sie aktualisiert sich selbst.",
  "This copy wasn't installed from Postern's AppImage or .deb, so it doesn't update itself.": "Diese Version wurde nicht aus dem AppImage oder .deb von Postern installiert und aktualisiert sich deshalb nicht selbst.",
  "Postern {version} is ready": "Postern {version} ist bereit",
  "Click to install it and restart Postern.": "Klicke, um es zu installieren und Postern neu zu starten.",
  "Click to restart Postern and update. Otherwise it updates the next time it starts.": "Klicke, um Postern neu zu starten und zu aktualisieren. Sonst passiert das beim nächsten Start.",
  "The installation was cancelled.": "Die Installation wurde abgebrochen.",
  "Postern {version} wasn't installed": "Postern {version} wurde nicht installiert",
  "Postern keeps the download and asks again with “Restart to Update”.": "Postern behält den Download. Mit „Neu starten, um zu aktualisieren“ versuchst du es erneut.",
  "Postern {version} is available": "Postern {version} ist verfügbar",
  "You have {current}.": "Du hast {current}.",
  "Download the new version and install it over this one; your settings and sign-in stay.": "Lade die neue Version herunter und installiere sie über diese. Einstellungen und Anmeldung bleiben erhalten.",
  "Postern is up to date": "Postern ist aktuell",
  "You have the newest version, {current}.": "Du hast die neueste Version, {current}.",
  "Couldn't check for updates": "Suche nach Updates fehlgeschlagen",
  "You have version {current}. Check your internet connection and try again, or look at the download page yourself.":
    "Du hast Version {current}. Prüfe deine Internetverbindung und versuche es erneut, oder schau selbst auf der Download-Seite nach.",
  "Postern {version} is ready to install": "Postern {version} kann installiert werden",
  "Postern installs it (your system asks for your password) and starts again.": "Postern installiert es (dein System fragt nach deinem Passwort) und startet neu.",
  "Restart Postern to update. Otherwise it updates the next time it starts.": "Starte Postern neu, um zu aktualisieren. Sonst passiert das beim nächsten Start.",
  "Couldn't update Postern": "Postern konnte nicht aktualisiert werden",
  "Check your internet connection and try again. The log folder (Help menu) has the details.": "Prüfe deine Internetverbindung und versuche es erneut. Die Details stehen im Protokollordner (Menü „Hilfe“).",
  "The update list can't be read by this version of Postern.": "Diese Version von Postern kann die Update-Liste nicht lesen.",
  "The download failed (HTTP {status}).": "Der Download ist fehlgeschlagen (HTTP {status}).",
  "The download failed: the server sent nothing.": "Der Download ist fehlgeschlagen: Der Server hat nichts gesendet.",
  "The download failed: the file is bigger than expected.": "Der Download ist fehlgeschlagen: Die Datei ist größer als erwartet.",
  "The update list names a file that can't be used ({file}).": "Die Update-Liste nennt eine unbrauchbare Datei ({file}).",
  "Postern {version} is not signed with Postern's key, so it was not downloaded.": "Postern {version} ist nicht mit dem Schlüssel von Postern signiert und wurde deshalb nicht heruntergeladen.",
  "The download of Postern {version} doesn't match the signed size and checksum, so it was thrown away.":
    "Der Download von Postern {version} passt nicht zu signierter Größe und Prüfsumme und wurde verworfen.",

  // ── find on page ──
  "Find on page": "Auf der Seite suchen",
  "Previous match": "Vorheriger Treffer",
  "Next match": "Nächster Treffer",
  "Close": "Schließen",
  "No matches": "Keine Treffer",
  "{active} of {matches}": "{active} von {matches}",

  // ── connect page ──
  "Connect to your Hub": "Mit deinem Hub verbinden",
  "Your Hub keeps your account, mailbox sign-ins and settings in sync across your devices.": "Dein Hub hält Konto, Postfach-Anmeldungen und Einstellungen auf deinen Geräten synchron.",
  "Continue with": "Weiter mit",
  "We host your Hub. Sign in with your browser.": "Wir betreiben deinen Hub. Melde dich im Browser an.",
  "or": "oder",
  "Use my own Hub": "Eigenen Hub verwenden",
  "Hub address": "Hub-Adresse",
  "Connect": "Verbinden",
  "Don't keep mail on this computer": "Keine Mails auf diesem Computer speichern",
  "Postern gets your mail straight from Gmail, Outlook or your mail server and keeps a copy on this computer, so it's fast and works offline. Turn this on to use your Hub's web app instead.":
    "Postern holt deine Mails direkt von Gmail, Outlook oder deinem Mailserver und speichert eine Kopie auf diesem Computer. So ist es schnell und geht auch offline. Schalte dies ein, um stattdessen die Web-App deines Hubs zu nutzen.",
  "Connect anyway": "Trotzdem verbinden",
  "Show Sign-in Window": "Anmeldefenster zeigen",
  "Recent": "Zuletzt verwendet",
  "Hub on this machine?": "Hub auf diesem Rechner?",
  "No server?": "Kein Server?",
  "Run a Hub on this computer": "Hub auf diesem Computer betreiben",
  "How to set up a Hub": "So richtest du einen Hub ein",
  "Protected by Cloudflare Access: you'll confirm your email first.": "Mit Cloudflare Access geschützt: Du bestätigst zuerst deine E-Mail-Adresse.",
  "Found {name}": "{name} gefunden",
  "This Hub is new. You'll create its first account next.": "Dieser Hub ist neu. Als Nächstes legst du das erste Konto an.",
  "Opening its sign-in page…": "Die Anmeldeseite wird geöffnet …",
  "Opening it…": "Wird geöffnet …",
  "Enter your Hub's address": "Gib die Adresse deines Hubs ein",
  "For example https://mail.example.com, or the Tailscale name of your server.": "Zum Beispiel https://mail.example.com oder der Tailscale-Name deines Servers.",
  "Looking for your Hub…": "Dein Hub wird gesucht …",
  "This connection isn't encrypted": "Diese Verbindung ist nicht verschlüsselt",
  "{host} uses plain HTTP, so your password and mail travel unprotected over the network. Prefer HTTPS (a reverse proxy) or Tailscale.":
    "{host} nutzt unverschlüsseltes HTTP. Dein Passwort und deine Mails gehen ungeschützt durchs Netzwerk. Nutze besser HTTPS (Reverse Proxy) oder Tailscale.",
  "Something went wrong": "Etwas ist schiefgegangen",
  "Postern couldn't finish connecting. Try again; if this keeps happening, quit Postern and open it again.":
    "Postern konnte die Verbindung nicht abschließen. Versuche es erneut. Wenn das öfter passiert, beende Postern und öffne es wieder.",
  "Postern couldn't finish signing in. Try again; if this keeps happening, quit Postern and open it again.":
    "Postern konnte die Anmeldung nicht abschließen. Versuche es erneut. Wenn das öfter passiert, beende Postern und öffne es wieder.",
  "{name} (this computer)": "{name} (dieser Computer)",
  "This computer (this computer)": "Dieser Computer",
  "{address} · mail not kept on this computer": "{address} · Mails nicht auf diesem Computer gespeichert",
  "Remove {name} from this computer": "{name} von diesem Computer entfernen",
  "Remove from this computer": "Von diesem Computer entfernen",
  "Your Hub is running": "Dein Hub läuft",
  "Opening it now…": "Er wird jetzt geöffnet …",
  "Postern couldn't start a Hub on this computer. Try again.": "Postern konnte auf diesem Computer keinen Hub starten. Versuche es erneut.",
  "Back to {name}": "Zurück zu {name}",
  "This copy of Postern can't keep mail on this computer, so it shows your Hub's web app.": "Diese Version von Postern kann keine Mails auf diesem Computer speichern und zeigt deshalb die Web-App deines Hubs.",
  "This computer has no secure key storage, so you'll sign in again after restarting Postern.": "Dieser Computer hat keinen sicheren Schlüsselspeicher. Nach einem Neustart von Postern meldest du dich erneut an.",

  // ── offline page ──
  "Can't reach your Hub": "Dein Hub ist nicht erreichbar",
  "Postern couldn't connect to your Hub.": "Postern konnte keine Verbindung zu deinem Hub aufbauen.",
  "Trying again in {seconds} s": "Neuer Versuch in {seconds} s",
  "Connecting…": "Verbindung wird aufgebaut …",
  "Starting…": "Wird gestartet …",
  "Opening…": "Wird geöffnet …",

  // ── options page ──
  "What belongs to this computer. Everything about your mail and account is in Postern's Settings.": "Alles, was zu diesem Computer gehört. Mails und Konto findest du in den Einstellungen von Postern.",
  "Quick compose from anywhere": "Von überall eine E-Mail schreiben",
  "Start a new message from any app": "Neue E-Mail aus jeder App starten",
  "Off: Postern takes no shortcut away from other apps.": "Aus: Postern nimmt anderen Apps keinen Kurzbefehl weg.",
  "Shortcut": "Kurzbefehl",
  "In the background": "Im Hintergrund",
  "Show Postern in the menu bar": "Postern in der Menüleiste zeigen",
  "Show Postern's icon near the clock": "Postern-Symbol neben der Uhr zeigen",
  "Unread count and New Message, one click away.": "Ungelesene Mails und „Neue E-Mail“ mit einem Klick.",
  "Keep running when the window is closed": "Weiterlaufen, wenn das Fenster geschlossen ist",
  "New mail keeps being announced. Needs the icon near the clock to bring the window back.": "Neue Mails werden weiter gemeldet. Zum Zurückholen des Fensters braucht es das Symbol neben der Uhr.",
  "Open Postern when you log in": "Postern beim Anmelden öffnen",
  "Open it in the background": "Im Hintergrund öffnen",
  "Writing": "Schreiben",
  "Check spelling while typing": "Rechtschreibung beim Tippen prüfen",
  "Email links": "E-Mail-Links",
  "Default mail app": "Standard-Mail-App",
  "Make Default": "Als Standard festlegen",
  "Postern is the default": "Postern ist Standard",
  "Mail on this computer": "Mails auf diesem Computer",
  "About": "Über",
  "Check for updates automatically": "Automatisch nach Updates suchen",
  "When Postern starts and every 30 minutes. A new version downloads in the background and installs when Postern restarts.":
    "Beim Start von Postern und alle 30 Minuten. Eine neue Version wird im Hintergrund geladen und beim Neustart installiert.",
  "Get beta versions": "Betaversionen erhalten",
  "New versions before everyone else, with the bugs that come with that.": "Neue Versionen früher als alle anderen, mit den Fehlern, die dazugehören.",
  "Logs": "Protokolle",
  "What Postern wrote down while it ran, for when something goes wrong.": "Was Postern beim Laufen mitgeschrieben hat, falls etwas schiefgeht.",
  "Works while you're in any other app. Choose a shortcut nothing else uses.": "Funktioniert auch in jeder anderen App. Wähle einen Kurzbefehl, den sonst nichts nutzt.",
  "Press the shortcut…": "Drücke den Kurzbefehl …",
  "Record Shortcut": "Kurzbefehl aufnehmen",
  "Press Esc to keep the current one.": "Drücke Esc, um den jetzigen zu behalten.",
  "Click the shortcut to record another one.": "Klicke auf den Kurzbefehl, um einen neuen aufzunehmen.",
  "This desktop doesn't offer a place for the icon.": "Diese Oberfläche bietet keinen Platz für das Symbol.",
  "New mail is announced without opening Postern yourself.": "Neue Mails werden gemeldet, ohne dass du Postern selbst öffnest.",
  "Not available in this copy of Postern. Add it to your system's startup apps instead.": "In dieser Version von Postern nicht verfügbar. Füge es stattdessen den Autostart-Apps deines Systems hinzu.",
  "Uses your Mac's spelling languages (System Settings → Keyboard).": "Nutzt die Sprachen deines Mac (Systemeinstellungen → Tastatur).",
  "Choose every language you write in.": "Wähle alle Sprachen, in denen du schreibst.",
  "Email links on this computer open in Postern.": "E-Mail-Links auf diesem Computer öffnen sich in Postern.",
  "Open email links on this computer in Postern.": "E-Mail-Links auf diesem Computer in Postern öffnen.",
  "{size} · in use now": "{size} · gerade verwendet",
  "{size} · not in use": "{size} · nicht verwendet",
  "Updates install by themselves.": "Updates werden automatisch installiert.",
  "Automatic checks are off.": "Die automatische Suche ist aus.",
};

let source: () => ShellLanguage = () => "en";

/** Where the language comes from; asked at every text, so a change applies at once. */
export function setLanguageSource(s: () => ShellLanguage): void {
  source = s;
}

export function language(): ShellLanguage {
  return source();
}

function fill(s: string, vars?: Record<string, string | number>): string {
  return vars ? s.replace(/\{(\w+)\}/g, (all, k: string) => (k in vars ? String(vars[k]) : all)) : s;
}

/** Translates a text of the desktop app; `{name}` placeholders are filled from `vars`. */
export function tr(en: string, vars?: Record<string, string | number>): string {
  return fill(source() === "de" ? (DE[en] ?? en) : en, vars);
}

/** For texts that come from the app's own HTML (test/i18n.test.mjs reads them there). */
export function translate(en: string): string {
  return source() === "de" ? (DE[en] ?? en) : en;
}

/** The same for a word that means two things ("Forward"): the German entry is `context|English`. */
export function trc(context: string, en: string): string {
  return source() === "de" ? (DE[`${context}|${en}`] ?? DE[en] ?? en) : en;
}

/** "1.5 GB", "1,5 GB". */
export function formatSize(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0 KB";
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const num = v >= 100 || i === 0 ? String(Math.round(v)) : v.toFixed(1);
  return `${source() === "de" ? num.replace(".", ",") : num} ${units[i]}`;
}
