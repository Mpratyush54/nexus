#!/bin/sh
# deploy/ip-limits.sh — per-IP connection limits for the box's public web
# ports (80, 443 tcp + udp). Run as root; idempotent. Applied by
# lightsail-remote.sh on every deploy and by /etc/cron.d/nexus-ip-limits at
# boot.
#
# Since Nexus left the Cloudflare proxy (docs/reliability.md) nothing in front
# of the box absorbs floods. These limits stop one address from hogging it
# while staying far above what a browser, an agent or a whole carrier-NAT
# (Jio/Airtel share addresses between many users) normally needs.
# Cloudflare's own ranges are exempt: other proxied traffic arrives from them.
#
# Docker-published ports bypass INPUT, so the hook is the DOCKER-USER chain.
set -eu

CHAIN=NEXUS-LIMIT
CF_RANGES="173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22"
EXT_IF="$(ip route get 1.1.1.1 | awk '{for (i = 1; i <= NF; i++) if ($i == "dev") { print $(i + 1); exit }}')"
[ -n "$EXT_IF" ] || { echo "ip-limits: no external interface" >&2; exit 1; }

iptables -N DOCKER-USER 2>/dev/null || true
iptables -N "$CHAIN" 2>/dev/null || iptables -F "$CHAIN"
for net in $CF_RANGES; do
  iptables -A "$CHAIN" -s "$net" -j RETURN
done
# More than 200 open TCP connections from one address: refuse new ones.
iptables -A "$CHAIN" -p tcp -m connlimit --connlimit-above 200 --connlimit-mask 32 \
  -j REJECT --reject-with tcp-reset
# More than 50 new connections a second (bursts of 300 allowed) from one
# address: drop the excess.
iptables -A "$CHAIN" -m hashlimit --hashlimit-mode srcip --hashlimit-name nexus_conn \
  --hashlimit-above 50/sec --hashlimit-burst 300 --hashlimit-htable-expire 60000 -j DROP
iptables -A "$CHAIN" -j RETURN

for proto in tcp udp; do
  if ! iptables -C DOCKER-USER -i "$EXT_IF" -p "$proto" -m multiport --dports 80,443 \
      -m conntrack --ctstate NEW -j "$CHAIN" 2>/dev/null; then
    iptables -I DOCKER-USER 1 -i "$EXT_IF" -p "$proto" -m multiport --dports 80,443 \
      -m conntrack --ctstate NEW -j "$CHAIN"
  fi
done
echo "ip-limits: applied on $EXT_IF"
