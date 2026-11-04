import { ChevronRight, Plus, SearchX, Server } from "lucide-react";
import { Link, useSearchParams } from "react-router";
import type { Environment, Target } from "../api/contract";
import { useEnvironments, useTargets } from "../api/queries";
import { placeOf } from "../environments/environment";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { SearchInput } from "../ui/SearchInput";
import { SegmentedControl } from "../ui/SegmentedControl";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { KindBadge } from "./KindIcon";
import { kindLabel, needsAttention, targetStatus } from "./target";
import styles from "./TargetsScreen.module.css";

const connect = (
  <Button asChild variant="neutral">
    <Link to="/targets/connect">
      <Plus aria-hidden="true" /> Connect target
    </Link>
  </Button>
);

/** Below this many targets the list is short enough to scan, so search and the kind switch stay hidden. */
const filterFrom = 9;

function matches(target: Target, query: string, environments: Environment[]): boolean {
  const labels = Object.entries(target.labels).map(([key, value]) => `${key}=${value}`);
  const place = placeOf(environments, target.id);
  const env = place ? [`env=${place.environment.name}`] : [];
  return [target.name, target.location, ...labels, ...env].some((field) => field.toLowerCase().includes(query));
}

/** Every place RAS deploys to. Targets that can't take releases come first; past a few, they can be searched and filtered by kind. */
export function TargetsScreen() {
  const targets = useTargets();
  const environments = useEnvironments();
  const now = useNow();
  const [params, setParams] = useSearchParams();

  if (targets.isError) {
    return (
      <Page>
        <PageHeader title="Targets" documentTitle="Targets" actions={connect} />
        <Notice tone="danger" title="Couldn't load targets" action={<Button onClick={() => void targets.refetch()}>Try again</Button>}>
          {targets.error.message}
        </Notice>
      </Page>
    );
  }

  const search = params.get("q") ?? "";
  const query = search.trim().toLowerCase();
  const onlyAttention = params.get("status") === "attention";

  // Defaults stay out of the URL, so the plain /targets link is the default view.
  function setParam(name: "q" | "kind" | "status", value: string, fallback: string) {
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

  const all = targets.data;
  const ready = all?.filter((t) => t.status === "ready").length ?? 0;
  const attention = all?.filter(needsAttention).length ?? 0;
  const kinds = [...new Set(all?.map((t) => t.kind))];
  const kind = kinds.find((k) => k === params.get("kind")) ?? "all";
  const filtering = search !== "" || kind !== "all";
  const showToolbar = (all?.length ?? 0) >= filterFrom || filtering;

  const searched = all?.filter((t) => matches(t, query, environments.data ?? []) && (!onlyAttention || needsAttention(t)));
  const shown = searched?.filter((t) => kind === "all" || t.kind === kind);
  // Anything that isn't taking releases reads first; the rest keep their order.
  const sorted = shown && [...shown.filter((t) => t.status !== "ready"), ...shown.filter((t) => t.status === "ready")];

  const meta =
    all &&
    (onlyAttention ? (
      <>
        {attention} need{attention === 1 ? "s" : ""} attention ·{" "}
        <button type="button" className={styles.metaLink} onClick={() => setParam("status", "", "")}>
          Show all
        </button>
      </>
    ) : (
      <>
        {ready} of {all.length} ready
        {attention > 0 && (
          <>
            {" · "}
            <button type="button" className={styles.metaLink} onClick={() => setParam("status", "attention", "")}>
              {attention} need{attention === 1 ? "s" : ""} attention
            </button>
          </>
        )}
      </>
    ));

  return (
    <Page>
      <PageHeader title="Targets" documentTitle="Targets" meta={meta} actions={connect} />

      {showToolbar && (
        <div className={styles.toolbar}>
          {kinds.length > 1 && (
            <SegmentedControl
              aria-label="Filter targets by kind"
              value={kind}
              onValueChange={(next) => setParam("kind", next, "all")}
              options={[
                { value: "all", label: "All", count: searched?.length },
                ...kinds.map((k) => ({ value: k, label: kindLabel[k], count: searched?.filter((t) => t.kind === k).length })),
              ]}
            />
          )}
          <SearchInput
            className={styles.search}
            aria-label="Find a target by name, location or label"
            placeholder="Name, location or label, like env=production"
            value={search}
            onValueChange={(next) => setParam("q", next, "")}
          />
        </div>
      )}

      {!sorted ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : all?.length === 0 ? (
        <EmptyState icon={<Server />} title="No targets yet" action={connect}>
          Connect a Cloudflare account or your own servers. Releases deploy to targets.
        </EmptyState>
      ) : sorted.length === 0 ? (
        <EmptyState
          icon={<SearchX />}
          title="No targets match"
          action={
            <Button variant="ghost" onClick={() => setParams({}, { replace: true })}>
              Clear filters
            </Button>
          }
        >
          Search by name, location or a label such as env=production or site=fra.
        </EmptyState>
      ) : (
        <Card padding="none">
          {sorted.map((target) => (
            <TargetLine key={target.id} target={target} now={now} />
          ))}
        </Card>
      )}
    </Page>
  );
}

function TargetLine({ target, now }: { target: Target; now: number }) {
  const status = targetStatus[target.status];

  return (
    <Link to={`/targets/${target.id}`} className={styles.line}>
      <span className={styles.name}>{target.name}</span>
      <span className={styles.muted}>{target.statusReason ?? target.location}</span>
      <span className={styles.kind}>
        <KindBadge kind={target.kind} />
      </span>
      <span className={styles.status}>
        <StatusDot state={status.state} />
        {status.label}
      </span>
      <span className={styles.seen}>
        {target.lastSeenAt && (
          <time dateTime={target.lastSeenAt} title={`Last seen ${formatDayAndClock(target.lastSeenAt)}`}>
            {formatRelative(target.lastSeenAt, now)}
          </time>
        )}
      </span>
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}
