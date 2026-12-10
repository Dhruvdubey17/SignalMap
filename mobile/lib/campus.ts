// Takes building outlines and spots from the server, and gives back what the map needs:
// outline rings, the building under or next to a point, its floor list, nearby spots and rejection text.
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

// Indoor GPS drifts past walls, so a fix within its accuracy of a wall (at most 30 m) counts as
// inside the nearest building. The server applies the same rule once the phone sends a floor.
export function buildingNear(
  buildings: Building[],
  p: Point,
  accuracyM: number,
): Building | null {
  const inside = buildingAt(buildings, p);
  if (inside) return inside;
  let nearest: Building | null = null;
  let best = Math.min(accuracyM, 30);
  for (const b of buildings) {
    for (const ring of outlineRings(b.outline)) {
      const meters = metersToRing(ring, p);
      if (meters <= best) [nearest, best] = [b, meters];
    }
  }
  return nearest;
}

// A flat projection around p is close enough over the few dozen meters that matter here.
function metersToRing(ring: Point[], p: Point): number {
  const rad = Math.PI / 180;
  const xy = (q: Point) => [
    (q.longitude - p.longitude) *
      rad *
      EARTH_RADIUS_M *
      Math.cos(p.latitude * rad),
    (q.latitude - p.latitude) * rad * EARTH_RADIUS_M,
  ];
  let closest = Infinity;
  for (let i = 1; i < ring.length; i++) {
    const [ax, ay] = xy(ring[i - 1]);
    const [bx, by] = xy(ring[i]);
    const [dx, dy] = [bx - ax, by - ay];
    const t = Math.max(
      0,
      Math.min(1, -(ax * dx + ay * dy) / (dx * dx + dy * dy || 1)),
    );
    closest = Math.min(closest, Math.hypot(ax + t * dx, ay + t * dy));
  }
  return closest;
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
