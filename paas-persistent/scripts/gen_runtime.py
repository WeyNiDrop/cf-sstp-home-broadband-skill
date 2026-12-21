#!/usr/bin/env python3
"""Generate Mihomo core config + Caddy edge config for the countries
that actually have a seed file. Prints the available country list
(comma-separated) on stdout for make_feed.py.

Usage:
  gen_runtime.py --countries JP,KR,US --seed-dir /etc/app/seeds \
      --uuid <UUID> --feed-token <TOKEN> --port 8080 \
      --core-out /tmp/core.yaml --edge-out /tmp/edge.conf
"""
import argparse, os

ap = argparse.ArgumentParser()
ap.add_argument("--countries", required=True)
ap.add_argument("--seed-dir", default="/etc/app/seeds")
ap.add_argument("--uuid", required=True)
ap.add_argument("--feed-token", required=True)
ap.add_argument("--port", default="8080")
ap.add_argument("--core-out", default="/tmp/core.yaml")
ap.add_argument("--edge-out", default="/tmp/edge.conf")
a = ap.parse_args()

want = [c.strip().upper() for c in a.countries.split(",") if c.strip()]
avail = []
for cc in want:
    p = os.path.join(a.seed_dir, cc.lower() + ".yaml")
    if os.path.isfile(p) and os.path.getsize(p) > 0:
        avail.append(cc)
if not avail:
    raise SystemExit("no country has a usable seed file")

# Refresh/admin only manage countries that are actually served.
with open(os.path.join(a.seed_dir, "countries.txt"), "w") as f:
    f.write("\n".join(avail) + "\n")

listeners, providers, groups, rules = [], [], [], []
edge_handles = []
for i, cc in enumerate(avail):
    lc = cc.lower()
    vless_port = 18102 + i
    vmess_port = 18202 + i
    listeners.append(
        f'  - {{name: in-{lc}, type: vless, port: {vless_port}, listen: 127.0.0.1, '
        f'udp: true, allow-insecure: true, ws-path: "/ch/{lc}", '
        f'users: [{{username: u, uuid: "{a.uuid}"}}]}}')
    listeners.append(
        f'  - {{name: in-{lc}-vmess, type: vmess, port: {vmess_port}, listen: 127.0.0.1, '
        f'ws-path: "/ch/{lc}-vmess", '
        f'users: [{{username: u, uuid: "{a.uuid}", alterId: 0}}]}}')
    providers.append(
        f'  {lc}: {{type: file, path: /tmp/lists/{lc}.yaml, health-check: '
        f'{{enable: true, url: "http://www.gstatic.com/generate_204", interval: 20, timeout: 5000, lazy: false}}}}')
    groups.append(
        f'  - {{name: HOME-{cc}, type: url-test, use: [{lc}], '
        f'url: "http://www.gstatic.com/generate_204", interval: 60, tolerance: 100, lazy: false}}')
    rules.append(f'"IN-NAME,in-{lc},HOME-{cc}"')
    rules.append(f'"IN-NAME,in-{lc}-vmess,HOME-{cc}"')
    edge_handles.append(f"""    handle /ch/{lc}-vmess {{
        reverse_proxy 127.0.0.1:{vmess_port}
    }}
    handle /ch/{lc} {{
        reverse_proxy 127.0.0.1:{vless_port}
    }}""")

core = f"""mode: rule
log-level: warning
ipv6: false
external-controller: 127.0.0.1:19090
dns: {{enable: true, ipv6: false, nameserver: [1.1.1.1, 8.8.8.8]}}
listeners:
{chr(10).join(listeners)}
proxy-providers:
{chr(10).join(providers)}
proxy-groups:
{chr(10).join(groups)}
rules: [{", ".join(rules)}, "MATCH,REJECT"]
"""

edge = f"""{{
    auto_https off
    admin off
}}
:{a.port} {{
    handle /feed-{a.feed_token} {{
        root * /etc/app/feed
        rewrite * /list.txt
        header Content-Type "text/plain; charset=utf-8"
        file_server
    }}
    handle /clash-{a.feed_token} {{
        root * /etc/app/feed
        rewrite * /clash.yaml
        header Content-Type "text/yaml; charset=utf-8"
        file_server
    }}
    handle /admin* {{
        reverse_proxy 127.0.0.1:19091
    }}
{chr(10).join(edge_handles)}
    handle {{
        header Content-Type "text/html; charset=utf-8"
        respond "<!doctype html><html><head><meta charset=utf-8><title>Harbor</title></head><body><h1>Harbor</h1><p>Service is running.</p></body></html>" 200
    }}
}}
"""

open(a.core_out, "w").write(core)
open(a.edge_out, "w").write(edge)
print(",".join(avail))
