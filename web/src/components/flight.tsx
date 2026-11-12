// How a release is drawn: as light travelling along a track through its
// stages. Small in a row, large on its own page, and as a board of lamps
// for what every service runs on every stage.
import { useEffect, useState } from "react";
import { Check, CircleSlash, Gauge, Hand, Minus, X } from "lucide-react";
import { call, go, type Release, type Service, type Stage } from "../lib/api";
import { mood, moodWord, short, span } from "../lib/format";
import { Button, cx, Field, Modal, StateChip, Tip, tone } from "./ui";
import { Ring } from "./charts";

// Track is a release in one line: a stretch for each stage, a tick for
// each step, and the release wherever its current step is.
export function Track({ release, stretch = 64 }: { release: Release; stretch?: number }) {
  const feel = mood(release), color = tone[feel];
  const top = 8, left = 6, width = left * 2 + release.stages.length * stretch;
  const asking = feel === "waiting" && release.status === "progressing" ? release.stages.findIndex((st) => st.status === "pending") : -1;
  return (
    <svg width={width} height={30} className="overflow-visible shrink-0" role="img" aria-label={release.explanation.sentence}>
      {release.stages.map((stage, i) => {
        const from = left + i * stretch, to = from + stretch, steps = release.steps[i] || [];
        const at = (j: number) => from + ((j + 1) * stretch) / (steps.length + 1);
        let reached = from;
        if (stage.status === "completed") reached = to;
        else steps.forEach((s, j) => { if (s.state === "done" || s.state === "now") reached = at(j); });
        const failed = steps.findIndex((s) => s.state === "failed");
        const lit = feel === "stopped" || feel === "past" ? "rgba(255,255,255,0.28)" : color === "#ffffff" ? "#fff" : feel === "waiting" ? "#fff" : "#fff";
        return (
          <g key={i}>
            <line x1={from} x2={to} y1={top} y2={top} stroke="rgba(255,255,255,0.12)" strokeWidth="2" strokeLinecap="round" />
            {reached > from && <line x1={from} x2={reached} y1={top} y2={top} stroke={lit} strokeWidth="2" strokeLinecap="round" style={feel === "moving" ? { filter: "drop-shadow(0 0 4px rgba(255,255,255,0.8))" } : undefined} />}
            {steps.map((s, j) => s.state === "now" && feel === "moving" ? (
              <g key={j}>
                <circle cx={at(j)} cy={top} r="4" fill="#fff" className="animate-breathe" style={{ transformOrigin: `${at(j)}px ${top}px` }} />
                <circle cx={at(j)} cy={top} r="4" fill="#fff" style={{ filter: "drop-shadow(0 0 6px #fff)" }} />
              </g>
            ) : j === failed ? <circle key={j} cx={at(j)} cy={top} r="3.5" fill="var(--color-stop)" style={{ filter: "drop-shadow(0 0 5px var(--color-stop))" }} /> : null)}
            {i === asking && (
              <g>
                <circle cx={from + 12} cy={top} r="4" fill="var(--color-wait)" className="animate-breathe" style={{ transformOrigin: `${from + 12}px ${top}px` }} />
                <circle cx={from + 12} cy={top} r="4" fill="var(--color-wait)" style={{ filter: "drop-shadow(0 0 6px var(--color-wait))" }} />
              </g>
            )}
            <circle cx={to} cy={top} r="3.5" fill={stage.status === "completed" ? lit : "var(--color-ink)"} stroke={stage.status === "completed" ? lit : failed >= 0 ? "var(--color-stop)" : "rgba(255,255,255,0.25)"} strokeWidth="1.5" />
            <text x={to} y={top + 19} textAnchor="middle" fontSize="10" className={cx("font-mono", stage.status === "progressing" || i === asking ? "fill-chalk" : "fill-smoke")}>{stage.name}</text>
          </g>
        );
      })}
    </svg>
  );
}

