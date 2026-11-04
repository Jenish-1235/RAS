import { Link } from "react-router";
import type { Environment, Release, Target, Workload } from "../api/contract";
import { useEnvironments, useReleases, useServices, useTargets, useWorkloads } from "../api/queries";
import { cx } from "../lib/cx";
import { isRolledBack } from "../releases/release";
import { KindIcon } from "../targets/KindIcon";
import { kindLabel, targetStatus } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import styles from "./WorkloadsScreen.module.css";

/** The newest version each service is meant to run: its latest release that wasn't rolled back. */
function newestVersions(releases: Release[]): Map<string, string> {
  const newest = new Map<string, string>();
  for (const release of releases) {
    if (!newest.has(release.serviceId) && !isRolledBack(release)) newest.set(release.serviceId, release.version.tag);
  }
  return newest;
}

/**
 * Columns in promotion order: each environment's rings, then targets that run
 * something but aren't in an environment yet.
 */
function columnGroups(environments: Environment[], targets: Target[], workloads: Workload[]): { label: string; targets: Target[] }[] {
  const byId = new Map(targets.map((t) => [t.id, t]));
  const groups = environments.flatMap((env) =>
    env.groups.map((g) => ({
      label: env.groups.length > 1 ? `${env.name} · ${g.name}` : env.name,
      targets: g.targetIds.map((id) => byId.get(id)).filter((t): t is Target => t !== undefined),
    })),
  );
  const placed = new Set(groups.flatMap((g) => g.targets.map((t) => t.id)));
  const running = new Set(workloads.map((w) => w.targetId));
  const loose = targets.filter((t) => !placed.has(t.id) && running.has(t.id));
  return [...groups, { label: "Not in an environment", targets: loose }].filter((g) => g.targets.length > 0);
}

/** Which version of each service runs on each target. Anything behind the newest release is dimmed. */
export function WorkloadsScreen() {
  const services = useServices();
  const targets = useTargets();
  const environments = useEnvironments();
  const workloads = useWorkloads();
  const releases = useReleases();

  const failed = [services, targets, environments, workloads].find((q) => q.isError);
  if (failed) {
    return (
      <Page width="wide">
        <PageHeader title="Workloads" documentTitle="Workloads" />
        <Notice tone="danger" title="Couldn't load workloads" action={<Button onClick={() => void failed.refetch()}>Try again</Button>}>
          {failed.error?.message}
        </Notice>
      </Page>
    );
  }

  if (!services.data || !targets.data || !environments.data || !workloads.data) {
    return (
      <Page width="wide">
        <PageHeader title="Workloads" documentTitle="Workloads" />
        <Skeleton height="var(--space-16)" radius="md" />
      </Page>
    );
  }

  const groups = columnGroups(environments.data, targets.data, workloads.data);
  const columns = groups.flatMap((g) => g.targets);
  const cells = new Map(workloads.data.map((w) => [`${w.serviceId} ${w.targetId}`, w]));
  const newest = newestVersions(releases.data ?? []);
  const kinds = [...new Set(columns.map((t) => t.kind))];

  return (
    <Page width="wide">
      <PageHeader title="Workloads" meta="Which version runs where. Dimmed versions are behind the newest release." documentTitle="Workloads" />

      <Card padding="none" className={styles.grid}>
        <table className={styles.table}>
          <thead>
            <tr>
              <th scope="col" rowSpan={2} className={styles.corner}>
                Service
              </th>
              {groups.map((group) => (
                <th key={group.label} scope="colgroup" colSpan={group.targets.length} className={styles.group}>
                  {group.label}
                </th>
              ))}
            </tr>
            <tr>
              {columns.map((target) => (
                <th key={target.id} scope="col" className={styles.target} title={`${kindLabel[target.kind]} · ${target.location}`}>
                  <span className={styles.targetName}>
                    <KindIcon kind={target.kind} className={styles.kind} />
                    {target.name}
                    {target.status !== "ready" && <StatusDot state={targetStatus[target.status].state} />}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {services.data.map((service) => (
              <tr key={service.id}>
                <th scope="row" className={styles.service}>
                  {service.id}
                </th>
                {columns.map((target) => (
                  <td key={target.id}>
                    <Cell workload={cells.get(`${service.id} ${target.id}`)} newest={newest.get(service.id)} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </Card>

      <p className={styles.legend}>
        {kinds.map((kind) => (
          <span key={kind} className={styles.targetName}>
            <KindIcon kind={kind} className={styles.kind} />
            {kindLabel[kind]}
          </span>
        ))}
      </p>

      <div className={styles.phone}>
        {services.data.map((service) => (
          <Card key={service.id} padding="none">
            <p className={styles.phoneService}>{service.id}</p>
            {columns
              .filter((t) => cells.has(`${service.id} ${t.id}`))
              .map((target) => (
                <p key={target.id} className={styles.phoneRow}>
                  <span className={styles.targetName}>
                    <KindIcon kind={target.kind} className={styles.kind} />
                    {target.name}
                  </span>
                  <Cell workload={cells.get(`${service.id} ${target.id}`)} newest={newest.get(service.id)} />
                </p>
              ))}
          </Card>
        ))}
      </div>
    </Page>
  );
}

/** One version in one place. Rolling and aborted cells link to their release. */
function Cell({ workload, newest }: { workload: Workload | undefined; newest: string | undefined }) {
  if (!workload) {
    return (
      <span className={styles.none} aria-label="Not deployed">
        —
      </span>
    );
  }

  const { stable, candidate, state } = workload;
  if (candidate && (state === "progressing" || state === "paused")) {
    return (
      <Link to={`/releases/${candidate.releaseId}`} className={styles.version}>
        {candidate.version.tag}
        <span className={styles.weight}>{state === "paused" ? "paused" : `${candidate.weight}%`}</span>
      </Link>
    );
  }
  if (candidate && state === "aborted") {
    return (
      <Link to={`/releases/${candidate.releaseId}`} className={styles.version} title={`${candidate.version.tag} was rolled back`}>
        <StatusDot state="danger" />
        {stable.tag}
      </Link>
    );
  }
  return (
    <span className={cx(styles.version, newest !== undefined && stable.tag !== newest && styles.behind)} title={stable.digest}>
      {stable.tag}
    </span>
  );
}
