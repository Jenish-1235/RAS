#!/bin/bash
# Lets lab hosts pull private images from the lab's registry. It makes one
# read-only registry token for the lab group, keeps it in ~/.config/ras/lab.env,
# and logs each named host in with it. The token is never printed.
#
#   ./registry-login.sh staging            one host
#   ./registry-login.sh staging canary host-1 host-2
set -euo pipefail
cd "$(dirname "$0")"
[ $# -gt 0 ] || { echo "usage: $0 HOST..."; exit 2; }
export AWS_PROFILE=jenu-sandbox AWS_REGION=ap-south-1
set -a; . ~/.config/ras/lab.env; set +a
registry=$(terraform output -raw registry)

if [ -z "${LAB_REGISTRY_TOKEN:-}" ]; then
  group=$(curl -fsS -H "PRIVATE-TOKEN: $LAB_GITLAB_TOKEN" "$LAB_GITLAB_URL/api/v4/groups/lab" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
  LAB_REGISTRY_TOKEN=$(curl -fsS -X POST -H "PRIVATE-TOKEN: $LAB_GITLAB_TOKEN" "$LAB_GITLAB_URL/api/v4/groups/$group/deploy_tokens" \
    --data name=lab-hosts-pull --data username=lab-hosts --data "scopes[]=read_registry" | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
  (umask 077; printf 'LAB_REGISTRY_TOKEN=%s\n' "$LAB_REGISTRY_TOKEN" >> ~/.config/ras/lab.env)
fi

for host in "$@"; do
  instance=$(terraform output -json instances | python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$host")
  parameters=$(python3 -c 'import json,sys; print(json.dumps({"commands": ["echo \"%s\" | docker login --username lab-hosts --password-stdin %s 2>&1 | grep -E \"Login Succeeded|rror|denied\" | tail -1" % (sys.argv[1], sys.argv[2])]}))' "$LAB_REGISTRY_TOKEN" "$registry")
  command=$(aws ssm send-command --instance-ids "$instance" --document-name AWS-RunShellScript --parameters "$parameters" --query Command.CommandId --output text)
  for _ in $(seq 1 30); do
    status=$(aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query Status --output text 2>/dev/null || echo Pending)
    case "$status" in Success | Failed) break ;; esac
    sleep 1
  done
  said=$(aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query StandardOutputContent --output text | grep -v '^$' | tail -1)
  echo "$host: ${said:-the command ended $status and printed nothing}"
done
