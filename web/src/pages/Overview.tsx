// The first page answers one question: is anything moving, or waiting for
// me? It says so in a sentence, shows the path every version takes with
// how each stage stands, and gives room only to a release under way.
import { useState } from "react";
import { motion, AnimatePresence } from "motion/react";
import { Copy, Hand } from "lucide-react";
import { type Release, type Service, type State, useChecks } from "../lib/api";
import { day, list, mood, plural, short } from "../lib/format";
import { Figure, Light, Panel } from "../components/ui";
import { Ring } from "../components/charts";
import { Acts, ReleaseIt, Track, useNow } from "../components/flight";

const DAY = 86400e3;

export function Overview({ state, refresh }: { state: State; refresh: () => void }) {
  const at = Date.parse(state.at);
  const under = state.releases.filter((r) => mood(r) === "waiting" || mood(r) === "moving" || r.status === "rolling-back");
  const waiting = under.filter((r) => mood(r) === "waiting").length, moving = under.length - waiting;
  const built = state.services.filter((s) => s.waiting);
  const recent = state.releases.filter((r) => at - Date.parse(r.startedAt) < 14 * DAY);
  const back = recent.filter((r) => r.status === "rolled-back").length;
  return (
    <div className="grid gap-10">
      <header className="animate-rise pt-6 flex flex-wrap items-end gap-x-16 gap-y-8">
        <div className="min-w-0 flex-1">
          <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[15em]">{state.headline}</h1>
        </div>
        <a href="#/releases" className="flex gap-12 pb-1">
          <Count value={moving} label="moving now" color={moving ? "#fff" : undefined} pulse={moving > 0} />
          <Count value={waiting} label="waiting for a person" color={waiting ? "var(--color-wait)" : undefined} pulse={waiting > 0} />
        </a>
      </header>

      <FirstSteps />
      <AnimatePresence initial={false}>{under.map((r) => <Runway key={r.id} release={r} refresh={refresh} />)}</AnimatePresence>
      {built.map((s) => <Built key={s.name} service={s} refresh={refresh} />)}

      <Path state={state} under={under} />

      <p className="text-ash">
        {plural(recent.length, "release")} in the last 14 days{back > 0 && `, ${back} of them stopped and taken back before they did harm`}. {state.first ? `Every change since ${day(state.first)} is` : "Every change will be"} in the{" "}
        <a href="#/ledger" className="text-chalk underline decoration-white/25 underline-offset-4 hover:decoration-white">ledger</a>.
      </p>
    </div>
  );
}

// FirstSteps is what RAS still needs around it before it can release on
// its own, in the order a person sets RAS up. The next thing to do is open
// with what to do; the rest are a line each, opened on a click. It is gone
// once RAS has all of it.
function FirstSteps() {
  const checks = useChecks();
  const [open, setOpen] = useState("");
  const left = checks.filter((c) => c.state !== "ok"), done = checks.filter((c) => c.state === "ok");
  if (left.length === 0) return null;
  const shown = left.some((c) => c.name === open) ? open : left[0].name;
  return (
    <Panel className="animate-rise grid gap-4 px-7 py-6">
      <div>
        <h2 className="text-[20px] font-medium tracking-[-0.02em]">{left.length === 1 ? "One thing is left" : `${left.length} things are left`} before RAS releases on its own.</h2>
        {done.length > 0 && <p className="mt-1 text-[13px] text-smoke">In place: {list(done.map((c) => c.name))}.</p>}
      </div>
      <ol className="grid gap-1">
        {left.map((c) => (
          <li key={c.name}>
            <button className="flex w-full items-baseline gap-3 rounded-lg py-1.5 text-left" onClick={() => setOpen(c.name)} aria-expanded={c.name === shown}>
              <span className="self-center"><Light mood={c.state === "fix" ? "stopped" : "waiting"} size={7} /></span>
              <span className="text-[15px] font-medium whitespace-nowrap">{c.name}</span>
              <span className="min-w-0 truncate text-ash">{c.said}</span>
            </button>
            {c.name === shown && c.fix && (
              <div className="ml-[19px] mb-2 mt-1 flex items-start gap-3 rounded-lg border border-edge bg-black/50 px-3 py-2.5 text-[13px] text-chalk">
                <span className="min-w-0 flex-1 break-words">{c.fix}</span>
                <button className="mt-0.5 text-smoke hover:text-chalk shrink-0" onClick={() => navigator.clipboard?.writeText(c.fix!)} aria-label="Copy"><Copy size={14} /></button>
              </div>
            )}
          </li>
        ))}
      </ol>
    </Panel>
  );
}

