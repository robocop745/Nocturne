# Nocturne auf Unraid mit eigener IP pro Container

Diese Anleitung führt durch eine **Neuinstallation mit DockerMan im vorhandenen Netzwerk `br0`**. Du startest vier Container einzeln. Dafür brauchst du weder Compose noch eine `.env` oder ein weiteres Docker-Subnetz. Die [vier XML-Vorlagen](br0/) enthalten Pfade, Variablen und Sicherheitseinstellungen. IP-Adressen und Zugangsdaten trägst du in der Unraid-Weboberfläche ein.

> **Schon Daten in Compose?** Neue Hostordner sind leer. Sichere zuerst die bisherige Datenbank und den ursprünglichen `ENCRYPTION_KEY`. Übernimm die Daten per [Backup und Wiederherstellung](README.md#5-backup-und-wiederherstellung), bevor du das neue Backend startest. Zwei Backends dürfen sich keinen Cache teilen.

## 1. Vier Adressen und die Zugriffe planen

Ersetze alle Beispieladressen durch freie, fest reservierte Adressen deines LANs außerhalb des dynamischen DHCP-Bereichs. Prüfe in Unraid, dass **Custom: br0** verfügbar ist.

| Startfolge | Name | Repository in DockerMan | Beispiel-IP | TCP-Port | Wer muss den Dienst erreichen? |
|---|---|---|---|---|---|
| 1 | `nocturne-db` | `postgres:17-alpine` | `192.168.178.212` | 5432 | Backend |
| 2 | `nocturne-search` | `nocturne-search:local` | `192.168.178.213` | 7700 | Backend |
| 3 | `nocturne-backend` | `nocturne-backend:local` | `192.168.178.211` | 8080 | Frontend |
| 4 | `nocturne-frontend` | `nocturne-frontend:local` | `192.168.178.210` | 3000 | Reverse Proxy oder beim LAN-Test Browser und Whisparr |

**Vor dem Start den Netzwerkzugriff begrenzen.** Auf `br0` sind die Dienstports direkt über die Container-IP erreichbar, auch ohne Host-Port-Mapping. Beschränke die Verbindungen auf die Tabelle, etwa mit VLANs und passenden Zugriffsregeln. Im selben LAN läuft Verkehr zwischen Geräten oft am Router vorbei. Richte keine Portfreigaben ins Internet ein. Die Beispiele verwenden intern HTTP und PostgreSQL ohne TLS. Nutze sie nur in einem vertrauenswürdigen, abgeschotteten Netz. HTTPS am Reverse Proxy schützt nur den Weg bis zum Proxy.

## 2. Images im Unraid-Terminal bauen

Für den ersten Checkout brauchst du Git und Docker mit BuildKit. Go und Node.js laufen in den Build-Containern. Falls Git auf dem Host fehlt, kannst du den ausgepackten Quellcode unter dem gleichen Pfad ablegen.

```sh
mkdir -p /mnt/user/appdata/nocturne
git clone https://github.com/robocop745/Nocturne.git /mnt/user/appdata/nocturne/repo
```

Bei vorhandenem Checkout direkt im **Hauptordner** des Repositorys beginnen. Docker lädt PostgreSQL beim Anlegen des Containers. Führe für die drei lokalen Images diese Befehle aus.

```sh
cd /mnt/user/appdata/nocturne/repo
docker build -t nocturne-backend:local backend
docker build -t nocturne-frontend:local frontend
docker build -t nocturne-search:local -f deploy/Meili.Dockerfile deploy
docker image ls --filter 'reference=nocturne-*:local'
```

Bei Zertifikatsfehlern siehe [TLS beim Docker-Build](../README.md#tls-beim-docker-build). Erst weitergehen, wenn alle drei Images vorhanden sind.

Kopiere die vier Vorlagen aus dem Unterordner **br0** einmalig auf den Unraid-Boot-Stick. `cp -n` lässt vorhandene Dateien unberührt.

```sh
cd /mnt/user/appdata/nocturne/repo
dest=/boot/config/plugins/dockerMan/templates-user
mkdir -p "$dest"
for xml in deploy/unraid/br0/nocturne-*.xml; do
  cp -n "$xml" "$dest/my-${xml##*/}"
done
```

## 3. Speicher und Schlüssel vorbereiten

Das Beispiel setzt einen **vorhandenen SSD-Pool namens `cache`** voraus. Prüfe den Namen unter **Main** und ersetze bei Bedarf `/mnt/cache` in allen Befehlen und Pfaden. Halte die Daten auf dem Pool und schließe sie vom Mover aus. Verwende für PostgreSQL ein lokales, geeignetes Dateisystem. Die folgenden Rechte gelten für neu angelegte Ordner.

```sh
mkdir -p /mnt/cache/appdata/nocturne/{postgres,search,cache}
mkdir -p /mnt/user/appdata/nocturne/config
chown 1000:1000 /mnt/cache/appdata/nocturne/search
chown 99:100 /mnt/cache/appdata/nocturne/cache
chmod 750 /mnt/cache/appdata/nocturne/{search,cache}
```

Führe `openssl rand -hex 32` **viermal** aus. Speichere je einen eigenen Wert für `POSTGRES_PASSWORD`, `MEILI_MASTER_KEY`, `ENCRYPTION_KEY` und `ADMIN_PASSWORD` im Passwortmanager. Der Verschlüsselungsschlüssel muss bei Updates und Wiederherstellungen erhalten bleiben. DockerMan speichert auch maskierte Werte auf dem Boot-Stick. Schütze den Stick und seine Sicherungen.

## 4. PostgreSQL und Meilisearch anlegen

Öffne **Docker → Add Container → Template** und wähle jeweils die kopierte Benutzervorlage. Prüfe bei allen vier Diensten **Network Type → Custom: br0** und **Privileged → Off**. Trage unter **Fixed IP address** die gewählte IP ein. Das IP-Feld bleibt in den Vorlagen bewusst leer. DockerMan ergänzt die Adressen anderer Container in den Variablen nicht automatisch.

Die **Extra Parameters** in der erweiterten Ansicht enthalten bereits die nötigen Rechte und Dateisystemoptionen. Lass sie beim ersten Start unverändert. Passwörter direkt ohne umschließende Anführungszeichen eintragen.

| Vorlage | In der WebUI ausfüllen oder prüfen |
|---|---|
| [nocturne-db](br0/nocturne-db.xml) | IP `192.168.178.212`, `POSTGRES_PASSWORD` eintragen. `POSTGRES_DB` und `POSTGRES_USER` stehen auf `nocturne`. Poolpfad `/mnt/cache/appdata/nocturne/postgres` kontrollieren. Das Image initialisiert die Rechte selbst. |
| [nocturne-search](br0/nocturne-search.xml) | IP `192.168.178.213`, `MEILI_MASTER_KEY` eintragen. Poolpfad `/mnt/cache/appdata/nocturne/search` kontrollieren. Produktionsmodus und deaktivierte Telemetrie sind voreingestellt. |

Starte jeden Container mit **Apply**. Warte, bis beide Dienste in `docker ps` als `healthy` erscheinen.

## 5. Browseradresse wählen

Wähle **eine Spalte** und übernimm ihre Werte in die beiden folgenden Vorlagen. Beim HTTPS-Beispiel hat der Proxy die Quell-IP `192.168.178.200`. Ersetze sie durch die Adresse, die das Frontend tatsächlich sieht.

| Container und Variable | Kurzer Test im vertrauten LAN | Betrieb über HTTPS-Proxy |
|---|---|---|
| Backend · `PUBLIC_ORIGIN` | `http://192.168.178.210:3000` | `https://nocturne.example.org` |
| Backend · `ALLOW_HTTP` | `true` | `false` |
| Backend · `TRUSTED_PROXIES` | `192.168.178.210/32` | `192.168.178.210/32,192.168.178.200/32` |
| Frontend · `ORIGIN` | `http://192.168.178.210:3000` | `https://nocturne.example.org` |

**Der Browser muss genau die gewählte Adresse verwenden.** Protokoll, Host und Port müssen mit beiden Origin-Werten übereinstimmen. Trage keinen Pfad und keinen abschließenden Schrägstrich ein. Ein abweichender Aufruf kann beim Login „Zugriff verweigert“ auslösen.

Beim HTTPS-Betrieb den Proxy an `http://192.168.178.210:3000` weiterleiten lassen. Host, Origin, Cookies und Range erhalten, eingehende `X-Forwarded-For` und `X-Real-IP` am äußeren Proxy überschreiben und Caching für `/api` ausschalten. Vertraue nur dem Frontend und den tatsächlichen Proxy-Adressen, keinem ganzen Client-Netz.

## 6. Backend und Frontend starten

Wähle die Vorlage [nocturne-backend](br0/nocturne-backend.xml). Trage die feste IP `192.168.178.211` und die **drei Backend-Werte aus Schritt 5** ein. Ergänze die folgenden Felder.

| Feld | Wert oder Beispiel |
|---|---|
| `DATABASE_URL` | `postgres://nocturne:PASSWORT@192.168.178.212:5432/nocturne?sslmode=disable` – ersetze `PASSWORT` durch den Hexwert von `POSTGRES_PASSWORD`. Bei geänderten DB-Feldern Benutzer und Datenbank ebenfalls anpassen. |
| `MEILI_URL` | `http://192.168.178.213:7700` |
| `NO_PROXY` | Bei einem ausgehenden HTTP-Proxy die direkten Ziele für Suche und Whisparr ergänzen, z. B. `localhost,127.0.0.1,::1,192.168.178.213,whisparr.lan`. Verwende die IPs oder Hostnamen aus den tatsächlichen URLs. |
| `MEILI_API_KEY` | Den Wert von `MEILI_MASTER_KEY` übernehmen |
| `ENCRYPTION_KEY` | Eigener Schlüssel mit genau 64 Hexzeichen |
| `ADMIN_USER`, `ADMIN_PASSWORD` | `admin` und das generierte Erstpasswort. Eine leere Datenbank erfordert ein Passwort von 16 bis 256 UTF-8-Bytes. |
| Medien → `/media` | Tatsächlicher Medienordner, z. B. `/mnt/user/media`, **Read Only** |
| Konfiguration → `/appdata/config` | `/mnt/user/appdata/nocturne/config`, **Read Only** |
| Mediencache → `/appdata/cache` | `/mnt/cache/appdata/nocturne/cache`, **Read/Write** |

Der Benutzer `99:100` braucht Lese- und Verzeichniszugriff auf die Medien und Schreibzugriff auf den Cache. Falls du die IDs änderst, gleiche `PUID`, `PGID`, die Cache-Rechte und `--user=99:100` in den Extra Parameters der App-Container ab. Starte das Backend und warte auf `healthy`.

Wähle anschließend [nocturne-frontend](br0/nocturne-frontend.xml). Trage die feste IP `192.168.178.210`, `ORIGIN` aus Schritt 5 und `API_ORIGIN=http://192.168.178.211:8080` ein. Die API-Adresse endet am Port, ohne `/api`. Hinter einem Proxy ändere auch den **WebUI**-Link in der erweiterten Ansicht auf die externe HTTPS-Adresse. Starte das Frontend.

## 7. Prüfen und Whisparr verbinden

1. Kontrolliere im Unraid-Terminal den Status aller vier Container. Aktiviere Autostart in der Reihenfolge aus Schritt 1. Plane bei Bedarf Wartezeiten für Datenbank und Backend ein und prüfe nach einem Neustart erneut.
   ```sh
   docker ps --filter name=nocturne --format 'table {{.Names}}\t{{.Status}}'
   docker exec nocturne-backend id
   docker inspect nocturne-backend --format '{{range .Mounts}}{{println .Destination .RW}}{{end}}'
   ```
   Erwartet werden viermal `healthy`, die konfigurierten Benutzerrechte, `/media false` und `/appdata/cache true`.
2. Öffne von einem LAN-Client die Browseradresse aus Schritt 5 mit dem Zusatz `/api/health`. Bei HTTP 200 müssen `postgres` und `meilisearch` beide `true` sein. Je nach Unraid-Netzwerkeinstellung kann der Host selbst seine `br0`-Container nicht direkt erreichen.
3. Melde dich auf der Startseite an. Sichere das Passwort und leere anschließend `ADMIN_PASSWORD` über **Edit → Apply** im Backend. Ein vorhandenes Konto behält sein Passwort. Richte im Profil 2FA ein und sichere die Wiederherstellungscodes.
4. Prüfe vor dem ersten Import den **Bibliothekspfad** unter **Administration → System** (siehe unten). Trage unter **Administration → Whisparr** die vom Backend erreichbare Whisparr-Adresse und den API-Key ein. Ordne zum Beispiel `/data/media` in Whisparr dem Mount `/media` in Nocturne zu. Teste die Verbindung und speichere die Instanz.
5. Richte in Whisparr den [Webhook](README.md#4-whisparr-v3-eros-verbinden) mit der erreichbaren Frontend-Adresse und dem Header `X-Webhook-Token` ein. Starte **Administration → System → Bibliothek scannen** und prüfe eine Szene mit Bildern.

Für die erste Wiedergabe ist `TRANSCODER_HWACCEL=cpu` voreingestellt. Optional kannst du später [NVIDIA und die Cache-Grenzen](README.md#3-backend-frontend-und-tls) konfigurieren. Behalte dabei deine Netzwerk- und Origin-Werte aus dieser Anleitung bei.

Der [CUDA-Cache](README.md#3-backend-frontend-und-tls) liegt automatisch im vorhandenen Cache-Mount unter `/appdata/cache/cuda`. Optional im Backend `CUDA_WARMUP=true` für das Vorwärmen des Skalierers ergänzen. Das Template muss dafür nicht neu importiert werden.

**Trickplay auf NVIDIA testen.** Im Backend unter „Extra Parameters“ zusätzlich `--runtime=nvidia` eintragen. Mit `nvidia-smi -L` die GPU-UUID ermitteln und als `NVIDIA_VISIBLE_DEVICES` setzen. `NVIDIA_DRIVER_CAPABILITIES=compute,video,utility` beibehalten. Die Variable `TRICKPLAY_HWACCEL` bei bestehenden Containern bei Bedarf über „Add another Path, Port, Variable, Label or Device“ als Variable hinzufügen und auf `cuda` setzen. Für den Vergleich `TRICKPLAY_WORKERS=1` und `TRANSCODER_HWACCEL=cpu` lassen. Nach „Apply“ unter **Administration → System → Wartung** die letzte neu erzeugte Vorschau prüfen. „CUDA · Schlüsselbilder“ zeigt den schnellen NVIDIA-Pfad. Bei fehlender Unterstützung arbeitet die CPU weiter. Die NVENC-Anzeige im Systemstatus bezieht sich auf die Videowiedergabe.

### Bibliothek und Quellen trennen

Wenn deine Bibliothek relative Video-Symlinks enthält, binde den kleinsten gemeinsamen Ordner von Bibliothek und Originalen schreibgeschützt ein. Prüfe mit `readlink` den gespeicherten Linktext. Im Beispiel verweist `Filme/A/video.mp4` auf `../../Quellen/A/original.mp4`.

| Ort | Einstellung im Beispiel |
|---|---|
| Unraid → Backend → Medien | `/mnt/user/Videos` → `/media` (Read Only) |
| Administration → System → Bibliothekspfad | `/media/Filme` |
| Administration → Whisparr → Pfadzuordnungen | `/data/Filme` → `/media/Filme` |
| Originale im Container | `/media/Quellen` |

Speichere den Pfad vor dem Scan. Der lokale Scan durchläuft nur `/media/Filme`. Whisparr kann das verlinkte Video dort importieren, sofern das Ziel innerhalb von `/media` bleibt und lesbar ist. Neben dem Videolink darf `Filme/A/Pictures` ein relativer Link auf `../../Quellen/A/Pictures` sein. Auch verlinkte Unterordner und Bilder müssen innerhalb von `/media` auflösbar sein. Absolute Links sind gesperrt. Der gewählte Bibliotheksordner selbst darf keinen Symlink im Pfad enthalten.

Die Einstellung gilt für alle Instanzen. Sie begrenzt zukünftige Scans und Importe. Bereits katalogisierte Medien bleiben sichtbar. Eine neue Pfadgrenze ersetzt keine Zugriffsregeln. Nach dem Update müssen Backend und Frontend mit den neuen Images laufen. Das Backend führt die Datenbankmigration beim Start automatisch aus.

## 8. Fehler finden und Updates einspielen

| Symptom | Erste Prüfung |
|---|---|
| Vorlage fehlt oder enthält `172.30.96.x` | Kontrolliere die Dateien unter `templates-user/my-nocturne-*.xml`. Eine ältere Bridge-Vorlage kann unter demselben Namen gespeichert sein. Vorhandene Einstellungen vor einem Austausch sichern. |
| Login meldet „Zugriff verweigert“ | Browseradresse mit `PUBLIC_ORIGIN` und `ORIGIN` vergleichen. Bei HTTP muss `ALLOW_HTTP=true` sein. |
| API nicht erreichbar oder HTTP 503 | Prüfe `API_ORIGIN`, die beiden Dienstadressen im Backend und die Netzwerkregeln. Bei `proxyconnect` im Backend-Log auch `NO_PROXY` prüfen. Lies `docker logs --tail 100 nocturne-backend`. |
| Scan findet keine Dateien | Vergleiche den Pfad in Whisparr mit dem Mapping und prüfe `docker exec nocturne-backend ls -la /media`. |
| Container startet nach Reboot nicht | Prüfe die Startreihenfolge und starte den betroffenen Dienst erneut, sobald die benötigten Dienste gesund sind. |

**Vor Updates** [Datenbank und Schlüssel sichern](README.md#5-backup-und-wiederherstellung). Bei einem Git-Checkout im Unraid-Terminal aktualisieren.

```sh
cd /mnt/user/appdata/nocturne/repo
git pull --ff-only origin main
```

Baue die drei lokalen Images mit den Befehlen aus Schritt 2 neu. Ein Build allein ersetzt laufende Container nicht. Erstelle sie in DockerMan mit den gespeicherten Einstellungen und den neuen lokalen Images neu. Behalte die Hostpfade und Schlüssel bei. Beim Update die Vorlagen auf dem Boot-Stick nicht überschreiben. Prüfe danach erneut die Healthchecks und die Anmeldung.
