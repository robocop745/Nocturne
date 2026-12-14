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
- [ ] Phase 5 – Fotogalerie, govips, persönliche Interaktionen und Offline-Shell
- [ ] Phase 6 – Lasttests, Sicherheitsprüfung, Wiederherstellung und Unraid-Release
