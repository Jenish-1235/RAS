// Machines, agents and the ledger.
import { useState } from "react";
import { Bot, Copy, Link2, Plus, Search, ShieldAlert, ShieldCheck } from "lucide-react";
import { call, useEvents, useVerified, type Agent, type State, type Target } from "../lib/api";
import { clock, day, digest, list, plural, span } from "../lib/format";
import { Button, cx, Empty, Field, Light, Modal, Panel, PanelHead, Tip } from "../components/ui";
import { Bars } from "../components/charts";

// ---- machines ----

export function Machines({ state }: { state: State }) {
  const hosts = state.targets.flatMap((t) => t.hosts || []);
  const online = hosts.filter((h) => h.online).length;
  return (
    <div className="grid gap-5">
      <header className="animate-rise pt-2">
        <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em]">{hosts.length === 0 ? "No machine has joined yet." : online === hosts.length ? `${plural(hosts.length, "machine")}, all online.` : `${online} of ${plural(hosts.length, "machine")} online.`}</h1>
        <p className="mt-3 text-ash max-w-[46em]">Each machine runs RAS's agent, which calls in and is told what to run. RAS never reaches into a machine and holds no credential for one.</p>
      </header>
      <div className="grid xl:grid-cols-2 gap-5 items-start">{state.targets.map((t) => <Group key={t.name} state={state} target={t} />)}</div>
    </div>
  );
}

function Group({ state, target }: { state: State; target: Target }) {
  const [invite, setInvite] = useState<{ code: string; expires: string } | null>(null);
  const [problem, setProblem] = useState("");
  const stages = [...new Set(state.services.flatMap((s) => s.path.filter((st) => st.target === target.name).map((st) => st.name)))];
  const made = target.kind === "hosts";
  const command = invite ? `curl -fsSL ${location.origin}/join.sh | sudo sh -s -- ${invite.code}` : "";
  return (
    <Panel>
      <PanelHead title={target.name} note={stages.length ? `where ${list(stages)} runs` : "no service runs here yet"} right={made && state.me.kind === "person" && <Button size="sm" onClick={() => call<{ code: string; expires: string }>("POST", "/api/hosts", { target: target.name, name: "" }).then(setInvite).catch((e) => setProblem(e.message))}><Plus size={13} /> Add a machine</Button>} />
      {problem && <p className="px-5 pt-3 text-stop text-[13px]">{problem}</p>}
      {!made ? <Empty>This platform runs the code itself: there is no machine to keep.</Empty> : (target.hosts || []).length === 0 ? <Empty>No machine has joined this group.</Empty> : (
        <div className="p-4 grid gap-3">
          {target.hosts!.map((h) => {
            const names = Object.keys(h.services || {}).sort();
            const wrong = names.filter((n) => h.services![n].state !== "running");
            return (
              <div key={h.id} className="rounded-xl border border-edge bg-white/[0.015] p-4">
                <div className="flex items-center gap-2.5">
                  <Light mood={h.online ? "live" : "stopped"} pulse={h.online} size={8} />
                  <span className="font-medium">{h.id}</span>
                  <span className="label">{h.online ? "online" : "not heard from"}</span>
                  <span className="ml-auto label">{plural(names.length, "service")}{wrong.length > 0 && <span className="text-stop">, {wrong.length} not running</span>}</span>
                </div>
                <div className="mt-3 flex flex-wrap gap-[5px]">
                  {names.map((n) => {
                    const svc = h.services![n], ok = svc.state === "running";
                    return <Tip key={n} text={<span>{n} <span className="font-mono text-ash">{digest(svc.version)}</span>{!ok && `, ${svc.state}${svc.detail ? `: ${svc.detail}` : ""}`}</span>}><a href={`#/services/${n}`} className="h-[18px] w-[18px] rounded-[5px] transition hover:scale-125" style={{ background: ok ? "rgba(255,255,255,0.85)" : "var(--color-stop)", boxShadow: ok ? "0 0 8px rgba(255,255,255,0.25)" : "0 0 10px var(--color-stop)" }} /></Tip>;
                  })}
                </div>
              </div>
            );
          })}
        </div>
      )}
      <Modal open={Boolean(invite)} onClose={() => setInvite(null)} title={`Add a machine to ${target.name}`}>
        <p className="text-ash text-[13.5px] mb-3">Run this on the machine within {invite ? span((Date.parse(invite.expires) - Date.now()) / 1000) : ""}. It works once. The machine makes its own token there; RAS only ever sees its hash.</p>
        <div className="flex items-start gap-2 rounded-lg border border-edge bg-black/50 p-3 font-mono text-[12px] break-all">{command}<button className="ml-auto text-smoke hover:text-chalk shrink-0" onClick={() => navigator.clipboard?.writeText(command)} aria-label="Copy"><Copy size={14} /></button></div>
      </Modal>
    </Panel>
  );
}

