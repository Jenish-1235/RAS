import { Boxes, Server } from "lucide-react";
import { Link } from "react-router";
import type { Target } from "../api/contract";
import { useServices, useTargets, useWorkloads, useWorkspace } from "../api/queries";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { PageHeader, Page } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import { StatusDot } from "../ui/StatusDot";
import { WorkloadCell } from "./WorkloadCell";
import styles from "./WorkloadsScreen.module.css";

const modes = { push: "Push", gitops: "GitOps" } as const;

const notReady = { "argo-rollouts-missing": "Argo Rollouts missing", unreachable: "Unreachable" } as const;

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

/** Ring 0 first, so columns read in the order a release reaches them. Targets without a ring go last. */
function byRingThenName(a: Target, b: Target): number {
  const ring = (t: Target) => (t.labels.ring === undefined ? Infinity : Number(t.labels.ring));
  return ring(a) - ring(b) || a.name.localeCompare(b.name);
}

/** What's live where: every service's version on every target, with the rollouts in flight. */
export function WorkloadsScreen() {
  const workspace = useWorkspace();
  const services = useServices();
  const targets = useTargets();
  const workloads = useWorkloads();

  const eyebrow = workspace.data?.environment ?? "Workloads";
  const title = "What's live where";

  const failed = [services, targets, workloads].filter((q) => q.isError);
  if (failed.length > 0) {
    return (
      <Page width="wide">
        <PageHeader eyebrow={eyebrow} title={title} />
        <Notice
          tone="danger"
          title="Couldn't load what's live where"
          action={
            <Button variant="secondary" onClick={() => failed.forEach((q) => void q.refetch())}>
              Try again
            </Button>
          }
        >
          {failed[0].error?.message} Check that ras server is reachable, then try again.
        </Notice>
      </Page>
    );
  }

  if (!services.data || !targets.data || !workloads.data) {
    return (
      <Page width="wide">
        <PageHeader eyebrow={eyebrow} title={title} meta={<Skeleton width="240px" height="12px" />} />
        <GridSkeleton />
      </Page>
    );
  }

  const columns = [...targets.data].sort(byRingThenName);
  const cells = new Map(workloads.data.map((w) => [`${w.serviceId} ${w.targetId}`, w]));
  const rolling = workloads.data.filter((w) => w.state === "progressing" || w.state === "paused").length;
  const meta = `${plural(services.data.length, "service")} · ${plural(columns.length, "target")} · ${rolling} rolling out`;

  return (
    <Page width="wide">
      <PageHeader eyebrow={eyebrow} title={title} meta={meta} />
      {services.data.length === 0 ? (
        <Card padding="none">
          <EmptyState icon={<Boxes />} title="No services yet">
            Add a release.ras.yaml to a repo and run ras apply. Each service shows up here with the version it runs on
            every target.
          </EmptyState>
        </Card>
      ) : columns.length === 0 ? (
        <Card padding="none">
          <EmptyState
            icon={<Server />}
            title="No targets yet"
            action={
              <Button asChild variant="secondary">
                <Link to="/targets">Go to targets</Link>
              </Button>
            }
          >
            Connect a Kubernetes cluster running Argo Rollouts. Its column appears here with what each service runs on
            it.
          </EmptyState>
        </Card>
      ) : (
        <>
          <Card padding="none" className={styles.card}>
            <div className={styles.scroller}>
              <table className={styles.grid}>
                <caption className={styles.srOnly}>The version each service runs on each target</caption>
                <thead>
                  <tr>
                    <th scope="col" className={styles.corner}>
                      <Eyebrow>Service</Eyebrow>
                    </th>
                    {columns.map((target) => (
                      <TargetHeader key={target.id} target={target} />
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {services.data.map((service) => {
                    const row = workloads.data.filter((w) => w.serviceId === service.id);
                    return (
                      <tr key={service.id}>
                        <th scope="row" className={styles.service}>
                          <span className={styles.serviceId}>{service.id}</span>
                          {row[0] && <span className={styles.mode}>{modes[row[0].mode]}</span>}
                        </th>
                        {columns.map((target) => (
                          <WorkloadCell key={target.id} workload={cells.get(`${service.id} ${target.id}`)} />
                        ))}
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </Card>
          <Legend />
        </>
      )}
    </Page>
  );
}

function TargetHeader({ target }: { target: Target }) {
  const { readiness, labels } = target;
  return (
    <th scope="col" className={styles.target}>
      {labels.ring !== undefined && <Eyebrow>Ring {labels.ring}</Eyebrow>}
      <span className={styles.targetName}>{target.name}</span>
      <span className={styles.provider}>
        {target.provider.toUpperCase()} · {target.region}
      </span>
      {readiness.status !== "ready" && (
        <Status
          size="sm"
          state="danger"
          label={notReady[readiness.status]}
          detail={
            <Link to="/targets" className={styles.fix}>
              How to fix
            </Link>
          }
          className={styles.targetStatus}
        />
      )}
    </th>
  );
}

function Legend() {
  return (
    <ul className={styles.legend} aria-label="What the cells show">
      <li>
        Version only: steady
      </li>
      <li>
        <StatusDot state="active" /> Rolling out, bar shows traffic on the new version
      </li>
      <li>
        <StatusDot state="warning" /> Paused
      </li>
      <li>
        <StatusDot state="danger" /> Aborted, back on stable
      </li>
      <li>
        <StatusDot state="idle" /> Unknown
      </li>
      <li>
        <span className={styles.legendNone} aria-hidden="true">
          —
        </span>{" "}
        Not deployed
      </li>
    </ul>
  );
}

const skeletonColumns = [1, 2, 3, 4, 5];
const skeletonRows = [1, 2, 3, 4];

function GridSkeleton() {
  return (
    <Card padding="none" className={styles.card} role="group" aria-busy="true" aria-label="Loading workloads">
      <div className={styles.scroller}>
        <table className={styles.grid} aria-hidden="true">
          <thead>
            <tr>
              <th className={styles.corner}>
                <Skeleton width="56px" height="10px" />
              </th>
              {skeletonColumns.map((column) => (
                <th key={column} className={styles.target}>
                  <div className={styles.stack}>
                    <Skeleton width="44px" height="10px" />
                    <Skeleton width="96px" height="14px" />
                    <Skeleton width="112px" height="10px" />
                  </div>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {skeletonRows.map((row) => (
              <tr key={row}>
                <th className={styles.service}>
                  <div className={styles.stack}>
                    <Skeleton width="104px" height="14px" />
                    <Skeleton width="40px" height="10px" />
                  </div>
                </th>
                {skeletonColumns.map((column) => (
                  <td key={column} className={styles.cell}>
                    <Skeleton width="56px" height="14px" />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}
