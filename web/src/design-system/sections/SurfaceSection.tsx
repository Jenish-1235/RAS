import { ChevronRight } from "lucide-react";
import { Card } from "../../ui/Card";
import { Eyebrow } from "../../ui/Eyebrow";
import { Kbd } from "../../ui/Kbd";
import { Section, Specimen } from "../Section";
import styles from "./SurfaceSection.module.css";

const releases = [
  { service: "checkout-api", version: "2.3.0", meta: "ring-2 · eu-west-1 · Waiting for @release-managers" },
  { service: "payments-worker", version: "1.14.2", meta: "ring-1 · us-east-1 · Promoted by release-agent 12 min ago" },
  { service: "search-indexer", version: "0.9.7", meta: "ring-3 · ap-south-1 · Rolled back by release-agent: error rate over 1%" },
];

const shortcuts = [
  { keys: ["⌘", "K"], action: "Open the command menu" },
  { keys: ["Esc"], action: "Close the panel" },
  { keys: ["?"], action: "Show every shortcut" },
];

export function SurfaceSection() {
  return (
    <Section
      id="surfaces"
      number={6}
      title="Surfaces and labels"
      rule="Surfaces are lifted, not outlined. One card per idea; never a card inside a card."
    >
      <Specimen label="Card · padding md / lg">
        <Card as="article" className={styles.demoCard}>
          <Eyebrow>Padding md · 20</Eyebrow>
          <h3 className={styles.cardTitle}>checkout-api 2.3.0</h3>
          <p className={styles.cardBody}>Waiting for approval on ring-2 from @release-managers.</p>
        </Card>
        <Card as="article" padding="lg" className={styles.demoCard}>
          <Eyebrow>Padding lg · 24</Eyebrow>
          <h3 className={styles.cardTitle}>EU is healthy</h3>
          <p className={styles.cardBody}>eu-west-1 has run 2.3.0 at 100% for 60 minutes.</p>
        </Card>
      </Specimen>
      <Specimen label="Divided rows · padding none">
        <Card padding="none" className={styles.rowsCard}>
          <ul className={styles.rows} aria-label="Releases in flight">
            {releases.map((r) => (
              <li key={r.service}>
                <a href="#surfaces" className={styles.row}>
                  <span className={styles.rowText}>
                    <span className={styles.service}>{r.service}</span>
                    <span className={styles.meta}>{r.meta}</span>
                  </span>
                  <span className={styles.version}>{r.version}</span>
                  <ChevronRight className={styles.chevron} aria-hidden="true" />
                </a>
              </li>
            ))}
          </ul>
        </Card>
      </Specimen>
      <Specimen label="Eyebrow · plain / slash">
        <Eyebrow>Target</Eyebrow>
        <Eyebrow slash>Release · Push mode</Eyebrow>
      </Specimen>
      <Specimen label="Eyebrow · over a value">
        <div className={styles.field}>
          <Eyebrow>Version</Eyebrow>
          <span className={styles.value}>2.3.0</span>
        </div>
        <div className={styles.field}>
          <Eyebrow>Started by</Eyebrow>
          <span className={styles.value}>release-agent</span>
        </div>
      </Specimen>
      <Specimen label="Kbd">
        {shortcuts.map((s) => (
          <span key={s.action} className={styles.shortcut}>
            <span className={styles.keys}>
              {s.keys.map((k) => (
                <Kbd key={k}>{k}</Kbd>
              ))}
            </span>
            {s.action}
          </span>
        ))}
      </Specimen>
    </Section>
  );
}
