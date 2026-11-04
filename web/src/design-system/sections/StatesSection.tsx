import { Activity, Rocket, SearchX } from "lucide-react";
import { Button } from "../../ui/Button";
import { Card } from "../../ui/Card";
import { EmptyState } from "../../ui/EmptyState";
import { Eyebrow } from "../../ui/Eyebrow";
import { Skeleton } from "../../ui/Skeleton";
import { Section, Specimen } from "../Section";
import styles from "./StatesSection.module.css";

const loadingRows = [1, 2, 3];

export function StatesSection() {
  return (
    <Section
      id="states"
      number={12}
      title="Loading and empty"
      rule="Loading looks like the page it's loading. Empty says why it's empty and what to do next, with different words for 'nothing yet' and 'nothing matches'."
    >
      <Specimen label="Skeleton · sm / md / full">
        <Skeleton width="120px" height="12px" />
        <Skeleton width="120px" height="32px" radius="md" />
        <Skeleton width="72px" height="20px" radius="full" />
      </Specimen>
      <Specimen label="Loading · release list">
        <Card padding="none" className={styles.card} role="group" aria-busy="true" aria-label="Loading releases">
          {loadingRows.map((row) => (
            <div key={row} className={styles.row}>
              <Skeleton width="8px" height="8px" radius="full" />
              <div className={styles.lines}>
                <Skeleton width="160px" height="12px" />
                <Skeleton width="240px" height="10px" />
              </div>
              <Skeleton width="44px" height="12px" />
              <Skeleton width="72px" height="20px" radius="full" />
            </div>
          ))}
        </Card>
      </Specimen>
      <Specimen label="Empty · nothing yet">
        <Card padding="none" className={styles.card}>
          <EmptyState
            icon={<Rocket />}
            title="No releases yet"
            action={<Button variant="secondary">Read the quick start</Button>}
          >
            Run ras apply, or let an agent start one through MCP. Every release shows up here as it moves through its
            waves.
          </EmptyState>
        </Card>
      </Specimen>
      <Specimen label="Empty · nothing matches">
        <Card padding="none" className={styles.card}>
          <EmptyState icon={<SearchX />} title="No releases match" action={<Button variant="ghost">Clear filters</Button>}>
            Try fewer filters, or clear the search.
          </EmptyState>
        </Card>
      </Specimen>
      <Specimen label="Empty · compact, in a card">
        <Card padding="none" className={styles.panel}>
          <Eyebrow className={styles.panelTitle}>Events · checkout-api 2.3.0</Eyebrow>
          <EmptyState icon={<Activity />} title="No events yet" size="sm">
            Gate results, approvals and actions by release-agent appear here as ring-2 rolls out.
          </EmptyState>
        </Card>
      </Specimen>
    </Section>
  );
}
