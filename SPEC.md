# Nocturne – Architekturvertrag

## 1. Betrieb und Grenzen

Nocturne verwaltet eine private Bibliothek pro Installation mit mehreren Konten. PostgreSQL ist die verbindliche Datenquelle. Suche, Vorschaubilder und Streamsegmente sind rekonstruierbar. Nur der Go-Dienst liest Medien und spricht mit Whisparr v3 Eros. Die folgenden Abschnitte beschreiben den Zielzustand. Die Roadmap grenzt die Implementierung ab.

| Container | interner Port | persistente Pfade und Vertrauensgrenze |
|---|---|---|
| frontend | 3000 | SvelteKit adapter-node, einziger öffentlicher Einstieg hinter TLS, leitet /api an backend weiter |
| backend | 8080 | Chi, GORM, /media:ro, /appdata/config für geschützte Konfiguration, /appdata/cache für Derivate |
| postgres | 5432 | PostgreSQL 17, /var/lib/postgresql/data, nur internes Netz |
| meilisearch | 7700 | /meili_data, privater Index, keine Browser-Schlüssel |

Unraid kann jedes Image einzeln auf einer eigenen Docker-Bridge oder [im bestehenden br0 mit vier festen IPs](deploy/unraid/br0.md) starten. Bei br0 müssen Netzwerkregeln die internen Dienste abschirmen. Dienstnamen oder interne URLs konfigurieren, Hostpfade unter /mnt/user/appdata/nocturne getrennt zuordnen. Backend und Frontend laufen unter der gewünschten numerischen UID/GID. Datenbankrechte folgen dem offiziellen Image. Vor Upgrades pg_dump und Schlüssel separat sichern. Erst Datenbank und Suche, dann API und UI starten. /api/health liefert 503 bei Ausfall eines Dienstes. Migrationen laufen serialisiert vor HTTP-Start.

