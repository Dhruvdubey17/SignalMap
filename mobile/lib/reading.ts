// Takes a finished speed test's token, the phone's location, network state and floor,
// and gives back the POST /v1/readings body, or why the phone shouldn't send one.

export type Platform = "ios" | "android";

export type ReadingInput = {
  token: string;
  deviceId: string;
  // The shape of expo-location's coords, which can lack an accuracy.
  location: {
    latitude: number;
    longitude: number;
    accuracy: number | null;
  } | null;
  network: { type: string; details: { strength?: number } | null };
  floor: number | null;
  platform: Platform;
  now: Date;
};

export type ReadingBody = {
  token: string;
  device_id: string;
  measured_at: string;
  lat: number;
  lon: number;
  accuracy_m: number;
  floor: number | null;
  signal: number | null;
  platform: Platform;
  network: "wifi";
};

export type BuildResult =
  | { ok: true; body: ReadingBody }
  | { ok: false; reason: "not_wifi" | "no_location" };

export function buildReading(input: ReadingInput): BuildResult {
  const { location, network } = input;
  if (network.type !== "wifi") return { ok: false, reason: "not_wifi" };
  if (location === null || location.accuracy === null) {
    return { ok: false, reason: "no_location" };
  }
  return {
    ok: true,
    body: {
      token: input.token,
      device_id: input.deviceId,
      measured_at: input.now.toISOString(),
      lat: location.latitude,
      lon: location.longitude,
      accuracy_m: location.accuracy,
      floor: input.floor,
      // iOS gives apps no signal value, and the server refuses one from iOS as forged.
      signal:
        input.platform === "android"
          ? (network.details?.strength ?? null)
          : null,
      platform: input.platform,
      network: "wifi",
    },
  };
}
