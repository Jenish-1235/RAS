import { GitCommitHorizontal } from "lucide-react";
import type { ReleaseTrigger } from "../api/contract";
import { ActorLabel } from "./ActorLabel";
import styles from "./TriggerLabel.module.css";

/** How a release started: the actor who called the API, or the Git commit and its author. Sized for dense rows. */
export function TriggerLabel({ trigger }: { trigger: ReleaseTrigger }) {
  if (trigger.kind === "api") return <ActorLabel actor={trigger.actor} size="sm" />;
  return (
    <span className={styles.git}>
      <GitCommitHorizontal className={styles.icon} aria-hidden="true" />
      <span className={styles.text}>
        Git <span className={styles.commit}>{trigger.commit}</span> · {trigger.author}
      </span>
    </span>
  );
}
