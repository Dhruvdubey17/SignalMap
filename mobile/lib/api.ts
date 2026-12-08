// Takes the server's base URL and a fetch function, and gives back typed answers
// from GET /v1/spots and POST /v1/readings.
import type { ReadingBody } from "./reading";

export type Spot = {
  building_id: number | null;
  building: string | null;
  floor: number | null;
  cell: [number, number];
  lat: number;
  lon: number;
  download_mbps: number;
  upload_mbps: number;
  latency_ms: number;
  signal: number | null;
  readings: number;
  devices: number;
  last_seen: string;
};

export type SpotFilter = {
  building?: number;
  floor?: number;
  min_devices?: number;
  sort?: "download" | "latency" | "recent";
  limit?: number;
};

export async function getSpots(
  fetchFn: typeof fetch,
  baseUrl: string,
  filter: SpotFilter,
): Promise<Spot[]> {
  const given = Object.entries(filter).filter(([, v]) => v !== undefined);
  const query = new URLSearchParams(given.map(([k, v]) => [k, String(v)]));
  const url = given.length
    ? `${baseUrl}/v1/spots?${query}`
    : `${baseUrl}/v1/spots`;
  const res = await fetchFn(url);
  if (res.status !== 200) throw new Error(`spots answered ${res.status}`);
  return res.json();
}

export type AcceptedReading = {
  reading_id: number;
  download_mbps: number;
  upload_mbps: number;
  latency_ms: number;
  outlier: boolean;
  // Null when every reading at the spot is an outlier.
  spot: Spot | null;
};

export type PostReadingResult =
  | { kind: "accepted"; reading: AcceptedReading }
  | { kind: "rejected"; reasons: string[] }
  | { kind: "rate_limited"; retry_after_s: number };

export async function postReading(
  fetchFn: typeof fetch,
  baseUrl: string,
  body: ReadingBody,
): Promise<PostReadingResult> {
  const res = await fetchFn(`${baseUrl}/v1/readings`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (![201, 422, 429].includes(res.status)) {
    throw new Error(`readings answered ${res.status}`);
  }
  const json = await res.json();
  if (res.status === 201) return { kind: "accepted", reading: json };
  if (res.status === 422) return { kind: "rejected", reasons: json.reasons };
  return { kind: "rate_limited", retry_after_s: json.retry_after_s };
}
