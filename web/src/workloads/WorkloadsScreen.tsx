import { listServices, listTargets, listWorkloads } from "../api/client";
import type { ReleaseMode, Service, Target, Workload } from "../api/contract";
import { useLoad } from "../api/useLoad";
import { Loaded } from "../ui/Loaded";
import { PageHeader } from "../ui/PageHeader";
import { StatusBadge } from "../ui/StatusBadge";
import { VersionTag } from "../ui/VersionTag";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import styles from "./WorkloadsScreen.module.css";

const loadGrid = () => Promise.all([listServices(), listTargets(), listWorkloads()]);

const modeLabel: Record<ReleaseMode, string> = { push: "Push", gitops: "GitOps" };

export function WorkloadsScreen() {
  const state = useLoad(loadGrid);

  return (
    <section className={styles.screen} aria-labelledby="workloads-title">
      <PageHeader
        id="workloads-title"
        title="What's live where"
        lead="Every service on every target, and what's moving right now."
      />
      <Loaded state={state} what="workloads">
        {([services, targets, workloads]) => (
          <div className={styles.panel}>
            <table className={styles.grid}>
              <thead>
                <tr>
                  <th scope="col">Service</th>
                  {targets.map((t) => (
                    <th scope="col" key={t.id}>
                      <TargetHeader target={t} />
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {services.map((s) => (
                  <ServiceRow key={s.id} service={s} targets={targets} workloads={workloads} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Loaded>
    </section>
  );
}

function TargetHeader({ target }: { target: Target }) {
  return (
    <div className={styles.target}>
      <span className={styles.targetName}>{target.name}</span>
      <span className={styles.meta}>
        {target.provider.toUpperCase()} · {target.region}
      </span>
      {target.readiness.status === "argo-rollouts-missing" && <StatusBadge tone="attention" label="Argo Rollouts missing" />}
      {target.readiness.status === "unreachable" && <StatusBadge tone="attention" label="Unreachable" />}
    </div>
  );
}

type ServiceRowProps = {
  service: Service;
  targets: Target[];
  workloads: Workload[];
};

function ServiceRow({ service, targets, workloads }: ServiceRowProps) {
  const own = workloads.filter((w) => w.serviceId === service.id);
  const mode = own[0]?.mode;

  return (
    <tr>
      <th scope="row">
        <span className={styles.service}>{service.id}</span>
        {mode && <span className={styles.meta}>{modeLabel[mode]}</span>}
      </th>
      {targets.map((t) => {
        const workload = own.find((w) => w.targetId === t.id);
        return <td key={t.id}>{workload ? <WorkloadCell workload={workload} /> : <NotDeployed />}</td>;
      })}
    </tr>
  );
}

function WorkloadCell({ workload }: { workload: Workload }) {
  const { stable, candidate, state } = workload;

  if (state === "aborted" && candidate) {
    return (
      <div className={styles.cell}>
        <VersionTag version={stable} />
        <StatusBadge tone="attention" label={`${candidate.version.tag} aborted`} />
      </div>
    );
  }
  if (candidate) {
    return (
      <div className={styles.cell}>
        <span className={styles.versions}>
          <VersionTag version={stable} /> → <VersionTag version={candidate.version} />
        </span>
        <span className={styles.weight} role="img" aria-label={`${candidate.weight}% of traffic on ${candidate.version.tag}`}>
          <span className={styles.weightFill} style={{ width: `${candidate.weight}%` }} />
        </span>
        <StatusBadge tone="active" label={state === "paused" ? "Paused" : `Canary ${candidate.weight}%`} />
      </div>
    );
  }
  if (state === "unknown") {
    return <StatusBadge tone="muted" label="Unknown" />;
  }
  return <VersionTag version={stable} />;
}

function NotDeployed() {
  return (
    <span className={styles.empty}>
      <span aria-hidden="true">—</span>
      <VisuallyHidden>Not deployed</VisuallyHidden>
    </span>
  );
}
