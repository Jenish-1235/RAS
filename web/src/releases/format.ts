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
