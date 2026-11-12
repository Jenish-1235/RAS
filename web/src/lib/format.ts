import type { Release } from "./api";

const two = (n: number) => String(n).padStart(2, "0");
const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

export const clock = (iso: string) => { const d = new Date(iso); return `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`; };
export const day = (iso: string) => { const d = new Date(iso); return `${d.getDate()} ${months[d.getMonth()]}`; };

export function span(seconds: number) {
  seconds = Math.max(0, Math.round(seconds));
  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ${two(seconds % 60)}s`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ${two(Math.floor((seconds % 3600) / 60))}m`;
  return `${Math.floor(seconds / 86400)}d ${Math.floor((seconds % 86400) / 3600)}h`;
}

export function ago(iso: string, now = Date.now()) {
  const s = (now - Date.parse(iso)) / 1000;
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)}m ago`;
  if (s < 86400) return `${Math.round(s / 3600)}h ago`;
  if (s < 7 * 86400) return `${Math.round(s / 86400)}d ago`;
  return day(iso);
}

export const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;
export const list = (words: string[]) => (words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words.at(-1)}`);

// mood is the one state a release is in: the only thing that gets colour.
export type Mood = "moving" | "waiting" | "live" | "stopped" | "past";
export function mood(r: Release): Mood {
  const needs = r.explanation?.needs;
  if (r.status === "progressing") return needs === "approval" || needs === "resume" ? "waiting" : "moving";
  if (r.status === "paused") return "waiting";
  if (r.status === "rolling-back" || r.status === "rolled-back") return "stopped";
  return r.status === "completed" ? "live" : "past";
}
export const moodWord = (r: Release) => (r.status === "rolling-back" ? "Rolling back" : r.status === "paused" ? "Paused" : { moving: "Moving", waiting: "Needs you", live: "Live", stopped: "Rolled back", past: "Replaced" }[mood(r)]);

export const took = (r: Release) => (r.finishedAt ? (Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 1000 : 0);
// short keeps the part of a version's name that tells versions apart.
export const short = (tag: string) => (/^\d{8}-/.test(tag) ? tag.slice(9) : tag.length > 24 ? `${tag.slice(0, 22)}…` : tag);
export const digest = (version = "") => version.split("sha256:").pop()!.slice(0, 10);

// byHand is the project of a service no forge builds: it was set up by hand.
export const byHand = "set up by hand";

// projectOf is the project a service is built from, or byHand.
export const projectOf = (s: { origin?: { path: string } } | undefined) => s?.origin?.path || byHand;

// eventMood is how an event of the ledger reads: a stop, a release that
// went live, a wait for a person, or the past.
export const eventMood = (type: string) =>
  type.includes("failed") || type === "action.denied" || type.includes("rollback") || type.includes("rolled_back") || type === "stage.reverted" ? "stopped"
    : type === "release.completed" ? "live" : type === "gate.waiting" || type === "release.paused" ? "waiting" : "past";
