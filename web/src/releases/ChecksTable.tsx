import type { Check } from "../api/contract";
import { formatLimit, formatMeasure } from "./format";
import styles from "./ChecksTable.module.css";

const resultLabel: Record<Check["result"], string> = { pending: "Measuring", pass: "Pass", fail: "Fail" };

/** The evidence behind a step or gate: the new version against the stable one and the limit. */
export function ChecksTable({ checks, caption }: { checks: Check[]; caption: string }) {
  return (
    <table className={styles.checks}>
      <caption className={styles.caption}>{caption}</caption>
      <thead>
        <tr>
          <th scope="col">Check</th>
          <th scope="col">Stable</th>
          <th scope="col">New</th>
          <th scope="col">Limit</th>
          <th scope="col">Result</th>
        </tr>
      </thead>
      <tbody>
        {checks.map((c) => (
          <tr key={c.name}>
            <th scope="row">{c.name}</th>
            <td>{formatMeasure(c.stable, c.unit)}</td>
            <td>{formatMeasure(c.candidate, c.unit)}</td>
            <td>{formatLimit(c.limit, c.unit)}</td>
            <td className={styles[c.result]}>{resultLabel[c.result]}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
