import { ArrowLeft, ArrowUpRight, GitBranch } from "lucide-react";
import { useEvents, type Release, type State } from "../lib/api";
import { ago, clock, day, mood, moodWord, plural, short, span, took } from "../lib/format";
import { cx, Empty, Figure, Light, Panel, PanelHead, StateChip, Tip } from "../components/ui";
import { Bars, Lines, type Series } from "../components/charts";
import { Acts, Flight, ReleaseRow } from "../components/flight";

const DAY = 86400e3;
const byHand = "set up by hand";
// how says in a few words how a release ended, or where it is.
const how = (r: Release) => (r.status === "completed" ? `went live in ${span(took(r))}` : r.status === "superseded" ? "replaced by a newer one" : !r.finishedAt ? r.explanation.brief || r.explanation.sentence : (r.explanation.brief || r.explanation.sentence).split(". ")[0].replace(/\.$/, ""));
const markColor = (r: Release) => ({ moving: "#fff", waiting: "var(--color-wait)", live: "rgba(255,255,255,0.85)", stopped: "var(--color-stop)", past: "rgba(255,255,255,0.22)" }[mood(r)]);

// A wave is what one push set off: the releases of one project that
// started together.
function wavesOf(releases: Release[]) {
  const waves: Release[][] = [];
  for (const r of releases) {
    const last = waves.at(-1);
    if (last && Math.abs(Date.parse(last.at(-1)!.startedAt) - Date.parse(r.startedAt)) < 120e3) last.push(r);
    else waves.push([r]);
  }
  return waves;
}

