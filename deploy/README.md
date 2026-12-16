# Nocturne auf Docker und Unraid

Alle Befehle beginnen im Ordner deploy. Für lokale Entwicklung Node 24, npm 11, Go 1.26.12 und Docker Compose v2 verwenden.

## Erststart

```sh
node init-env.mjs
mkdir -p appdata/config appdata/cache appdata/media
docker compose up -d --build
curl -fsS --retry 10 --retry-connrefused --retry-delay 2 http://localhost:3000/api/health
node --env-file=.env smoke.mjs
```

Der Generator erzeugt vier unabhängige Zufallswerte und überschreibt keine vorhandene .env. Alternativ .env.example kopieren, POSTGRES_PASSWORD, MEILI_MASTER_KEY und ENCRYPTION_KEY mit jeweils eigenen 32-Byte-Hexwerten belegen und chmod 600 .env setzen. Nur für lokale Entwicklung ist HTTP freigegeben. Die Adresse im Browser muss exakt PUBLIC_ORIGIN entsprechen. Nur das Frontend wird veröffentlicht.

Bei manueller Einrichtung zusätzlich `ADMIN_PASSWORD` in der `.env` setzen. Das Backend verlangt **mindestens 16 und höchstens 256 UTF-8-Bytes**. ASCII-Zeichen zählen jeweils ein Byte, Umlaute und Emojis können mehrere Bytes belegen. Einfache Anführungszeichen sind optional und verhindern, dass Compose etwa `$Passwort` als Variable auswertet. Das generierte Hex-Passwort funktioniert auch ohne sie.

```dotenv
# Beispiel durch ein eigenes Passwort ersetzen
ADMIN_PASSWORD='Beispiel$Passwort#2026!'
```

Beim Anmelden die äußeren Anführungszeichen weglassen. Falls der Erststart wegen eines zu kurzen Passworts abgebrochen ist, die Zeile korrigieren und im Ordner `deploy` erneut `docker compose up -d` ausführen. Die Volumes bleiben erhalten.

Der erste Start erstellt ADMIN_USER (Standard admin) mit ADMIN_PASSWORD. Den Zugang sicher im Passwortmanager hinterlegen, nach dem Smoke-Test ADMIN_PASSWORD aus .env entfernen und mit `docker compose up -d --no-deps backend` den Container neu erstellen. Änderungen der Variablen setzen kein Passwort zurück. Der Smoke-Test benötigt das aktuelle Passwort und verbraucht zwei Loginversuche. Der Login-Limiter erlaubt pro ermittelter Client-IP fünf Versuche und gibt alle zehn Sekunden einen weiteren frei. Am TLS-Proxy zusätzlich pro Client begrenzen.

### TLS beim Docker-Build

Der Standard-Build benötigt BuildKit und keine Zusatzparameter. Debian Slim enthält anfangs kein CA-Bündel. Nocturne stellt die Debian-Quellen auf HTTPS um und verwendet für APT die öffentlichen Root-CAs des Go-Basisimages. TLS-Prüfung und Debian-Signaturprüfung bleiben aktiv.

Bei `certificate verify failed` zuerst mit `date -u` die Uhr des Docker-Hosts prüfen und bei Abweichungen NTP synchronisieren. Mit `curl -Iv https://deb.debian.org/debian/` den Zertifikatsaussteller prüfen. Der Host kann einer internen CA vertrauen, die im Build fehlt. Scheitert bereits der Abruf der Basisimages, muss der Docker-Daemon bzw. BuildKit selbst dem Registry-Proxy vertrauen.

