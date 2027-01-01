#!/bin/sh
# Without FILE_SERVER_PASSWORD, the mounted .htpasswd is used.
set -e

[ -n "$FILE_SERVER_PASSWORD" ] || exit 0
hash=$(printf '%s' "$FILE_SERVER_PASSWORD" | mkpasswd -m sha512 -P 0)
printf '%s:%s\n' "${FILE_SERVER_USER:?}" "$hash" > /etc/nginx/.htpasswd
