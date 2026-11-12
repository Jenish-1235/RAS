import { motion, AnimatePresence } from "motion/react";
import { ArrowUpRight } from "lucide-react";
import { call, useEvents, type Release, type Service, type State } from "../lib/api";
import { ago, day, median, mood, short, span, took } from "../lib/format";
import { Button, Empty, Figure, Light, Panel, PanelHead } from "../components/ui";
import { Bars, Ring, Spark, type Bar } from "../components/charts";
import { Acts, Lamps, ReleaseRow, Track, useNow } from "../components/flight";

const DAY = 86400e3;

export function Overview({ state, refresh }: { state: State; refresh: () => void }) {
  const at = Date.parse(state.at);
  const waiting = state.releases.filter((r) => mood(r) === "waiting");
  const moving = state.releases.filter((r) => mood(r) === "moving" || r.status === "rolling-back");
  const built = state.services.filter((s) => s.waiting);
  const recent = state.releases.filter((r) => r.finishedAt).slice(0, 6);

  // The last fourteen days, a day at a time.
  const days = Array.from({ length: 14 }, (_, i) => new Date(at - (13 - i) * DAY).toDateString());
  const on = (r: Release) => days.indexOf(new Date(r.startedAt).toDateString());
  const count = (test: (r: Release) => boolean) => days.map((_, i) => state.releases.filter((r) => on(r) === i && test(r)).length);
  const live = count((r) => r.status === "completed"), back = count((r) => r.status === "rolled-back"), other = count((r) => r.status !== "completed" && r.status !== "rolled-back");
  const total = live.map((n, i) => n + back[i] + other[i]);
  const bars: Bar[] = days.map((d, i) => ({ label: day(new Date(d).toISOString()), parts: [{ value: live[i], color: "#f4f4f3", name: "went live" }, { value: back[i], color: "var(--color-stop)", name: "rolled back" }, { value: other[i], color: "#3a3a39", name: "replaced or moving" }] }));
  const ended = state.releases.filter((r) => r.status === "completed" || r.status === "rolled-back");
  const wentLive = ended.length ? (100 * ended.filter((r) => r.status === "completed").length) / ended.length : 100;
  const durations = state.releases.filter((r) => r.status === "completed").map(took);
  const machines = state.targets.flatMap((t) => t.hosts || []);

  return (
    <div className="grid gap-5">
      <header className="animate-rise pt-2 pb-1">
        <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em] max-w-[18em]">{state.headline}</h1>
        <p className="mt-3 text-ash">{state.services.length} services{machines.length > 0 && ` on ${machines.length} machines, ${machines.filter((m) => m.online).length} of them online`}. Every change since {day(state.first)} is in the ledger.</p>
      </header>

      <div className="grid grid-cols-2 xl:grid-cols-4 gap-4">
        <Stat title="Releases in 14 days" value={total.reduce((a, b) => a + b, 0)} series={total} />
        <Stat title="Went live" value={wentLive} digits={1} unit="%" series={live.map((n, i) => (n + back[i] ? (100 * n) / (n + back[i]) : 100))} color="var(--color-go)" />
        <Stat title="Median time to every stage" text={span(median(durations))} series={state.releases.filter((r) => r.status === "completed").slice(0, 20).reverse().map(took)} />
        <Stat title="Bad versions stopped" value={back.reduce((a, b) => a + b, 0)} series={back} color="var(--color-stop)" />
      </div>

      <AnimatePresence initial={false}>
        {waiting.map((r) => <Runway key={r.id} release={r} refresh={refresh} />)}
        {moving.map((r) => <Runway key={r.id} release={r} refresh={refresh} />)}
      </AnimatePresence>

      {built.length > 0 && (
        <Panel>
          <PanelHead title="Built, and waiting to be released" note={built.length} />
          {built.map((s) => <Built key={s.name} service={s} refresh={refresh} />)}
        </Panel>
      )}

      <div className="grid xl:grid-cols-[minmax(0,1.7fr)_minmax(320px,1fr)] gap-5 items-start">
        <div className="grid gap-5 min-w-0">
          <Panel className="dots">
            <PanelHead title="What runs where" note="a lit lamp is the newest version" right={<a href="#/services" className="label hover:text-chalk inline-flex items-center gap-1">All services <ArrowUpRight size={12} /></a>} />
            <Lamps services={state.services} />
          </Panel>
          <Panel>
            <PanelHead title="Shipping" note="releases a day, by how they ended" />
            <div className="p-5"><Bars bars={bars} /></div>
          </Panel>
          <Panel>
            <PanelHead title="Latest to finish" right={<a href="#/releases" className="label hover:text-chalk inline-flex items-center gap-1">All releases <ArrowUpRight size={12} /></a>} />
            {recent.length ? recent.map((r) => <ReleaseRow key={r.id} release={r} refresh={refresh} />) : <Empty>Nothing was released yet.</Empty>}
          </Panel>
        </div>
        <Activity state={state} />
      </div>
    </div>
  );
}

