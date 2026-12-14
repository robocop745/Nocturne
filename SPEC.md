# Nocturne – Architekturvertrag

## 1. Betrieb und Grenzen

Nocturne verwaltet eine private Bibliothek pro Installation mit mehreren Konten. PostgreSQL ist die verbindliche Datenquelle. Suche, Vorschaubilder und Streamsegmente sind rekonstruierbar. Nur der Go-Dienst liest Medien und spricht mit Whisparr v3 Eros. Die folgenden Abschnitte beschreiben den Zielzustand. Die Roadmap grenzt die Implementierung ab.

| Container | interner Port | persistente Pfade und Vertrauensgrenze |
|---|---|---|
| frontend | 3000 | SvelteKit adapter-node, einziger öffentlicher Einstieg hinter TLS, leitet /api an backend weiter |
| backend | 8080 | Chi, GORM, /media:ro, /appdata/config für geschützte Konfiguration, /appdata/cache für Derivate |
| postgres | 5432 | PostgreSQL 17, /var/lib/postgresql/data, nur internes Netz |
| meilisearch | 7700 | /meili_data, privater Index, keine Browser-Schlüssel |

Unraid kann jedes Image einzeln im selben benutzerdefinierten Netzwerk starten. Dienstnamen oder interne URLs konfigurieren, Hostpfade unter /mnt/user/appdata/nocturne getrennt zuordnen. Backend und Frontend laufen unter der gewünschten numerischen UID/GID. Datenbankrechte folgen dem offiziellen Image. Vor Upgrades pg_dump und Schlüssel separat sichern. Erst Datenbank und Suche, dann API und UI starten. /api/health liefert 503 bei Ausfall eines Dienstes. Migrationen laufen serialisiert vor HTTP-Start.

## 2. Relationales Modell

Die ausführbare Definition liegt in backend/migrations/001_init.up.sql. Lokale IDs sind bigint, Zeiten timestamptz, Laufzeiten Sekunden. Externe IDs ersetzen keine lokalen Schlüssel.

- users enthält eindeutige Namen ohne Beachtung der Großschreibung, Argon2id-PHC-Hash, Rolle admin oder user und optional verschlüsseltes TOTP-Secret. sessions speichert SHA-256-Digests zufälliger Sitzungstoken und absolutes Ablaufdatum. Löschen eines Kontos entfernt Sitzungen und persönliche Daten.
- whisparr_instances trennt Basis-URL und API-Schlüssel. Für Schlüssel und TOTP je einen AES-256-GCM-Umschlag aus Version, frischem 96-Bit-Nonce, Chiffrat und Authentifizierungstag speichern. Tabellenname und Datensatz-ID als AAD binden. Hauptschlüssel außerhalb der DB verwalten und bei Rotation neu verschlüsseln.
- scenes ist pro Instanz und Whisparr-ID eindeutig. StashID dient dem instanzübergreifenden Abgleich. Titel, Release-Datum, absoluter Containerpfad, Dauer, Breite, Höhe, Audio-/Videocodec und Studio-FK beschreiben das Medium. studios und performers halten Anzeigenamen und optionale StashIDs. scene_performers und scene_tags bilden n:m mit Rückwärtsindizes ab.
- tags trennt stashdb (Inhalt), whisparr (System, je Instanz) und custom (privat, je Eigentümer). user_tag_rules ordnet einem Konto Inhalts-Tags als allow oder deny zu. Jeder deny-Treffer sperrt die Szene. Bei aktiver Whitelist muss mindestens ein erlaubtes Tag passen, auch nach Löschung des letzten erlaubten Tags bleibt die Liste aktiv. Ohne Regeln ist der Zugriff frei. Private Labels ändern keine Rechte. Adminrechte für Verwaltung umgehen keine Medienfilter.
- picture_sets gruppiert pro Szene Unterordner. Der spätere Scanner prüft ausschließlich ./Pictures und ./photos neben der Videodatei, verwirft Symlink-Ausbrüche und aktualisiert pictures samt Dimensionen und WebP-Thumbnail-Pfad idempotent. govips erzeugt orientierungskorrigierte Derivate im Cache. has_pictures wird beim Scan in derselben Transaktion aus vorhandenen Bildern neu berechnet.
- user_scene_interactions enthält je Konto und Szene genau einen Stand mit Fortschritt, Anzahl abgeschlossener Wiedergaben, Favorit, optionalen 1–5 Sternen und Änderungszeit. Weiterschauen liest positive Fortschritte nach Aktualität. Bei Abschluss atomar Zähler erhöhen und Fortschritt zurücksetzen.

