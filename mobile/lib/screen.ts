// Takes spots and floors, and gives back the words the screens print, what VoiceOver reads,
// each floor's best speed and which tags to draw.
import type { Spot } from "./api";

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
): Map<number, number> {
  const best = new Map<number, number>();
  for (const s of spots) {
    if (s.building_id !== buildingId || s.floor === null) continue;
    best.set(s.floor, Math.max(best.get(s.floor) ?? 0, s.download_mbps));
  }
  return best;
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
