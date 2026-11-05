import { GitCommitHorizontal } from "lucide-react";
import type { ReleaseTrigger } from "../api/contract";
import { ActorLabel } from "./ActorLabel";
import styles from "./TriggerLabel.module.css";

/** Who started a release: CI pushing a commit from main, a person, or an agent. Sized for dense rows; an agent's reason shows on the release page. */
export function TriggerLabel({ trigger }: { trigger: ReleaseTrigger }) {
  if (trigger.kind !== "push") return <ActorLabel actor={trigger.by} size="sm" />;
  return (
    <span className={styles.push}>
      <GitCommitHorizontal className={styles.icon} aria-hidden="true" />
      <span className={styles.text}>
        Pushed from main <span className={styles.commit}>{trigger.commit}</span>
      </span>
    </span>
  );
}
