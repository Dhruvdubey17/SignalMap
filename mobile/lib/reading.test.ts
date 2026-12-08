import { buildReading, type ReadingInput } from "./reading";

const input: ReadingInput = {
  token: "a1b2c3",
  deviceId: "6f1c1b7e-7c0e-4f55-9a43-2d1e0c9b8a71",
  location: {
    latitude: 42.338421337,
    longitude: -71.088032191,
    accuracy: 7.83,
  },
  network: { type: "wifi", details: { strength: 71 } },
  floor: 2,
  platform: "android",
  now: new Date("2026-12-08T14:02:11.123Z"),
};

test("a reading on Wi-Fi becomes the request body with nothing rounded", () => {
  expect(buildReading(input)).toEqual({
    ok: true,
    body: {
      token: "a1b2c3",
      device_id: "6f1c1b7e-7c0e-4f55-9a43-2d1e0c9b8a71",
      measured_at: "2026-12-08T14:02:11.123Z",
      lat: 42.338421337,
      lon: -71.088032191,
      accuracy_m: 7.83,
      floor: 2,
      signal: 71,
      platform: "android",
      network: "wifi",
    },
  });
});

test.each(["cellular", "none", "unknown", "ethernet"])(
  "a reading on %s is refused as not_wifi",
  (type) => {
    expect(
      buildReading({ ...input, network: { type, details: null } }),
    ).toEqual({ ok: false, reason: "not_wifi" });
  },
);

test.each([
  { missing: "no location", location: null },
  {
    missing: "a location without accuracy",
    location: { latitude: 42.3384, longitude: -71.088, accuracy: null },
  },
])("a reading with $missing is refused as no_location", ({ location }) => {
  expect(buildReading({ ...input, location })).toEqual({
    ok: false,
    reason: "no_location",
  });
});

test.each([
  { platform: "android", details: { strength: 71 }, signal: 71 },
  { platform: "android", details: {}, signal: null },
  { platform: "android", details: null, signal: null },
  { platform: "ios", details: { strength: 71 }, signal: null },
] as const)(
  "on $platform with details $details the signal sent is $signal",
  ({ platform, details, signal }) => {
    const result = buildReading({
      ...input,
      platform,
      network: { type: "wifi", details },
    });
    expect(result.ok && result.body.signal).toBe(signal);
  },
);
