// Takes the server's base URL, a fetch function, the device id and a SHA-256 digest,
// runs one speed test against /v1/tests, and gives back the token and the server's numbers.
// The server times every step itself, so the phone reports no speeds of its own.

export type SpeedTestResult = {
  token: string;
  download_mbps: number;
  upload_mbps: number;
};

const PINGS = 5;

export async function runSpeedTest(
  fetchFn: typeof fetch,
  baseUrl: string,
  deviceId: string,
  digest: (data: ArrayBuffer) => Promise<ArrayBuffer>,
): Promise<SpeedTestResult> {
  const started = await fetchFn(`${baseUrl}/v1/tests`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ device_id: deviceId }),
  });
  const { token, upload_bytes } = await started.json();
  const test = `${baseUrl}/v1/tests/${token}`;

  // One at a time, since the server takes the smallest gap between arrivals as the latency.
  for (let i = 0; i < PINGS; i++) {
    await fetchFn(`${test}/ping`);
  }

  const bytes = await (await fetchFn(`${test}/download`)).arrayBuffer();
  const proof = await fetchFn(`${test}/proof`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ sha256: toHex(await digest(bytes)) }),
  });
  const { download_mbps } = await proof.json();

  const upload = await fetchFn(`${test}/upload`, {
    method: "POST",
    headers: { "Content-Type": "application/octet-stream" },
    body: new Uint8Array(upload_bytes),
  });
  const { upload_mbps } = await upload.json();

  return { token, download_mbps, upload_mbps };
}

function toHex(hash: ArrayBuffer): string {
  return Array.from(new Uint8Array(hash), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
}
