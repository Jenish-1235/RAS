import type { ReactNode } from "react";
import { Eyebrow } from "./Eyebrow";
import styles from "./Page.module.css";

type PageProps = {
  /** "wide" for screens that need every column, such as the workloads grid. */
  width?: "default" | "wide";
  children: ReactNode;
};

/** The content column every screen sits in. */
export function Page({ width = "default", children }: PageProps) {
  return <div className={width === "wide" ? styles.wide : styles.page}>{children}</div>;
}

type PageHeaderProps = {
  eyebrow: string;
  title: ReactNode;
  /** One line of facts, separated by middle dots. */
  meta?: ReactNode;
  /** The page's actions, right-aligned. At most one primary. */
  actions?: ReactNode;
  /** A link back to where the person came from, shown above the eyebrow. */
  back?: ReactNode;
};

/** The top of every screen: eyebrow, title, one line of meta, and the actions. */
export function PageHeader({ eyebrow, title, meta, actions, back }: PageHeaderProps) {
  return (
    <header className={styles.header}>
      {back && <div className={styles.back}>{back}</div>}
      <div className={styles.heading}>
        <Eyebrow slash>{eyebrow}</Eyebrow>
        <h1 className={styles.title}>{title}</h1>
        {meta && <p className={styles.meta}>{meta}</p>}
      </div>
      {actions && <div className={styles.actions}>{actions}</div>}
    </header>
  );
}