// Count is one number that matters right now, and what it counts.
function Count({ value, label, color, pulse }: { value: number; label: string; color?: string; pulse?: boolean }) {
  return (
    <span className="grid">
      <span className="text-[52px] leading-none font-medium tracking-[-0.045em]" style={{ color: color || "var(--color-dust)", textShadow: pulse ? `0 0 28px ${color}` : undefined }}><Figure value={value} /></span>
      <span className="mt-2 text-[13px] text-smoke whitespace-nowrap">{label}</span>
    </span>
  );
}

// Path is the platform in one picture: the stages a version goes through,
// in order, and for each how many services it runs and whether they are
// on their newest version. A release under way is a light travelling into
// the stage it is entering.
function Path({ state, under }: { state: State; under: Release[] }) {
  const stages = state.services.reduce<string[]>((longest, s) => (s.path.length > longest.length ? s.path.map((st) => st.name) : longest), []);
  for (const s of state.services) for (const st of s.path) if (!stages.includes(st.name)) stages.push(st.name);
  // A release under way is entering the first stage it has not finished.
  const entering = (name: string) => under.filter((r) => r.status !== "rolling-back" && r.stages.find((st) => st.status !== "completed")?.name === name);
  return (
    <Panel className="dots px-6 py-10 overflow-x-auto">
      <div className="grid min-w-[640px]" style={{ gridTemplateColumns: `repeat(${stages.length}, minmax(0, 1fr))` }}>
        {stages.map((name, i) => {
          const here = state.services.filter((s) => s.path.some((st) => st.name === name));
          const tags = here.map((s) => ({ tag: s.live[s.path.findIndex((st) => st.name === name)], latest: s.latest }));
          const running = tags.filter((t) => t.tag).length, newest = tags.filter((t) => t.tag && t.tag === t.latest).length;
          const targets = [...new Set(here.flatMap((s) => s.path.filter((st) => st.name === name).map((st) => st.target)))];
          const machines = state.targets.filter((t) => targets.includes(t.name)).flatMap((t) => t.hosts || []);
          const arriving = entering(name), waits = arriving.some((r) => mood(r) === "waiting"), moves = arriving.some((r) => mood(r) !== "waiting");
          return (
            <a key={name} href={`#/services?on=${encodeURIComponent(name)}`} className="group relative grid justify-items-center text-center">
              {/* the track into this stage and out of it */}
              {i > 0 && (
                <span className="absolute top-[66px] left-0 right-[calc(50%+72px)] h-px bg-white/20 overflow-visible">
                  {moves && <span className="comet" />}
                  {waits && <span className="absolute right-3 -top-[13px] grid place-items-center w-[26px] h-[26px] rounded-full border border-wait bg-ink text-wait" style={{ boxShadow: "0 0 18px var(--color-wait)" }}><Hand size={12} /></span>}
                </span>
              )}
              {i < stages.length - 1 && <span className="absolute top-[66px] right-0 left-[calc(50%+72px)] h-px bg-white/20" />}
              <span className="relative transition-transform duration-300 group-hover:scale-[1.04]" style={{ filter: moves ? "drop-shadow(0 0 22px rgba(255,255,255,0.45))" : waits ? "drop-shadow(0 0 22px rgba(255,176,32,0.45))" : undefined }}>
                <Ring value={running ? newest / running : 0} size={132} color={waits ? "var(--color-wait)" : "#fff"}>
                  <span className="grid font-sans">
                    <span className="text-[38px] leading-none font-medium tracking-[-0.04em] text-chalk"><Figure value={running} /></span>
                    <span className="text-[11px] text-smoke mt-1">{running === 1 ? "service" : "services"}</span>
                  </span>
                </Ring>
              </span>
              <span className="mt-5 text-[17px] font-medium tracking-[-0.01em]">{name}</span>
              <span className="mt-1 text-[13px]" style={{ color: arriving.length ? (waits ? "var(--color-wait)" : "#fff") : running && newest < running ? "var(--color-ash)" : "var(--color-smoke)" }}>
                {arriving.length ? (waits ? `${list(arriving.map((r) => r.service))} ${arriving.length === 1 ? "waits" : "wait"} for a person` : `${list(arriving.map((r) => r.service))} arriving`)
                  : running === 0 ? "nothing runs here yet" : newest === running ? "all on their newest version" : `${running - newest} behind the newest version`}
              </span>
              <span className="mt-3 flex items-center gap-1.5 text-[12px] text-smoke">
                {machines.length === 0 ? "runs on a platform" : <>{machines.map((m) => <span key={m.id} className="w-1.5 h-1.5 rounded-full" style={{ background: m.online ? "var(--color-go)" : "var(--color-stop)", boxShadow: m.online ? "0 0 6px var(--color-go)" : "0 0 6px var(--color-stop)" }} />)}<span className="ml-1">{machines.every((m) => m.online) ? plural(machines.length, "machine") : `${machines.filter((m) => !m.online).length} of ${machines.length} not heard from`}</span></>}
              </span>
            </a>
          );
        })}
      </div>
    </Panel>
  );
}

