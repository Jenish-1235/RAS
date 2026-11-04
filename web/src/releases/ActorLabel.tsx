import { Bot, Cpu, UserRound, Workflow, type LucideIcon } from "lucide-react";
import type { Actor } from "../api/contract";
import { cx } from "../lib/cx";
import styles from "./ActorLabel.module.css";

const icons: Record<Actor["kind"], LucideIcon> = {
  person: UserRound,
  agent: Bot,
  pipeline: Workflow,
  system: Cpu,
};

type ActorLabelProps = {
  actor: Actor;
  /** sm for dense rows and timelines. */
  size?: "sm" | "md";
};

/** Who did something: a person, an agent, a pipeline or RAS itself. Agents carry the word "agent", so a machine's action is never mistaken for a person's. */
export function ActorLabel({ actor, size = "md" }: ActorLabelProps) {
  const Icon = icons[actor.kind];
  return (
    <span className={cx(styles.actor, styles[size])}>
      <Icon className={styles.icon} aria-hidden="true" />
      <span className={styles.name}>{actor.name}</span>
      {actor.kind === "agent" && <span className={styles.kind}>agent</span>}
    </span>
  );
}