// Lamps is the board: every service against every stage. A lit lamp runs
// the newest version, a dim one an older version, a hollow one nothing.
export function Lamps({ services }: { services: Service[] }) {
  const stages = services.reduce<string[]>((longest, s) => (s.path.length > longest.length ? s.path.map((st) => st.name) : longest), []);
  for (const s of services) for (const st of s.path) if (!stages.includes(st.name)) stages.push(st.name);
  return (
    <div className="px-5 py-4">
      <div className="grid gap-x-10 gap-y-0 sm:grid-cols-2">
        {[0, 1].map((col) => (
          <div key={col} className={cx("grid items-center gap-x-3", col === 1 && "max-sm:hidden")} style={{ gridTemplateColumns: `minmax(0,1fr) repeat(${stages.length}, 62px)` }}>
            <span />
            {stages.map((name) => <span key={name} className="label text-center font-mono text-[10.5px] pb-2">{name}</span>)}
          </div>
        ))}
        {services.map((s) => (
          <a key={s.name} href={`#/services/${s.name}`} className="group grid items-center gap-x-3 h-7 rounded-md -mx-2 px-2 row-hover" style={{ gridTemplateColumns: `minmax(0,1fr) repeat(${stages.length}, 62px)` }}>
            <span className="truncate text-[13px] text-ash group-hover:text-chalk transition">{s.name}</span>
            {stages.map((name) => {
              const i = s.path.findIndex((st) => st.name === name);
              if (i < 0) return <span key={name} className="mx-auto w-3 h-px bg-dust" />;
              const tag = s.live[i], newest = tag && tag === s.latest;
              return (
                <Tip key={name} text={tag ? <span>{s.name} on {name} runs <span className="font-mono">{short(tag)}</span>{!newest && ", behind the newest"}</span> : `Nothing of ${s.name} runs on ${name}`}>
                  <span className="mx-auto h-[9px] w-9 rounded-full transition-all duration-700" style={tag ? { background: newest ? "#fff" : "rgba(255,255,255,0.3)", boxShadow: newest ? "0 0 10px rgba(255,255,255,0.55)" : "none" } : { border: "1px solid rgba(255,255,255,0.18)" }} />
                </Tip>
              );
            })}
          </a>
        ))}
      </div>
    </div>
  );
}

const verbs = [
  { action: "release.approve", verb: "approve", label: "Approve", kind: "solid" as const },
  { action: "release.resume", verb: "resume", label: "Resume", kind: "solid" as const },
  { action: "release.skip-wait", verb: "skip-wait", label: "End the wait", asks: "Why end the wait early?", kind: "line" as const },
  { action: "release.pause", verb: "pause", label: "Pause", asks: "Why pause it?", kind: "line" as const },
  { action: "release.rollback", verb: "rollback", label: "Roll back", asks: "Why roll it back?", kind: "danger" as const },
];

// Acts are the things the reader may do to a release: only what RAS lists.
export function Acts({ release, refresh, all, size = "sm" }: { release: Release; refresh: () => void; all?: boolean; size?: "sm" | "md" }) {
  const [asking, setAsking] = useState<(typeof verbs)[number] | null>(null);
  const [reason, setReason] = useState("");
  const [problem, setProblem] = useState("");
  const can = verbs.filter((v) => release.actions?.includes(v.action));
  const shown = all ? can : can.filter((v) => v.kind === "solid" || v.verb === "rollback" || (v.verb === "pause" && !can.some((x) => x.kind === "solid")));
  const run = async (verb: string, why = "") => {
    try {
      await call("POST", `/api/releases/${release.id}/${verb}`, { reason: why });
      setAsking(null); setReason(""); setProblem("");
      refresh();
    } catch (err) { setProblem((err as Error).message); }
  };
  return (
    <div className="flex items-center gap-2" onClick={(e) => e.stopPropagation()}>
      {shown.map((v) => <Button key={v.verb} kind={v.kind} size={size} onClick={() => (v.asks ? setAsking(v) : run(v.verb))}>{v.label}</Button>)}
      {problem && !asking && <span className="text-stop text-[12px]">{problem}</span>}
      <Modal open={Boolean(asking)} onClose={() => { setAsking(null); setProblem(""); }} title={`${asking?.label} ${release.service} ${short(release.version.tag)}`}>
        <form onSubmit={(e) => { e.preventDefault(); if (asking) run(asking.verb, reason); }} className="grid gap-4">
          <p className="text-ash text-[13.5px]">It is written in the ledger with your name. A reason helps whoever reads it later.</p>
          <Field autoFocus value={reason} onChange={(e) => setReason(e.target.value)} placeholder={asking?.asks} aria-label={asking?.asks} />
          {problem && <p className="text-stop text-[13px]">{problem}</p>}
          <div className="flex justify-end gap-2"><Button type="button" kind="ghost" onClick={() => setAsking(null)}>Never mind</Button><Button type="submit" kind={asking?.kind === "danger" ? "danger" : "solid"}>{asking?.label}</Button></div>
        </form>
      </Modal>
    </div>
  );
}

