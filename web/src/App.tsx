// The frame around the pages: who is looking, which page they are on, and
// a way to jump anywhere from the keyboard.
import { useEffect, useState } from "react";
import { Command } from "cmdk";
import { Tooltip } from "radix-ui";
import { Activity, Bot, Boxes, CornerDownLeft, LogOut, Radar, ScrollText, Search, Server, ShieldCheck } from "lucide-react";
import { go, token, useRas, useRoute, type State } from "./lib/api";
import { mood, short } from "./lib/format";
import { Button, cx, Field, Kbd, Light } from "./components/ui";
import { Overview } from "./pages/Overview";
import { ServicePage, Services } from "./pages/Services";
import { ReleasePage, Releases } from "./pages/Releases";
import { Agents, Ledger, Targets } from "./pages/Rest";

const pages = [
  { path: "overview", label: "Overview", icon: Radar },
  { path: "services", label: "Services", icon: Boxes },
  { path: "releases", label: "Releases", icon: Activity },
  { path: "targets", label: "Targets", icon: Server },
  { path: "agents", label: "Agents", icon: Bot },
  { path: "ledger", label: "Ledger", icon: ScrollText },
];

export function App() {
  const [known, setKnown] = useState(Boolean(token.get()));
  const [problem, setProblem] = useState("");
  if (!known) return <Door problem={problem} onOpen={() => { setProblem(""); setKnown(true); }} />;
  return <Screen onLeave={(why) => { token.clear(); setProblem(why); setKnown(false); }} />;
}

function Mark({ size = 26 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden>
      <rect width="32" height="32" rx="8" fill="#f4f4f3" />
      <path d="M7 16h18" stroke="#8a8a89" strokeWidth="2" strokeLinecap="round" />
      <circle cx="8" cy="16" r="3.4" fill="#080808" /><circle cx="16" cy="16" r="3.4" fill="#080808" />
      <circle cx="24" cy="16" r="3.4" fill="#f4f4f3" stroke="#080808" strokeWidth="2" />
    </svg>
  );
}

function Door({ problem, onOpen }: { problem: string; onOpen: () => void }) {
  const [value, setValue] = useState("");
  return (
    <div className="dots min-h-screen grid place-items-center p-6">
      <form onSubmit={(e) => { e.preventDefault(); token.set(value); onOpen(); }} className="panel bg-coal w-[min(440px,92vw)] p-8 grid gap-5 animate-rise shadow-[0_40px_140px_-30px_rgba(255,255,255,0.18)]">
        <Mark size={40} />
        <div>
          <h1 className="text-[26px] font-medium tracking-[-0.03em]">RAS knows people by their token.</h1>
          <p className="mt-2 text-ash text-[13.5px]">Paste yours to see what is running and what is moving. It stays in this tab and is forgotten when the tab closes.</p>
        </div>
        <Field type="password" autoFocus autoComplete="off" value={value} onChange={(e) => setValue(e.target.value)} placeholder="Your RAS token" aria-label="Your RAS token" />
        <Button kind="solid" type="submit">Open</Button>
        {problem && <p className="text-stop text-[13px]">{problem}</p>}
      </form>
    </div>
  );
}

