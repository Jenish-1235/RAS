import { ButtonSection } from "./sections/ButtonSection";
import { ColorSection } from "./sections/ColorSection";
import { DialogSection } from "./sections/DialogSection";
import { FeedbackSection } from "./sections/FeedbackSection";
import { InputSection } from "./sections/InputSection";
import { MenuSection } from "./sections/MenuSection";
import { NavigationSection } from "./sections/NavigationSection";
import { PageSection } from "./sections/PageSection";
import { ShapeSection } from "./sections/ShapeSection";
import { StatesSection } from "./sections/StatesSection";
import { StatusSection } from "./sections/StatusSection";
import { SurfaceSection } from "./sections/SurfaceSection";
import { TypeSection } from "./sections/TypeSection";
import { Eyebrow } from "../ui/Eyebrow";
import styles from "./DesignSystemPage.module.css";

/** The living reference for every token and component. Each new component adds a section here. */
export function DesignSystemPage() {
  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <span className={styles.wordmark}>RAS</span>
        <Eyebrow slash className={styles.eyebrow}>
          Design system · v1
        </Eyebrow>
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
      <StatusSection />
      <SurfaceSection />
      <InputSection />
      <NavigationSection />
      <MenuSection />
      <DialogSection />
      <FeedbackSection />
      <StatesSection />
      <PageSection />
    </div>
  );
}