## 3. Suche

Index scenes mit Primärschlüssel id. Nach DB-Commit betroffene Dokumente per Upsert erneuern, Löschungen übertragen, bei Fehlern aus PostgreSQL vollständig in Schattenindex aufbauen und atomar tauschen. Keine Pfade, privaten Tags, Kontodaten oder Schlüssel indexieren.

- searchableAttributes in Rangfolge title, performers, studio, tags. Tippfehlertoleranz für Namen, exakte IDs als Filter.
- filterableAttributes sind tag_ids, performer_ids, studio_id, instance_id, has_pictures, release_date. Beispiel für zwei notwendige Gruppen und Ausschluss: (tag_ids = 3 OR tag_ids = 4) AND tag_ids = 9 AND NOT (tag_ids = 7).
- sortableAttributes sind release_date, title, duration_seconds, id. ID als stabiler zweiter Sortierschlüssel.
- Backend validiert Facetten und baut aus numerischen IDs geklammerte Filter. RBAC immer per AND ergänzen. Treffer vor Ausgabe gegen SQL prüfen. Bei veralteten Berechtigungen keine ungeprüften Facettenzahlen oder Snippets liefern. Bilder, Sprites und Segmente erben dieselbe Prüfung.

## 4. Wiedergabe

ffprobe ermittelt Streams. Bei kompatiblem Container und Codecs Direct Play mit HTTP Range und 206. Bei kompatiblem Video, aber ungeeignetem Container per FFmpeg Remux mit Stream Copy nach HLS, bei Bedarf nur Audio nach AAC umwandeln. Sonst nach Clientprofil skalieren und per h264_nvenc in abgestimmte Varianten mit synchronen Keyframes und viersekündigen fMP4-Segmenten kodieren. Ohne NVIDIA nur bei konfiguriertem CPU-Budget Software-Encoding zulassen. Safari nutzt natives HLS, andere MSE-Clients hls.js.

Der Go-Wrapper startet FFmpeg ohne Shell mit Kontext, begrenzt parallele Jobs, teilt identische Varianten je Quelldateiversion und beendet verwaiste Prozesse. Temporäre Dateien atomar veröffentlichen, Cache nach Größe und Alter räumen. Trickplay erzeugt alle zehn Sekunden ein kleines Frame, gruppiert Frames als WebP-Sprites und verknüpft Zeitbereiche per WebVTT xywh. NVIDIA benötigt Hosttreiber, Container Toolkit und video,compute,utility.

## 5. Sicherheit

Erststart unter PostgreSQL-Advisory-Lock mit explizitem Adminpasswort. Danach Bootstrap-Zugang aus der Umgebung entfernen. Argon2id mit 64 MiB, drei Durchläufen, zwei Lanes und individuellem Salt. Loginversuche pro Peer und parallele Hashes begrenzen. TOTP-Konten bis zur zweiten Faktorprüfung geschlossen halten. Opake Sitzung für 24 Stunden, HttpOnly, SameSite=Strict, Secure außer bei explizitem lokalem HTTP. Schreibzugriffe erfordern exakten Origin. Keine Tokens in Logs. TLS-Proxy begrenzt zusätzlich pro Client.

Spätere Medien-URLs per HMAC-SHA256 über Methode, kanonischen Ressourcenbezeichner, Sitzung und kurze Ablaufzeit signieren. Alle Playlist-Einträge separat signieren, konstantzeitlich prüfen, Sitzung und Rechte erneut prüfen. Keine frei wählbaren Dateipfade. PWA darf nur statische UI-Ressourcen offline speichern. Container mit minimalen Rechten, schreibgeschütztem Root-Dateisystem und separaten beschreibbaren Volumes betreiben.

## 6. Roadmap

