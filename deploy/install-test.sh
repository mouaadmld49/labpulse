#!/bin/sh
# Installs the kit on a machine that has no Docker and no Internet, loses
# everything, and restores a backup. It REMOVES Docker: only for a throw-away
# machine, as in the CI.
set -eu
[ "${LABPULSE_THROWAWAY_MACHINE:-}" = yes ] || { echo "Only for a throw-away machine." >&2; exit 1; }
KIT=$1
# A USB stick or a zip file forgets which files are programs.
find "$KIT" -type f -exec chmod 644 {} +
NEXT=$2 # signed agents of the next version
set -x # a check that fails says nothing by itself
step() { echo; echo "== $*"; }

step "A blank machine"
systemctl stop docker.socket docker containerd 2>/dev/null || true
apt-get purge -y -q 'docker*' 'containerd*' 'moby*' >/dev/null 2>&1 || true
rm -rf /var/lib/docker /var/lib/containerd
if command -v docker; then echo "Docker is still there"; exit 1; fi

step "No Internet for root, nor for the containers"
for t in iptables ip6tables; do $t -I OUTPUT -m owner --uid-owner 0 ! -o lo -m conntrack --ctstate NEW -j REJECT; done
iptables -I OUTPUT -d 172.16.0.0/12 -j ACCEPT
if curl -sm 5 https://github.com >/dev/null; then echo "Internet still works"; exit 1; fi

ADDRESS=$(hostname -I | cut -d' ' -f1)
site() { curl -sSf --cacert /tmp/ca.crt "https://$ADDRESS/"; }
sql() { docker compose --env-file /opt/labpulse/.env -f /opt/labpulse/compose.yaml -f /opt/labpulse/server.yaml exec -T db psql -U labpulse -qAt -c "$1"; }
ca() { curl -sSfk "https://$ADDRESS/ca.crt" -o /tmp/ca.crt; }

step "Installation"
START=$(date +%s)
# The assistant, with the answers that a person would type. The recovery code is
# only known after the installation: a second process types its end.
mkfifo /tmp/answers
{
	printf '1\no\n%s\n' "$ADDRESS"
	until [ -s /opt/labpulse/recovery-code ]; do sleep 1; done
	cut -d- -f6 /opt/labpulse/recovery-code
	printf 'o\nsalma@ecole.ma\nSalma\nmot de passe long\nmot de passe long\n'
	printf 'plus tard\no\nS1\nSalle 1\no\n2\n'
} >/tmp/answers &
sh "$KIT/installer.sh" </tmp/answers
grep -q '"key": "LP1\.' "$KIT/poste.json"
echo "installed in $(($(date +%s) - START)) s"
ca
site >/tmp/page && head -c 700 /tmp/page && grep -q "<title>LabPulse" /tmp/page
secret() {
	[ "$(stat -c %a /opt/labpulse)" = 700 ]
	[ "$(stat -c %a /opt/labpulse/.env)" = 600 ]
	[ "$(stat -c %a /opt/labpulse/recovery-code)" = 600 ]
}
secret

step "Data, then a backup without its disk: refused, and said"
[ "$(sql 'SELECT email FROM users')" = salma@ecole.ma ]
[ "$(sql 'SELECT name FROM rooms')" = "Salle 1" ]
if labpulse backup; then echo "must fail"; exit 1; fi
grep -q '"ok":false' /opt/labpulse/status/backup.json