// Releases is what was shipped and how it went, the way a team thinks of
// it: by project first, and inside a project one lane for each service
// with its releases along time. What is under way sits on top.
export function Releases({ state, refresh, within }: { state: State; refresh: () => void; within: string }) {
  const at = Date.parse(state.at);
  const projectOf = (name: string) => state.services.find((s) => s.name === name)?.origin?.path || byHand;
  const mine = state.releases.filter((r) => !within || projectOf(r.service) === within);
  const under = mine.filter((r) => !r.finishedAt);
  const n = (status: string) => mine.filter((r) => r.status === status).length;
  const days = Array.from({ length: 14 }, (_, i) => new Date(at - (13 - i) * DAY).toDateString());
  const count = (i: number, status: string) => mine.filter((r) => new Date(r.startedAt).toDateString() === days[i] && r.status === status).length;
  const bars = days.map((d, i) => ({ label: day(new Date(d).toISOString()), parts: [{ value: count(i, "completed"), color: "#f4f4f3", name: "went live" }, { value: count(i, "rolled-back"), color: "var(--color-stop)", name: "taken back" }] }));
  const projects = [...new Set(state.services.map((s) => projectOf(s.name)))];
  return (
    <div className="grid gap-9">
      {within && <a href="#/releases" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit -mb-4"><ArrowLeft size={13} /> Projects</a>}
      <header className="animate-rise pt-6 flex flex-wrap items-end gap-x-16 gap-y-8">
        <div className="min-w-0 flex-1">
          <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[15em]">{within ? within : `${plural(mine.length, "release")} since ${day(state.first)}.`}</h1>
          <p className="mt-5 text-ash">{within && `${plural(mine.length, "release")}. `}{n("completed")} went live{n("rolled-back") > 0 && `, ${n("rolled-back")} ${n("rolled-back") === 1 ? "was" : "were"} stopped and taken back before ${n("rolled-back") === 1 ? "it" : "they"} did harm`}.</p>
        </div>
        <div className="w-[320px] max-w-full"><Bars bars={bars} height={64} /></div>
      </header>

      {under.length > 0 && (
        <Panel style={{ borderColor: "rgba(255,255,255,0.2)" }}>
          <PanelHead title="Under way" note={under.length} />
          {under.map((r) => <ReleaseRow key={r.id} release={r} refresh={refresh} />)}
        </Panel>
      )}

      {within ? <Lanes state={state} releases={mine} at={at} /> : (
        <div className="grid gap-4 grid-cols-[repeat(auto-fill,minmax(330px,1fr))]">
          {projects.map((project) => <ProjectReleases key={project} project={project} releases={state.releases.filter((r) => projectOf(r.service) === project)} at={at} />)}
        </div>
      )}
    </div>
  );
}

// ProjectReleases is one repository's shipping at a glance: how much, how
// the last pushes ended, and what the newest one did.
function ProjectReleases({ project, releases, at }: { project: string; releases: Release[]; at: number }) {
  const waves = wavesOf(releases), shown = waves.slice(0, 16).reverse();
  const back = releases.filter((r) => r.status === "rolled-back").length;
  const moving = releases.some((r) => !r.finishedAt);
  const newest = waves[0];
  const said = !newest ? "nothing released yet"
    : newest.some((r) => !r.finishedAt) ? "releasing now"
    : newest.some((r) => r.status === "rolled-back") ? `${newest.length === 1 ? newest[0].service : plural(newest.filter((r) => r.status === "rolled-back").length, "service")} taken back ${ago(newest[0].startedAt, at)}`
    : `${newest.length === 1 ? newest[0].service : `all ${newest.length}`} went live ${ago(newest[0].startedAt, at)}`;
  return (
    <a href={`#/releases?in=${encodeURIComponent(project)}`} className="group panel p-6 transition duration-300 hover:border-white/25 hover:-translate-y-0.5" style={moving ? { borderColor: "rgba(255,255,255,0.3)", boxShadow: "0 0 50px -22px rgba(255,255,255,0.5)" } : undefined}>
      <div className="flex items-center gap-2 text-ash text-[13px]">{project !== byHand && <GitBranch size={13} />}<span className="truncate">{project}</span><ArrowUpRight size={14} className="ml-auto opacity-0 group-hover:opacity-100 transition" /></div>
      <div className="mt-5 flex items-end gap-3">
        <span className="text-[56px] leading-[0.9] font-medium tracking-[-0.05em]"><Figure value={releases.length} /></span>
        <span className="pb-1.5 text-smoke text-[13px]">{releases.length === 1 ? "release" : "releases"}{back > 0 && <span className="text-stop">, {back} taken back</span>}</span>
      </div>
      {/* the last pushes, oldest on the left: a mark for each, red when something of it was taken back */}
      <div className="mt-6 flex items-end gap-[5px] h-7">
        {shown.map((wave) => {
          const bad = wave.some((r) => r.status === "rolled-back"), going = wave.some((r) => !r.finishedAt);
          return <span key={wave[0].id} className={cx("w-[9px] rounded-[3px]", going && "animate-pulse")} style={{ height: 10 + Math.min(18, wave.length * 2), background: going ? "#fff" : bad ? "var(--color-stop)" : "rgba(255,255,255,0.8)", boxShadow: bad ? "0 0 8px var(--color-stop)" : undefined }} />;
        })}
        {shown.length === 0 && <span className="h-px w-full bg-edge self-center" />}
      </div>
      <p className="mt-4 text-[13px]" style={{ color: moving ? "#fff" : newest?.some((r) => r.status === "rolled-back") ? "var(--color-stop)" : "var(--color-smoke)" }}>{said}</p>
    </a>
  );
}

// Lanes is a project's releases as its services lived them: one lane for
// each service, its releases along it from the oldest to the newest, each
// one a mark that opens the release.
function Lanes({ state, releases, at }: { state: State; releases: Release[]; at: number }) {
  const services = [...new Set(releases.map((r) => r.service))].sort((a, b) => state.services.findIndex((s) => s.name === a) - state.services.findIndex((s) => s.name === b));
  return (
    <Panel className="px-6 py-3">
      {services.map((name) => {
        const own = releases.filter((r) => r.service === name), shown = own.slice(0, 22).reverse(), newest = own[0];
        return (
          <div key={name} className="grid grid-cols-[minmax(150px,220px)_minmax(0,1fr)_minmax(0,300px)] items-center gap-6 h-[58px] border-b border-edge last:border-0">
            <a href={`#/services/${name}`} className="truncate text-[14.5px] font-medium hover:underline">{name}</a>
            <div className="flex items-center gap-[6px] overflow-hidden">
              {shown.map((r) => (
                <Tip key={r.id} text={<span><span className="font-mono">{short(r.version.tag)}</span>, {day(r.startedAt)} {clock(r.startedAt).slice(0, 5)}: {how(r)}</span>}>
                  <a href={`#/releases/${r.id}`} className={cx("shrink-0 w-[14px] h-[22px] rounded-[4px] transition hover:scale-125", !r.finishedAt && "animate-pulse")} style={{ background: markColor(r), boxShadow: mood(r) === "stopped" ? "0 0 8px var(--color-stop)" : r === newest && mood(r) === "live" ? "0 0 10px rgba(255,255,255,0.5)" : undefined }} aria-label={`${r.id}: ${how(r)}`} />
                </Tip>
              ))}
            </div>
            <a href={`#/releases/${newest.id}`} className={cx("truncate text-right text-[13px] hover:text-chalk", newest.status === "rolled-back" ? "text-stop" : "text-smoke")}>{how(newest)}, {ago(newest.startedAt, at)}</a>
          </div>
        );
      })}
      {services.length === 0 && <Empty>Nothing of it was released yet.</Empty>}
    </Panel>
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
    const last = points.at(-1);
    return { metric, points, series, limit: last && !last.noLimit ? last.limit : undefined };
  }).filter((c) => c.points.length > 0);
  return (
    <div className="grid gap-5">
      <a href={`#/releases?in=${encodeURIComponent(state.services.find((x) => x.name === r.service)?.origin?.path || byHand)}`} className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit"><ArrowLeft size={13} /> {state.services.find((x) => x.name === r.service)?.origin?.path || "Releases"}</a>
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