- [x] Phase 1 – Schema, Bootstrap, Sitzungen, Health, responsive Shell und Deploymentbasis
- [ ] Phase 2 – Whisparr-v3-Import, Schlüsselverwaltung, inkrementeller Abgleich
- [ ] Phase 3 – Suche, Facetten, RBAC, Administration und TOTP
- [ ] Phase 4 – Player, Direct Play, HLS, NVENC und Trickplay
- [x] Phase 5 – Desktop- und Mobile-Frontend, Player, Fotogalerie und PWA gegen den unten definierten Vertrag
- [ ] Integration – Medien-API, govips-Derivate und persistente Interaktionen mit dem Go-Backend verifizieren
- [ ] Phase 6 – Lasttests, Sicherheitsprüfung, Wiederherstellung und Unraid-Release

## 7. Phase 5 – Webclient und Schnittstellen

### Stand und Grenzen

Der geprüfte Go-Stand bietet GET /api/health, POST /api/auth/login, POST /api/auth/logout und GET /api/auth/me. Phasen 2–4 sind im Repository noch offen. Die folgenden Medienrouten sind der **vom Webclient erwartete Vertrag**. Bis zur serverseitigen Implementierung zeigt der Client bei fehlenden Listenrouten eine Meldung an. Es gibt keine Testdaten im Produktivbetrieb. Das Admin-Menü ist auf den Systemstatus beschränkt. Der Server bleibt für Sitzung, Objektberechtigungen, Facetten, persönliche Daten und Signaturen verantwortlich.

### Navigation und Zustand

- Die SvelteKit-Shell prüft die Sitzung vor dem Mounten der Medienseiten. Bei abgelaufener Sitzung wird die Ansicht geschlossen. Die einzige gespeicherte UI-Präferenz ist die kompakte Seitenleiste.
- / zeigt vier horizontale Reihen. /library ist die kanonische Suchansicht, /library?favorite=1 die Favoritenansicht. Filteränderungen erzeugen History-Einträge. Laufende Texteingaben ersetzen nach 280 ms den aktuellen Eintrag. Neue Anfragen brechen überholte Suchen ab.
- /performers und /studios bieten lokale Namensfilter und Sortierung. /performers/{id} und /studios/{id} zeigen die zugehörigen Medien. /photos öffnet die Set-Übersicht. /scenes/{id}?set=6 springt zur Galerie, ?t=75 startet bei Sekunde 75, soweit der Browser Autoplay erlaubt.
- Die Web-App nutzt Same-Origin-Anfragen. Der SvelteKit-Proxy erlaubt nur definierte Pfade und Methoden. Er erhält Querystring, Cookie, Origin und Range-Header und reicht gestreamte Antworten mit Status 206 und Content-Range durch. Kein Browserzugriff auf Meilisearch oder Dateisystempfade.

### Erwartete API

Alle Pfade relativ zu /api. Die TypeScript-Typen in frontend/src/lib/catalog.ts definieren Feldnamen und optionale Werte. IDs sind positive, als JS-Zahl verlustfrei darstellbare Ganzzahlen. Listen ohne Treffer liefern leere Arrays. Für verweigerte Zugriffe 401 oder 403, für unbekannte Objekte 404 senden.

| Methode und Pfad | Verhalten |
|---|---|
| GET home | Home mit resume nach letzter Aktivität, recent und sets nach Eingang absteigend sowie favorites |
| GET suggest?q=… | Suggestions mit scenes, performers und tags, nur sichtbare Treffer |
| GET search | Results mit scenes, total und facets. 36 Einträge pro Seite, page ab 1 |
| GET performers, GET studios | Entity[] mit id, name, optionalem image und count |
| GET performers/{id}, GET studios/{id} | Profile mit aliases, metadata, scenes, sets und ggf. studios für Unterstudios |
| GET photos | PhotoSet[] mit Szenenbezug und Cover |
| GET scenes/{id} | Detail mit Tags, can_tag, persönlichen Werten, Sets samt Bildern und optionaler Trickplay-VTT |
| GET scenes/{id}/playback | Parameter quality (original, 1080, 720 oder 480) und offset_seconds. Antwort Stream mit mode, url und offset_seconds |
| GET media/{pfad} | Signierte Medien, Playlists, Segmente, VTT, Sprites, WebP-Thumbnails und Originalbilder. Pfadsegmente aus Buchstaben, Ziffern, Bindestrich und Unterstrich mit optionaler Dateiendung. Signaturen im Querystring |
| POST scenes/{id}/interaction | Ausschließlich übermittelte Felder ändern. JSON mit favorite (bool), rating (1–5 oder null) oder progress_seconds und ended (bool). Erfolg 204. Bei ended Fortschritt zurücksetzen und Zähler atomar erhöhen |
| POST scenes/{id}/tags | JSON mit name (1–64 Zeichen). Rechte prüfen, privates Label für Sitzungskonto verknüpfen, Tag mit source custom zurückgeben |