step "Backup on another disk"
truncate -s 300M /tmp/disk.img
mkfs.ext4 -q /tmp/disk.img
LOOP=$(losetup --find --show /tmp/disk.img)
labpulse backup-disk "$LOOP"
grep -q '"ok":true' /opt/labpulse/status/backup.json
BACKUP=$(ls /mnt/labpulse-sauvegarde/*.backup)
if grep -aq "$(sed -n 's/^LABPULSE_SECRET_KEY=//p' /opt/labpulse/.env)" "$BACKUP"; then echo "secret readable in the backup"; exit 1; fi
SECRET=$(grep LABPULSE_SECRET_KEY /opt/labpulse/.env)
CODE=$(cat /opt/labpulse/recovery-code)
cp /tmp/ca.crt /tmp/ca-before.crt
systemctl start labpulse-backup.service
systemctl is-active labpulse-backup.timer

step "A computer, with the assistant and the settings of the stick"
printf '2\n\n' | sh "$KIT/installer.sh"
sleep 15
[ "$(sql 'SELECT code FROM devices')" = S1-PC01 ]
grep -q '"next": 2' "$KIT/poste.json"
printf '2\n3\no\n' | sh "$KIT/installer.sh"
if systemctl is-active labpulse-agent; then echo "the agent is still there"; exit 1; fi

step "The server burns: a new one, with other secrets"
cp "$BACKUP" /tmp/saved.backup
cd /opt/labpulse
docker compose --env-file .env -f compose.yaml -f server.yaml down --volumes
cd /
rm -rf /opt/labpulse /var/backups/labpulse
sh "$KIT/install.sh" >/dev/null
[ "$(sql 'SELECT count(*) FROM rooms')" = 0 ]

step "A wrong code changes nothing"
if printf 'bad\nRESTAURER\n' | labpulse restore /tmp/saved.backup; then echo "must fail"; exit 1; fi
[ "$(sql 'SELECT count(*) FROM rooms')" = 0 ]

step "Restoration"
printf '%s\nRESTAURER\n' "$CODE" | labpulse restore /tmp/saved.backup
[ "$(sql 'SELECT name FROM rooms')" = "Salle 1" ]
[ "$(grep LABPULSE_SECRET_KEY /opt/labpulse/.env)" = "$SECRET" ]
ca
secret
cmp /tmp/ca.crt /tmp/ca-before.crt # the agents still trust this server
site >/tmp/page && head -c 700 /tmp/page && grep -q "<title>LabPulse" /tmp/page

step "Update with the same kit keeps the data"
sh "$KIT/install.sh" >/dev/null
[ "$(sql 'SELECT name FROM rooms')" = "Salle 1" ]

step "Linux agent package"
dpkg -i "$KIT"/agents/linux/*.deb
KEY=$(docker compose --env-file /opt/labpulse/.env -f /opt/labpulse/compose.yaml -f /opt/labpulse/server.yaml exec -T server /server enroll-token -uses 1 -quiet)
/usr/lib/labpulse-agent/labpulse-agent install -quiet -server "https://$ADDRESS" -key "$KEY"
cat /var/lib/labpulse-agent/install.log
sleep 15 # one heartbeat
systemctl is-active labpulse-agent
[ "$(sql 'SELECT agent_version FROM device_presence')" = "$(cat "$KIT/VERSION")" ]
/usr/lib/labpulse-agent/labpulse-agent install -quiet # again: nothing to do

step "The agent updates itself, and keeps its version"
cp -R "$NEXT/." /opt/labpulse/updates/
WANTED=$(cat "$NEXT/VERSION")
for _ in $(seq 60); do # up to 1 minute for the server, 2 for the agent
	[ "$(sql 'SELECT agent_version FROM device_presence' </dev/null)" = "$WANTED" ] && break
	sleep 5
done
journalctl -u labpulse-agent --no-pager | tail -20
[ "$(sql 'SELECT agent_version FROM device_presence' </dev/null)" = "$WANTED" ]
[ "$(/usr/local/bin/labpulse-agent version)" = "$WANTED" ]
if ls /usr/local/bin/labpulse-agent.old; then echo "not confirmed"; exit 1; fi
/usr/lib/labpulse-agent/labpulse-agent install -quiet # an older package changes nothing
[ "$(/usr/local/bin/labpulse-agent version)" = "$WANTED" ]
dpkg -r labpulse-agent
if systemctl is-active labpulse-agent; then echo "the agent is still there"; exit 1; fi

step "Certificate of a domain"
if labpulse certificate /tmp/ca.crt /tmp/ca.crt; then echo "must fail"; exit 1; fi
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 90 -subj /CN=school -addext "subjectAltName=DNS:labpulse.ecole.test" -keyout /tmp/site.key -out /tmp/site.crt 2>/dev/null
sed -i 's/^LABPULSE_HOST=.*/LABPULSE_HOST=labpulse.ecole.test/' /opt/labpulse/.env
echo CONTINUER | labpulse certificate /tmp/site.crt /tmp/site.key
curl -sSf --cacert /tmp/site.crt --resolve labpulse.ecole.test:443:127.0.0.1 https://labpulse.ecole.test/ | grep -q LabPulse
labpulse trial | grep -q "Silences"
labpulse certificate /tmp/site.crt /tmp/site.key # the renewal asks nothing
labpulse status
echo; echo "ALL GOOD"