// ---- agents ----

const may: Record<string, string> = { "release.start": "start a release", "release.pause": "pause", "release.resume": "resume", "release.rollback": "roll back", "release.drill": "run a drill", "release.review": "review a release", "service.attach": "attach" };
const lengths = [[1, "an hour"], [4, "4 hours"], [8, "8 hours"], [24, "a day"], [168, "a week"]] as const;

export function Agents({ state, refresh }: { state: State; refresh: () => void }) {
  const at = Date.parse(state.at);
  const live = (a: Agent) => (a.grants || []).filter((g) => Date.parse(g.expires) > at);
  const granted = state.agents.filter((a) => live(a).length).length;
  return (
    <div className="grid gap-5">
      <header className="animate-rise pt-2">
        <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em] max-w-[20em]">{state.agents.length === 0 ? "No agent has a token here." : `${plural(state.agents.length, "agent")} can read everything, and change only what a person grants.`}</h1>
        <p className="mt-3 text-ash">{granted ? `${plural(granted, "agent has", "agents have")} a grant that is live now.` : "No grant is live, so none of them can change anything."} An agent always says why, and can never approve, end a wait, add a machine or change a grant.</p>
      </header>
      <div className="grid xl:grid-cols-2 gap-5 items-start">
        {state.agents.map((a) => <AgentCard key={a.id} state={state} agent={a} live={live(a)} refresh={refresh} />)}
      </div>
    </div>
  );
}

function AgentCard({ state, agent, live, refresh }: { state: State; agent: Agent; live: Agent["grants"]; refresh: () => void }) {
  const [open, setOpen] = useState(false);
  const at = Date.parse(state.at);
  const total = agent.acted + agent.denied || 1;
  return (
    <Panel>
      <div className="flex items-center gap-4 p-5">
        <span className="grid place-items-center w-11 h-11 rounded-xl border border-rim bg-white/5"><Bot size={20} /></span>
        <div>
          <div className="text-[17px] font-medium tracking-tight">{agent.name}</div>
          <div className="label">did {plural(agent.acted, "thing")}, was refused {plural(agent.denied, "time")}</div>
        </div>
        {state.me.kind === "person" && <Button className="ml-auto" size="sm" kind="solid" onClick={() => setOpen(true)}>Grant</Button>}
      </div>
      <div className="mx-5 h-1.5 rounded-full overflow-hidden bg-white/5 flex"><div className="bg-chalk" style={{ width: `${(100 * agent.acted) / total}%` }} /><div className="bg-stop" style={{ width: `${(100 * agent.denied) / total}%` }} /></div>
      <div className="p-5 grid gap-2.5">
        {live.length === 0 && <p className="text-smoke text-[13px]">No live grant: it can only read.</p>}
        {live.map((g) => {
          const whole = Date.parse(g.expires) - Date.parse(g.created), left = Date.parse(g.expires) - at;
          return (
            <div key={g.id} className="rounded-xl border border-edge p-3.5">
              <div className="flex items-start gap-3">
                <p className="text-[13.5px] leading-snug">May {list(g.actions.map((x) => may[x] || x))} on {g.services.includes("*") ? "every service" : list(g.services)}.</p>
                <Button className="ml-auto shrink-0" size="sm" kind="ghost" onClick={() => call("DELETE", `/api/grants/${g.id}`).then(refresh).catch(() => {})}>Take back</Button>
              </div>
              <div className="mt-3 h-1 rounded-full bg-white/8 overflow-hidden"><div className="h-full bg-wait rounded-full transition-all duration-1000" style={{ width: `${Math.max(0, (100 * left) / whole)}%`, boxShadow: "0 0 8px var(--color-wait)" }} /></div>
              <div className="label mt-1.5">{span(left / 1000)} left, from {state.names[g.by] || g.by}</div>
            </div>
          );
        })}
      </div>
      <GrantForm state={state} agent={agent} open={open} onClose={() => setOpen(false)} refresh={refresh} />
    </Panel>
  );
}

