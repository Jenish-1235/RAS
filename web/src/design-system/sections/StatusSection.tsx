import { Badge, type BadgeTone } from "../../ui/Badge";
import { Status } from "../../ui/Status";
import { StatusDot, type StatusDotState } from "../../ui/StatusDot";
import { VisuallyHidden } from "../../ui/VisuallyHidden";
import { Section, Specimen } from "../Section";
import styles from "./StatusSection.module.css";

const dots: { state: StatusDotState; shape: string }[] = [
  { state: "idle", shape: "ring" },
  { state: "active", shape: "halo" },
  { state: "success", shape: "circle" },
  { state: "warning", shape: "diamond" },
  { state: "danger", shape: "square" },
];

const rows: { state: StatusDotState; label: string; detail: string }[] = [
  { state: "active", label: "Progressing", detail: "ring-1 · canary 50%" },
  { state: "danger", label: "Needs approval", detail: "ring-2 · approval from @release-managers" },
  { state: "danger", label: "Rolled back", detail: "eu-west-1 · 5xx 3.2%, limit 1%" },
  { state: "success", label: "Completed", detail: "checkout-api 2.3.0 · all 4 rings" },
  { state: "idle", label: "Pending", detail: "Starts after ring-1 passes its gates" },
  { state: "warning", label: "Halted", detail: "Paused by release-agent · p99 latency 410 ms" },
];

const badges: { tone: BadgeTone; label: string }[] = [
  { tone: "neutral", label: "ring-2" },
  { tone: "info", label: "Canary" },
  { tone: "success", label: "Healthy" },
  { tone: "warning", label: "Degraded" },
  { tone: "accent", label: "Failed" },
];

export function StatusSection() {
  return (
    <Section
      id="status"
      number={5}
      title="Status"
      rule="A few pixels of color next to a plain label. Each state has its own shape, so meaning never depends on color alone."
    >
      <Specimen label="Dot · five shapes">
        {dots.map((d) => (
          <span key={d.state} className={styles.dotSample}>
            <StatusDot state={d.state} />
            <span className={styles.caption}>
              {d.state} · {d.shape}
            </span>
          </span>
        ))}
      </Specimen>
      <Specimen label="Dot alone · named with VisuallyHidden">
        <span className={styles.dotSample}>
          <StatusDot state="danger" />
          <VisuallyHidden>Rolled back</VisuallyHidden>
        </span>
        <span className={styles.note}>Screen readers hear “Rolled back”; nothing extra is shown.</span>
      </Specimen>
      <Specimen label="Status · two lines">
        <div className={styles.grid}>
          {rows.map((r) => (
            <Status key={r.label} state={r.state} label={r.label} detail={r.detail} />
          ))}
        </div>
      </Specimen>
      <Specimen label="Status · sm, dense rows">
        <div className={styles.grid}>
          <Status size="sm" state="active" label="Progressing" detail="ring-1 · canary 50%" />
          <Status size="sm" state="danger" label="Needs approval" detail="ring-2 · @release-managers" />
          <Status size="sm" state="success" label="Completed" />
        </div>
      </Specimen>
      <Specimen label="Badge · tones">
        {badges.map((b) => (
          <Badge key={b.tone} tone={b.tone}>
            {b.label}
          </Badge>
        ))}
      </Specimen>
      <Specimen label="Badge · with dot">
        {badges.map((b) => (
          <Badge key={b.tone} tone={b.tone} dot>
            {b.label}
          </Badge>
        ))}
      </Specimen>
      <Specimen label="Badge · live, pulsing">
        <Badge tone="info" pulse>
          Rolling out
        </Badge>
        <span className={styles.note}>Only for state that is changing right now.</span>
      </Specimen>
    </Section>
  );
}
