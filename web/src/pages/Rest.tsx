// Targets, agents and the ledger.
import { useState } from "react";
import { ArrowLeft, ArrowUpRight, Bot, Copy, Link2, Plus, Search } from "lucide-react";
import { call, useEvents, useVerified, type Agent, type Event, type State, type Target } from "../lib/api";
import { clock, day, digest, list, plural, span } from "../lib/format";
import { Button, cx, Empty, Field, Figure, Light, Modal, Panel, PanelHead, Tip } from "../components/ui";

// ---- targets ----

const byHand = "set up by hand";
const kindWords: Record<string, string> = { hosts: "machines", "cloudflare-workers": "Cloudflare Workers", simulator: "a pretend platform" };

// Targets is where code runs: each group of machines, and each platform
// that runs code itself. The first view is one tile for each; a target's
// machines and what each one runs are one step in.
export function Targets({ state, at }: { state: State; at: string }) {
  const target = state.targets.find((t) => t.name === at);
  if (target) return <TargetPage state={state} target={target} />;
  const hosts = state.targets.flatMap((t) => t.hosts || []);
  const online = hosts.filter((h) => h.online).length, platforms = state.targets.filter((t) => t.kind !== "hosts").length;
  return (
    <div className="grid gap-9">
      <header className="animate-rise pt-6">
        <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[15em]">{plural(state.targets.length, "target")}: {hosts.length === 0 ? "no machine has joined yet" : online === hosts.length ? `${plural(hosts.length, "machine")}, all online` : `${online} of ${plural(hosts.length, "machine")} online`}{platforms > 0 && `, and ${plural(platforms, "platform")}`}.</h1>
        <p className="mt-5 text-ash max-w-[46em]">A machine runs RAS's agent, which calls in and is told what to run. RAS never reaches into a machine and holds no credential for one.</p>
      </header>
      <div className="grid gap-4 grid-cols-[repeat(auto-fill,minmax(330px,1fr))]">
        {[...state.targets].sort((a, b) => order(state, a.name) - order(state, b.name)).map((t) => <TargetTile key={t.name} state={state} target={t} />)}
      </div>
    </div>
  );
}

// order is where a target comes on the path every version takes.
const order = (state: State, target: string) => {
  const places = state.services.flatMap((s) => s.path.map((st, i) => (st.target === target ? i : -1)).filter((i) => i >= 0));
  return places.length ? Math.max(...places) + (state.targets.find((t) => t.name === target)?.kind === "hosts" ? 0 : 0.5) : 99;
};
const stagesOf = (state: State, target: string) => [...new Set(state.services.flatMap((s) => s.path.filter((st) => st.target === target).map((st) => st.name)))];
const servicesOn = (state: State, target: string) => state.services.filter((s) => s.path.some((st, i) => st.target === target && s.live[i]));

function TargetTile({ state, target }: { state: State; target: Target }) {
  const hosts = target.hosts || [], stages = stagesOf(state, target.name), running = servicesOn(state, target.name).length;
  const wrong = hosts.flatMap((h) => Object.entries(h.services || {}).filter(([, svc]) => svc.state !== "running").map(([name]) => name));
  const down = hosts.filter((h) => !h.online);
  return (
    <a href={`#/targets?at=${encodeURIComponent(target.name)}`} className="group panel p-6 transition duration-300 hover:border-white/25 hover:-translate-y-0.5" style={down.length || wrong.length ? { borderColor: "rgba(255,95,95,0.45)" } : undefined}>
      <div className="flex items-center gap-2 text-ash text-[13px]"><span>{kindWords[target.kind] || target.kind}</span><ArrowUpRight size={14} className="ml-auto opacity-0 group-hover:opacity-100 transition" /></div>
      <div className="mt-4 text-[32px] leading-none font-medium tracking-[-0.035em]">{target.name}</div>
      <div className="mt-2 text-[13px] text-smoke">{stages.length ? `where ${list(stages)} runs` : "no service runs here yet"}</div>
      <div className="mt-6 flex flex-wrap gap-2 min-h-7">
        {hosts.map((h) => (
          <span key={h.id} className="inline-flex items-center gap-2 h-7 px-2.5 rounded-lg border border-edge text-[12.5px]" style={h.online ? undefined : { borderColor: "rgba(255,95,95,0.5)", color: "var(--color-stop)" }}>
            <Light mood={h.online ? "live" : "stopped"} pulse={h.online} size={6} />{h.id}
          </span>
        ))}
        {target.kind === "hosts" && hosts.length === 0 && <span className="text-[12.5px] text-smoke self-center">no machine has joined</span>}
        {target.kind !== "hosts" && <span className="text-[12.5px] text-smoke self-center">runs the code itself; no machine to keep</span>}
      </div>
      <p className="mt-5 text-[13px]" style={{ color: down.length || wrong.length ? "var(--color-stop)" : "var(--color-smoke)" }}>
        {down.length ? `${list(down.map((h) => h.id))} not heard from` : wrong.length ? `${list([...new Set(wrong)])} not running` : `${plural(running, "service")} running`}
      </p>
    </a>
  );
}

