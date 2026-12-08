import { agoText, freshness } from "./freshness";

const now = new Date("2026-12-08T12:00:00Z");
const seenAgo = (ms: number) => new Date(now.getTime() - ms).toISOString();
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

test.each([
  { seen: "just now", age: 0, label: "fresh" },
  { seen: "just under an hour ago", age: HOUR - 1, label: "fresh" },
  { seen: "exactly an hour ago", age: HOUR, label: "recent" },
  { seen: "just under a day ago", age: DAY - 1, label: "recent" },
  { seen: "exactly a day ago", age: DAY, label: "old" },
  { seen: "just under fourteen days ago", age: 14 * DAY - 1, label: "old" },
])("a spot last seen $seen is $label", ({ age, label }) => {
  expect(freshness(seenAgo(age), now)).toBe(label);
});

test.each([
  { age: 0, text: "just now" },
  { age: MINUTE - 1, text: "just now" },
  { age: MINUTE, text: "1 min ago" },
  { age: 12 * MINUTE + 59_000, text: "12 min ago" },
  { age: HOUR - 1, text: "59 min ago" },
  { age: HOUR, text: "1 h ago" },
  { age: DAY - 1, text: "23 h ago" },
  { age: DAY, text: "1 d ago" },
  { age: 13 * DAY + 23 * HOUR, text: "13 d ago" },
])("$age ms old reads $text", ({ age, text }) => {
  expect(agoText(seenAgo(age), now)).toBe(text);
});
