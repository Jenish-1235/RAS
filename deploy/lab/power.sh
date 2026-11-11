#!/bin/bash
# Turns the whole test setup off and on: the lab's machines and the RAS
# server. Off stops paying for the machines; disks and addresses stay, so
# everything comes back at the same addresses with its data.
#
#   ./power.sh status   what is running
#   ./power.sh off      shut every machine down
#   ./power.sh on       start them and wait until RAS and GitLab answer
set -euo pipefail
export AWS_PROFILE=jenu-sandbox AWS_REGION=ap-south-1

RAS=https://13-207-221-15.sslip.io
GITLAB=https://13-202-235-138.sslip.io

# The machines of this setup, by the tag Terraform gave them, in a state.
machines() {
  aws ec2 describe-instances \
    --filters "Name=tag:project,Values=ras-lab,ras-test" "Name=instance-state-name,Values=$1" \
    --query 'Reservations[].Instances[].InstanceId' --output text
}

status() {
  aws ec2 describe-instances \
    --filters "Name=tag:project,Values=ras-lab,ras-test" "Name=instance-state-name,Values=pending,running,stopping,stopped" \
    --query 'Reservations[].Instances[].[Tags[?Key==`Name`]|[0].Value,InstanceType,State.Name]' --output text | sort | column -t
}

# answers waits up to ten minutes for an address to answer 200.
answers() {
  for _ in $(seq 1 60); do
    [ "$(curl -s -m 8 -o /dev/null -w '%{http_code}' "$1" || true)" = "200" ] && return 0
    sleep 10
  done
  return 1
}

case "${1:-status}" in
status)
  status
  ;;
off)
  ids=$(machines running)
  [ -n "$ids" ] || { echo "Nothing is running."; exit 0; }
  # shellcheck disable=SC2086
  aws ec2 stop-instances --instance-ids $ids >/dev/null
  # shellcheck disable=SC2086
  aws ec2 wait instance-stopped --instance-ids $ids
  status
  echo "Everything is shut down. Disks and addresses are kept, at about \$1.20 a day."
  ;;
on)
  ids=$(machines stopped)
  if [ -n "$ids" ]; then
    # shellcheck disable=SC2086
    aws ec2 start-instances --instance-ids $ids >/dev/null
    # shellcheck disable=SC2086
    aws ec2 wait instance-running --instance-ids $ids
  fi
  status
  answers "$RAS/healthz" && echo "RAS answers at $RAS" || echo "RAS hasn't answered after ten minutes: $RAS"
  # GitLab takes a few minutes to start all of its parts.
  answers "$GITLAB/users/sign_in" && echo "GitLab answers at $GITLAB" || echo "GitLab hasn't answered after ten minutes: $GITLAB"
  ;;
*)
  echo "usage: $0 status|off|on"
  exit 2
  ;;
esac