Beim Backend-Build verwendet APT für HTTPS das öffentliche CA-Bündel des Go-Basisimages. Das optionale BuildKit-Secret `build_ca` ergänzt die Vertrauenskette für Go-Module, APT und die npm-Installationsschritte im Frontend. Das kombinierte CA-Bündel des Backend-Builds liegt temporär im Arbeitsspeicher. Beide Container verwenden zur Laufzeit ihre regulären Vertrauensspeicher. [Konfiguration für TLS-Proxys](deploy/README.md#tls-beim-docker-build)

## 2. Relationales Modell

Die ausführbaren Definitionen stehen in [backend/migrations](backend/migrations). Der Stand umfasst 001 bis 013. Lokale IDs sind bigint, Zeiten timestamptz, Laufzeiten Sekunden. Externe IDs ersetzen keine lokalen Schlüssel.

- users enthält eindeutige Namen ohne Beachtung der Großschreibung, Argon2id-PHC-Hash, Rolle admin oder user und optional verschlüsseltes TOTP-Secret. sessions speichert SHA-256-Digests zufälliger Sitzungstoken und absolutes Ablaufdatum. Löschen eines Kontos entfernt Sitzungen und persönliche Daten.
- whisparr_instances trennt Basis-URL und API-Schlüssel. Für Schlüssel und TOTP je einen AES-256-GCM-Umschlag aus Version, frischem 96-Bit-Nonce, Chiffrat und Authentifizierungstag speichern. Tabellenname und Datensatz-ID als AAD binden. Hauptschlüssel außerhalb der DB verwalten und bei Rotation neu verschlüsseln.
- scenes ist pro Instanz und Whisparr-ID eindeutig. StashID dient dem instanzübergreifenden Abgleich. Titel, Release-Datum, absoluter Containerpfad, Dauer, Breite, Höhe, Audio-/Videocodec und Studio-FK beschreiben das Medium. studios und performers halten Anzeigenamen und optionale StashIDs. scene_performers und scene_tags bilden n:m mit Rückwärtsindizes ab.
- tags trennt stashdb (Inhalt), whisparr (System, je Instanz), local (gemeinsam, durch Admins verwaltet) und custom (privat, je Eigentümer). user_tag_rules ordnet einem Konto Inhalts-Tags und gemeinsame lokale Tags als allow oder deny zu. Jeder deny-Treffer sperrt die Szene. Bei aktiver Whitelist muss mindestens ein erlaubtes Tag passen, auch nach Löschung des letzten erlaubten Tags bleibt die Liste aktiv. Ohne Regeln ist der Zugriff frei. Private Labels ändern keine Rechte. Adminrechte für Verwaltung umgehen keine Medienfilter.
- picture_sets gruppiert pro Szene nach Sidecar-Hauptordner. Der Scanner prüft Pictures, Photos, Images und Gallery ohne Beachtung der Großschreibung neben der Videodatei, verwirft Symlink-Ausbrüche und aktualisiert pictures samt Dimensionen und WebP-Thumbnail-Pfad idempotent. Der Go-Wrapper um die FFmpeg-CLI erzeugt WebP-Derivate im Cache. has_pictures wird beim Scan in derselben Transaktion aus vorhandenen Bildern neu berechnet.
- mixes speichert id, user_id, name und query. Der Name ist pro Konto eindeutig. Beim Löschen des Kontos werden dessen Mixe entfernt. Gespeichert werden ausschließlich Suchparameter ohne Seitenzahl. Die Ergebnisse werden mit den aktuellen Regeln von visible_scene und den persönlichen Interaktionen neu berechnet.
- user_scene_interactions enthält je Konto und Szene genau einen Stand mit Fortschritt, Anzahl abgeschlossener Wiedergaben, Favorit, optionalen 1–5 Sternen und Änderungszeit. Weiterschauen liest positive Fortschritte nach Aktualität. Bei Abschluss atomar Zähler erhöhen und Fortschritt zurücksetzen.

### Lokale Kuratierung und Tag-Verwaltung

Die Daten fließen ausschließlich von Whisparr nach Nocturne. Die Anwendung liest Originale unter `/media:ro` über Dateideskriptoren. WebP-Vorschauen liegen im Cache. Katalogänderungen und virtuelle Namen liegen in PostgreSQL. Die Endpunkte verwenden die bestehende Sitzungs- und Origin-Prüfung.

| Route | Vertrag |
| --- | --- |
| POST /api/admin/inventory | Admin, lokaler Abgleich ohne Whisparr, 202 oder 409 bei belegtem Worker |
| GET /api/admin/library | Admin, liefert den globalen Bibliothekspfad als `{"path":"/media"}` |
| POST /api/admin/library | Admin, gleicher JSON-Aufbau. 204 gespeichert, 409 während Scan/Sync, 422 bei ungültigem oder unlesbarem Ordner |
| GET /api/admin/inventory?q= | Admin, optionaler Teilpfad, liefert running und bis zu 500 offene paths |
| POST /api/admin/curate | Admin, title (1–240 Zeichen), description, tags (bis zu 64 gemeinsame Namen) und paths (1–500 offene Dateien, höchstens ein Video). Für Änderungen id statt paths. 200 mit id, 409 bei veralteter Auswahl, 422 bei nicht lesbaren Medien |
| GET /api/labels | Eigene private Tags und für Admins auch gemeinsame lokale Tags, einschließlich unbenutzter Einträge |
| POST /api/labels | action=create mit name (1–64 Zeichen) und optional shared=true für Admins. rename mit id und name, delete mit id, assign und remove mit id, scene und optional set. 200 mit id, 404 bei fremder Zuordnung, 409 bei Namenskonflikt oder Löschung eines Tags mit aktiver Regel |

Die Übernahme prüft den Inventarstatus vor der Dateianalyse sowie transaktional vor dem Einfügen. Manuelle Szenen tragen manual=true und dürfen ohne Instanz und Whisparr-ID existieren. Fotoalben verwenden das erste Bild als Pfad und Vorschaubild, tragen photo_only=true und erhalten weder Videowiedergabe noch Trickplay. Bilder einer Auswahl bilden ein natürlich sortiertes manuelles Set. Die Übernahme ist auf 1 MiB JSON und vier Minuten Verarbeitung begrenzt. Pfadbasierte Zuordnungen setzen unveränderte Dateien voraus.

Beim späteren Import desselben Videopfads übernimmt Whisparr die Referenz auf die bestehende Szenen-ID. Lokale Titel, Beschreibungen, manuelle Sets und lokale Tag-Relationen bleiben erhalten. Bei einem Löschereignis oder Entfernen der Instanz lösen sich manuelle Szenen von der Quelle. Fehlende Dateien erscheinen beim Abgleich als Meldung.

Die Sicht effective_tags vereinigt scene_tags und set_tags ohne doppelte Treffer. Die Szene mit allen Foto-Sets ist die Einheit für Berechtigungen und Facetten. Gemeinsame Tags erscheinen im Suchtext und in tag_ids. Private Tags bleiben als IDs in custom_ids und sind nur über die sichtbaren Facetten des Eigentümers auflösbar. Änderungen erhöhen die Katalogrevision und wecken den Index-Worker. Für gefilterte Abfragen und Vorschläge synchronisiert die Suche bei abweichender Katalogrevision. manual=1 beschränkt die SQL-Auswahl vor der Facettenberechnung und wird auch in Mixen gespeichert.

## 3. Suche

PostgreSQL bleibt maßgeblich. Der Go-Prozess initialisiert scenes und performers mit Primärschlüssel id. Ein Neuaufbau schreibt in scenes_rebuild und performers_rebuild, wartet auf die Meilisearch-Tasks und tauscht beide Indizes atomar. POST /api/admin/search/reindex erfordert eine Admin-Sitzung und den korrekten Origin-Header. 202 bestätigt den Start, 409 lehnt einen zweiten gleichzeitigen Auftrag ab. GET /api/admin/search/status liefert running, stage, processed, optionale UTC-Zeitpunkte started_at und finished_at sowie ggf. error. Die Stufen waiting, scenes, performers, swap und done unterscheiden Wartezeit, Dokumentübertragung und Indexwechsel. Der Zähler steigt nach bestätigten Meilisearch-Batches. Erst nach erfolgreichem Indexwechsel ist der Lauf abgeschlossen. Bei einem Fehler bleiben die letzte Stufe und ein Hinweis zur Fehlersuche sichtbar. Die Statusabfrage wartet nicht auf die Schreibsperre des Indexers. Automatische Änderungen überschreiben diesen manuellen Status nicht.

- searchableAttributes für scenes in Rangfolge title, performer_names, performer_aliases, studio_name, parent_studio_name, tags, tag_aliases, description. performers durchsucht name und aliases.
- filterableAttributes für scenes sind id, tag_ids, tags, whisparr_tag_ids, custom_ids, performer_ids, studio_id, parent_studio_id, release_year, resolution_tier, video_codec, has_pictures und duration_minutes. Lokale Tag-IDs trennen StashDB, Whisparr, gemeinsame und private Zuordnungen. Nur die numerischen IDs privater Labels werden für Facetten indexiert. Namen privater Tags, Eigentümer, Sitzungen, Pfade und Verlauf bleiben außerhalb des Index.
- sortableAttributes sind release_date_unix, added_at_unix, duration_seconds und title. Ohne Suchtext ist der neueste Eingang zuerst sichtbar. Auflösungsstufen verwenden die Untergrenzen 2160 (4K), 1080 und 720, darunter SD mit Facetten-ID 480.
- Whisparr-Import und Lösch-Webhook signalisieren Änderungen nach dem Commit. Datenbanktrigger erhöhen zusätzlich eine transaktionale Katalogversion. Der Worker prüft spätestens beim nächsten Fünf-Sekunden-Takt auf Änderungen. Migration 013 erfasst betroffene Dokumente in `search_changes`. Seit Migration 015 erhält jedes betroffene Dokument pro Transaktion höchstens eine neue Revision. Der Import aktualisiert nur geänderte Tag- und Performerzuordnungen. Der Worker vergleicht für diese IDs die SHA-256-Digests der SQL-Projektionen, überträgt neue und geänderte Dokumente in Gruppen von bis zu 500 und löscht weggefallene IDs. Bei unklarem Schreibstatus folgt ein Neuaufbau. Der Betrieb ist auf einen indexierenden Backend-Prozess ausgelegt.
- Jede Suchanfrage und jedes Autocomplete erhält eine obligatorische ID-Menge aus visible_ids für das Sitzungskonto. Diese Menge berücksichtigt aktive Whitelist und alle Verbote, auch für Admins. Eine leere Menge ergibt keine Treffer. Filterausdrücke entstehen nur aus validierten Werten. Das Backend lädt Treffer aus SQL nach und prüft die Katalogversion vor der Antwort. Bei konkurrierenden Änderungen wiederholt es die Abfrage bis zu zweimal und liefert danach 503. Änderungen an Rechten gelten auch für bereits signierte Bild-URLs.
- Die Oberfläche erhält nur Facetten aus dem sichtbaren Katalog. Dynamische Zähler stammen aus facetDistribution. Persönliche Filter werden vor der Suche in SQL angewendet. Studios zählen direkte Unterstudios mit. Vorschläge suchen Szenen und Performer fehlertolerant, Tags per Teilzeichenfolge unter den sichtbaren Namen. Die ID-Mengen pro Anfrage skalieren mit der Bibliotheksgröße. Abfragen mit Textsuche oder zusätzlichen Indexfiltern und Vorschläge warten bei ausstehender Indexarbeit höchstens vier Sekunden pro Versuch auf die Revision. Danach melden sie HTTP 503. Die Laufzeit hängt von Bibliotheksgröße, Datenträger und parallelen Importen ab.

### Foto-Updates und Verfügbarkeit

Migration 011 trennt reine Änderungen an `picture_count` und `has_pictures` von der Katalogrevision. Ändert sich das Flag, hält `photo_index_queue` pro Szene die neueste Revision fest. Der Index-Worker liest bis zu 500 betroffene Szenen und bestätigt nur die eingelesenen Revisionen nach erfolgreicher Verarbeitung. Bei einem Fehler bleiben die Aufträge erhalten. Set-Tag-Änderungen einschließlich kaskadierender Löschungen ändern weiterhin die Katalogrevision.

Suchen mit aktueller Revision warten nicht auf Foto-Updates. PostgreSQL wendet `pictures=1` bzw. `has_pictures=true` zusammen mit den Zugriffsregeln vor Meilisearch an. Die ungefilterte Bibliothek (optional `page`) nutzt während des Neuaufbaus, bei einem Suchdienstfehler oder nach zwei Sekunden Wartezeit auf Meilisearch die SQL-Verzeichniszähler und die freigegebenen Szenen aus `search_scenes`. Seiten umfassen jeweils 36 Szenen. Die abschließende Revisionsprüfung gilt für beide Wege. Bei ausstehender Indexrevision, einem Suchdienstfehler oder nach zwei Sekunden Wartezeit liefert PostgreSQL auch Ergebnisse und Facetten für vollständig in SQL ausgewertete Filter (fehlende Metadaten oder Vorschauen, Favoriten, ungesehen, manuell und Fotos). Die Auswahl bleibt auf die freigegebenen Treffer beschränkt. Abfragen, die Meilisearch benötigen, etwa Freitext, liefern bei Ausfall HTTP 503.

## 4. Wiedergabe

Der Player fordert pro Tab eine Variante an. Die folgende Auswahl gilt ohne zusätzliche Kontolimits. Die beim Import ermittelten Streamdaten bestimmen den Modus.

| Anfrage | Ausgabe |
| --- | --- |
| Original, MP4/M4V mit H.264 und AAC, MP3 oder ohne Audio | Direct Play über `source.mp4` mit HTTP Range und 206 |
| Original, H.264 mit anderem Container oder Tonformat | HLS-Remux mit Videokopie und AAC-Stereo. ffprobe sucht den vorherigen Keyframe, der Player überspringt die Restzeit. |
| Anderer Videocodec oder explizit 1080p, 720p, 480p | HLS mit H.264 und AAC. FFmpeg erhält die absolute Startzeit per `-ss` vor `-i`. Original behält die Quellhöhe auf gerade Pixel gerundet. |

Standard in Go, Compose und Unraid ist `TRANSCODER_HWACCEL=cpu` mit libx264. Die CPU-Konfiguration benötigt weder eine GPU noch eine NVIDIA-Runtime. Das optionale Compose-Overlay docker-compose.nvidia.yml setzt eine installierte NVIDIA-Runtime und NVIDIA_VISIBLE_DEVICES mit Geräte-UUID voraus. Bei `TRANSCODER_HWACCEL=auto` oder `nvenc` prüft ein echter Encode beim Start den Treiberzugriff. FFmpeg versucht CUDA-Decoding mit scale_cuda und h264_nvenc, danach Software-Decoding mit NVENC und schließlich libx264 mit veryfast. Bei `cpu` entfällt der GPU-Test. Ein Wechsel ist nur vor Veröffentlichung der ersten Playlist möglich, damit Initialisierung und Fragmente dieselbe Spur beschreiben. Safari nutzt natives HLS, andere MSE-Clients hls.js.

HEVC/H.265 Main und Main 10 werden standardmäßig auch bei Originalqualität als H.264/HLS ausgeliefert. Für Transcodes mit `users.output_codec=hevc` und Playback-Parameter `hevc=1` versucht FFmpeg zuerst HEVC mit hvc1-Kennung über hevc_nvenc oder libx265. Vor Veröffentlichung bleibt H.264 als Rückfall verfügbar. Der Player signalisiert HEVC nur bei Unterstützung von nativem HLS und hvc1 und fordert bei einem Medienfehler einmal H.264 ab der aktuellen Position an. Die Transcode-Antwort enthält codec, quality und encoder der veröffentlichten Variante. ffprobe prüft die Transferfunktion der Videospur. Bei SDR bleibt 10 Bit eine reine Frage der Quantisierung. Bei PQ oder HLG nimmt die Pipeline BT.2020 an und rechnet mit zscale und tonemap in linearer Gleitkommadarstellung nach BT.709 SDR um. Das Ergebnis ist 8-Bit-YUV 4:2:0 mit begrenztem Wertebereich. Für HDR übernimmt die CPU Decodierung und Filter, optional übernimmt NVENC die Kodierung. Fehlen die HDR-Filter, bleibt die normale CPU-Konvertierung verfügbar. Ohne korrekte HDR-Kennzeichnung oder Tone-Mapping kann die Farbdarstellung abweichen.

Migration 005 ergänzt die optionalen Felder für GET und POST admin/users. Unveränderte Clients können sie beim Speichern weglassen. Alle numerischen Limits sind standardmäßig 0 und damit auf Kontoebene deaktiviert.

| Feld | Bedeutung |
| --- | --- |
| max_mbps, mobile_mbps | 0–100 Mbit/s. Mobil gilt der kleinere positive Wert. Der Browser signalisiert grobe Zeigereingabe über mobile=1, zusätzlich erkennt der Server Mobile im User-Agent. Nur das allgemeine Limit ist geräteunabhängig erzwingbar. Jede wirksame Bitratengrenze erzwingt Transcoding mit VBV, 220 kbit/s Reserve für AAC und Container sowie zwei Sekunden Puffer. |
| max_height | 0, 480, 720, 1080 oder 2160. Größere Profile und Originale mit unbekannter oder zu großer Höhe werden auf das Limit gesetzt. |
| max_transcodes | 0–8. Aktive Transcode-Sitzungen aller Tabs und Logins eines Kontos zählen gemeinsam, Remux und Direct Play zählen nicht mit. HTTP 429 bei Überschreitung. |
| output_codec | h264 als Standard oder hevc als Präferenz für geeignete Clients |

Änderungen an den Wiedergabeoptionen beenden die HLS-Sitzungen des Kontos. Neue Medienabrufe prüfen die Grenzen erneut, einschließlich signierter URLs. Beim Widerruf einer Sitzung beendet das Backend ihre aktiven Videoübertragungen und HLS-Aufträge. Kontosperren, Rollenwechsel und administrative Passwortänderungen beenden alle Wiedergaben des Kontos. Änderungen an Freigaben, Sperren, gemeinsamen Tags und importierten Szenen lösen eine erneute Sichtbarkeitsprüfung der betroffenen Übertragungen und HLS-Aufträge aus. Entfällt der Zugriff, endet die Übertragung. Bereits an den Browser übertragene Daten können noch im Puffer liegen. POST scenes/{id}/stop mit client beendet beim Verlassen des Players den zugehörigen Auftrag der aktuellen Sitzung. Bei Verbindungsabbruch greift die Inaktivitätsfrist.

Unter `/api/media/video/{id}/{client}/{job}/` liefert der Server eine wachsende EVENT-Playlist `index.m3u8`, `init.mp4` und `segN.m4s`. Beim Transcoding beträgt die Zielsegmentdauer zwei Sekunden. Beim Remux bestimmen vorhandene Keyframes die Grenzen bei vier Sekunden Zieldauer. Der Player springt innerhalb gepufferter Bereiche ohne Prozessneustart. Bei HLS misst `startup_ms` im Backend-Log die Zeit vom Start des Workers bis zur ersten veröffentlichten Playlist. Der Manager hält maximal acht HLS-Sitzungen. Ein neuer Abruf derselben Kombination aus Sitzung und Tab beendet den bisherigen Prozess. Nach drei Minuten ohne Asset-Abruf räumt der Server die Sitzung auf. Unter `/appdata/cache/transcode` löscht er Sitzungsordner erst nach Prozessende und verwaiste Ordner beim Neustart. Das Volume muss Platz für die restliche Laufzeit aktiver Streams bieten.

Nach erfolgreichem Import und beim Wiedergabestart prüft ein Hintergrundworker den Trickplay-Cache in `/appdata/cache/trickplay`. Szene, Pfad, Größe und Änderungszeit bestimmen die Version. Ein WebP enthält bis zu 1600 Kacheln mit 160 × 90 Pixeln, normalerweise im Zehnsekundenabstand. `preview.vtt` verweist auf `sheet.webp#xywh=…`. Während der Erstellung antwortet der Server mit 202. Der Player versucht es erneut.

## 5. Sicherheit

Erststart unter PostgreSQL-Advisory-Lock mit explizitem Adminpasswort. Danach Bootstrap-Zugang aus der Umgebung entfernen. Argon2id mit 64 MiB, drei Durchläufen, zwei Lanes und individuellem Salt. Loginversuche pro ermittelter Client-IP und parallele Hashes begrenzen. TOTP-Konten bis zur zweiten Faktorprüfung geschlossen halten. Opake Sitzung für 24 Stunden, HttpOnly, SameSite=Strict, Secure außer bei explizitem lokalem HTTP. Schreibzugriffe erfordern exakten Origin. Keine Tokens in Logs. TLS-Proxy begrenzt zusätzlich pro Client.

Jeder Medienabruf prüft die aktive Sitzung, eine HMAC-SHA256-Signatur über GET, Pfad, Ablaufzeit und Sitzung sowie die aktuelle Sichtbarkeit in PostgreSQL. Die Signaturen gelten für Fotos und VTT eine Stunde, für Video, einzeln signierte HLS-Ressourcen und Sprites zwölf Stunden, höchstens bis zum Backend-Neustart oder Sitzungsende. Der Server öffnet Originalbilder und Videos ausschließlich über Datenbankpfade mit os.OpenInRoot unter /media. Die Lightbox nutzt die signierte view-URL für Anzeige und Vorladen sowie original für den unveränderten Download. TIFF wird anhand des Headers erkannt, auch mit JPG-Endung. Die Anzeige verwendet bei TIFF eine beim ersten Abruf erzeugte WebP-Kopie im Bildcache (maximal 4096 Pixel pro Seite). PWA darf nur statische UI-Ressourcen offline speichern. Container mit minimalen Rechten, schreibgeschütztem Root-Dateisystem und separaten beschreibbaren Volumes betreiben.

## 6. Roadmap

- [x] Phase 1 – Schema, Bootstrap, Sitzungen, Health, responsive Shell und Deploymentbasis
- [x] Phase 2 – Whisparr-v3-Import, Schlüsselverwaltung, inkrementeller Abgleich
- [x] Phase 3 – Meilisearch, Facetten, Tag-RBAC, Dashboard, Verzeichnisse und persönliche Interaktionen
- [x] Kontoverwaltung und TOTP
- [x] Phase 4 – Player, Direct Play, HLS, NVENC und Trickplay
- [x] Phase 5 – Desktop- und Mobile-Frontend, Player, Fotogalerie und PWA gegen den unten definierten Vertrag
- [x] Integration – Video-API mit dem Go-Backend verifizieren
- [x] Phase 6 – Security-Hardening, TOTP, Proxy-Limits, Admin-UI und Unraid-Vorlagen
- [x] Phase 7 – Eindeutige Sidecars, Schutz von Tag-Regeln, verzögerter Playback-Start und Cache-Grenzen
- [x] Phase 8 – Katalogskalierung, verlinkte Bilder, inkrementelle Medienanalyse, HLS und Betriebsdiagnose

## 7. Phase 5 – Webclient und Schnittstellen

### Stand und Grenzen

Der geprüfte Go-Stand bietet GET /api/health, POST /api/auth/login, POST /api/auth/logout und GET /api/auth/me. Phase 2 stellt zusätzlich den Import, GET /api/photos, GET /api/scenes/{id} und signierte Bildabrufe bereit. Phase 3 ergänzt Suche, Home-Reihen, Verzeichnisse, persönliche Schreibzugriffe und GET /api/tags. Phase 4 verbindet Player und Galerie mit den signierten Medienrouten. Es gibt keine Testdaten im Produktivbetrieb. Phase 6 ergänzt Profil und Administration gemäß Abschnitt 9. Der Server bleibt für Sitzung, Objektberechtigungen, Facetten, persönliche Daten und Signaturen verantwortlich.

### Navigation und Zustand

- Die SvelteKit-Shell prüft die Sitzung vor dem Mounten der Medienseiten. Bei abgelaufener Sitzung wird die Ansicht geschlossen. Die kompakte Seitenleiste wird lokal gespeichert, Sprache und Mixe sind kontogebunden.
- / zeigt gefüllte Medienreihen horizontal. Leere Reihen folgen als kompakte Hinweise mit Links zur passenden Übersicht. Admins können von dort und aus der leeren Fotoübersicht über /admin?tab=whisparr direkt zur Scan-Konfiguration wechseln. Auf / und /library stehen zusätzlich persönliche Mixe und drei Schnell-Mixe für height=2160&unseen=1, pictures=1 und favorite=1&unseen=1 bereit. Ein Klick auf eine Mix-Karte öffnet /library mit den zugehörigen Parametern. Speichern und Löschen erfolgen in der Bibliothek.
- Auf kleinen Bildschirmen stehen vier Schnellfilter in zwei Zeilen. Die Metadatenprüfung und die Tag-Verwaltung liegen im Filterdialog. Mixe und Szenen rasten beim Wischen oder Blättern auf ganzen Karten ein. Die Hauptaktion unter dem Player wechselt zwischen Abspielen, Fortsetzen und Pause. Der Galerie-Sprung lässt die aktive Wiedergabe bestehen. Die mobile Navigation berücksichtigt seitliche und untere Safe-Area-Abstände.
- /library ist die kanonische Suchansicht, /library?favorite=1 die Favoritenansicht. Filteränderungen erzeugen History-Einträge. Laufende Texteingaben ersetzen nach 280 ms den aktuellen Eintrag. Neue Anfragen brechen überholte Suchen ab.
- /performers und /studios bieten lokale Namensfilter und Sortierung. /performers/{id} und /studios/{id} zeigen die zugehörigen Medien. /photos öffnet die Set-Übersicht. /scenes/{id}?set=6 springt zur Galerie, ?t=75 startet bei Sekunde 75, soweit der Browser Autoplay erlaubt.
- Die Web-App nutzt Same-Origin-Anfragen. Der SvelteKit-Proxy erlaubt nur definierte Pfade und Methoden. Er erhält Querystring, Cookie, Origin und Range-Header und reicht gestreamte Antworten mit Status 206 und Content-Range durch. Kein Browserzugriff auf Meilisearch oder Dateisystempfade.

### Erwartete API

Das Frontend verwendet den typisierten UI-Wortschatz in frontend/src/lib/i18n.svelte.ts. Deutsch ist die Rückfallsprache, Englisch wird bei englischer Browsersprache oder expliziter Profilwahl aktiviert. Die Sprachwahl folgt dem Konto über Geräte hinweg. Vor der Anmeldung und auf der Offline-Seite gilt die Browsersprache. Medienfelder bleiben unverändert. Szenen-Karten unterstützen Maus und Tastatur, die Detailansicht bietet bei offenem Fortschritt einen direkten Wiedereinstieg.

Alle Pfade relativ zu /api. Die TypeScript-Typen in frontend/src/lib/catalog.ts definieren Feldnamen und optionale Werte. IDs sind positive, als JS-Zahl verlustfrei darstellbare Ganzzahlen. Listen ohne Treffer liefern leere Arrays. Für verweigerte Zugriffe 401 oder 403, für unbekannte Objekte 404 senden.

| Methode und Pfad | Verhalten |
|---|---|
| GET home | Home mit resume nach letzter Aktivität, recent und sets nach Eingang absteigend sowie favorites |
| GET mixes | Eigene Mixe als Liste mit id, name, query, neueste zuerst |
| POST mixes | name mit 1–64 Zeichen und query als URL-Querystring ohne Fragezeichen, maximal 4096 Byte. 201 mit Mix, 409 bei gleichem Namen, 400 bei ungültigen Filtern |
| POST mixes/delete | id des eigenen Mixes. 204 bei Erfolg, 404 bei fremder oder unbekannter ID |
| GET suggest?q=… | Suggestions mit scenes, performers und tags, nur sichtbare Treffer |
| GET search | Results mit scenes, total und facets. 36 Einträge pro Seite, page ab 1 |
| GET performers, GET studios | Entity[] mit id, name, optionalem image und count |
| GET performers/{id}, GET studios/{id} | Profile mit aliases, metadata, scenes, sets und ggf. studios für Unterstudios. `page` und `set_page` blättern getrennt ab 1 mit jeweils 36 Einträgen. `count` und `set_count` geben die Gesamtzahlen an |
| GET photos | Erste 36 Foto-Sets als PhotoSet[]. Mit `?page=1` und folgenden Seiten ein Objekt mit `sets` und `total`. Bei leeren Folgeseiten bleibt die Gesamtzahl erhalten. Die Oberfläche wechselt zur letzten gültigen Seite und behält auf Profilen die jeweils andere Seitenauswahl bei. |
| GET scenes/{id} | Detail mit Tags, can_tag, persönlichen Werten, Sets samt Bildern und optionaler Trickplay-VTT |
| GET scenes/{id}/playback | Parameter quality (original, 1080, 720 oder 480) sowie offset_seconds und optional client (Tab-ID). Antwort Stream mit mode, url, offset_seconds und bei Transcoding encoder (cpu oder nvenc) |
| POST admin/trickplay?id={id} | Vorschau für eine sichtbare Szene neu erzeugen, nur Admin mit passendem Origin, 202 |
| GET media/{pfad} | Signierte Medien, Playlists, Segmente, VTT, Sprites, WebP-Thumbnails und Originalbilder. Pfadsegmente aus Buchstaben, Ziffern, Bindestrich und Unterstrich mit optionaler Dateiendung. Signaturen im Querystring |
| POST scenes/{id}/interaction | Ausschließlich übermittelte Felder ändern. JSON mit favorite (bool), rating (1–5 oder null) oder progress_seconds und ended (bool). Erfolg 204. Bei ended Fortschritt zurücksetzen und Zähler atomar erhöhen. Für Abschlussmeldungen mit `playback_id` (32 kleine Hexziffern) pro Konto, Szene und Kennung nur einmal zählen. Der Player wiederholt vorübergehend fehlgeschlagene Abschlüsse bis zu dreimal mit derselben Kennung |
| POST scenes/{id}/tags | JSON mit name (1–64 Zeichen). Rechte prüfen, privates Label für Sitzungskonto verknüpfen, Tag mit source custom zurückgeben |

**Suchsemantik.** q enthält Text. tag und performer sind wiederholbare IDs mit tag_mode bzw. performer_mode (AND als Standard oder OR). exclude enthält wiederholbare Tag-IDs, von denen keine vorkommen darf. studio und height sind wiederholbare Werte mit OR innerhalb einer Dimension. pictures=1, unseen=1 und favorite=1 sind optionale Bedingungen. Gruppen werden per AND verknüpft. facets enthält tags, performers, studios und resolutions mit id, name und count. Bei Auflösungen ist id die Pixelhöhe. Auch gewählte Werte mit null Treffern müssen abwählbar bleiben. Die API muss personenbezogene Filter mit SQL abgleichen und darf keine gesperrten Facetten offenlegen. Alternative Parameter sind include_tags, exclude_tags, performers, studios, resolution, has_pictures, unwatched_only und favorites_only. Listen dürfen auch kommasepariert sein. year oder release_year wählen Jahre aus. min_year, max_year, min_duration und max_duration setzen inklusive Grenzen in Jahren bzw. Minuten. Ungesehen bedeutet watch_count gleich null.

**Metadatenfilter.** GET search akzeptiert zusätzlich einen Wert für missing. Die Prüfung schränkt die erlaubte Szenenmenge vor Meilisearch ein und wirkt dadurch auch auf Gesamtzahl, Facetten und Pagination. Dateiprüfungen laufen nur beim jeweiligen Filter und lösen keine Generierung aus.

| missing | Treffer |
| --- | --- |
| performers | Keine Zuordnung in scene_performers |
| tags | Weder StashDB-Inhaltstag noch Whisparr-System-Tag. Persönliche Tags bleiben unberücksichtigt |
| thumbnail | Fehlender oder ungültiger Poster-Schlüssel oder keine reguläre, nicht leere WebP-Datei im Bildcache |
| trickplay | Quelldatei nicht verfügbar oder zur aktuellen Dateiversion fehlt die VTT- oder WebP-Datei bzw. sie ist leer |

**Medienzeit.** direct bezeichnet die Originaldatei, remux und transcode HLS. Die Antwort nennt den tatsächlichen absoluten Beginn des zurückgegebenen Streams. Bei vollständigen Dateien ist er null. Der Client setzt die lokale Zeit auf Ziel minus Beginn. Für Remux und Transcode fordert er nach jedem Seek einen neuen Stream mit absoluter Zielzeit an. Die Wiedergabe meldet alle zehn Sekunden, beim Pausieren und am Ende die absolute Position. Bei Qualitätswechsel bleiben Position und Wiedergabestatus erhalten. VTT-Cues nutzen absolute Zeiten und relativ zur VTT auflösbare signierte WebP-URLs mit #xywh=x,y,w,h. Alle Ressourcen liegen unter /api/media/. Für spätes Laden, Range-Zugriffe und lange Sitzungen ist die Gültigkeit der URLs serverseitig zu berücksichtigen.

**Eingabe.** Leertaste oder K pausiert und startet. J/L oder Links/Rechts springen zehn Sekunden, M schaltet den Ton um und F öffnet Vollbild. Der Player merkt sich Lautstärke und Stummschaltung pro Browser-Tab. Bei fokussiertem Lautstärkeregler ändern die Pfeiltasten den Pegel. Auf Geräten, die nur die Systemlautstärke zulassen, bleibt die Stummschaltung verfügbar. Ein Doppelklick auf das Video wechselt den Vollbildmodus. Auf Touchscreens springen Doppeltipps links oder rechts. Ein Tipp zeigt die Bedienelemente an. Bei sichtbaren Bedienelementen pausiert ein Tipp mittig oberhalb der Zeitleiste. Eine Spreizgeste öffnet Vollbild, soweit der Browser dies zulässt. Die Lightbox unterstützt Wischen, Pfeiltasten, Zoom mit Verschieben, Diashow und Download.

### PWA und Prüfung

Die Installation benötigt HTTPS oder localhost. Android nutzt das Manifest, iOS das Apple-Touch-Icon und den Standalone-Modus. Der Service Worker speichert ausschließlich Build-Dateien und öffentliche statische Ressourcen. Offline-Navigation zeigt eine eigene Hinweisseite. API-Antworten, persönliche HTML-Seiten und Medien bleiben außerhalb des Caches.

Ab frontend mit Node 24, npm 11, Chromium und FFmpeg mit libx264 und WebP-Unterstützung. Die HEVC-Integration verwendet zusätzlich libx265 für Testquellen sowie zscale und tonemap.

```sh
npm ci
npm run check
npm run build
npm run browser:install
npm test
```

Alternativ CHROMIUM_PATH auf ein vorhandenes Chromium setzen und den Browser-Download auslassen. Playwright startet den Produktionsbuild und einen separaten Testserver auf Loopback-Ports 4186/4187. Der Server erzeugt ein synthetisches Testvideo per FFmpeg und simuliert API-Antworten einschließlich der Startzeit eines Transcodes. Diese Tests prüfen die Client-Integration. Der zusätzliche Test mit TEST_LIVE_PLAYER=1 in backend/test-import.sh nutzt den gebauten SvelteKit-Proxy, Chromium, das Go-Backend und echtes FFmpeg. Er prüft Direct Play, Timeline-Vorschau, CPU-HLS, Seeking und Foto-Download sowie mit TEST_MEILI_URL Scan und Reindex im Admin-Dashboard. Die Go-Integration prüft außerdem PostgreSQL, Meilisearch, Range und nachträgliche RBAC-Sperren. Die Hardwareabnahme mit NVIDIA und Safari auf iOS steht aus.

## 8. Phase 2 – Eros-Import und Fotos

### Instanzverwaltung

Alle Admin-Routen erfordern eine gültige Admin-Sitzung, bei Änderungen zusätzlich den exakten PUBLIC_ORIGIN als Origin-Header. Der Proxy akzeptiert die folgenden Routen. Administration → Whisparr stellt die zugehörigen Formulare bereit.

| Anfrage | Antwort und Wirkung |
|---|---|
| GET /api/admin/whisparr | 200, Array mit id, url und mappings ohne Zugangsdaten |
| POST /api/admin/whisparr | JSON mit url, api_key und mappings. Nach erfolgreichem GET /api/v3/system/status folgt 201 mit instance und einmaligem webhook_token |
| PUT /api/admin/whisparr | JSON wie POST mit id. Bei gleicher URL darf api_key entfallen. Live-Test vor Speicherung, 200 mit Instanz |
| DELETE /api/admin/whisparr?id=1 | 204. Löscht Instanz und zugehörige Szenen einschließlich Verknüpfungen und Verlauf aus PostgreSQL. Die Medien bleiben erhalten |
| POST /api/admin/whisparr/test | JSON mit id oder neuen Zugangsdaten, 204 bei Erfolg, sonst 502 bei fehlgeschlagenem Verbindungstest |
| POST /api/admin/whisparr/rotate | JSON mit id. 200 mit einmaligem webhook_token, der bisherige Token erlischt sofort |
| POST /api/admin/whisparr/scan | 202 für alle konfigurierten Instanzen in ID-Reihenfolge, 422 ohne Instanzen, 409 bei belegtem Worker |
| POST /api/admin/whisparr/sync | JSON mit id, 202 für asynchronen Vollimport, 409 während eines laufenden Jobs |
| GET /api/admin/whisparr/status | 200 mit running, queued, processed, failed und optional error für den letzten Durchlauf einschließlich nachfolgender Events sowie scan für den letzten manuellen Lauf |
| POST /api/webhooks/whisparr | JSON mit eventType, movie.id und ggf. movieFile.id sowie deleteReason. Authentifizierung über X-Webhook-Token statt Sitzung. Test liefert 204, akzeptierte Jobs 202 |

Beispiel für die Instanzkonfiguration (api_key durch den echten Schlüssel ersetzen):

```json
{"url":"http://whisparr:6969","api_key":"…","mappings":[{"from":"/data/media","to":"/media"}]}
```

Der längste passende Verzeichnisprefix gewinnt. Ohne Mapping müssen die gelieferten Pfade bereits unter /media liegen. Admin-Ziele sind vertrauenswürdige interne Dienste. Die API folgt keinen Redirects. Nur Anfragen an dieselbe Origin erhalten den API-Key. Externe Cover werden nur über HTTPS von stashdb.org und Subdomains geladen.

### Eros-Metadaten

Der Import löst eingebettete `credits` und `performerForeignIds` zuerst über das Performer-Verzeichnis auf. Fehlen Zuordnungen, fragt er `GET /api/v3/credit?movieId=<Whisparr-ID>` ab. Dort unterstützt er flache Cast-Einträge mit `personName`, `foreignId` bzw. `performerForeignId` und `images`. Getrennte Listen mit mehreren Namen und IDs werden nicht anhand ihrer Position verknüpft. Bei fehlgeschlagenem Abruf oder leerer Besetzung bleiben bisherige Zuordnungen erhalten.

Für die Szenenvorschau hat `poster` Vorrang vor `screenshot`. Fanart und lokale Foto-Sets bleiben getrennt. Fehler bei der Credit-Abfrage oder beim Laden aller angebotenen Poster und Screenshots erscheinen unter **Meldungen** als `Credits` oder `Poster`. Ein erfolgreicher Folgeimport aktualisiert diese Meldungen.

### Status im WebUI

Administration → System bietet den Bibliotheks-Scan und den Reindex getrennt an. Im sichtbaren Tab werden beide Statuswerte alle drei Sekunden abgefragt. Der einzelne Full-Sync unter Whisparr und der Bibliotheks-Scan verwenden dieselbe Importpipeline einschließlich ffprobe und Fotoordnern. scan enthält running, instances, completed, processed, failed, optional started_at, finished_at und error. completed zählt geprüfte Instanzen, processed erfolgreich importierte Szenen und failed fehlgeschlagene Szenen oder Instanzabrufe. Die Prüfung weiterer Instanzen läuft nach einem Fehler weiter. Nachfolgende Webhooks überschreiben scan nicht. Beide manuellen Statuswerte liegen im Arbeitsspeicher und gehen beim Backend-Neustart verloren.

### Medienmeldungen

GET /api/admin/issues liefert nur für Admins die 500 neuesten offenen Einträge in issues aus PostgreSQL. `media_issues` speichert seen_at, instance_id, movie_id, event, path und reason. Wiederholungen derselben Kombination aus Instanz, Film, Ereignis und Pfad aktualisieren die Meldung. Gründe sind kontrollierte Codes für Mapping-, Datei-, FFprobe-, Thumbnail-, Datenbank-, Whisparr- und Webhook-Fehler. Seit Migration 014 bleiben endgültig fehlgeschlagene Webhooks mit Ereignistyp, Datei-ID, Versuchszahl und Fehlergrund in `webhook_inbox`. Die Meldungsliste enthält auch diese Einträge mit `delivery_id`. HTTP-Fehler enthalten den Statuscode. Tokens, Antworttexte und rohe Fehlerobjekte werden nicht übernommen.

Nach dem letzten Instanzabruf eines manuellen Laufs vergleicht der Worker reguläre Videos und unterstützte Bilder im gesamten Medienbaum mit scenes und pictures. Er folgt beim Durchlaufen des Medienbaums keinen Symlinks. Der Abgleich ersetzt die Inventarmeldungen (Instanz 0) in einer Transaktion. Erfolgreiche Importe und tatsächlich zugeordnete Löschereignisse bereinigen objektbezogene Fehler. Fehlgeschlagene Webhooks bleiben separat sichtbar. Administration → Meldungen aktualisiert sich alle fünf Sekunden und bietet einen erneuten vollständigen Scan. Dieser liest den aktuellen Zustand bei Whisparr und spielt keine Löschereignisse nach.

### Verarbeitung und Konsistenz

- ENCRYPTION_KEY besteht aus 32 zufälligen Bytes als 64 Hexzeichen. Der versionierte AES-256-GCM-Umschlag bindet den Schlüssel über AAD an die Instanz-ID. Ohne Schlüssel ist die Integration deaktiviert (503). Ein ungültiges Format verhindert den Start. Für Webhooks wird nur der Token-Digest gespeichert.
- Der Worker liest movie, performer, studio und tag unter /api/v3. Ein explizites hasFile=false schließt den Eintrag aus. Bei fehlendem Flag zählt eine konkrete Dateireferenz. movieFile.path hat Vorrang vor path plus relativePath. Genres werden als StashDB-Inhalt und Tag-IDs als instanzgebundene System-Tags gespeichert. Nur fremdverwaltete Zuordnungen werden ersetzt. Ein Full-Sync aktualisiert verfügbare Dateien, er löscht keine in der Liste fehlenden Szenen.
- Download und Rename laden movie/{id} gezielt neu. Ist die Datei bei Download noch nicht verfügbar, wiederholt der Worker die Abfrage. MovieFileDelete mit positiver Datei-ID erfordert eine exakte Übereinstimmung. Ohne Datei-ID muss Whisparr für denselben Film ausdrücklich `hasFile=false` ohne Dateireferenz oder Pfad melden. Ein Ersatz wird aktualisiert. HTTP 404 oder widersprüchliche Angaben lassen die Szene bestehen. Bei bestätigter Entfernung löscht Nocturne automatisch erfasste Szenen aus dem Katalog und löst bei manuellen Szenen die Whisparr-Verknüpfung. Die Quelldateien bleiben unverändert. Upgrade-Löschungen werden ignoriert, damit der anschließende Download die Szene mit vorhandenen persönlichen Daten aktualisiert. Das Backend speichert das Ereignis ohne Token in `webhook_inbox`, bevor es HTTP 202 sendet. Der einzelne Import-Worker übernimmt offene Einträge beim Neustart in Eingangsreihenfolge und wiederholt temporäre Fehler bis zu dreimal. Bei voller Warteschlange (256 wartende Aufträge) oder fehlgeschlagener Speicherung folgt 503 mit Retry-After. Manuelle Scans müssen nach einem Abbruch neu gestartet werden.
- Linux mit /proc/self/fd, ffprobe und FFmpeg mit libwebp ist erforderlich. os.Root begrenzt Lesezugriffe auf den Medienbaum. Der Scanner durchläuft alle Ebenen unter Pictures, Photos, Images und Gallery in natürlicher Reihenfolge pro Pfadkomponente. Relative Links auf Bilder und Ordner folgen den Grenzen aus Abschnitt 12. Reguläre JPG-, JPEG-, PNG-, WebP-, TIFF- und AVIF-Dateien erhalten eine fortlaufende Positionsnummer (`ordinal`) pro Hauptordner. Die Schlüssel (scene_id, directory) und (set_id, path) erhalten bestehende IDs bei unveränderten Pfaden. Manuell zugeordnete Bilder werden beim automatischen Abgleich ausgelassen.
- GET scenes/{id} liefert pro Sidecar-Bild relative_path relativ zum Hauptordner, etwa `Editors Picks/01.jpg`. Manuelle Alben haben keinen gemeinsamen Sidecar-Pfad. Der Ordnerfilter nutzt den exakten Elternpfad und begrenzt auch Navigation, Vorladen und Diashow auf die Auswahl. Signierte URLs referenzieren weiterhin nur Bild-IDs. Ansicht und Download prüfen Mount, Pfadkomponenten, Dateityp und Berechtigung erneut. Die geöffnete Datei muss zum gespeicherten Fingerabdruck aus Pfad, Größe, Änderungszeit, Gerät und Inode passen. Das ist kein Hash des gesamten Dateiinhalts. Bei älteren manuellen Alben ohne Fingerabdruck muss das neu erzeugte Vorschaubild zur gespeicherten Kennung passen. Bei unbestätigter Identität folgt HTTP 404. Bei Lesefehlern einschließlich defekter Symlinks zu bekannten Bildern und Unterordnern bleiben vorhandene Bilddatensätze des betroffenen Pfads erhalten. Bestätigte Entfernungen werden beim nächsten vollständigen Abgleich übernommen. Die Schutzregel für mehrdeutige Zuordnungen bei mehreren Videos bleibt aktiv. Fehler beim Video oder beim Lesen des Verzeichnisbaums brechen den Szenenimport ab. Fehlende Remote-Cover blockieren den Import nicht.
- Pro Szene werden Metadaten, Relationen und Bilder atomar abgeglichen. Der Cache enthält WebP-Dateien mit maximal 400 Pixel Breite für das Grid. Der SHA-256-Schlüssel der Thumbnails umfasst den vollständigen Medienpfad, ein Nullbyte und die WebP-Daten. Der Reparaturlauf verwendet dasselbe Verfahren. Nicht mehr referenzierte Cache-Dateien werden noch nicht automatisch entfernt. Die Medien-API liefert keine absoluten Dateipfade. Die Inventar- und Fehlerlisten sind Admins vorbehalten. Signierte Bild-URLs sind eine Stunde gültig, an die Sitzung gebunden und nach Prozessneustart ungültig. Jeder Abruf prüft erneut die Tag-Regeln. Das Detail liefert can_tag=true für zugriffsberechtigte Nutzer. POST scenes/{id}/tags ist pro Konto und Name unabhängig von Großschreibung idempotent. Der Handler bestätigt die Speicherung nach dem SQL-Commit mit 201. Der Index-Worker aktualisiert die Suche im Hintergrund.
- Integrationstest ab backend mit TEST_DATABASE_URL für eine separate, wegwerfbare PostgreSQL-17-Datenbank und ./test-import.sh. Der Test erzeugt Medien selbst und verwendet einen lokalen HTTP-Testserver mit Eros-Antworten.

## 9. Phase 6 – Konten, Sicherheit und Betrieb

### Vertrauensgrenze und HTTP

Der produktive Einstiegspunkt ist `node server.mjs`. Auch statische Dateien tragen X-Robots-Tag (noindex, nofollow, noarchive), X-Frame-Options DENY, nosniff und no-referrer. Die robots.txt sperrt den gesamten Pfad. SvelteKit setzt pro HTML-Antwort eine CSP mit Skript-Nonce. Medien und Worker dürfen lokale Blob-URLs verwenden, Bilder zusätzlich Data-URLs für den lokal erzeugten QR-Code. Inline-Stile bleiben für Svelte und den Player erlaubt. TLS und optional HSTS gehören an den äußeren Proxy.

SvelteKit hängt die Socket-Adresse rechts an X-Forwarded-For an. Gibt es keine Kette, übernimmt es X-Real-IP vor der Socket-Adresse. Go beginnt beim unmittelbaren Peer und folgt den Adressen nur von rechts nach links, solange die jeweils aktuelle Adresse in TRUSTED_PROXIES liegt. Die erste nicht vertrauenswürdige Adresse ist maßgeblich. Eine ungültige Adresse stoppt die Auswertung. IPv4-Mapped-Adressen werden normalisiert. Der Limiter und das Audit-Log verwenden dieselbe Funktion. Das Log enthält bei Schreibzugriffen Methode, Pfad und IP, bei Kontoänderungen zusätzlich Akteur und Ziel-ID. Querystrings und Request-Bodies bleiben außen vor. Die Grenzwerte pro Prozess sind fünf Loginversuche pro IP als Burst, ein weiterer Versuch je zehn Sekunden und drei parallele Passwortberechnungen.

Originalpfade müssen kanonisch unter /media liegen. Für Bildderivate akzeptiert die API nur 64 kleine Hexziffern mit WebP-Endung. HLS, Trickplay und Fotos öffnen Ressourcen relativ zu ihrem jeweiligen Root. Medien bleiben read-only. Alle vier Compose-Dienste nutzen schreibgeschützte Root-Dateisysteme, no-new-privileges und cap_drop ALL. PostgreSQL erhält die für den offiziellen Entrypoint erforderlichen Rechte zurück. Die App-Dienste laufen direkt unter numerischer UID/GID. Die Healthchecks sind in den Images bzw. für PostgreSQL in Compose definiert.

### Zweiter Faktor und Sitzungen

Die Migration 004 ergänzt users.enabled, den zuletzt akzeptierten TOTP-Zähler, Sitzungs-ID, User-Agent, letzte Aktivität und eine sitzungsgebundene Einrichtung mit zehn Minuten Gültigkeit. Ein zufälliger 160-Bit-Schlüssel wird mit AES-256-GCM und eigener AAD für die User-ID geschützt. Der RFC-6238-Code verwendet SHA-1, sechs Ziffern und 30 Sekunden mit einem Schritt Toleranz je Richtung. Der Server akzeptiert nur höhere Zähler. Die zehn zufälligen Recovery-Codes haben mindestens 128 Bit Entropie. In recovery_codes liegt jeweils nur ein SHA-256-Digest. Der Verbrauch und die Sitzungserstellung erfolgen in derselben SQL-Transaktion.

Beide Richtlinien sind standardmäßig aus. REQUIRE_2FA_ALL gilt für jedes Konto, REQUIRE_2FA_FOR_ADMINS für die Rolle admin. Bei aktiver Pflicht ohne ENCRYPTION_KEY schlägt der Start fehl. Ohne eingerichteten Pflichtfaktor erlaubt die Sitzung nur Identitätsabfrage, Einrichtung, Aktivierung und Logout. Ein eingerichteter Faktor ist auch ohne Pflicht beim Login nötig.

| API relativ zu /api | Vertrag |
| --- | --- |
| POST auth/login, GET auth/me | Login mit username, password und ggf. code. 200 mit id, username, role, mfa und enroll. 401 bei ungültigen Anmeldedaten, 429 beim Limit |
| POST auth/setup | Aktuelles password erneut bestätigen. 200 mit secret und lokal erzeugter PNG-Data-URL qr |
| POST auth/activate | code verifizieren, andere Sitzungen löschen und codes einmalig zurückgeben |
| POST auth/language | Sprache des eigenen Kontos als language mit de, en oder leerer Zeichenkette für Browserautomatik. 204 bei Erfolg, 400 bei ungültiger Wahl. Login und auth/me liefern language. |
| GET auth/sessions | Eigene gültige Sitzungen mit id, agent, last_seen und current. Aktivität wird höchstens alle 30 Sekunden geschrieben |
| POST auth/revoke | id oder others=true. 204 nach Widerruf, keine fremden Sitzungen zugänglich |
| GET admin/users | users und StashDB-Inhaltstags für die Regelverwaltung. Keine privaten Labels, Secrets oder Passwort-Hashes |
| POST admin/users | Anlage ohne id oder Änderung mit id. username bei Anlage, role, enabled, whitelist, allowed und blocked als Tag-ID-Listen, password bei Anlage oder Reset. 204 nach atomarer Speicherung |
| GET admin/system | NVENC-Probeergebnis, 2FA-Policies, Wartungsstatus und Streams ohne Medienpfade oder Zugangsdaten |
| POST admin/previews | 202 für Prüfung der lokalen Foto-Thumbnails und Einreihung fehlender Trickplay-Dateien. Die Vorschau-Warteschlange arbeitet nach Ende der Prüfung weiter |
| POST admin/cache | 204 nach Abbruch aller HLS-Sitzungen. Die Verzeichnisse werden nach Prozessende entfernt |

Rollenwechsel, Sperre und Passwort-Reset löschen die Sitzungen des Zielkontos. Ein Admin kann sich nicht selbst sperren oder herabstufen. Ein Reset erhält TOTP. Eine eingeschaltete leere Whitelist sperrt alle Szenen. Bei widerrufenen Sitzungen scheitert jeder weitere Abruf, auch mit gültiger Signatur. Bereits übertragene Daten können nicht zurückgerufen werden. Der Monitor zählt Direct Play während des HTTP-Transfers und HLS bis zur Sitzungsbereinigung.

### Abnahme und Rollout

Anleitung und DockerMan-Templates liegen unter [deploy/unraid](deploy/unraid/README.md). TEST_LIVE_PLAYER=1 startet zusätzlich zum Player-Test einen mobilen Chromium-Ablauf gegen eine isolierte Go-API mit Pflicht-2FA, Verifizierung, Kontoanlage, Whisparr-Formular und Sitzungsansicht. Die Tests erzeugen temporäre Konten und Medien. Unraid auf echter Hardware, große Bibliotheken, iOS und NVIDIA erfordern separate Abnahme.

## 10. Phase 7 – Produktionsstabilisierung

- Sobald ein weiteres Video mit bekannter Dateiendung im selben Ordner liegt, lässt der Sync automatische Sidecars aus und entfernt bisherige automatische Bildzuordnungen der importierten Szene. Manuelle Sets bleiben erhalten. Die Meldung `ambiguous` bezeichnet den betroffenen Ordner. Einzelne fehlerhafte Bilder erzeugen pfadbezogene Meldungen. Bei Erfolg ersetzt der Import die Meldungen desselben Films atomar.
- Bei genau einem alten und einem neuen automatischen Set mit identischer geordneter relativer Dateiliste wird die Set-ID übernommen. Sonst bleiben verwaiste Sets mit Tags als leere Einträge bestehen. Ihre Tags gelten über `effective_tags` weiterhin für die Szene. Die Meldung `retained` macht diese Zuordnung sichtbar.
- Fehlende, leere oder unvollständig auflösbare Genre- und Systemtaglisten werden pro Quelle nur ergänzt. Eine aktive Sperrregel schützt ihre bisherige Zuordnung auch bei verkürzten, formal gültigen Listen. Nach Aufhebung der Regel kann der nächste vollständige Import sie entfernen.
- Der Player fordert Playback beim Abspielen oder Fortsetzen an. Qualitätswahl vor dem Start setzt nur die Präferenz. Ein expliziter Weitersehen-Link mit positivem Zeitstempel startet sofort.
- Das Backend-Image setzt `CUDA_CACHE_PATH=/appdata/cache/cuda` und `CUDA_CACHE_DISABLE=0`. Bei GPU-Konfiguration prüft der Prozess vor den FFmpeg-Proben mit seiner Laufzeit-UID den Schreibzugriff. Bei Fehler läuft er ohne Treiber-Cache weiter. Optional wärmt `CUDA_WARMUP=true` nach erfolgreicher NVENC-Probe asynchron den Skalierer vor (ein synthetischer Frame, Zeitlimit 30 Sekunden). Der Treiber schreibt selbständig. Die Budgetprüfung erfasst das Verzeichnis bei Initialisierung, HLS-Prüfungen und Statistikabrufen. Das HLS-Aufräumen lässt diese Dateien bestehen.
- `CACHE_MAX_MIB` (51200) und `CACHE_MIN_FREE_MIB` (2048) sind positive ganze MiB. Ein Backend besitzt das Cache-Volume exklusiv. Es zählt Bilder und Trickplay beim ersten Schreibversuch und bilanziert anschließend ersetzte Dateien. HLS wird vor dem Start, während aktiver Jobs sekündlich und nach Bereinigung vermessen. Freier Platz wird per statfs geprüft. Bei erreichtem Limit antwortet ein neuer HLS-Start mit 507, aktive HLS-Jobs werden beendet und bereinigt. Direct Play bleibt verfügbar. Ein Cache-Limit beim Thumbnail-Import schützt den bisherigen Katalogstand vor einer unvollständigen Aktualisierung.

## 11. Bibliotheksordner

Migration 008 speichert in `library_settings` genau eine globale Einstellung mit Standard `/media`. Die Whisparr-Zuordnungen übersetzen zuerst den Pfad. Import, Download und Rename berücksichtigen anschließend nur Dateien unterhalb des gewählten Verzeichnisses. Löschereignisse für vorhandene Zuordnungen behalten ihre bisherige Semantik. Lokale Scans und der Inventarabgleich nach einem Sync berücksichtigen nur diesen Teilbaum, auch bei der Meldung fehlender Dateien.

Ein Wechsel verwirft veraltete Inventarmeldungen transaktional. Der nächste Scan baut diese neu auf. Bestehende Katalogeinträge, Interaktionen und RBAC-Regeln bleiben erhalten. Die Einstellung ist kein Zugriffsfilter. Der schreibgeschützte Mount `/media` bleibt die äußere Grenze für die Auflösung relativer Videolinks. Der Inventarabgleich akzeptiert gültige, bereits importierte Videolinks, folgt aber keinen verlinkten Verzeichnissen.

## 12. Phase 8 – Betrieb großer Bibliotheken

**Katalog.** Migration 009 führt `visible_ids(uid)` für Listen ein. Sie ermittelt zugelassene und gesperrte Szenen anhand der Szenen- und Set-Tags gemeinsam. Sperren haben Vorrang. Die Einzelprüfung `visible_scene` bleibt für signierte Medien und Details aktiv. Ein begrenzter Cache enthält unsignierte Verzeichnisse je Konto, Katalogrevision und Typ. Suchanfragen arbeiten auf Kopien, setzen dynamische Facettenzahlen und signieren Bilder für die jeweilige Sitzung neu. Die erlaubten IDs begrenzen weiterhin jede Meilisearch-Anfrage. Verzeichnisse zeigen clientseitig 60 Einträge pro Seite. Lange Facettenlisten sind durchsuchbar und in Schritten zu 60 erweiterbar. Für synthetische Lasttests `psql -v ON_ERROR_STOP=1 -f backend/test-catalog.sql` ausschließlich auf einer migrierten Wegwerfdatenbank ausführen.

**Medienanalyse.** Die Migrationen 009 und 010 speichern Pfad, Dateigröße, Änderungszeit, Gerät und Inode als Fingerabdruck. Gleichbleibende Videodaten erlauben die Wiederverwendung technischer Werte. Bilddimensionen und WebP werden bei gleichem Fingerabdruck und vorhandener Cache-Datei übernommen. Ein erneuter Import aktualisiert weiterhin die externen Metadaten. Für Sidecars und Originale löst os.Root relative Links im Mount auf. Der Scanner erkennt Verzeichnisschleifen über die Identität der Vorfahren. Die Pfade in der Galerie bleiben relativ zum logischen Fotoordner. Der manuelle Inventar-Import bleibt auf reguläre Dateien beschränkt.

**Wiedergabe.** Direct Play bleibt nativ. Safari und iOS verwenden natives HLS bei Verfügbarkeit. Andere Browser verwenden bevorzugt hls.js und MediaSource, auch bei nativer Unterstützung mit dem Ergebnis „maybe“. Bei fehlender MediaSource-Unterstützung bleibt natives HLS verfügbar. Fehlerdiagnosen nennen Medienfehlercode oder HLS-Fehlerart. FFmpeg-Logs enthalten kontrollierte Fehlerkategorien. Die VTT-Abfrage wartet nach HTTP 202 zunehmend länger, maximal 60 Sekunden pro Versuch.

**Trickplay.** Eine Backend-Instanz verwaltet den Cache und die PostgreSQL-Warteschlange `preview_jobs`. Migration 009 reiht vorhandene Videos einmalig ein. Vollständige aktuelle Vorschauen werden übersprungen. Laufende Aufträge werden nach Neustart wieder freigegeben. Migration 012 ergänzt eine Reservierung mit UUID und einer Minute Laufzeit. Alle 15 Sekunden verlängert der Worker aktive Reservierungen und gibt abgelaufene Aufträge frei. Nur der aktuelle Besitzer kann seine Auftragsversion abschließen. Der Filter für fehlende Vorschauen nutzt `preview_ready` aus PostgreSQL. Seit Migration 016 behält `preview_inventory` ungeklärte Einträge und bekannte Cache-Schlüssel auch bei Ausfällen. Der Hintergrundabgleich prüft alle 30 Minuten VTT und WebP im Cache und stellt `preview_ready` bei vollständigen Dateien wieder her. Nur bei unbekanntem Schlüssel prüft er das Quellvideo erneut. Priorität haben manuelle Neugenerierungen, danach Wiedergabe und reguläre Prüfungen. Pausieren bricht die aktuelle Erzeugung ab und erhält den Auftrag. Die Pause in `preview_control` übersteht Neustarts. Abgeschlossene Prüfungen und ETA basieren auf dem aktuellen Prozess. Fehlgeschlagene Jobs können über die Wartung erneut angestoßen werden.

**Dekodierung und Last.** `TRICKPLAY_HWACCEL=cpu` ist der Standard. `cuda` aktiviert unabhängig von `TRANSCODER_HWACCEL` nach einer CUDA-Geräteprüfung die NVIDIA-Dekodierung. FFmpeg dekodiert mit `-skip_frame nokey` und wählt ein Bild pro Zeitintervall. Ein letztes leeres Teilintervall bis zur halben Schrittweite verlängert den letzten VTT-Cue. Ein einzelnes leeres Intervall zwischen zwei höchstens 1,5 Schritte entfernten Schlüsselbildern verlängert den vorherigen Cue. Die Zuordnung späterer Bilder folgt ihren Zeitstempeln. Eine WebVTT-Notiz `NOTE sheet-size` enthält die tatsächlichen Sprite-Abmessungen einschließlich leerer Felder. Bei größeren Lücken oder Decoderfehlern folgen CPU-Schlüsselbilder, bei aktivem CUDA dann vollständige CUDA-Dekodierung und zuletzt vollständige CPU-Dekodierung. Das Log enthält Szene, Verfahren und Fehlerkategorie ohne Medienpfade. Die Wartung zeigt pro laufender Szene die verstrichene Zeit und das aktuelle Verfahren. Die Restzeit erscheint ab fünf erfolgreichen Aufträgen und entfällt, wenn ein laufender Auftrag das Dreifache der mittleren Laufzeit überschreitet. Skalierung und WebP-Erzeugung laufen auf der CPU. Gültige bestehende Sprites bleiben erhalten.

Wiedergabestart, autorisierte Videodaten und Positionsmeldungen unterbrechen laufende Vorschaujobs und sperren neue Aufträge für 20 Sekunden ab dem letzten Signal. Worker prüfen spätestens nach weiteren 10 Sekunden erneut. Die manuelle Pause bleibt persistent. `operations.trickplay` liefert `checked`, `playback_hold`, `cuda_requested`, `cuda` und `last_method` (leer, `cpu-keyframes`, `cuda-keyframes` oder `cpu-full`). Während einer Pause entfällt die ETA. Die Anzeige zählt seit Start abgeschlossene Prüfungen plus Fehler im Verhältnis zu diesen und noch laufenden bzw. wartenden Aufträgen.

**Tag-Suche.** Die Facettenauswahl und Vorschläge berücksichtigen zusätzlich kompakte Schreibweisen ohne Leerzeichen, Unterstriche und Bindestriche sowie ein angehängtes s ab drei Zeichen bei Namen, die nicht auf s enden. Meilisearch erhält dafür das rein durchsuchbare Feld `tag_aliases` aus `search_scenes.tags`. Private Namen sind ausgeschlossen. Darstellung, Mixe, Filter und RBAC verwenden unverändert die Originalnamen bzw. IDs.

| Admin-API | Verhalten |
|---|---|
| POST /api/admin/photos | 202 für lokalen Fotoabgleich importierter Whisparr-Videos im Bibliothekspfad, 409 bei belegtem Import-Worker |
| POST /api/admin/queue | JSON mit booleschem Feld paused, 204 nach Speicherung |
| POST /api/admin/retry | `instance_id` und `movie_id` einer offenen Meldung, 202 für einen gezielten Whisparr-Abruf. Mit `delivery_id` wird das gespeicherte Ereignis einmal neu eingereiht (202). Mit zusätzlichem `dismiss=true` wird nur der fehlgeschlagene Auftrag verworfen (204). |
| GET /api/admin/system | operations umfasst photos, trickplay, cache, database, search und api_ms. Laufzeiten je Routenmuster ohne Query-Parameter. Foto-Status und Laufzeiten gelten bis zum Neustart. |
