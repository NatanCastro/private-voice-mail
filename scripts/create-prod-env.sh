#!/bin/sh
# Creates .env.prod with the domain in $1 and new passwords.
set -eu

file=.env.prod
domain=${1:-}

# The databases keep the passwords they were created with, so new ones would
# lock the apps out
if [ -e "$file" ]; then
  echo "Using the existing $file"
  exit 0
fi
if ! printf '%s' "$domain" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$'; then
  echo 'Missing or invalid domain. Use: make setup ENV=prod DOMAIN=voz.example.com' >&2
  exit 1
fi

# Only letters and digits, because one of them goes inside a URL
password() { od -An -N24 -tx1 /dev/urandom | tr -d ' \n'; }

umask 077
cat > "$file.tmp" <<EOF
# Keep a copy of this file somewhere safe. The passwords are saved in the
# volumes when they are created: changing them only here breaks the apps.
DOMAIN=$domain
POSTGRES_PASSWORD=$(password)
RABBITMQ_PASSWORD=$(password)
FILE_SERVER_PASSWORD=$(password)
EOF
mv "$file.tmp" "$file"
echo "Created $file"
