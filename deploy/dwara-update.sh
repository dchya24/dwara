#!/bin/sh
# Runs on the VPS: move dwara to the newest image of main, and go back if it does not turn healthy.
set -eu
cd /opt/dwara
image=ghcr.io/dchya24/dwara:main
bad=${STATE_DIRECTORY:-/var/lib/dwara-update}/bad

docker pull -q "$image" >/dev/null
new=$(docker image inspect -f '{{.Id}}' "$image")
cid=$(docker compose ps -aq dwara)
old=
[ -z "$cid" ] || old=$(docker inspect -f '{{.Image}}' "$cid")
[ "$new" != "$old" ] || exit 0
# An image that already failed is not tried again; the next push replaces it.
[ "$new" != "$(cat "$bad" 2>/dev/null)" ] || exit 0

[ -z "$old" ] || docker tag "$old" dwara:rollback
if docker compose up -d --no-build --wait --wait-timeout 90 dwara; then
  echo "deployed $new"
  docker image prune -f --filter label=org.opencontainers.image.source=https://github.com/dchya24/dwara
  exit 0
fi

echo "$new" > "$bad"
echo "new image $new is not healthy" >&2
if [ -n "$old" ]; then
  DWARA_IMAGE=dwara:rollback docker compose up -d --no-build --wait --wait-timeout 90 dwara
  echo "rolled back to $old" >&2
fi
exit 1
