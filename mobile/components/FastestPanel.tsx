// Takes the spots near the phone (or the campus center), and gives back the fixed bottom panel:
// "Fastest near you" with a row per spot and the Test here button.
import { SymbolView } from "expo-symbols";
import { FlatList, StyleSheet, Text, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import type { Spot } from "../lib/api";
import { agoText } from "../lib/freshness";
import { mbpsText, spotPlace, spotSpeech } from "../lib/screen";
import { shape, type, useTheme } from "../theme";
import { PressableScale } from "./PressableScale";

type Props = {
  near: Spot[];
  anyOnCampus: boolean;
  state: "loading" | "failed" | "loaded";
  fromCampusCenter: boolean;
  now: Date;
  height: number;
  onTest: () => void;
  onOpenSpot: (spot: Spot) => void;
  onRetry: () => void;
};

export function FastestPanel(props: Props) {
  const t = useTheme();
  const soft = [type.footnote, { color: t.inkSoft }];

  function empty() {
    if (props.state === "loading") return "Loading spots…";
    if (props.state === "failed") return "SignalMap's server didn't answer.";
    if (!props.anyOnCampus) {
      return "The map is new, so nothing has been measured yet. The first test on campus Wi-Fi puts a spot here for everyone.";
    }
    return "No tested spots within 600 m yet. A test here adds the first one.";
  }

  return (
    <SafeAreaView
      edges={["bottom"]}
      style={[
        styles.panel,
        { height: props.height, backgroundColor: t.paper, borderColor: t.ink },
      ]}
    >
      <View style={styles.header}>
        <View style={styles.titles}>
          <Text
            style={[type.title, { color: t.ink }]}
            accessibilityRole="header"
          >
            Fastest near you
          </Text>
          {props.fromCampusCenter && (
            <Text style={soft}>Within 600 m of the campus center</Text>
          )}
        </View>
        <PressableScale
          onPress={props.onTest}
          accessibilityRole="button"
          style={[shape.capsule, { backgroundColor: t.accent }]}
        >
          <SymbolView name="wifi" size={17} tintColor={t.onAccent} />
          <Text style={[type.headline, { color: t.onAccent }]}>Test here</Text>
        </PressableScale>
      </View>
      <FlatList
        data={props.near}
        keyExtractor={(s) =>
          `${s.building_id}/${s.floor}/${s.cell[0]},${s.cell[1]}`
        }
        ItemSeparatorComponent={() => (
          <View style={[styles.rule, { backgroundColor: t.rule }]} />
        )}
        ListEmptyComponent={
          <View style={styles.empty}>
            <Text style={[type.body, { color: t.ink }]}>{empty()}</Text>
            {props.state === "failed" && (
              <PressableScale
                onPress={props.onRetry}
                accessibilityRole="button"
                style={[shape.capsule, shape.hairline, { borderColor: t.ink }]}
              >
                <Text style={[type.headline, { color: t.ink }]}>Try again</Text>
              </PressableScale>
            )}
          </View>
        }
        renderItem={({ item: s }) => {
          const ago = agoText(s.last_seen, props.now);
          const devices = `${s.devices} device${s.devices === 1 ? "" : "s"}`;
          const latency = `${Math.round(s.latency_ms)} ms`;
          return (
            <PressableScale
              onPress={() => props.onOpenSpot(s)}
              accessibilityRole="button"
              accessibilityLabel={`${spotSpeech(s)}, ${Math.round(s.latency_ms)} milliseconds, ${devices}, ${ago}`}
              style={styles.row}
            >
              <View style={styles.line}>
                <Text style={[type.headline, styles.place, { color: t.ink }]}>
                  {spotPlace(s)}
                </Text>
                <Text style={[type.headline, type.figure, { color: t.ink }]}>
                  {mbpsText(s.download_mbps)}
                  <Text style={soft}> Mbps</Text>
                </Text>
              </View>
              <View style={styles.line}>
                <Text style={[soft, type.figure, styles.meta]}>
                  {latency} · {devices}
                </Text>
                <Text style={[soft, type.figure]}>{ago}</Text>
              </View>
            </PressableScale>
          );
        }}
      />
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  panel: {
    position: "absolute",
    left: 0,
    right: 0,
    bottom: 0,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  header: {
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
    paddingHorizontal: 16,
    paddingTop: 16,
    paddingBottom: 8,
  },
  titles: { flex: 1 },
  rule: { height: StyleSheet.hairlineWidth, marginLeft: 16 },
  row: { minHeight: 44, paddingHorizontal: 16, paddingVertical: 10, gap: 2 },
  line: { flexDirection: "row", alignItems: "baseline", gap: 12 },
  place: { flex: 1 },
  meta: { flex: 1 },
  empty: {
    paddingHorizontal: 16,
    paddingTop: 8,
    gap: 12,
    alignItems: "flex-start",
  },
});
