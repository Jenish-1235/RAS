import { useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowLeft, ExternalLink, SearchX } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Link, useParams } from "react-router";
import { placeService } from "../api/client";
import type { Environment, Release, Service, ServiceVersion, Target, Workload } from "../api/contract";
import { queryKeys, useEnvironments, useReleases, useService, useTargets, useVersions, useWorkloads } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { cx } from "../lib/cx";
import { useNow } from "../lib/useNow";
import { statusOf } from "../releases/release";
import { targetStatus } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTrigger } from "../ui/Dialog";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { PlacementPicker } from "./PlacementPicker";
import { checkSource, gateText, latestRelease, reach, rolloutText, type Stage, stagesOf, workloadLabel } from "./service";
import { WorkloadBadge } from "./WorkloadBadge";
import styles from "./ServiceScreen.module.css";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/services">
      <ArrowLeft aria-hidden="true" /> Services
    </Link>
  </Button>
);

/** One service: what its release is doing, where it runs along its path, its versions, and where its config comes from. */
export function ServiceScreen() {
  const { id = "" } = useParams();
  const service = useService(id);
  const environments = useEnvironments();
  const targets = useTargets();
  const releases = useReleases();
  const workloads = useWorkloads();
  const now = useNow();

  if (service.isError) {
    return (
      <Page>
        <PageHeader back={back} title={id} documentTitle={`${id} · Services`} />
        <Notice tone="danger" title="Couldn't load this service" action={<Button onClick={() => void service.refetch()}>Try again</Button>}>
          {service.error.message}
        </Notice>
      </Page>
    );
  }
  if (service.data === undefined || !environments.data || !targets.data) {
    return (
      <Page>
        <PageHeader back={back} title={id} documentTitle={`${id} · Services`} />
        <Skeleton height="var(--space-16)" radius="md" />
      </Page>
    );
  }
  if (service.data === null) {
    return (
      <Page>
        <PageHeader back={back} title={id} documentTitle="Service not found" />
        <EmptyState icon={<SearchX />} title={`There's no service ${id}`}>
          Find it in the list of services.
        </EmptyState>
      </Page>
    );
  }

  const svc = service.data;

  const latest = latestRelease(svc, releases.data ?? []);
  const stages = stagesOf(svc, environments.data);
  const running = workloads.data ?? [];

  return (
    <Page>
      <PageHeader
        back={back}
        documentTitle={`${svc.id} · Services`}
        title={svc.id}
        meta={
          <span className={styles.meta}>
            <WorkloadBadge runs={svc.runs} />
            <span>
              <a href={svc.repo.url} target="_blank" rel="noreferrer" className={styles.link}>
                {svc.repo.name}
              </a>
              {svc.repo.path !== "/" && ` ${svc.repo.path}`}
              {svc.owner && ` · ${svc.owner}`}
              {svc.releaseOn === "push" ? " · releases every push to main" : " · releases when someone starts one"}
            </span>
          </span>
        }
        actions={
          svc.availableActions.includes("place") && (
            <PlacementDialog service={svc} environments={environments.data} targets={targets.data} />
          )
        }
      />

      <div className={styles.stack}>
        <StatusLine service={svc} latest={latest} />

        {svc.rejected && (
          <Notice tone="warning" title={`RAS didn't apply the newest release.ras.yaml (${svc.rejected.commit})`}>
            {svc.rejected.reason} Until it's fixed, RAS keeps using {svc.sync?.commit ?? "the last good file"}.
          </Notice>
        )}

        <Section title="Path">
          <ol className={styles.path}>
            {stages.map((stage) => (
              <li key={stage.label} className={styles.pathItem}>
                {stage.gatesBefore.length > 0 && (
                  <p className={styles.gates}>
                    <ArrowDown aria-hidden="true" className={styles.gateIcon} />
                    {stage.gatesBefore.map((gate, i) => (
                      <span key={gateText(gate)} className={styles.gate}>
                        {i > 0 && <span className={styles.ruleOf}>· </span>}
                        {gateText(gate)}
                        {gate.from === "environment" && <span className={styles.ruleOf}> ({stage.environment}'s rule)</span>}
                      </span>
                    ))}
                  </p>
                )}
                <StageCard stage={stage} targets={targets.data} workloads={running} service={svc} />
              </li>
            ))}
          </ol>
        </Section>

        <Section title="Versions">
          <Versions service={svc} stages={stages} releases={releases.data ?? []} now={now} />
        </Section>

        <p className={styles.source}>
          {svc.sync ? (
            <>
              From {svc.sync.file} at <span className={styles.mono}>{svc.sync.commit}</span> · synced{" "}
              <time dateTime={svc.sync.at} title={formatDayAndClock(svc.sync.at)}>
                {formatRelative(svc.sync.at, now)}
              </time>{" "}
              by {svc.sync.by.name} ·{" "}
              <a href={svc.sync.fileUrl} target="_blank" rel="noreferrer" className={styles.link}>
                View file <ExternalLink aria-hidden="true" className={styles.linkIcon} />
              </a>
            </>
          ) : (
            `Waiting for release.ras.yaml from ${svc.repo.name}, ${svc.connection === "gitlab" ? "through GitLab" : "through CI"}.`
          )}
        </p>
      </div>
    </Page>
  );
}

/** The answer first: what the service's release is doing now. */
function StatusLine({ service, latest }: { service: Service; latest: Release | undefined }) {
  if (service.status === "waiting-for-sync") {
    return (
      <p className={styles.status}>
        <StatusDot state="idle" />
        <span className={styles.statusLabel}>Waiting for the first sync</span>
        <span className={styles.muted}>RAS reads release.ras.yaml once it's committed{service.connection === "ci" ? " and CI runs ras sync" : ""}.</span>
      </p>
    );
  }
  if (!latest) {
    return (
      <p className={styles.status}>
        <StatusDot state="idle" />
        <span className={styles.statusLabel}>Not released yet</span>
      </p>
    );
  }
  const status = statusOf(latest);
  return (
    <p className={styles.status}>
      <StatusDot state={status.state} />
      <span className={styles.statusLabel}>
        {latest.version.tag} · {status.label}
      </span>
      {status.detail && <span className={styles.muted}>{status.detail}</span>}
      <Link to={`/releases/${latest.id}`} className={styles.link}>
        {latest.id}
      </Link>
    </p>
  );
}

/** One stage of the path: how it rolls out, what it watches, and the version on each target it's placed on. */
function StageCard({ stage, targets, workloads, service }: { stage: Stage; targets: Target[]; workloads: Workload[]; service: Service }) {
  const byId = new Map(targets.map((t) => [t.id, t]));
  const members = stage.env.groups.find((g) => (stage.group ?? stage.env.name) === g.name)?.targetIds ?? [];
  const canRun = members.some((id) => byId.get(id)?.runs.includes(service.runs));

  return (
    <Card padding="none">
      <div className={styles.stageHead}>
        <span className={styles.stageName}>{stage.label}</span>
        <span className={styles.rollout}>
          {rolloutText(stage.rollout)}
          {stage.rolloutFrom === "default" && <span className={styles.ruleOf}> · default</span>}
        </span>
      </div>
      {stage.checks.length > 0 && (
        <p className={styles.checks}>
          Watching{" "}
          {stage.checks.map((check, i) => (
            <span key={check.name} title={check.query ?? undefined}>
              {i > 0 && " · "}
              <span className={styles.check}>
                {check.name} {check.limit}
              </span>{" "}
              <span className={styles.ruleOf}>({checkSource[check.source]})</span>
            </span>
          ))}
        </p>
      )}
      {stage.targetIds.length === 0 ? (
        <p className={styles.empty}>{canRun ? "Not placed here" : `Nothing here can run a ${workloadLabel[service.runs]}`}</p>
      ) : (
        stage.targetIds.map((id) => {
          const target = byId.get(id);
          const workload = workloads.find((w) => w.serviceId === service.id && w.targetId === id);
          const status = target && targetStatus[target.status];
          return (
            <p key={id} className={styles.placed}>
              <span className={styles.placedName}>
                {status && target.status !== "ready" && <StatusDot state={status.state} />}
                {target?.name ?? id}
              </span>
              <span className={styles.mono}>
                {workload ? workload.stable.tag : "—"}
                {workload?.candidate && workload.state === "progressing" && (
                  <span className={styles.rolling}>
                    {" "}
                    → {workload.candidate.version.tag} {workload.candidate.weight}%
                  </span>
                )}
              </span>
            </p>
          );
        })
      )}
    </Card>
  );
}

/** The versions CI pushed, newest first: where each runs now and what its latest release did. */
function Versions({ service, stages, releases, now }: { service: Service; stages: Stage[]; releases: Release[]; now: number }) {
  const versions = useVersions(service.id);
  if (!versions.data) return <Skeleton height="var(--space-12)" radius="md" />;
  if (versions.data.length === 0) {
    return <p className={styles.muted}>No versions yet. CI pushes each build with ras version push.</p>;
  }
  return (
    <Card padding="none">
      {versions.data.map((version) => (
        <VersionLine key={version.tag} version={version} stages={stages} release={releases.find((r) => r.id === version.releaseIds[0])} now={now} />
      ))}
    </Card>
  );
}

function VersionLine({ version, stages, release, now }: { version: ServiceVersion; stages: Stage[]; release: Release | undefined; now: number }) {
  const where = reach(version.runningOn, stages);
  const status = release ? statusOf(release) : { state: "idle" as const, label: where ? "Running" : "Not running" };
  return (
    <Link to={`/services/${version.serviceId}/versions/${version.tag}`} className={cx(styles.version, styles.linked)}>
      <span className={styles.tag}>{version.tag}</span>
      <span className={styles.versionText}>
        <span className={styles.commit}>{version.commit.message}</span>
        <span className={styles.muted}>{where ? `in ${where}` : "not running anywhere"}</span>
      </span>
      <span className={styles.versionStatus}>
        <StatusDot state={status.state} />
        {status.label}
      </span>
      <time dateTime={version.pushedAt} title={formatDayAndClock(version.pushedAt)} className={styles.when}>
        {formatRelative(version.pushedAt, now)}
      </time>
    </Link>
  );
}

/** Placement is live state set through the API; this is the dashboard's way in. */
function PlacementDialog({ service, environments, targets }: { service: Service; environments: Environment[]; targets: Target[] }) {
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [placement, setPlacement] = useState(service.placement);
  const [failure, setFailure] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function save() {
    setPending(true);
    setFailure(null);
    try {
      const next = await placeService(service.id, placement);
      queryClient.setQueryData(queryKeys.service(service.id), next);
      void queryClient.invalidateQueries({ queryKey: queryKeys.services, exact: true });
      toast({ title: `${service.id} placement saved`, tone: "success" });
      setOpen(false);
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return;
        if (next) {
          setPlacement(service.placement);
          setFailure(null);
        }
        setOpen(next);
      }}
    >
      <DialogTrigger>
        <Button>Change placement</Button>
      </DialogTrigger>
      <DialogContent
        title={`Where should ${service.id} run?`}
        description="Adding a target deploys the version running in its ring there. Removing one stops the service on it. Agents and scripts can do the same through the API."
        closeDisabled={pending}
      >
        <div className={styles.dialogBody}>
          <PlacementPicker service={service} environments={environments} targets={targets} value={placement} onChange={setPlacement} />
          {failure !== null && (
            <p className={styles.error} role="alert">
              {failure}
            </p>
          )}
        </div>
        <DialogFooter>
          <DialogClose>
            <Button variant="secondary" disabled={pending}>
              Cancel
            </Button>
          </DialogClose>
          <Button variant="neutral" loading={pending} onClick={() => void save()}>
            Save placement
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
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
