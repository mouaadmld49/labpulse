#!/bin/sh
# Creates .env with random secrets, once. An existing file is never changed:
# losing LABPULSE_SECRET_KEY makes every TOTP secret unreadable.
set -eu
cd "$(dirname "$0")/.."
[ -e .env ] && exit 0
umask 077
cat > .env <<EOF
POSTGRES_PASSWORD=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
LABPULSE_SECRET_KEY=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
LABPULSE_HOST=localhost
LABPULSE_HTTPS_PORT=8443
LABPULSE_HTTP_PORT=8480
EOF
echo "Fichier .env créé avec des secrets aléatoires."
