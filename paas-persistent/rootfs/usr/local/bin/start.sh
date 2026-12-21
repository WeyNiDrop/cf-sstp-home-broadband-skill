#!/bin/sh
set -eu

: "${CLIENT_UUID:?Missing CLIENT_UUID}"
: "${FEED_TOKEN:?Missing FEED_TOKEN}"
# Public hostname the subscription links point at.
# Altare: set PUBLIC_HOSTNAME to your <app>.go.altare.global address.
# Render: RENDER_EXTERNAL_HOSTNAME is injected automatically and still works.
PUBLIC_HOSTNAME="${PUBLIC_HOSTNAME:-${RENDER_EXTERNAL_HOSTNAME:-}}"
: "${PUBLIC_HOSTNAME:?Missing PUBLIC_HOSTNAME}"
PORT="${PORT:-8080}"

printf '%s\n' "$CLIENT_UUID" | grep -Eq '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' || { echo "Invalid CLIENT_UUID" >&2; exit 1; }
printf '%s\n' "$FEED_TOKEN" | grep -Eq '^[A-Za-z0-9_-]{16,128}$' || { echo "Invalid FEED_TOKEN" >&2; exit 1; }
printf '%s\n' "$PUBLIC_HOSTNAME" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$' || { echo "Invalid PUBLIC_HOSTNAME" >&2; exit 1; }
printf '%s\n' "$PORT" | grep -Eq '^[0-9]+$' || { echo "Invalid PORT" >&2; exit 1; }

mkdir -p /tmp/lists /etc/app/feed /etc/app/seeds

# Seed generation depends on the public VPN Gate list and on a reachable
# US TCP gateway existing right now; retry a few times before giving up
# (the platform restart policy is the next line of defence).
attempt=1
while [ "$attempt" -le 5 ]; do
  if python3 /opt/scripts/build_seeds.py --countries US --out /etc/app/seeds && [ -s /etc/app/seeds/us.yaml ]; then
    break
  fi
  echo "Seed generation attempt $attempt failed; retrying in 10s" >&2
  attempt=$((attempt + 1))
  sleep 10
done
if [ -s /etc/app/seeds/us.yaml ]; then
  # Persist the last good seed so a later restart during an upstream
  # outage can still start (the refresher will replace the pool).
  mkdir -p /data 2>/dev/null && cp /etc/app/seeds/us.yaml /data/last-us.yaml 2>/dev/null || true
elif [ -s /data/last-us.yaml ]; then
  echo "Seed generation failed; reusing last good seed from /data" >&2
  cp /data/last-us.yaml /etc/app/seeds/us.yaml
else
  echo "No reachable US gateway" >&2
  exit 1
fi
cp /etc/app/seeds/us.yaml /tmp/lists/us.yaml

sed "s/<YOUR_UUID>/$CLIENT_UUID/g" /etc/app/core.yaml > /tmp/core.yaml
sed -e "s/<YOUR_FEED_TOKEN>/$FEED_TOKEN/g" -e "s/__PORT__/$PORT/g" /etc/app/edge.conf > /tmp/edge.conf
python3 /opt/scripts/make_feed.py --domain "$PUBLIC_HOSTNAME" --uuid "$CLIENT_UUID" --countries US --out /etc/app/feed/list.txt --clash-out /etc/app/feed/clash.yaml

/usr/local/bin/core -t -d /tmp -f /tmp/core.yaml
GOMEMLIMIT=280MiB /usr/local/bin/core -d /tmp -f /tmp/core.yaml &
FIRST_REFRESH_DELAY="${FIRST_REFRESH_DELAY:-0}" GOMEMLIMIT=48MiB /usr/local/bin/refresh &
exec env GOMEMLIMIT=64MiB /usr/local/bin/edge run --config /tmp/edge.conf --adapter caddyfile
