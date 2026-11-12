#!/bin/bash
# Lets the lab's Kubernetes cluster pull private images from the lab's
# registry. It puts the lab's read-only registry token in the cluster as
# the pull secret ras-registry, beside RAS's agent, which copies it into
# every namespace it makes. The token is never printed.
#
#   ./registry-cluster.sh
set -euo pipefail
cd "$(dirname "$0")"
export AWS_PROFILE=jenu-sandbox AWS_REGION=ap-south-1
set -a; . ~/.config/ras/lab.env; set +a
[ -n "${LAB_REGISTRY_TOKEN:-}" ] || { echo "run ./registry-login.sh for a host first: it makes the registry token"; exit 1; }
registry=$(terraform output -raw registry)
instance=$(terraform output -json instances | python3 -c 'import json,sys; print(json.load(sys.stdin)["k8s"])')
script="k3s kubectl -n ras-system create secret docker-registry ras-registry --docker-server=$registry --docker-username=lab-hosts --docker-password='$LAB_REGISTRY_TOKEN' --dry-run=client -o yaml | k3s kubectl apply -f - 2>&1 | tail -1"
command=$(aws ssm send-command --instance-ids "$instance" --document-name AWS-RunShellScript \
  --parameters "$(python3 -c 'import json,sys; print(json.dumps({"commands": [sys.argv[1]]}))' "$script")" --query Command.CommandId --output text)
for _ in $(seq 1 30); do
  status=$(aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query Status --output text 2>/dev/null || echo Pending)
  case "$status" in Success | Failed) break ;; esac
  sleep 1
done
echo "the cluster: $(aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query StandardOutputContent --output text | grep -v '^$' | tail -1)"
