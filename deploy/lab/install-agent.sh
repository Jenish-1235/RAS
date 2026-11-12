#!/bin/bash
# Puts the RAS agent on a lab host, or replaces it with the build RAS now
# offers, and restarts it. It runs on the host, as root:
#
#   on a host:  bash install-agent.sh
#
# The host makes its own token in /etc/ras/agent-token first; only its
# SHA-256 goes in RAS's settings.
set -euo pipefail
RAS=https://13-207-221-15.sslip.io
curl -fsSL --retry 3 -o /usr/local/bin/ras.new "$RAS/cli/ras-linux-arm64"
want=$(curl -fsSL "$RAS/cli/SHA256SUMS" | awk '$2=="ras-linux-arm64"{print $1}')
[ "$(sha256sum < /usr/local/bin/ras.new | cut -d' ' -f1)" = "$want" ] || { echo "the download does not match its checksum"; exit 1; }
chmod 755 /usr/local/bin/ras.new && mv /usr/local/bin/ras.new /usr/local/bin/ras
(umask 077; printf 'RAS_URL=%s\nRAS_AGENT_TOKEN=%s\n' "$RAS" "$(cat /etc/ras/agent-token)" > /etc/ras/agent.env)
install -d -m 755 /var/lib/ras
cat > /etc/systemd/system/ras-agent.service <<'UNIT'
[Unit]
Description=RAS agent: keeps this host running what RAS orders
After=network-online.target docker.service
Wants=network-online.target

[Service]
EnvironmentFile=/etc/ras/agent.env
ExecStart=/usr/local/bin/ras agent -dir /var/lib/ras -runner systemd
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable ras-agent >/dev/null 2>&1
# A running agent keeps the program it started with, so it is restarted.
systemctl restart ras-agent
sleep 3
systemctl is-active ras-agent
journalctl -u ras-agent -n 4 --no-pager -o cat | sed 's/token=[^ ]*/token=…/g'
