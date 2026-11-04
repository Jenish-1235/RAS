import { Rocket, SearchX } from "lucide-react";
import { useSearchParams } from "react-router";
import type { Release } from "../api/contract";
import { useReleases } from "../api/queries";
import { formatDay, utcDay } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { SearchInput } from "../ui/SearchInput";
import { SegmentedControl } from "../ui/SegmentedControl";
import { Skeleton } from "../ui/Skeleton";
import { isActive, isRolledBack, needsYou } from "./release";
import { ReleaseLine } from "./ReleaseLine";
import styles from "./ReleasesScreen.module.css";

const views = [
  { value: "all", label: "All", test: () => true },
  { value: "active", label: "Active", test: isActive },
  { value: "needs-you", label: "Needs you", test: needsYou },
  { value: "rolled-back", label: "Rolled back", test: isRolledBack },
] satisfies { value: string; label: string; test: (r: Release) => boolean }[];

function matches(release: Release, query: string): boolean {
  return [release.serviceId, release.version.tag, release.id].some((field) => field.toLowerCase().includes(query));
}

/** Consecutive releases on the same UTC day; the API lists newest first. */
function groupByDay(releases: Release[]): { day: string; releases: Release[] }[] {
  const groups: { day: string; releases: Release[] }[] = [];
  for (const release of releases) {
    const day = utcDay(release.startedAt);
    const last = groups.at(-1);
    if (last?.day === day) last.releases.push(release);
    else groups.push({ day, releases: [release] });
  }
  return groups;
}

/** Every release, newest first, filtered by state and searchable by service, version or id. */
export function ReleasesScreen() {
  const releases = useReleases();
  const now = useNow();
  const [params, setParams] = useSearchParams();

  const view = views.find((v) => v.value === params.get("view")) ?? views[0];
  const search = params.get("q") ?? "";
  const query = search.trim().toLowerCase();

  // Defaults stay out of the URL, so the plain /releases link is the default view.
  function setParam(name: "view" | "q", value: string, fallback: string) {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (value === fallback) next.delete(name);
        else next.set(name, value);
        return next;
      },
      { replace: true },
    );
  }

  const searched = releases.data?.filter((r) => matches(r, query));
  const shown = searched?.filter(view.test);

  return (
    <Page>
      <PageHeader title="Releases" documentTitle="Releases" />

      <div className={styles.toolbar}>
        <SegmentedControl
          aria-label="Filter releases"
          value={view.value}
          onValueChange={(next) => setParam("view", next, "all")}
          options={views.map((v) => ({ value: v.value, label: v.label, count: searched?.filter(v.test).length }))}
        />
        <SearchInput
          className={styles.search}
          aria-label="Find a service, version or release"
          placeholder="Find a release"
          value={search}
          onValueChange={(next) => setParam("q", next, "")}
        />
      </div>

      {releases.isError ? (
        <Notice tone="danger" title="Couldn't load releases" action={<Button onClick={() => void releases.refetch()}>Try again</Button>}>
          {releases.error.message}
        </Notice>
      ) : !shown ? (
        <div className={styles.loading} aria-busy="true" aria-label="Loading releases">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} height="var(--space-12)" radius="md" />
          ))}
        </div>
      ) : releases.data?.length === 0 ? (
        <EmptyState icon={<Rocket />} title="No releases yet">
          Run ras apply, or let an agent start one through MCP.
        </EmptyState>
      ) : shown.length === 0 ? (
        <EmptyState
          icon={<SearchX />}
          title="No releases match"
          action={
            <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
              Clear filters
            </Button>
          }
        >
          Try another filter, or search by service, version or release id.
        </EmptyState>
      ) : (
        <div className={styles.days}>
          {groupByDay(shown).map((group) => (
            <section key={group.day} aria-labelledby={`day-${group.day}`} className={styles.day}>
              <h2 id={`day-${group.day}`} className={styles.dayHead}>
                {formatDay(group.day, now)}
              </h2>
              <Card padding="none">
                {group.releases.map((r) => (
                  <ReleaseLine key={r.id} release={r} now={now} />
                ))}
              </Card>
            </section>
          ))}
        </div>
      )}
    </Page>
  );
}