// useNow gives the time, again every half second, for things that count down.
export function useNow(every = 500) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => { const t = setInterval(() => setNow(Date.now()), every); return () => clearInterval(t); }, [every]);
  return now;
}

const icons = { done: Check, failed: X, stopped: Hand, skipped: Minus, next: null, now: null };

// Flight is a release on its own page: a column for each stage, its steps
// in order, and the one it is on counting down.
export function Flight({ release }: { release: Release }) {
  const now = useNow();
  const feel = mood(release);
  return (
    <div className="flex items-stretch gap-0 overflow-x-auto pb-1">
      {release.stages.map((stage, i) => (
        <div key={stage.name} className="flex items-stretch">
          {i > 0 && <Gate stage={stage} waiting={feel === "waiting" && stage.status === "pending" && release.stages[i - 1].status === "completed"} lit={stage.status !== "pending"} />}
          <StageColumn release={release} stage={stage} index={i} now={now} />
        </div>
      ))}
    </div>
  );
}

function Gate({ stage, waiting, lit }: { stage: Stage; waiting: boolean; lit: boolean }) {
  return (
    <div className="relative w-16 shrink-0 flex items-center justify-center">
      <svg className="absolute inset-0 w-full h-full" preserveAspectRatio="none"><line x1="0" x2="100%" y1="50%" y2="50%" stroke={lit ? "#fff" : "rgba(255,255,255,0.18)"} strokeWidth="1.5" strokeDasharray="4 4" className={waiting ? "" : lit ? "" : "animate-dash"} /></svg>
      {stage.approval && (
        <Tip text={stage.approvedBy ? `Approved by ${stage.approvedBy}` : waiting ? "Waiting for a person to approve" : "A person approves before this stage"}>
          <span className="relative grid place-items-center w-7 h-7 rounded-full border bg-ink" style={{ borderColor: waiting ? "var(--color-wait)" : stage.approvedBy ? "#fff" : "rgba(255,255,255,0.2)", boxShadow: waiting ? "0 0 18px var(--color-wait)" : "none", color: waiting ? "var(--color-wait)" : stage.approvedBy ? "#fff" : "var(--color-smoke)" }}>
            <Hand size={13} />
          </span>
        </Tip>
      )}
    </div>
  );
}

