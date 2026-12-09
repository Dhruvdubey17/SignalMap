import type { Spot } from "./api";
import {
  bestByFloor,
  floorMark,
  fastestPerCell,
  floorName,
  mapKeyFloors,
  mbpsText,
  phaseFor,
  placeName,
  sameSpot,
  spotPlace,
  spotSpeech,
} from "./screen";

const snell: Spot = {
  building_id: 24112361,
  building: "Snell Library",
  floor: 2,
  cell: [13042, 188650],
  lat: 42.33842,
  lon: -71.08803,
  download_mbps: 312.4,
  upload_mbps: 188,
  latency_ms: 9.1,
  signal: null,
  readings: 14,
  devices: 6,
  last_seen: "2026-12-08T14:02:11Z",
};

test("floors read as US floors, with basements below the ground floor", () => {
  expect(floorName(1)).toBe("Floor 1");
  expect(floorName(12)).toBe("Floor 12");
  expect(floorName(-1)).toBe("Basement");
  expect(floorName(-2)).toBe("Basement 2");
});

test("the section key marks basements B1 and B2", () => {
  expect(floorMark(3)).toBe("3");
  expect(floorMark(-1)).toBe("B1");
  expect(floorMark(-2)).toBe("B2");
});

test("a spot outside every building is outdoors, and an unnamed building says so", () => {
  expect(placeName(snell)).toBe("Snell Library");
  expect(placeName({ ...snell, building: null })).toBe("Unnamed building");
  expect(
    placeName({ ...snell, building_id: null, building: null, floor: null }),
  ).toBe("Outdoors");
});

test("a spot's place names the floor only when it has one", () => {
  expect(spotPlace(snell)).toBe("Snell Library, Floor 2");
  expect(
    spotPlace({ ...snell, building_id: null, building: null, floor: null }),
  ).toBe("Outdoors");
});

test("speeds under 10 Mbps keep one decimal, faster ones are whole", () => {
  expect(mbpsText(4.56)).toBe("4.6");
  expect(mbpsText(9.94)).toBe("9.9");
  expect(mbpsText(9.96)).toBe("10");
  expect(mbpsText(10)).toBe("10");
  expect(mbpsText(312.4)).toBe("312");
});

test("VoiceOver hears the place, floor and download speed", () => {
  expect(spotSpeech(snell)).toBe(
    "Snell Library, Floor 2, 312 megabits per second",
  );
});

test("each floor of a building keeps its fastest spot", () => {
  const faster = {
    ...snell,
    cell: [13043, 188650] as [number, number],
    download_mbps: 400,
  };
  const upstairs = { ...snell, floor: 3, download_mbps: 50 };
  const spots = [
    snell,
    faster,
    upstairs,
    { ...snell, building_id: 1, floor: 4, download_mbps: 900 },
  ];
  expect(bestByFloor(spots, 24112361)).toEqual(
    new Map([
      [2, faster],
      [3, upstairs],
    ]),
  );
});

test("the map's key lists every floor when the building's floor count is known", () => {
  expect(mapKeyFloors(3, new Map())).toEqual([3, 2, 1, -1]);
});

test("the map's key lists only tested floors, top first, when the floor count is unknown", () => {
  const best = new Map([
    [-1, snell],
    [4, snell],
    [2, snell],
  ]);
  expect(mapKeyFloors(null, best)).toEqual([4, 2, -1]);
  expect(mapKeyFloors(null, new Map())).toEqual([]);
});

test("floors stacked in one cell draw one tag, the fastest", () => {
  const upstairs = { ...snell, floor: 3, download_mbps: 500 };
  const outdoors = { ...snell, building_id: null, building: null, floor: null };
  const nextCell = { ...snell, cell: [13043, 188650] as [number, number] };
  expect(fastestPerCell([snell, upstairs, outdoors, nextCell])).toEqual([
    upstairs,
    outdoors,
    nextCell,
  ]);
});

test("a spot is the same spot after a live update when its building, floor and cell match", () => {
  expect(sameSpot(snell, { ...snell, download_mbps: 1 })).toBe(true);
  expect(sameSpot(snell, { ...snell, floor: 3 })).toBe(false);
  expect(sameSpot(snell, { ...snell, cell: [13042, 188651] })).toBe(false);
  expect(sameSpot(snell, { ...snell, building_id: null })).toBe(false);
});

test("each speed test request names the phase the test sheet shows", () => {
  const test = "https://example.test/v1/tests/abc123";
  expect(phaseFor("https://example.test/v1/tests")).toBe("latency");
  expect(phaseFor(`${test}/ping`)).toBe("latency");
  expect(phaseFor(`${test}/download`)).toBe("download");
  expect(phaseFor(`${test}/proof`)).toBe("download");
  expect(phaseFor(`${test}/upload`)).toBe("upload");
  expect(phaseFor("https://example.test/v1/readings")).toBeNull();
});
