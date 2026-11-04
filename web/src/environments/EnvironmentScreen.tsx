import { useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Pencil, SearchX } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { approveEnvironmentChange, rejectEnvironmentChange, unfreezeEnvironment, withdrawEnvironmentChange } from "../api/client";
import type { Environment, EnvironmentChange, Target } from "../api/contract";
import { queryKeys, useEnvironment, useEnvironmentHistory, useTargets, useWorkloads } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { KindBadge } from "../targets/KindIcon";
import { needsAttention, targetStatus } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { environmentStatus, frozenUntil, ruleSentences, versionsByGroup } from "./environment";
import { FreezeDialog } from "./FreezeDialog";
import { refreshEnvironments } from "./refresh";
import styles from "./EnvironmentScreen.module.css";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/environments">
      <ArrowLeft aria-hidden="true" /> Environments
    </Link>
  </Button>
);

/** One environment: whether releases can enter now, its rules, its targets by group and what runs there. */
export function EnvironmentScreen() {
  const { name = "" } = useParams();
  const environment = useEnvironment(name);
  const targets = useTargets();
  const now = useNow();

  if (environment.isError) {
    return (
      <Page>
        <PageHeader back={back} title={name} documentTitle={`${name} · Environments`} />
        <Notice tone="danger" title="Couldn't load this environment" action={<Button onClick={() => void environment.refetch()}>Try again</Button>}>
          {environment.error.message}
        </Notice>
      </Page>
    );
  }

  if (environment.data === undefined) {
    return (
      <Page>
        <PageHeader back={back} title={name} documentTitle={`${name} · Environments`} />
        <Skeleton height="var(--space-16)" radius="md" />
      </Page>
    );
  }

  if (environment.data === null) {
    return (
      <Page>
        <PageHeader back={back} title={name} documentTitle="Environment not found" />
        <EmptyState icon={<SearchX />} title={`There's no environment ${name}`}>
          It may have been removed from ras.yaml. Find it in the list of environments.
        </EmptyState>
      </Page>
    );
  }

  const env = environment.data;
  const byId = new Map((targets.data ?? []).map((t) => [t.id, t]));
  const members = env.groups.flatMap((g) => g.targetIds).map((id) => byId.get(id)).filter((t): t is Target => t !== undefined);
  const attention = members.filter(needsAttention);
  const status = environmentStatus(env, attention.length);
  const rules = ruleSentences(env);
  const meta = [`${members.length} target${members.length === 1 ? "" : "s"}`, env.requires.length > 0 && `after ${env.requires.join(", ")}`].filter(Boolean);

  return (
    <Page>
      <PageHeader
        back={back}
        documentTitle={`${env.name} · Environments`}
        title={env.name}
        meta={meta.join(" · ")}
        actions={<EnvironmentActions environment={env} />}
      />

      <div className={styles.stack}>
        <p className={styles.status}>
          <StatusDot state={status.state} />
          <span className={styles.statusLabel}>{env.status === "frozen" ? `Frozen ${frozenUntil(env)}` : "Open for releases"}</span>
          <span className={styles.muted}>
            <StatusReason environment={env} attention={attention} now={now} />
          </span>
        </p>

        {env.pendingChange && <PendingChange environment={env} change={env.pendingChange} now={now} />}

        <Section title="Rules">
          {rules.length === 0 ? (
            <p className={styles.muted}>No rules: any version can enter at any time.</p>
          ) : (
            <Card padding="none">
              {rules.map((rule) => (
                <p key={rule} className={styles.rule}>
                  {rule}
                </p>
              ))}
            </Card>
          )}
          {env.nextFreeze && env.status === "open" && (
            <p className={styles.muted}>
              {env.nextFreeze.window} starts{" "}
              <time dateTime={env.nextFreeze.startsAt} title={formatDayAndClock(env.nextFreeze.startsAt)}>
                {formatRelative(env.nextFreeze.startsAt, now)}
              </time>
              .
            </p>
          )}
        </Section>

        <Section title="Targets">
          {!targets.data ? (
            <Skeleton height="var(--space-16)" radius="md" />
          ) : (
            <div className={styles.groups}>
              {env.groups.map((group) => (
                <div key={group.name} className={styles.group}>
                  {env.groups.length > 1 && <p className={styles.groupName}>{group.name}</p>}
                  <Card padding="none">
                    {group.targetIds.map((id) => (
                      <GroupTarget key={id} id={id} target={byId.get(id)} />
                    ))}
                  </Card>
                </div>
              ))}
            </div>
          )}
        </Section>

        <Section title="Running here">
          <RunningHere environment={env} />
        </Section>

        <Section title="History">
          <History name={env.name} now={now} />
        </Section>
      </div>
    </Page>
  );
}

function StatusReason({ environment, attention, now }: { environment: Environment; attention: Target[]; now: number }) {
  const freeze = environment.freeze;
  const skipped =
    attention.length > 0 && `${attention.map((t) => t.name).join(", ")} need${attention.length === 1 ? "s" : ""} attention, so releases skip ${attention.length === 1 ? "it" : "them"}.`;

  if (freeze?.kind === "window") return <>{freeze.window}. Running releases wait at their next step.</>;
  if (freeze?.kind === "manual") {
    return (
      <>
        {freeze.reason} · {freeze.by.name} froze it {formatRelative(freeze.at, now) === "now" ? "just now" : formatRelative(freeze.at, now)}.{skipped && ` ${skipped}`}
      </>
    );
  }
  return <>{skipped || "Every target is ready."}</>;
}

