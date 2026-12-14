#!/bin/sh
set -eu
uid=${PUID:-$(id -u)}
gid=${PGID:-$(id -g)}
for n in "$uid" "$gid"; do
 case "$n" in ''|*[!0-9]*) exit 64;; esac
 [ "$n" -gt 0 ] && [ "$n" -lt 4294967295 ] || exit 64
done
if [ "$(id -u)" = 0 ]; then
 exec gosu "$uid:$gid" nocturne
fi
[ "$(id -u):$(id -g)" = "$uid:$gid" ] || { echo "Set Docker --user to PUID:PGID" >&2; exit 64; }
exec nocturne
