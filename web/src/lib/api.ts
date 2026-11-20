// The screen's only way to RAS: the HTTP API, called as the person whose
// token this tab was given. The screen holds no rule and no data of its own.
import { useCallback, useEffect, useRef, useState } from "react";

export type Step = { weight?: number; run?: string; holdSeconds?: number };
export type StepView = { weight?: number; run?: string; state: "done" | "now" | "next" | "failed" | "stopped" | "skipped"; seconds?: number };
// noLimit: the check only compares, and there was nothing to compare with.
export type Result = { metric: string; stable: number | null; candidate: number; limit: number; noLimit?: boolean; pass: boolean };
export type Check = { metric: string; max?: number; maxIncreasePercent?: number };
export type StageSpec = { name: string; target: string; steps: Step[]; checks?: Check[]; approval?: boolean; soakSeconds?: number };
export type Stage = StageSpec & { status: "pending" | "progressing" | "completed" | "rolled-back" | "halted"; step: number; since?: string; startedAt?: string; approvedBy?: string; results?: Result[]; trial?: TrialRun };
export type Measure = { requests: number; errorRate: number; p50: number; p95: number; p99: number };
export type TrialRun = { release: string; tag: string; stage: string; at: string; passed: boolean; measure: Measure; before?: Measure };
export type Health = { at: string; windowHours: number; requests: number; availability: number; p95: number; budgetLeft?: number; state: "healthy" | "burning" | "spent" | "quiet"; sentence: string };
export type Service = { name: string; path: StageSpec[]; origin?: { id: string; path: string }; port?: number; live: string[]; latest?: string; commit?: string; waiting?: string; active?: string; health?: Health; proof?: { at: string; release: string; caught: boolean }; trials?: TrialRun[] };
export type Reading = { at: string; stage: number; weight: number; results: Result[] };
export type Release = {
  id: string; service: string; status: "progressing" | "paused" | "rolling-back" | "rolled-back" | "completed" | "superseded";
  version: { tag: string; commit?: string; ref?: string; pushedAt: string; pushedBy: string };
  startedBy: string; startedAt: string; finishedAt?: string; stages: Stage[]; steps: StepView[][];
  explanation: { sentence: string; brief?: string; needs?: string; nextAt?: string }; actions: string[]; trend?: Reading[];
};
export type Host = { id: string; online: boolean; services?: Record<string, { version: string; state: string; detail?: string }> };
export type Target = { name: string; kind: string; hosts?: Host[] };
export type Grant = { id: string; agent: string; services: string[]; actions: string[]; expires?: string; by: string; created: string };
export type Agent = { id: string; name: string; grants: Grant[]; acted: number; denied: number };
export type State = { at: string; headline: string; me: { id: string; name: string; kind: string }; services: Service[]; releases: Release[]; agents: Agent[]; targets: Target[]; names: Record<string, string>; actors: { id: string; name: string; kind: string }[]; acted: Record<string, number>; denied: Record<string, number>; first?: string; events: number };
export type Event = { seq: number; at: string; type: string; actor: string; service?: string; release?: string; summary: string; hash: string; prev: string };

const KEY = "ras-token";
export const token = {
  get: () => sessionStorage.getItem(KEY) || "",
  set: (value: string) => sessionStorage.setItem(KEY, value.trim()),
  clear: () => sessionStorage.removeItem(KEY),
};

export class Refused extends Error {}

export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Authorization: `Bearer ${token.get()}` };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res: Response;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: "no-store", signal: AbortSignal.timeout(15000) });
  } catch {
    throw new Error("RAS can't be reached right now.");
  }
  const answer = await res.json().catch(() => ({}));
  if (res.status === 401) throw new Refused(answer.error?.message || "RAS doesn't know that token.");
  if (!res.ok) throw new Error(answer.error?.message || `RAS answered ${res.status}.`);
  return answer as T;
}

