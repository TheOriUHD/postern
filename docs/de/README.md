# Deutsche Dokumentation

Diese Seiten sind die deutsche Übersetzung der Postern-Dokumentation. Jede englische Seite unter `docs/` (außer `docs/dev/`) hat hier eine Entsprechung unter dem gleichen relativen Pfad.

## Konventionen

- **Ansprache:** informelles „du“, freundlich, direkt, kurze Sätze. Nie „Sie“.
- **Begriffe:** verbindlich ist das interne Glossar (Postfach, Posteingang, Zurückstellen, Nachfassen, Konto, Gerät verbinden, Verschlüsselungspasswort, Wiederherstellungsschlüssel ...). Produktbegriffe bleiben: Postern, Postern+, Hub (der Hub), Backup, Passkey, Token, Docker, Webhook, Relay.
- **Weitere feste Übersetzungen:** Master-Key (Hauptschlüssel in den Sicherheitsseiten), Einrichtungscode (setup code), Warnungen / Warnkanäle (alerts), Sendewarteschlange, Abgefangene E-Mails, Testmodus, Kopplungscode.
- **Benachrichtigungen:** „Mitteilungen“ auf Apple-Plattformen, sonst „Benachrichtigungen“.
- **Oberflächenbezeichnungen** (fett, z. B. **Einstellungen → Konto**) entsprechen der deutschen App. Wer eine Bezeichnung in der App ändert, ändert sie hier in allen Seiten.
- **Unverändert:** Code-Blöcke, Befehle, Umgebungsvariablen, Pfade, Konfigurationsschlüssel, URLs, Ausgaben von CLI, Logs und `doctor`, die `os:`-Liste im Front Matter.
- **Front Matter:** nur `description` und `sidebar` werden übersetzt; der Seitentitel ist die H1.
- **Struktur:** gleiche Überschriften, Codeblöcke, Links, Hinweisboxen (`> [!NOTE]` usw.) und `::: os`-Blöcke wie im Original.
- **Anker:** Überschriften-Anker entstehen aus dem deutschen Text (Umlaute bleiben). Links mit `#anker` zeigen auf die deutschen Slugs. Wer eine Überschrift umbenennt, passt alle Links darauf an.
- **Links aus dem Doku-Baum heraus** (z. B. `../dev/...`) haben ein zusätzliches `../`.
- **Zahlen und Einheiten** in Fließtext deutsch (1,5 GB, 15 Minuten).

## Aktualisieren

Bei Änderungen an einer englischen Seite die deutsche Seite im selben Commit anpassen: gleiche Struktur, gleiche Anzahl Überschriften, Links und Codeblöcke. `docs/de/nav.json` entspricht `docs/nav.json` mit übersetzten Bezeichnungen.
