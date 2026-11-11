#!/bin/bash
# Copies a repository on this machine into the lab's GitLab as a private
# project, with its history. The original is only read: the copy is a clone
# in ras-lab/, and that clone is what gets pushed.
#
# The project is created with pipelines switched off and its pipeline taken
# from RAS, so the repository's own pipeline file never runs in the lab.
#
#   ./copy-repo.sh /path/to/repo [name]
set -euo pipefail
source_repo=${1:?usage: copy-repo.sh /path/to/repo [name]}
name=${2:-$(basename "$source_repo")}
set -a; . ~/.config/ras/lab.env; set +a
ras=https://13-207-221-15.sslip.io
copies=$(cd "$(dirname "$0")/../../.." && pwd)/../ras-lab
api() { curl -fsS -H "PRIVATE-TOKEN: $LAB_GITLAB_TOKEN" "$@"; }
field() { python3 -c "import json,sys; print(json.load(sys.stdin)['$1'])"; }

group=$(api "$LAB_GITLAB_URL/api/v4/groups/lab" | field id)
if ! api "$LAB_GITLAB_URL/api/v4/projects/lab%2F$name" >/dev/null 2>&1; then
  api -X POST "$LAB_GITLAB_URL/api/v4/projects" --data "name=$name" --data "path=$name" --data "namespace_id=$group" \
    --data visibility=private --data builds_access_level=disabled \
    --data-urlencode "ci_config_path=$ras/forge/gitlab/pipeline.yml" >/dev/null
fi

mkdir -p "$copies"
[ -d "$copies/$name" ] || git clone -q "$source_repo" "$copies/$name"
cd "$copies/$name"
git remote set-url origin "$LAB_GITLAB_URL/lab/$name.git"
branch=$(git rev-parse --abbrev-ref HEAD)
git -c credential.helper= -c credential.helper='!f() { echo username=root; echo "password=$LAB_GITLAB_TOKEN"; }; f' push -q -u origin "$branch"

echo "Copied $(git log --oneline | wc -l | tr -d ' ') commits of $name to $LAB_GITLAB_URL/lab/$name (branch $branch)."
echo "Visibility: $(api "$LAB_GITLAB_URL/api/v4/projects/lab%2F$name" | field visibility). Without a login it answers: $(curl -s -o /dev/null -w '%{http_code}' "$LAB_GITLAB_URL/api/v4/projects/lab%2F$name")."
echo "Pipelines are off. The copy on this machine is $copies/$name."
