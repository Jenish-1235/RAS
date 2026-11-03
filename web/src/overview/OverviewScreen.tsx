import { ChevronRight, Rocket } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import type { Agent, Release, Workspace } from "../api/contract";
import { useAgents, useReleases, useTargets, useWorkspace } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { ActorLabel } from "../releases/ActorLabel";
import { needsYou, statusOf } from "../releases/release";
import { VersionTag } from "../releases/VersionTag";
import { WaveRail } from "../releases/WaveRail";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import { NeedsYouCard, startedBy } from "./NeedsYouCard";
import { OverviewAside } from "./OverviewAside";
import styles from "./OverviewScreen.module.css";

const dayFormat = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
const dayMs = 86_400_000;
const recentCount = 5;

/** The UTC calendar day, "2026-11-03", so every viewer groups the same moment into the same day. */
function utcDay(time: string | number): string {
  return new Date(time).toISOString().slice(0, 10);
}

/** "Today", "Yesterday", "Mon 2 Nov" */
function dayLabel(iso: string, now: number): string {
  const day = utcDay(iso);
  if (day === utcDay(now)) return "Today";
  if (day === utcDay(now - dayMs)) return "Yesterday";
  return dayFormat.format(new Date(iso));
}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function summaryTitle(count: number): string {
  if (count === 0) return "Nothing needs you";
  return count === 1 ? "1 release needs you" : `${count} releases need you`;
}

function agentsFact(agents: Agent[], workspace: Workspace | undefined): string {
  const total = plural(agents.length, "agent", "agents");
  if (workspace?.agentsFrozen) return `${total}, all frozen`;
  return `${total}, ${agents.filter((a) => a.status === "active").length} active`;
}

