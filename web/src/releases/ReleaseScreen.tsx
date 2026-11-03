import { ArrowLeft, SearchX } from "lucide-react";
import { Link, useParams } from "react-router";
import { useRelease, useReleaseEvents, useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Status } from "../ui/Status";
import { ActorLabel } from "./ActorLabel";
import { DecisionPanel } from "./DecisionPanel";
import { EventLog } from "./EventLog";
import { ReleaseActions } from "./ReleaseActions";
import { ReleaseSkeleton } from "./ReleaseSkeleton";
import { statusOf, waitingApproval } from "./release";
import { VersionTag } from "./VersionTag";
import { WaveRail } from "./WaveRail";
import { WaveSection } from "./WaveSection";
import styles from "./ReleaseScreen.module.css";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/releases">
      <ArrowLeft aria-hidden="true" /> All releases
    </Link>
  </Button>
);

const dot = (
  <span className={styles.dot} aria-hidden="true">
    ·
  </span>
);

/** One release: where it is, the evidence for each wave, and the decision it's waiting on. */
export function ReleaseScreen() {
  const { releaseId = "" } = useParams();
  const query = useRelease(releaseId);
  const targetsQuery = useTargets();
  // Also read by EventLog; the query is shared. Here it only dates approvals.
  const events = useReleaseEvents(releaseId);
  const now = useNow();

  if (query.isPending) return <ReleaseSkeleton releaseId={releaseId} />;

  if (query.isError) {
    return (
      <Page>
        <div className={styles.back}>{back}</div>
        <Notice
          tone="danger"
          title={`Couldn't load release ${releaseId}`}
          action={<Button onClick={() => void query.refetch()}>Try again</Button>}
        >
          {query.error.message} Nothing about the release changed; only this page failed to read it.
        </Notice>
      </Page>
    );
  }

  const release = query.data;
  if (release === null) {
    return (
      <Page>
        <EmptyState
          icon={<SearchX />}
          title={`Release ${releaseId} doesn't exist`}
          action={
            <Button asChild variant="secondary">
              <Link to="/releases">All releases</Link>
            </Button>
          }
        >
          Check the ID in the link, or find the release in the list of all releases.
        </EmptyState>
      </Page>
    );
  }

  // Target names fall back to their IDs while targets load or if they fail; the release still reads.
  const targets = new Map((targetsQuery.data ?? []).map((t) => [t.id, t]));
  const waiting = release.status === "waiting-for-approval" ? waitingApproval(release) : undefined;
  const revertNeeded = release.status === "revert-needed";
  const { trigger } = release;

  return (
    <Page>
      <PageHeader
        back={back}
        eyebrow={`Release ${release.id} · ${release.mode === "push" ? "Push" : "GitOps"}`}
        title={
          <>
            {release.serviceId} <span className={styles.titleVersion}>{release.version.tag}</span>
          </>
        }
        meta={
          <span className={styles.meta}>
            <span>
              Replaces <span className={styles.mono}>{release.replaces.tag}</span>
            </span>
            {dot}
            <span className={styles.startedBy}>
              started by{" "}
              {trigger.kind === "api" ? (
                <ActorLabel actor={trigger.actor} size="sm" />
              ) : (
                <>
                  Git commit <span className={styles.mono}>{trigger.commit}</span> from {trigger.author}
                </>
              )}
            </span>
            {dot}
            <time dateTime={release.startedAt} title={formatDayAndClock(release.startedAt)}>
              {formatRelative(release.startedAt, now)}
            </time>
            {dot}
            <VersionTag tag={release.version.tag} digest={release.version.digest} />
          </span>
        }
        actions={
          release.availableActions.length > 0 ? <ReleaseActions release={release} targets={targets} /> : undefined
        }
      />

      <div className={styles.stack}>
        {revertNeeded && (
          <Notice tone="danger" title="Git revert needed">
            Traffic is back on <span className={styles.mono}>{release.replaces.tag}</span>, but Git still declares{" "}
            <span className={styles.mono}>{release.version.tag}</span>.{" "}
            {trigger.kind === "git" ? (
              <>
                Revert commit <span className={styles.mono}>{trigger.commit}</span> to finish the rollback.
              </>
            ) : (
              "Revert the commit that declared it to finish the rollback."
            )}
          </Notice>
        )}

        <Card padding="lg" className={styles.rail}>
          {/* With a revert needed, the notice above is the status; saying it twice would add a second red mark. */}
          {!revertNeeded && <Status {...statusOf(release)} />}
          <WaveRail variant="full" waves={release.waves} targets={targetsQuery.data ?? []} />
        </Card>

        <div className={styles.layout}>
          <div className={styles.columns}>
            <div className={styles.main}>
              {release.waves.map((wave, i) => (
                <WaveSection
                  key={wave.name}
                  wave={wave}
                  position={i + 1}
                  count={release.waves.length}
                  targets={targets}
                  events={events.data}
                />
              ))}
            </div>
            <aside className={styles.aside} aria-label="Decision and events">
              {waiting && <DecisionPanel release={release} wave={waiting.wave} gate={waiting.gate} targets={targets} />}
              <EventLog releaseId={release.id} />
            </aside>
          </div>
        </div>
      </div>
    </Page>
  );
}