function Stat({ title, value, text, digits, unit, series, color = "#fff" }: { title: string; value?: number; text?: string; digits?: number; unit?: string; series: number[]; color?: string }) {
  return (
    <Panel className="p-5 animate-rise">
      <div className="label">{title}</div>
      <div className="mt-2 flex items-end justify-between gap-3">
        <div className="text-[34px] leading-none font-medium tracking-[-0.04em]">{text ?? <Figure value={value || 0} digits={digits} unit={unit} />}</div>
        <Spark values={series} color={color} width={96} height={34} />
      </div>
    </Panel>
  );
}

// Runway is a release that is under way, given room: where it is, what it
// is doing, how long until it moves by itself, and what the reader may do.
function Runway({ release, refresh }: { release: Release; refresh: () => void }) {
  const now = useNow();
  const feel = mood(release), asks = feel === "waiting";
  const stage = release.stages.find((st) => st.status === "progressing");
  const hold = stage?.steps[stage.step]?.holdSeconds || 0;
  const left = release.explanation.nextAt ? Math.max(0, (Date.parse(release.explanation.nextAt) - now) / 1000) : 0;
  return (
    <motion.div layout initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, scale: 0.98 }} transition={{ duration: 0.35 }}>
      <Panel className="overflow-hidden" style={{ borderColor: asks ? "rgba(255,176,32,0.45)" : "rgba(255,255,255,0.22)", boxShadow: asks ? "0 0 60px -20px rgba(255,176,32,0.5)" : "0 0 60px -24px rgba(255,255,255,0.45)" }}>
        <div className="flex flex-wrap items-center gap-x-8 gap-y-4 px-6 py-5">
          <div className="min-w-[150px]">
            <div className="flex items-center gap-2 label"><Light mood={feel} pulse size={7} />{asks ? "Needs a person" : release.status === "rolling-back" ? "Rolling back" : "Moving"}</div>
            <a href={`#/releases/${release.id}`} className="mt-1 block text-[22px] font-medium tracking-[-0.03em]">{release.service}</a>
            <span className="tag">{short(release.version.tag)}</span>
          </div>
          <div className="pr-4"><Track release={release} stretch={110} /></div>
          <p className="flex-1 min-w-[200px] text-[15px] leading-snug">{release.explanation.sentence}</p>
          {left > 0 && hold > 0 && <Ring value={1 - left / hold} size={46}>{Math.ceil(left)}s</Ring>}
          <Acts release={release} refresh={refresh} size="md" />
        </div>
      </Panel>
    </motion.div>
  );
}

function Built({ service, refresh }: { service: Service; refresh: () => void }) {
  return (
    <div className="flex items-center gap-6 px-5 h-[60px] border-b border-edge last:border-0">
      <div className="min-w-[160px]"><a href={`#/services/${service.name}`} className="block font-medium">{service.name}</a><span className="tag">{short(service.waiting!)}</span></div>
      <p className="flex-1 text-ash text-[13px]">It is built and checked. It goes out when someone asks.</p>
      <Button kind="solid" size="sm" onClick={() => call("POST", "/api/releases", { service: service.name, version: service.waiting }).then(refresh).catch(() => {})}>Release</Button>
    </div>
  );
}

const eventMood = (type: string) => (type.includes("failed") || type === "action.denied" || type.includes("rollback") || type.includes("rolled_back") ? "stopped" : type === "release.completed" || type === "job.ran" ? "live" : type === "gate.waiting" || type === "release.paused" ? "waiting" : "past");

function Activity({ state }: { state: State }) {
  const events = useEvents("", 40);
  // A job that ran on schedule is the ledger's business, not news.
  const shown = events ? [...events].reverse().filter((e) => e.type !== "job.ran").slice(0, 16) : [];
  return (
    <Panel className="xl:sticky xl:top-20">
      <PanelHead title="As it happens" right={<a href="#/ledger" className="label hover:text-chalk inline-flex items-center gap-1">Ledger <ArrowUpRight size={12} /></a>} />
      <div className="relative py-2">
        <div className="absolute left-[27px] top-4 bottom-4 w-px bg-edge" />
        <AnimatePresence initial={false}>
          {shown.map((e) => (
            <motion.div key={e.seq} layout initial={{ opacity: 0, x: -8 }} animate={{ opacity: 1, x: 0 }} className="relative flex gap-3 px-5 py-2">
              <span className="relative mt-[5px] grid place-items-center w-4 shrink-0"><span className="bg-coal p-[3px] rounded-full"><Light mood={eventMood(e.type)} size={6} /></span></span>
              <div className="min-w-0">
                <p className="text-[13px] leading-snug">{e.summary}</p>
                <p className="label mt-0.5">{state.names[e.actor] || e.actor}, {ago(e.at, Date.parse(state.at))}</p>
              </div>
            </motion.div>
          ))}
        </AnimatePresence>
        {!events && <Empty>Reading the ledger…</Empty>}
      </div>
    </Panel>
  );
}
