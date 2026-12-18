# Nocturne

Nocturne ist eine selbst gehostete Streaming- und Fotogalerie-Plattform für **Whisparr v3 (Eros)** und StashDB-Metadaten. Wie bei Jellyfin oder Plex greifen mehrere Benutzer über den Browser auf eine gemeinsame Mediathek zu. Whisparr liefert den Katalog, Nocturne liest die zugehörigen Medien direkt vom Datenträger. Die Anwendung besteht aus Go und SvelteKit mit TypeScript, PostgreSQL 17 und Meilisearch. PHP ist nicht erforderlich.

[Phase 8 im Betrieb](PHASE-8.md) erläutert die Änderungen an Bibliothek, Foto-Scan und Player sowie die Messwerte für CUDA und Trickplay auf Unraid.

## Was kann Nocturne?

- **Bibliothek und Suche** – Szenen nach Performern, Studios, Kategorien und Auflösung durchsuchen. Tags einschließen oder ausschließen und über AND oder OR kombinieren. Facetten zeigen die Trefferzahlen.
- **Fotos** – Neben einer Videodatei erkennt der Scan die Ordner `Pictures`, `Photos`, `Images` und `Gallery`, unabhängig von der Großschreibung. Er durchsucht alle Unterordner nach JPG, JPEG, PNG, WebP, AVIF und TIFF. Auch TIFF-Dateien mit JPG-Endung werden erkannt. Nach dem Update genügt unter **Admin → Wartung** ein Foto-Scan. Die Galerie bietet WebP-Vorschauen, eine Vollbildansicht und den Download des Originals.
- **Video** – Direct Play für kompatible MP4-Dateien, HLS-Remux für H.264 mit ungeeignetem Container oder Tonformat und H.264-Transcoding für HEVC/H.265 oder eine gewählte Qualitätsstufe. Trickplay zeigt beim Spulen Vorschaubilder.
- **Konten und Rechte** – Persönliche Favoriten, Bewertungen, Verlauf und eigene Tags. Rollen und Tag-Regeln steuern den Zugriff. TOTP mit einmaligen Wiederherstellungscodes kann für Admins oder alle Konten verpflichtend sein.
- **Bedienung** – Dunkle Oberfläche mit Play-Overlay, Fortschrittsanzeige und „Fortsetzen“ auf der Szenenseite. Unter **Profil → Sprache** lässt sich Deutsch oder Englisch für alle Geräte des Kontos wählen. Ohne Auswahl gilt die Browsersprache mit Deutsch als Rückfall. Titel und Namen aus der Bibliothek bleiben unverändert.

## Rollen und Tags

| Funktion | User | Admin |
| --- | --- | --- |
| Freigegebene Medien ansehen, eigene Mixe, Favoriten und Bewertungen nutzen | Ja | Ja |
| Eigene private Tags an Szenen und Foto-Sets verwalten | Ja | Ja |
| Private Tags anderer Konten sehen oder ändern | Nein | Nein |
| Gemeinsame lokale Tags anlegen, umbenennen und zuordnen | Nein | Ja |
| Konten, Tag-Regeln, Whisparr, Medienzuordnung und Wartung verwalten | Nein | Ja |

**Eigener Tag** bleibt privat. Als Admin kannst du unter **Tags verwalten** oder beim Zuweisen **Gemeinsam** wählen. Andere Konten sehen gemeinsame Tags an den für sie sichtbaren Medien. Ein gemeinsames Tag an einem Foto-Set kann den Zugriff auf die gesamte Szene beeinflussen. Eine aktive, leere Whitelist sperrt alle Szenen. Sperren haben auch bei Admins Vorrang.

## Update nach dem [Code-Review](review.md)

Vor dem Update die Datenbank sichern. Backend und Frontend neu bauen und aktualisieren, das Backend zuerst. Ausgehend von `5634b6a` laufen die Migrationen 014 bis 016 beim Backend-Start automatisch. Die Einstellungen für CPU, NVIDIA und Trickplay bleiben gültig. Ein manueller Vollscan, ein Neuaufbau des Suchindex oder eine Neuerzeugung aller Vorschauen ist für dieses Update nicht erforderlich.

