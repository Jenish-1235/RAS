# internal/ui

The screen people watch RAS on: one page and its files, kept in the binary and served at `/`. Layer: surface.

## Owns
- `Handler`: serves `app/index.html` for `/` and the files of `app/` under `/ui/`.
- `app/`: the page. `app.js` is the frame (who is looking, which page, asking RAS again every two seconds), `views.js` the pages, `line.js` the drawing of a release as a track through its stages, `api.js` the calls, `dom.js` the helpers, `app.css` the look, `fonts/` the typeface.

## Rules
- The page holds no data and no rule. It reads `GET /api/state` and the other API calls with the reader's own token, shows what they say, and offers only the actions the API lists for that reader. What it may do is decided by the API, never here.
- No build step and nothing fetched from anywhere else: plain files, served by RAS, so the screen works on a network with no way out.
- The page is served with a policy that lets a browser load only RAS's own files and forbids inline script and style and being framed. The page is built from elements and text, never from markup put together out of data, so a name can't become part of the page.
- The token is kept in the tab (`sessionStorage`) and is gone when the tab closes. It may be handed over as `/#t=TOKEN`, which a browser never sends, and is taken out of the address at once.
- Every page opens with the answer to its question in one sentence; what backs it is underneath, and detail is opened on demand.
- Colour is only ever the state of a release: moving, waiting for a person, live, rolled back. Everything else is ink and paper, in a light and a dark form the browser picks.

## Connections
- Imports: the standard library only.
- Used by: `cmd/ras`, which mounts it at `GET /` and `GET /ui/`.

## Gotchas
- The typeface is B612, made for aircraft cockpit screens (SIL Open Font License; `app/fonts/OFL.txt`). Without the files the page falls back to the system's.
- Files are served with `Cache-Control: no-cache`: a browser asks again after an upgrade rather than show the old screen.
- There are no tests of the page's own behaviour, only of how it is served. It is checked by looking at it against a running RAS.
