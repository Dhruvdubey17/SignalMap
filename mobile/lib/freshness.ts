// Takes a spot's last_seen time and the current time, and gives back how fresh the spot is.
// Computed on the phone so the label stays right without new messages.

export type Freshness = "fresh" | "recent" | "old";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export function freshness(lastSeen: string, now: Date): Freshness {
  const age = now.getTime() - Date.parse(lastSeen);
  if (age < HOUR) return "fresh";
  if (age < DAY) return "recent";
  return "old";
}
