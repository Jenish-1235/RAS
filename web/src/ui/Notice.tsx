import { CircleCheck, Info, OctagonAlert, TriangleAlert, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./Notice.module.css";

/**
 * info: context to know before acting.
 * success: a situation resolved and nothing is needed.
 * warning: something will need a person soon.
 * danger: something needs a person now. It is the view's one red moment.
 */
export type NoticeTone = "info" | "success" | "warning" | "danger";

type NoticeProps = {
  tone: NoticeTone;
  title: string;
  /** The body: what it means and what to do next. */
  children: ReactNode;
  /** One control that resolves the situation, such as a Button. */
  action?: ReactNode;
};

const icons: Record<NoticeTone, LucideIcon> = {
  info: Info,
  success: CircleCheck,
  warning: TriangleAlert,
  danger: OctagonAlert,
};

/**
 * An inline banner inside a page that stays until the situation it describes changes.
 * For a passing confirmation of something that just happened, use toast() instead.
 */
export function Notice({ tone, title, children, action }: NoticeProps) {
  const Icon = icons[tone];

  return (
    <div role={tone === "danger" ? "alert" : "status"} className={cx(styles.notice, styles[tone])}>
      <Icon className={styles.icon} aria-hidden="true" />
      <div className={styles.content}>
        <p className={styles.title}>{title}</p>
        <div className={styles.body}>{children}</div>
      </div>
      {action && <div className={styles.action}>{action}</div>}
    </div>
  );
}
