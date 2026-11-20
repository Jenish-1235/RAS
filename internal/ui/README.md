# internal/ui

The screen people watch RAS on: one page and its files, kept in the binary and served at `/`. Layer: surface.

## Owns
- `Handler`: serves `app/index.html` for `/` and the files of `app/` under `/ui/`.
- `app/`: the page as it is served. It is built from `web/` (React, TypeScript, Tailwind, Vite) by `make ui` and committed, so building RAS needs Go and nothing else.

## Rules
- The page holds no data and no rule. It reads `GET /api/state` and the other API calls with the reader's own token, shows what they say, and offers only the actions the API lists for that reader. What it may do is decided by the API, never here.
- Nothing is fetched from anywhere else: scripts, styles and fonts are all in `app/`, so the screen works on a network with no way out.
- The page is served with a policy that lets a browser load only RAS's own files and forbids inline script and being framed. A style the page writes itself (the dialogs' scroll lock) must carry the nonce of the response that served the page: each response makes one, puts it in the policy and in the page's `csp-nonce` meta, and the page hands it to the code that writes styles. Text reaches the page as text, never as markup.
- The token is kept in the tab (`sessionStorage`) and is gone when the tab closes. It may be handed over as `/#t=TOKEN`, which a browser never sends, and is taken out of the address at once.
- Every page opens with the answer to its question in one sentence. What backs it is underneath.
- Until RAS has everything it needs around it (`GET /api/checks`), the overview opens with what is left, in setup order: the next thing open with what to do and a copy button, the rest a line each. Checks are asked for every 30 seconds, since each may call GitLab; a RAS too old to answer shows none.
- Matte black, white light. Colour appears only where something has a state: needs a person, live, failed.

## Connections
- Imports: the standard library only.
- Used by: `cmd/ras`, which mounts it at `GET /` and `GET /ui/`.

## Gotchas
- `app/` is generated: change `web/src`, run `make ui`, and commit both. A change made in `app/` by hand is lost at the next build.
- The page's packages are `web/package.json`'s: React, Radix, cmdk, Motion, Lucide, Tailwind and the Geist typeface (SIL Open Font License). They are front-end only and none reaches the Go binary except as the built files.
- Files are served with `Cache-Control: no-cache`: a browser asks again after an upgrade rather than show the old screen.
- There are no tests of the page's own behaviour, only of how it is served. It is checked by looking at it against a running RAS.
