import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import type { Workload } from "../api/contract";
import { VersionTag } from "../releases/VersionTag";
import { Status } from "../ui/Status";
import { Tooltip } from "../ui/Tooltip";
// The cell is part of the grid's layout (padding, hover, sticky column), so it shares the screen's stylesheet.
import styles from "./WorkloadsScreen.module.css";

/** One service on one target: the version it runs, and the rollout in flight there, if any. */
export function WorkloadCell({ workload }: { workload: Workload | undefined }) {
  if (!workload) {
    return (
      <td className={styles.cell}>
        <span className={styles.none} aria-hidden="true">
          —
        </span>
        <span className={styles.srOnly}>Not deployed</span>
      </td>
    );
  }

  const { state, stable, candidate } = workload;

  if (state === "unknown") {
    return (
      <td className={styles.cell}>
        <Status size="sm" state="idle" label="Unknown" className={styles.cellStatus} />
      </td>
    );
  }

  if (candidate && (state === "progressing" || state === "paused")) {
    const paused = state === "paused";
    return (
      <LinkedCell releaseId={candidate.releaseId}>
        <VersionTag from={stable.tag} tag={candidate.version.tag} />
        <span className={styles.track} aria-hidden="true">
          <span className={paused ? styles.pausedFill : styles.fill} style={{ width: `${candidate.weight}%` }} />
        </span>
        <Status
          size="sm"
          state={paused ? "warning" : "active"}
          label={paused ? `Paused at ${candidate.weight}%` : `Canary ${candidate.weight}%`}
          className={styles.cellStatus}
        />
      </LinkedCell>
    );
  }

  if (candidate && state === "aborted") {
    return (
      <LinkedCell releaseId={candidate.releaseId}>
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
    <td className={styles.cell}>
      <Tooltip content={<span className={styles.digest}>{stable.digest}</span>}>
        {/* Focusable so keyboard users can read the digest too. */}
        <span className={styles.steady} tabIndex={0}>
          <VersionTag tag={stable.tag} />
        </span>
      </Tooltip>
    </td>
  );
}

function LinkedCell({ releaseId, children }: { releaseId: string; children: ReactNode }) {
  return (
    <td className={styles.linked}>
      <Link to={`/releases/${releaseId}`} className={styles.cellLink}>
        {children}
        <ChevronRight className={styles.chevron} aria-hidden="true" />
      </Link>
    </td>
  );
}
