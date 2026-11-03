import type { Provider } from "../api/contract";

/** Times are always shown in UTC, so people in different time zones read the same moment. */
const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", timeZone: "UTC" });
const dayAndClock = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  hour: "2-digit",
  minute: "2-digit",
  timeZone: "UTC",
});
const weekdayAndDay = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
const dayWithYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto", style: "short" });

/** "10:42 UTC" */
export function formatClock(iso: string): string {
  return `${clock.format(new Date(iso))} UTC`;
}

/** "3 Nov, 10:42 UTC" */
export function formatDayAndClock(iso: string): string {
  return `${dayAndClock.format(new Date(iso))} UTC`;
}

/** "now", "3 min ago", "in 8 min", "2 hr. ago", "yesterday" */
export function formatRelative(iso: string, now: number): string {
  const seconds = Math.round((Date.parse(iso) - now) / 1000);
  if (Math.abs(seconds) < 45) return "now";
  // Round before picking the unit, so 59.5 min reads "1 hr. ago" rather than "60 min ago".
  const minutes = Math.round(seconds / 60);
  if (Math.abs(minutes) < 60) return relative.format(minutes, "minute");
  const hours = Math.round(seconds / 3600);
  if (Math.abs(hours) < 24) return relative.format(hours, "hour");
  return relative.format(Math.round(seconds / 86400), "day");
}

/** The UTC calendar day, "2026-11-03", so every viewer groups the same moment into the same day. */
export function utcDay(time: string | number): string {
  return new Date(time).toISOString().slice(0, 10);
}

/** "Today", "Yesterday", "Mon 2 Nov", or "2 Nov 2025" in another year; UTC days. */
export function formatDay(time: string | number, now: number): string {
  const day = utcDay(time);
  const today = utcDay(now);
  if (day === today) return "Today";
  if (day === utcDay(now - 86_400_000)) return "Yesterday";
  const format = day.slice(0, 4) === today.slice(0, 4) ? weekdayAndDay : dayWithYear;
  return format.format(new Date(time));
}

/** "45 s", "10 min", "1 h 30 min" */
export function formatDuration(seconds: number): string {
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`;
}

const providerNames: Record<Provider, string> = { aws: "AWS", gcp: "GCP", azure: "Azure", "on-prem": "On-prem" };

/** "AWS", "GCP", "Azure", "On-prem" */
export function providerName(provider: Provider): string {
  return providerNames[provider];
}
