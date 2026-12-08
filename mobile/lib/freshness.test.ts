import { freshness } from "./freshness";

const now = new Date("2026-12-08T12:00:00Z");
const ago = (ms: number) => new Date(now.getTime() - ms).toISOString();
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
  expect(freshness(ago(age), now)).toBe(label);
});
