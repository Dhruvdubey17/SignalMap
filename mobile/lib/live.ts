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
    onSpot(JSON.parse(event.data).spot);
  };
}