- **Whisparr.** Fehlt im Löschereignis die Datei-ID, fragt Nocturne den aktuellen Stand bei Whisparr ab. Bei unklarer Antwort bleibt die Szene erhalten. Unter **Administration → Meldungen** kannst du fehlgeschlagene Webhooks nach der Fehlerbehebung erneut ausführen. **Webhook verwerfen** entfernt nur den Auftrag samt Meldung. Das ist sinnvoll, wenn das Ereignis inzwischen überholt ist.
- **Fotos.** Hat sich eine Datei hinter einem bekannten Pfad geändert, bleiben Vollansicht und Download bis zur erneuten Prüfung gesperrt. Für automatisch erkannte Sets unter **Wartung** den Foto-Scan starten. Bei älteren manuellen Alben prüft Nocturne fehlende Dateimerkmale beim ersten Abruf anhand des gespeicherten Vorschaubilds. Bei abweichendem Inhalt die Zuordnung im Album prüfen.
- **Trickplay.** Der Hintergrundabgleich prüft alle 30 Minuten die registrierten Cache-Dateien und findet nach einem vorübergehenden Ausfall wieder verfügbare Vorschauen. Während der Bestandsaufnahme kann **Fehlendes Trickplay** noch zu viele Treffer anzeigen. Änderungen am Quellvideo werden beim Import oder bei der Wiedergabe geprüft.

## Navigation und Kartenansicht

- Auf **Home** öffnet **Fortsetzen** das zuletzt unterbrochene Video an der gespeicherten Stelle. **Details** führt ohne automatischen Start zur Szene. Weitere Videos erreichst du durch Wischen oder über die Pfeile.
- In **Bibliothek**, **Foto-Sets** und auf den Detailseiten von Performern und Studios wechselst du über die Rastersymbole zwischen großen und kompakten Karten. Die Auswahl gilt für diese Ansichten im selben Browser. Auf schmalen Handys passen im kompakten Raster zwei Karten nebeneinander.
- Ausgewählte Tags, Performer, Studios und Auflösungen erscheinen über der Trefferliste. Mit dem Kreuz entfernst du einzelne Filter. Ein Minus markiert ausgeschlossene Tags.
- Mit der Taste `/` springst du von der Seite in die Suche. Auf Tablets startet die Seitenleiste bei wenig Platz mit Symbolen. Über die Schaltfläche links neben der Suche kannst du sie aufklappen. Eine manuelle Auswahl bleibt im Browser gespeichert.

## Mixe und Katalogpflege

Auf **Home** und in der **Bibliothek** öffnen „Ungesehen in 4K“, „Szenen mit Foto-Set“ und „Ungesehene Favoriten“ die passenden Suchergebnisse. Für einen eigenen Mix wählst du in der Bibliothek Filter, Suchtext oder mehrere Tags und Performer aus. Tippe auf **Mix speichern**, vergib einen Namen und bestätige mit **Speichern**. Deine Mixe sind auf allen Geräten deines Kontos verfügbar. Sie zeigen bei jedem Öffnen die aktuellen Treffer innerhalb deiner Zugriffsrechte. In der Bibliothek entfernt das Papierkorb-Symbol einen Mix.

Unter **Bibliothek → Metadaten prüfen** findest du Szenen ohne Performer, ohne Inhalts- und System-Tags, ohne Szenen-Vorschaubild oder ohne vollständiges Trickplay. Eigene Tags zählen dabei nicht als Quelldaten. Auch diese Prüfungen kannst du als Mix speichern. Nach Korrekturen in Whisparr erneut scannen. Fehlendes Trickplay lässt sich unter **Administration → System → Wartung** erzeugen.

Auf dem Smartphone stehen die vier Schnellfilter in zwei Reihen. **Tags verwalten** und **Metadaten prüfen** findest du unter **Filter**. Bei Mixen und Szenen wechselst du per Wischgeste oder Pfeiltasten zur nächsten Karte. Unter dem Player liegen **Abspielen** bzw. **Fortsetzen** und bei vorhandenen Fotos der direkte Galerie-Sprung mit Bilderanzahl.

## Bibliothekspfad und Whisparr

Bei Whisparr Eros kann Nocturne die Besetzung über den separaten Credits-Endpunkt ergänzen und einen Screenshot als Szenenvorschau verwenden. Fehlen diese Daten bei früheren Importen, starte nach dem Backend-Update unter **Administration → Whisparr** einen vollständigen Sync. Prüfe danach **Administration → Meldungen** auf `Credits` und `Poster`. Ein Such-Reindex allein lädt keine Metadaten nach.

