# internal/ledger

The append-only record of everything that happened. Each event carries the hash of the one before it. Layer: core.

## Owns
- `Event`: one fact. `Summary` is the sentence people and agents read. `Data` is the detail the engine replays.
- `Log`: a ledger in memory and, when opened from a path, in a file of one JSON event per line.
- `Open` (from a file), `Memory` (no file), `Append`, `Events`, `Close`, `Mended`. `Check` and `Continues` for a copy kept elsewhere.
- `Verify`: walks a chain and reports the first event that doesn't fit.
- `*Log` implements the engine's `Ledger` port (`Append`, `Events`).

## Rules
- There is no way to change or remove an event. `Append` is the only write.
- `Append` sets `Seq`, `Prev` and `Hash` itself, and stores `At` in UTC.
- `Hash` is the SHA-256 of the event's JSON with `Hash` empty. `Prev` is inside that JSON, which is what chains the events.
- With a file, the event is written and synced before `Append` returns and before it is added to memory. If either fails, the file is cut back to its last whole event, so a half-written line can't be followed by another with the same `Seq`.
- `Open` verifies the whole chain and refuses a ledger that fails. Before that it mends the file's end: a last line that isn't a whole event was cut short by a crash before it was recorded (an event is synced before `Append` returns) and is taken off; a whole one that lost its line's end gets it back. `Mended` says which, for the person running RAS.
- A copy may replace a ledger only when it continues it (`Continues`): it checks out and holds the same events, in the same order, and perhaps more.
- `Verify` checks three things for each event: `Seq` counts up from 1, `Prev` is the hash before it, and `Hash` matches the content.
- `Events` returns a copy of the list, oldest first.
- The file is created with mode 0600.

## Connections
- Imports: none.
- Used by: `internal/engine` (`Event`, `Memory` for rehearsals, `Verify`) and `cmd/ras` (`Open` for `ras serve` and `ras ledger verify`, `Memory` for the demo).

## Gotchas
- The hash covers the JSON encoding of `Event`. Renaming, reordering or adding a field changes the hash of every old event, and `Open` then refuses existing ledgers.
- `Verify` can't see events removed from the end: what is left is still a valid chain. `Check` returns the last event's hash so it can be compared with a copy kept elsewhere.
- `Open` creates the file when it is missing. `Check` reads without creating, and is what `ras ledger verify` uses.
- Nothing locks the file. Two processes appending to one ledger break its chain.
- An event's time is never earlier than the event before it: `Append` moves it forward when the clock has stepped back, because replaying up to a moment relies on the order.
- `read` takes lines up to 4 MB. `Append` does not check an event's size.
