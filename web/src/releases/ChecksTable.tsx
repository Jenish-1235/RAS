import type { Check } from "../api/contract";
import { Eyebrow } from "../ui/Eyebrow";
import { Status } from "../ui/Status";
import type { StatusDotState } from "../ui/StatusDot";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import { formatIncrease, formatLimit, formatMeasure } from "./release";
import styles from "./ChecksTable.module.css";

const results: Record<Check["result"], { state: StatusDotState; label: string }> = {
  pass: { state: "success", label: "Passed" },
  fail: { state: "danger", label: "Failed" },
  pending: { state: "active", label: "Measuring" },
};

const columns = ["Check", "Stable", "New", "Limit", "Result"];

type ChecksTableProps = {
  checks: Check[];
  /** What was measured, and where: "ring-1 · eu-west-1 · canary 50%". */
  caption?: string;
};

function Measure({ value, unit }: { value: number | null; unit: string }) {
  if (value === null) {
    return (
      <>
        <span aria-hidden="true">—</span>
        <VisuallyHidden>not measured yet</VisuallyHidden>
      </>
    );
  }
  return <>{formatMeasure(value, unit)}</>;
}

/** The evidence for a step or gate: each check's stable and new values against its limit. Narrow, each check stacks into two lines. */
export function ChecksTable({ checks, caption }: ChecksTableProps) {
  return (
    <div className={styles.checks}>
      <table className={styles.table}>
        {caption && <caption className={styles.caption}>{caption}</caption>}
        <thead>
          <tr>
            {columns.map((column) => (
              <th key={column} scope="col" className={styles[column.toLowerCase()]}>
                <Eyebrow>{column}</Eyebrow>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {checks.length === 0 && (
            <tr>
              <td colSpan={columns.length} className={styles.none}>
                No measurements yet.
              </td>
            </tr>
          )}
          {checks.map((check) => {
            const result = results[check.result];
            const increase = formatIncrease(check);
            return (
              <tr key={check.name} className={check.result === "fail" ? styles.failed : undefined}>
                <th scope="row" className={styles.check}>
                  {check.name}
                </th>
                <td className={styles.stable}>
                  <Measure value={check.stable} unit={check.unit} />
                </td>
                <td className={styles.new}>
                  <Measure value={check.candidate} unit={check.unit} />
                  {increase && <span className={styles.increase}> {increase}</span>}
                </td>
                <td className={styles.limit}>{formatLimit(check)}</td>
                <td className={styles.result}>
                  <Status size="sm" state={result.state} label={result.label} className={styles.resultStatus} />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
