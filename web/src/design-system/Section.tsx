import type { ReactNode } from "react";
import styles from "./Section.module.css";

type SectionProps = {
  id: string;
  number: number;
  title: string;
  /** One sentence: the rule a reader should remember about this part of the system. */
  rule: string;
  children: ReactNode;
};

/** One numbered section of the design system page. */
export function Section({ id, number, title, rule, children }: SectionProps) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className={styles.section}>
      <header className={styles.header}>
        <p className={styles.eyebrow}>
          <span className={styles.slash} aria-hidden="true">
            /
          </span>{" "}
          {String(number).padStart(2, "0")}
        </p>
        <h2 id={`${id}-title`} className={styles.title}>
          {title}
        </h2>
        <p className={styles.rule}>{rule}</p>
      </header>
      {children}
    </section>
  );
}

type SpecimenProps = {
  label: string;
  children: ReactNode;
};

/** A labelled row of examples inside a section. */
export function Specimen({ label, children }: SpecimenProps) {
  return (
    <div className={styles.specimen}>
      <p className={styles.specimenLabel}>{label}</p>
      <div className={styles.specimenBody}>{children}</div>
    </div>
  );
}
