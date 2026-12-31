#!/bin/sh
# Runs the browser tests against a separate, temporary installation. The project
# name differs from the normal one, so real data is never touched.
set -eu
cd "$(dirname "$0")/.."
export POSTGRES_PASSWORD=e2e LABPULSE_HOST=localhost LABPULSE_HTTPS_PORT=8543
export LABPULSE_SECRET_KEY="$(head -c 32 /dev/urandom | base64 | tr -d '\n')"
export LABPULSE_URL="https://localhost:8543"
# COMPOSE_EXTRA adds options, for example another -f file behind a company proxy.
# shellcheck disable=SC2086
compose() { docker compose -p labpulse-e2e --env-file /dev/null -f deploy/compose.yaml ${COMPOSE_EXTRA:-} "$@"; }
trap 'compose down --volumes --timeout 2 >/dev/null 2>&1' EXIT
compose down --volumes --timeout 2 >/dev/null 2>&1
compose up --build --detach --wait
echo "mot de passe de test" | compose exec -T server /server create-admin -email admin@ecole.ma -name "Amina"
(cd web && npx playwright test "$@")
