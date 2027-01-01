#!/bin/sh
# Starts the installation assistant on Ubuntu:
#   sudo sh installer.sh
# USB sticks often forbid running a program: it is first copied on this computer.
set -eu
KIT=$(cd "$(dirname "$0")" && pwd)
[ "$(id -u)" = 0 ] || { echo "Lance cette commande avec sudo : sudo sh installer.sh" >&2; exit 1; }
install -m 755 "$KIT/installer-labpulse" /usr/local/sbin/labpulse-installer
install -m 755 "$KIT/agents/linux/labpulse-agent" /usr/local/sbin/labpulse-agent-setup
exec /usr/local/sbin/labpulse-installer "$KIT"
