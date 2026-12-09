// Gives back the server's base URL: EXPO_PUBLIC_SIGNALMAP_URL when set, otherwise the live server.
export const API_URL =
  process.env.EXPO_PUBLIC_SIGNALMAP_URL ??
  "https://signalmap-production-eb9710e8.up.railway.app";
