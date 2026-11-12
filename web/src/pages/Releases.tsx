import { useState } from "react";
import { ArrowLeft, Search } from "lucide-react";
import { useEvents, type Release, type State } from "../lib/api";
import { ago, clock, day, mood, moodWord, plural, short, span, took } from "../lib/format";
import { cx, Empty, Field, Light, Panel, PanelHead, StateChip } from "../components/ui";
import { Lines, type Series } from "../components/charts";
import { Acts, Flight, ReleaseRow } from "../components/flight";

const filters = [["all", "All"], ["moving", "Under way"], ["live", "Went live"], ["stopped", "Rolled back"]] as const;

export function Releases({ state, refresh }: { state: State; refresh: () => void }) {
  const [find, setFind] = useState("");
  const [only, setOnly] = useState<string>("all");
  const matches = (r: Release) => (only === "all" || mood(r) === only || (only === "moving" && mood(r) === "waiting")) && (!find || r.service.includes(find.toLowerCase()) || r.version.tag.includes(find) || r.id.includes(find));
  const shown = state.releases.filter(matches).slice(0, 80);
  const n = (status: string) => state.releases.filter((r) => r.status === status).length;
  return (
    <div className="grid gap-5">
      <header className="animate-rise flex flex-wrap items-end gap-6 pt-2">
        <div>
          <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em]">{plural(state.releases.length, "release")} since {day(state.first)}.</h1>
          <p className="mt-3 text-ash">{n("completed")} went live, {n("rolled-back")} were rolled back, {n("superseded")} were replaced by a newer one.</p>
        </div>
        <div className="ml-auto flex items-center gap-3">
          <div className="flex rounded-lg border border-edge p-0.5">{filters.map(([key, label]) => <button key={key} onClick={() => setOnly(key)} className={cx("h-8 px-3 rounded-md text-[12.5px] transition", only === key ? "bg-white/10 text-chalk" : "text-smoke hover:text-chalk")}>{label}</button>)}</div>
          <div className="relative w-[240px]"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="Service, version or number" className="pl-8" /></div>
        </div>
      </header>
      <Panel>{shown.length ? shown.map((r) => <ReleaseRow key={r.id} release={r} refresh={refresh} />) : <Empty>No release matches that.</Empty>}</Panel>
    </div>
  );
}

const eventMood = (type: string) => (type.includes("failed") || type === "action.denied" || type.includes("rollback") || type.includes("rolled_back") || type === "stage.reverted" ? "stopped" : type === "release.completed" ? "live" : type === "gate.waiting" || type === "release.paused" ? "waiting" : "past");

export function ReleasePage({ state, id, refresh }: { state: State; id: string; refresh: () => void }) {
  const r = state.releases.find((x) => x.id === id);
  const events = useEvents(id, 300);
  if (!r) return <Empty>RAS has no release {id}.</Empty>;
  const feel = mood(r);
  const charts = (["error-rate", "p95-latency"] as const).map((metric) => {
    const points = (r.trend || []).flatMap((reading) => reading.results.filter((x) => x.metric === metric).map((x) => ({ t: Date.parse(reading.at), ...x })));
    const series: Series[] = [{ name: "new version", color: "#fff", points: points.map((p) => [p.t, p.candidate]) }];
    if (points.some((p) => p.stable != null)) series.push({ name: "version before", color: "#6a6a69", dashed: true, points: points.filter((p) => p.stable != null).map((p) => [p.t, p.stable as number]) });
    return { metric, points, series, limit: points.at(-1)?.limit };
  }).filter((c) => c.points.length > 0);
  return (
    <div className="grid gap-5">
      <a href="#/releases" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit"><ArrowLeft size={13} /> Releases</a>
      <header className="animate-rise">
        <div className="flex flex-wrap items-center gap-3">
          <StateChip mood={feel}>{moodWord(r)}</StateChip>
          <a href={`#/services/${r.service}`} className="font-medium hover:underline">{r.service}</a>
          <span className="tag">{r.version.tag}</span>
          <span className="label">{r.id}, started by {state.names[r.startedBy] || r.startedBy} {ago(r.startedAt, Date.parse(state.at))}{r.finishedAt && `, took ${span(took(r))}`}</span>
        </div>
        <h1 className="mt-4 text-[32px] leading-[1.15] font-medium tracking-[-0.03em] max-w-[24em]">{r.explanation.sentence}</h1>
        <div className="mt-5"><Acts release={r} refresh={refresh} all size="md" /></div>
      </header>

      <Panel className="dots p-5"><Flight release={r} /></Panel>

      {charts.length > 0 && (
        <div className="grid xl:grid-cols-2 gap-5">
          {charts.map((c) => (
            <Panel key={c.metric}>
              <PanelHead title={c.metric === "error-rate" ? "Error rate while it moved" : "p95 latency while it moved"} right={<span className="flex items-center gap-4 label">{c.series.map((s) => <span key={s.name} className="flex items-center gap-1.5"><span className="w-3 h-0.5 rounded" style={{ background: s.color }} />{s.name}</span>)}</span>} />
              <div className="p-4"><Lines series={c.series} limit={c.limit} unit={c.metric === "error-rate" ? "%" : "ms"} ticks={(x) => clock(new Date(x).toISOString())} /></div>
            </Panel>
          ))}
        </div>
      )}

      <div className="grid xl:grid-cols-[minmax(0,1.6fr)_minmax(300px,1fr)] gap-5 items-start">
        <Panel>
          <PanelHead title="What happened" note={events ? plural(events.length, "event") : undefined} />
          <div className="relative py-2">
            <div className="absolute left-[27px] top-4 bottom-4 w-px bg-edge" />
            {(events || []).map((e) => (
              <div key={e.seq} className="relative flex gap-3 px-5 py-1.5">
                <span className="relative mt-[5px] grid place-items-center w-4 shrink-0"><span className="bg-coal p-[3px] rounded-full"><Light mood={eventMood(e.type)} size={6} /></span></span>
                <span className="font-mono text-[11.5px] text-smoke mt-[3px] w-[58px] shrink-0">{clock(e.at)}</span>
                <p className={cx("text-[13px] leading-snug", eventMood(e.type) === "stopped" && "text-stop")}>{e.summary}</p>
              </div>
            ))}
            {!events && <Empty>Reading the ledger…</Empty>}
          </div>
        </Panel>
        <Panel>
          <PanelHead title="The version" />
          <dl className="p-5 grid gap-4 text-[13px]">
            {r.version.commit && <div><dt className="label">Commit</dt><dd className="font-mono text-[12.5px] break-all">{r.version.commit}</dd></div>}
            {r.version.ref && <div><dt className="label">Image</dt><dd className="font-mono text-[12.5px] break-all text-ash">{r.version.ref}</dd></div>}
            <div><dt className="label">Handed over</dt><dd>by {state.names[r.version.pushedBy] || r.version.pushedBy}, {day(r.version.pushedAt)} at {clock(r.version.pushedAt)}</dd></div>
            <div><dt className="label">Version</dt><dd className="font-mono text-[12.5px]">{short(r.version.tag)}</dd></div>
          </dl>
        </Panel>
      </div>
    </div>
  );
}
