import type { CheckLimit, ReleaseTrigger, Strategy } from "../api/contract";

const dateTime = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  hour: "2-digit",
  minute: "2-digit",
  timeZone: "UTC",
});

/** "3 Nov, 07:40 UTC". Always UTC, so people in different time zones read the same time. */
export function formatTime(rfc3339: string): string {
  return `${dateTime.format(new Date(rfc3339))} UTC`;
}

export function minutes(seconds: number): number {
  return Math.round(seconds / 60);
}

export function describeTrigger(trigger: ReleaseTrigger): string {
  if (trigger.kind === "git") {
    return `Git ${trigger.commit} by ${trigger.author}`;
  }
  return `${trigger.actor.name} (${trigger.actor.kind})`;
}

/** Blue-green has no traffic percentages people talk about: it previews, then switches. */
export function stepLabel(strategy: Strategy, weight: number): string {
  if (strategy === "blue-green") {
    return weight === 0 ? "preview" : "switch";
  }
  return `${weight}%`;
}

export function formatMeasure(value: number | null, unit: string): string {
  if (value === null) return "–";
  return unit === "%" ? `${value}%` : `${value} ${unit}`;
}

export function formatLimit(limit: CheckLimit, unit: string): string {
  return limit.kind === "max" ? `under ${formatMeasure(limit.value, unit)}` : `under +${limit.percent}%`;
}
