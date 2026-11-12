#!/bin/bash
# server-secret.sh NAME: put one secret into the environment of the test
# RAS server, such as RAS_CHAT_WEBHOOK, and restart RAS with it.
#
# You are asked for the value and it is not shown. It goes to the machine
# through Systems Manager and is kept there in /etc/ras/extra.env, which
# only root can read. Note that Systems Manager keeps the command it ran,
# value included, in this account's command history for 30 days.
set -euo pipefail
name=${1:?usage: server-secret.sh NAME, such as RAS_CHAT_WEBHOOK}
[[ "$name" =~ ^[A-Z][A-Z0-9_]*$ ]] || { echo "a name is capitals, digits and underscores"; exit 2; }
cd "$(dirname "$0")"
profile=${AWS_PROFILE:-jenu-sandbox} region=${AWS_REGION:-ap-south-1}
instance=$(terraform output -raw instance_id)
read -rs -p "Value of $name: " value; echo
[ -n "$value" ] || { echo "nothing was given"; exit 2; }
encoded=$(printf '%s' "$value" | base64 | tr -d '\n')
script="umask 077; touch /etc/ras/extra.env; grep -v '^$name=' /etc/ras/extra.env > /etc/ras/extra.env.new || true; printf '%s=%s\n' '$name' \"\$(echo '$encoded' | base64 -d)\" >> /etc/ras/extra.env.new; mv /etc/ras/extra.env.new /etc/ras/extra.env; /usr/local/bin/ras-update >/dev/null 2>&1; systemctl is-active ras"
id=$(aws ssm send-command --profile "$profile" --region "$region" --instance-ids "$instance" --document-name AWS-RunShellScript \
  --parameters "$(python3 -c 'import json,sys; print(json.dumps({"commands":[sys.argv[1]]}))' "$script")" --query Command.CommandId --output text)
for _ in $(seq 1 30); do
  status=$(aws ssm get-command-invocation --profile "$profile" --region "$region" --command-id "$id" --instance-id "$instance" --query Status --output text 2>/dev/null || echo Pending)
  case "$status" in Success|Failed|Cancelled|TimedOut) break;; esac
  sleep 2
done
echo "$name is set on the server: $status. RAS is $(aws ssm get-command-invocation --profile "$profile" --region "$region" --command-id "$id" --instance-id "$instance" --query StandardOutputContent --output text | tail -1)."