// TargetPage is one target: each of its machines and what it runs, said
// by project, so a person finds a service the way they think of it.
function TargetPage({ state, target }: { state: State; target: Target }) {
  const [invite, setInvite] = useState<{ code: string; expires: string } | null>(null);
  const [problem, setProblem] = useState("");
  const hosts = target.hosts || [], stages = stagesOf(state, target.name), made = target.kind === "hosts";
  const online = hosts.filter((h) => h.online).length;
  const projectOf = (name: string) => state.services.find((s) => s.name === name)?.origin?.path || byHand;
  const command = invite ? `curl -fsSL ${location.origin}/join.sh | sudo sh -s -- ${invite.code}` : "";
  const grouped = (names: string[]) => {
    const groups = new Map<string, string[]>();
    for (const name of names) groups.set(projectOf(name), [...(groups.get(projectOf(name)) || []), name]);
    return [...groups];
  };
  return (
    <div className="grid gap-9">
      <a href="#/targets" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit -mb-4"><ArrowLeft size={13} /> Targets</a>
      <header className="animate-rise pt-6 flex flex-wrap items-end gap-6">
        <div>
          <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em]">{target.name}</h1>
          <p className="mt-5 text-ash">{made ? (hosts.length === 0 ? "No machine has joined this group yet." : online === hosts.length ? `${plural(hosts.length, "machine")}, ${hosts.length === 1 ? "online" : "all online"}.` : `${online} of ${plural(hosts.length, "machine")} online.`) : `${kindWords[target.kind] || target.kind}: it runs the code itself, and there is no machine to keep.`}{stages.length > 0 && ` It is where ${list(stages)} runs.`}</p>
        </div>
        {made && state.me.kind === "person" && <Button className="ml-auto" onClick={() => call<{ code: string; expires: string }>("POST", "/api/hosts", { target: target.name, name: "" }).then(setInvite).catch((e) => setProblem(e.message))}><Plus size={14} /> Add a machine</Button>}
      </header>
      {problem && <p className="text-stop text-[13px]">{problem}</p>}

      {hosts.map((h) => {
        const names = Object.keys(h.services || {}).sort();
        const wrong = names.filter((n) => h.services![n].state !== "running");
        return (
          <Panel key={h.id} style={!h.online || wrong.length ? { borderColor: "rgba(255,95,95,0.45)" } : undefined}>
            <PanelHead title={<span className="flex items-center gap-2.5"><Light mood={h.online ? "live" : "stopped"} pulse={h.online} size={8} />{h.id}</span>} note={h.online ? "online" : "not heard from"} right={<span className="label">{plural(names.length, "service")}{wrong.length > 0 && <span className="text-stop">, {wrong.length} not running</span>}</span>} />
            <div className="p-5 grid gap-5">
              {names.length === 0 && <p className="text-smoke text-[13px]">It runs nothing yet.</p>}
              {grouped(names).map(([project, own]) => (
                <div key={project} className="grid grid-cols-[minmax(110px,180px)_minmax(0,1fr)] gap-5 items-start">
                  <span className="text-[13px] text-smoke pt-1 truncate">{project}</span>
                  <span className="flex flex-wrap gap-2">
                    {own.map((n) => {
                      const svc = h.services![n], ok = svc.state === "running";
                      return (
                        <Tip key={n} text={<span><span className="font-mono text-ash">{digest(svc.version) || "nothing"}</span>{!ok && `, ${svc.state}${svc.detail ? `: ${svc.detail}` : ""}`}</span>}>
                          <a href={`#/services/${n}`} className="inline-flex items-center gap-2 h-7 px-2.5 rounded-lg border text-[12.5px] transition hover:border-white/30" style={ok ? { borderColor: "rgba(255,255,255,0.08)" } : { borderColor: "rgba(255,95,95,0.5)", color: "var(--color-stop)" }}>
                            <Light mood={ok ? "live" : "stopped"} size={5} />{n}
                          </a>
                        </Tip>
                      );
                    })}
                  </span>
                </div>
              ))}
            </div>
          </Panel>
        );
      })}

      {!made && (
        <Panel>
          <PanelHead title="What runs here" />
          <div className="p-5 flex flex-wrap gap-2">
            {servicesOn(state, target.name).map((s) => <a key={s.name} href={`#/services/${s.name}`} className="inline-flex items-center gap-2 h-7 px-2.5 rounded-lg border border-edge text-[12.5px] hover:border-white/30"><Light mood="live" size={5} />{s.name}</a>)}
            {servicesOn(state, target.name).length === 0 && <p className="text-smoke text-[13px]">Nothing yet.</p>}
          </div>
        </Panel>
      )}

      <Modal open={Boolean(invite)} onClose={() => setInvite(null)} title={`Add a machine to ${target.name}`}>
        <p className="text-ash text-[13.5px] mb-3">Run this on the machine within {invite ? span((Date.parse(invite.expires) - Date.now()) / 1000) : ""}. It works once. The machine makes its own token there; RAS only ever sees its hash.</p>
        <div className="flex items-start gap-2 rounded-lg border border-edge bg-black/50 p-3 font-mono text-[12px] break-all">{command}<button className="ml-auto text-smoke hover:text-chalk shrink-0" onClick={() => navigator.clipboard?.writeText(command)} aria-label="Copy"><Copy size={14} /></button></div>
      </Modal>
    </div>
  );
}

