#!/bin/sh
# Runs RAS against a simulator: nothing real is released and no credential is
# needed. The first run makes a token for you; delete examples/demo/*.local
# and examples/demo/ledger.jsonl to start again from nothing.
set -eu
cd "$(dirname "$0")/../.."
umask 077 # the token and its hash are for this user only
listen=${1:-127.0.0.1:7300}
demo=examples/demo
if [ ! -f "$demo/token.local" ]; then
	made=$(./ras token)
	token=$(printf '%s\n' "$made" | awk '/^  ras_/ { print $1; exit }')
	hash=$(printf '%s\n' "$made" | tail -n 1 | tr -d ' ')
	if [ -z "$token" ] || [ ${#hash} -ne 64 ]; then
		echo "run.sh: couldn't read a token and its hash from 'ras token'; it printed:" >&2
		printf '%s\n' "$made" | sed 's/ras_[0-9a-f]*/ras_…/' >&2
		exit 1
	fi
	printf '%s\n' "$token" >"$demo/token.local"
	printf '%s\n' "$hash" >"$demo/hash.local"
	echo "Your demo token, also in $demo/token.local: $token"
fi
sed -e "s/LISTEN/$listen/" -e "s/HASH/$(cat "$demo/hash.local")/" "$demo/ras.json" >"$demo/ras.json.local"
exec ./ras serve -config "$demo/ras.json.local"
