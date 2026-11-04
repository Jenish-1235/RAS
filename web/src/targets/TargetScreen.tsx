import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, SearchX } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { disconnectTarget, pauseTarget, resumeTarget, verifyTarget } from "../api/client";
import type { Target } from "../api/contract";
import { queryKeys, useEnvironments, useTarget, useWorkloads } from "../api/queries";
import { placeOf } from "../environments/environment";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { CheckList } from "./CheckList";
import { KindBadge } from "./KindIcon";
import { strategyLabel, targetStatus } from "./target";
import styles from "./TargetScreen.module.css";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/targets">
      <ArrowLeft aria-hidden="true" /> Targets
    </Link>
  </Button>
);

/** One target: whether it can take releases, why not, and what it can do. */
export function TargetScreen() {
  const { kind = "", name = "" } = useParams();
  const id = `${kind}/${name}`;
  const query = useTarget(id);
  const environments = useEnvironments();
  const now = useNow();

  if (query.isError) {
    return (
      <Page>
        <PageHeader back={back} title={name} documentTitle={name} />
        <Notice tone="danger" title="Couldn't load the target" action={<Button onClick={() => void query.refetch()}>Try again</Button>}>
          {query.error.message}
        </Notice>
      </Page>
    );
  }
  if (query.isPending) {
    return (
      <Page>
        <div className={styles.stack} aria-busy="true" aria-label="Loading the target">
          <Skeleton width="30%" height="var(--leading-2xl)" />
          <Skeleton height="var(--space-16)" radius="md" />
        </div>
      </Page>
    );
  }
  const target = query.data;
  if (target === null) {
    return (
      <Page>
        <PageHeader back={back} title={name} documentTitle="Target not found" />
        <EmptyState icon={<SearchX />} title={`There's no target ${name}`}>
          It may have been disconnected. Find it in the list of targets.
        </EmptyState>
      </Page>
    );
  }

  const status = targetStatus[target.status];
  const place = environments.data && placeOf(environments.data, target.id);
  const facts = [target.location, target.lastSeenAt && `seen ${formatRelative(target.lastSeenAt, now)}`].filter(Boolean);

  return (
    <Page>
      <PageHeader
        back={back}
        documentTitle={`${target.name} · Targets`}
        title={target.name}
        meta={
          <span className={styles.meta}>
            <KindBadge kind={target.kind} />
            <span>
              {place && (
                <>
                  <Link to={`/environments/${place.environment.name}`} className={styles.place}>
                    In {place.environment.name}
                    {place.group && `, ${place.group}`}
                  </Link>
                  {" · "}
                </>
              )}
              {facts.join(" · ")}
            </span>
          </span>
        }
        actions={<TargetActions target={target} />}
      />

      <div className={styles.stack}>
        <p className={styles.status}>
          <StatusDot state={status.state} />
          <span className={styles.statusLabel}>{status.label}</span>
          {target.statusReason && <span className={styles.muted}>{target.statusReason}</span>}
        </p>

        {target.checks.length > 0 && (
          <Section title="Checks">
            <Card padding="lg">
              <CheckList checks={target.checks} />
            </Card>
          </Section>
        )}

        {target.capabilities.length > 0 && (
          <Section title="Can run">
            <Card padding="none">
              {target.capabilities.map((c) => (
                <p key={c.strategy} className={styles.row}>
                  <span className={styles.rowName}>{strategyLabel[c.strategy]}</span>
                  <span className={styles.muted}>{c.note ?? "Fully supported."}</span>
                </p>
              ))}
            </Card>
          </Section>
        )}

        <Section title="Running here">
          <RunningHere targetId={target.id} />
        </Section>

        <Section title="Details">
          <dl className={styles.details}>
            <div>
              <dt>Driver</dt>
              <dd>{target.driver}</dd>
            </div>
            <div>
              <dt>Agent</dt>
              <dd>
                {target.agent ? (
                  <span title={formatDayAndClock(target.agent.connectedAt)}>
                    ras-agent {target.agent.version}, connected {formatRelative(target.agent.connectedAt, now)}
                  </span>
                ) : target.kind === "cloudflare" ? (
                  "None: RAS uses the API token"
                ) : (
                  "Not connected yet"
                )}
              </dd>
            </div>
            <div>
              <dt>Target ID</dt>
              <dd className={styles.mono}>{target.id}</dd>
            </div>
            {Object.keys(target.labels).length > 0 && (
              <div>
                <dt>Labels</dt>
                <dd className={styles.labels}>
                  {Object.entries(target.labels).map(([k, v]) => (
                    <Badge key={k}>
                      {k}={v}
                    </Badge>
                  ))}
                </dd>
              </div>
            )}
          </dl>
        </Section>
      </div>
    </Page>
  );
}

/** Only the actions the API allows, each saying what it does to releases. */
function TargetActions({ target }: { target: Target }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const can = (action: Target["availableActions"][number]) => target.availableActions.includes(action);

  function store(next: Target) {
    queryClient.setQueryData(queryKeys.target(target.id), next);
    void queryClient.invalidateQueries({ queryKey: queryKeys.targets, exact: true });
  }

  async function verify() {
    store(await verifyTarget(target.id));
    toast({ title: `${target.name} checked`, tone: "success" });
  }

  return (
    <>
      {can("disconnect") && (
        <ConfirmDialog
          tone="danger"
          title={`Disconnect ${target.name}?`}
          description="RAS forgets this target and releases stop deploying to it. What already runs there keeps running. To connect it again, install the agent with a new token."
          confirmLabel={`Disconnect ${target.name}`}
          onConfirm={async () => {
            await disconnectTarget(target.id);
            void queryClient.invalidateQueries({ queryKey: queryKeys.targets, exact: true });
            toast({ title: `${target.name} disconnected`, tone: "success" });
            void navigate("/targets");
          }}
          trigger={<Button variant="danger">Disconnect</Button>}
        />
      )}
      {can("pause") && (
        <ConfirmDialog
          tone="neutral"
          title={`Pause releases to ${target.name}?`}
          description="Releases skip this target until someone resumes it. What runs there now keeps running."
          confirmLabel="Pause releases"
          onConfirm={async () => store(await pauseTarget(target.id))}
          trigger={<Button>Pause releases</Button>}
        />
      )}
      {can("resume") && (
        <Button
          onClick={async () => {
            store(await resumeTarget(target.id));
            toast({ title: `Releases resume on ${target.name}`, tone: "success" });
          }}
        >
          Resume releases
        </Button>
      )}
      {can("verify") && <Button onClick={() => void verify()}>Check again</Button>}
    </>
  );
}

function RunningHere({ targetId }: { targetId: string }) {
  const workloads = useWorkloads();
  const here = workloads.data?.filter((w) => w.targetId === targetId);

  if (!here) return <Skeleton height="var(--space-12)" radius="md" />;
  if (here.length === 0) return <p className={styles.muted}>Nothing runs here yet.</p>;

  return (
    <Card padding="none">
      {here.map((w) => (
        <p key={w.serviceId} className={styles.row}>
          <span className={styles.rowName}>{w.serviceId}</span>
          <span className={styles.mono}>{w.stable.tag}</span>
        </p>
      ))}
    </Card>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = `section-${title.toLowerCase().replace(/\s+/g, "-")}`;
  return (
    <section aria-labelledby={id} className={styles.section}>
      <h2 id={id} className={styles.heading}>
        {title}
      </h2>
      {children}
    </section>
  );
}
