import { contrastRatio } from "../../lib/contrast";
import { Section } from "../Section";
import styles from "./ColorSection.module.css";

type Swatch = { token: string; use: string };

const groups: { title: string; on: string; swatches: Swatch[] }[] = [
  {
    title: "Surfaces",
    on: "--fg",
    swatches: [
      { token: "--canvas", use: "App background" },
      { token: "--surface", use: "Cards and panels" },
      { token: "--surface-2", use: "Hover, wells" },
      { token: "--surface-3", use: "Pressed, selected" },
    ],
  },
  {
    title: "Text",
    on: "--canvas",
    swatches: [
      { token: "--fg", use: "Primary text" },
      { token: "--fg-muted", use: "Secondary text" },
      { token: "--fg-subtle", use: "Labels, metadata" },
      { token: "--fg-disabled", use: "Disabled only" },
    ],
  },
  {
    title: "Accent",
    on: "--fg-on-accent",
    swatches: [
      { token: "--accent", use: "The one red moment" },
      { token: "--accent-hover", use: "Hover" },
      { token: "--accent-active", use: "Pressed" },
    ],
  },
  {
    title: "Status",
    on: "--canvas",
    swatches: [
      { token: "--success", use: "Healthy, passed" },
      { token: "--warning", use: "Waiting, soon" },
      { token: "--info", use: "In progress, yours" },
      { token: "--accent-fg", use: "Failed, needs you" },
    ],
  },
];

/** Reads a token's current value from the document, so the page always shows what ships. */
function readToken(token: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(token).trim();
}

export function ColorSection() {
  return (
    <Section
      id="color"
      number={1}
      title="Color"
      rule="Black and silver carry the interface. Red is punctuation: one red moment per view, for the action that matters or the state that needs a person."
    >
      {groups.map((group) => (
        <div key={group.title} className={styles.group}>
          <h3 className={styles.groupTitle}>{group.title}</h3>
          <ul className={styles.swatches}>
            {group.swatches.map((s) => (
              <SwatchCard key={s.token} swatch={s} on={group.on} />
            ))}
          </ul>
        </div>
      ))}
    </Section>
  );
}

function SwatchCard({ swatch, on }: { swatch: Swatch; on: string }) {
  const value = readToken(swatch.token);
  const isText = on === "--canvas";
  const ratio = isText ? contrastRatio(value, readToken(on)) : contrastRatio(readToken(on), value);
  const passes = ratio !== null && ratio >= 4.5;

  return (
    <li className={styles.swatch}>
      <span className={styles.chip} style={{ background: `var(${swatch.token})` }} aria-hidden="true" />
      <span className={styles.token}>{swatch.token}</span>
      <span className={styles.use}>{swatch.use}</span>
      <span className={styles.meta}>
        {value}
        {ratio !== null && (
          <span className={passes ? styles.pass : styles.fail}>
            {ratio.toFixed(1)}:1 {passes ? "AA" : "below AA"}
          </span>
        )}
      </span>
    </li>
  );
}
