// Takes the server's base URL and a WebSocket class, and calls back with every spot
// the server pushes on /v1/live.
import type { Spot } from "./api";

export function connectLive(
  WebSocketClass: typeof WebSocket,
  baseUrl: string,
  onSpot: (spot: Spot) => void,
): void {
  // http becomes ws and https becomes wss.
  const socket = new WebSocketClass(
    `${baseUrl.replace(/^http/, "ws")}/v1/live`,
  );
  socket.onmessage = (event) => {
    const spot = spotIn(event.data);
    if (spot) onSpot(spot);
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