function GroupTarget({ id, target }: { id: string; target: Target | undefined }) {
  // ras.yaml can name a target that was since disconnected; the next apply rejects it, but say so until then.
  if (!target) {
    return (
      <p className={styles.target}>
        <span className={styles.targetName}>{id}</span>
        <span className={styles.muted}>Not connected</span>
      </p>
    );
  }
  const status = targetStatus[target.status];
  return (
    <Link to={`/targets/${target.id}`} className={styles.target}>
      <span className={styles.targetName}>{target.name}</span>
      <KindBadge kind={target.kind} />
      <span className={styles.targetStatus}>
        <StatusDot state={status.state} />
        {status.label}
      </span>
    </Link>
  );
}

function RunningHere({ environment }: { environment: Environment }) {
  const workloads = useWorkloads();
  if (!workloads.data) return <Skeleton height="var(--space-12)" radius="md" />;

  const services = versionsByGroup(environment, workloads.data);
  if (services.length === 0) return <p className={styles.muted}>Nothing runs here yet.</p>;

  return (
    <Card padding="none">
      {services.map((s) => (
        <p key={s.serviceId} className={styles.row}>
          <span className={styles.rowName}>{s.serviceId}</span>
          <span className={styles.mono}>
            {s.summary}
            {s.rolling && <span className={styles.rolling}> · {s.rolling} rolling out</span>}
          </span>
        </p>
      ))}
    </Card>
  );
}

/** Only the actions the API allows. Editing opens the form; a freeze applies here and now. */
function EnvironmentActions({ environment }: { environment: Environment }) {
  const queryClient = useQueryClient();
  const can = (action: Environment["availableActions"][number]) => environment.availableActions.includes(action);

  return (
    <>
      {can("edit") && (
        <Button asChild>
          <Link to={`/environments/${environment.name}/edit`}>
            <Pencil aria-hidden="true" /> Edit
          </Link>
        </Button>
      )}
      {can("freeze") && <FreezeDialog environment={environment} />}
      {can("unfreeze") && (
        <ConfirmDialog
          tone="neutral"
          title={`Unfreeze ${environment.name}?`}
          description="Releases can enter again, within the environment's rules. Releases that were waiting continue from their next step."
          confirmLabel={`Unfreeze ${environment.name}`}
          onConfirm={async () => {
            const next = await unfreezeEnvironment(environment.name);
            queryClient.setQueryData(queryKeys.environment(environment.name), next);
            refreshEnvironments(queryClient, environment.name);
            toast({ title: `${environment.name} is open again`, tone: "success" });
          }}
          trigger={<Button>Unfreeze</Button>}
        />
      )}
    </>
  );
}

/**
 * A change that loosens the rules, waiting for a second person. The one who asked
 * can withdraw it; anyone else can approve or reject it.
 */
function PendingChange({ environment, change, now }: { environment: Environment; change: EnvironmentChange; now: number }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const mine = change.availableActions.includes("withdraw");
  const relative = formatRelative(change.requestedAt, now);
  const asked = relative === "now" ? "just now" : relative;

  async function settle(action: () => Promise<Environment | null>, message: string) {
    const next = await action();
    refreshEnvironments(queryClient, environment.name);
    toast({ title: message, tone: "success" });
    if (next === null) void navigate("/environments");
  }

  return (
    <Notice
      tone="info"
      title={mine ? "Your change is waiting for another person" : `${change.requestedBy.name} asks to ${change.kind === "delete" ? "delete" : "change"} ${environment.name}`}
      action={
        mine ? (
          <Button onClick={() => void settle(() => withdrawEnvironmentChange(environment.name), "Change withdrawn")}>Withdraw</Button>
        ) : (
          <>
            {change.availableActions.includes("reject") && (
              <Button variant="ghost" onClick={() => void settle(() => rejectEnvironmentChange(environment.name), "Change rejected")}>
                Reject
              </Button>
            )}
            {change.availableActions.includes("approve") && (
              <ConfirmDialog
                tone="neutral"
                title={`Approve ${change.requestedBy.name}'s change?`}
                description={`${change.loosens.join(". ")}. It applies as soon as you approve.`}
                confirmLabel="Approve"
                onConfirm={() => settle(() => approveEnvironmentChange(environment.name), "Change approved")}
                trigger={<Button>Approve</Button>}
              />
            )}
          </>
        )
      }
    >
      {change.loosens.join(" · ")}. Asked {asked}. Loosening a rule needs a second person.
    </Notice>
  );
}

function History({ name, now }: { name: string; now: number }) {
  const history = useEnvironmentHistory(name);
  if (!history.data) return <Skeleton height="var(--space-12)" radius="md" />;
  if (history.data.length === 0) return <p className={styles.muted}>No changes yet.</p>;

  return (
    <Card padding="none">
      {history.data.slice(0, 6).map((r) => (
        <p key={r.id} className={styles.history}>
          <time dateTime={r.at} title={formatDayAndClock(r.at)} className={styles.when}>
            {formatRelative(r.at, now)}
          </time>
          <span>
            {r.summary}
            <span className={styles.muted}>
              {" "}
              · {r.by.name}
              {r.approvedBy && `, approved by ${r.approvedBy.name}`}
            </span>
          </span>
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
