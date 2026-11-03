---
name: design-system
description: The RAS dashboard's design system - tokens, the ui/ primitives, the /design-system page and the visual rules. Use when adding or changing tokens, ui/ components, icons or assets under web/, or when building a screen that needs a component that doesn't exist yet.
---

# RAS design system

Read `web-code` first. The dark black, silver and glossy-red theme is designed in code. `/design-system` in the running app is the living reference: every token and every `ui/` component is shown there with all its states.

## Principles

- **Glanceable at 2 a.m.** Whatever an on-call engineer needs to decide reads in a second, on a laptop or a phone.
- **Quiet by default.** Red is punctuation: at most one red moment per view, for the action that matters or the state that needs a person. Selected, checked and focus states are silver, never red.
- **Evidence before action.** Nothing asks for a decision without showing what it's based on.
- **Who did it is always visible.** A person, an agent, a pipeline or RAS itself, labelled.
- **Never color alone.** Every state also has a shape, an icon or words.

## Tokens

`web/src/styles/tokens.css` is the only file where a literal color, font, size, spacing, radius, shadow, duration or z-index may appear. Everything else uses `var(--token)`, and `make lint` (`scripts/check-tokens.mjs`) fails otherwise. Fixed component dimensions (`width: 180px`) are allowed.

| Group | Tokens | Rule |
| --- | --- | --- |
| Surfaces | `--canvas`, `--surface`, `--surface-2`, `--surface-3`, `--surface-inverse` | Cards on canvas, wells and hovers inside cards, inverse for tooltips |
| Lines | `--border`, `--border-strong`, `--border-control` | Hairlines divide inside a surface. Cards are lifted with shadows, not outlined |
| Text | `--fg`, `--fg-muted`, `--fg-subtle`, `--fg-disabled` | All pass WCAG AA on every surface except `--fg-disabled` |
| Red | `--accent`, `--accent-hover`, `--accent-active`, `--accent-tint`, `--accent-tint-border`, `--accent-fg`, `--accent-gloss` | The one red moment |
| Status | `--success`, `--warning`, `--info`, each with `-fg` (text) and `-tint` (background) | Base color for dots and fills only |
| Type | `--font-sans` (Geist), `--font-mono` (Geist Mono), `--text-2xs` to `--text-3xl` with matching `--leading-*`, `--weight-*` | Mono for versions, digests, IDs, times, counts and labels |
| Space | `--space-0-5` to `--space-16` | 4 px grid |
| Shape | `--radius-xs` to `--radius-full`, `--control-sm/md/lg`, `--icon-sm/md/lg` | |
| Depth | `--elev-sm` (cards), `--elev-md` (menus), `--elev-lg` (dialogs), `--elev-accent`, `--gloss-edge` | |
| Motion | `--ease-out`, `--duration-fast/base/slow` | One curve, short durations. Pulse only for genuinely live things |
| Layers | `--z-sticky`, `--z-dropdown`, `--z-overlay`, `--z-modal`, `--z-toast`, `--z-tooltip` | Never a literal z-index |

v1 is dark only. Every token is a role, so a light theme is a second block of values in `tokens.css` and no component changes. Add a token only when a design needs a role that doesn't exist; check its contrast and list the ratio in the PR.

## Components

`web/src/ui/` holds the primitives. They know nothing about releases: no contract types, no domain words in props.

- One component (or a tight family, like `Dialog` and `DialogFooter`) per file, with its CSS Module next to it.
- A doc comment on each export says when to use it.
- Variants are typed props mapped to module classes, joined with `cx()`. Follow `ui/Button.tsx`.
- Radix (the `radix-ui` package) provides behavior and accessibility for dialogs, menus, tooltips, tabs, toggle groups and toasts. Wrap it once in `ui/`; screens never import Radix directly.
- Icons come from `lucide-react`, sized by the parent component. Decorative icons are `aria-hidden`; an icon without visible text gets an `aria-label`.
- Every new or changed primitive updates its section on `/design-system` in the same PR, showing every variant and state, including disabled, loading and error.

Domain components shared by several screens (a version tag, a wave rail, a checks table) live in the feature folder that owns the concept, and move to a shared feature folder only when a second feature needs them.

## Page anatomy

- Content is capped at `--content-max`. Detail pages use a main column and a sticky aside of `--aside-width`.
- A page opens with an `Eyebrow`, a title, one line of meta (middle dots between facts), and its actions on the right.
- Lists are divided rows inside one card, with whole-row links and a chevron that nudges on hover. Group rows by day when time matters.
- Every screen designs its loading state (a skeleton shaped like the page), its empty states (different words for "nothing yet" and "nothing matches"), its error state with a way to recover, and its not-found state.

## Assets

Store images next to the feature that uses them and import them so Vite bundles them. Prefer SVG. Never reference an external host: the Go binary serves every asset.

## Checking a change

Run `make lint` and `make test`, then open `/design-system` and the changed screens in the built binary at 1440 px and at phone width, and put screenshots in the PR.