- Für einen ausgehenden Proxy die Proxy-Variablen in der Shell exportieren und beim Build über `--build-arg HTTP_PROXY --build-arg HTTPS_PROXY --build-arg NO_PROXY` weiterreichen. Bei Bedarf die entsprechenden kleingeschriebenen Variablen für APT übergeben. Keine Zugangsdaten ins Dockerfile schreiben. Die Laufzeitwerte `TRUSTED_PROXIES` und `NO_PROXY` im Compose-Service konfigurieren den Build nicht.
- Bei TLS-Inspektion das öffentliche Root-Zertifikat der Organisation im PEM-Format aus vertrauenswürdiger Quelle beziehen, den Fingerabdruck prüfen und die Datei außerhalb des Repositorys ablegen. Keinen privaten Schlüssel verwenden. Im Ordner `deploy` nach dem Erzeugen der `.env` ausführen.

```sh
export BUILD_CA_FILE=/pfad/zur/firmen-root-ca.pem
docker compose -f docker-compose.yml -f docker-compose.build-ca.yml build --no-cache backend frontend
docker compose up -d
```

Die optionale CA gilt für den Go-Moduldownload und APT im Backend-Build sowie für npm im Frontend-Build. Bei npm-Fehlern wie `SELF_SIGNED_CERT_IN_CHAIN` zusätzlich die Vertrauenskette für `registry.npmjs.org` prüfen. Bei CA-Wechsel erneut mit `--no-cache` bauen, da BuildKit Änderungen am Secret-Inhalt nicht als Cache-Schlüssel verwendet. Das Secret wird zur Laufzeit in keinem der beiden Container eingebunden. Interne HTTPS-Dienste zur Laufzeit benötigen gegebenenfalls ein separates Vertrauensbündel.

### Vertrauen in Proxys und 2FA

Compose reserviert 172.30.96.0/28 für die Verbindung zwischen Frontend und Backend. Bei Überschneidungen Subnetz, Frontend-IP und TRUSTED_PROXIES gemeinsam ändern. Ohne Compose vertraut Go standardmäßig nur 127.0.0.1/32 und ::1/128. Ein leerer Wert deaktiviert das Vertrauen. In Compose steht zusätzlich 172.30.96.3/32 für das Frontend. Bei einem vorgeschalteten Proxy dessen genaue Quell-IP ergänzen. Ungeprüfte Client-Netze gehören nicht in diese Liste. Wenn NAT alle Anfragen auf eine Gateway-Adresse umschreibt, den TLS-Proxy direkt im Netzwerk mit fester IP betreiben. Der äußerste Proxy soll fremde Header überschreiben, etwa bei Nginx mit `proxy_set_header X-Forwarded-For $remote_addr` und `proxy_set_header X-Real-IP $remote_addr` in der jeweiligen Direktive. ADDRESS_HEADER in Node nicht setzen. Bei Docker-Hosts mit ausgehendem HTTP-Proxy interne Dienstnamen in NO_PROXY aufnehmen.

TOTP benötigt den dauerhaft gesicherten ENCRYPTION_KEY und korrekte Systemzeit. Unter Profil mit Passwort bestätigen, QR-Code scannen, aktuellen Code eingeben und zehn Einmalcodes sichern. Nach Aktivierung den nächsten Code abwarten. Bei Geräteverlust beim Login einen Wiederherstellungscode im selben Feld eingeben. REQUIRE_2FA_FOR_ADMINS=true oder REQUIRE_2FA_ALL=true erzwingt die Einrichtung. Passwort-Reset hebt 2FA nicht auf. Unter Profil lassen sich einzelne andere Geräte oder sämtliche anderen Sitzungen abmelden. Die Administration bietet Konten, Whisparr und Wartungsaktionen unter /admin.

## Lokale Entwicklung

Einen laufenden Compose-Stack zuerst mit `docker compose down` stoppen. Volumes behalten. Für eine neue Installation einmal init-env.mjs ausführen.

```sh
docker compose -f docker-compose.yml -f docker-compose.local.yml up -d --wait postgres meilisearch
cd ../backend
go mod download
go test ./...
go build ./cmd/server
set -a
. ../deploy/.env
set +a
export DATABASE_URL="postgres://nocturne:$POSTGRES_PASSWORD@127.0.0.1:5432/nocturne?sslmode=disable"
export MEILI_URL=http://127.0.0.1:7700 LISTEN_ADDR=127.0.0.1:8080
./server
```

