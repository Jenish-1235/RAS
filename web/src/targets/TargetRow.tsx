import type { Provider, Target } from "../api/contract";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Badge } from "../ui/Badge";
import { Status } from "../ui/Status";
// The rows share their column grid with the screen's header and loading rows, so they share its stylesheet.
import styles from "./TargetsScreen.module.css";

export const providerNames: Record<Provider, string> = {
  aws: "AWS",
  gcp: "GCP",
  azure: "Azure",
  "on-prem": "On-prem",
};

const connectionNames: Record<Target["connection"], string> = {
  "in-cluster": "In-cluster service account",
  kubeconfig: "Kubeconfig secret",
};

const readinessStatus = {
  ready: { state: "success", label: "Ready" },
  "argo-rollouts-missing": { state: "danger", label: "Argo Rollouts missing" },
  unreachable: { state: "danger", label: "Unreachable" },
} as const;

type TargetRowProps = {
  target: Target;
  workloadCount: number;
};

/** One target as a divided row: who it is, where it runs, how RAS reaches it, and when RAS last heard from it. */
export function TargetRow({ target, workloadCount }: TargetRowProps) {
  const now = useNow();
  const labels = Object.entries(target.labels);

  return (
    <li className={styles.row}>
      <div className={styles.identity}>
        <span className={styles.name}>{target.name}</span>
        <Status size="sm" {...readinessStatus[target.readiness.status]} />
      </div>
      <dl className={styles.facts}>
        <div className={styles.location}>
          <dt className={styles.term}>Location</dt>
          <dd>
            {providerNames[target.provider]} · <span className={styles.mono}>{target.region}</span>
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
          <dd className={styles.mono}>{workloadCount}</dd>
        </div>
        <div>
          <dt className={styles.term}>Last seen</dt>
          <dd>
            <time className={styles.mono} dateTime={target.lastSeenAt} title={formatDayAndClock(target.lastSeenAt)}>
              {formatRelative(target.lastSeenAt, now)}
            </time>
          </dd>
        </div>
      </dl>
    </li>
  );
}
