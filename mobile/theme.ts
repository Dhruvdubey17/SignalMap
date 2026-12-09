// Gives back the colors, text styles and shapes for the phone's light or dark setting, and the fill
// density a room tag gets for its download speed.
import { StyleSheet, useColorScheme } from "react-native";

export type Tier = "pale" | "mid" | "solid";

const light = {
  paper: "#FAFAF8",
  ink: "#16181D",
  inkSoft: "#5A5F69",
  rule: "#D5D7DB",
  accent: "#2E43E8",
  onAccent: "#FFFFFF",
  poche: "#3A3D44",
  emptyStroke: "#8A8F99",
  emptyFill: "rgba(58, 61, 68, 0.06)",
  tag: {
    pale: { fill: "#E3E6FC", text: "#16181D" },
    mid: { fill: "#A9B2F5", text: "#16181D" },
    solid: { fill: "#2E43E8", text: "#FFFFFF" },
  },
};

const dark: typeof light = {
  paper: "#15171B",
  ink: "#ECEDEF",
  inkSoft: "#A3A8B1",
  rule: "#34373E",
  accent: "#6E80FF",
  onAccent: "#0B0D14",
  poche: "#C9CCD2",
  emptyStroke: "#8A8F99",
  emptyFill: "rgba(201, 204, 210, 0.06)",
  tag: {
    pale: { fill: "#23284A", text: "#ECEDEF" },
    mid: { fill: "#3F4CA8", text: "#ECEDEF" },
    solid: { fill: "#6E80FF", text: "#0B0D14" },
  },
};

export const themes = { light, dark };
export type Theme = typeof light;

export function useTheme(): Theme {
  return useColorScheme() === "dark" ? dark : light;
}

// iOS text styles at the default size; Text scales them with Dynamic Type.
export const type = StyleSheet.create({
  title: { fontSize: 22, fontWeight: "700" },
  headline: { fontSize: 17, fontWeight: "600" },
  body: { fontSize: 17 },
  subhead: { fontSize: 15 },
  footnote: { fontSize: 13 },
  caption: { fontSize: 11 },
  figure: { fontWeight: "700", fontVariant: ["tabular-nums"] },
});

export const shape = StyleSheet.create({
  capsule: {
    minHeight: 44,
    paddingHorizontal: 18,
    borderRadius: 22,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: 6,
  },
  hairline: { borderWidth: StyleSheet.hairlineWidth },
});

export function speedTier(mbps: number): Tier {
  if (mbps < 25) return "pale";
  if (mbps < 100) return "mid";
  return "solid";
}
