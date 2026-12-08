import type { Spot } from "./api";
import { applySpot, connectLive } from "./live";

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

// Stands in for the platform WebSocket: the test opens, sends and closes it by hand.
class FakeSocket {
  static opened: FakeSocket[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(public url: string) {
    FakeSocket.opened.push(this);
  }
  close() {
    this.onclose?.();
  }
}
const FakeWebSocket = FakeSocket as unknown as typeof WebSocket;
const latest = () => FakeSocket.opened[FakeSocket.opened.length - 1];

beforeEach(() => {
  FakeSocket.opened = [];
  jest.useFakeTimers();
});

afterEach(() => {
  jest.useRealTimers();
});

// Drops the latest socket and checks the next one opens exactly `seconds` later.
function expectReconnectAfter(seconds: number) {
  const before = FakeSocket.opened.length;
  latest().onclose?.();
  jest.advanceTimersByTime(seconds * 1000 - 1);
  expect(FakeSocket.opened).toHaveLength(before);
  jest.advanceTimersByTime(1);
  expect(FakeSocket.opened).toHaveLength(before + 1);
}

test("a spot message is delivered", () => {
  const onSpot = jest.fn();
  connectLive(FakeWebSocket, "http://server", onSpot);
  expect(latest().url).toBe("ws://server/v1/live");
  latest().onopen?.();
  latest().onmessage?.({ data: JSON.stringify({ type: "spot", spot }) });
  expect(onSpot).toHaveBeenCalledWith(spot);
});

test.each([
  { what: "bad JSON", data: "{not json" },
  { what: "an unknown type", data: JSON.stringify({ type: "hello", spot }) },
  { what: "a spot message with no spot", data: '{"type":"spot"}' },
  { what: "JSON null", data: "null" },
])("$what is ignored", ({ data }) => {
  const onSpot = jest.fn();
  connectLive(FakeWebSocket, "http://server", onSpot);
  latest().onopen?.();
  latest().onmessage?.({ data });
  latest().onmessage?.({ data: JSON.stringify({ type: "spot", spot }) });
  expect(onSpot).toHaveBeenCalledTimes(1);
  expect(onSpot).toHaveBeenCalledWith(spot);
});

test("a lost connection is retried after 1, 2, 4 seconds and so on up to 30", () => {
  connectLive(FakeWebSocket, "http://server", jest.fn());
  for (const seconds of [1, 2, 4, 8, 16, 30, 30]) {
    expectReconnectAfter(seconds);
  }
});

test("the wait goes back to 1 second after a good connection", () => {
  connectLive(FakeWebSocket, "http://server", jest.fn());
  expectReconnectAfter(1);
  expectReconnectAfter(2);
  latest().onopen?.();
  expectReconnectAfter(1);
});

test.each([
  { when: "while connected", drop: false },
  { when: "while waiting to reconnect", drop: true },
])("stopping $when closes the socket for good", ({ drop }) => {
  const stop = connectLive(FakeWebSocket, "http://server", jest.fn());
  const close = jest.spyOn(latest(), "close");
  if (drop) latest().onclose?.();
  stop();
  if (!drop) expect(close).toHaveBeenCalled();
  jest.advanceTimersByTime(60_000);
  expect(FakeSocket.opened).toHaveLength(1);
});

test("applySpot replaces the same spot and adds a different one", () => {
  const newer = { ...spot, download_mbps: 280.1, readings: 15 };
  const floorUp = { ...spot, floor: 3 };
  const outdoors = { ...spot, building_id: null, building: null, floor: null };

  const once = applySpot(new Map(), spot);
  const replaced = applySpot(once, newer);
  const all = applySpot(applySpot(replaced, floorUp), outdoors);

  expect([...replaced.values()]).toEqual([newer]);
  expect([...all.values()]).toEqual([newer, floorUp, outdoors]);
  expect([...once.values()]).toEqual([spot]);
});
