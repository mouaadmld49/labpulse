#!/bin/sh
# Installs or updates LabPulse on an Ubuntu server, without Internet.
#   sudo sh install.sh [address]
# The address is an IP or a domain name. It is printed on the QR codes: it must
# never change afterwards.
set -eu
cd "$(dirname "$0")"
fail() { echo "Erreur : $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || fail "lance cette commande avec sudo"
DEST=/opt/labpulse
umask 022

echo "1/5 Contrôle de la clé USB…"
sha256sum --check --quiet SHA256SUMS || fail "la clé USB est abîmée : refais-la"
VERSION=$(cat VERSION)

# A web server already here, such as Apache, would block ours.
if [ ! -e "$DEST/.env" ] && command -v ss >/dev/null; then
	BUSY=$(ss -Hltnp '( sport = :443 or sport = :80 )')
	if [ -n "$BUSY" ]; then
		echo "$BUSY" >&2
		fail "un autre programme utilise déjà le port 80 ou 443 (son nom est entre guillemets). Arrête-le ou supprime-le : ce serveur doit servir seulement à LabPulse"
	fi
fi

echo "2/5 Docker…"
if ! docker compose version >/dev/null 2>&1; then
	# In a subshell: this file also defines VERSION.
	# shellcheck source=/dev/null
	SYSTEM=$(. /etc/os-release && echo "$ID $VERSION_ID")
	[ "$SYSTEM" = "ubuntu $(cat UBUNTU)" ] || fail "cette clé est faite pour Ubuntu $(cat UBUNTU), pas pour $SYSTEM"
	# The packages of the kit, and nothing else.
	REPO=$(mktemp -d)
	cp -R packages "$REPO/"
	chmod -R a+rX "$REPO"
	echo "deb [trusted=yes] file:$REPO/packages ./" >"$REPO/kit.list"
	apt_kit() { apt-get -q -o Dir::Etc::sourcelist="$REPO/kit.list" -o Dir::Etc::sourceparts=- -o Dir::State::lists="$REPO/lists" -o APT::Sandbox::User=root "$@"; }
	mkdir -p "$REPO/lists/partial"
	apt_kit update >/dev/null
	DEBIAN_FRONTEND=noninteractive apt_kit install -y --no-install-recommends docker.io docker-compose-v2 openssl >"$REPO/log" 2>&1 || { tail -20 "$REPO/log"; fail "Docker n'a pas pu être installé"; }
	rm -r "$REPO"
fi
systemctl enable --now docker >/dev/null 2>&1

echo "3/5 Programmes…"
gzip -dc images.tar.gz | docker load --quiet >/dev/null

echo "4/5 Réglages…"
# The secrets are here. Said explicitly: some systems open /opt to everybody.
mkdir -p "$DEST"
chmod 700 "$DEST"
mkdir -p "$DEST/status" "$DEST/updates" "$DEST/agents"
mkdir -p "$DEST/certs" /var/backups/labpulse
chmod 700 "$DEST/certs" /var/backups/labpulse
if [ -e "$DEST/.env" ]; then
	# An update: a copy of the data first, with the version that works.
	"$DEST/labpulse" backup || echo "Attention : la sauvegarde avant la mise à jour n'est pas complète."
	sed -i "s/^LABPULSE_VERSION=.*/LABPULSE_VERSION=$VERSION/" "$DEST/.env"
else
	HOST=${1:-$(hostname -I | cut -d' ' -f1)}
	case $HOST in "" | *[!A-Za-z0-9.-]*) fail "adresse incorrecte : « $HOST »" ;; esac
	(
		umask 077
		random() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }
		cat >"$DEST/.env" <<EOF
POSTGRES_PASSWORD=$(random 24)
LABPULSE_SECRET_KEY=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
LABPULSE_HOST=$HOST
LABPULSE_HTTPS_PORT=443
LABPULSE_HTTP_PORT=80
LABPULSE_QR_URL=http://$HOST
LABPULSE_VERSION=$VERSION
EOF
		random 12 | sed 's/..../&-/g; s/-$//' >"$DEST/recovery-code"
	)
fi
chmod 600 "$DEST/.env" "$DEST/recovery-code"
cp compose.yaml server.yaml "$DEST/"
cp -R agents/. "$DEST/agents/"
cp -R updates/. "$DEST/updates/"
install -m 755 labpulse "$DEST/labpulse"
ln -sf "$DEST/labpulse" /usr/local/bin/labpulse
cp labpulse-backup.service labpulse-backup.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now labpulse-backup.timer >/dev/null 2>&1

echo "5/5 Démarrage…"
labpulse start

cat <<EOF

LabPulse $VERSION est prêt : https://$(sed -n 's/^LABPULSE_HOST=//p' "$DEST/.env")

Code de récupération, à écrire sur papier et à garder loin du serveur :

    $(cat "$DEST/recovery-code")

Sans ce code, une sauvegarde ne peut pas être relue sur une autre machine.
EOF