function GrantForm({ state, agent, open, onClose, refresh }: { state: State; agent: Agent; open: boolean; onClose: () => void; refresh: () => void }) {
  const [actions, setActions] = useState<string[]>([]);
  const [services, setServices] = useState<string[]>([]);
  const [fresh, setFresh] = useState("");
  const [hours, setHours] = useState(1);
  const [problem, setProblem] = useState("");
  const flip = (set: string[], put: (next: string[]) => void, value: string) => put(set.includes(value) ? set.filter((x) => x !== value) : [...set, value]);
  const chip = (on: boolean) => cx("h-7 px-2.5 rounded-md border text-[12.5px] transition", on ? "border-white/70 bg-white text-ink" : "border-edge text-ash hover:border-white/30 hover:text-chalk");
  const attaches = actions.includes("service.attach");
  const send = async () => {
    try {
      await call("POST", "/api/grants", { agent: agent.id, actions, services: [...services, ...(attaches ? fresh.split(/[\s,]+/).filter(Boolean) : [])], hours });
      setActions([]); setServices([]); setFresh(""); setProblem(""); onClose(); refresh();
    } catch (err) { setProblem((err as Error).message); }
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
          <div className="flex gap-1.5">{lengths.map(([n, label]) => <button key={n} className={chip(hours === n)} onClick={() => setHours(n)}>{label}</button>)}</div>
        </div>
        {problem && <p className="text-stop text-[13px]">{problem}</p>}
        <div className="flex justify-end gap-2"><Button kind="ghost" onClick={onClose}>Never mind</Button><Button kind="solid" onClick={send}>Grant it</Button></div>
      </div>
    </Modal>
  );
}

// ---- ledger ----

