#!/bin/sh
# `make kit`: prepares the USB stick from beginning to end, on the developer's
# computer. Asks before creating the signing key and before changing Git.
set -eu
cd "$(dirname "$0")/.."
PUBLIC=internal/agent/update/public.key
KEY=${LABPULSE_SIGNING_KEY:-$HOME/.labpulse/signing.key}
fail() { echo "Erreur : $*" >&2; exit 1; }
yes() {
	printf '%s (o/n) : ' "$1"
	read -r ANSWER
	case $ANSWER in [oO]*) return 0 ;; *) return 1 ;; esac
}

echo "=== Étape 1 sur 3 : Docker ==="
docker info >/dev/null 2>&1 || fail "Docker ne répond pas. Lance Docker Desktop, attends une minute, puis recommence."
echo "Docker fonctionne."

echo
echo "=== Étape 2 sur 3 : la clé de signature ==="
if [ -s "$PUBLIC" ]; then
	[ -f "$KEY" ] || fail "ce projet a déjà une clé, mais $KEY est absent. Remets ta copie de sauvegarde à cet endroit."
	echo "La clé existe déjà."
elif yes "Aucune clé de signature. La créer ? À faire une seule fois"; then
	make --no-print-directory signing-key
	echo
	echo "COPIE MAINTENANT ce fichier sur une clé USB rangée en lieu sûr : $KEY"
	echo "Ce ne doit pas être la clé USB d'installation."
	if yes "Enregistrer la partie publique dans Git"; then
		git add "$PUBLIC"
		git commit --quiet -m "Add the public signing key" -- "$PUBLIC"
		echo "Enregistrée. Envoie-la plus tard avec : git push"
	fi
else
	echo "On continue sans clé : les agents ne se mettront pas à jour seuls."
fi

echo
echo "=== Étape 3 sur 3 : le dossier d'installation ==="
printf "Version d'Ubuntu du serveur, 24.04 ou 26.04 [26.04] : "
read -r UBUNTU
UBUNTU=${UBUNTU:-26.04}
case $UBUNTU in 24.04 | 26.04) ;; *) fail "version inconnue : $UBUNTU" ;; esac
echo "Compte plusieurs minutes…"
UBUNTU=$UBUNTU sh deploy/package.sh
echo
echo "Ensuite, sur le serveur, dans le dossier copié : sudo sh installer.sh"