// ---- agents ----

const may: Record<string, string> = { "release.start": "start a release", "release.pause": "pause", "release.resume": "resume", "release.rollback": "roll back", "release.drill": "run a drill", "release.review": "review a release", "service.attach": "attach" };
// How long a grant may last. 0 is for good: until a person takes it back.
const lengths = [[1, "an hour"], [4, "4 hours"], [8, "8 hours"], [24, "a day"], [168, "a week"], [0, "until I take it back"]] as const;
const endsAt = (g: Agent["grants"][number]) => (g.expires ? Date.parse(g.expires) : Infinity);

// leaseWords says what a grant lets an agent do, as a sentence.
const leaseWords = (g: Agent["grants"][number]) => `May ${list(g.actions.map((x) => may[x] || x))} on ${g.services.includes("*") ? "every service" : list(g.services)}`;

// Agents is who may act besides people. The first view is one tile for
// each agent; what it may do now and everything it did or was refused are
// one step in.
export function Agents({ state, refresh, who }: { state: State; refresh: () => void; who: string }) {
  const at = Date.parse(state.at);
  const live = (a: Agent) => (a.grants || []).filter((g) => endsAt(g) > at);
  const agent = state.agents.find((a) => a.id === who);
  if (agent) return <AgentPage state={state} agent={agent} live={live(agent)} refresh={refresh} />;
  const granted = state.agents.filter((a) => live(a).length).length;
  return (
    <div className="grid gap-9">
      <header className="animate-rise pt-6">
        <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[16em]">{state.agents.length === 0 ? "No agent has a token here." : granted ? `${granted} of ${plural(state.agents.length, "agent")} may change something right now.` : `${plural(state.agents.length, "agent")}, and none may change anything right now.`}</h1>
        <p className="mt-5 text-ash max-w-[46em]">An agent reads everything and changes only what a person grants, for the services and the time they say. It always says why, and it can never approve, end a wait, add a machine or change a grant.</p>
      </header>
      <div className="grid gap-4 grid-cols-[repeat(auto-fill,minmax(330px,1fr))]">
        {state.agents.map((a) => {
          const leases = live(a), first = leases[0];
          return (
            <a key={a.id} href={`#/agents?who=${encodeURIComponent(a.id)}`} className="group panel p-6 transition duration-300 hover:border-white/25 hover:-translate-y-0.5" style={first ? { borderColor: "rgba(255,176,32,0.4)", boxShadow: "0 0 50px -24px rgba(255,176,32,0.6)" } : undefined}>
              <div className="flex items-center gap-2 text-ash text-[13px]"><Bot size={14} /> agent<ArrowUpRight size={14} className="ml-auto opacity-0 group-hover:opacity-100 transition" /></div>
              <div className="mt-4 text-[32px] leading-none font-medium tracking-[-0.035em] truncate">{a.name}</div>
              <p className="mt-3 text-[13.5px] min-h-10" style={{ color: first ? "var(--color-wait)" : "var(--color-smoke)" }}>{first ? `${leaseWords(first)}, ${first.expires ? `for ${span((endsAt(first) - at) / 1000)} more` : "until it is taken back"}${leases.length > 1 ? `, and ${plural(leases.length - 1, "more grant")}` : ""}.` : "It can only read: no grant is live."}</p>
              <div className="mt-5 flex gap-10">
                <span><span className="block text-[30px] leading-none font-medium tracking-[-0.04em]"><Figure value={a.acted} /></span><span className="block mt-1.5 text-[12px] text-smoke">things done</span></span>
                <span><span className="block text-[30px] leading-none font-medium tracking-[-0.04em]" style={{ color: a.denied ? "var(--color-stop)" : "var(--color-dust)" }}><Figure value={a.denied} /></span><span className="block mt-1.5 text-[12px] text-smoke">times refused</span></span>
              </div>
            </a>
          );
        })}
      </div>
    </div>
  );
}

