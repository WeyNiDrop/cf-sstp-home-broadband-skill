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
    # Airport-style profile: split routing (CN direct, foreign via node,
    # ad reject) with auto-updating rule sets, modelled on common
    # Clash subscription structure. Both VMess and VLESS nodes are
    # included; VMess first for widest client compatibility.
    flags = {"US": "\U0001F1FA\U0001F1F2", "JP": "\U0001F1EF\U0001F1F5",
             "KR": "\U0001F1F0\U0001F1F7", "SG": "\U0001F1F8\U0001F1EC",
             "HK": "\U0001F1ED\U0001F1F0", "TW": "\U0001F1F9\U0001F1FC",
             "CA": "\U0001F1E8\U0001F1E6", "DE": "\U0001F1E9\U0001F1EA",
             "GB": "\U0001F1EC\U0001F1E7", "FR": "\U0001F1EB\U0001F1F7",
             "AU": "\U0001F1E6\U0001F1FA", "NL": "\U0001F1F3\U0001F1F1"}
    cn_names = {"US": "\u7f8e\u56fd", "JP": "\u65e5\u672c", "KR": "\u97e9\u56fd",
                "SG": "\u65b0\u52a0\u5761", "HK": "\u9999\u6e2f", "TW": "\u53f0\u6e7e",
                "CA": "\u52a0\u62ff\u5927", "DE": "\u5fb7\u56fd", "GB": "\u82f1\u56fd",
                "FR": "\u6cd5\u56fd", "AU": "\u6fb3\u5927\u5229\u4e9a", "NL": "\u8377\u5170"}
    nodes = []
    proxy_lines = []
    for cc in countries:
        base = labels.get(cc, f"{flags.get(cc, '')} {cn_names.get(cc, cc)}-\u5bb6\u5bbd").strip()
        for proto, path in (("VMess", f"/ch/{cc.lower()}-vmess"), ("VLESS", f"/ch/{cc.lower()}")):
            name = f"{base} ({proto})"
            nodes.append(name)
            proxy_lines += [
                f"  - name: {name}",
                f"    type: {proto.lower()}",
                f"    server: {a.domain}",
                "    port: 443",
                f"    uuid: {a.uuid}",
                "    udp: true",
                "    tls: true",
                "    skip-cert-verify: false",
                f"    servername: {a.domain}",
            ]
            if proto == "VMess":
                proxy_lines += ["    alterId: 0", "    cipher: auto"]
            else:
                proxy_lines += ["    client-fingerprint: chrome"]
            proxy_lines += [
                "    network: ws",
                "    ws-opts:",
                f"      path: {path}",
                "      headers:",
                f"        Host: {a.domain}",
            ]
    node_list = "\n".join(f"      - {n}" for n in nodes)
    template = """port: 7890
socks-port: 7891
allow-lan: false
mode: Rule
log-level: info
external-controller: 127.0.0.1:9090
unified-delay: true
dns:
  enable: true
  ipv6: false
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  fake-ip-filter:
    - '*.lan'
    - localhost.ptlogin2.qq.com
    - '+.srv.nintendo.net'
    - '+.stun.playstation.net'
    - 'xbox.*.microsoft.com'
    - '+.xboxlive.com'
    - '*.msftncsi.com'
    - '*.msftconnecttest.com'
  default-nameserver:
    - 119.29.29.29
    - 223.5.5.5
    - 114.114.114.114
  proxy-server-nameserver:
    - 119.29.29.29
    - 223.5.5.5
  nameserver:
    - 119.29.29.29
    - 223.5.5.5
    - tls://223.5.5.5
    - tls://223.6.6.6
    - tls://dot.pub
  fallback:
    - tls://8.8.8.8
    - tls://1.1.1.1
  fallback-filter:
    geoip: false
    ipcidr:
      - 240.0.0.0/4
sniffer:
  enable: true
  override-destination: true
  sniff:
    TLS:
      ports: [443, 8443]
    HTTP:
      ports: [80, 8080-8880]
proxies:
__PROXIES__
proxy-groups:
  - name: \U0001F530 \u9009\u62e9\u8282\u70b9
    type: select
    proxies:
      - \u267b\ufe0f \u81ea\u52a8\u9009\u62e9
__NODES__
      - DIRECT
  - name: \u267b\ufe0f \u81ea\u52a8\u9009\u62e9
    type: url-test
    url: http://www.gstatic.com/generate_204
    interval: 300
    tolerance: 50
    proxies:
__NODES__
  - name: \U0001F1E8\U0001F1F3 \u56fd\u5185\u7f51\u7ad9
    type: select
    proxies:
      - DIRECT
      - \U0001F530 \u9009\u62e9\u8282\u70b9
  - name: \U0001F6D1 \u62e6\u622a\u5e7f\u544a
    type: select
    proxies:
      - REJECT
      - DIRECT
      - \U0001F530 \u9009\u62e9\u8282\u70b9
  - name: \U0001F41F \u6f0f\u7f51\u4e4b\u9c7c
    type: select
    proxies:
      - \U0001F530 \u9009\u62e9\u8282\u70b9
      - DIRECT
rule-providers:
  reject:
    type: http
    behavior: domain
    format: yaml
    path: ./ruleset/reject.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/reject.txt
    interval: 86400
  private:
    type: http
    behavior: domain
    format: yaml
    path: ./ruleset/private.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/private.txt
    interval: 86400
  proxy:
    type: http
    behavior: domain
    format: yaml
    path: ./ruleset/proxy.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/proxy.txt
    interval: 86400
  direct:
    type: http
    behavior: domain
    format: yaml
    path: ./ruleset/direct.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/direct.txt
    interval: 86400
  cncidr:
    type: http
    behavior: ipcidr
    format: yaml
    path: ./ruleset/cncidr.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/cncidr.txt
    interval: 86400
  lancidr:
    type: http
    behavior: ipcidr
    format: yaml
    path: ./ruleset/lancidr.yaml
    url: https://cdn.jsdelivr.net/gh/Loyalsoldier/clash-rules@release/lancidr.txt
    interval: 86400
rules:
  - RULE-SET,reject,\U0001F6D1 \u62e6\u622a\u5e7f\u544a
  - RULE-SET,private,DIRECT
  - RULE-SET,lancidr,DIRECT,no-resolve
  - RULE-SET,direct,\U0001F1E8\U0001F1F3 \u56fd\u5185\u7f51\u7ad9
  - RULE-SET,proxy,\U0001F530 \u9009\u62e9\u8282\u70b9
  - RULE-SET,cncidr,\U0001F1E8\U0001F1F3 \u56fd\u5185\u7f51\u7ad9,no-resolve
  - MATCH,\U0001F41F \u6f0f\u7f51\u4e4b\u9c7c
"""
    out = template.replace("__PROXIES__", "\n".join(proxy_lines)).replace("__NODES__", node_list)
    open(a.clash_out, "w").write(out)
print(f"{len(links)} link(s) written")
