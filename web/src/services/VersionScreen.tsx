import { ArrowLeft, ExternalLink, SearchX } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useParams } from "react-router";
import { useEnvironments, useReleases, useService, useTargets, useVersion } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { ReleaseLine } from "../releases/ReleaseLine";
import { statusOf } from "../releases/release";
import { CommandBlock } from "../targets/CommandBlock";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { reach, stagesOf } from "./service";
import styles from "./VersionScreen.module.css";

const artifactLabel = { archive: "Archive", "worker-bundle": "Worker bundle" } as const;

/** "18.0 MB", "212 KB" */
function formatSize(bytes: number): string {
  return bytes >= 1024 * 1024 ? `${(bytes / 1024 / 1024).toFixed(1)} MB` : `${Math.round(bytes / 1024)} KB`;
}

/** One version: where it runs now, what its releases did, and exactly what was built, from which commit. */
export function VersionScreen() {
  const { id = "", tag = "" } = useParams();
  const version = useVersion(id, tag);
  const service = useService(id);
  const environments = useEnvironments();
  const targets = useTargets();
  const releases = useReleases();
  const now = useNow();

  const back = (
    <Button asChild variant="ghost" size="sm">
      <Link to={`/services/${id}`}>
        <ArrowLeft aria-hidden="true" /> {id}
      </Link>
    </Button>
  );
  const documentTitle = `${id} ${tag} · Versions`;

  if (version.isError) {
    return (
      <Page>
        <PageHeader back={back} title={tag} documentTitle={documentTitle} />
        <Notice tone="danger" title="Couldn't load this version" action={<Button onClick={() => void version.refetch()}>Try again</Button>}>
          {version.error.message}
        </Notice>
      </Page>
    );
  }
  if (version.data === undefined || !service.data || !environments.data || !targets.data) {
    return (
      <Page>
        <PageHeader back={back} title={tag} documentTitle={documentTitle} />
        <Skeleton height="var(--space-16)" radius="md" />
      </Page>
    );
  }
  if (version.data === null) {
    return (
      <Page>
        <PageHeader back={back} title={tag} documentTitle="Version not found" />
        <EmptyState icon={<SearchX />} title={`${id} has no version ${tag}`}>
          CI may not have pushed it yet. See the versions on the service page.
        </EmptyState>
      </Page>
    );
  }

  const v = version.data;
  const stages = stagesOf(service.data, environments.data);
  const where = reach(v.runningOn, stages);
  const ofVersion = (releases.data ?? []).filter((r) => v.releaseIds.includes(r.id));
  const latest = ofVersion[0];
  const status = latest ? statusOf(latest) : null;
  const names = new Map(targets.data.map((t) => [t.id, t.name]));

  return (
    <Page>
      <PageHeader back={back} documentTitle={documentTitle} title={`${id} ${tag}`} meta={v.commit.message} />

      <div className={styles.stack}>
        <p className={styles.status}>
          <StatusDot state={status?.state ?? (where ? "success" : "idle")} />
          <span className={styles.statusLabel}>{where ? `Running in ${where}` : "Not running anywhere"}</span>
          {status && (
            <span className={styles.muted}>
              {status.label}
              {status.detail && ` · ${status.detail}`}
            </span>
          )}
        </p>

        <Section title="Where it runs">
          <Card padding="none">
            {stages.map((stage) => {
              const here = stage.targetIds.filter((t) => v.runningOn.includes(t));
              return (
                <p key={stage.label} className={styles.row}>
                  <span className={styles.stage}>{stage.label}</span>
                  <span className={here.length > 0 ? undefined : styles.muted}>
                    {here.length > 0 ? here.map((t) => names.get(t) ?? t).join(", ") : stage.targetIds.length > 0 ? "Not running here" : "Service not placed here"}
                  </span>
                </p>
              );
            })}
          </Card>
        </Section>

        <Section title="Releases">
          {ofVersion.length === 0 ? (
            <p className={styles.muted}>This version hasn't been released yet.</p>
          ) : (
            <Card padding="none">
              {ofVersion.map((r) => (
                <ReleaseLine key={r.id} release={r} now={now} />
              ))}
            </Card>
          )}
        </Section>

        <Section title="Build">
          <dl className={styles.details}>
            <div>
              <dt>Commit</dt>
              <dd>
                <a href={v.commit.url} target="_blank" rel="noreferrer" className={styles.link}>
                  <span className={styles.mono}>{v.commit.sha}</span> <ExternalLink aria-hidden="true" className={styles.linkIcon} />
                </a>
              </dd>
            </div>
            <div>
              <dt>Built by</dt>
              <dd>
                <a href={v.builtBy.url} target="_blank" rel="noreferrer" className={styles.link}>
                  {v.builtBy.name} <ExternalLink aria-hidden="true" className={styles.linkIcon} />
                </a>
              </dd>
            </div>
            <div>
              <dt>Pushed</dt>
              <dd>
                <time dateTime={v.pushedAt} title={formatDayAndClock(v.pushedAt)}>
                  {formatRelative(v.pushedAt, now)}
                </time>
              </dd>
            </div>
            <div>
              <dt>Artifact</dt>
              <dd>
                {artifactLabel[v.artifact.kind]}, {formatSize(v.artifact.sizeBytes)}
              </dd>
            </div>
          </dl>
          <div className={styles.block}>
            <p className={styles.muted}>Digest. Every target checks it before running the version.</p>
            <CommandBlock command={v.artifact.digest} label="digest" />
          </div>
          <div className={styles.block}>
            <p className={styles.muted}>Where the driver fetches it from. RAS stores no files.</p>
            <CommandBlock command={v.artifact.url} label="address" />
          </div>
        </Section>
      </div>
    </Page>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  const sectionId = `section-${title.toLowerCase().replace(/\s+/g, "-")}`;
  return (
    <section aria-labelledby={sectionId} className={styles.section}>
      <h2 id={sectionId} className={styles.heading}>
        {title}
      </h2>
      {children}
    </section>
  );
}
