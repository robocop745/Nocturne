# Nocturne – Code-Review zu Performance, Sicherheit und Ausfallsicherheit

## Nachprüfung von [`5634b6a`](https://github.com/robocop745/Nocturne/commit/5634b6ab99bf2d6409c72079125542465f569e19)

Alle neun Befunde der Nachprüfung sind im aktuellen Stand bearbeitet. Die [Update-Hinweise](README.md#update-nach-dem-code-review) beschreiben die Migrationen 014 bis 016 und den Umgang mit offenen Meldungen.

| Nr. | Korrektur | Prüfung |
| --- | --- | --- |
| 1 | Whisparr-Löschungen erfordern eine passende Datei-ID oder eine eindeutige Bestätigung von Whisparr, dass keine Datei mehr vorliegt. Eine verspätete Meldung lässt Ersatzdatei und zugehörige Fehler unberührt. | [Passende, veraltete, fehlende und widersprüchliche Dateiangaben](backend/internal/api/import_test.go) |
| 2 | Vollansicht und Download von Fotos prüfen den Fingerabdruck der geöffneten Datei. Ältere manuelle Alben erhalten ihn nach erfolgreichem Abgleich mit der gespeicherten Vorschau. | [Ausgetauschte Datei und Altbestand](backend/internal/api/import_test.go) |
| 3 | Bei Änderungen der Sichtbarkeit prüft das Backend laufende Übertragungen und HLS-Aufträge je Konto und Szene. | [Sperre per gemeinsamem Tag, leere Whitelist während Direct Play und parallele berechtigte Übertragung](backend/internal/api/security_test.go) |
| 4 | Verzögerte Downloads werden erneut abgefragt. Endgültige Fehler bleiben samt Ursprungsereignis sichtbar. Admins können das konkrete Ereignis erneut einreihen oder verwerfen. | [Wiederanlauf, gezielte Wiederholung, doppelte Anforderung und Verwerfen](backend/internal/api/import_test.go) |
| 5 | Der Import gleicht Tag- und Performerzuordnungen gezielt ab. Der Suchindex erhält pro Dokument und Transaktion höchstens eine neue Revision. | [Unveränderte Zeilenversionen](backend/internal/api/import_test.go) und [Migration 015](backend/migrations/015_coalesce_index_changes.up.sql) |
| 6 | Auch bei einem zuvor erreichbaren Suchdienst kann PostgreSQL vollständig in SQL ausgewertete Filter samt Facetten übernehmen. Freitext bleibt bei Ausfall gesperrt. | [Suchdienstfehler bei aktuellem Index und leerer Treffermenge](backend/internal/api/search_test.go) |
| 7 | Die Vorschauprüfung behält offene Prüfungen nach einem Ausfall und erkennt wieder verfügbare Dateien beim nächsten Abgleich. | [Cache-Wiederherstellung bei pausiertem Worker](backend/internal/api/queue_test.go) |
| 8 | Unerreichbare Symlinks zu bekannten Fotos oder Unterordnern erzeugen einen Lesefehler. Die gespeicherten Bilder bleiben erhalten. | [Defekter und wiederhergestellter Link](backend/internal/api/import_test.go) |
| 9 | Die Fotoübersicht liefert auch hinter der letzten Seite die Gesamtzahl der sichtbaren Sets. Die Navigation korrigiert ungültige Seiten. | [SQL-Abfrage](backend/internal/api/photos.go) und [Browser-Test](frontend/tests/app.spec.js) |

**Prüfumfang.** 39 Go-Tests mit Race Detector und 41 Playwright-Tests bestanden. Der Integrationslauf verwendete PostgreSQL 17, Meilisearch 1.16, FFmpeg und Chromium. Auch `go vet`, Svelte-Typprüfung und beide Builds waren erfolgreich. Die Tests liefen mit synthetischen Daten. Die produktive Unraid-Installation und die Quadro P2000 waren nicht Teil des Tests.

**Migration und Last.** Beim Test ab Schema 013 blieben offene Aufträge und frühere Fehlermeldungen erhalten. 52 Änderungen an Tag-Zuordnungen einer Szene innerhalb einer Transaktion erzeugten eine Indexrevision. Eine Folgeänderung in einer zweiten Transaktion erzeugte eine weitere. Beim dreimaligen Abgleich von 1.000 Szenen mit 26.000 unveränderten Tag-Zuordnungen wurden jeweils null Zuordnungen neu geschrieben. Der [Katalogtest](backend/test-catalog.sql) mit insgesamt 11.000 Szenen und 326.000 Zuordnungen prüfte auch die Konsistenz nach einer Sperrregel.

---

## Ursprüngliche Prüfung und erste Korrekturen

Geprüfter Stand [`0b16d02`](https://github.com/robocop745/Nocturne/commit/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc). Alle acht Befunde waren zum Zeitpunkt der Prüfung offen. Die vorgeschlagenen Tests beschreiben, wie sich spätere Korrekturen überprüfen lassen.

**Zuerst sollten bestätigte Webhooks, bestehende Fotodaten und laufende Trickplay-Aufträge gegen Ausfälle abgesichert werden.** Die größten absehbaren Performanceprobleme entstehen durch Dateisystemzugriffe und Indexarbeit während einer Benutzeranfrage.

Als Größenordnung dient die gemeldete Unraid-Installation mit 10.657 Szenen, 417 Foto-Sets, 13.182 Bildern, verlinkten Medienordnern, einer Quadro P2000 und zwei Trickplay-Workern. [Phase 8 im Betrieb](PHASE-8.md) beschreibt den bisherigen Betrieb und die Wiederverwendung vorhandener Vorschauen.

| Priorität | Bereich | Empfohlene Reihenfolge |
| --- | --- | --- |
| P1 | Datenintegrität und Wiederanlauf | 1. Webhooks dauerhaft speichern · 2. Foto-Scans absichern · 3. Verwaiste Aufträge wieder aufnehmen |
| P2 | Performance | 4. Trickplay-Status abfragen · 5. Index im Hintergrund aktualisieren · 6. Ergebnismengen begrenzen |
| P3 | Sitzungen und Wiedergabe | 7. Laufende Streams bei Widerruf beenden · 8. Wiedergabeende zuverlässig speichern |

## Umsetzung nach dem Review

Die folgenden Änderungen beheben die acht Befunde. Die darunter verlinkten Codezeilen und die ursprünglichen Testergebnisse beziehen sich weiterhin auf `0b16d02`.

| Nr. | Änderung | Nachweis im Repository |
| --- | --- | --- |
| 1 | PostgreSQL speichert Webhooks vor der Bestätigung und liefert offene Ereignisse nach einem Neustart erneut aus. | [Inbox](backend/internal/whisparr/inbox.go) und [Wiederanlauf mit ersetzter Datei](backend/internal/api/import_test.go) |
| 2 | Der Abgleich erhält Bilddatensätze bei unerreichbaren Pfaden. | [Ausfall, Wiederherstellung und Entfernung eines Symlinks](backend/internal/api/import_test.go) |
| 3 | Trickplay erneuert aktive Reservierungen, wiederholt fehlgeschlagene Abschlüsse und gibt verwaiste Aufträge frei. | [Fehlerinjektion in PostgreSQL](backend/internal/api/queue_test.go) |
| 4 | Der Filter liest den Vorschauzustand aus SQL. Ein Hintergrundprozess prüft den Cache. | [Cache-Abgleich](backend/internal/trickplay/availability.go) und [SQL-Filter](backend/internal/api/catalog.go) |
| 5 | Die Suche aktualisiert geänderte Dokumente im Hintergrund. Das Speichern eines Tags ist unabhängig von Meilisearch. | [Änderungsprotokoll](backend/migrations/013_search_changes.up.sql) und [Suchtests](backend/internal/api/search_test.go) |
| 6 | Home liefert bis zu 20 Foto-Sets. Profile und Fotoübersicht laden jeweils 36 Elemente pro Seite. | [SQL-Seiten](backend/internal/api/photos.go) und [Browser-Tests](frontend/tests/app.spec.js) |
| 7 | Der Widerruf stoppt aktive Videodatenströme und HLS-Aufträge der betroffenen Sitzungen. | [Sitzungs- und Kontotests](backend/internal/api/security_test.go) |
| 8 | Der Player wiederholt den Abschluss mit derselben Kennung. Der Server zählt jede Kennung einmal. | [Player](frontend/src/lib/Player.svelte) und [Transaktion](backend/internal/api/interactions.go) |

Die neuen Browser-Tests prüfen außerdem die sichtbaren Checkboxen der Kontoverwaltung, ihre Tastaturbedienung und die übermittelten Werte. Hinweise zum Update stehen in der [README](README.md).

**Prüfung nach der Umsetzung.** 39 Go-Tests mit Race Detector und 40 Playwright-Tests bestanden. Auch `go vet`, Backend-Build, Svelte-Typprüfung und Frontend-Build waren erfolgreich. Der Integrationslauf mit separaten PostgreSQL-17- und Meilisearch-Instanzen umfasste Player und Kontoverwaltung mit Chromium gegen das Go-Backend. Der Wiederanlauf wurde mit gespeicherten Aufträgen simuliert, der Ausfall beim Trickplay-Abschluss mit einer absichtlich fehlgeschlagenen Transaktion. Der Test für Direct Play widerruft die Sitzung während der Übertragung. Die produktive Unraid-Installation und die NVIDIA-Hardware waren nicht Teil des Tests.

## P1 – Datenintegrität und Wiederanlauf

### 1. Bestätigte Whisparr-Ereignisse können bei einem Neustart verloren gehen

Die [Webhook-Route](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/import.go#L297-L303) antwortet mit HTTP 202, sobald der [Worker](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/whisparr/sync.go#L70-L87) den Auftrag annimmt. Während eines Scans hält der Worker bis zu 256 Ereignisse im Arbeitsspeicher. Ein Neustart verwirft noch unverarbeitete Ereignisse. Besonders folgenreich ist ein verlorenes [Löschereignis](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/whisparr/sync.go#L197-L205), da der [Vollscan](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/whisparr/sync.go#L254-L258) Filme ohne Datei überspringt und veraltete Einträge stehen bleiben können.

**Empfehlung.** Webhooks vor der Bestätigung in PostgreSQL speichern. Offene Aufträge nach einem Neustart in der richtigen Reihenfolge je Film fortsetzen. Wiederholungen müssen ohne doppelte Änderungen möglich sein und die Prüfung der Datei-ID erhalten.

**Prüffall.** Während eines Scans ein Löschereignis annehmen und das Backend unmittelbar nach HTTP 202 beenden. Nach dem Neustart muss der Auftrag verarbeitet werden. Eine inzwischen importierte Ersatzdatei muss erhalten bleiben.

### 2. Ein Lesefehler kann bestehende Fotodaten aus dem Katalog entfernen

Bei einem unerreichbaren Ziel eines `Pictures`-Symlinks vermerkt der [Scanner](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/scanner/scan.go#L233-L258) einen Lesefehler und kann ein unvollständiges Ergebnis ohne Abbruch zurückgeben. Der [Foto-Scan](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/whisparr/photos.go#L82-L85) übernimmt dieses Ergebnis. Die [Bereinigung](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/whisparr/sync.go#L504-L511) entfernt fehlende Bilddatensätze und leere, automatisch angelegte Sets ohne Tags. Die Originaldateien bleiben erhalten.

**Empfehlung.** Nur nach vollständiger Prüfung veraltete Einträge entfernen. Bei einem Lesefehler die bisherigen Datensätze des betroffenen Ordners erhalten, den Fehler melden und die Zugriffsrechte bei der Auslieferung weiterhin prüfen.

**Prüffall.** Ein Set importieren, sein Symlink-Ziel vorübergehend unerreichbar machen und erneut scannen. Bild- und Set-IDs müssen erhalten bleiben. Nach Wiederherstellung muss ein vollständiger Scan tatsächlich entfernte Bilder weiterhin erkennen.

### 3. Ein Trickplay-Auftrag kann bis zum Neustart unsichtbar bleiben

Der [Worker](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/trickplay/queue.go#L180-L222) setzt `running=true` und entfernt den Auftrag nach der Verarbeitung aus seiner lokalen Liste. Schlägt das abschließende Datenbank-Update fehl, kann die Reservierung bestehen bleiben. Andere Worker überspringen den Auftrag. Die [Statusanzeige](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/trickplay/queue.go#L141-L151) zählt ihn dann weder als aktiv noch als ausstehend.

**Empfehlung.** Reservierungen zeitlich begrenzen und laufend erneuern. Den Abschluss mit Zeitlimit und Wiederholungsversuchen absichern. Nur der aktuelle Besitzer darf die jeweilige Auftragsversion abschließen.

**Prüffall.** Bei zwei Workern den Datenbankzugriff während des Abschlusses unterbrechen. Nach der Wiederverbindung muss der Auftrag ohne Backend-Neustart abgeschlossen oder erneut übernommen werden. Eine neuere Auftragsversion darf dabei nicht verloren gehen.

## P2 – Performance

### 4. Der Filter für fehlendes Trickplay prüft Dateien vor der Seitenauswahl

Die [Katalogabfrage](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/catalog.go#L281-L315) ruft für jede passende Szene die [Verfügbarkeitsprüfung](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/trickplay/trickplay.go#L66-L91) auf. Bei 10.657 sichtbaren Videos sind pro Anfrage bis zu **31.971 Dateistatusprüfungen** für Original, VTT und WebP möglich. Das ist eine rechnerische Obergrenze. Auf Unraid können dabei ruhende Festplatten anlaufen.

**Empfehlung.** Den Vorschauzustand je Videoversion in PostgreSQL speichern, im Hintergrund mit dem Cache abgleichen und den Filter vor der Seitenauswahl in SQL anwenden. Die Sichtbarkeitsregeln müssen auch für Trefferzahlen gelten.

**Prüffall.** Mit einem großen Katalog mehrere Ergebnisseiten abrufen und die Dateizugriffe zählen. Ein Seitenwechsel sollte keine erneute Prüfung aller Medien auslösen. Eine entfernte Vorschau muss nach dem Hintergrundabgleich als fehlend erscheinen.

### 5. Meilisearch kann Suchanfragen und das Speichern von Tags blockieren

Bei veraltetem Index können [Suche und Vorschläge](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/catalog.go#L318-L322) auf die [Synchronisierung](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/search/manager.go#L131-L202) warten. Diese liest und prüft auch bei inkrementellen Änderungen alle Szenen und Performer. Beim [Anlegen eines eigenen Tags](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/interactions.go#L73-L88) ist die Datenbanktransaktion bereits abgeschlossen, wenn ein Indexfehler noch HTTP 503 auslösen kann.

**Empfehlung.** Änderungen bündeln und betroffene Dokumente im Hintergrund aktualisieren. Den Erfolg des Speicherns getrennt vom Indexstatus melden. Aktuelle Berechtigungen müssen auch bei verzögertem Index gelten.

**Prüffall.** Meilisearch beim Speichern eines Tags vorübergehend anhalten. Der gespeicherte Tag muss bestätigt werden und nach Wiederanlauf genau einmal im Index erscheinen. Ein zeitgleich entzogener Zugriff muss sofort wirksam bleiben.

### 6. Startseite und Detailseiten laden mehr Daten als angezeigt werden

Die [Startseite](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/catalog.go#L159-L161) lädt alle sichtbaren Foto-Sets und begrenzt die Ausgabe anschließend auf 20. [Detailseiten](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/catalog.go#L185-L198) filtern die Sets nach dem Laden. Die [Szenenabfragen für Performer und Studios](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/catalog.go#L102-L108) haben keine Seitenbegrenzung.

**Empfehlung.** Szenenzuordnung, Sortierung und Seitenbegrenzung in SQL anwenden. Weitere Ergebnisse bei Bedarf nachladen und nur die benötigten Vorschaulinks signieren.

**Prüffall.** Bei großen Studios die Anzahl geladener Datensätze und die Antwortgröße pro Seite messen. Beim Blättern müssen die Ergebnisse vollständig, stabil sortiert und frei von Duplikaten bleiben.

## P3 – Sitzungen und Wiedergabe

### 7. Laufende Direct-Play-Übertragungen können einen Widerruf überdauern

Das Backend prüft [Sitzung und Sichtbarkeit](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/video.go#L25-L41) bei jedem neuen Medienabruf. Für eine bereits begonnene [Direct-Play-Antwort](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/video.go#L166-L189) fehlt eine Verbindung zum späteren Sitzungswiderruf. Die laufende Übertragung kann nach einer Kontosperrung weiter Daten liefern. Die Einschränkung betrifft die bereits offene Antwort.

**Empfehlung.** Aktive Übertragungen und Transcoding-Aufträge ihrer Sitzung zuordnen. Beim Widerruf die betroffene Sitzung beenden, bei einer Kontosperrung alle Sitzungen des Kontos.

**Prüffall.** Zwei Sitzungen parallel abspielen lassen. Beim Widerruf einer Sitzung muss nur deren Übertragung enden. Eine anschließende Kontosperrung muss auch die zweite Übertragung stoppen.

### 8. Bei einem Verbindungsfehler kann das Wiedergabeende verloren gehen

Der [Player](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/frontend/src/lib/Player.svelte#L67-L79) setzt `finished` bereits vor der Serverbestätigung. Nach einem Fehler blockiert das Flag weitere Speicherversuche, auch beim Verlassen des Players. Die Szene kann unter „Weiterschauen“ verbleiben. Ein einfaches Wiederholen könnte bei verlorener Antwort den [Wiedergabezähler](https://github.com/robocop745/Nocturne/blob/0b16d0213f8157b99d346d7dd11c9a5ddb7313bc/backend/internal/api/interactions.go#L117-L120) mehrfach erhöhen.

**Empfehlung.** Ausstehende und bestätigte Abschlüsse unterscheiden. Das Wiedergabeende mit einer eindeutigen Kennung pro Wiedergabe senden und serverseitig nur einmal verbuchen.

**Prüffall.** Einmal die Anfrage vor dem Speichern und einmal die Antwort nach dem Speichern unterbrechen. Nach einem erneuten Versuch muss die Szene in beiden Fällen genau einmal als angesehen zählen.

## Prüfumfang und Ergebnisse

Die folgenden Ergebnisse stammen aus dem Review des oben verlinkten Commits. Die Integrationstests liefen mit separaten PostgreSQL- und Meilisearch-Instanzen.

| Prüfung | Ergebnis |
| --- | --- |
| Go-Tests einschließlich Integrationstests | 37 bestanden |
| Go Race Detector und `go vet` | Ohne Befund |
| Svelte-Typprüfung | 0 Fehler, 0 Warnungen |
| Frontend-Produktionsbuild | Erfolgreich |
| Playwright | 37 bestanden |

Zu den geprüften Schutzmaßnahmen gehören sitzungsgebundene Medien-URLs, serverseitige Sichtbarkeitsprüfungen, TOTP-Wiederverwendungsschutz, eingeschränkte FFmpeg-Protokolle und der Ausschluss von API-Antworten aus dem Service-Worker-Cache. Die Prüfung ergab keinen Hinweis auf eine kritische Sicherheitslücke.

Die acht Befunde beruhen auf der Quellcodeanalyse. Die vorgeschlagenen Ausfallszenarien wurden im Review nicht gezielt simuliert. Auf dem produktiven Unraid-Server und der Quadro P2000 fand kein Lasttest statt.
