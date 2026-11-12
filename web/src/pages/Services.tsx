import { useState } from "react";
import { ArrowLeft, GitBranch, Search } from "lucide-react";
import { call, type Service, type State } from "../lib/api";
import { ago, list, plural, short, span, took } from "../lib/format";
import { Button, Empty, Field, Figure, Light, Panel, PanelHead, Tip } from "../components/ui";
import { Bars, Lines, Ring, type Series } from "../components/charts";
import { ReleaseRow } from "../components/flight";

const healthMood = (s: Service) => (!s.health || s.health.state === "quiet" ? "past" : s.health.state === "healthy" ? "live" : s.health.state === "burning" ? "waiting" : "stopped");

export function Services({ state }: { state: State }) {
  const [find, setFind] = useState("");
  const shown = state.services.filter((s) => !find || s.name.includes(find.toLowerCase()) || (s.origin?.path || "").includes(find.toLowerCase()));
  const healthy = state.services.filter((s) => s.health?.state === "healthy").length;
  const behind = state.services.filter((s) => s.live.some((tag) => tag && tag !== s.latest)).length;
  return (
    <div className="grid gap-5">
      <header className="animate-rise flex flex-wrap items-end gap-6 pt-2">
        <div>
          <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em]">{plural(state.services.length, "service")} run here.</h1>
          <p className="mt-3 text-ash">{healthy} healthy{behind ? `, ${behind} with a stage behind its newest version` : ", every stage on its newest version"}.</p>
        </div>
        <div className="ml-auto relative w-[280px]"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="Find a service or a project" className="pl-8" /></div>
      </header>
      <Panel>
        <div className="grid grid-cols-[minmax(160px,1.2fr)_minmax(150px,1fr)_minmax(120px,0.8fr)_90px_90px_90px] gap-5 px-5 h-10 items-center border-b border-edge label">
          <span>Service</span><span>Stages</span><span>Newest version</span><span className="text-right">Succeeding</span><span className="text-right">p95</span><span className="text-right">Requests</span>
        </div>
        {shown.length === 0 && <Empty>No service is called that.</Empty>}
        {shown.map((s) => (
          <a key={s.name} href={`#/services/${s.name}`} className="grid grid-cols-[minmax(160px,1.2fr)_minmax(150px,1fr)_minmax(120px,0.8fr)_90px_90px_90px] gap-5 px-5 h-[54px] items-center border-b border-edge last:border-0 row-hover">
            <span className="min-w-0 flex items-center gap-3">
              <Light mood={healthMood(s)} size={7} />
              <span className="min-w-0"><span className="block truncate font-medium text-[13.5px]">{s.name}</span><span className="block truncate label">{s.origin?.path || s.owner || "in the settings"}</span></span>
            </span>
            <span className="flex items-center gap-1.5">{s.path.map((st, i) => {
              const tag = s.live[i], newest = tag && tag === s.latest;
              return <Tip key={st.name} text={tag ? `${st.name} runs ${short(tag)}` : `Nothing runs on ${st.name}`}><span className="h-6 px-2 rounded-md border text-[11px] font-mono grid place-items-center" style={tag ? { borderColor: newest ? "rgba(255,255,255,0.5)" : "rgba(255,255,255,0.14)", color: newest ? "#fff" : "var(--color-smoke)", background: newest ? "rgba(255,255,255,0.06)" : "transparent" } : { borderColor: "rgba(255,255,255,0.08)", color: "var(--color-dust)", borderStyle: "dashed" }}>{st.name}</span></Tip>;
            })}</span>
            <span className="tag truncate">{s.waiting ? <span className="text-wait">{short(s.waiting)} waits</span> : s.latest ? short(s.latest) : "none yet"}</span>
            <span className="text-right num">{s.health ? `${s.health.availability.toFixed(2)}%` : "—"}</span>
            <span className="text-right num text-ash">{s.health?.requests ? `${s.health.p95.toFixed(1)} ms` : "—"}</span>
            <span className="text-right num text-ash">{s.health ? s.health.requests.toLocaleString() : "—"}</span>
          </a>
        ))}
      </Panel>
    </div>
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
        <div className="p-4"><Lines series={series} unit=" ms" height={200} ticks={(x) => short(runs[Math.round(x)]?.tag || "")} /></div>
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
