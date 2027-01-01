#!/bin/sh
# Saves the database and the audios in one file, without stopping the app.
# Run by "make backup", which sets COMPOSE, ENV, BACKUP_DIR and KEEP.
#
# The queues and .env.prod aren't included.
set -eu

: "${COMPOSE:?}" "${ENV:?}"
dir=${BACKUP_DIR:-backups}
keep=${KEEP:-}
label=${LABEL:-}
case $keep in
  '') ;;
  *[!0-9]* | 0*) echo 'KEEP must be a positive number' >&2; exit 1 ;;
esac

# The backups have private audios
umask 077
mkdir -p "$dir"
tmp=$(mktemp -d "$dir/.tmp.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

$COMPOSE up -d --no-recreate --wait database >"$tmp/log" 2>&1 || { cat "$tmp/log" >&2; exit 1; }

# The database first: an audio sent meanwhile is then an extra file, and not a
# row without its file
echo 'Saving the database...'
$COMPOSE exec -T database pg_dump -h 127.0.0.1 -U user --no-owner --no-privileges audio_mail > "$tmp/database.sql"

echo 'Saving the audios...'
try=1
# It fails if a file is deleted while it is read
until $COMPOSE run --rm --no-deps -T --entrypoint tar nginx \
  -C /usr/share/nginx/html/audio_files --exclude ./.restoring -cf - . > "$tmp/audio_files.tar" 2>"$tmp/log"; do
  if [ "$try" -ge 3 ]; then cat "$tmp/log" >&2; echo 'Could not save the audios' >&2; exit 1; fi
  try=$((try + 1))
done

name=private-voice-mail-$ENV-$(date +%Y%m%d-%H%M%S)$label.tar.gz
if [ -e "$dir/$name" ]; then echo "$dir/$name already exists" >&2; exit 1; fi
tar -C "$tmp" -czf "$tmp/backup.tar.gz" database.sql audio_files.tar
# Only a complete backup gets its final name
mv "$tmp/backup.tar.gz" "$dir/$name"
echo "Saved $dir/$name ($(du -h "$dir/$name" | cut -f1))"

if [ -n "$keep" ]; then
  # Only the ones with exactly this format, so the ones made before a restore stay
  find "$dir" -maxdepth 1 -type f \
    -name "private-voice-mail-$ENV-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9].tar.gz" |
    sort -r | tail -n "+$((keep + 1))" | while IFS= read -r old; do
      rm -- "$old"
      echo "Deleted the old $old"
    done
fi
