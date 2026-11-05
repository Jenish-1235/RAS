import { ArrowLeft, SearchX } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useParams } from "react-router";
import { useRelease, useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { EventLog } from "./EventLog";
import { ReleaseActions } from "./ReleaseActions";
import { ReleaseFocus } from "./ReleaseFocus";
import { TriggerLabel } from "./TriggerLabel";
import { VersionTag } from "./VersionTag";
import { StageList } from "./StageList";
import { StageTrack } from "./StageTrack";
import styles from "./ReleaseScreen.module.css";

const back = (
  <Button asChild variant="ghost" size="sm">
    <Link to="/releases">
      <ArrowLeft aria-hidden="true" /> Releases
    </Link>
  </Button>
);

/** One release: where it is, what needs deciding, and the detail behind it on demand. */
export function ReleaseScreen() {
  const { releaseId = "" } = useParams();
  const query = useRelease(releaseId);
  const targetsQuery = useTargets();
  const now = useNow();

  if (query.isError) {
    return (
      <Page>
        <PageHeader back={back} title={releaseId} documentTitle={releaseId} />
        <Notice tone="danger" title="Couldn't load the release" action={<Button onClick={() => void query.refetch()}>Try again</Button>}>
          {query.error.message}
        </Notice>
      </Page>
    );
  }

  if (query.isPending) {
    return (
      <Page>
        <div className={styles.loading} aria-busy="true" aria-label="Loading the release">
          <Skeleton width="30%" height="var(--leading-2xl)" />
          <Skeleton width="45%" height="var(--leading-sm)" />
          <Skeleton height="var(--space-8)" radius="md" />
          <Skeleton height="var(--space-16)" radius="md" />
        </div>
      </Page>
    );
  }

  const release = query.data;
  if (release === null) {
    return (
      <Page>
        <PageHeader back={back} title={releaseId} documentTitle="Release not found" />
        <EmptyState icon={<SearchX />} title={`There's no release ${releaseId}`}>
          Check the link, or find it in the list of releases.
        </EmptyState>
      </Page>
    );
  }

  // Target names fall back to their IDs while targets load; the release still reads.
  const targets = new Map((targetsQuery.data ?? []).map((t) => [t.id, t]));

  return (
    <Page>
      <PageHeader
        back={back}
        documentTitle={`${release.serviceId} ${release.version.tag}`}
        title={
          <>
            {release.serviceId} <span className={styles.version}>{release.version.tag}</span>
          </>
        }
        meta={
          <span className={styles.meta}>
            <span>from {release.replaces.tag}</span>
            <TriggerLabel trigger={release.trigger} />
            <time dateTime={release.startedAt} title={formatDayAndClock(release.startedAt)}>
              {formatRelative(release.startedAt, now)}
            </time>
          </span>
        }
        actions={release.availableActions.length > 0 ? <ReleaseActions release={release} targets={targets} /> : undefined}
      />

      <div className={styles.stack}>
        <StageTrack release={release} />
        <ReleaseFocus release={release} targets={targets} />

        <Section title="Stages">
          <StageList release={release} targets={targets} />
        </Section>

        <Section title="Activity">
          <EventLog releaseId={release.id} />
        </Section>

        <Section title="Details">
          <dl className={styles.details}>
            <div>
              <dt>Release</dt>
              <dd>{release.id}</dd>
            </div>
            <div>
              <dt>Started by</dt>
              <dd>
                <TriggerLabel trigger={release.trigger} />
                {release.trigger.kind === "agent" && <p className={styles.reason}>“{release.trigger.reason}”</p>}
              </dd>
            </div>
            <div>
              <dt>Started</dt>
              <dd>{formatDayAndClock(release.startedAt)}</dd>
            </div>
            <div>
              <dt>Version</dt>
              <dd>
                <VersionTag tag={release.version.tag} digest={release.version.digest} />
              </dd>
            </div>
          </dl>
        </Section>
      </div>
    </Page>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = `section-${title.toLowerCase()}`;
  return (
    <section aria-labelledby={id} className={styles.section}>
      <h2 id={id} className={styles.heading}>
        {title}
      </h2>
      {children}
    </section>
  );
}
