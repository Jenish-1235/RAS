import { ChevronRight, GitCommitHorizontal } from "lucide-react";
import { Link } from "react-router";
import type { Release } from "../api/contract";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import { ActorLabel } from "./ActorLabel";
import { statusOf } from "./release";
import { VersionTag } from "./VersionTag";
import { WaveRail } from "./WaveRail";
import styles from "./ReleaseRow.module.css";

/** One release in a list: its state, what it ships, how far it got, who started it and when. The whole row opens the release. */
export function ReleaseRow({ release }: { release: Release }) {
  const now = useNow();
  const { trigger } = release;

  return (
    <li className={styles.item}>
      <Link to={`/releases/${release.id}`} className={styles.row}>
        <Status {...statusOf(release)} className={styles.status} />
        <span className={styles.main}>
          <span className={styles.service}>{release.serviceId}</span>
          <span className={styles.version}>
            <VersionTag tag={release.version.tag} from={release.replaces.tag} />
          </span>
        </span>
        <span className={styles.rail}>
          <WaveRail variant="compact" waves={release.waves} />
        </span>
        <span className={styles.trigger}>
          {trigger.kind === "api" ? (
            <ActorLabel actor={trigger.actor} size="sm" />
          ) : (
            <span className={styles.git}>
              <GitCommitHorizontal className={styles.gitIcon} aria-hidden="true" />
              <span className={styles.gitText}>
                Git <span className={styles.commit}>{trigger.commit}</span> · {trigger.author}
              </span>
            </span>
          )}
        </span>
        <time dateTime={release.startedAt} title={formatDayAndClock(release.startedAt)} className={styles.time}>
          {formatRelative(release.startedAt, now)}
        </time>
        <ChevronRight className={styles.chevron} aria-hidden="true" />
      </Link>
    </li>
  );
}

/** A row-shaped placeholder; the list that holds it sets aria-busy. */
export function ReleaseRowSkeleton() {
  return (
    <li className={styles.item}>
      <div className={styles.row}>
        <span className={styles.status}>
          <span className={styles.skeletonStatus}>
            <Skeleton width="8px" height="8px" radius="full" />
            <span className={styles.skeletonLines}>
              <Skeleton width="96px" height="12px" />
              <Skeleton width="148px" height="10px" />
            </span>
          </span>
        </span>
        <span className={styles.main}>
          <Skeleton width="120px" height="12px" />
          <Skeleton width="104px" height="10px" />
        </span>
        <span className={styles.rail}>
          <Skeleton width="168px" height="10px" />
        </span>
        <span className={styles.trigger}>
          <Skeleton width="104px" height="10px" />
        </span>
        <span className={styles.time}>
          <Skeleton width="56px" height="10px" />
        </span>
      </div>
    </li>
  );
}
