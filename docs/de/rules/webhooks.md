---
description: Der Regelschritt Webadresse aufrufen, die genaue HTTP-Anfrage und JSON-Payload, die er sendet, Wiederholungen und Zustellgarantien, Einschränkungen bei Adressen und wie du sie sicher empfängst.
sidebar: Webhooks
---

# Webhooks

Der Schritt **Webadresse aufrufen** teilt einem anderen Dienst mit, dass eine passende Nachricht
eingetroffen ist, zum Beispiel einem Smart-Home-System, einem Ticket-Tool oder deinem eigenen
Skript. Diese Seite beschreibt die Anfrage, die der Hub sendet, die Payload, Wiederholungen und
wie du einen Empfänger baust.

## Einrichten

1. Öffne die Regel unter **Einstellungen → Regeln** und wähle **Schritt hinzufügen** →
   **Webadresse aufrufen**.
2. Gib bei **Webadresse** die URL deines Empfängers ein, zum Beispiel
   `https://hooks.example.com/postern`. Sie muss mit `http://` oder `https://` beginnen und darf
   höchstens 2.000 Zeichen lang sein.
3. Speichere die Regel. Regeln mit einem Webhook starten nicht von selbst im Testmodus; wähle
   zuerst **Test**, wenn du sehen willst, was gesendet würde.

> **Prüfen:** Kommt die nächste passende Nachricht an, zeigt **Einstellungen → Regelaktivität**
> „Webhook hooks.example.com aufrufen“ mit **Erledigt** und dem Detail „Zugestellt (HTTP 200)“
> (oder dem Status, den dein Empfänger zurückgegeben hat).

> **Wenn es nicht geklappt hat:** Der Eintrag zeigt **Fehlgeschlagen** mit „Webhook
> fehlgeschlagen: ...“ und dem Grund, und du bekommst die Warnung „Der Webhook einer Regel konnte
> nicht an hooks.example.com zugestellt werden: ...“. Solange der Hub es noch wiederholt, zeigt der
> Eintrag **Erledigt** mit „In die Warteschlange gestellt (rjb_...)“: Der Aufruf ist an den
> Hintergrund-Worker übergeben und noch nicht abgeschlossen.

Du kannst den Schritt mehrfach hinzufügen, um mehrere Adressen aufzurufen. Webhooks laufen nur auf
dem Hub.

## Die Anfrage

```http
POST /postern HTTP/1.1
Host: hooks.example.com
Content-Type: application/json
User-Agent: Postern/dev
X-Postern-Event: rule.matched
X-Postern-Delivery: rjb_7q2m4xk6d3h5p5a2c6v7b2n4zt

{"event":"rule.matched", ...}
```

| Header | Wert |
|---|---|
| `Content-Type` | `application/json` |
| `User-Agent` | `Postern/<version>`. Ein aus dem Quellcode gebauter Hub sagt `Postern/dev`. |
| `X-Postern-Event` | Immer `rule.matched` |
| `X-Postern-Delivery` | Die Zustell-ID, dieselbe wie `deliveryId` im Body |

