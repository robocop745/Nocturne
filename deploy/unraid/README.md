# Nocturne als Einzelcontainer auf Unraid

**Eigene LAN-IP pro Container?** Folge der [Anleitung für das vorhandene Netzwerk br0](br0.md) mit [vier DockerMan-Vorlagen](br0/). Überspringe die folgenden Schritte zur Einrichtung eines separaten Netzwerks.

## Alternative mit eigener Docker-Bridge

Die beiden DockerMan-Vorlagen in diesem Ordner verwenden lokal gebaute Images. Sie setzen ein eigenes Bridge-Netz, einen TLS-Proxy und eine feste Frontend-IP voraus. Nur das Frontend ist ein Einstiegspunkt. Prüfe vorab, dass 172.30.96.0/28 frei ist. Bei einer Änderung Netzwerk, feste IPs und TRUSTED_PROXIES gemeinsam anpassen.

## 1. Images und Speicher vorbereiten

Im ausgecheckten Repository auf dem Unraid-Host ausführen. Für PostgreSQL den Poolnamen und das lokale Dateisystem prüfen. Der PostgreSQL-Pfad muss auf dem Pool verbleiben und vom Mover ausgeschlossen sein.

```sh
docker network create --subnet=172.30.96.0/28 --ip-range=172.30.96.8/29 nocturne
docker build -t nocturne-backend:local backend
docker build -t nocturne-frontend:local frontend
docker build -t nocturne-search:local -f deploy/Meili.Dockerfile deploy
mkdir -p /mnt/cache/appdata/nocturne/postgres
mkdir -p /mnt/user/appdata/nocturne/{config,cache,search}
chown 99:100 /mnt/user/appdata/nocturne/cache
chown 1000:1000 /mnt/user/appdata/nocturne/search
chmod 750 /mnt/user/appdata/nocturne/{cache,search}
cp deploy/unraid/nocturne-*.xml /boot/config/plugins/dockerMan/templates-user/
```

Die XML-Dateien enthalten keine echten Zugangsdaten. DockerMan speichert eingegebene Variablen auch bei maskierter Anzeige auf dem Boot-Stick. Schütze Unraid-Zugang und Sicherungen entsprechend. Für Passwort, Meilisearch-Schlüssel, ENCRYPTION_KEY und Admin-Erstpasswort jeweils separat `openssl rand -hex 32` ausführen und die Werte im Passwortmanager sichern.

Bei TLS-Fehlern unter **Settings → Date and Time** die Systemzeit und NTP prüfen. Für einen Proxy mit TLS-Inspektion die beiden App-Builds oben durch folgende BuildKit-Aufrufe ersetzen. Die geprüfte öffentliche Root-CA als PEM außerhalb des Build-Kontexts speichern.

```sh
docker build --no-cache --secret id=build_ca,src=/mnt/user/appdata/nocturne/firmen-root-ca.pem \
  -t nocturne-backend:local backend
docker build --no-cache --secret id=build_ca,src=/mnt/user/appdata/nocturne/firmen-root-ca.pem \
  -t nocturne-frontend:local frontend
```

