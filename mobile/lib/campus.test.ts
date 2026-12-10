import {
  buildingAt,
  buildingNear,
  floorsFor,
  outlineRings,
  rejectionText,
  spotsNear,
  type Building,
} from "./campus";
import type { Spot } from "./api";

// A 0.001-degree square (about 110 m by 80 m at Boston's latitude).
const square: Building = {
  id: 1,
  name: "Snell Library",
  levels: 5,
  outline: {
    type: "MultiPolygon",
    coordinates: [
      [
        [
          [-71.089, 42.338],
          [-71.088, 42.338],
          [-71.088, 42.339],
          [-71.089, 42.339],
          [-71.089, 42.338],
        ],
      ],
    ],
  },
};

function spot(over: Partial<Spot>): Spot {
  return {
    building_id: 1,
    building: "Snell Library",
    floor: 2,
    cell: [0, 0],
    lat: 42.3385,
    lon: -71.0885,
    download_mbps: 100,
    upload_mbps: 50,
    latency_ms: 10,
    signal: null,
    readings: 3,
    devices: 2,
    last_seen: "2026-12-09T10:00:00Z",
    ...over,
  };
}

test("an outline's outer rings become map coordinates", () => {
  const rings = outlineRings(square.outline);
  expect(rings).toHaveLength(1);
  expect(rings[0][0]).toEqual({ latitude: 42.338, longitude: -71.089 });
});

test("a point inside a building's outline finds that building", () => {
  expect(
    buildingAt([square], { latitude: 42.3385, longitude: -71.0885 })?.name,
  ).toBe("Snell Library");
});

test("a point outside every outline finds no building", () => {
  expect(
    buildingAt([square], { latitude: 42.34, longitude: -71.0885 }),
  ).toBeNull();
});

// The square's east wall runs along longitude -71.088; 0.0001 degrees there is about 8.2 m.
test("a fix just outside a building lands in it when the wall is within the fix's accuracy", () => {
  const justOut = { latitude: 42.3385, longitude: -71.08785 };
  expect(buildingNear([square], justOut, 15)?.name).toBe("Snell Library");
  expect(buildingNear([square], justOut, 5)).toBeNull();
});

test("a fix never reaches a building more than 30 m away, however rough it is", () => {
  const fortyOut = { latitude: 42.3385, longitude: -71.08751 };
  expect(buildingNear([square], fortyOut, 40)).toBeNull();
});

test("a fix inside a building finds it with any accuracy", () => {
  const inside = { latitude: 42.3385, longitude: -71.0885 };
  expect(buildingNear([square], inside, 0)?.name).toBe("Snell Library");
});

test("floors run from the top floor down to the basement", () => {
  expect(floorsFor(3)).toEqual([3, 2, 1, -1]);
});

test("a building with no known level count offers floors 8 to 1 and the basement", () => {
  expect(floorsFor(null)).toEqual([8, 7, 6, 5, 4, 3, 2, 1, -1]);
});

test("nearby spots come fastest first and drop those beyond the radius", () => {
  const here = { latitude: 42.3385, longitude: -71.0885 };
  const near = spotsNear(
    [
      spot({ download_mbps: 90, cell: [1, 1] }),
      spot({ download_mbps: 300, cell: [2, 2] }),
      spot({ download_mbps: 999, cell: [3, 3], lat: 42.35 }), // about 1.3 km away
    ],
    here,
    600,
  );
  expect(near.map((s) => s.download_mbps)).toEqual([300, 90]);
});

test("every rejection reason the server sends reads as plain words", () => {
  for (const code of [
    "off_campus",
    "not_campus_network",
    "not_wifi",
    "poor_accuracy",
    "bad_floor",
    "floor_required",
    "impossible_travel",
    "rate_limited",
    "token_used",
    "stale",
    "test_incomplete",
  ]) {
    expect(rejectionText(code)).not.toContain("_");
    expect(rejectionText(code).length).toBeLessThan(90);
  }
  expect(rejectionText("not_campus_network")).toMatch(/NUwave or eduroam/);
});

test("an unknown reason still says something useful", () => {
  expect(rejectionText("something_new")).toBe(
    "The server refused this test (something_new).",
  );
});