export function Ledger({ state }: { state: State }) {
  const check = useVerified();
  const events = useEvents("", 400, 5000);
  const [find, setFind] = useState("");
  const typed = find.toLowerCase();
  const shown = (events || []).filter((e) => !typed || e.summary.toLowerCase().includes(typed) || (state.names[e.actor] || e.actor).toLowerCase().includes(typed) || e.type.includes(typed)).reverse();
  const broken = check && !check.intact;
  // The last day of what is shown, an hour at a time.
  const end = Date.parse(state.at), hours = Array.from({ length: 24 }, (_, i) => end - (23 - i) * 3600e3);
  const bars = hours.map((t) => ({ label: `${new Date(t).getHours()}:00`, parts: [{ value: (events || []).filter((e) => Date.parse(e.at) > t - 3600e3 && Date.parse(e.at) <= t).length, color: "#f4f4f3", name: "events" }] }));
  const chain = (events || []).slice(-8);
  let last = "";
  return (
    <div className="grid gap-5">
      <header className="animate-rise flex flex-wrap items-end gap-6 pt-2">
        <div>
          <div className="flex items-center gap-2 mb-3" style={{ color: broken ? "var(--color-stop)" : "var(--color-go)" }}>{broken ? <ShieldAlert size={16} /> : <ShieldCheck size={16} />}<span className="text-[13px]">{!check ? "Checking the chain…" : broken ? "The chain is broken" : "The chain checks out"}</span></div>
          <h1 className="text-[40px] leading-[1.1] font-medium tracking-[-0.035em] max-w-[20em]">{broken ? `The ledger doesn't check out: ${check!.problem}.` : `${plural(check?.events ?? state.events, "event")} since ${day(state.first)}. Nothing was changed or removed.`}</h1>
          <p className="mt-3 text-ash max-w-[46em]">Every change to RAS is one of these, in order. Each carries the hash of the one before it, so the record can't be edited quietly.</p>
        </div>
      </header>

      <Panel className="dots overflow-hidden">
        <PanelHead title="The end of the chain" note="each event holds the hash of the one before" />
        <div className="flex items-center justify-end gap-0 px-5 py-5 overflow-hidden [mask-image:linear-gradient(90deg,transparent,black_18%)]">
          {chain.map((e, i) => (
            <div key={e.seq} className="flex items-center shrink-0">
              {i > 0 && <span className="flex items-center text-dust px-1"><span className="w-5 h-px bg-rim" /><Link2 size={12} className="-mx-0.5" /><span className="w-5 h-px bg-rim" /></span>}
              <Tip text={e.summary}>
                <div className={cx("rounded-xl border px-3 py-2.5 w-[128px] bg-ink", i === chain.length - 1 ? "border-white/50 shadow-[0_0_30px_-8px_rgba(255,255,255,0.5)]" : "border-edge")}>
                  <div className="num text-[15px] font-medium">#{e.seq}</div>
                  <div className="font-mono text-[11px] text-ash truncate">{e.hash.slice(0, 12)}</div>
                  <div className="font-mono text-[10px] text-dust truncate">after {e.prev ? e.prev.slice(0, 8) : "nothing"}</div>
                </div>
              </Tip>
            </div>
          ))}
          {!events && <Empty>Reading the ledger…</Empty>}
        </div>
      </Panel>

      <div className="grid xl:grid-cols-[minmax(0,1.7fr)_minmax(300px,1fr)] gap-5 items-start">
        <Panel>
          <PanelHead title="Events" note={events ? `the last ${events.length}` : undefined} right={<div className="relative w-[260px]"><Search size={13} className="absolute left-2.5 top-2 text-smoke" /><Field value={find} onChange={(e) => setFind(e.target.value)} placeholder="What happened, who, or kind" className="pl-8 h-8 text-[12.5px]" /></div>} />
          {shown.length === 0 && <Empty>{events ? "Nothing in the last events matches that." : "Reading the ledger…"}</Empty>}
          {shown.map((e) => {
            const date = day(e.at), first = date !== last;
            last = date;
            return (
              <div key={e.seq}>
                {first && <div className="px-5 pt-4 pb-1.5 label">{date}</div>}
                <div className="grid grid-cols-[52px_62px_minmax(90px,0.5fr)_minmax(0,3fr)] gap-4 px-5 py-2 items-baseline row-hover text-[13px]">
                  <span className="font-mono text-[11.5px] text-dust">#{e.seq}</span>
                  <span className="font-mono text-[11.5px] text-smoke">{clock(e.at)}</span>
                  <span className="truncate text-ash">{state.names[e.actor] || e.actor}</span>
                  <span className={cx(e.type === "action.denied" || e.type.includes("failed") ? "text-stop" : "")}>{e.summary}</span>
                </div>
              </div>
            );
          })}
        </Panel>
        <Panel className="xl:sticky xl:top-20">
          <PanelHead title="The last day" note="events an hour" />
          <div className="p-5"><Bars bars={bars} height={120} /></div>
        </Panel>
      </div>
    </div>
  );
}