function StageColumn({ release, stage, index, now }: { release: Release; stage: Stage; index: number; now: number }) {
  const steps = release.steps[index] || [];
  const active = stage.status === "progressing";
  return (
    <div className={cx("w-[270px] shrink-0 rounded-xl border p-4 transition-all duration-500 bg-ink/60", active ? "border-white/35 bg-white/[0.04] shadow-[0_0_40px_-12px_rgba(255,255,255,0.35)]" : "border-edge bg-white/[0.015]")}>
      <div className="flex items-center gap-2 mb-3">
        <span className={cx("text-[13.5px] font-medium", stage.status === "pending" && "text-ash")}>{stage.name}</span>
        <span className="ml-auto label">{{ pending: "to come", progressing: "now", completed: "done", "rolled-back": "taken back", halted: "not reached" }[stage.status]}</span>
      </div>
      <div className="grid gap-1.5">
        {steps.map((step, j) => {
          const Icon = icons[step.state];
          const hold = stage.steps[j]?.holdSeconds || 0;
          const since = stage.since ? (now - Date.parse(stage.since)) / 1000 : 0;
          const left = release.explanation.nextAt ? Math.max(0, (Date.parse(release.explanation.nextAt) - now) / 1000) : Math.max(0, hold - since);
          const isNow = step.state === "now" && release.status === "progressing";
          return (
            <div key={j} className={cx("flex items-center gap-2.5 rounded-lg px-2.5 h-10 text-[13px]", isNow ? "bg-white/[0.07]" : "", step.state === "skipped" || step.state === "next" ? "text-smoke" : "")}>
              {isNow && hold > 0 ? <Ring value={1 - left / hold} size={22} /> : (
                <span className={cx("grid place-items-center w-[22px] h-[22px] rounded-full border", step.state === "done" ? "border-white/60 text-chalk" : step.state === "failed" ? "border-stop text-stop" : "border-edge text-smoke")} style={step.state === "failed" ? { boxShadow: "0 0 12px var(--color-stop)" } : undefined}>
                  {Icon ? <Icon size={12} strokeWidth={2.5} /> : isNow ? <span className="w-1.5 h-1.5 rounded-full bg-white animate-pulse" /> : <span className="w-1 h-1 rounded-full bg-dust" />}
                </span>
              )}
              <span className="truncate">{step.run === "load test" ? <span className="inline-flex items-center gap-1.5"><Gauge size={13} /> Load test</span> : step.run ? <>Run <span className="font-mono text-[12.5px]">{step.run}</span></> : <>Traffic to <span className="num font-medium">{step.weight}%</span></>}</span>
              <span className="ml-auto font-mono text-[11.5px] text-smoke">{step.state === "done" && step.seconds != null ? span(step.seconds) : isNow && hold > 0 ? span(left) : step.state === "failed" ? "failed" : ""}</span>
            </div>
          );
        })}
      </div>
      {stage.trial && (
        <div className="mt-3 pt-3 border-t border-edge">
          <div className="flex items-center gap-1.5 text-[12px]" style={{ color: stage.trial.passed ? "var(--color-ash)" : "var(--color-stop)" }}><Gauge size={12} /> Under load, {stage.trial.measure.requests.toLocaleString()} requests</div>
          <div className="mt-2 grid grid-cols-4 gap-2">
            {([["p50", stage.trial.measure.p50, stage.trial.before?.p50, "ms"], ["p95", stage.trial.measure.p95, stage.trial.before?.p95, "ms"], ["p99", stage.trial.measure.p99, stage.trial.before?.p99, "ms"], ["failed", stage.trial.measure.errorRate, stage.trial.before?.errorRate, "%"]] as const).map(([name, value, before, unit]) => (
              <Tip key={name} text={before != null ? `${before.toFixed(unit === "%" ? 2 : 1)}${unit === "%" ? "%" : " ms"} for the version before` : "the first load test on this stage"}>
                <div>
                  <div className="label">{name}</div>
                  <div className={cx("num text-[14px] font-medium", before != null && value > before * 1.5 && value - before > 5 && "text-stop")}>{value.toFixed(unit === "%" ? 2 : 1)}<span className="text-[10px] text-smoke ml-0.5">{unit}</span></div>
                </div>
              </Tip>
            ))}
          </div>
        </div>
      )}
      {stage.results && stage.results.length > 0 && (
        <div className="mt-3 pt-3 border-t border-edge grid gap-1">
          {stage.results.map((r) => (
            <div key={r.metric} className="flex items-center text-[12px]">
              <span className="text-smoke">{r.metric === "error-rate" ? "error rate" : "p95"}</span>
              <span className={cx("ml-auto font-mono", r.pass ? "text-ash" : "text-stop")}>{r.metric === "error-rate" ? `${r.candidate.toFixed(2)}%` : `${Math.round(r.candidate)} ms`}</span>
              <span className="ml-2 font-mono text-dust">/ {r.metric === "error-rate" ? `${r.limit.toFixed(2)}%` : `${Math.round(r.limit)} ms`}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

// ReleaseRow is a release in a list: who, where it is, what it says.
export function ReleaseRow({ release, refresh }: { release: Release; refresh: () => void }) {
  const feel = mood(release);
  return (
    <div onClick={() => go(`releases/${release.id}`)} className="grid grid-cols-[minmax(140px,1.1fr)_auto_minmax(160px,2fr)_auto] items-center gap-6 px-5 h-[60px] border-b border-edge last:border-0 row-hover cursor-pointer">
      <div className="min-w-0">
        <a href={`#/releases/${release.id}`} className="block truncate text-[13.5px] font-medium">{release.service}</a>
        <span className="tag block truncate">{short(release.version.tag)}</span>
      </div>
      <div className="w-[214px]"><Track release={release} /></div>
      <p className={cx("truncate text-[13px]", feel === "waiting" ? "text-chalk" : "text-ash")}>{release.explanation.brief || release.explanation.sentence}</p>
      <div className="flex justify-end min-w-[120px]">
        {feel === "moving" || feel === "waiting" || release.status === "rolling-back" ? <Acts release={release} refresh={refresh} /> : <StateChip mood={feel}>{moodWord(release)}</StateChip>}
      </div>
    </div>
  );
}

export const NotOnPath = () => <CircleSlash size={12} className="text-dust" />;
