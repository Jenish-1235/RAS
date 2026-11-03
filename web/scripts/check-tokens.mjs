// Fails when a stylesheet uses a literal value that must come from a token.
// src/styles/tokens.css is the only file allowed to define literals.
//
// Usage: node scripts/check-tokens.mjs   (run by `pnpm lint:tokens` and `make lint`)

import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";

const root = new URL("../src", import.meta.url).pathname;
const tokensFile = join(root, "styles", "tokens.css");

/** Properties whose value must be a token (var(...)) or one of the allowed keywords. */
const tokenOnly = {
  "font-size": ["inherit"],
  "font-family": ["inherit"],
  "font-weight": ["inherit"],
  "line-height": ["inherit", "1"],
  "letter-spacing": ["inherit", "0", "normal"],
  "box-shadow": ["none"],
  "z-index": ["auto", "0", "1"],
  "border-radius": ["0", "inherit"],
};

/** Spacing properties: tokens, 0, auto, or calc() built from tokens. */
const spacing = /^(padding|margin|gap|row-gap|column-gap|inset|top|right|bottom|left)(-|$)/;

const literalColor = /#[0-9a-fA-F]{3,8}\b|\b(rgba?|hsla?|oklch|lab|lch)\(/;
const literalDuration = /\b\d+m?s\b/;

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return walk(path);
    return entry.name.endsWith(".css") ? [path] : [];
  });
}

function isTokenValue(value) {
  // calc() is fine when everything inside it is a token; check it as one part.
  const withoutCalc = value.replace(/calc\(([^()]|\([^()]*\))*\)/g, (expr) =>
    /\d+(px|rem|em)\b/.test(expr.replace(/var\([^)]*\)/g, "")) ? "LITERAL" : "var(calc)",
  );
  return withoutCalc.split(/\s+/).every((part) => /^(var\(|calc\(|-?0$|auto$|-?var\(|-?\d+(\.\d+)?%$)/.test(part) || part === "!important");
}

const problems = [];

for (const file of walk(root)) {
  if (file === tokensFile) continue;
  const lines = readFileSync(file, "utf8").split("\n");

  lines.forEach((line, i) => {
    const declaration = line.match(/^\s*([a-z-]+)\s*:\s*(.+?);?\s*$/);
    if (!declaration || line.trim().startsWith("--")) return;
    const [, property, rawValue] = declaration;
    const value = rawValue.replace(/;$/, "").trim();
    const where = `${relative(process.cwd(), file)}:${i + 1}`;

    if (literalColor.test(value)) {
      problems.push(`${where}  ${property}: literal color. Use a color token.`);
    }
    if ((property.startsWith("transition") || property.startsWith("animation")) && literalDuration.test(value)) {
      problems.push(`${where}  ${property}: literal duration. Use --duration-*.`);
    }
    const allowed = tokenOnly[property];
    if (allowed && !allowed.includes(value) && !value.startsWith("var(")) {
      problems.push(`${where}  ${property}: ${value}. Use a token.`);
    }
    if (spacing.test(property) && !isTokenValue(value)) {
      problems.push(`${where}  ${property}: ${value}. Use --space-* (or 0, auto).`);
    }
  });
}

if (problems.length > 0) {
  console.error(`Literal values found. Tokens live in src/styles/tokens.css.\n\n${problems.join("\n")}`);
  process.exit(1);
}
console.log("Token check passed.");
