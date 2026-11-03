import { Section, Specimen } from "../Section";
import styles from "./ShapeSection.module.css";

const radii = ["xs", "sm", "md", "lg", "xl", "full"];
const elevations = [
  { token: "sm", use: "Cards, swatches" },
  { token: "md", use: "Menus, popovers" },
  { token: "lg", use: "Dialogs" },
];
const spaces = ["1", "2", "3", "4", "6", "8", "12", "16"];

export function ShapeSection() {
  return (
    <Section
      id="shape"
      number={3}
      title="Shape and depth"
      rule="Cards are lifted by a soft shadow and a faint light edge, not outlined. Hairline borders only divide things inside a surface."
    >
      <Specimen label="Radius">
        {radii.map((r) => (
          <div key={r} className={styles.radius} style={{ borderRadius: `var(--radius-${r})` }}>
            {r}
          </div>
        ))}
      </Specimen>
      <Specimen label="Elevation">
        {elevations.map((e) => (
          <div key={e.token} className={styles.elevation} style={{ boxShadow: `var(--elev-${e.token})` }}>
            <span className={styles.token}>elev-{e.token}</span>
            <span className={styles.use}>{e.use}</span>
          </div>
        ))}
      </Specimen>
      <Specimen label="Spacing · 4 px grid">
        {spaces.map((s) => (
          <div key={s} className={styles.space}>
            <span className={styles.bar} style={{ width: `var(--space-${s})` }} />
            <span className={styles.token}>space-{s}</span>
          </div>
        ))}
      </Specimen>
    </Section>
  );
}
