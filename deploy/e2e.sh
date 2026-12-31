#!/bin/sh
# Runs the browser tests against a separate, temporary installation. The project
# name differs from the normal one, so real data is never touched.
set -eu
cd "$(dirname "$0")/.."
export POSTGRES_PASSWORD=e2e LABPULSE_HOST=localhost LABPULSE_HTTPS_PORT=8543 LABPULSE_HTTP_PORT=8580
LABPULSE_SECRET_KEY=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
export LABPULSE_SECRET_KEY
export LABPULSE_URL="https://localhost:8543"
# COMPOSE_EXTRA adds options, for example another -f file behind a company proxy.
# shellcheck disable=SC2086
compose() { docker compose -p labpulse-e2e --env-file /dev/null -f deploy/compose.yaml ${COMPOSE_EXTRA:-} "$@"; }
trap 'compose --profile simulator down --remove-orphans --volumes --timeout 2 >/dev/null 2>&1' EXIT
compose --profile simulator down --remove-orphans --volumes --timeout 2 >/dev/null 2>&1
compose up --build --detach --wait
echo "mot de passe de test" | compose exec -T server /server create-admin -email admin@ecole.ma -name "Amina"
echo "mot de passe de test" | compose exec -T server /server create-admin -email salles@ecole.ma -name "Salma"
echo "mot de passe de test" | compose exec -T server /server create-admin -email tickets@ecole.ma -name "Hind"
echo "mot de passe de test" | compose exec -T server /server create-admin -email examens@ecole.ma -name "Driss"
# Six computers, installed before their room exists.
KEY=$(compose exec -T server /server enroll-token -uses 6 -quiet)
compose --profile simulator build simulator
export LABPULSE_SIMULATOR=labpulse-e2e-simulator
compose --profile simulator run --detach --name "$LABPULSE_SIMULATOR" simulator \
	-server https://localhost -key "$KEY" -state /state -devices 6 -rooms 1 >/dev/null
(cd web && npx playwright test "$@")
