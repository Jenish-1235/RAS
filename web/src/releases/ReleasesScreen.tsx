import { Rocket, SearchX } from "lucide-react";
import { useSearchParams } from "react-router";
import type { Release } from "../api/contract";
import { useReleases, useWorkspace } from "../api/queries";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { SearchInput } from "../ui/SearchInput";
import { SegmentedControl } from "../ui/SegmentedControl";
import { Skeleton } from "../ui/Skeleton";
import { needsYou } from "./release";
import { ReleaseRow, ReleaseRowSkeleton } from "./ReleaseRow";
import styles from "./ReleasesScreen.module.css";

const views = ["all", "needs-you", "active", "rolled-back", "finished"] as const;
type View = (typeof views)[number];

const isActive = (r: Release) => r.status === "progressing" || r.status === "waiting-for-approval";

const inView: Record<View, (r: Release) => boolean> = {
  all: () => true,
  "needs-you": needsYou,
  active: isActive,
  "rolled-back": (r) => r.status === "rolled-back" || r.status === "revert-needed",
  finished: (r) => r.status === "completed",
};

const viewLabels: Record<View, string> = {
  all: "All",
  "needs-you": "Needs you",
  active: "Active",
  "rolled-back": "Rolled back",
  finished: "Finished",
};

/** What an empty view means when no search narrows it. */
const emptyViews: Record<Exclude<View, "all">, { title: string; body: string }> = {
  "needs-you": { title: "Nothing needs you", body: "No release is waiting for an approval or a Git revert." },
  active: { title: "Nothing is rolling out", body: "No release is moving through its waves or waiting at a gate." },
  "rolled-back": { title: "No rolled-back releases", body: "No release has been rolled back." },
  finished: { title: "No finished releases", body: "No release has completed every wave yet." },
};

function isView(value: string | null): value is View {
  return views.some((v) => v === value);
}

function matches(release: Release, query: string): boolean {
  return [release.serviceId, release.version.tag, release.id].some((field) => field.toLowerCase().includes(query));
}

/** Times are shown in UTC everywhere, so days are UTC days too. */
function utcDay(time: number | string): string {
  return new Date(time).toISOString().slice(0, 10);
}

const dayFormat = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
const dayWithYearFormat = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

function dayLabel(day: string, now: number): string {
  if (day === utcDay(now)) return "Today";
  if (day === utcDay(now - 86_400_000)) return "Yesterday";
  const format = day.slice(0, 4) === utcDay(now).slice(0, 4) ? dayFormat : dayWithYearFormat;
  return format.format(new Date(day));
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

/** "2 in progress · 1 needs you · 1 finished today" */
function summarize(releases: Release[], now: number): string {
  const waiting = releases.filter(needsYou).length;
  const today = utcDay(now);
  const finishedToday = releases.filter((r) => r.status === "completed" && r.finishedAt && utcDay(r.finishedAt) === today);
  return [
    `${releases.filter(isActive).length} in progress`,
    `${waiting} ${waiting === 1 ? "needs" : "need"} you`,
    `${finishedToday.length} finished today`,
  ].join(" · ");
}

/** Every release in the workspace, newest first, filtered by state and searchable by service, version or id. */
export function ReleasesScreen() {
  const workspace = useWorkspace();
  const releases = useReleases();
  const now = useNow();
  const [params, setParams] = useSearchParams();

  const viewParam = params.get("view");
  const view: View = isView(viewParam) ? viewParam : "all";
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

  const all = releases.data;
  const searched = all?.filter((r) => matches(r, query));
  const shown = searched?.filter(inView[view]);

  // A placeholder the size of the summary keeps the toolbar from jumping when it arrives.
  const meta = all ? summarize(all, now) : releases.isError ? undefined : <Skeleton width="240px" height="12px" />;

  return (
    <Page>
      <PageHeader eyebrow={workspace.data?.environment ?? ""} title="Releases" meta={meta} />

      <div className={styles.toolbar}>
        <SegmentedControl
          aria-label="Filter releases"
          value={view}
          onValueChange={(next) => setParam("view", next, "all")}
          options={views.map((v) => ({ value: v, label: viewLabels[v], count: searched?.filter(inView[v]).length }))}
        />
        <SearchInput
          className={styles.search}
          aria-label="Find a service, version or release"
          placeholder="Find a service, version or release"
          value={search}
          onValueChange={(next) => setParam("q", next, "")}
        />
      </div>

      {all && shown ? (
        all.length === 0 ? (
          <Card padding="none">
            <EmptyState icon={<Rocket />} title="No releases yet">
              Run ras apply, or let an agent start one through MCP. Every release shows up here as it moves through its waves.
            </EmptyState>
          </Card>
        ) : shown.length === 0 ? (
          <Card padding="none">
            <EmptyState
              icon={<SearchX />}
              title={query || view === "all" ? "No releases match" : emptyViews[view].title}
              action={
                <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
                  Clear filters
                </Button>
              }
            >
              {query || view === "all"
                ? `No release matches “${search.trim()}”${view === "all" ? "" : ` in ${viewLabels[view]}`}. Search by service, version or release id, or clear the filters.`
                : emptyViews[view].body}
            </EmptyState>
          </Card>
        ) : (
          <div className={styles.days}>
            {groupByDay(shown).map((group) => (
              <section key={group.day} aria-labelledby={`day-${group.day}`} className={styles.day}>
                <Eyebrow id={`day-${group.day}`}>{dayLabel(group.day, now)}</Eyebrow>
                <Card padding="none">
                  <ul className={styles.list}>
                    {group.releases.map((release) => (
                      <ReleaseRow key={release.id} release={release} />
                    ))}
                  </ul>
                </Card>
              </section>
            ))}
          </div>
        )
      ) : releases.isError ? (
        <Notice
          tone="danger"
          title="Couldn't load releases"
          action={
            <Button size="sm" loading={releases.isFetching} onClick={() => void releases.refetch()}>
              Try again
            </Button>
          }
        >
          {releases.error.message.replace(/\.$/, "")}. Check that the RAS server is running and reachable, then try again.
        </Notice>
      ) : (
        <div className={styles.days} aria-busy="true" aria-label="Loading releases" role="group">
          {[3, 2].map((rows, i) => (
            <div key={i} className={styles.day}>
              <Skeleton width="72px" height="10px" />
              <Card padding="none">
                <ul className={styles.list}>
                  {Array.from({ length: rows }, (_, row) => (
                    <ReleaseRowSkeleton key={row} />
                  ))}
                </ul>
              </Card>
            </div>
          ))}
        </div>
      )}
    </Page>
  );
}
