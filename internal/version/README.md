# version

Build information for the binary. Layer: wiring.

## Owns
- `Version` and `Commit`, set at link time by the Makefile with `-ldflags`. They read `dev` and `none` in an unflagged build.

## Rules
- The only package-level variables in RAS. Lint allows them here and nowhere else.

## Connections
- Used by: `cmd/ras` (`ras version`) and `internal/server` (startup log).
