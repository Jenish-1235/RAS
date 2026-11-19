# A demo on a simulator

RAS on a pretend target, to watch a release go out step by step and a broken one come back by itself. Nothing real is released and no credential is needed.

```sh
make demo                         # or: make demo LISTEN=0.0.0.0:7300, to reach it from another machine
```

The first run prints a token for you and keeps it in `examples/demo/token.local`. Open RAS's address in a browser and paste it, or use the CLI from a second terminal:

```sh
export RAS_URL=http://127.0.0.1:7300 RAS_TOKEN=$(cat examples/demo/token.local)
./ras version push -service steady -tag 1.0.0 -ref sim:v=1.0.0
./ras version push -service flaky  -tag 1.0.0 -ref sim:v=1.0.0
```

A first release has nothing to be compared with, so it goes to 100% at once. When `./ras status` says all is quiet, release a healthy version of one and a broken one of the other:

```sh
./ras version push -service steady -tag 1.1.0 -ref sim:v=1.1.0
./ras version push -service flaky  -tag 1.1.0 -ref 'sim:v=1.1.0,err=9'
```

Within about a minute `steady` 1.1.0 goes 10%, 50%, 100% and is live, and `flaky` 1.1.0 fails 9% of its requests at 10% and is rolled back to 1.0.0. A version's name says how it behaves: `err` is its error rate in percent, `p95` its latency in milliseconds (see `drivers/simulator`).

`ras version push` starts the release itself, so don't follow it with `ras release start`. `make demo` builds `./ras` at the root of the repository; run these from there.

Steps hold for 20 seconds here; a real path holds for minutes. To start again from nothing, stop RAS and delete `examples/demo/*.local`, `examples/demo/ledger.jsonl` and `examples/demo/builds`.