Bei explizitem Proxy die exportierten Variablen mit `--build-arg HTTP_PROXY --build-arg HTTPS_PROXY --build-arg NO_PROXY` übergeben. Siehe [TLS beim Docker-Build](../README.md#tls-beim-docker-build) für die Trennung von Registry, Build und Laufzeit.

## 2. PostgreSQL 17 und Meilisearch

Unter **Docker → Add Container** jeden Dienst im Netzwerk `Custom: nocturne` anlegen. Keine Host-Ports für diese beiden Dienste und das Backend eintragen. Automatischen Start in der Reihenfolge Datenbank, Suche, Backend, Frontend konfigurieren.

1. `nocturne-db` mit Image `postgres:17-alpine`, POSTGRES_USER=nocturne, POSTGRES_DB=nocturne und POSTGRES_PASSWORD anlegen. Den Poolpfad `/mnt/cache/appdata/nocturne/postgres` nach `/var/lib/postgresql/data` (rw) mappen. Das offizielle Image initialisiert die Berechtigungen. Keine App-PUID erzwingen. In Extra Parameters `--security-opt=no-new-privileges:true --cap-drop=ALL --cap-add=CHOWN --cap-add=DAC_OVERRIDE --cap-add=FOWNER --cap-add=SETUID --cap-add=SETGID --read-only --tmpfs=/tmp:rw,noexec,nosuid,size=64m --tmpfs=/var/run/postgresql:rw,noexec,nosuid,size=16m --health-cmd="pg_isready -U nocturne -d nocturne" --health-interval=10s` eintragen.
2. `nocturne-search` mit Image `nocturne-search:local` anlegen. MEILI_ENV=production, MEILI_NO_ANALYTICS=true und MEILI_MASTER_KEY setzen. Den Ordner `/mnt/user/appdata/nocturne/search` nach `/meili_data` (rw) mappen. Extra Parameters sind `--security-opt=no-new-privileges:true --read-only --cap-drop=ALL --tmpfs=/tmp:rw,noexec,nosuid,size=64m`. Das Image nutzt UID/GID 1000 und enthält den Healthcheck.
3. Beide Dienste starten und in `docker ps` den Zustand healthy abwarten.

## 3. Backend, Frontend und TLS

1. **Add Container → Template → nocturne-backend** wählen. Feste IP 172.30.96.2 kontrollieren. Für DATABASE_URL `postgres://nocturne:PASSWORT@nocturne-db:5432/nocturne?sslmode=disable` mit dem generierten Hexpasswort einsetzen. Diese Verbindung nur im isolierten Docker-Netz verwenden. MEILI_API_KEY mit dem Suchschlüssel belegen, ENCRYPTION_KEY dauerhaft setzen. Für die Erstinstallation `ADMIN_PASSWORD` mit mindestens 16 und höchstens 256 UTF-8-Bytes setzen. Im DockerMan-Feld den Wert direkt eingeben. Die einfachen Anführungszeichen in den Beispielen für Compose gehören zur `.env`-Syntax.
2. Medienquelle z. B. `/mnt/user/media` nach `/media` ausschließlich **Read Only** einbinden. Der Benutzer 99 mit Gruppe 100 braucht Lese- und Verzeichniszugriff. Nur der Cache ist beschreibbar. Bei anderer UID/GID sowohl PUID/PGID als auch `--user=99:100` in den App-Vorlagen und die Cache-Rechte anpassen.
3. Standard ist TRANSCODER_HWACCEL=cpu. HEVC Main und Main 10 werden in browserkompatibles H.264/HLS umgewandelt. Für NVIDIA optional das NVIDIA-Driver-Plugin einrichten, GPU-UUID mit `nvidia-smi -L` ermitteln, im Backend `--runtime=nvidia` zu Extra Parameters hinzufügen und NVIDIA_VISIBLE_DEVICES auf die vollständige GPU-UUID setzen. NVIDIA_DRIVER_CAPABILITIES=compute,video,utility beibehalten. TRANSCODER_HWACCEL explizit auf nvenc oder auto setzen. Der Start prüft einen echten Encode und kann auf libx264 zurückfallen. Status in Administration → System prüfen. Für die unabhängige Vorschau-Dekodierung kann mit derselben GPU-Freigabe `TRICKPLAY_HWACCEL=cuda` gesetzt werden. Standard ist `cpu`.
4. PUBLIC_ORIGIN auf die externe HTTPS-Adresse ohne abschließenden Slash setzen. In TRUSTED_PROXIES die feste Frontend-IP 172.30.96.3/32 und die **tatsächliche Quell-IP des TLS-Proxys** als einzelne CIDRs eintragen. Bei einem Proxy mit 172.30.96.4 beispielsweise `172.30.96.3/32,172.30.96.4/32`. Der äußerste Proxy muss eingehende X-Forwarded-For und X-Real-IP überschreiben. Keine Client-Netze eintragen. Backend starten und Healthcheck abwarten.
5. Vorlage **nocturne-frontend** mit IP 172.30.96.3 wählen und ORIGIN identisch zu PUBLIC_ORIGIN setzen. TLS-Proxy an das Netzwerk anschließen und intern an `http://nocturne-frontend:3000` weiterleiten. In diesem Fall das Host-Port-Mapping entfernen. Bei einem externen Proxy den Host-Port nur für den Proxy erreichbar machen. Host, Origin, Cookies und Range erhalten. Kein Proxy-Caching für /api. Die Weboberfläche über die konfigurierte HTTPS-Adresse öffnen.
6. Als Admin anmelden. ADMIN_PASSWORD aus der Backend-Vorlage entfernen und Container neu erstellen. In Profil die 2FA einrichten und Wiederherstellungscodes getrennt sichern. REQUIRE_2FA_FOR_ADMINS oder REQUIRE_2FA_ALL bei Bedarf auf true setzen. Serverzeit per NTP synchronisieren.

**CUDA-Cache.** Das Backend legt bei GPU-Konfiguration `/appdata/cache/cuda` auf dem vorhandenen Cache-Volume an. UID und GID des Backends (üblich 99:100) benötigen dort Schreibrechte. Das neue Image bringt die Pfadeinstellung mit, auch bei bestehenden Templates. Bei einem älteren Image den Unterordner als Backend-Benutzer anlegen und `CUDA_CACHE_PATH=/appdata/cache/cuda` sowie `CUDA_CACHE_DISABLE=0` als Container-Variablen setzen. Optional kompiliert `CUDA_WARMUP=true` beim Start mit aktivem NVENC im Hintergrund den Skalierer. Nach einem Treiberwechsel oder mit leerem Cache kann die erste Skalierung länger dauern. Zwei Qualitätswechsel vergleichen mit `docker logs --since 5m nocturne-backend 2>&1 | grep 'hls ready'`.

Für den Cache gelten standardmäßig 51200 MiB Gesamtbudget (`CACHE_MAX_MIB`) und 2048 MiB freie Reserve (`CACHE_MIN_FREE_MIB`). Bei einem gepoolten Share kann der gemeldete freie Speicher von der Kapazität des einzelnen Datenträgers abweichen. Für verlässliche Grenzen einen eigenen Pool oder ein Volume mit Dateisystemquota verwenden. Bei Erreichen der Grenzwerte enden alle HLS-Sitzungen.

## 4. Whisparr v3 Eros verbinden

1. In Administration → Whisparr die Instanz-URL mit intern erreichbarem Namen und den API-Key eintragen. Bei getrennten Netzen die tatsächlich erreichbare Adresse verwenden.
2. Ist derselbe Medienbestand in Whisparr unter `/data/media` und in Nocturne unter `/media` sichtbar, die Zuordnung `/data/media` → `/media` setzen. Aus `/data/media/Studio/Film/movie.mp4` wird `/media/Studio/Film/movie.mp4`. Verbindung testen und speichern.
3. Webhook-URL und einmal angezeigten Token kopieren. In Whisparr unter Settings → Connect → Webhook die URL mit Pfad `/api/webhooks/whisparr`, Methode POST, JSON und benutzerdefiniertem Header `X-Webhook-Token` eintragen. Import, Upgrade, Rename und Movie File Delete auswählen. Testen und speichern. Nach jeder Rotation den Header sofort aktualisieren. Kein Token im Querystring.
4. Unter Administration → System „Bibliothek scannen“ für alle Instanzen wählen oder unter Whisparr den Full-Sync für eine Instanz starten. Unter System zeigen die beiden Auftragskarten Fortschritt, Fehler und letzten Abschluss. „Meilisearch neu indizieren“ baut die Suche aus der Datenbank neu auf. Vorschauen lassen sich separat nacherzeugen. Das Leeren des HLS-Caches beendet laufende HLS-Sitzungen.

## 5. Backup und Wiederherstellung

Vor Updates die Datenbank mit `docker exec nocturne-db pg_dump -U nocturne -Fc nocturne > nocturne.dump` an einen geschützten Ort sichern. Medien separat sichern. ENCRYPTION_KEY, Vorlagen und Zugangsdaten getrennt vom Dump verwahren. Für die Wiederherstellung App-Container stoppen, ein frisches PostgreSQL-17-Volume mit denselben Rollen bereitstellen und den Dump in die leere Datenbank einspielen.

```sh
docker exec -i nocturne-db pg_restore -U nocturne -d nocturne --exit-on-error < nocturne.dump
docker exec nocturne-db psql -U nocturne -d nocturne -c 'DELETE FROM sessions'
```

Den ursprünglichen ENCRYPTION_KEY eintragen. Suchindex und Cache können neu erstellt werden. Dienste in Startreihenfolge hochfahren, Anmeldung und Whisparr-Verbindung prüfen. Nach einem Restore können seit dem Backup verbrauchte Recovery-Codes wieder gültig sein. Den Dump entsprechend wie ein Geheimnis behandeln. Für Updates Images aus dem gewünschten Git-Stand neu bauen und Container mit den bestehenden Vorlagen neu erstellen.
