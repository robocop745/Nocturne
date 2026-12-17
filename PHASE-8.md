# Phase 8 im Betrieb

Dieser Überblick umfasst die Änderungen von `e2f257e` bis `9d380bc`. Für die Installation gelten die [Update-Schritte](README.md#update-auf-phase-8) und die [Unraid-Anleitung](deploy/unraid/br0.md).

## Trickplay im Alltag

**Nach dem Erstlauf ist kein regelmäßiger manueller Vorschau-Scan nötig.** Migration 009 stellt vorhandene Videos einmalig in die PostgreSQL-Warteschlange `preview_jobs`. Ein erfolgreicher Whisparr-Import meldet die jeweilige Szene zur Prüfung an. Beim Wiedergabestart erhält ihre Prüfung Vorrang vor regulären Aufträgen.

| Anlass | Was passiert? |
| --- | --- |
| Neues Video | FFmpeg erzeugt ein WebP mit den Einzelbildern und eine WebVTT-Datei mit den zugehörigen Zeitabschnitten. |
| Erneuter Import, geänderte Tags oder erneute Wiedergabe | Bei unveränderter Videoversion genügt eine Prüfung der beiden Cache-Dateien. Der Worker beendet den Auftrag vor dem FFmpeg-Aufruf. |
| Andere Szenen-ID, anderer gespeicherter Pfad, andere Größe oder Änderungszeit | Bei der nächsten Prüfung sucht Nocturne unter einem neuen Cache-Schlüssel. Auch ein Umbenennen kann deshalb eine Neuberechnung auslösen. |
| Fehlendes oder leeres WebP oder VTT | Bei der nächsten Prüfung erstellt der Worker das Paar neu. |
| **Fehlende Thumbnails und Trickplay erzeugen** | Die Wartung reiht alle Videos zur Prüfung ein und gibt fehlgeschlagene Aufträge wieder frei. Vollständige Paare bleiben erhalten. |
| Defekte, aber nicht leere Vorschau | Die Prüfung erkennt keine inhaltlichen Schäden. Administratoren können mit `POST /api/admin/trickplay?id=<Szenen-ID>` die Neuberechnung einer einzelnen Szene erzwingen. |

Der Schlüssel verwendet die Dateimetadaten einschließlich Änderungszeit in Nanosekunden. Wer ein Video bei identischer Größe und identischem Zeitstempel ersetzt, sollte die Vorschau gezielt neu erzeugen lassen. Der [Worker](backend/internal/trickplay/trickplay.go) liest für die Versionsprüfung keinen vollständigen Videohash.

### Fortschritt und Pausen

- **Seit Backend-Start** zählt abgeschlossene Prüfungen einschließlich Cache-Treffern und fehlgeschlagenen Versuchen. Unterbrochene Aufträge zählen dabei nicht mit. Der Nenner umfasst diese Prüfungen sowie aktive und ausstehende Aufträge. Bei 64 abgeschlossenen, zwei aktiven und 8.300 ausstehenden Prüfungen zeigt die Oberfläche daher 64 von 8.366. Die Zahl neuer WebP-Dateien kann kleiner sein.
- PostgreSQL speichert offene Aufträge und die manuelle Pause. Beim Neustart gibt das Backend laufende Aufträge wieder frei. Fertige Paare unter `/appdata/cache/trickplay` bleiben erhalten, wenn der Cache dauerhaft eingebunden ist. Das Leeren des HLS-Transcode-Caches betrifft ein anderes Verzeichnis.
- Wiedergabesignale unterbrechen laufende Vorschauarbeiten und verschieben den nächsten Start. Nach dem letzten Signal geht es normalerweise nach etwa 20–30 Sekunden weiter. Eine manuelle Pause bleibt bestehen. Ein unterbrochener Auftrag kann die aktuelle Szene von vorn beginnen.
- Die Restzeit in Tagen, Stunden und Minuten basiert ab fünf erfolgreichen Prüfungen auf mittlerer Laufzeit und Worker-Anzahl. Cache-Treffer, lange Videos und unterschiedliche Lesezeiten können die Schätzung stark verändern. Bei ungewöhnlich langen laufenden Aufträgen blendet die [Warteschlange](backend/internal/trickplay/queue.go) sie zeitweise aus.

### NVIDIA und Worker auf Unraid

Alle folgenden Variablen gehören zum **Backend**. Für NVIDIA braucht der Container Zugriff auf die GPU und die Treiberbibliotheken. Die [Unraid-Anleitung](deploy/unraid/br0.md) beschreibt Runtime und GPU-Auswahl.

| Variable | Standard | Getestete Einstellung und Zweck |
| --- | --- | --- |
| `TRICKPLAY_WORKERS` | `1` | 1 bis 4 möglich. Bei einer einzelnen HDD mit 1 beginnen. |
| `TRICKPLAY_HWACCEL` | `cpu` | `cuda` aktiviert die NVIDIA-Dekodierung für Vorschauen. |
| `TRANSCODER_HWACCEL` | `cpu` | `nvenc` aktiviert den NVIDIA-Test für Videotranscoding unabhängig von Trickplay. |
| `CUDA_WARMUP` | `false` | `true` wärmt bei aktivem NVENC den CUDA-Skalierer nach dem Start vor. |

Der schnelle Pfad nutzt Schlüsselbilder. Nocturne ordnet sie nach Zeitstempel zu, überbrückt kleine Lücken und speichert die tatsächlichen Abmessungen des Bildrasters in der VTT-Datei. So bleiben spätere Vorschaubilder auch bei Lücken und einer unvollständigen letzten Zeile richtig zugeordnet.

Bei aktivem CUDA ist die Reihenfolge **CUDA-Schlüsselbilder → CPU-Schlüsselbilder → vollständige CUDA-Dekodierung → vollständige CPU-Dekodierung**. Im CPU-Modus entfallen beide CUDA-Schritte. `reason=keyframe_coverage` bedeutet, dass die Schlüsselbilder die Zeitachse unzureichend abdecken. Mehrere solche Logzeilen können zur gleichen Szene gehören. Endgültige Fehler erscheinen separat als `trickplay generation failed`. Skalierung und WebP-Erzeugung laufen auf der CPU. Bei reiner Trickplay-Arbeit sind 0 % NVENC erwartbar.

## Bibliothek, Fotos und Bedienung

- **Katalog und Suche** (`e2f257e`, `e14a352`). Die Katalogabfragen berücksichtigen die Sichtbarkeit pro Benutzer effizienter. Während eines Foto-Scans gelangen geänderte Zuordnungen im Hintergrund in den Index. Die ungefilterte Bibliothek kann während des Indexaufbaus aus PostgreSQL laden. Volltextsuche und Facetten benötigen weiterhin Meilisearch.
- **Foto-Sets** (`e2f257e`, `e60ff34`). Der separate Foto-Scan folgt relativen Links innerhalb des gemeinsamen Medien-Mounts. TIFF-Inhalte mit JPG-Endung werden erkannt. Für den Browser gibt es WebP-Ansichten, der Download erhält das Original. Nach dem Update genügt für bestehende Whisparr-Szenen der Foto-Scan unter **Administration → System → Wartung**.
- **Filter und Tags** (`6aa1a88`, `9d380bc`). Die Suche findet etwa `Ball Gag` über `ballgags`. Tags starten geöffnet, Performer, Studios und Auflösung geschlossen. Die Auswahl der geöffneten Gruppen bleibt je Konto im Browser-Tab erhalten. Eingeklappte Gruppen zeigen die Zahl aktiver Filter. Jede Gruppe zeigt zunächst bis zu sechs Treffer, **Mehr anzeigen** ergänzt bis zu 30. Lange Filterleisten scrollen mit der Seite.
- **Darstellung** (`e14a352`, `9d380bc`). Auf dem Handy rasten Kartenreihen auf ganzen Karten ein und die Schnellfilter passen sich der Breite an. Auf der Detailseite zeigt der Mauszeiger die mögliche Sternebewertung vor dem Klick. Das Eingabefeld für eigene Tags bleibt auch bei langen Tag-Listen kompakt.
- **Diagnose** (`6aa1a88`, `16e2852`). Die Wartung trennt Foto-Scan und Trickplay. Pro aktivem Worker zeigt sie Szene, Laufzeit und Verfahren. Der Bereich **Speicher und Diagnose** enthält Cache-Verbrauch, Datenbank- und Indexzähler, fehlende Bildverweise und API-Laufzeiten.

## Player und Transcoding

- **Wiedergabe** (`e2f257e`, `1ce5b21`, `0566b51`). Chromium bevorzugt bei Unterstützung hls.js. Die gewählte Auflösung bleibt nach dem Wechsel sichtbar. Sprünge innerhalb gepufferter HLS-Bereiche verwenden den laufenden Stream. Größere Sprünge können einen neuen Stream auslösen. Transcodes verwenden Zwei-Sekunden-Segmente. Das Backend protokolliert die Startzeit als `startup_ms`.
- **Bedienung** (`9cd3e31`, `9d380bc`). Lautstärke und Stummschaltung bleiben im Tab erhalten. Geräte mit ausschließlich systemseitiger Lautstärkeregelung bieten weiter die Stummschaltung. Ein Doppelklick wechselt das Vollbild. Auf Touchscreens blendet ein Tipp bei laufendem Video die versteckten Bedienelemente ein. Bei sichtbaren Reglern pausiert ein Tipp mittig oberhalb der Zeitleiste. Spulen und Lautstärkeänderungen brechen eine ausstehende Tipp-Pause ab. Doppeltippen links oder rechts springt zehn Sekunden.
- **CUDA-Cache** (`14a2fa2`). Das Backend verwendet bei GPU-Konfiguration das beschreibbare Verzeichnis `/appdata/cache/cuda`. Dadurch kann FFmpeg kompilierte CUDA-Kernel bei weiteren Starts wiederverwenden. Bei aktiviertem Vorwärmen bestätigt `CUDA scale warmup completed` den erfolgreichen Test.
- **Codec-Auswahl**. H.264 bleibt Standard. Die bestehende Kontooption **Ausgabecodec → HEVC / H.264** erlaubt HEVC auf passenden Apple-Geräten oder in Safari mit nativem HLS und gemeldeter HEVC-Unterstützung. Android und Desktop-Chromium fordern derzeit üblicherweise H.264 an. Beide Codecs verwenden dieselben Zielbitraten. Ein niedrigeres mobiles Bitratenlimit kann den Datenverbrauch reduzieren.

## Beobachtungen aus dem Unraid-Test

Die Werte stammen aus verschiedenen Zeitpunkten auf einem System mit Quadro P2000 und 10.657 Szenen. Sie dienen als Vergleich für die Fehlersuche. Die Ladezeiten sind Einzelbeobachtungen.

| Prüfung | Beobachtung |
| --- | --- |
| Katalog nach der Optimierung | Längste beobachtete Anfragen beim ersten Laden der Bibliothek 410 ms, Performer 105 ms, Studios 983 ms. Filterwechsel im Mittel 144 ms. Die Bibliothek blieb beim späteren Test während eines Foto-Scans erreichbar. |
| Foto-Scan nach TIFF-Unterstützung | 417 Sets, 13.182 Bilder, keine offenen Foto-Fehler. Die separate Videomeldung `moov atom not found` betrifft eine MP4-Datei. |
| HLS-Neustart bei Sprüngen und Qualitätswechseln | Vor dem beschreibbaren CUDA-Cache 7.054–7.334 ms, mit Cache und Vorwärmen 1.038–1.329 ms laut Backend. |
| Zwei Trickplay-Worker | Im kurzen Messfenster war ein Laufwerk im Mittel zu 99,95 % beschäftigt und las 118,5 MiB/s. In einer separaten Messung lag NVDEC bei durchschnittlich 3,38 %. |

Die Messungen deuten auf einen möglichen Engpass beim Lesen hin. Sie belegen weder die Zuordnung beider Worker zum selben Laufwerk noch einen allgemeinen Geschwindigkeitsvorteil einer bestimmten Worker-Anzahl. Für einen Vergleich über längere Zeit ähnlich große Videos, abgeschlossene Aufträge und Wiedergabepausen berücksichtigen. Eine automatische Verteilung auf physische Laufwerke ist bisher nicht implementiert.