Unter **Administration → System → Bibliothekspfad** wählst du einen vorhandenen Ordner im Backend-Container. Standard ist `/media`. Speichere den Pfad und starte **Bibliothek scannen** oder unter **Meldungen** den **Lokalen Scan**. Bereits importierte Szenen bleiben sichtbar.

Die Whisparr-Pfadzuordnung übersetzt den Dateipfad vor dem Import. Wenn Whisparr die Bibliothek als `/data/Filme` sieht und Nocturne als `/media/Filme`, ordne diese beiden Pfade einander zu und setze den Bibliothekspfad auf `/media/Filme`. Dann bleibt ein benachbarter Ordner `/media/Quellen` beim lokalen Scan außen vor. [Unraid-Beispiel mit relativen Symlinks](deploy/unraid/br0.md#bibliothek-und-quellen-trennen)

## Unraid mit eigener IP pro Container

Für **Custom: br0** findest du [vier DockerMan-Vorlagen](deploy/unraid/br0/) und eine [Schritt-für-Schritt-Anleitung](deploy/unraid/br0.md) für die lokalen Builds und den getrennten Start im vorhandenen LAN. Die IPs, Pfade und Zugangsdaten trägst du direkt in Unraid ein.

## Schnellstart mit Docker Compose

Du brauchst einen ausgecheckten Projektordner sowie Docker mit BuildKit und Compose v2. Die Standardinstallation läuft auf der CPU. Für den automatischen Import benötigst du eine erreichbare Whisparr-v3-Instanz mit API-Key und Lesezugriff auf deren Medien.

Bei Zertifikatsfehlern oder einem Unternehmensproxy hilft die [Anleitung für TLS und eigene Root-CAs beim Docker-Build](deploy/README.md#tls-beim-docker-build).

1. Im Projektordner die lokale Konfiguration erzeugen. Der Generator verwendet Node.js 24 und überschreibt keine vorhandene Datei. Ohne lokales Node.js funktioniert alternativ der unten gezeigte Docker-Befehl.

   ```sh
   cd deploy
   node init-env.mjs
   mkdir -p appdata/config appdata/cache appdata/media
   ```

   Alternative für den Schritt `node init-env.mjs` im Ordner `deploy`

   ```sh
   docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" -w /work node:24-alpine node init-env.mjs
   ```

2. In `deploy/.env` den absoluten Hostpfad für `MEDIA_PATH` eintragen. `PUID` und `PGID` müssen den Medienordner lesen und den Cache beschreiben können. Sichere das generierte `ADMIN_PASSWORD` und den `ENCRYPTION_KEY` im Passwortmanager. Den Schlüssel dauerhaft behalten, auch bei Updates.

   **Eigenes Admin-Passwort** – Verwende mindestens 16 und höchstens 256 UTF-8-Bytes. Bei ASCII entspricht das 16 bis 256 Zeichen. Setze den Wert in der `.env` am besten in einfache Anführungszeichen, etwa `ADMIN_PASSWORD='Beispiel$Passwort#2026!'`. So bleibt `$` wörtlich erhalten. Ersetze das Beispiel durch dein eigenes Passwort und melde dich ohne die äußeren Anführungszeichen an.

3. Aus dem Ordner `deploy` starten und die vier Healthchecks abwarten.

   ```sh
   docker compose up -d --build --wait
   docker compose ps
   ```

4. Auf dem Docker-Host [http://localhost:3000](http://localhost:3000) öffnen und als `admin` mit dem gespeicherten Passwort anmelden. Danach `ADMIN_PASSWORD` aus der Datei entfernen und `docker compose up -d --no-deps backend` ausführen. Richte unter **Profil** die Zwei-Faktor-Authentifizierung ein und sichere die zehn Wiederherstellungscodes.
5. Unter **Administration → Whisparr → Instanz anlegen** die aus dem Backend erreichbare URL und den API-Key eintragen. Ein Beispiel für die Pfadzuordnung steht unten. Verbindung testen, speichern und den einmal angezeigten Webhook-Token sichern.
6. Unter **Administration → System → Bibliothek scannen** den ersten Import starten. Die Seite aktualisiert Status, Zähler und Zeitpunkte alle drei Sekunden. Nach dem Import erscheinen die Szenen in der Bibliothek. Trickplay läuft im Hintergrund weiter.

### Beispiel für die Pfadzuordnung

| Sicht | Pfad derselben Datei |
| --- | --- |
| Host mit `MEDIA_PATH=/srv/videos` | `/srv/videos/Studio/Film/movie.mkv` |
| Whisparr | `/data/media/Studio/Film/movie.mkv` |
| Nocturne | `/media/Studio/Film/movie.mkv` |

Trage im Formular **Whisparr-Pfad** `/data/media` und **Nocturne-Pfad** `/media` ein. Fotos in `/srv/videos/Studio/Film/Pictures/` gehören damit zur Szene. Das Medienvolume bleibt schreibgeschützt. Der Scan verarbeitet die von Whisparr gemeldeten Einträge mit Datei. Lose Dateien lassen sich manuell aufnehmen.

### Foto-Sets mit Unterordnern

Dateien wie `Pictures/Editors Picks/01.jpg` und `Pictures/Mia Gold/01.jpg` bleiben im selben Foto-Set der Szene. Beide sind trotz identischer Dateinamen einzeln abrufbar. Die Galerie sortiert Ordner und Dateien natürlich, etwa „Set 2“ vor „Set 10“. Über **Unterordner** kannst du die Ansicht auf einen einzelnen Ordner beschränken. Die Lightbox und die Diashow folgen dieser Auswahl. **Alle Bilder** setzt den Filter zurück.

Für bereits importierte Szenen nach dem Update einmal **Administration → System → Bibliothek scannen** ausführen. Symbolische Links werden übersprungen. Bereits manuell zugeordnete Bilder bleiben in ihrem bisherigen Set.

### Unzugeordnete Dateien aufnehmen

1. Öffne als Admin **Administration → Meldungen → Offene Medien** und starte **Lokaler Scan**. Das funktioniert auch ohne Whisparr-Instanz. Wenn Whisparr schon eingerichtet ist, starte zuerst **Bibliothek scannen**, damit bekannte Medien automatisch zugeordnet werden.
2. Filtere den Pfad etwa nach `/Unidentified/Urlaub/`. Wähle bis zu 500 Dateien, darunter höchstens ein Video. Die ausgewählten Bilder bilden ein Foto-Set. Ohne Video öffnet sich die Galerie direkt.
3. Vergib einen **Anzeigenamen**, bei Bedarf eine Beschreibung und gemeinsame Tags, etwa `Reise, Küste`. Mit **In Bibliothek aufnehmen** wird die Auswahl für berechtigte Konten sichtbar. Bei großen Foto-Sets kann das Erstellen der Vorschaubilder einige Minuten dauern.
4. Über **Bibliothek → Manuell identifiziert** findest du die Einträge wieder. Auf der Detailseite kannst du **Metadaten bearbeiten**. Den Filter kannst du zusammen mit Tags als Mix speichern.

Titel, Beschreibungen und Zuordnungen liegen in Nocturne. Die Originale unter `/media:ro` bleiben unverändert. Nocturne schreibt nichts an Whisparr zurück. Erkennt Whisparr später ein manuell erfasstes Video am selben Pfad, bleiben der virtuelle Titel und die lokalen Tags erhalten.

### Tags verwalten

Über **Bibliothek → Tags verwalten** legst du Tags an, benennst sie um oder löschst sie. Unter **Zuordnungen** suchst du nach Szenen und kannst auch einzelne Foto-Sets auswählen. Auf der Detailseite findest du dieselben Möglichkeiten direkt an der Szene und am jeweiligen Set. Importierte Tags bleiben erhalten.

- **Privat** ist die Voreinstellung. Nur dein Konto sieht diese Tags und kann sie als Filter nutzen.
- **Gemeinsam** steht Admins für lokale Kategorien und Zugriffsregeln zur Verfügung. Unter **Administration → Konten** lassen sich diese Tags wie StashDB-Inhaltstags erlauben oder sperren. Ein Tag auf einem Foto-Set gilt für Suche und Zugriffsregeln für die **gesamte Szene samt aller Sets**. Sperren haben Vorrang. Entferne einen Tag zuerst aus den Zugriffsregeln, bevor du ihn löschst.

### Scan oder Reindex?

**Bibliothek scannen** synchronisiert alle konfigurierten Instanzen und prüft Videos und Fotoordner erneut. **Full-Sync** im Whisparr-Reiter beschränkt den Lauf auf eine Instanz. Für laufende Änderungen den JSON-Webhook mit der kopierten URL und dem Header `X-Webhook-Token` einrichten.

**Meilisearch neu indizieren** baut die Suche aus PostgreSQL auf. Nutze das nach einer Wiederherstellung oder bei einem beschädigten Index. Nach einem normalen Scan aktualisiert sich die Suche automatisch. Beide Statusanzeigen bleiben bis zum nächsten Lauf oder Backend-Neustart erhalten.

## Einstellungen in deploy/.env

| Variable | Standard und Wirkung |
| --- | --- |
| `MEDIA_PATH`, `APPDATA` | `./appdata/media` und `./appdata` relativ zu deploy. Cache unter `APPDATA/cache`, Konfiguration unter `APPDATA/config` |
| `PUID`, `PGID` | Jeweils 1000, auf Unraid oft 99 und 100 |
| `POSTGRES_PASSWORD`, `MEILI_MASTER_KEY` | Vom Generator unabhängig erzeugt. Compose verbindet die internen Dienste. Optional ersetzt `MEILI_API_KEY` den Master-Key für das Backend |
| `ENCRYPTION_KEY` | 32 zufällige Bytes als Hex für Whisparr-Schlüssel und TOTP. Getrennt von der Datenbank sichern |
| `ADMIN_USER`, `ADMIN_PASSWORD` | `admin` und Erstpasswort mit 16–256 UTF-8-Bytes, nur beim ersten Start mit leerer Benutzertabelle |
| `PUBLIC_ORIGIN`, `BIND_ADDRESS`, `ALLOW_HTTP` | Lokal `http://localhost:3000`, `127.0.0.1`, `true`. Für externen Betrieb HTTPS-Origin ohne abschließenden Slash, TLS-Proxy und `ALLOW_HTTP=false` verwenden |
| `TRUSTED_PROXIES` | Compose vertraut Loopback und der Frontend-IP `172.30.96.3/32`. Nur konkrete Proxy-CIDRs ergänzen. Das Subnetz `172.30.96.0/28` muss frei sein |
| `REQUIRE_2FA_FOR_ADMINS`, `REQUIRE_2FA_ALL` | Beide `false`. Mit `true` die Einrichtung beim Login erzwingen |
| `TRANSCODER_HWACCEL` | `cpu` verwendet libx264. `auto` oder `nvenc` prüft NVIDIA mit einem Test-Encode und fällt bei fehlendem GPU-Zugriff auf CPU zurück |
| `CUDA_WARMUP` | Optional `true` für einen synthetischen Test der CUDA-Skalierung im Hintergrund bei aktivem NVENC. Standard `false` |
| `CUDA_CACHE_DISABLE` | Standard `0`. Das Image speichert kompilierte GPU-Kernel unter `CUDA_CACHE_PATH=/appdata/cache/cuda`. Mit `1` entfallen Treiber-Cache und Vorwärmen. |
| `NVIDIA_VISIBLE_DEVICES` | Nur für das optionale NVIDIA-Overlay. GPU-UUID aus `nvidia-smi -L` |

### Medien prüfen und Wiedergabe begrenzen

- Unter **Administration → System** zeigen Status, Zähler und Fortschrittsbalken den Bibliotheks-Scan und Reindex. **Meldungen** zeigt die letzten 500 offenen Probleme mit Zeitpunkt, Pfad oder Objekt und Ursache. Prüfe bei fehlender Zuordnung die Whisparr-Bibliothek, das Path-Mapping und die Leserechte. Starte dort anschließend **Bibliothek scannen**. Der Abgleich liest auch die Foto-Unterordner und verändert keine Medien.
- Unter **Administration → Konten** kannst du je Konto die Bitrate in Mbit/s, die maximale Bildhöhe und die parallelen Transcodes festlegen. Beispielsweise begrenzen 6 Mbit/s allgemein, 2 Mbit/s mobil, 720p und ein Transcode die Wiedergabe auch bei angefordertem Original. 0 bedeutet kein zusätzliches Kontolimit. Serverseitig sind insgesamt acht HLS-Sitzungen möglich.
- Das mobile Limit kann die allgemeine Grenze nur senken. Da die Geräteerkennung von Browserangaben abhängt, setze für eine verbindliche Obergrenze immer den allgemeinen Wert. Bitraten begrenzen den Encoder. Beim Puffern können kurzzeitig mehr Daten übertragen werden.

### HEVC und optionales NVIDIA-NVENC

HEVC Main und Main 10 werden als Quellen unterstützt. Für Browser liefert Nocturne H.264/HLS in 8 Bit mit 4:2:0-Farbabtastung. Markierte PQ- und HLG-Quellen werden mit FFmpeg für SDR aufbereitet. Unter **Administration → Konten → Wiedergabe** lässt sich für Transcodes optional HEVC bevorzugen. Der Player versucht es nur bei gemeldeter Unterstützung für natives HLS und HEVC. Andernfalls bleibt es bei H.264. HEVC auf der CPU benötigt deutlich mehr Rechenzeit.

Für NVIDIA zuerst Treiber und NVIDIA Container Toolkit installieren, in der Datei `TRANSCODER_HWACCEL=nvenc` sowie die GPU-UUID setzen und aus `deploy` starten.

```sh
docker compose -f docker-compose.yml -f docker-compose.nvidia.yml up -d --build --wait
```

Das Overlay setzt eine installierte NVIDIA-Runtime voraus. Auf CPU-Hosts nur die normale Compose-Datei verwenden.

## Weitere Anleitungen

- [Unraid mit DockerMan-Templates, Webhook und Backups](deploy/unraid/README.md)
- [Lokale Entwicklung, Reverse Proxy und Integrationstests](deploy/README.md)
- [Architektur und API-Vertrag](SPEC.md)

Für die Frontend-Entwicklung mit Node.js 24 und npm 11 ab Projektwurzel

```sh
cd frontend
npm ci
npm run check
npm run build
npm run browser:install
npm test
```

Die Browsertests benötigen FFmpeg. Mit `CHROMIUM_PATH=/usr/bin/chromium npm test` kann ein installiertes Chromium den Download ersetzen.

## Sicherer Betrieb ab Phase 7

Nach dem Update einmal die Bibliothek vollständig scannen und **Administration → Meldungen** prüfen, bevor weitere Konten Zugriff erhalten. Pro Video mit automatischen Fotos empfiehlt sich ein eigener Ordner. Bei mehreren Videos im selben Verzeichnis überspringt Nocturne die gemeinsamen Fotoordner. Defekte Einzelbilder werden gemeldet, die übrigen Bilder und das Video importiert.

Bei einer eindeutigen Umbenennung mit unveränderter relativer Dateiliste bleibt die Set-ID erhalten. Unklare getaggte Sets bleiben leer gespeichert und ihre Tags gelten weiter für die Szene. Fehlende oder leere Whisparr-Taglisten löschen keine bisherigen Zuordnungen. Tags mit aktiver Sperrregel bleiben auch bei verkürzten Antworten erhalten.

Die Detailseite und die Galerie starten keine Videokonvertierung. Erst Abspielen oder Fortsetzen fordert den Stream an. Für Compose und Unraid gelten folgende Backend-Optionen.

| Variable | Standard | Bedeutung |
|---|---:|---|
| `TRICKPLAY_HWACCEL` | cpu | Mit `cuda` NVIDIA für Schlüsselbilder und bei Bedarf für die vollständige Dekodierung nutzen. CPU-Rückfall bleibt aktiv. Unter Admin → Wartung stehen Szene, Laufzeit und aktuelles Verfahren je Worker. |
| `TRICKPLAY_WORKERS` | 1 | Anzahl paralleler Vorschauprozesse von 1 bis 4 |
| `CACHE_MAX_MIB` | 51200 | Gemeinsames Budget für HLS, Bilder, CUDA und Trickplay in MiB |
| `CACHE_MIN_FREE_MIB` | 2048 | Mindestreserve auf dem Cache-Dateisystem in MiB |

Bei Erreichen einer Grenze stoppt Nocturne alle HLS-Sitzungen und räumt deren Segmente auf. Direct Play funktioniert weiter. Bei HTTP 507 Platz schaffen oder Budget prüfen. Vorhandene Vorschaubilder bleiben erhalten. Die sekündliche HLS-Prüfung erlaubt kurzfristige Überschreitungen durch FFmpeg und temporäre Dateien. Für eine harte Grenze eine Dateisystemquota verwenden. Nach externer Cache-Bereinigung das Backend neu starten.

### Update auf Phase 8

Vor dem Update die PostgreSQL-Datenbank sichern. Backend und Frontend aus demselben Stand bauen und die beiden Container mit ihren bisherigen Volumes neu erstellen. Die Migrationen laufen beim Backend-Start. PostgreSQL und Meilisearch behalten ihre Daten. Ein manueller Reindex ist für dieses Update nicht erforderlich.

1. Unter **Administration → System → Wartung** den **Foto-Scan starten**. Er liest Sidecars bestehender Whisparr-Szenen im Bibliothekspfad ohne erneuten Whisparr-Abruf oder Videoanalyse ein. Für relative Links müssen Bibliothek und Ziele im selben schreibgeschützten `/media`-Mount erreichbar sein. Absolute Links und Ziele außerhalb des Mounts sind gesperrt.
2. Unter **Meldungen** nach der Reparatur einer Datei den einzelnen Film erneut abrufen. Ein normaler Bibliotheksscan prüft weiterhin die Whisparr-Metadaten. Ab der ersten erfassten Dateiversion spart er bei unveränderten Dateien die Videoanalyse und bei vorhandenem Thumbnail auch die Bildkonvertierung.
3. **Trickplay** kann pausiert und nach einem Neustart fortgesetzt werden. Die optionale Backend-Variable `TRICKPLAY_WORKERS` erlaubt 1 bis 4 parallele Prozesse. Mit 1 beginnen. Beim Update prüft die Warteschlange alle bestehenden Videos. Gültige Sprites bleiben erhalten. Die geschätzte Restzeit kann anfangs stark schwanken. Die Wartung zeigt den Fortschritt seit dem Backend-Start, die Restzeit in Tagen, Stunden und Minuten und das zuletzt verwendete Verfahren. Während einer Wiedergabe pausiert die Vorschauerstellung automatisch. Sie läuft etwa 20–30 Sekunden nach dem letzten Wiedergabesignal weiter, sofern keine manuelle Pause aktiv ist.
4. **Speicher und Diagnose** zeigt Cache-Verbrauch, PostgreSQL- und Meilisearch-Zähler, fehlende Bildverweise und letzte API-Laufzeiten. Unter **Bibliothek → Metadaten prüfen** lassen sich einzelne Szenen ohne Thumbnail oder Trickplay finden.

### Muss Trickplay nach jedem Scan neu erstellt werden?

**Im Normalfall genügt ein Durchlauf pro Videoversion.** Nach dem Erstlauf erzeugt Nocturne vor allem Vorschauen für neu importierte Videos. Bei einem erneuten Import oder beim Abspielen kann eine bekannte Szene wieder zur Prüfung anstehen. Sind WebP und VTT für dieselbe Szenen-ID, denselben Pfad, dieselbe Dateigröße und Änderungszeit vorhanden und nicht leer, überspringt Nocturne die Berechnung.

Lass `/appdata/cache/trickplay` dauerhaft eingebunden. Ein Neustart setzt den Fortschrittszähler zurück, die gespeicherten Vorschauen und offenen Aufträge bleiben bei persistenten Volumes erhalten. Auch beim Wechsel der Worker-Anzahl oder von CPU auf CUDA bleiben vorhandene Vorschauen gültig. [Details zu Reparatur und Warteschlange](PHASE-8.md#trickplay-im-alltag)

### Bibliothek während des Foto-Scans

Beim Backend-Start wird Migration 011 automatisch ausgeführt. Sichere vor dem Update die Datenbank und lass einen laufenden Foto-Scan fertig werden. Bestehende Foto-Sets und Vorschauen bleiben erhalten. Für dieses Update ist kein manueller Reindex nötig.

Während des Scans übernimmt der Suchindex geänderte Foto-Zuordnungen im Hintergrund. Der Filter **Mit Fotos** nutzt direkt den Datenbankstand. Während des Indexaufbaus kann die ungefilterte Bibliothek inklusive Blättern aus PostgreSQL geladen werden. Für Volltextsuche und Facettenfilter muss Meilisearch bereit sein.

### Tags finden

Die Tag-Auswahl ignoriert bei der Suche auch Leerzeichen, Bindestriche und Unterstriche. So findet `ballgags` den Tag `Ball Gag`. Nocturne erkennt ein einfaches zusätzliches Plural-s. Vorschläge und Volltextsuche unterstützen die zusammengeschriebene Form für gemeinsame und importierte Tags. Private Namen bleiben außerhalb des gemeinsamen Suchindex. Wähle den Tag für eine genaue Filterung nach ID. Der Backend-Neustart baut den Index automatisch neu auf.
