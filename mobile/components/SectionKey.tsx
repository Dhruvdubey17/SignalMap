// Takes a building and the spots, and gives back its section key: floors top to bottom, each with
// its best download or a hatch when untested. Given onSelect, it is the test sheet's floor picker;
// on the map, a tested floor opens its fastest spot.
import * as Haptics from "expo-haptics";
import { ScrollView, StyleSheet, Text, View } from "react-native";
import Svg, { Defs, Line, Pattern, Rect } from "react-native-svg";

import type { Spot } from "../lib/api";
import { floorsFor, type Building } from "../lib/campus";
import {
  bestByFloor,
  floorMark,
  floorName,
  mapKeyFloors,
  mbpsText,
} from "../lib/screen";
import { shape, type, useTheme } from "../theme";
import { PressableScale } from "./PressableScale";

type Props = {
  building: Building;
  spots: Spot[];
  selected?: number | null;
  onSelect?: (floor: number) => void;
  onOpenSpot?: (spot: Spot) => void;
};

export function SectionKey(props: Props) {
  const { building, spots, selected, onSelect, onOpenSpot } = props;
  const t = useTheme();
  const best = bestByFloor(spots, building.id);
  // The picker needs every floor a student might stand on; the map shows only what it knows.
  const floors = onSelect
    ? floorsFor(building.levels)
    : mapKeyFloors(building.levels, best);

  function pick(floor: number) {
    if (floor !== selected) Haptics.selectionAsync();
    onSelect?.(floor);
  }

  return (
    <ScrollView
      style={[shape.hairline, { borderColor: t.ink, backgroundColor: t.paper }]}
      contentContainerStyle={styles.column}
    >
      {floors.length === 0 && (
        <Text style={[type.footnote, styles.unknown, { color: t.inkSoft }]}>
          Floor count unknown
        </Text>
      )}
      {floors.map((floor) => {
        const spot = best.get(floor);
        const mbps = spot?.download_mbps;
        const isSelected = floor === selected;
        const ink = isSelected ? t.paper : t.ink;
        const label = `${floorName(floor)}, ${
          mbps === undefined
            ? "not tested yet"
            : `${mbpsText(mbps)} megabits per second`
        }`;
        const row = (
          <View
            style={[
              styles.row,
              { borderColor: t.rule },
              isSelected && { backgroundColor: t.ink },
            ]}
          >
            <Text
              style={[type.subhead, type.figure, styles.mark, { color: ink }]}
            >
              {floorMark(floor)}
            </Text>
            {mbps === undefined ? (
              <Hatch color={isSelected ? t.paper : t.inkSoft} />
            ) : (
              <Text style={[type.subhead, type.figure, { color: ink }]}>
                {mbpsText(mbps)}
              </Text>
            )}
          </View>
        );
        if (!onSelect && spot && onOpenSpot) {
          return (
            <PressableScale
              key={floor}
              onPress={() => onOpenSpot(spot)}
              accessibilityRole="button"
              accessibilityLabel={label}
              accessibilityHint="Opens this floor's speeds"
            >
              {row}
            </PressableScale>
          );
        }
        if (!onSelect) {
          return (
            <View key={floor} accessible accessibilityLabel={label}>
              {row}
            </View>
          );
        }
        return (
          <PressableScale
            key={floor}
            onPress={() => pick(floor)}
            accessibilityRole="button"
            accessibilityLabel={label}
            accessibilityState={{ selected: isSelected }}
          >
            {row}
          </PressableScale>
        );
      })}
    </ScrollView>
  );
}

// The plan convention for "not in this scope": diagonal hatching where a number would be.
function Hatch({ color }: { color: string }) {
  return (
    <Svg width={40} height={14}>
      <Defs>
        <Pattern
          id="hatch"
          patternUnits="userSpaceOnUse"
          width={5}
          height={5}
          patternTransform="rotate(45)"
        >
          <Line x1={0} y1={0} x2={0} y2={5} stroke={color} strokeWidth={1} />
        </Pattern>
      </Defs>
      <Rect width={40} height={14} fill="url(#hatch)" />
    </Svg>
  );
}

const styles = StyleSheet.create({
  column: { paddingVertical: 2 },
  row: {
    minHeight: 44,
    paddingHorizontal: 12,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    gap: 12,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  mark: { minWidth: 24 },
  unknown: { minHeight: 44, paddingHorizontal: 12, paddingVertical: 12 },
});
