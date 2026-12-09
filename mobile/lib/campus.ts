// Takes building outlines and spots from the server, and gives back what the map needs:
// outline rings, the building under a point, its floor list, nearby spots and rejection text.
import type { Spot } from "./api";

export type Building = {
  id: number;
  name: string | null;
  levels: number | null;
  outline: { type: "MultiPolygon"; coordinates: number[][][][] };
};

export type Point = { latitude: number; longitude: number };

// GeoJSON points are [longitude, latitude]; the first ring of each polygon is its outer edge.
export function outlineRings(outline: Building["outline"]): Point[][] {
  return outline.coordinates.map((polygon) =>
    polygon[0].map(([longitude, latitude]) => ({ latitude, longitude })),
  );
}

function insideRing(ring: Point[], p: Point): boolean {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const a = ring[i];
    const b = ring[j];
    const crosses =
      a.latitude > p.latitude !== b.latitude > p.latitude &&
      p.longitude <
        ((b.longitude - a.longitude) * (p.latitude - a.latitude)) /
          (b.latitude - a.latitude) +
          a.longitude;
    if (crosses) inside = !inside;
  }
  return inside;
}

// shortcut: the first containing outline wins, where the server picks the smallest; upgrade if
// a building drawn inside another shows the wrong floors.
export function buildingAt(buildings: Building[], p: Point): Building | null {
  return (
    buildings.find((b) =>
      outlineRings(b.outline).some((ring) => insideRing(ring, p)),
    ) ?? null
  );
}

// US numbering: 1 is the ground floor and -1 the basement. Unknown levels offer 8 floors.
export function floorsFor(levels: number | null): number[] {
  const top = levels ?? 8;
  return [...Array.from({ length: top }, (_, i) => top - i), -1];
}

const EARTH_RADIUS_M = 6_371_000;

function metersBetween(a: Point, b: Point): number {
  const rad = Math.PI / 180;
  const dLat = (b.latitude - a.latitude) * rad;
  const dLon = (b.longitude - a.longitude) * rad;
  const h =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(a.latitude * rad) *
      Math.cos(b.latitude * rad) *
      Math.sin(dLon / 2) ** 2;
  return 2 * EARTH_RADIUS_M * Math.asin(Math.sqrt(h));
}

export function spotsNear(spots: Spot[], p: Point, radiusM: number): Spot[] {
  return spots
    .filter(
      (s) => metersBetween(p, { latitude: s.lat, longitude: s.lon }) <= radiusM,
    )
    .sort((a, b) => b.download_mbps - a.download_mbps);
}

const REJECTIONS: Record<string, string> = {
  off_campus: "This spot is outside the campus map. Run the test on campus.",
  not_campus_network:
    "You're not on campus Wi-Fi. Join NUwave or eduroam and try again.",
  not_wifi: "Your phone is on cellular data. Turn on Wi-Fi and try again.",
  poor_accuracy:
    "Your location is too rough. Wait a moment for a better fix and try again.",
  bad_floor: "This building doesn't have that floor. Pick the floor you're on.",
  floor_required: "Pick the floor you're on, then run the test.",
  impossible_travel:
    "This is too far from your last test to reach so soon. Try again later.",
  rate_limited: "You've run the most tests allowed this hour. Try again later.",
  token_used: "This test was already sent. Run a new one.",
  stale: "This test is too old to send. Run a new one.",
  test_incomplete:
    "The speed test didn't finish. Stay on Wi-Fi and run it again.",
};

export function rejectionText(code: string): string {
  return REJECTIONS[code] ?? `The server refused this test (${code}).`;
}