Nur selbst erstellte, shell-kompatible .env einlesen. In einem zweiten Terminal ab frontend:

```sh
npm ci
npm run check
npm run build
npm run dev -- --port 3000 --strictPort
```

Die lokalen Ports 5432 und 7700 sind nur an Loopback gebunden. GET /api/health erwartet postgres und meilisearch jeweils true. POST /api/auth/login erwartet JSON mit username und password, GET /api/auth/me die Sitzung und POST /api/auth/logout widerruft sie. Beide POSTs benötigen den Origin-Header.

## Unraid

Bei einer eigenen LAN-IP pro Container verwende die [vier br0-Vorlagen und die Anleitung für DockerMan](unraid/br0.md).

Für ein [eigenes Bridge-Netz mit DockerMan](unraid/README.md) oder Compose gelten die folgenden Hinweise.

- Images mit Compose bauen oder einzeln mit den jeweiligen Build-Kontexten backend, frontend und deploy (Meili.Dockerfile). Container im selben benutzerdefinierten Bridge-Netz wie in docker-compose.yml benennen. PostgreSQL und Meilisearch ohne veröffentlichte Ports betreiben. Das Postgres-Image initialisiert sein Volume selbst und wechselt für den Server zum postgres-Nutzer. Der Meilisearch-Datenordner gehört 1000:1000.
- APPDATA z. B. /mnt/user/appdata/nocturne und MEDIA_PATH z. B. /mnt/user/media. config und Medien schreibgeschützt einbinden. cache vorab für die gewählte UID/GID beschreibbar machen. PG-Daten lokal auf einem für PostgreSQL geeigneten Dateisystem halten. Vor Updates Datenbank und Konfiguration sichern.
- Bei Unraid z. B. PUID=99 und PGID=100 mit --user=99:100 für beide App-Container setzen. Falls ein Template das Backend als root startet, wechselt der Entrypoint per gosu zu den explizit gesetzten IDs. Dafür SETUID und SETGID zulassen. Der Standardpfad über --user benötigt keine Capabilities.
- Für externen Betrieb PUBLIC_ORIGIN auf die vollständige HTTPS-Origin ohne abschließenden Slash setzen, ALLOW_HTTP=false, ORIGIN im Frontend identisch. API_ORIGIN=http://backend:8080. BIND_ADDRESS nur bei Bedarf für einen externen Reverse Proxy anpassen. Proxy muss Origin erhalten und TLS terminieren. Datenbank-URL aus Compose nur im privaten lokalen Netz verwenden.
- Optional NVIDIA-Treiber und Container Toolkit installieren, dem Backend --runtime=nvidia sowie NVIDIA_VISIBLE_DEVICES mit Geräte-UUID und NVIDIA_DRIVER_CAPABILITIES=compute,video,utility geben. Ohne GPU bleibt der Standard void. TRANSCODER_HWACCEL=auto oder nvenc testet beim Start einen echten Encode und fällt bei fehlender GPU auf libx264 zurück. Standard ist TRANSCODER_HWACCEL=cpu. Für NVIDIA mit Compose zuerst TRANSCODER_HWACCEL=nvenc und NVIDIA_VISIBLE_DEVICES mit Geräte-UUID setzen, dann `docker compose -f docker-compose.yml -f docker-compose.nvidia.yml up -d --build --wait` starten. Ohne installierte NVIDIA-Runtime das Overlay weglassen. Das Backend protokolliert das Testergebnis beim Start.
- Für bis zu acht HLS-Sitzungen ausreichend Platz in /appdata/cache/transcode vorsehen. Der Ordner gehört exklusiv einer Backend-Instanz. Nach drei Minuten Inaktivität läuft eine Sitzung ab. /appdata/cache/trickplay enthält wiederverwendbare Vorschauen. Ein Admin kann über POST /api/admin/trickplay?id=123 mit Sitzung und Origin die Vorschau einer Szene erneuern. /media bleibt schreibgeschützt.

