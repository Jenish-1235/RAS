import { Check as CheckIcon, LoaderCircle, TriangleAlert, X } from "lucide-react";
import type { TargetCheck } from "../api/contract";
import { cx } from "../lib/cx";
import { CommandBlock } from "./CommandBlock";
import styles from "./CheckList.module.css";

const icons = { pass: CheckIcon, warn: TriangleAlert, fail: X, pending: LoaderCircle } as const;
const words = { pass: "passed", warn: "warning", fail: "failed", pending: "running" } as const;

/** The driver's checks, one per line; a failed or warning check shows its exact fix. */
export function CheckList({ checks }: { checks: TargetCheck[] }) {
  return (
    <ul className={styles.list}>
      {checks.map((check) => {
        const Icon = icons[check.result];
        return (
          <li key={check.name} className={styles.check}>
            <Icon className={cx(styles.icon, styles[check.result])} aria-label={words[check.result]} role="img" />
            <span className={styles.name}>{check.name}</span>
            <span className={styles.detail}>{check.detail}</span>
            {check.fix && check.result !== "pass" && (
              <div className={styles.fix}>
                <CommandBlock command={check.fix} />
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
