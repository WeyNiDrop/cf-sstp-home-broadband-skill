#!/usr/bin/env python3
"""Build the subscription files served by the edge.

Usage:
  python3 scripts/make_feed.py --domain <YOUR_DOMAIN> --uuid <YOUR_UUID> \
      --countries JP,KR,US --out rootfs/etc/app/feed/list.txt \
      [--plain links.txt] [--clash-out rootfs/etc/app/feed/clash.yaml]

--out writes a Base64-encoded list of vless:// links (one per country path
/ch/<cc>) for Shadowrocket / v2rayN style subscriptions.
--clash-out writes a Clash/Mihomo YAML profile with the same nodes, for
Clash Verge / Clash Meta subscription import (they do not parse Base64
vless lists).
Node remarks are labelled by country so the user can pick freely.
"""
import argparse, base64, urllib.parse

ap = argparse.ArgumentParser()
ap.add_argument("--domain", required=True)
ap.add_argument("--uuid", required=True)
ap.add_argument("--countries", required=True)
ap.add_argument("--labels", default="", help="optional CC=Remark pairs, e.g. JP=JP-SoftBank-Home,KR=KR-SKB-Home")
ap.add_argument("--out", required=True)
ap.add_argument("--plain", default="")
ap.add_argument("--clash-out", default="")
a = ap.parse_args()
labels = dict(p.split("=", 1) for p in a.labels.split(",") if "=" in p)
countries = [c.strip().upper() for c in a.countries.split(",") if c.strip()]
links = []
for cc in countries:
    q = urllib.parse.urlencode(dict(encryption="none", security="tls", sni=a.domain, fp="chrome",
                                    type="ws", host=a.domain, path=f"/ch/{cc.lower()}"))
    tag = labels.get(cc, f"{cc}-Home")
    links.append(f"vless://{a.uuid}@{a.domain}:443?{q}#{urllib.parse.quote(tag)}")
plain = "\n".join(links) + "\n"
open(a.out, "w").write(base64.b64encode(plain.encode()).decode())
if a.plain:
    open(a.plain, "w").write(plain)
if a.clash_out:
    names = [labels.get(cc, f"{cc}-Home") for cc in countries]
    lines = [
        "mixed-port: 7890",
        "allow-lan: false",
        "mode: rule",
        "log-level: info",
        "ipv6: false",
        "dns:",
        "  enable: true",
        "  ipv6: false",
        "  nameserver: [223.5.5.5, 119.29.29.29]",
        "proxies:",
    ]
    for cc, name in zip(countries, names):
        lines += [
            f"  - name: {name}",
            "    type: vmess",
            f"    server: {a.domain}",
            "    port: 443",
            f"    uuid: {a.uuid}",
            "    tls: true",
            f"    servername: {a.domain}",
            "    alterId: 0",
            "    cipher: auto",
            "    network: ws",
            "    ws-opts:",
            f"      path: /ch/{cc.lower()}-vmess",
            "      headers:",
            f"        Host: {a.domain}",
        ]
    lines += [
        "proxy-groups:",
        "  - name: PROXY",
        "    type: select",
        "    proxies:",
    ]
    lines += [f"      - {name}" for name in names]
    lines += [
        "rules:",
        "  - MATCH,PROXY",
        "",
    ]
    open(a.clash_out, "w").write("\n".join(lines))
print(f"{len(links)} link(s) written")