## Whisparr v3

Neue Installationen erhalten ENCRYPTION_KEY über init-env.mjs. Für bestehende Installationen einmalig einen eigenen 32-Byte-Schlüssel mit `openssl rand -hex 32` erzeugen und sicher als ENCRYPTION_KEY in deploy/.env hinterlegen. Vorhandene Schlüssel nicht ersetzen. Getrennt von der Datenbank sichern. Ohne den ursprünglichen Schlüssel lassen sich gespeicherte API-Keys nicht entschlüsseln.

Das Backend braucht Leserechte für /media und Schreibrechte für /appdata/cache/images unter der gewählten PUID/PGID. Nach einem Update beide App-Container neu bauen. Instanz unter Administration → Whisparr anlegen, den nur einmal ausgegebenen Webhook-Token sicher speichern und den ersten Sync auslösen. In Whisparr einen JSON-Webhook für Import, Upgrade, Rename und Movie File Delete an die öffentliche Nocturne-Adresse mit Pfad /api/webhooks/whisparr und Header X-Webhook-Token einrichten. Die genauen JSON-Formate stehen in Abschnitt 8 der SPEC.md.

## Bibliothek und Suche

**Administration → System** zeigt den aktuellen oder letzten manuellen Auftrag bis zum Backend-Neustart. „Bibliothek scannen“ prüft alle Whisparr-Instanzen einschließlich Fotoordnern. Der Full-Sync unter Whisparr prüft eine Instanz. „Meilisearch neu indizieren“ baut nur die Suchindizes neu auf. Für ein konsistentes Abbild nach einem Import dessen Abschluss abwarten. Die automatische Suche übernimmt spätere Katalogänderungen.

Verbindungsvariablen für Einzelcontainer sind DATABASE_URL, MEILI_URL und MEILI_API_KEY im Backend sowie API_ORIGIN und ORIGIN im Frontend. Compose leitet sie aus den internen Dienstnamen und der .env ab. Die [Variablentabelle](../README.md#einstellungen-in-deployenv) beschreibt die Host-Optionen. Whisparr-URLs, API-Keys und Pfadzuordnungen werden über das Admin-Formular gespeichert.

## Suche und Integrationstest

Compose übergibt MEILI_API_KEY ausschließlich an das Backend. Standardmäßig verwendet es den vorhandenen MEILI_MASTER_KEY. Für getrennte Unraid-Container MEILI_URL und MEILI_API_KEY im Backend setzen. Ein separater Schlüssel benötigt Lese-, Schreib-, Einstellungs-, Erstellungs-, Task-Lese- und Swap-Rechte für scenes, performers und deren _rebuild-Indizes. Die Suche wird beim Start aufgebaut. Für einen manuellen Neuaufbau mit Admin-Sitzung POST /api/admin/search/reindex senden.

Für den vollständigen Integrationstest ab backend die Variablen TEST_DATABASE_URL, TEST_MEILI_URL und TEST_MEILI_KEY für wegwerfbare, isolierte Testdienste setzen und ./test-import.sh starten. Der Test migriert die Testdatenbank und ersetzt die Suchindizes. Keine produktiven Verbindungen verwenden. Ohne externe Testdienste überspringt go test die entsprechenden Integrationsfälle.


Für die zusätzlichen Browserläufe mit Player, TOTP und Administration zuerst in frontend mit npm ci und npm run build den Produktionsbuild erstellen. Dann in backend mit denselben isolierten Testdiensten und installiertem Chromium ausführen.

```sh
TEST_LIVE_PLAYER=1 CHROMIUM_PATH=/usr/bin/chromium ./test-import.sh
```
