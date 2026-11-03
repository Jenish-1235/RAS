import { ButtonSection } from "./sections/ButtonSection";
import { ColorSection } from "./sections/ColorSection";
import { ShapeSection } from "./sections/ShapeSection";
import { TypeSection } from "./sections/TypeSection";
import styles from "./DesignSystemPage.module.css";

/** The living reference for every token and component. Each new component adds a section here. */
export function DesignSystemPage() {
  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <span className={styles.wordmark}>RAS</span>
        <p className={styles.eyebrow}>
          <span className={styles.slash} aria-hidden="true">
            /
          </span>{" "}
          Design system · v1
        </p>
        <h1 className={styles.title}>Built for the decision at 2 a.m.</h1>
        <p className={styles.lead}>
          Glanceable, quiet by default, keyboard-first, and accessible. Every value on this page comes from a token in{" "}
          <code className={styles.code}>src/styles/tokens.css</code>.
        </p>
      </header>
      <ColorSection />
      <TypeSection />
      <ShapeSection />
      <ButtonSection />
    </div>
  );
}
