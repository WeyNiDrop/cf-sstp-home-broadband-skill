#!/bin/sh
set -eu
: "${CLIENT_UUID:?Missing CLIENT_UUID}"
: "${FEED_TOKEN:?Missing FEED_TOKEN}"
: "${RENDER_EXTERNAL_HOSTNAME:?Missing RENDER_EXTERNAL_HOSTNAME}"
printf '%s\n' "$CLIENT_UUID" | grep -Eq '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' || { echo "Invalid CLIENT_UUID" >&2; exit 1; }
printf '%s\n' "$FEED_TOKEN" | grep -Eq '^[A-Za-z0-9_-]{16,128}$' || { echo "Invalid FEED_TOKEN" >&2; exit 1; }
mkdir -p /tmp/lists /etc/app/feed /etc/app/seeds
python3 /opt/scripts/build_seeds.py --countries US --out /etc/app/seeds
test -s /etc/app/seeds/us.yaml || { echo "No reachable US gateway" >&2; exit 1; }
cp /etc/app/seeds/us.yaml /tmp/lists/us.yaml
sed "s/<YOUR_UUID>/$CLIENT_UUID/g" /etc/app/core.yaml > /tmp/core.yaml
sed "s/<YOUR_FEED_TOKEN>/$FEED_TOKEN/g" /etc/app/edge.conf > /tmp/edge.conf
python3 /opt/scripts/make_feed.py --domain "$RENDER_EXTERNAL_HOSTNAME" --uuid "$CLIENT_UUID" --countries US --out /etc/app/feed/list.txt
/usr/local/bin/core -t -d /tmp -f /tmp/core.yaml
GOMEMLIMIT=280MiB /usr/local/bin/core -d /tmp -f /tmp/core.yaml &
FIRST_REFRESH_DELAY=0 GOMEMLIMIT=48MiB /usr/local/bin/refresh &
exec env GOMEMLIMIT=64MiB /usr/local/bin/edge run --config /tmp/edge.conf --adapter caddyfile
