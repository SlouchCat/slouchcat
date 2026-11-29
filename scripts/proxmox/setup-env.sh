#!/usr/bin/env bash
# Prepares a container for an environment of concept 29 (test or dev, docs/dev/UMGEBUNGEN.md):
# Docker with the Compose and Buildx plugins, curl, ca-certificates and the folder
# /opt/slouchcat/deploy, nothing else. The stack itself comes with scripts/env/refresh.sh. Runs
# inside the container as root (pushed and started by create-container.sh, or by hand). Idempotent.
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends ca-certificates curl

echo "== Docker (official repository)"
if ! command -v docker >/dev/null 2>&1; then
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  # shellcheck source=/dev/null
  codename="$(. /etc/os-release && echo "$VERSION_CODENAME")"
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian $codename stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update
fi
# Also on a container that has Docker already: the Compose and Buildx plugins (without Buildx
# `docker build` of a branch image on dev stops with `failed to parse platform : ""`).
apt-get install -y --no-install-recommends docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin
systemctl enable --now docker

install -d -m 0755 /opt/slouchcat/deploy
echo
echo "setup done: $(docker version --format 'Docker {{.Server.Version}}'), $(docker compose version --short | sed 's/^/compose /'), /opt/slouchcat/deploy"