// AgentPage is one agent: what it may do right now, each grant running
// out like a lease, and its record: every thing it did and every time it
// was refused, with the reason it gave.
function AgentPage({ state, agent, live, refresh }: { state: State; agent: Agent; live: Agent["grants"]; refresh: () => void }) {
  const [open, setOpen] = useState(false);
  const events = useEvents("", 200, 5000, agent.id);
  const at = Date.parse(state.at);
  return (
    <div className="grid gap-9">
      <a href="#/agents" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit -mb-4"><ArrowLeft size={13} /> Agents</a>
      <header className="animate-rise pt-6 flex flex-wrap items-end gap-6">
        <div>
          <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em]">{agent.name}</h1>
          <p className="mt-5 text-ash">{live.length ? `${plural(live.length, "grant is", "grants are")} live.` : "It can only read: no grant is live."} It did {plural(agent.acted, "thing")} and was refused {plural(agent.denied, "time")}.</p>
        </div>
        {state.me.kind === "person" && <Button className="ml-auto" kind="solid" onClick={() => setOpen(true)}>Grant it something</Button>}
      </header>

      {live.length > 0 && (
        <div className="grid gap-3 xl:grid-cols-2">
          {live.map((g) => {
            const whole = endsAt(g) - Date.parse(g.created), left = endsAt(g) - at;
            return (
              <Panel key={g.id} className="p-5" style={{ borderColor: "rgba(255,176,32,0.35)" }}>
                <div className="flex items-start gap-3">
                  <p className="text-[15px] leading-snug">{leaseWords(g)}.</p>
                  <Button className="ml-auto shrink-0" size="sm" kind="ghost" onClick={() => call("DELETE", `/api/grants/${g.id}`).then(refresh).catch(() => {})}>Take back</Button>
                </div>
                {g.expires && <div className="mt-4 h-1 rounded-full bg-white/8 overflow-hidden"><div className="h-full bg-wait rounded-full transition-all duration-1000" style={{ width: `${Math.max(0, (100 * left) / whole)}%`, boxShadow: "0 0 8px var(--color-wait)" }} /></div>}
                <div className="label mt-2">{g.expires ? `${span(left / 1000)} left` : "Until it is taken back"}, from {state.names[g.by] || g.by}</div>
              </Panel>
            );
          })}
        </div>
      )}

      <Record events={events} title="Its record" />
      <GrantForm state={state} agent={agent} open={open} onClose={() => setOpen(false)} refresh={refresh} />
    </div>
  );
}

