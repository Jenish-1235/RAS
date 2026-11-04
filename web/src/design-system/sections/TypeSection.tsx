import { Section } from "../Section";
import styles from "./TypeSection.module.css";

const scale = [
  { token: "3xl", sample: "Release r-0142", note: "Rare display moments" },
  { token: "2xl", sample: "checkout-api 2.3.0", note: "Page titles" },
  { token: "xl", sample: "Waiting for approval", note: "Section titles" },
  { token: "lg", sample: "ring-2 needs @release-managers", note: "Panel titles" },
  { token: "md", sample: "EU has run 2.3.0 at 100% for 60 minutes.", note: "Reading text" },
  { token: "base", sample: "Every check stayed inside its limit for the full hour.", note: "Default" },
  { token: "sm", sample: "Started by GitLab CI · 3 Nov, 07:40 UTC", note: "Dense rows, metadata" },
  { token: "xs", sample: "Hold 10 min per step", note: "Captions, badges" },
];

export function TypeSection() {
  return (
    <Section
      id="type"
      number={2}
      title="Type"
      rule="Geist for the interface. Geist Mono for anything a machine wrote or a person copies: versions, digests, IDs, times, labels."
    >
      <ol className={styles.scale}>
        {scale.map((row) => (
          <li key={row.token} className={styles.row}>
            <span className={styles.token}>text-{row.token}</span>
            <span className={styles.sample} style={{ fontSize: `var(--text-${row.token})`, lineHeight: `var(--leading-${row.token})` }}>
              {row.sample}
            </span>
            <span className={styles.note}>{row.note}</span>
          </li>
        ))}
        <li className={styles.row}>
          <span className={styles.token}>label</span>
          <span className={styles.label}>/ Release · Push mode</span>
          <span className={styles.note}>Eyebrows, statuses, column heads</span>
        </li>
        <li className={styles.row}>
          <span className={styles.token}>mono</span>
          <span className={styles.mono}>sha256:69b668f41fe6 · metal/fra-dc1 · 10:42 UTC</span>
          <span className={styles.note}>Values only. Labels stay in Geist.</span>
        </li>
      </ol>
    </Section>
  );
}
