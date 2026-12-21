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
COUNTRIES="${COUNTRIES:-JP,KR,HK,TW,SG,US,CA,DE}"
printf '%s\n' "$COUNTRIES" | grep -Eq '^[A-Za-z]{2}(,[A-Za-z]{2})*$' || { echo "Invalid COUNTRIES" >&2; exit 1; }

# Seed generation depends on public VPN Gate lists and reachable TCP
# gateways; retry a few times. A country with no seed is dropped from
# this run (or restored from the last good seed in /data) instead of
# taking the whole service down.
attempt=1
while [ "$attempt" -le 3 ]; do
  python3 /opt/scripts/build_seeds.py --countries "$COUNTRIES" --max-per-country 4 --out /etc/app/seeds || true
  if ls /etc/app/seeds/*.yaml >/dev/null 2>&1; then
    break
  fi
  echo "Seed generation attempt $attempt produced nothing; retrying in 10s" >&2
  attempt=$((attempt + 1))
  sleep 10
done
mkdir -p /data 2>/dev/null || true
OLD_IFS="$IFS"; IFS=','
for cc in $COUNTRIES; do
  lc=$(printf '%s' "$cc" | tr 'A-Z' 'a-z')
  if [ -s "/etc/app/seeds/$lc.yaml" ]; then
    cp "/etc/app/seeds/$lc.yaml" "/data/last-$lc.yaml" 2>/dev/null || true
  elif [ -s "/data/last-$lc.yaml" ]; then
    echo "Seed for $cc failed; reusing last good seed from /data" >&2
    cp "/data/last-$lc.yaml" "/etc/app/seeds/$lc.yaml"
  fi
  if [ -s "/etc/app/seeds/$lc.yaml" ]; then
    cp "/etc/app/seeds/$lc.yaml" "/tmp/lists/$lc.yaml"
  fi
done
IFS="$OLD_IFS"

AVAILABLE=$(python3 /opt/scripts/gen_runtime.py --countries "$COUNTRIES" \
  --seed-dir /etc/app/seeds --uuid "$CLIENT_UUID" --feed-token "$FEED_TOKEN" \
  --port "$PORT" --core-out /tmp/core.yaml --edge-out /tmp/edge.conf)
echo "Serving countries: $AVAILABLE"
python3 /opt/scripts/make_feed.py --domain "$PUBLIC_HOSTNAME" --uuid "$CLIENT_UUID" \
  --countries "$AVAILABLE" --out /etc/app/feed/list.txt --clash-out /etc/app/feed/clash.yaml

/usr/local/bin/core -t -d /tmp -f /tmp/core.yaml
GOMEMLIMIT=280MiB /usr/local/bin/core -d /tmp -f /tmp/core.yaml &
FIRST_REFRESH_DELAY="${FIRST_REFRESH_DELAY:-0}" GOMEMLIMIT=48MiB /usr/local/bin/refresh &
exec env GOMEMLIMIT=64MiB /usr/local/bin/edge run --config /tmp/edge.conf --adapter caddyfile
