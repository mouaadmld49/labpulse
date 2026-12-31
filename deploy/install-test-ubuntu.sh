#!/bin/sh
# Installs a kit in a blank Ubuntu without any network, inside a container that
# starts like a real machine. Used for the versions that the CI has no machine for.
#   sh deploy/install-test-ubuntu.sh KIT 26.04
set -eu
KIT=$(readlink -f "$1")
NAME=labpulse-blank-ubuntu
docker build -t "$NAME" - <<EOF
FROM ubuntu:$2
RUN apt-get update -q && apt-get install -y -q systemd systemd-sysv curl kmod >/dev/null
CMD ["/sbin/init"]
EOF
docker run --detach --name "$NAME" --privileged --cgroupns private --network none \
	--volume /var/lib/docker --volume /var/lib/containerd --volume "$KIT:/kit:ro" "$NAME"
in_machine() { docker exec "$NAME" "$@"; }
for _ in $(seq 30); do
	case $(in_machine systemctl is-system-running 2>/dev/null) in running | degraded) break ;; esac
	sleep 1
done
if in_machine sh -c 'command -v docker'; then echo "not blank"; exit 1; fi
in_machine sh /kit/install.sh localhost
in_machine labpulse room S1 "Salle 1"
in_machine labpulse status
in_machine sh -ec 'curl -sSfk https://localhost/ca.crt -o /tmp/ca.crt && curl -sSf --cacert /tmp/ca.crt https://localhost/ | grep -q "<title>LabPulse"'
echo "ALL GOOD on Ubuntu $2"