function GrantForm({ state, agent, open, onClose, refresh }: { state: State; agent: Agent; open: boolean; onClose: () => void; refresh: () => void }) {
  const [actions, setActions] = useState<string[]>([]);
  const [services, setServices] = useState<string[]>([]);
  const [fresh, setFresh] = useState("");
  const [hours, setHours] = useState<number>(1);
  const [problem, setProblem] = useState("");
  const flip = (set: string[], put: (next: string[]) => void, value: string) => put(set.includes(value) ? set.filter((x) => x !== value) : [...set, value]);
  const chip = (on: boolean) => cx("h-7 px-2.5 rounded-md border text-[12.5px] transition", on ? "border-white/70 bg-white text-ink" : "border-edge text-ash hover:border-white/30 hover:text-chalk");
  const attaches = actions.includes("service.attach");
  const [busy, setBusy] = useState(false);
  const send = async () => {
    if (busy) return;
    setBusy(true);
    try {
      await call("POST", "/api/grants", { agent: agent.id, actions, services: [...services, ...(attaches ? fresh.split(/[\s,]+/).filter(Boolean) : [])], ...(hours ? { hours } : { permanent: true }) });
      setActions([]); setServices([]); setFresh(""); setProblem(""); onClose(); refresh();
    } catch (err) { setProblem((err as Error).message); } finally { setBusy(false); }
  };
  return (
    <Modal open={open} onClose={onClose} title={`Let ${agent.name}`}>
      <div className="grid gap-5">
        <div className="flex flex-wrap gap-1.5">{Object.entries(may).map(([value, label]) => <button key={value} className={chip(actions.includes(value))} onClick={() => flip(actions, setActions, value)}>{label}</button>)}</div>
        <div>
          <div className="label mb-2">on</div>
          <div className="flex flex-wrap gap-1.5 max-h-[168px] overflow-y-auto"><button className={chip(services.includes("*"))} onClick={() => setServices(services.includes("*") ? [] : ["*"])}>every service</button>{!services.includes("*") && state.services.map((s) => <button key={s.name} className={chip(services.includes(s.name))} onClick={() => flip(services, setServices, s.name)}>{s.name}</button>)}</div>
          {attaches && <Field className="mt-3" value={fresh} onChange={(e) => setFresh(e.target.value)} placeholder="Services it may attach, by name: cart, catalog" />}
        </div>
        <div>
          <div className="label mb-2">for</div>
          <div className="flex flex-wrap gap-1.5">{lengths.map(([n, label]) => <button key={n} className={chip(hours === n)} onClick={() => setHours(n)}>{label}</button>)}</div>
          {hours === 0 && <p className="mt-2 text-[12.5px] text-wait">It will hold until a person takes it back. It still gives only what is named here.</p>}
        </div>
        {problem && <p className="text-stop text-[13px]">{problem}</p>}
        <div className="flex justify-end gap-2"><Button kind="ghost" onClick={onClose}>Never mind</Button><Button kind="solid" disabled={busy} onClick={send}>Grant it</Button></div>
      </div>
    </Modal>
  );
}

