#!/bin/bash
# Copies the root password GitLab made at install to the clipboard. It
# prints nothing secret. GitLab deletes that password file a day after the
# install, so sign in and change the password before then.
set -euo pipefail
cd "$(dirname "$0")"
export AWS_PROFILE=jenu-sandbox AWS_REGION=ap-south-1

instance=$(terraform output -json instances | python3 -c 'import json,sys; print(json.load(sys.stdin)["gitlab"])')
command=$(aws ssm send-command --instance-ids "$instance" --document-name AWS-RunShellScript \
  --parameters '{"commands":["sed -n \"s/^Password: //p\" /etc/gitlab/initial_root_password"]}' \
  --query Command.CommandId --output text)
for _ in $(seq 1 30); do
  status=$(aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query Status --output text 2>/dev/null || echo Pending)
  [ "$status" = "Success" ] && break
  sleep 1
done
[ "$status" = "Success" ] || { echo "The GitLab machine didn't answer ($status)."; exit 1; }
aws ssm get-command-invocation --command-id "$command" --instance-id "$instance" --query StandardOutputContent --output text | tr -d '\n' | pbcopy
echo "The password is on your clipboard. Sign in as root at $(terraform output -raw gitlab_url)"
