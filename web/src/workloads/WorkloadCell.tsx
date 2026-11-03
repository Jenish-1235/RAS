import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import type { Workload } from "../api/contract";
import { VersionTag } from "../releases/VersionTag";
import { Status } from "../ui/Status";
import { Tooltip } from "../ui/Tooltip";
// The cell is part of the grid's layout (padding, hover, sticky column), so it shares the screen's stylesheet.
import styles from "./WorkloadsScreen.module.css";

type WorkloadCellProps = {
  workload: Workload | undefined;
  /** A table cell in the matrix, a div in the narrow layout's service cards. */
  as?: "td" | "div";
  /** The target, shown above the content in the narrow layout where there is no column header. */
  label?: ReactNode;
};

/** One service on one target: the version it runs, and the rollout in flight there, if any. */
export function WorkloadCell({
  workload,
  as: Tag = "td",
  label,
}: WorkloadCellProps) {
  if (!workload) {
    return (
      <Tag className={styles.cell}>
        {label}
        <span className={styles.none} aria-hidden="true">
          —
        </span>
        <span className={styles.srOnly}>Not deployed</span>
      </Tag>
    );
  }

  const { state, stable, candidate } = workload;

  if (state === "unknown") {
    return (
      <Tag className={styles.cell}>
        {label}
        <Status
          size="sm"
          state="idle"
          label="Unknown"
          className={styles.cellStatus}
        />
      </Tag>
    );
  }

  if (candidate && (state === "progressing" || state === "paused")) {
    const paused = state === "paused";
    return (
      <LinkedCell as={Tag} label={label} releaseId={candidate.releaseId}>
        <VersionTag from={stable.tag} tag={candidate.version.tag} />
        <span className={styles.track} aria-hidden="true">
          <span
            className={paused ? styles.pausedFill : styles.fill}
            style={{ width: `${candidate.weight}%` }}
          />
        </span>
        <Status
          size="sm"
          state={paused ? "warning" : "active"}
          label={
            paused
              ? `Paused at ${candidate.weight}%`
              : `Canary ${candidate.weight}%`
          }
          className={styles.cellStatus}
        />
      </LinkedCell>
    );
  }

  if (candidate && state === "aborted") {
    return (
      <LinkedCell as={Tag} label={label} releaseId={candidate.releaseId}>
        <VersionTag tag={stable.tag} />
        <Status
          size="sm"
          state="danger"
          label={`${candidate.version.tag} aborted`}
          className={styles.cellStatus}
        />
      </LinkedCell>
    );
  }

  return (
    <Tag className={styles.cell}>
      {label}
      <Tooltip content={<span className={styles.digest}>{stable.digest}</span>}>
        {/* Focusable so keyboard users can read the digest too. */}
        <span className={styles.steady} tabIndex={0}>
          <VersionTag tag={stable.tag} />
        </span>
      </Tooltip>
    </Tag>
  );
}

type LinkedCellProps = {
  as: "td" | "div";
  label: ReactNode;
  releaseId: string;
  children: ReactNode;
};

function LinkedCell({ as: Tag, label, releaseId, children }: LinkedCellProps) {
  return (
    <Tag className={styles.linked}>
      <Link to={`/releases/${releaseId}`} className={styles.cellLink}>
        {label}
        {children}
        <ChevronRight className={styles.chevron} aria-hidden="true" />
      </Link>
    </Tag>
  );
}