// Runway is a release that is under way, given the room it deserves: where
// it is, what it is doing, how long until it moves by itself, and the one
// thing the reader may do.
function Runway({ release, refresh }: { release: Release; refresh: () => void }) {
  const now = useNow();
  const feel = mood(release), asks = feel === "waiting";
  const stage = release.stages.find((st) => st.status === "progressing");
  const hold = stage?.steps[stage.step]?.holdSeconds || 0;
  // The hold ends when it began plus its length; nextAt is only when RAS looks next.
  const left = stage?.since ? Math.max(0, hold - (now - Date.parse(stage.since)) / 1000) : 0;
  return (
    <motion.div layout initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, scale: 0.98 }} transition={{ duration: 0.35 }}>
      <Panel className="overflow-hidden" style={{ borderColor: asks ? "rgba(255,176,32,0.45)" : "rgba(255,255,255,0.22)", boxShadow: asks ? "0 0 70px -22px rgba(255,176,32,0.55)" : "0 0 70px -26px rgba(255,255,255,0.5)" }}>
        <div className="flex flex-wrap items-center gap-x-8 gap-y-4 px-7 py-6">
          <div className="min-w-[150px]">
            <div className="flex items-center gap-2 text-[12px] text-smoke"><Light mood={feel} pulse size={7} />{asks ? "Needs a person" : release.status === "rolling-back" ? "Rolling back" : "Moving"}</div>
            <a href={`#/releases/${release.id}`} className="mt-1 block text-[24px] font-medium tracking-[-0.03em]">{release.service}</a>
            <span className="tag">{short(release.version.tag)}</span>
          </div>
          <div className="pr-4"><Track release={release} stretch={110} /></div>
          <p className="flex-1 min-w-[200px] text-[16px] leading-snug">{release.explanation.sentence}</p>
          {left > 0 && hold > 0 && <Ring value={1 - left / hold} size={46}>{Math.ceil(left)}s</Ring>}
          <Acts release={release} refresh={refresh} size="md" />
        </div>
      </Panel>
    </motion.div>
  );
}

function Built({ service, refresh }: { service: Service; refresh: () => void }) {
  return (
    <Panel className="flex flex-wrap items-center gap-x-8 gap-y-3 px-7 py-5">
      <div className="min-w-[150px]"><a href={`#/services/${service.name}`} className="block text-[20px] font-medium tracking-[-0.02em]">{service.name}</a><span className="tag">{short(service.waiting!)}</span></div>
      <p className="flex-1 text-ash">It is built and checked. It goes out when someone asks.</p>
      <ReleaseIt service={service.name} version={service.waiting!} refresh={refresh}>Release</ReleaseIt>
    </Panel>
  );
}
