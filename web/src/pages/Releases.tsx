import { useState } from "react";
import { ArrowLeft, ChevronDown, ChevronRight, Search } from "lucide-react";
import { go, useEvents, type Release, type State } from "../lib/api";
import { ago, clock, day, mood, moodWord, plural, short, span, took } from "../lib/format";
import { cx, Empty, Field, Light, Panel, PanelHead, StateChip } from "../components/ui";
import { Bars, Lines, type Series } from "../components/charts";
import { Acts, Flight, ReleaseRow } from "../components/flight";

const DAY = 86400e3;
const filters = [["all", "All"], ["live", "Went live"], ["stopped", "Taken back"]] as const;
const hhmm = (iso: string) => clock(iso).slice(0, 5);
const dayName = (iso: string, now: number) => {
  const d = new Date(iso).toDateString();
  return d === new Date(now).toDateString() ? "Today" : d === new Date(now - DAY).toDateString() ? "Yesterday" : day(iso);
};
// how says in a few words how a release ended.
const how = (r: Release) => (r.status === "completed" ? `went live in ${span(took(r))}` : r.status === "superseded" ? "replaced by a newer one" : (r.explanation.brief || r.explanation.sentence).split(". ")[0].replace(/\.$/, ""));

// A wave is what one push set off: the releases of one project that
// started together. It reads as one line, and opens into its releases.
type Wave = { key: string; project: string; releases: Release[] };

// Releases is what was shipped and how it went: the days, newest first,
// and under each the waves of that day. What is under way sits on top,
// because someone may have to act on it.
export function Releases({ state, refresh }: { state: State; refresh: () => void }) {
  const [find, setFind] = useState("");
  const [only, setOnly] = useState<string>("all");
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const at = Date.parse(state.at), typed = find.toLowerCase();
  const projectOf = (name: string) => state.services.find((s) => s.name === name)?.origin?.path || name;
  const under = state.releases.filter((r) => !r.finishedAt);
  const finished = state.releases.filter((r) => r.finishedAt && (only === "all" || mood(r) === only) && (!typed || r.service.includes(typed) || r.version.tag.includes(typed) || r.id.includes(typed) || projectOf(r.service).toLowerCase().includes(typed)));
  const waves: Wave[] = [];
  for (const r of finished) {
    const last = waves.at(-1), project = projectOf(r.service);
    if (last && last.project === project && Math.abs(Date.parse(last.releases.at(-1)!.startedAt) - Date.parse(r.startedAt)) < 120e3) last.releases.push(r);
    else waves.push({ key: r.id, project, releases: [r] });
  }
  const days = Array.from({ length: 14 }, (_, i) => new Date(at - (13 - i) * DAY).toDateString());
  const count = (i: number, status: string) => state.releases.filter((r) => new Date(r.startedAt).toDateString() === days[i] && r.status === status).length;
  const bars = days.map((d, i) => ({ label: day(new Date(d).toISOString()), parts: [{ value: count(i, "completed"), color: "#f4f4f3", name: "went live" }, { value: count(i, "rolled-back"), color: "var(--color-stop)", name: "taken back" }] }));
  const n = (status: string) => state.releases.filter((r) => r.status === status).length;
  let shownDay = "";
  return (
    <div className="grid gap-9">
      <header className="animate-rise pt-6 flex flex-wrap items-end gap-x-16 gap-y-8">
        <div className="min-w-0 flex-1">
          <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[15em]">{plural(state.releases.length, "release")} since {day(state.first)}.</h1>
          <p className="mt-5 text-ash">{n("completed")} went live{n("rolled-back") > 0 && `, ${n("rolled-back")} were stopped and taken back before they did harm`}.</p>
        </div>
        <div className="w-[320px] max-w-full"><Bars bars={bars} height={64} /></div>
      </header>

      {under.length > 0 && (
        <Panel style={{ borderColor: "rgba(255,255,255,0.2)" }}>
          <PanelHead title="Under way" note={under.length} />
          {under.map((r) => <ReleaseRow key={r.id} release={r} refresh={refresh} />)}
        </Panel>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <div className="flex rounded-xl border border-edge p-1">{filters.map(([key, label]) => <button key={key} onClick={() => setOnly(key)} className={cx("h-8 px-3.5 rounded-lg text-[13px] transition", only === key ? "bg-chalk text-ink font-medium" : "text-ash hover:text-chalk")}>{label}</button>)}</div>
        <div className="relative w-[260px] ml-auto"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="Service, project, version or number" className="pl-8" /></div>
      </div>

      {waves.length === 0 ? <Empty>No release matches that.</Empty> : (
        <div className="grid">
          {waves.slice(0, 60).map((w) => {
            const first = w.releases.at(-1)!, name = dayName(first.startedAt, at), heads = name !== shownDay;
            shownDay = name;
            const many = w.releases.length > 1, isOpen = open[w.key];
            const back = w.releases.filter((r) => r.status === "rolled-back").length, live = w.releases.filter((r) => r.status === "completed").length;
            const one = w.releases[0];
            return (
              <div key={w.key}>
                {heads && <h2 className="mt-7 first:mt-0 mb-2 text-[15px] font-medium">{name}</h2>}
                <div onClick={() => (many ? setOpen({ ...open, [w.key]: !isOpen }) : go(`releases/${one.id}`))} className={cx("grid grid-cols-[52px_minmax(0,1.2fr)_minmax(0,2fr)_20px] items-center gap-5 h-[52px] px-4 -mx-4 rounded-xl cursor-pointer row-hover", isOpen && "bg-white/[0.035]")}>
                  <span className="font-mono text-[12px] text-smoke">{hhmm(first.startedAt)}</span>
                  <span className="flex items-center gap-3 min-w-0">
                    <Light mood={back ? "stopped" : live ? "live" : "past"} size={7} />
                    <span className="truncate text-[14.5px] font-medium">{many ? w.project : one.service}</span>
                    <span className="tag truncate">{many ? plural(w.releases.length, "service") : short(one.version.tag)}</span>
                  </span>
                  <span className={cx("truncate text-[13.5px]", back ? "text-stop" : "text-ash")}>{many ? (back ? `${live} went live, ${back} taken back` : live === w.releases.length ? `all went live` : `${live} went live`) : how(one)}</span>
                  {many ? <ChevronDown size={15} className={cx("text-smoke transition-transform", isOpen && "rotate-180")} /> : <ChevronRight size={15} className="text-dust" />}
                </div>
                {many && isOpen && (
                  <div className="ml-[72px] mb-3 border-l border-edge">
                    {w.releases.map((r) => (
                      <a key={r.id} href={`#/releases/${r.id}`} className="grid grid-cols-[minmax(0,1.2fr)_minmax(0,2fr)_20px] items-center gap-5 h-10 pl-5 pr-4 -mr-4 rounded-r-xl row-hover">
                        <span className="flex items-center gap-3 min-w-0"><Light mood={mood(r)} size={6} /><span className="truncate text-[13.5px]">{r.service}</span><span className="tag truncate">{short(r.version.tag)}</span></span>
                        <span className={cx("truncate text-[13px]", r.status === "rolled-back" ? "text-stop" : "text-smoke")}>{how(r)}</span>
                        <ChevronRight size={14} className="text-dust" />
                      </a>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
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