// useRas asks RAS what it knows every two seconds while the tab is looked at.
export function useRas(onRefused: (why: string) => void) {
  const [state, setState] = useState<State | null>(null);
  const [problem, setProblem] = useState("");
  const refused = useRef(onRefused);
  refused.current = onRefused;
  // One question at a time, and only the newest answer is shown: an older
  // one arriving late must never take a finished release back to moving.
  const asking = useRef(false), asked = useRef(0), shown = useRef(0);
  const refresh = useCallback(async (force?: unknown) => {
    if (asking.current && force !== true) return;
    asking.current = true;
    const mine = ++asked.current;
    try {
      const fresh = await call<State>("GET", "/api/state");
      if (mine > shown.current) { shown.current = mine; setState(fresh); setProblem(""); }
    } catch (err) {
      if (err instanceof Refused) refused.current(err.message);
      else setProblem((err as Error).message);
    } finally {
      asking.current = false;
    }
  }, []);
  useEffect(() => {
    refresh();
    const timer = setInterval(() => document.visibilityState === "visible" && refresh(), 2000);
    return () => clearInterval(timer);
  }, [refresh]);
  // What a page calls after it acted is asked at once; the clock's own asks wait their turn.
  return { state, problem, refresh: useCallback(() => refresh(true), [refresh]) };
}

// useEvents reads the ledger, oldest first: all of it, one release's
// part, or what one actor did.
export function useEvents(release: string, limit: number, every = 4000, actor = "", wanted = true) {
  const [events, setEvents] = useState<Event[] | null>(null);
  useEffect(() => {
    if (!wanted) return;
    let alive = true;
    const read = () => call<Event[]>("GET", `/api/events?limit=${limit}${release ? `&release=${encodeURIComponent(release)}` : ""}${actor ? `&actor=${encodeURIComponent(actor)}` : ""}`)
      .then((found) => alive && setEvents(found.reverse())).catch(() => {});
    read();
    const timer = setInterval(() => document.visibilityState === "visible" && read(), every);
    return () => { alive = false; clearInterval(timer); };
  }, [release, limit, every, actor, wanted]);
  return events;
}

export function useVerified() {
  const [check, setCheck] = useState<{ events: number; intact: boolean; problem?: string } | null>(null);
  useEffect(() => {
    const read = () => call<{ events: number; intact: boolean; problem?: string }>("GET", "/api/ledger/verify").then(setCheck).catch(() => {});
    read();
    const timer = setInterval(read, 30000);
    return () => clearInterval(timer);
  }, []);
  return check;
}

// SetupCheck is one thing RAS needs around it to release, and whether it has it.
export type SetupCheck = { name: string; state: "ok" | "not yet" | "fix"; said: string; fix?: string };

// useChecks asks RAS what it still needs around it. Each check may call
// GitLab or RAS's own address, so it asks every 30 seconds, not every two.
// A RAS too old to answer gives no checks, and the screen shows none.
export function useChecks() {
  const [checks, setChecks] = useState<SetupCheck[]>([]);
  useEffect(() => {
    let alive = true;
    const read = () => call<{ checks: SetupCheck[] }>("GET", "/api/checks").then((a) => alive && setChecks(a.checks)).catch(() => {});
    read();
    const timer = setInterval(() => document.visibilityState === "visible" && read(), 30000);
    return () => { alive = false; clearInterval(timer); };
  }, []);
  return checks;
}

// decoded is a part of the address as it was meant, or as written when it
// can't be read: a stray % must not blank the screen.
export function decoded(part: string): string {
  try { return decodeURIComponent(part); } catch { return part; }
}

// useRoute is the page the address names, and what it narrows the page
// to: #/releases/r-0042, #/services?on=canary.
export function useRoute(): [string, string | undefined, URLSearchParams] {
  const read = () => {
    const [path, query = ""] = location.hash.split("?");
    const [, page = "overview", id] = path.split("/");
    return [page, id && decoded(id), new URLSearchParams(query)] as [string, string | undefined, URLSearchParams];
  };
  const [route, setRoute] = useState(read);
  useEffect(() => {
    const change = () => { setRoute(read()); scrollTo(0, 0); };
    addEventListener("hashchange", change);
    return () => removeEventListener("hashchange", change);
  }, []);
  return route;
}
export const go = (path: string) => { location.hash = `#/${path}`; };
