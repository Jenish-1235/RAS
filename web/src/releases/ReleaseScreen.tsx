import { ArrowLeft, SearchX } from "lucide-react";
import { Link, useParams } from "react-router";
import { useRelease, useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Status } from "../ui/Status";
import { DecisionPanel } from "./DecisionPanel";
import { EventLog } from "./EventLog";
import { ReleaseActions } from "./ReleaseActions";
import { ReleaseSkeleton } from "./ReleaseSkeleton";
import { statusOf, waitingApproval } from "./release";
import { TriggerLabel } from "./TriggerLabel";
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
  const now = useNow();

  if (query.isPending) return <ReleaseSkeleton releaseId={releaseId} back={back} />;

  if (query.isError) {
    return (
      <Page>
        <PageHeader back={back} eyebrow="Release" title={releaseId} />
        <Notice
          tone="danger"
          title="Couldn't load release"
          action={
            <Button loading={query.isFetching} onClick={() => void query.refetch()}>
              Try again
            </Button>
          }
        >
          {query.error.message}
        </Notice>
      </Page>
    );
  }

  const release = query.data;
  if (release === null) {
    return (
      <Page>
        <PageHeader back={back} eyebrow="Release" title={releaseId} documentTitle="Release not found" />
        <Card padding="none">
          <EmptyState icon={<SearchX />} title={`Release ${releaseId} doesn't exist`}>
            Check the ID in the link, or find it in the list of all releases.
          </EmptyState>
        </Card>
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
        documentTitle={`${release.serviceId} ${release.version.tag} · Releases`}
        eyebrow={`Release ${release.id} · ${release.mode === "push" ? "Push" : "GitOps"}`}
        title={
          <>
            {release.serviceId} <span className={styles.titleVersion}>{release.version.tag}</span>
          </>
        }
        meta={
          <span className={styles.meta}>
            <VersionTag tag={release.version.tag} from={release.replaces.tag} digest={release.version.digest} />
            <span className={styles.item}>
              {dot}
              Started by <TriggerLabel trigger={trigger} />
            </span>
            <span className={styles.item}>
              {dot}
              <time dateTime={release.startedAt} title={formatDayAndClock(release.startedAt)}>
                {formatRelative(release.startedAt, now)}
              </time>
            </span>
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
                />
              ))}
            </div>
            <aside className={styles.aside} aria-label="Decision and events">
              {waiting && (
                <div className={styles.decision}>
                  <DecisionPanel release={release} wave={waiting.wave} gate={waiting.gate} targets={targets} />
                </div>
              )}
              <EventLog releaseId={release.id} />
            </aside>
          </div>
        </div>
      </div>
    </Page>
  );
}
