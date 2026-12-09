// Takes spots, floors and speed test requests, and gives back the words the screens print,
// what VoiceOver reads, each floor's best spot, the floors the map's key lists, which tags to
// draw and the test phase.
import type { Spot } from "./api";
import { floorsFor } from "./campus";

export function floorName(floor: number): string {
  if (floor === -1) return "Basement";
  if (floor < -1) return `Basement ${-floor}`;
  return `Floor ${floor}`;
}

export function floorMark(floor: number): string {
  return floor < 0 ? `B${-floor}` : String(floor);
}

export function placeName(spot: Spot): string {
  if (spot.building) return spot.building;
  return spot.building_id === null ? "Outdoors" : "Unnamed building";
}

export function spotPlace(spot: Spot): string {
  const place = placeName(spot);
  return spot.floor === null ? place : `${place}, ${floorName(spot.floor)}`;
}

export function mbpsText(mbps: number): string {
  const tenths = Math.round(mbps * 10) / 10;
  return tenths < 10 ? tenths.toFixed(1) : String(Math.round(mbps));
}

export function spotSpeech(spot: Spot): string {
  return `${spotPlace(spot)}, ${mbpsText(spot.download_mbps)} megabits per second`;
}

export function bestByFloor(
  spots: Spot[],
  buildingId: number,
): Map<number, Spot> {
  const best = new Map<number, Spot>();
  for (const s of spots) {
    if (s.building_id !== buildingId || s.floor === null) continue;
    const shown = best.get(s.floor);
    if (!shown || s.download_mbps > shown.download_mbps) best.set(s.floor, s);
  }
  return best;
}

// OpenStreetMap has no floor count for many buildings, and the map shouldn't invent floors.
export function mapKeyFloors(
  levels: number | null,
  best: Map<number, Spot>,
): number[] {
  if (levels !== null) return floorsFor(levels);
  return [...best.keys()].sort((a, b) => b - a);
}

// Every floor of a cell shares the cell's center, so their tags would sit on top of each other.
export function fastestPerCell(spots: Spot[]): Spot[] {
  const tags = new Map<string, Spot>();
  for (const s of spots) {
    const key = `${s.building_id}/${s.cell[0]},${s.cell[1]}`;
    const shown = tags.get(key);
    if (!shown || s.download_mbps > shown.download_mbps) tags.set(key, s);
  }
  return [...tags.values()];
}

export function sameSpot(a: Spot, b: Spot): boolean {
  return (
    a.building_id === b.building_id &&
    a.floor === b.floor &&
    a.cell[0] === b.cell[0] &&
    a.cell[1] === b.cell[1]
  );
}

export type Phase = "latency" | "download" | "upload" | "saving";

// shortcut: the sizes are the server's defaults, upgrade to the session's download_bytes and
// upload_bytes if the live server ever changes them.
// start is how full the progress bar is when the phase begins.
export const PHASES: Record<Phase, { text: string; start: number }> = {
  latency: { text: "Checking latency", start: 0 },
  download: { text: "Downloading 10 MB", start: 0.1 },
  upload: { text: "Uploading 5 MB", start: 0.6 },
  saving: { text: "Saving", start: 0.9 },
};

// The proof is hashed from the downloaded bytes, so it still counts as downloading.
export function phaseFor(url: string): Phase | null {
  if (/\/v1\/tests(\/[^/]+\/ping)?$/.test(url)) return "latency";
  if (/\/(download|proof)$/.test(url)) return "download";
  if (url.endsWith("/upload")) return "upload";
  return null;
}
