/**
 * Fixture times are written as the story's wall clock (anchored at 10:45 UTC on
 * 3 Nov 2026) and shifted to when the app loads, so the demo always reads as
 * happening now: "2 min ago" stays true whenever someone opens it.
 */
const storyNow = Date.parse("2026-11-03T10:45:00Z");
const shift = Date.now() - storyNow;

export function at(storyTime: string): string {
  return new Date(Date.parse(storyTime) + shift).toISOString();
}
