import { useState } from "react";
import { ArrowLeft, ArrowUpRight, GitBranch, Search } from "lucide-react";
import { type Check, type Service, type State } from "../lib/api";
import { ago, list, plural, short, span, took } from "../lib/format";
import { cx, Empty, Field, Figure, Light, Panel, PanelHead, Tip } from "../components/ui";
import { Bars, Lines, Ring, type Series } from "../components/charts";
import { ReleaseIt, ReleaseRow } from "../components/flight";

const healthMood = (s: Service) => (!s.health || s.health.state === "quiet" ? "past" : s.health.state === "healthy" ? "live" : s.health.state === "burning" ? "waiting" : "stopped");

const byHand = "set up by hand";
const projectOf = (s: Service) => s.origin?.path || byHand;
const link = (within: string, on: string) => `#/services${within || on ? "?" : ""}${new URLSearchParams({ ...(within && { in: within }), ...(on && { on }) })}`;

// Services is the system as its teams made it. The first view is the
// projects, one tile each. A project's services are one step in. A stage
// picked at the top narrows either view to what runs there.
export function Services({ state, on, within }: { state: State; on: string; within: string }) {
  const [find, setFind] = useState("");
  const stages = state.services.reduce<string[]>((longest, s) => (s.path.length > longest.length ? s.path.map((st) => st.name) : longest), []);
  for (const s of state.services) for (const st of s.path) if (!stages.includes(st.name)) stages.push(st.name);
  const stage = stages.includes(on) ? on : "";
  const typed = find.toLowerCase();
  const tagOn = (s: Service, name: string) => s.live[s.path.findIndex((st) => st.name === name)];
  const isBehind = (s: Service) => (stage ? Boolean(tagOn(s, stage)) && tagOn(s, stage) !== s.latest : s.live.some((tag) => tag && tag !== s.latest));
  const there = state.services.filter((s) => (!stage || s.path.some((st) => st.name === stage)) && (!within || projectOf(s) === within));
  const shown = there.filter((s) => !typed || s.name.includes(typed) || projectOf(s).toLowerCase().includes(typed));
  const behind = there.filter(isBehind).length;
  const projects = new Map<string, Service[]>();
  for (const s of shown) projects.set(projectOf(s), [...(projects.get(projectOf(s)) || []), s]);
  // A project is opened, or something was typed: then it is services that are shown.
  const flat = Boolean(within || typed);
  const where = stage ? ` on ${stage}` : "";
  return (
    <div className="grid gap-9">
      {within && <a href={link("", stage)} className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit -mb-4"><ArrowLeft size={13} /> Projects</a>}
      <header className="animate-rise pt-6">
        <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[16em]">
          {within ? within === byHand ? `${plural(there.length, "service")} set up by hand${where}.` : <>{within}{where && <span className="text-ash">{where}</span>}</>
            : `${plural(there.length, "service")} in ${plural(new Set(there.map(projectOf)).size, "project")}${where}.`}
        </h1>
        <p className="mt-5 text-ash">{within && within !== byHand && `${plural(there.length, "service")}. `}{behind === 0 ? (stage ? "All on their newest version." : "Every stage is on its newest version.") : `${behind} ${stage ? "behind their newest version." : "with a stage behind its newest version."}`}</p>
      </header>

      <div className="flex flex-wrap items-center gap-3">
        <div className="flex rounded-xl border border-edge p-1">
          {["", ...stages].map((name) => (
            <a key={name} href={link(within, name)} className={cx("h-8 px-3.5 grid place-items-center rounded-lg text-[13px] transition", name === stage ? "bg-chalk text-ink font-medium" : "text-ash hover:text-chalk")}>{name || "Everywhere"}</a>
          ))}
        </div>
        <div className="relative w-[240px] ml-auto"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="Find a service" className="pl-8" /></div>
      </div>

      {shown.length === 0 && <Empty>{typed ? "No service is called that." : "Nothing runs there."}</Empty>}
      {flat ? (
        <div className="grid gap-9">
          {[...projects].map(([project, services]) => (
            <section key={project}>
              {!within && <h2 className="text-[15px] font-medium flex items-center gap-2 mb-3">{project !== byHand && <GitBranch size={13} className="text-smoke" />}{project}</h2>}
              <div className="grid gap-2.5 grid-cols-[repeat(auto-fill,minmax(230px,1fr))]">{services.map((s) => <Tile key={s.name} service={s} stage={stage} />)}</div>
            </section>
          ))}
        </div>
      ) : (
        <div className="grid gap-4 grid-cols-[repeat(auto-fill,minmax(310px,1fr))]">
          {[...projects].map(([project, services]) => <ProjectTile key={project} project={project} services={services} stages={stage ? [stage] : stages} href={link(project, stage)} behind={services.filter(isBehind).length} />)}
        </div>
      )}
    </div>
  );
}

// ProjectTile is one repository: how many services it has, how they stand
// on each stage, and whether anything of it is moving or waiting.
function ProjectTile({ project, services, stages, href, behind }: { project: string; services: Service[]; stages: string[]; href: string; behind: number }) {
  const moving = services.filter((s) => s.active).length, waits = services.filter((s) => s.waiting).length;
  const unwell = services.filter((s) => s.health && s.health.state !== "healthy" && s.health.state !== "quiet").length;
  return (
    <a href={href} className="group panel p-6 transition duration-300 hover:border-white/25 hover:-translate-y-0.5" style={moving ? { borderColor: "rgba(255,255,255,0.3)", boxShadow: "0 0 50px -22px rgba(255,255,255,0.5)" } : waits ? { borderColor: "rgba(255,176,32,0.4)" } : undefined}>
      <div className="flex items-center gap-2 text-ash text-[13px]">{project !== byHand && <GitBranch size={13} />}<span className="truncate">{project}</span><ArrowUpRight size={14} className="ml-auto opacity-0 group-hover:opacity-100 transition" /></div>
      <div className="mt-5 flex items-end gap-3">
        <span className="text-[56px] leading-[0.9] font-medium tracking-[-0.05em]"><Figure value={services.length} /></span>
        <span className="pb-1.5 text-smoke text-[13px]">{services.length === 1 ? "service" : "services"}</span>
      </div>
      <div className="mt-6 flex gap-4">
        {stages.map((name) => {
          const on = services.filter((s) => s.path.some((st) => st.name === name));
          if (on.length === 0) return null;
          const tags = on.map((s) => ({ tag: s.live[s.path.findIndex((st) => st.name === name)], latest: s.latest }));
          const running = tags.filter((t) => t.tag).length, newest = tags.filter((t) => t.tag && t.tag === t.latest).length;
          return (
            <Tip key={name} text={running === 0 ? `Nothing of it runs on ${name}` : newest === running ? `All ${running} on their newest version on ${name}` : `${running - newest} of ${running} behind on ${name}`}>
              <span className="grid gap-1.5 flex-1 min-w-0">
                <span className="h-[5px] rounded-full overflow-hidden bg-white/10"><span className="block h-full rounded-full bg-chalk transition-all duration-700" style={{ width: `${running ? (100 * newest) / on.length : 0}%` }} /></span>
                <span className="text-[11px] text-smoke truncate">{name}</span>
              </span>
            </Tip>
          );
        })}
      </div>
      <p className="mt-5 text-[13px]" style={{ color: moving ? "#fff" : waits || unwell ? "var(--color-wait)" : "var(--color-smoke)" }}>
        {moving ? `${plural(moving, "release")} moving` : waits ? `${plural(waits, "version waits", "versions wait")} to be released` : unwell ? `${unwell} not healthy` : behind ? `${behind} behind the newest version` : "all on their newest version"}
      </p>
    </a>
  );
}

// Tile is one service, said as briefly as it can be: its name, how it is
// doing, and either where it stands on every stage or what runs on the
// one that was picked.
function Tile({ service: s, stage }: { service: Service; stage: string }) {
  const i = s.path.findIndex((st) => st.name === stage);
  const tag = i >= 0 ? s.live[i] : undefined;
  return (
    <a href={`#/services/${s.name}`} className="group rounded-xl border border-edge bg-white/[0.015] px-4 py-3.5 transition hover:border-white/25 hover:bg-white/[0.04]">
      <span className="flex items-center gap-2.5">
        <Light mood={s.active ? "moving" : healthMood(s)} pulse={Boolean(s.active)} size={7} />
        <span className="truncate text-[14px] font-medium">{s.name}</span>
        {s.waiting && <span className="ml-auto text-[11px] text-wait whitespace-nowrap">waits</span>}
      </span>
      {stage ? (
        <span className="mt-2.5 block font-mono text-[12px] truncate" style={{ color: !tag ? "var(--color-dust)" : tag === s.latest ? "var(--color-ash)" : "var(--color-wait)" }}>{tag ? `${short(tag)}${tag === s.latest ? "" : ", behind"}` : "not started here"}</span>
      ) : (
        <span className="mt-3 flex items-center gap-1.5">
          {s.path.map((st, j) => {
            const live = s.live[j], newest = live && live === s.latest;
            return <Tip key={st.name} text={live ? `${st.name} runs ${short(live)}${newest ? "" : ", behind the newest"}` : `Nothing runs on ${st.name}`}><span className="h-[5px] flex-1 max-w-9 rounded-full" style={live ? { background: newest ? "rgba(255,255,255,0.9)" : "rgba(255,255,255,0.28)" } : { border: "1px solid rgba(255,255,255,0.18)" }} /></Tip>;
          })}
        </span>
      )}
    </a>
  );
}

const stepWords = (s: { run?: string; weight?: number; holdSeconds?: number }) => (s.run ? `run ${s.run}` : `${s.weight}%${s.holdSeconds ? ` for ${span(s.holdSeconds)}` : ""}`);

// checkWords says when a check takes a version back: past a limit, or
// worse than the version before by a share, whichever the check says.
const checkWords = (c: Check) => {
  const what = c.metric === "error-rate" ? "errors" : "p95";
  const limits = [c.max ? (c.metric === "error-rate" ? `pass ${c.max}%` : `pass ${c.max} ms`) : "", c.maxIncreasePercent ? `worsen ${c.maxIncreasePercent}%` : ""].filter(Boolean);
  return `${what} ${limits.join(" or ")}`;
};

export function ServicePage({ state, name, refresh }: { state: State; name: string; refresh: () => void }) {
  const s = state.services.find((x) => x.name === name);
  if (!s) return <Empty>RAS has no service called {name}.</Empty>;
  const history = state.releases.filter((r) => r.service === s.name);
  const bars = history.slice(0, 30).reverse().map((r) => ({ label: `${r.id}, ${short(r.version.tag)}`, parts: [{ value: Math.max(1, Math.round(took(r))), color: r.status === "completed" ? "#f4f4f3" : r.status === "rolled-back" ? "var(--color-stop)" : "#3a3a39", name: `seconds, ${r.status.replace("-", " ")}` }] }));
  const h = s.health;
  return (
    <div className="grid gap-5">
      <a href={link(projectOf(s), "")} className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit"><ArrowLeft size={13} /> {projectOf(s)}</a>
      <header className="animate-rise flex flex-wrap items-end gap-6">
        <div>
          <div className="flex items-center gap-3"><Light mood={healthMood(s)} pulse={Boolean(s.active)} size={10} /><h1 className="text-[40px] leading-none font-medium tracking-[-0.035em]">{s.name}</h1></div>
          <p className="mt-3 text-ash flex items-center gap-2">{s.origin && <><GitBranch size={13} />{s.origin.path}</>}{s.commit && <span className="tag">{s.commit.slice(0, 8)}</span>}{s.port && <span>reached on port <span className="num text-chalk">{s.port}</span> of each machine</span>}</p>
        </div>
        {s.waiting && <div className="ml-auto flex items-center gap-3"><span className="text-wait text-[13px]"><span className="font-mono">{short(s.waiting)}</span> is built and waits</span><ReleaseIt service={s.name} version={s.waiting} refresh={refresh}>Release it</ReleaseIt></div>}
      </header>

      <div className="grid gap-4" style={{ gridTemplateColumns: `repeat(${s.path.length}, minmax(0, 1fr))` }}>
        {s.path.map((st, i) => {
          const tag = s.live[i], newest = tag && tag === s.latest;
          return (
            <Panel key={st.name} className="p-5" style={newest ? { borderColor: "rgba(255,255,255,0.22)" } : undefined}>
              <div className="flex items-center gap-2"><span className="font-medium">{st.name}</span>{st.approval && <span className="label border border-edge rounded px-1.5">a person approves</span>}<span className="ml-auto label">{st.target === st.name ? "" : st.target}</span></div>
              <div className="mt-4 font-mono text-[15px] truncate" style={{ color: tag ? (newest ? "#fff" : "var(--color-ash)") : "var(--color-dust)" }}>{tag ? short(tag) : "nothing runs here"}</div>
              <div className="label mt-1">{tag ? (newest ? "the newest version" : "behind the newest") : " "}</div>
              <div className="mt-4 pt-3 border-t border-edge text-[12.5px] text-ash">{list(st.steps.map(stepWords))}</div>
              {st.checks && st.checks.length > 0 && <div className="mt-1 text-[12.5px] text-smoke">goes back if {st.checks.map(checkWords).join(" or ")}</div>}
            </Panel>
          );
        })}
      </div>

      <div className="grid xl:grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)] gap-5">
        <Panel>
          <PanelHead title="How it is doing" note={h ? `last ${h.windowHours} h` : undefined} />
          {h ? (
            <div className="p-5 grid grid-cols-[auto_1fr] gap-x-6 gap-y-4 items-center">
              {h.budgetLeft != null ? <Ring value={h.budgetLeft / 100} size={84} color={h.budgetLeft > 25 ? "var(--color-go)" : "var(--color-stop)"}>{Math.round(h.budgetLeft)}%</Ring> : <Ring value={h.availability / 100} size={84} color="var(--color-go)">ok</Ring>}
              <div>
                <div className="text-[34px] leading-none font-medium"><Figure value={h.availability} digits={2} unit="%" /></div>
                <div className="label mt-1">of requests succeeded{h.budgetLeft != null && ", ring shows error budget left"}</div>
              </div>
              <div className="col-span-2 grid grid-cols-2 gap-4 pt-4 border-t border-edge">
                <div><div className="label">p95 latency</div><div className="text-[22px] font-medium"><Figure value={h.p95} digits={1} unit="ms" /></div></div>
                <div><div className="label">Requests</div><div className="text-[22px] font-medium"><Figure value={h.requests} /></div></div>
              </div>
              {s.proof && <p className="col-span-2 text-[12.5px] text-ash">Last drill {ago(s.proof.at)}: a deliberately broken build was {s.proof.caught ? "caught and rolled back" : <span className="text-stop">not caught</span>}.</p>}
            </div>
          ) : <Empty>Not measured yet.</Empty>}
        </Panel>
        <Panel>
          <PanelHead title="Every release, and how long it took" note={plural(history.length, "release")} />
          <div className="p-5">{bars.length ? <Bars bars={bars} height={150} /> : <Empty>Nothing of it was released yet.</Empty>}</div>
        </Panel>
      </div>

      {s.trials && s.trials.length > 0 && <UnderLoad service={s} />}

      <Panel>
        <PanelHead title="Its releases" />
        {history.length ? history.slice(0, 12).map((r) => <ReleaseRow key={r.id} release={r} refresh={refresh} />) : <Empty>Nothing of it was released yet.</Empty>}
      </Panel>
    </div>
  );
}

// UnderLoad is how each version answered the same load, release after
// release: the line a regression would bend.
function UnderLoad({ service }: { service: Service }) {
  const stages = [...new Set(service.trials!.map((t) => t.stage))];
  const [stage, setStage] = useState(stages[0]);
  const runs = service.trials!.filter((t) => t.stage === stage);
  const last = runs.at(-1)!;
  const series: Series[] = [
    { name: "p95", color: "#fff", points: runs.map((t, i) => [i, t.measure.p95]) },
    { name: "p50", color: "#6a6a69", dashed: true, points: runs.map((t, i) => [i, t.measure.p50]) },
    { name: "rolled back", color: "var(--color-stop)", dots: true, points: runs.flatMap((t, i) => (t.passed ? [] : [[i, t.measure.p95] as [number, number]])) },
  ];
  return (
    <Panel>
      <PanelHead title="Under load, release after release" note={`${plural(runs.length, "load test")} on ${stage}`} right={
        <span className="flex items-center gap-4">
          <span className="flex items-center gap-4 label">{series.map((x) => <span key={x.name} className="flex items-center gap-1.5">{x.dots ? <span className="w-2 h-2 rounded-full border-2" style={{ borderColor: x.color }} /> : <span className="w-3 h-0.5 rounded" style={{ background: x.color }} />}{x.name}</span>)}</span>
          {stages.length > 1 && <span className="flex rounded-lg border border-edge p-0.5">{stages.map((name) => <button key={name} onClick={() => setStage(name)} className={`h-6 px-2 rounded-md text-[12px] ${name === stage ? "bg-white/10 text-chalk" : "text-smoke"}`}>{name}</button>)}</span>}
        </span>} />
      <div className="grid xl:grid-cols-[minmax(0,1fr)_260px]">
        <div className="p-4"><Lines series={series} unit="ms" height={200} ticks={(x) => short(runs[Math.round(x)]?.tag || "")} /></div>
        <div className="p-5 xl:border-l border-edge grid content-start gap-4">
          <div><div className="label">The newest, {ago(last.at)}</div><div className="font-mono text-[13px] mt-0.5" style={{ color: last.passed ? "#fff" : "var(--color-stop)" }}>{short(last.tag)}{!last.passed && ", rolled back"}</div></div>
          <div className="grid grid-cols-2 gap-x-4 gap-y-3">
            <div><div className="label">p95</div><div className="text-[22px] font-medium"><Figure value={last.measure.p95} digits={1} unit="ms" /></div></div>
            <div><div className="label">p99</div><div className="text-[22px] font-medium"><Figure value={last.measure.p99} digits={1} unit="ms" /></div></div>
            <div><div className="label">Failed</div><div className="text-[22px] font-medium"><Figure value={last.measure.errorRate} digits={2} unit="%" /></div></div>
            <div><div className="label">Requests</div><div className="text-[22px] font-medium"><Figure value={last.measure.requests} /></div></div>
          </div>
          {last.before && <p className="text-[12.5px] text-ash">The version before answered at {last.before.p95.toFixed(1)} ms under the same load.</p>}
        </div>
      </div>
    </Panel>
  );
}
