import { useState } from "react";
import { SegmentedControl } from "../../ui/SegmentedControl";
import { Status } from "../../ui/Status";
import type { StatusDotState } from "../../ui/StatusDot";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../../ui/Tabs";
import { Section, Specimen } from "../Section";
import styles from "./NavigationSection.module.css";

const filters = [
  { value: "needs-you", label: "Needs you", count: 1 },
  { value: "active", label: "Active", count: 3 },
  { value: "finished", label: "Finished", count: 24 },
  { value: "rolled-back", label: "Rolled back", count: 2 },
];

const filterSummaries: Record<string, string> = {
  "needs-you": "1 release is waiting for you: checkout-api 2.3.0 on ring-2.",
  active: "3 releases are moving through their waves.",
  finished: "24 releases finished in the last 30 days.",
  "rolled-back": "2 releases were rolled back in the last 30 days.",
};

const waves: { ring: string; target: string; state: StatusDotState; label: string; detail?: string }[] = [
  { ring: "ring-0", target: "canary", state: "success", label: "Done" },
  { ring: "ring-1", target: "us-east-1", state: "success", label: "Done" },
  { ring: "ring-2", target: "eu-west-1", state: "danger", label: "Waiting for approval", detail: "@release-managers" },
];

const evidence = [
  { check: "Error rate", result: "0.12% · budget 1%" },
  { check: "p99 latency", result: "182 ms · budget 300 ms" },
  { check: "Synthetic checkout", result: "48 / 48 passed" },
  { check: "Image signature", result: "sha256:9f2c…e41a verified" },
  { check: "Change approval", result: "@payments-oncall" },
];

const events = [
  { time: "14:02:11", text: "release-agent paused at ring-2 and asked @release-managers to approve" },
  { time: "13:58:40", text: "release-agent promoted checkout-api 2.3.0 to ring-1 (us-east-1)" },
  { time: "13:41:05", text: "Gate error-rate passed on ring-0 (canary)" },
];

export function NavigationSection() {
  const [filter, setFilter] = useState("needs-you");
  const [smallFilter, setSmallFilter] = useState("active");
  const [narrowFilter, setNarrowFilter] = useState("finished");

  return (
    <Section
      id="navigation"
      number={8}
      title="Segments and tabs"
      rule="Selection is silver, never red. Counts sit in mono next to the label so people know what's behind a filter before they click."
    >
      <Specimen label="Segmented · md">
        <div className={styles.stack}>
          <SegmentedControl options={filters} value={filter} onValueChange={setFilter} aria-label="Filter releases" />
          <p className={styles.caption} aria-live="polite">
            {filterSummaries[filter]}
          </p>
        </div>
      </Specimen>
      <Specimen label="Segmented · sm">
        <SegmentedControl
          options={filters}
          value={smallFilter}
          onValueChange={setSmallFilter}
          aria-label="Filter releases"
          size="sm"
        />
      </Specimen>
      <Specimen label="Narrow · scrolls, never wraps">
        <div className={styles.narrow}>
          <SegmentedControl
            options={filters}
            value={narrowFilter}
            onValueChange={setNarrowFilter}
            aria-label="Filter releases"
            size="sm"
          />
        </div>
      </Specimen>
      <Specimen label="Tabs · release page">
        <Tabs defaultValue="waves" className={styles.full}>
          <TabsList aria-label="checkout-api 2.3.0">
            <TabsTrigger value="waves">Waves</TabsTrigger>
            <TabsTrigger value="evidence" count={evidence.length}>
              Evidence
            </TabsTrigger>
            <TabsTrigger value="events" count={15}>
              Events
            </TabsTrigger>
          </TabsList>
          <TabsContent value="waves">
            <ol className={styles.panel}>
              {waves.map((wave) => (
                <li key={wave.ring} className={styles.row}>
                  <span className={styles.mono}>{wave.ring}</span>
                  <span className={styles.primary}>{wave.target}</span>
                  <Status size="sm" state={wave.state} label={wave.label} detail={wave.detail} />
                </li>
              ))}
            </ol>
          </TabsContent>
          <TabsContent value="evidence">
            <ul className={styles.panel}>
              {evidence.map((item) => (
                <li key={item.check} className={styles.row}>
                  <span className={styles.primary}>{item.check}</span>
                  <span className={styles.mono}>{item.result}</span>
                </li>
              ))}
            </ul>
          </TabsContent>
          <TabsContent value="events">
            <ol className={styles.panel}>
              {events.map((event) => (
                <li key={event.time} className={styles.row}>
                  <span className={styles.mono}>{event.time}</span>
                  <span className={styles.primary}>{event.text}</span>
                </li>
              ))}
              <li className={styles.more}>12 earlier events</li>
            </ol>
          </TabsContent>
        </Tabs>
      </Specimen>
      <Specimen label="Tabs · disabled trigger">
        <div className={`${styles.stack} ${styles.full}`}>
          <Tabs defaultValue="waves">
            <TabsList aria-label="payments-worker 1.0.0">
              <TabsTrigger value="waves">Waves</TabsTrigger>
              <TabsTrigger value="evidence" count={0}>
                Evidence
              </TabsTrigger>
              <TabsTrigger value="diff" disabled>
                Diff
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <p className={styles.caption}>Diff is unavailable: payments-worker has no earlier release to compare with.</p>
        </div>
      </Specimen>
    </Section>
  );
}