**Suchsemantik.** q enthält Text. tag und performer sind wiederholbare IDs mit tag_mode bzw. performer_mode (AND als Standard oder OR). exclude enthält wiederholbare Tag-IDs, von denen keine vorkommen darf. studio und height sind wiederholbare Werte mit OR innerhalb einer Dimension. pictures=1, unseen=1 und favorite=1 sind optionale Bedingungen. Gruppen werden per AND verknüpft. facets enthält tags, performers, studios und resolutions mit id, name und count. Bei Auflösungen ist id die Pixelhöhe. Auch gewählte Werte mit null Treffern müssen abwählbar bleiben. Die API muss personenbezogene Filter mit SQL abgleichen und darf keine gesperrten Facetten offenlegen. Die Felder für Höhe und Eingangsreihenfolge müssen bei der Umsetzung des Phase-3-Index ergänzt werden.

**Medienzeit.** direct bezeichnet die Originaldatei, remux und transcode HLS. Die Antwort nennt den tatsächlichen absoluten Beginn des zurückgegebenen Streams. Bei vollständigen Dateien ist er null. Der Client setzt die lokale Zeit auf Ziel minus Beginn. Für einen Transcode fordert er nach jedem Seek einen neuen Stream mit absoluter Zielzeit an. Die Wiedergabe meldet alle zehn Sekunden, beim Pausieren und am Ende die absolute Position. Bei Qualitätswechsel bleiben Position und Wiedergabestatus erhalten. VTT-Cues nutzen absolute Zeiten und relativ zur VTT auflösbare signierte WebP-URLs mit #xywh=x,y,w,h. Alle Ressourcen liegen unter /api/media/. Für spätes Laden, Range-Zugriffe und lange Sitzungen ist die Gültigkeit der URLs serverseitig zu berücksichtigen.

**Eingabe.** Leertaste oder K pausiert und startet. J/L oder Links/Rechts springen zehn Sekunden, M schaltet den Ton um und F öffnet Vollbild. Auf Touchscreens springen Doppeltipps links oder rechts. Eine Spreizgeste öffnet Vollbild, soweit der Browser dies zulässt. Die Lightbox unterstützt Wischen, Pfeiltasten, Zoom mit Verschieben, Diashow und Download.

### PWA und Prüfung

Die Installation benötigt HTTPS oder localhost. Android nutzt das Manifest, iOS das Apple-Touch-Icon und den Standalone-Modus. Der Service Worker speichert ausschließlich Build-Dateien und öffentliche statische Ressourcen. Offline-Navigation zeigt eine eigene Hinweisseite. API-Antworten, persönliche HTML-Seiten und Medien bleiben außerhalb des Caches.

Ab frontend mit Node 24, Chromium und FFmpeg mit libx264 und WebP-Unterstützung:

```sh
npm ci
npm run check
npm run build
npx playwright install chromium
npm test
```

Alternativ CHROMIUM_PATH auf ein vorhandenes Chromium setzen und den Browser-Download auslassen. Playwright startet den Produktionsbuild und einen separaten Testserver auf Loopback-Ports 4186/4187. Der Server erzeugt ein synthetisches Testvideo per FFmpeg und simuliert API-Antworten einschließlich der Startzeit eines Transcodes. Diese Tests prüfen die Client-Integration. Die Abnahme mit echtem Meilisearch-Index, NVENC, Rechteprüfung und Safari auf iOS steht aus.
