// Takes one spot, and gives back its sheet: where it is, the median download, the other medians,
// how many readings and devices they come from, how fresh they are, and the Test here button.
import { SymbolView } from "expo-symbols";
import { Modal, ScrollView, StyleSheet, Text, View } from "react-native";

import type { Spot } from "../lib/api";
import { agoText, freshness } from "../lib/freshness";
import { floorName, mbpsText, placeName } from "../lib/screen";
import { shape, type, useTheme } from "../theme";
import { PressableScale } from "./PressableScale";

const FRESHNESS = { fresh: "Fresh", recent: "Recent", old: "Old" };

type Props = {
  spot: Spot | null;
  visible: boolean;
  now: Date;
  onClose: () => void;
  onTest: () => void;
  onDismiss: () => void;
};

export function SpotSheet({
  spot,
  visible,
  now,
  onClose,
  onTest,
  onDismiss,
}: Props) {
  const t = useTheme();
  const rows: [string, string][] = spot
    ? [
        ["Upload", `${mbpsText(spot.upload_mbps)} Mbps`],
        ["Latency", `${Math.round(spot.latency_ms)} ms`],
        ...(spot.signal === null
          ? []
          : [["Signal", `${Math.round(spot.signal)}%`] as [string, string]]),
        ["Readings", String(spot.readings)],
        ["Devices", String(spot.devices)],
        [
          "Freshness",
          `${FRESHNESS[freshness(spot.last_seen, now)]}, ${agoText(spot.last_seen, now)}`,
        ],
      ]
    : [];

  return (
    <Modal
      visible={visible}
      presentationStyle="pageSheet"
      animationType="slide"
      onRequestClose={onClose}
      onDismiss={onDismiss}
    >
      <ScrollView
        style={{ backgroundColor: t.paper }}
        contentContainerStyle={styles.sheet}
      >
        <View style={styles.header}>
          <View style={styles.titles}>
            <Text
              style={[type.title, { color: t.ink }]}
              accessibilityRole="header"
            >
              {spot ? placeName(spot) : ""}
            </Text>
            {spot?.floor != null && (
              <Text style={[type.subhead, { color: t.inkSoft }]}>
                {floorName(spot.floor)}
              </Text>
            )}
          </View>
          <PressableScale
            onPress={onClose}
            accessibilityRole="button"
            accessibilityLabel="Close"
            style={styles.close}
          >
            <SymbolView
              name="xmark"
              size={17}
              weight="semibold"
              tintColor={t.ink}
            />
          </PressableScale>
        </View>

        {spot && (
          <View
            accessible
            accessibilityLabel={`${mbpsText(spot.download_mbps)} megabits per second down`}
          >
            <Text
              style={[type.figure, styles.big, { color: t.ink }]}
              maxFontSizeMultiplier={1.5}
            >
              {mbpsText(spot.download_mbps)}
            </Text>
            <Text style={[type.subhead, { color: t.inkSoft }]}>
              Mbps down, median
            </Text>
          </View>
        )}

        <View style={[styles.table, { borderColor: t.rule }]}>
          {rows.map(([label, value]) => (
            <View key={label} style={[styles.row, { borderColor: t.rule }]}>
              <Text style={[type.body, { color: t.inkSoft }]}>{label}</Text>
              <Text style={[type.body, type.figure, { color: t.ink }]}>
                {value}
              </Text>
            </View>
          ))}
        </View>

        <PressableScale
          onPress={onTest}
          accessibilityRole="button"
          style={[shape.capsule, { backgroundColor: t.accent }]}
        >
          <SymbolView name="wifi" size={17} tintColor={t.onAccent} />
          <Text style={[type.headline, { color: t.onAccent }]}>Test here</Text>
        </PressableScale>
      </ScrollView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  sheet: { padding: 20, gap: 24 },
  header: { flexDirection: "row", alignItems: "flex-start", gap: 12 },
  titles: { flex: 1, gap: 2 },
  close: {
    width: 44,
    height: 44,
    alignItems: "center",
    justifyContent: "center",
  },
  big: { fontSize: 64 },
  table: { borderTopWidth: StyleSheet.hairlineWidth },
  row: {
    minHeight: 44,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
});