function summaryMeta(releases: Release[], agents: Agent[] | undefined, workspace: Workspace | undefined, now: number) {
  const today = utcDay(now);
  const inProgress = releases.filter((r) => r.status === "progressing" || r.status === "waiting-for-approval").length;
  const rolledBackToday = releases.filter(
    (r) => (r.status === "rolled-back" || r.status === "revert-needed") && utcDay(r.finishedAt ?? r.startedAt) === today,
  ).length;
  return [
    `${inProgress} in progress`,
    rolledBackToday > 0 && `${rolledBackToday} rolled back today`,
    agents && agentsFact(agents, workspace),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** "/": what needs a person first, then what's moving, then what just finished. */
export function OverviewScreen() {
  const now = useNow();
  const workspace = useWorkspace();
  const releases = useReleases();
  const agents = useAgents();

  const eyebrow = [workspace.data?.environment, dayFormat.format(now)].filter(Boolean).join(" · ");

  let title: ReactNode = <Skeleton width="280px" height="28px" />;
  let meta: ReactNode = <Skeleton width="320px" height="12px" />;
  if (releases.isError) {
    title = "Overview";
    meta = undefined;
  } else if (releases.data) {
    title = summaryTitle(releases.data.filter(needsYou).length);
    meta = summaryMeta(releases.data, agents.data, workspace.data, now);
  }

  return (
    <Page>
      <PageHeader eyebrow={eyebrow} title={title} meta={meta} />
      <div className={styles.overview}>
        <div className={styles.layout}>
          {releases.isPending ? (
            <MainSkeleton />
          ) : releases.isError ? (
            <div className={styles.main}>
              <Notice
                tone="danger"
                title="Couldn't load releases"
                action={
                  <Button loading={releases.isFetching} onClick={() => void releases.refetch()}>
                    Try again
                  </Button>
                }
              >
                {releases.error.message} Nothing about your releases changed; only this page couldn't read them.
              </Notice>
            </div>
          ) : releases.data.length === 0 ? (
            <div className={styles.main}>
              <Card padding="none">
                <EmptyState icon={<Rocket />} title="No releases yet">
                  Run ras apply, or let an agent start one through MCP. Releases show up here as they move through their
                  waves.
                </EmptyState>
              </Card>
            </div>
          ) : (
            <Releases releases={releases.data} now={now} />
          )}
          <OverviewAside now={now} />
        </div>
      </div>
    </Page>
  );
}

function Section({ id, title, action, children }: { id: string; title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className={styles.section}>
      <div className={styles.sectionHead}>
        <Eyebrow id={id} role="heading" aria-level={2}>
          {title}
        </Eyebrow>
        {action}
      </div>
      {children}
    </section>
  );
}

function Releases({ releases, now }: { releases: Release[]; now: number }) {
  const targets = useTargets();
  const waiting = releases.filter(needsYou);
  const moving = releases.filter((r) => !needsYou(r) && r.finishedAt === null);
  const finished = releases
    .filter((r): r is Release & { finishedAt: string } => r.finishedAt !== null)
    .sort((a, b) => Date.parse(b.finishedAt) - Date.parse(a.finishedAt))
    .slice(0, recentCount);

  const days = new Map<string, Array<Release & { finishedAt: string }>>();
  for (const release of finished) {
    const label = dayLabel(release.finishedAt, now);
    days.set(label, [...(days.get(label) ?? []), release]);
  }

  return (
    <div className={styles.main}>
      <Section id="overview-needs-you" title="Needs you">
        {waiting.length === 0 ? (
          <Status
            state="success"
            label="No approvals or reverts waiting"
            detail="Releases that need a decision from you show up here first."
          />
        ) : (
          waiting.map((release, i) => (
            <NeedsYouCard key={release.id} release={release} targets={targets.data ?? []} first={i === 0} now={now} />
          ))
        )}
      </Section>

      <Section id="overview-in-progress" title="In progress">
        <Card padding="none" className={styles.rowsCard}>
          {moving.length === 0 ? (
            <EmptyState icon={<Rocket />} title="Nothing in progress" size="sm">
              Releases show up here while they move through their waves on their own.
            </EmptyState>
          ) : (
            <ul className={styles.rows}>
              {moving.map((release) => (
                <ReleaseRow key={release.id} release={release} verb="started" time={release.startedAt} now={now} />
              ))}
            </ul>
          )}
        </Card>
      </Section>

      <Section
        id="overview-finished"
        title="Recently finished"
        action={
          <Button variant="ghost" size="sm" asChild>
            <Link to="/releases">All releases</Link>
          </Button>
        }
      >
        <Card padding="none" className={styles.rowsCard}>
          {finished.length === 0 ? (
            <EmptyState icon={<Rocket />} title="Nothing finished yet" size="sm">
              Completed and rolled-back releases show up here, newest first.
            </EmptyState>
          ) : (
            <ul className={styles.days}>
              {[...days].map(([label, group]) => (
                <li key={label}>
                  <Eyebrow role="heading" aria-level={3} className={styles.dayHead}>
                    {label}
                  </Eyebrow>
                  <ul className={styles.rows}>
                    {group.map((release) => (
                      <ReleaseRow
                        key={release.id}
                        release={release}
                        verb="finished"
                        time={release.finishedAt}
                        now={now}
                      />
                    ))}
                  </ul>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </Section>
    </div>
  );
}

type ReleaseRowProps = {
  release: Release;
  verb: "started" | "finished";
  time: string;
  now: number;
};

function ReleaseRow({ release, verb, time, now }: ReleaseRowProps) {
  return (
    <li>
      <Link to={`/releases/${release.id}`} className={styles.row}>
        <Status {...statusOf(release)} className={styles.rowStatus} />
        <span className={styles.rowIdentity}>
          <span className={styles.service}>{release.serviceId}</span>
          <span className={styles.rowVersion}>
            <VersionTag tag={release.version.tag} from={release.replaces.tag} />
          </span>
        </span>
        <span className={styles.rowRail}>
          <WaveRail variant="compact" waves={release.waves} />
        </span>
        <span className={styles.rowMeta}>
          <ActorLabel actor={startedBy(release)} size="sm" />
          <time dateTime={time} title={formatDayAndClock(time)} className={styles.time}>
            {verb} {formatRelative(time, now)}
          </time>
        </span>
        <ChevronRight className={styles.chevron} aria-hidden="true" />
      </Link>
    </li>
  );
}

function MainSkeleton() {
  return (
    <div className={styles.main} role="group" aria-busy="true" aria-label="Loading releases">
      <div className={styles.section}>
        <div className={styles.sectionHead}>
          <Skeleton width="72px" height="10px" />
        </div>
        <Card padding="none">
          <div className={styles.needsHead}>
            <div className={styles.needsTitle}>
              <Skeleton width="200px" height="20px" />
              <Skeleton width="160px" height="12px" />
            </div>
            <Skeleton width="180px" height="32px" />
          </div>
          <div className={styles.needsBlock}>
            <Skeleton height="72px" radius="md" />
          </div>
          <div className={styles.needsBlock}>
            <Skeleton width="64px" height="10px" />
            <Skeleton height="12px" />
            <Skeleton height="12px" />
            <Skeleton height="12px" />
          </div>
          <div className={styles.needsActions}>
            <Skeleton width="240px" height="12px" />
            <Skeleton width="160px" height="32px" radius="md" />
          </div>
        </Card>
      </div>
      {[1, 2].map((section) => (
        <div key={section} className={styles.section}>
          <div className={styles.sectionHead}>
            <Skeleton width="96px" height="10px" />
          </div>
          <Card padding="none">
            <ul className={styles.rows}>
              {[1, 2].map((row) => (
                <li key={row} className={styles.row}>
                  <span className={styles.rowStatus}>
                    <Skeleton width="120px" height="12px" />
                  </span>
                  <span className={styles.rowIdentity}>
                    <Skeleton width="110px" height="12px" />
                    <Skeleton width="90px" height="10px" />
                  </span>
                  <span className={styles.rowRail}>
                    <Skeleton height="10px" />
                  </span>
                  <span className={styles.rowMeta}>
                    <Skeleton width="80px" height="10px" />
                  </span>
                </li>
              ))}
            </ul>
          </Card>
        </div>
      ))}
    </div>
  );
}