Es gibt keinen Signatur-Header. Der Hub signiert Webhook-Anfragen nicht. Siehe
[Webhooks sicher empfangen](#webhooks-sicher-empfangen).

## Payload-Referenz

| Feld | Typ | Immer vorhanden | Bedeutung |
|---|---|---|---|
| `event` | string | ja | Immer `"rule.matched"` |
| `deliveryId` | string | ja | `rjb_` gefolgt von 26 Kleinbuchstaben und Ziffern. Bei jeder Wiederholung dieser Zustellung gleich, und gleich für diese Regel, Nachricht und diesen Schritt. Nutze sie, um Duplikate zu verwerfen. |
| `ruleId` | string | ja | Die ID der Regel, `rul_...` |
| `rule` | string | ja | Der Name der Regel zum Zeitpunkt des Treffers |
| `mailboxId` | string | ja | Die ID des Postfachs, `mbx_...` |
| `mailbox` | string | ja | Die E-Mail-Adresse des Postfachs |
| `sender` | string | ja | Die E-Mail-Adresse des Absenders (From) |
| `senderName` | string | nein | Der Anzeigename des Absenders, wenn die Nachricht einen hat |
| `subject` | string | ja | Der Betreff, ein leerer String, wenn es keinen gibt |
| `messageIdHeader` | string | nein | Der `Message-ID`-Header der Nachricht, ohne `<` und `>` |
| `receivedAt` | string | nein | Wann die Nachricht eintraf, UTC, in der Form `2026-12-05T09:14:03.000Z`. Fällt auf das `Date` der Nachricht zurück, wenn der Anbieter keine Empfangszeit lieferte. |

Der Nachrichtentext, Anhänge und die übrigen Empfänger werden nie gesendet. Der Editor sagt das
unter dem Feld: „Erhält den Namen der Regel, das Postfach, den Absender und den Betreff. Nie den
Nachrichtentext.“

### Vollständiges Beispiel

```json
{
  "event": "rule.matched",
  "deliveryId": "rjb_7q2m4xk6d3h5p5a2c6v7b2n4zt",
  "ruleId": "rul_01jf8k2m3n4p5q6r7s8t9v0w1x",
  "rule": "Invoices from Acme",
  "mailboxId": "mbx_01jf7a2b3c4d5e6f7g8h9j0k1m",
  "mailbox": "you@example.com",
  "sender": "billing@acme.com",
  "senderName": "Acme Billing",
  "subject": "Invoice 1042 for December",
  "messageIdHeader": "20261205091403.4f2a@mail.acme.com",
  "receivedAt": "2026-12-05T09:14:03.000Z"
}
```

Die ID-Werte oben sind für das Beispiel ausgedacht.

## Antworten, Timeouts und Wiederholungen

| Dein Empfänger antwortet | Der Hub |
|---|---|
| Irgendein `2xx`-Status | Vermerkt **Erledigt** mit „Zugestellt (HTTP 200)“ (mit deinem Status) |
| `408` oder `429` | Wiederholt |
| Irgendein anderes `4xx` | Gibt sofort auf: **Fehlgeschlagen** und eine Warnung |
| `5xx`, keine Antwort, Verbindung abgelehnt, Timeout | Wiederholt |

- Jede Anfrage darf bis zu 10 Sekunden dauern, danach zählt sie als Timeout. Antworte schnell und
  erledige langsame Arbeit, nachdem du geantwortet hast.
- Wiederholungen kommen nach 1 Minute, 5 Minuten, 30 Minuten, 2 Stunden und 6 Stunden. Nach der
  letzten wird der Aktivitätseintrag **Fehlgeschlagen** mit „Webhook fehlgeschlagen: ...“, und die
  Warnung „Der Webhook einer Regel konnte nicht an ... zugestellt werden“ wird ausgelöst.
- Der Body der Antwort wird ignoriert.
- Bis zu 3 Weiterleitungen werden verfolgt, jede wird wie die ursprüngliche Adresse geprüft.
  Beachte, dass eine Weiterleitung mit `301`, `302` oder `303` aus dem `POST` ein `GET` ohne Body
  macht. Richte den Schritt deshalb auf die endgültige Adresse.
- Der Hub verwendet für Webhooks keinen HTTP-Proxy.

**Die Zustellung erfolgt mindestens einmal.** Der Hub hält die Zustellung fest, bevor er sie
sendet, und sendet sie nach einem Neustart erneut, wenn er das Ergebnis nicht kennt. Dein
Empfänger kann dieselbe `deliveryId` deshalb zweimal sehen. Null Zustellungen sieht er nur, wenn
alle Wiederholungen fehlschlagen, und dann bekommst du eine Warnung.

Die Aufrufe laufen im Hintergrund, eine Nachricht nach der anderen. Ein langsamer Empfänger hält
weder deine E-Mails noch andere Regeln auf.

## Welche Adressen erlaubt sind

Zum Schutz deines Netzwerks ruft der Hub nur öffentliche Internetadressen auf. Er prüft die
Adresse, nachdem er den Hostnamen aufgelöst hat, bei jeder Verbindung. Ein Name, der später
woandershin zeigt, wird so ebenfalls erwischt.

Immer abgelehnt werden:

- `localhost`, Namen, die auf `.localhost` enden, Loopback (`127.0.0.0/8`, `::1`),
- Link-Local-Adressen (`169.254.0.0/16`, `fe80::/10`), zu denen Cloud-Metadatendienste gehören,
- Adressen mit Benutzername oder Passwort (`https://user:pass@...`),
- weitere reservierte und Dokumentationsbereiche (`0.0.0.0/8`, `192.0.2.0/24`, `198.18.0.0/15`,
  Multicast und andere).

Abgelehnt, außer dein Admin hat `POSTERN_RULES_ALLOW_LAN=1` gesetzt:

- private Netzwerke: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`
  (Tailscale und Carrier-NAT), `fc00::/7`,
- Namen, die auf `.local`, `.internal`, `.lan` und `.home.arpa` enden, und Namen ohne Punkt (wie
  `homeassistant`).

Wie du die Variable für jede Installationsmethode setzt, steht unter
[Server in deinem eigenen Netzwerk](alerts.md#server-in-deinem-eigenen-netzwerk) auf der Seite
Warnungen.

> [!NOTE]
> Ein Home Assistant oder Node-RED in deinem LAN, etwa `http://192.168.1.20:8123/api/webhook/...`,
> braucht `POSTERN_RULES_ALLOW_LAN=1`.

## Webhooks sicher empfangen

Weil Anfragen nicht signiert sind, kann jeder, der die Adresse deines Empfängers kennt, ihm eine
gefälschte `rule.matched`-Anfrage schicken. So schützt du ihn:

- **Lege ein Geheimnis in die Adresse.** Verwende einen langen zufälligen Pfad oder
  Query-Parameter, zum Beispiel `https://hooks.example.com/postern/3f9c1a7e5b2d4c8f`, und weise
  alles andere ab. Nutze `https`, damit das Geheimnis unterwegs nicht lesbar ist.
- **Behandle die Payload als nicht vertrauenswürdig.** `sender`, `senderName` und `subject`
  stammen von dem, der die E-Mail gesendet hat. Führe sie nie als Befehle aus und füge sie nie
  unmaskiert in HTML oder SQL ein.
- **Verwirf Duplikate** anhand von `deliveryId`.
- **Antworte schnell** mit `200` oder `204` und erledige dann die Arbeit.

### Beispiel-Empfänger

Ein kleiner Empfänger in Python (ab 3.9, nur Standardbibliothek), der den geheimen Pfad prüft,
Duplikate verwirft und die Nachricht protokolliert:

```python
import json
from http.server import BaseHTTPRequestHandler, HTTPServer

SECRET_PATH = "/postern/3f9c1a7e5b2d4c8f"
seen = set()  # im echten Einsatz eine Datenbank nutzen; das hier geht beim Neustart verloren


class Hook(BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != SECRET_PATH:
            self.send_response(404)
            self.end_headers()
            return
        length = int(self.headers.get("Content-Length", 0))
        body = json.loads(self.rfile.read(length) or b"{}")
        delivery = self.headers.get("X-Postern-Delivery") or body.get("deliveryId")
        self.send_response(204)
        self.end_headers()
        if body.get("event") != "rule.matched" or delivery in seen:
            return
        seen.add(delivery)
        print(f"{body['rule']}: {body.get('senderName') or body['sender']} wrote {body['subject']!r}")


HTTPServer(("0.0.0.0", 8000), Hook).serve_forever()
```

Betreibe ihn hinter einem Reverse-Proxy mit HTTPS und setze die **Webadresse** des Schritts auf
`https://hooks.example.com/postern/3f9c1a7e5b2d4c8f`.

### Deinen Empfänger von Hand testen

Sende die Beispiel-Payload selbst:

```sh
curl -i -X POST https://hooks.example.com/postern/3f9c1a7e5b2d4c8f \
  -H 'Content-Type: application/json' \
  -H 'X-Postern-Event: rule.matched' \
  -H 'X-Postern-Delivery: rjb_test0000000000000000000000' \
  -d '{"event":"rule.matched","deliveryId":"rjb_test0000000000000000000000","ruleId":"rul_test","rule":"Test","mailboxId":"mbx_test","mailbox":"you@example.com","sender":"billing@acme.com","subject":"Hello"}'
```

Ein `204` oder `200` in der ersten Zeile der Ausgabe heißt, dass dein Empfänger die Anfrage
angenommen hat.
