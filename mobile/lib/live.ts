// Takes the server's base URL and a WebSocket class, calls back with every spot
// the server pushes on /v1/live, and gives back a function that stops it.
import type { Spot } from "./api";

const FIRST_RETRY_MS = 1000;
const LONGEST_RETRY_MS = 30_000;

export function connectLive(
  WebSocketClass: typeof WebSocket,
  baseUrl: string,
  onSpot: (spot: Spot) => void,
): () => void {
  // http becomes ws and https becomes wss.
  const url = `${baseUrl.replace(/^http/, "ws")}/v1/live`;
  let retryMs = FIRST_RETRY_MS;
  let socket: WebSocket;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;

  function open() {
    socket = new WebSocketClass(url);
    socket.onopen = () => {
      retryMs = FIRST_RETRY_MS;
    };
    socket.onmessage = (event) => {
      const spot = spotIn(event.data);
      if (spot) onSpot(spot);
    };
    socket.onclose = () => {
      if (stopped) return;
      retry = setTimeout(open, retryMs);
      retryMs = Math.min(retryMs * 2, LONGEST_RETRY_MS);
    };
  }

  open();
  return () => {
    stopped = true;
    clearTimeout(retry);
    socket.close();
  };
}

// A message that isn't a spot, or isn't JSON at all, gives null and is dropped.
function spotIn(data: string): Spot | null {
  try {
    const message = JSON.parse(data);
    return message?.type === "spot" && message.spot ? message.spot : null;
  } catch {
    return null;
  }
}

// Gives back a new map, so React sees the change, with the spot at its building, floor and cell.
export function applySpot(
  spots: Map<string, Spot>,
  spot: Spot,
): Map<string, Spot> {
  const key = `${spot.building_id}/${spot.floor}/${spot.cell[0]},${spot.cell[1]}`;
  return new Map(spots).set(key, spot);
}
