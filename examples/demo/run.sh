#!/bin/sh
# Runs RAS against a simulator: nothing real is released and no credential is
# needed. The first run makes a token for you; delete examples/demo/*.local
# and examples/demo/ledger.jsonl to start again from nothing.
set -eu
listen=${1:-127.0.0.1:7300}
demo=examples/demo
if [ ! -f "$demo/token.local" ]; then
	./ras token >"$demo/token.out.local"
	token=$(awk '/^  ras_/ { print $1; exit }' "$demo/token.out.local")
	hash=$(tail -n 1 "$demo/token.out.local" | tr -d ' ')
	rm "$demo/token.out.local"
	umask 077
	printf '%s\n' "$token" >"$demo/token.local"
	printf '%s\n' "$hash" >"$demo/hash.local"
	echo "Your demo token, also in $demo/token.local: $token"
fi
sed -e "s/LISTEN/$listen/" -e "s/HASH/$(cat "$demo/hash.local")/" "$demo/ras.json" >"$demo/ras.json.local"
exec ./ras serve -config "$demo/ras.json.local"
