import { runSpeedTest } from "./speedtest";

const downloaded = new Uint8Array([1, 2, 3, 250, 0, 7]);
const digested = new Uint8Array([0xab, 0x01, 0x00, 0xff]);

// Plays the server's side of /v1/tests and records every request it gets.
// `fail` makes one path answer with that status, or throw when no status is given.
function fakeServer(fail?: { path: string; status?: number }) {
  const calls: { method: string; path: string; init?: RequestInit }[] = [];
  const fetchFn = jest.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? "GET";
    const path = url.replace("http://server", "");
    calls.push({ method, path, init });
    if (path === fail?.path) {
      if (!fail.status) throw new TypeError("Network request failed");
      return Response.json({ error: "failed" }, { status: fail.status });
    }
    switch (`${method} ${path}`) {
      case "POST /v1/tests":
        return Response.json(
          {
            token: "t1",
            download_bytes: downloaded.length,
            upload_bytes: 4,
            pings: 5,
            expires_at: "2026-12-08T14:12:11Z",
          },
          { status: 201 },
        );
      case "GET /v1/tests/t1/ping":
        return new Response(null, { status: 204 });
      case "GET /v1/tests/t1/download":
        return new Response(downloaded);
      case "POST /v1/tests/t1/proof":
        return Response.json({ download_mbps: 95.5 });
      case "POST /v1/tests/t1/upload":
        return Response.json({ upload_mbps: 40.25 });
    }
    return Response.json({ error: "not_found" }, { status: 404 });
  });
  return { calls, fetchFn: fetchFn as unknown as typeof fetch };
}

const digest = jest.fn(async (data: ArrayBuffer) => digested.buffer);
const deviceId = "6f1c1b7e-7c0e-4f55-9a43-2d1e0c9b8a71";

test("the steps run in order with five pings and give back the server's numbers", async () => {
  const server = fakeServer();
  await expect(
    runSpeedTest(server.fetchFn, "http://server", deviceId, digest),
  ).resolves.toEqual({ token: "t1", download_mbps: 95.5, upload_mbps: 40.25 });
  expect(server.calls.map((c) => `${c.method} ${c.path}`)).toEqual([
    "POST /v1/tests",
    ...Array(5).fill("GET /v1/tests/t1/ping"),
    "GET /v1/tests/t1/download",
    "POST /v1/tests/t1/proof",
    "POST /v1/tests/t1/upload",
  ]);
  expect(server.calls[0].init?.body).toBe(
    JSON.stringify({ device_id: deviceId }),
  );
});

test("the proof is the hex hash of exactly the downloaded bytes", async () => {
  const server = fakeServer();
  await runSpeedTest(server.fetchFn, "http://server", deviceId, digest);
  expect(new Uint8Array(digest.mock.calls[0][0])).toEqual(downloaded);
  const proof = server.calls.find((c) => c.path.endsWith("/proof"));
  expect(proof?.init?.body).toBe(JSON.stringify({ sha256: "ab0100ff" }));
});

test("the upload sends the asked number of zero bytes", async () => {
  const server = fakeServer();
  await runSpeedTest(server.fetchFn, "http://server", deviceId, digest);
  const upload = server.calls.find((c) => c.path.endsWith("/upload"));
  expect(upload?.init?.headers).toEqual({
    "Content-Type": "application/octet-stream",
  });
  expect(upload?.init?.body).toEqual(new Uint8Array(4));
});

test.each([
  { step: "start", path: "/v1/tests", status: 503 },
  { step: "ping", path: "/v1/tests/t1/ping", status: 404 },
  { step: "download", path: "/v1/tests/t1/download", status: 409 },
  { step: "proof", path: "/v1/tests/t1/proof", status: 422 },
  { step: "upload", path: "/v1/tests/t1/upload", status: 422 },
  { step: "download", path: "/v1/tests/t1/download", status: undefined },
])(
  "a $status answer at $path names the $step step",
  async ({ step, path, status }) => {
    const server = fakeServer({ path, status });
    const run = runSpeedTest(server.fetchFn, "http://server", deviceId, digest);
    await expect(run).rejects.toThrow(`speed test failed at ${step}:`);
  },
);
