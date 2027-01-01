#!/bin/sh
# Replaces the database and the audios with the ones of the backup in $1.
# Run by "make restore", which sets COMPOSE, ENV, BACKUP_DIR and CONFIRM.
set -eu

: "${COMPOSE:?}" "${ENV:?}"
file=${1:-}
dir=${BACKUP_DIR:-backups}
if [ ! -f "$file" ]; then
  echo "Missing or unknown backup. Use: make restore ENV=$ENV FILE=$dir/<backup>.tar.gz" >&2
  exit 1
fi

umask 077
mkdir -p "$dir"
tmp=$(mktemp -d "$dir/.tmp.XXXXXX")
stopped=
# What to do if it stops halfway
finish() {
  status=$?
  rm -rf "$tmp"
  if [ "$status" -ne 0 ] && [ "$stopped" = unchanged ]; then
    echo 'Nothing was replaced. Starting the apps again' >&2
    in_files 'rm -rf .restoring' </dev/null >/dev/null 2>&1 || true
    # shellcheck disable=SC2086
    [ -z "$running" ] || $COMPOSE start $running >/dev/null 2>&1 || true
  elif [ "$status" -ne 0 ] && [ "$stopped" = changed ]; then
    echo "The data is INCOMPLETE and the API is stopped. Run the restore again, with this backup or with the one made just before: $before" >&2
  fi
  exit "$status"
}
trap finish EXIT
trap 'exit 1' HUP INT TERM

echo 'Checking the backup...'
if ! tar -C "$tmp" -xzf "$file" database.sql audio_files.tar ||
  ! tail -n 20 "$tmp/database.sql" | grep -q '^-- PostgreSQL database dump complete' ||
  ! tar -tf "$tmp/audio_files.tar" >/dev/null; then
  echo "$file isn't a complete backup" >&2
  exit 1
fi

if [ "${CONFIRM:-}" != yes ]; then
  echo "This replaces ALL the accounts and audios of \"$ENV\" with the ones in $file."
  printf 'Type yes to continue: '
  read -r answer || answer=
  if [ "$answer" != yes ]; then echo 'Canceled' >&2; exit 1; fi
fi

in_database() {
  $COMPOSE exec -T -e PGOPTIONS='-c client_min_messages=warning' database psql -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -U user -d audio_mail "$@" >/dev/null
}
in_files() {
  $COMPOSE run --rm --no-deps -T --entrypoint sh nginx -euc "cd /usr/share/nginx/html/audio_files; $1"
}

running=$($COMPOSE ps --services --status running | grep -xE 'api|stt' || true)
stopped=unchanged
before=
$COMPOSE stop api stt >/dev/null 2>&1

echo 'Saving the current data, in case you need it back...'
LABEL=-before-restore ./scripts/backup.sh | tee "$tmp/before"
before=$(sed -n 's/^Saved \(.*\) (.*)$/\1/p' "$tmp/before")
[ -n "$before" ]

echo 'Restoring...'
# Everything that can fail for lack of space comes before the replacement
in_files 'rm -rf .restoring; mkdir .restoring; tar -C .restoring -xf -' < "$tmp/audio_files.tar"
{
  echo "SET lock_timeout = '10s'; DROP SCHEMA public CASCADE; CREATE SCHEMA public;"
  cat "$tmp/database.sql"
} > "$tmp/restore.sql"
in_database -1 < "$tmp/restore.sql"
stopped=changed

in_files 'find . -mindepth 1 -maxdepth 1 ! -name .restoring -exec rm -rf {} +
  find .restoring -mindepth 1 -maxdepth 1 ! -name .restoring -exec mv {} . \;
  rm -rf .restoring; chown -Rh nginx:nginx .' < /dev/null

# The backup can be of an older version
in_database < backend/sql/upgrade.sql
# The backup has sessions that may have ended since, and its transcription
# requests are no longer in the queue, so the API has to send them again
in_database -1 -c "DELETE FROM sessions" \
  -c "UPDATE audio SET stt_requested_at = NULL WHERE transcription_status = 'pending'" < /dev/null
stopped=

if [ -n "$running" ]; then
  # shellcheck disable=SC2086
  $COMPOSE start $running >/dev/null 2>&1
fi
echo "Restored $file. Everyone has to sign in again."
echo "The data from before is in $before"
