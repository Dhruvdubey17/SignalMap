import { getSpots, postReading, type Spot } from "./api";
import type { ReadingBody } from "./reading";

const body: ReadingBody = {
  token: "a1b2c3",
  device_id: "6f1c1b7e-7c0e-4f55-9a43-2d1e0c9b8a71",
  measured_at: "2026-12-08T14:02:11.123Z",
  lat: 42.3384,
  lon: -71.088,
  accuracy_m: 7.8,
  floor: 2,
  signal: null,
  platform: "ios",
  network: "wifi",
};

const spot: Spot = {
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

const accepted = {
  reading_id: 7,
  download_mbps: 300.5,
  upload_mbps: 180.25,
  latency_ms: 8.5,
  outlier: false,
  spot,
};

function answering(status: number, json: unknown) {
  return jest.fn(async () => new Response(JSON.stringify(json), { status }));
}

test.each([
  {
    status: 201,
    json: accepted,
    result: { kind: "accepted", reading: accepted },
  },
  {
    status: 422,
    json: { error: "rejected", reasons: ["off_campus", "bad_floor"] },
    result: { kind: "rejected", reasons: ["off_campus", "bad_floor"] },
  },
  {
    status: 429,
    json: { error: "rate_limited", retry_after_s: 120 },
    result: { kind: "rate_limited", retry_after_s: 120 },
  },
])(
  "a $status answer maps to $result.kind",
  async ({ status, json, result }) => {
    const fetchFn = answering(status, json);
    await expect(postReading(fetchFn, "http://server", body)).resolves.toEqual(
      result,
    );
    expect(fetchFn).toHaveBeenCalledWith("http://server/v1/readings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  },
);

test.each([
  { status: 400, json: { error: "bad_json" } },
  { status: 500, json: { error: "internal" } },
])("a $status answer is thrown as an error", async ({ status, json }) => {
  await expect(
    postReading(answering(status, json), "http://server", body),
  ).rejects.toThrow(`readings answered ${status}`);
});

test.each([
  { filter: {}, url: "http://server/v1/spots" },
  {
    filter: { building: 24112361, floor: -1, sort: "latency", limit: 20 },
    url: "http://server/v1/spots?building=24112361&floor=-1&sort=latency&limit=20",
  },
  {
    filter: { min_devices: 1 },
    url: "http://server/v1/spots?min_devices=1",
  },
] as const)("spots are asked for at $url", async ({ filter, url }) => {
  const fetchFn = answering(200, [spot]);
  await expect(getSpots(fetchFn, "http://server", filter)).resolves.toEqual([
    spot,
  ]);
  expect(fetchFn).toHaveBeenCalledWith(url);
});

test("a bad spots query is thrown as an error", async () => {
  await expect(
    getSpots(answering(400, { error: "bad_query" }), "http://server", {}),
  ).rejects.toThrow("spots answered 400");
});
