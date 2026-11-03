import type { Target } from "../api/contract";
import { cx } from "../lib/cx";
import { formatDayAndClock, formatRelative, providerName } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Badge } from "../ui/Badge";
import { Status } from "../ui/Status";
import { readinessStatus } from "./target";
// The rows share their column grid with the screen's header and loading rows, so they share its stylesheet.
import styles from "./TargetsScreen.module.css";

const connectionNames: Record<Target["connection"], string> = {
  "in-cluster": "In-cluster service account",
  kubeconfig: "Kubeconfig secret",
};

type TargetRowProps = {
  target: Target;
  /** Undefined when the workloads couldn't be read. */
  workloadCount?: number;
};

/** One target as a divided row: who it is, where it runs, how RAS reaches it, and when RAS last heard from it. */
export function TargetRow({ target, workloadCount }: TargetRowProps) {
  const now = useNow();
  const labels = Object.entries(target.labels);
  const ready = target.readiness.status === "ready";
  const lastSeen = (
    <time className={styles.mono} dateTime={target.lastSeenAt} title={formatDayAndClock(target.lastSeenAt)}>
      {formatRelative(target.lastSeenAt, now)}
    </time>
  );

  return (
    <li className={cx(styles.row, ready && styles.ready)}>
      {/* A ready target needs nothing from anyone, so on narrow widths it shrinks to this block in place of the full facts. */}
      {ready && (
        <div className={styles.compact}>
          <div className={styles.compactHead}>
            <span className={styles.name}>{target.name}</span>
            <Status size="sm" {...readinessStatus.ready} />
          </div>
          <p className={styles.compactFacts}>
            {providerName(target.provider)} · <span className={styles.mono}>{target.region}</span>
            {target.argoRolloutsVersion && (
              <>
                {" "}
                · Argo Rollouts <span className={styles.mono}>{target.argoRolloutsVersion}</span>
              </>
            )}{" "}
            · seen {lastSeen}
          </p>
        </div>
      )}
      <div className={styles.identity}>
        <span className={styles.name}>{target.name}</span>
        <Status size="sm" {...readinessStatus[target.readiness.status]} />
      </div>
      <dl className={styles.facts}>
        <div className={styles.location}>
          <dt className={styles.term}>Location</dt>
          <dd>
            {providerName(target.provider)} · <span className={styles.mono}>{target.region}</span>
            {target.zone && (
              <>
                {" "}
                · <span className={styles.mono}>{target.zone}</span>
              </>
            )}
            {labels.length > 0 && (
              <span className={styles.labels}>
                {labels.map(([key, value]) => (
                  <Badge key={key} className={styles.label}>
                    {key}: {value}
                  </Badge>
                ))}
              </span>
            )}
          </dd>
        </div>
        <div>
          <dt className={styles.term}>Connection</dt>
          <dd>{connectionNames[target.connection]}</dd>
        </div>
        <div>
          <dt className={styles.term}>Argo Rollouts</dt>
          <dd>
            {target.argoRolloutsVersion ? (
              <span className={styles.mono}>{target.argoRolloutsVersion}</span>
            ) : (
              "Not installed"
            )}
          </dd>
        </div>
        <div>
          <dt className={styles.term}>Workloads</dt>
          <dd className={styles.mono}>{workloadCount ?? "—"}</dd>
        </div>
        <div>
          <dt className={styles.term}>Last seen</dt>
          <dd>{lastSeen}</dd>
        </div>
      </dl>
    </li>
  );
}