// Record is a part of the ledger read as a diary: the days, newest first,
// each event with its time, and a refusal or a failure in red.
function Record({ events, title, names, find }: { events: Event[] | null; title: string; names?: Record<string, string>; find?: string }) {
  const typed = (find || "").toLowerCase();
  const shown = [...(events || [])].reverse().filter((e) => !typed || e.summary.toLowerCase().includes(typed) || e.type.includes(typed) || (names?.[e.actor] || e.actor).toLowerCase().includes(typed));
  let last = "";
  return (
    <Panel>
      <PanelHead title={title} note={events ? plural(shown.length, "event") : undefined} />
      {!events ? <Empty>Reading the ledger…</Empty> : shown.length === 0 ? <Empty>{typed ? "Nothing matches that." : "Nothing yet."}</Empty> : shown.map((e) => {
        const date = day(e.at), first = date !== last;
        last = date;
        const bad = e.type === "action.denied" || e.type.includes("failed");
        return (
          <div key={e.seq}>
            {first && <div className="px-5 pt-4 pb-1.5 label">{date}</div>}
            <div className={cx("grid gap-3 px-5 py-2 items-baseline row-hover text-[13.5px]", names ? "grid-cols-[62px_18px_minmax(80px,150px)_minmax(0,1fr)]" : "grid-cols-[62px_18px_minmax(0,1fr)]")}>
              <span className="font-mono text-[11.5px] text-smoke">{clock(e.at)}</span>
              <span className="translate-y-px"><Light mood={bad ? "stopped" : e.type === "release.completed" ? "live" : "past"} size={6} /></span>
              {names && <span className="truncate text-ash">{names[e.actor] || e.actor}</span>}
              <span className={cx(bad && "text-stop")}>{e.summary}</span>
            </div>
          </div>
        );
      })}
    </Panel>
  );
}

// ---- ledger ----

const everyone = "everyone";
// kindOf says what sort of actor wrote an event, in a word.
const kindOf = (state: State, id: string) => {
  const known = state.actors.find((a) => a.id === id)?.kind;
  return known === "ci" || id.startsWith("gitlab:") ? "pipeline" : known || (id === "ras" ? "RAS itself" : "machine");
};

// called is what an actor is called for a reader: a pipeline by the
// project it belongs to, when RAS knows it, and anyone else by their name.
const called = (state: State, id: string) => {
  const project = id.startsWith("gitlab:project-") && state.services.find((x) => x.origin?.id === id.slice("gitlab:project-".length))?.origin?.path;
  return project || state.names[id] || id.replace(/^gitlab:/, "");
};

