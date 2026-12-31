#!/bin/sh
# Builds the agents in bin/ and signs them, for the automatic updates.
#   sh deploy/sign-agents.sh DESTINATION
# The private key stays on this computer. It never goes on a server or a USB stick.
set -eu
cd "$(dirname "$0")/.."
KEY=${LABPULSE_SIGNING_KEY:-$HOME/.labpulse/signing.key}
OUT=$1
[ -f "$KEY" ] || { echo "Clé de signature absente : $KEY" >&2; exit 1; }
# shellcheck disable=SC2086
docker build ${BUILD_EXTRA:-} -f deploy/server.Dockerfile --target agents --output bin .
# shellcheck disable=SC2086
docker build ${BUILD_EXTRA:-} -f deploy/server.Dockerfile --target tools --output bin/tools .
sign() { bin/tools/release sign -key "$KEY" -public internal/agent/update/public.key -version "$(cat VERSION)" -out "$OUT" -system "$1" -in "$2"; }
sign windows bin/windows/labpulse-agent.exe
sign linux bin/linux/labpulse-agent
