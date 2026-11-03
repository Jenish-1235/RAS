---
name: design-system
description: The RAS dashboard's design system and how to turn Figma designs into code for it. Use when implementing a Figma design, adding tokens, components, icons or assets under web/, or reading Figma output through the Figma MCP server.
---

# RAS design system and Figma integration

Read `web-code` first. Its rules (no business logic in the dashboard, tokens only, red means attention) apply here. The design is made directly in code: `web/src/styles.css` is the source of truth for every token. Figma is optional. If a Figma design is used, load the `figma:figma-design-to-code` skill before calling `get_design_context`, and treat its output as a reference to adapt, never code to paste.

## Where things stand

The dashboard is a placeholder: one page (`web/src/App.tsx`) and one stylesheet. This skill describes what exists and the rules for what gets added. Add each piece the first time a real screen needs it, not before.

| Area | Today | Rule when it's first needed |
| --- | --- | --- |
| Tokens | CSS custom properties in `web/src/styles.css` | Stay there. Add tokens in the PR that first uses them. |
| Components | None besides `App` | One per file, inside the feature folder that uses it |
| Styling | One global stylesheet | Global: tokens, reset, base. Components: CSS Modules |
| Icons | None | Inline SVG React components in `web/src/ui/icons/` |
| Assets | None | Imported from `web/src/<feature>/assets/` and bundled |
| Storybook / docs | None | Not planned. Ask before adding. |

## Frameworks and build

- React 19, TypeScript 5.8 in strict mode, built by Vite 6 with pnpm (`web/package.json`).
- `pnpm build` writes `web/dist/`. `web/embed.go` embeds it in the Go binary, which serves it. There is no Node server in production.
- In development, `make dev-web` serves the dashboard on :5173 and proxies `/api` and `/healthz` to `ras server` on :8080 (`web/vite.config.ts`).
- No CSS framework, no component library, no CSS-in-JS. Figma's generated code is often Tailwind or inline styles: translate it, don't install it.

## Tokens

All tokens are CSS custom properties on `:root` in `web/src/styles.css`, prefixed `--ras-`. There is no token build step. Add one (for example, Style Dictionary) only if tokens must sync automatically from Figma, and ask first.

```css
:root {
  --ras-black: #0a0a0b;        /* page background */
  --ras-graphite: #141416;     /* raised surfaces */
  --ras-line: #2a2b2f;         /* borders and dividers */
  --ras-silver: #d4d7dc;       /* primary text, healthy state */
  --ras-silver-dim: #8c9098;   /* secondary text, idle state */
  --ras-red: #e10600;          /* attention and irreversible actions only */
  --ras-red-gloss: linear-gradient(180deg, #ff3b30 0%, #e10600 55%, #a30400 100%);
  --ras-silver-sheen: linear-gradient(180deg, #ffffff 0%, #d4d7dc 45%, #8c9098 100%);
  --ras-font: system-ui, -apple-system, "Segoe UI", sans-serif;
  color-scheme: dark;
}
```

- **Mapping Figma variables.** Match a Figma variable to the token with the same meaning: `color/silver` is `--ras-silver`. If the design uses a value with no matching token, don't paste the literal into a component. Propose a new token in the PR and say which Figma variable it comes from.
- **Spacing, type and radius** use the scales `--ras-space-1` to `--ras-space-7`, `--ras-text-xs` to `--ras-text-2xl` and `--ras-radius-sm` to `--ras-radius-pill`. Add a step to a scale only when a design needs one that doesn't exist.
- **Dark only.** RAS ships one theme. Don't add light-mode tokens until a light theme is designed.
- **Red means one thing:** something needs a person, or an action can't be undone (failed gate, rollback, the confirm on a production promote). Healthy states use silver. If a Figma design uses red for decoration, raise it before implementing.

## Components

- Folders by feature, named for what the person sees: `web/src/releases/ReleaseRow.tsx`, `web/src/grants/GrantCard.tsx`.
- A component moves to `web/src/ui/` (for example `web/src/ui/Button.tsx`) only once a second feature uses it.
- Map a Figma component to an existing RAS component before creating a new one. Use Figma variants as props, not as separate components.
- Components receive data and callbacks through props. They never call the API directly except at the feature's top-level screen.

```tsx
// web/src/releases/ReleaseRow.tsx
import styles from "./ReleaseRow.module.css";

type ReleaseRowProps = {
  service: string;
  version: string;
  needsApproval: boolean;
  onReview: () => void;
};

export function ReleaseRow({ service, version, needsApproval, onReview }: ReleaseRowProps) {
  return (
    <div className={styles.row}>
      <strong>{service}</strong>
      <span className={styles.version}>{version}</span>
      {needsApproval && (
        <button type="button" className={styles.review} onClick={onReview}>
          Review evidence
        </button>
      )}
    </div>
  );
}
```

## Styling

- `web/src/styles.css` holds only tokens, the reset and base element styles. It's imported once, in `web/src/main.tsx`.
- Each component that needs styles gets a CSS Module next to it (`ReleaseRow.module.css`). Vite supports this with no extra dependency. Class names are camelCase and describe the role (`row`, `version`), not the look (`redText`).
- Every value comes from a token: `color: var(--ras-silver-dim)`, `padding: var(--ras-space-2)`.
- Layout uses flex and grid with `gap`. Responsive rules use media queries in the component's module. The dashboard is designed for desktop widths and must stay usable down to 720px.

```css
/* web/src/releases/ReleaseRow.module.css */
.row {
  display: flex;
  align-items: center;
  gap: var(--ras-space-3);
  border-bottom: 1px solid var(--ras-line);
}

.version {
  color: var(--ras-silver-dim);
}

.review {
  background: var(--ras-red-gloss);
  color: var(--ras-silver);
}
```

## Icons

- Each icon is a React component in `web/src/ui/icons/`, named for what it means, not what it looks like: `RollbackIcon.tsx`, not `ArrowCounterClockwiseIcon.tsx`.
- Export the SVG from Figma, keep its `viewBox`, remove fixed colors and use `currentColor` so the icon takes the text color.
- Decorative icons get `aria-hidden="true"`. An icon without visible text next to it gets an `aria-label`.
- No icon library without asking.

```tsx
// web/src/ui/icons/RollbackIcon.tsx
export function RollbackIcon() {
  return (
    <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" aria-hidden="true">
      <path d="M3 8a5 5 0 1 0 1.5-3.5M3 2v3h3" strokeWidth="1.5" strokeLinecap="round" />
    </svg>
  );
}
```

## Assets

- Store images in `web/src/<feature>/assets/` and import them, so Vite fingerprints and bundles them: `import emptyState from "./assets/empty-state.svg";`.
- Prefer SVG. Export raster images at the size shown, as WebP or PNG.
- Never reference Figma asset URLs or any external host. Figma's URLs expire, and the dashboard loads nothing from outside its own build. Download assets with the Figma MCP tools and commit them.
- There is no CDN. The Go binary serves every asset.

## Implementing a Figma design, step by step

1. Load `figma:figma-design-to-code`, then fetch the node with `get_design_context` and a screenshot with `get_screenshot`.
2. Map every color, size and font in the output to a `--ras-` token. List any value with no token as a proposed new token.
3. Map every Figma component to an existing RAS component, or name the new one and its feature folder.
4. Write the component and its CSS Module. Replace generated Tailwind or inline styles with token-based CSS.
5. Compare the running page (`make dev-web`) with the screenshot, then check keyboard focus and contrast.
6. Note in the PR any part of the design that breaks the red rule or needs data the API doesn't provide yet.
