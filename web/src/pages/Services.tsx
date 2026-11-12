import { useState } from "react";
import { ArrowLeft, GitBranch, Search } from "lucide-react";
import { call, type Service, type State } from "../lib/api";
import { ago, list, plural, short, span, took } from "../lib/format";
import { Button, cx, Empty, Field, Figure, Light, Panel, PanelHead, Tip } from "../components/ui";
import { Bars, Lines, Ring, type Series } from "../components/charts";
import { ReleaseRow } from "../components/flight";

const healthMood = (s: Service) => (!s.health || s.health.state === "quiet" ? "past" : s.health.state === "healthy" ? "live" : s.health.state === "burning" ? "waiting" : "stopped");

// Services is the system as its teams made it: every service under the
// project it is built from. A stage picked at the top narrows the page to
// what runs there, and each service then says which version that is.
export function Services({ state, on }: { state: State; on: string }) {
  const [find, setFind] = useState("");
  const stages = state.services.reduce<string[]>((longest, s) => (s.path.length > longest.length ? s.path.map((st) => st.name) : longest), []);
  for (const s of state.services) for (const st of s.path) if (!stages.includes(st.name)) stages.push(st.name);
  const stage = stages.includes(on) ? on : "";
  const typed = find.toLowerCase();
  const there = state.services.filter((s) => !stage || s.path.some((st) => st.name === stage));
  const shown = there.filter((s) => !typed || s.name.includes(typed) || (s.origin?.path || "").toLowerCase().includes(typed));
  const tagOn = (s: Service) => s.live[s.path.findIndex((st) => st.name === stage)];
  const behind = there.filter((s) => (stage ? tagOn(s) && tagOn(s) !== s.latest : s.live.some((tag) => tag && tag !== s.latest))).length;
  const idle = stage ? there.filter((s) => !tagOn(s)).length : 0;
  const groups = new Map<string, Service[]>();
  for (const s of shown) {
    const project = s.origin?.path || "set up by hand";
    groups.set(project, [...(groups.get(project) || []), s]);
  }
  return (
    <div className="grid gap-9">
      <header className="animate-rise pt-6">
        <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[15em]">{plural(there.length, "service runs", "services run")} {stage ? `on ${stage}` : "here"}.</h1>
        <p className="mt-5 text-ash">{behind === 0 ? `${stage ? "All" : "Every stage is"} on ${stage ? "their" : "its"} newest version` : `${behind} ${stage ? "behind their newest version" : "with a stage behind its newest version"}`}{idle > 0 && `, ${idle} not started there yet`}.</p>
      </header>

      <div className="flex flex-wrap items-center gap-3">
        <div className="flex rounded-xl border border-edge p-1">
          {["", ...stages].map((name) => (
            <a key={name} href={name ? `#/services?on=${encodeURIComponent(name)}` : "#/services"} className={cx("h-8 px-3.5 grid place-items-center rounded-lg text-[13px] transition", name === stage ? "bg-chalk text-ink font-medium" : "text-ash hover:text-chalk")}>{name || "Everywhere"}</a>
          ))}
        </div>
        <div className="relative w-[240px] ml-auto"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="Find a service" className="pl-8" /></div>
      </div>

      {shown.length === 0 && <Empty>No service is called that.</Empty>}
      <div className="grid gap-9">
        {[...groups].map(([project, services]) => (
          <section key={project}>
            <div className="flex items-baseline gap-3 mb-3">
              <h2 className="text-[15px] font-medium flex items-center gap-2">{project !== "set up by hand" && <GitBranch size={13} className="text-smoke" />}{project}</h2>
              <span className="label">{plural(services.length, "service")}</span>
            </div>
            <div className="grid gap-2.5 grid-cols-[repeat(auto-fill,minmax(230px,1fr))]">
              {services.map((s) => <Tile key={s.name} service={s} stage={stage} />)}
            </div>
          </section>
        ))}
      </div>
    </div>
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

export function ServicePage({ state, name, refresh }: { state: State; name: string; refresh: () => void }) {
  const s = state.services.find((x) => x.name === name);
  if (!s) return <Empty>RAS has no service called {name}.</Empty>;
  const history = state.releases.filter((r) => r.service === s.name);
  const bars = history.slice(0, 30).reverse().map((r) => ({ label: `${r.id}, ${short(r.version.tag)}`, parts: [{ value: Math.max(1, Math.round(took(r))), color: r.status === "completed" ? "#f4f4f3" : r.status === "rolled-back" ? "var(--color-stop)" : "#3a3a39", name: `seconds, ${r.status.replace("-", " ")}` }] }));
  const h = s.health;
  return (
    <div className="grid gap-5">
      <a href="#/services" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit"><ArrowLeft size={13} /> Services</a>
      <header className="animate-rise flex flex-wrap items-end gap-6">
        <div>
          <div className="flex items-center gap-3"><Light mood={healthMood(s)} pulse={Boolean(s.active)} size={10} /><h1 className="text-[40px] leading-none font-medium tracking-[-0.035em]">{s.name}</h1></div>
          <p className="mt-3 text-ash flex items-center gap-2">{s.origin && <><GitBranch size={13} />{s.origin.path}</>}{s.commit && <span className="tag">{s.commit.slice(0, 8)}</span>}{s.port && <span>reached on port <span className="num text-chalk">{s.port}</span> of each machine</span>}</p>
        </div>
        {s.waiting && <div className="ml-auto flex items-center gap-3"><span className="text-wait text-[13px]"><span className="font-mono">{short(s.waiting)}</span> is built and waits</span><Button kind="solid" onClick={() => call("POST", "/api/releases", { service: s.name, version: s.waiting }).then(refresh).catch(() => {})}>Release it</Button></div>}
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
              {st.checks && st.checks.length > 0 && <div className="mt-1 text-[12.5px] text-smoke">goes back if {st.checks.map((c) => (c.metric === "error-rate" ? `errors pass ${c.max}%` : c.maxIncreasePercent ? `p95 worsens ${c.maxIncreasePercent}%` : `p95 passes ${c.max} ms`)).join(" or ")}</div>}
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
