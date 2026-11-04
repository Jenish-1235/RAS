import type { ReactNode } from "react";
import { Eyebrow } from "./Eyebrow";
import styles from "./Page.module.css";

type PageProps = {
  /** "wide" only for screens that need every column, such as the workloads grid. */
  width?: "narrow" | "wide";
  children: ReactNode;
};

/** The content column every screen sits in. */
export function Page({ width = "narrow", children }: PageProps) {
  return <div className={width === "wide" ? styles.wide : styles.page}>{children}</div>;
}

type PageHeaderProps = {
  eyebrow?: string;
  title: ReactNode;
  /** One line of facts, separated by middle dots. */
  meta?: ReactNode;
  /** The page's actions, right-aligned. At most one primary. */
  actions?: ReactNode;
  /** A link back to where the person came from, shown above the eyebrow. */
  back?: ReactNode;
  /** Sets the browser tab's title, as "documentTitle · RAS". */
  documentTitle?: string;
};

/** The top of every screen: eyebrow, title, one line of meta, and the actions. */
export function PageHeader({ eyebrow, title, meta, actions, back, documentTitle }: PageHeaderProps) {
  return (
    <header className={styles.header}>
      {/* React hoists <title> into the document head. */}
      {documentTitle && <title>{`${documentTitle} · RAS`}</title>}
      {back && <div className={styles.back}>{back}</div>}
      <div className={styles.heading}>
        {eyebrow && <Eyebrow slash>{eyebrow}</Eyebrow>}
        <h1 className={styles.title}>{title}</h1>
        {meta && <p className={styles.meta}>{meta}</p>}
      </div>
      {actions && <div className={styles.actions}>{actions}</div>}
    </header>
  );
}
