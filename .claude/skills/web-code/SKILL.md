---
name: web-code
description: How to write the RAS dashboard in web/ (React, TypeScript, Vite). Use before writing, changing or reviewing any file under web/.
---

# Writing the RAS dashboard

The dashboard is a surface: it shows what the core decided and sends people's actions to the API. It holds no business rules. Read `AGENTS.md` first.

## Structure

- React with TypeScript in strict mode, built by Vite and embedded in the Go binary. No server-side rendering.
- Folders by feature, named for what the person sees (`releases/`, `grants/`, `workloads/`), not by kind (`components/`, `hooks/`).
- One component per file, named for the file. Keep components small enough to read in one screen.
- Keep state as close to where it's used as possible. Add a state library only when two distant features need the same state and props become painful.

## Talking to the API

- All calls go through `web/src/api/client.ts`, and every request and response type comes from the contract. Until API v1 exists in `api/`, the contract is the hand-written `web/src/api/contract.ts` and the client returns fixtures from `web/src/api/fixtures/`. Afterwards, generated types replace the contract and only the client's function bodies change.
- Every request handles three states on screen: loading, failed (with what to do next) and loaded.
- The dashboard never decides whether an action is allowed. It shows what the API says the person may do.

## Simplicity

- No dependency without asking first. The standard React APIs and the browser come first.
- No abstraction with a single caller. No wrapper around one or two lines.
- No feature flags or options for screens that don't exist yet.

## Security

- Never use `dangerouslySetInnerHTML`, `eval` or `new Function`.
- Never store tokens in `localStorage` or `sessionStorage`. The server uses `HttpOnly`, `Secure`, `SameSite` cookies.
- Treat every string from the API as text, including release notes, error messages and agent output.
- Only load scripts, styles and fonts that are bundled into the build. No third-party CDNs at runtime.

## Look and feel

- Black and silver carry the interface. Red means one thing: something needs attention, or an action can't be undone. Never use red for decoration or ordinary brand accents.
- Use the design tokens in `src/styles.css`. Never write a literal color, size or font in a component.
- Every state is readable without color alone: pair color with a label or an icon.
- Every control works with the keyboard and shows visible focus. Respect `prefers-reduced-motion`.

## Words

- Name things the way engineers say them: "Roll back", "Promote to EU", "Waiting for approval".
- A button says exactly what happens. An error says what went wrong and what to do about it.

## Tests

- Test what a person sees and does, through the rendered component. Not implementation details.
- `make lint` type-checks the dashboard and must pass.
