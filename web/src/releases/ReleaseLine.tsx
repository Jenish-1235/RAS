import { ChevronRight } from "lucide-react";
import { Link } from "react-router";
import type { Release } from "../api/contract";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { StatusDot } from "../ui/StatusDot";
import { statusOf } from "./release";
import { StageBar } from "./StageBar";
import styles from "./ReleaseLine.module.css";

type ReleaseLineProps = {
  release: Release;
  now: number;
};

/** One release on one line: what, how far, where it stands, and when. The whole line opens the release. */
export function ReleaseLine({ release, now }: ReleaseLineProps) {
  const status = statusOf(release);
  const time = release.finishedAt ?? release.startedAt;

  return (
    <Link to={`/releases/${release.id}`} className={styles.line}>
      <span className={styles.what}>
        <StatusDot state={status.state} />
        <span className={styles.service}>{release.serviceId}</span>
        <span className={styles.version}>{release.version.tag}</span>
      </span>
      <span className={styles.progress}>
        <StageBar stages={release.stages} />
      </span>
      <span className={styles.state}>
        {status.label}
        {status.detail && <span className={styles.detail}> · {status.detail}</span>}
      </span>
      <time className={styles.time} dateTime={time} title={formatDayAndClock(time)}>
        {formatRelative(time, now)}
      </time>
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}
