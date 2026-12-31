#!/bin/sh
# Makes the folder to copy on a USB stick: everything needed to install LabPulse on
# a server without Internet. Needs Docker and Internet here.
#   UBUNTU=26.04 sh deploy/package.sh
set -eu
cd "$(dirname "$0")/.."
UBUNTU=${UBUNTU:-26.04}
VERSION=$(cat VERSION)
OUT=dist/labpulse-$VERSION-ubuntu-$UBUNTU
[ ! -e "$OUT" ] || { echo "$OUT existe déjà : supprime ce dossier d'abord." >&2; exit 1; }
mkdir -p "$OUT/packages"
export LABPULSE_VERSION="$VERSION" POSTGRES_PASSWORD=x LABPULSE_SECRET_KEY=x LABPULSE_HOST=x LABPULSE_QR_URL=x
# shellcheck disable=SC2086
docker compose --env-file /dev/null -f deploy/compose.yaml -f deploy/server/server.yaml ${COMPOSE_EXTRA:-} build server web
# shellcheck disable=SC2086
docker build ${BUILD_EXTRA:-} -f deploy/server.Dockerfile --target agents --output "$OUT/agents" .
# The installation assistant.
# shellcheck disable=SC2086
docker build ${BUILD_EXTRA:-} -f deploy/server.Dockerfile --target setup --output "$OUT" .
DB=$(sed -n 's/.*image: \(postgres:[^ ]*\).*/\1/p' deploy/compose.yaml)
docker pull --quiet "$DB"
docker save "$DB" "labpulse-server:$VERSION" "labpulse-web:$VERSION" | gzip >"$OUT/images.tar.gz"

# Docker's own packages, as a small repository.
docker run --rm -v "$PWD/$OUT/packages:/out" "ubuntu:$UBUNTU" sh -ec "
	apt-get -q update >/dev/null
	apt-get -q install -y --download-only --no-install-recommends docker.io docker-compose-v2 openssl >/dev/null
	cp /var/cache/apt/archives/*.deb /out/
	apt-get -q install -y --no-install-recommends dpkg-dev >/dev/null
	cd /out && dpkg-scanpackages --multiversion . /dev/null >Packages 2>/dev/null
	chown -R $(id -u):$(id -g) /out"

# The Linux agent, as a package.
DEB=$(mktemp -d)
trap 'rm -rf "$DEB"' EXIT
chmod 755 "$DEB"
mkdir -p "$DEB/DEBIAN" "$DEB/usr/lib/labpulse-agent"
cp "$OUT/agents/linux/labpulse-agent" "$DEB/usr/lib/labpulse-agent/"
install -m 755 deploy/linux/postinst deploy/linux/prerm "$DEB/DEBIAN/"
cat >"$DEB/DEBIAN/control" <<EOF
Package: labpulse-agent
Version: $VERSION
Architecture: amd64
Maintainer: LabPulse
Recommends: smartmontools
Description: LabPulse agent, watches the hardware of this computer
EOF
dpkg-deb --root-owner-group --build "$DEB" "$OUT/agents/linux/labpulse-agent_${VERSION}_amd64.deb" >/dev/null

mkdir "$OUT/updates"
if [ -f "${LABPULSE_SIGNING_KEY:-$HOME/.labpulse/signing.key}" ]; then
	sh deploy/sign-agents.sh "$OUT/updates"
else
	echo "Attention : aucune clé de signature. Les agents ne se mettront pas à jour seuls (make signing-key)." >&2
fi

cp deploy/windows/installer-gpo.cmd "$OUT/agents/windows/"
cp deploy/compose.yaml deploy/server/* docs/INSTALL.md docs/GUIDE.md docs/ESSAI.md docs/DEMARCHES.md docs/PRIVACY.md docs/SECURITY.md docs/TEST-WINDOWS.md docs/affiche/affiche-information.pdf VERSION "$OUT/"
echo "$UBUNTU" >"$OUT/UBUNTU"
# shellcheck disable=SC2094 # the list leaves itself out
(cd "$OUT" && find . -type f ! -name SHA256SUMS -exec sha256sum {} + >SHA256SUMS)
echo "Prêt : $OUT ($(du -sh "$OUT" | cut -f1)). Copie ce dossier sur la clé USB."