// Ledger answers two questions: can the record be trusted, and who wrote
// it. The first view proves the chain and names everyone who ever acted;
// one of them picked, their record is one step in.
export function Ledger({ state, by }: { state: State; by: string }) {
  const check = useVerified();
  const tail = useEvents("", 8, 5000);
  const [find, setFind] = useState("");
  // The first view shows no record, so it asks for none.
  const record = useEvents("", by === everyone ? 400 : 200, 5000, by && by !== everyone ? by : "", Boolean(by));
  const broken = check && !check.intact;
  const writers = [...new Set([...Object.keys(state.acted || {}), ...Object.keys(state.denied || {})])].sort((a, b) => (state.acted[b] || 0) - (state.acted[a] || 0));
  if (by) {
    const name = by === everyone ? "Every event, in order" : called(state, by);
    return (
      <div className="grid gap-9">
        <a href="#/ledger" className="label inline-flex items-center gap-1.5 hover:text-chalk w-fit -mb-4"><ArrowLeft size={13} /> Ledger</a>
        <header className="animate-rise pt-6 flex flex-wrap items-end gap-6">
          <div>
            <h1 className="text-[52px] leading-[1.04] font-medium tracking-[-0.045em]">{name}</h1>
            <p className="mt-5 text-ash">{by === everyone ? `The last ${record?.length ?? ""} of ${plural(state.events, "event")}, newest first.` : `${kindOf(state, by).replace(/^./, (c) => c.toUpperCase())}. Wrote ${plural(state.acted[by] || 0, "change")} into the ledger${state.denied[by] ? ` and was refused ${plural(state.denied[by], "time")}` : ""}.`}</p>
          </div>
          <div className="relative w-[260px] ml-auto"><Search size={14} className="absolute left-3 top-2.5 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="What happened, or kind" className="pl-8" /></div>
        </header>
        <Record events={record} title={by === everyone ? "Events" : "Its record"} names={by === everyone ? state.names : undefined} find={find} />
      </div>
    );
  }
  return (
    <div className="grid gap-9">
      <header className="animate-rise pt-6">
        <h1 className={cx("text-[52px] leading-[1.04] font-medium tracking-[-0.045em] max-w-[16em]", broken && "text-stop")}>{broken ? `The ledger doesn't check out: ${check!.problem}.` : `${plural(check?.events ?? state.events, "event")} since ${day(state.first)}. Nothing was changed or removed.`}</h1>
        <p className="mt-5 text-ash max-w-[46em]">Every change to RAS is one of these, in order. Each carries the hash of the one before it, so the record can't be edited quietly.</p>
      </header>

      <Panel className="dots overflow-hidden">
        <div className="flex items-center justify-end gap-0 px-6 py-8 overflow-hidden [mask-image:linear-gradient(90deg,transparent,black_22%)]">
          {(tail || []).map((e, i, all) => (
            <div key={e.seq} className="flex items-center shrink-0">
              {i > 0 && <span className="flex items-center text-dust px-1"><span className="w-6 h-px bg-rim" /><Link2 size={12} className="-mx-0.5" /><span className="w-6 h-px bg-rim" /></span>}
              <Tip text={e.summary}>
                <div className={cx("rounded-xl border px-3.5 py-3 w-[136px] bg-ink", i === all.length - 1 ? "border-white/50 shadow-[0_0_34px_-8px_rgba(255,255,255,0.55)]" : "border-edge")}>
                  <div className="num text-[17px] font-medium">#{e.seq}</div>
                  <div className="font-mono text-[11px] text-ash truncate mt-0.5">{e.hash.slice(0, 12)}</div>
                  <div className="font-mono text-[10px] text-dust truncate">after {e.prev ? e.prev.slice(0, 8) : "nothing"}</div>
                </div>
              </Tip>
            </div>
          ))}
          {!tail && <Empty>Reading the ledger…</Empty>}
        </div>
      </Panel>

      <div className="flex items-baseline gap-4">
        <h2 className="text-[15px] font-medium">Who wrote it</h2>
        <a href={`#/ledger?by=${everyone}`} className="ml-auto text-[13px] text-ash hover:text-chalk inline-flex items-center gap-1">Read every event in order <ArrowUpRight size={13} /></a>
      </div>
      <div className="grid gap-4 grid-cols-[repeat(auto-fill,minmax(250px,1fr))] -mt-5">
        {writers.map((id) => (
          <a key={id} href={`#/ledger?by=${encodeURIComponent(id)}`} className="group panel p-5 transition duration-300 hover:border-white/25 hover:-translate-y-0.5">
            <div className="flex items-center text-ash text-[12.5px]">{kindOf(state, id)}<ArrowUpRight size={14} className="ml-auto opacity-0 group-hover:opacity-100 transition" /></div>
            <div className="mt-3 text-[20px] font-medium tracking-[-0.02em] truncate">{called(state, id)}</div>
            <div className="mt-4 flex items-end gap-2">
              <span className="text-[34px] leading-none font-medium tracking-[-0.04em]"><Figure value={state.acted[id] || 0} /></span>
              <span className="pb-0.5 text-[12.5px] text-smoke">{(state.acted[id] || 0) === 1 ? "change" : "changes"}{state.denied[id] ? <span className="text-stop">, {state.denied[id]} refused</span> : null}</span>
            </div>
          </a>
        ))}
      </div>
    </div>
  );
}
