# internal/artifact

Keeps the builds handed to RAS in a directory, each in a file named by the SHA-256 of its bytes. Layer: adapter (storage).

## Owns
- `Store`: a directory of builds.
- `Open(dir)`: returns the store in `dir` and creates the directory when it is missing.
- `Put`: stores what a reader yields, up to a limit, and returns its SHA-256 and size.
- `Has` and `Store.Open`: whether a build is held, and its bytes.
- `*Store` fills the engine's `Builds` port (`Has`, `Open`) and the server's `Builds` port (`Put`).

## Rules
- A build's name is the lowercase hex SHA-256 of its bytes. The same bytes stored twice keep one file.
- `Put` writes to a temporary `incoming-` file, syncs it and renames it into place, so a reader never sees half a build, a crash never leaves a cut-short file under the whole one's hash, and concurrent calls are safe. A build over the limit is an error that says `TooLarge()`, the sender's to fix.
- `Put` refuses a build larger than `limit` and keeps nothing of it.
- `Has` and `Store.Open` accept only a name that decodes as 32 bytes of hex, so a name can never be a path.
- The directory is created with mode 0700.

## Connections
- Imports: none.
- Used by: `cmd/ras`, which opens the store and hands it to `engine.New`, to `server.New`, and (as `Store.Open`) to `hosts.Builds`. The demo stores its pretend builds in one.

## Gotchas
- Nothing deletes a build. The directory only grows.
- `Store.Open` does not hash the file again. The name is trusted once the file is in place.
- A `Put` that is killed halfway leaves its `incoming-` file behind.