function Screen({ onLeave }: { onLeave: (why: string) => void }) {
  const { state, problem, refresh } = useRas(onLeave);
  const [page, id, query] = useRoute();
  const [palette, setPalette] = useState(false);
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if ((e.metaKey || e.ctrlKey) && e.key === "k") { e.preventDefault(); setPalette((open) => !open); } };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
  const current = pages.find((p) => p.path === page) || pages[0];
  useEffect(() => { document.title = `${current.label} · RAS`; }, [current]);
  if (!state) return <div className="dots min-h-screen grid place-items-center text-smoke">{problem || "Asking RAS what it knows…"}</div>;
  const waiting = state.releases.filter((r) => mood(r) === "waiting").length;
  const moving = state.releases.filter((r) => mood(r) === "moving").length;
  return (
    <Tooltip.Provider>
      <div className="grid grid-cols-[232px_minmax(0,1fr)] max-lg:grid-cols-1 min-h-screen">
        <aside className="max-lg:hidden sticky top-0 h-screen flex flex-col border-r border-edge px-3 py-4">
          <a href="#/overview" className="flex items-center gap-3 px-2.5 mb-6"><Mark /><span><span className="block text-[15px] font-semibold tracking-[0.06em] leading-none">RAS</span><span className="block label mt-1 truncate max-w-[150px]">{location.host}</span></span></a>
          <nav className="grid gap-0.5">
            {pages.map((p) => (
              <a key={p.path} href={`#/${p.path}`} className={cx("group flex items-center gap-3 h-9 px-2.5 rounded-lg text-[13.5px] transition", p === current ? "bg-white/[0.08] text-chalk shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]" : "text-ash hover:text-chalk hover:bg-white/[0.04]")}>
                <p.icon size={15} strokeWidth={1.75} className={p === current ? "text-chalk" : "text-smoke group-hover:text-ash"} />
                {p.label}
                {p.path === "overview" && waiting > 0 && <span className="ml-auto grid place-items-center min-w-5 h-5 px-1 rounded-full bg-wait text-ink text-[11px] font-semibold">{waiting}</span>}
                {p.path === "releases" && moving > 0 && <span className="ml-auto"><Light mood="moving" pulse size={6} /></span>}
              </a>
            ))}
          </nav>
          <div className="mt-auto grid gap-3">
            <a href="#/ledger" className="rounded-xl border border-edge p-3 hover:border-rim transition">
              <div className="flex items-center gap-2 text-go text-[12px]"><ShieldCheck size={13} /> Ledger</div>
              <div className="mt-1.5 text-[20px] font-medium num leading-none">{state.events.toLocaleString()}</div>
              <div className="label mt-1">events recorded</div>
            </a>
            <div className="flex items-center gap-2.5 px-2">
              <span className="grid place-items-center w-7 h-7 rounded-full bg-white/10 text-[12px] font-medium">{state.me.name.slice(0, 1).toUpperCase()}</span>
              <span className="text-[13px] truncate">{state.me.name}</span>
              <button className="ml-auto text-smoke hover:text-chalk" onClick={() => onLeave("")} aria-label="Leave"><LogOut size={14} /></button>
            </div>
          </div>
        </aside>
        <div className="min-w-0">
          <div className="sticky top-0 z-30 flex items-center gap-4 h-14 px-8 max-lg:px-4 border-b border-edge bg-ink/75 backdrop-blur-xl">
            <span className="text-[13.5px] text-ash">{current.label}{id && <span className="text-smoke"> / <span className="text-chalk">{id}</span></span>}</span>
            <button onClick={() => setPalette(true)} className="ml-auto flex items-center gap-2 h-8 w-[280px] max-sm:w-auto px-3 rounded-lg border border-edge bg-white/[0.02] text-smoke text-[12.5px] hover:border-rim transition">
              <Search size={13} /> <span className="max-sm:hidden">Jump to a service or a release</span><span className="ml-auto max-sm:hidden"><Kbd>⌘K</Kbd></span>
            </button>
            <span className="flex items-center gap-2 label"><Light mood={problem ? "stopped" : "live"} pulse={!problem} size={6} />{problem ? "not reached" : "live"}</span>
          </div>
          <main className="px-8 max-lg:px-4 py-7 max-w-[1400px] mx-auto">
            {page === "services" ? (id ? <ServicePage state={state} name={id} refresh={refresh} /> : <Services state={state} on={query.get("on") || ""} within={query.get("in") || ""} />)
              : page === "releases" ? (id ? <ReleasePage state={state} id={id} refresh={refresh} /> : <Releases state={state} refresh={refresh} within={query.get("in") || ""} />)
              : page === "targets" ? <Targets state={state} at={query.get("at") || ""} />
              : page === "agents" ? <Agents state={state} refresh={refresh} who={query.get("who") || ""} />
              : page === "ledger" ? <Ledger state={state} by={query.get("by") || ""} />
              : <Overview state={state} refresh={refresh} />}
          </main>
        </div>
      </div>
      <Palette state={state} open={palette} onClose={() => setPalette(false)} />
    </Tooltip.Provider>
  );
}

function Palette({ state, open, onClose }: { state: State; open: boolean; onClose: () => void }) {
  const pick = (path: string) => { go(path); onClose(); };
  const item = "flex items-center gap-3 h-10 px-3 rounded-lg text-[13.5px] text-ash cursor-pointer data-[selected=true]:bg-white/[0.08] data-[selected=true]:text-chalk";
  return (
    <Command.Dialog open={open} onOpenChange={(next) => !next && onClose()} label="Jump to" overlayClassName="fixed inset-0 z-40 bg-black/70 backdrop-blur-sm" contentClassName="fixed left-1/2 top-[16vh] z-50 w-[min(620px,92vw)] -translate-x-1/2 panel bg-coal shadow-[0_40px_120px_-20px_rgba(0,0,0,0.95)] overflow-hidden animate-rise">
      <div className="flex items-center gap-3 px-4 h-13 border-b border-edge"><Search size={15} className="text-smoke" /><Command.Input autoFocus placeholder="A page, a service, a release…" className="flex-1 h-12 bg-transparent outline-none text-[15px] placeholder:text-smoke" /><Kbd>esc</Kbd></div>
      <Command.List className="max-h-[52vh] overflow-y-auto p-2">
        <Command.Empty className="px-3 py-6 text-center text-smoke text-[13px]">Nothing is called that.</Command.Empty>
        <Command.Group heading="Pages" className="[&_[cmdk-group-heading]]:label [&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:py-1.5">
          {pages.map((p) => <Command.Item key={p.path} value={`page ${p.label}`} onSelect={() => pick(p.path)} className={item}><p.icon size={14} />{p.label}<CornerDownLeft size={12} className="ml-auto opacity-40" /></Command.Item>)}
        </Command.Group>
        <Command.Group heading="Services" className="[&_[cmdk-group-heading]]:label [&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:py-1.5">
          {state.services.map((s) => <Command.Item key={s.name} value={`service ${s.name} ${s.origin?.path || ""}`} onSelect={() => pick(`services/${s.name}`)} className={item}><Boxes size={14} />{s.name}<span className="ml-auto tag">{s.latest ? short(s.latest) : ""}</span></Command.Item>)}
        </Command.Group>
        <Command.Group heading="Releases" className="[&_[cmdk-group-heading]]:label [&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:py-1.5">
          {state.releases.slice(0, 30).map((r) => <Command.Item key={r.id} value={`release ${r.id} ${r.service} ${r.version.tag}`} onSelect={() => pick(`releases/${r.id}`)} className={item}><Light mood={mood(r)} size={6} />{r.service}<span className="tag">{short(r.version.tag)}</span><span className="ml-auto tag">{r.id}</span></Command.Item>)}
        </Command.Group>
      </Command.List>
    </Command.Dialog>
  );
}
