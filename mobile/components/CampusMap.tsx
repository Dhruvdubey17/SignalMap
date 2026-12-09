// Takes the buildings and spots, and gives back the campus plan: tested buildings in solid poché,
// untested ones dashed, and a room tag with its Mbps on every tested cell.
import { StyleSheet, Text, View } from "react-native";
import MapView, { Marker, Polygon } from "react-native-maps";
import Animated, {
  Easing,
  FadeIn,
  Keyframe,
  ReduceMotion,
  useReducedMotion,
} from "react-native-reanimated";

import type { Spot } from "../lib/api";
import { buildingAt, outlineRings, type Building } from "../lib/campus";
import { fastestPerCell, mbpsText, sameSpot, spotSpeech } from "../lib/screen";
import { speedTier, type, useTheme } from "../theme";

// The campus outline's bounding box from OpenStreetMap, with a little margin.
export const CAMPUS_CENTER = { latitude: 42.33896, longitude: -71.088675 };
const CAMPUS_REGION = {
  ...CAMPUS_CENTER,
  latitudeDelta: 0.0095,
  longitudeDelta: 0.011,
};

const EASE_OUT = Easing.bezier(0.23, 1, 0.32, 1);
const DRAW_IN = new Keyframe({
  0: { opacity: 0, transform: [{ scale: 0.9 }] },
  100: { opacity: 1, transform: [{ scale: 1 }], easing: EASE_OUT },
}).duration(200);
// Under Reduce Motion the tag still fades in, so a new number never just pops.
const FADE_IN = FadeIn.duration(200)
  .easing(EASE_OUT)
  .reduceMotion(ReduceMotion.Never);

type Props = {
  buildings: Building[];
  spots: Spot[];
  selectedBuilding: number | null;
  selectedSpot: Spot | null;
  located: boolean;
  bottomInset: number;
  onSelectBuilding: (id: number | null) => void;
  onOpenSpot: (spot: Spot) => void;
};

export function CampusMap(props: Props) {
  const { buildings, spots, selectedBuilding, selectedSpot } = props;
  const t = useTheme();
  const reduced = useReducedMotion();
  const tested = new Set(spots.map((s) => s.building_id));
  const tags = fastestPerCell(spots);
  // A slower floor opened from the list still gets its tag, drawn on top.
  if (selectedSpot && !tags.some((s) => sameSpot(s, selectedSpot)))
    tags.push(selectedSpot);

  return (
    <View style={StyleSheet.absoluteFill}>
      <MapView
        style={StyleSheet.absoluteFill}
        mapType="mutedStandard"
        initialRegion={CAMPUS_REGION}
        showsUserLocation={props.located}
        showsPointsOfInterests={false}
        pitchEnabled={false}
        mapPadding={{ top: 0, right: 0, bottom: props.bottomInset, left: 0 }}
        onPress={(e) =>
          props.onSelectBuilding(
            buildingAt(buildings, e.nativeEvent.coordinate)?.id ?? null,
          )
        }
      >
        {buildings.flatMap((b) => {
          const hasSpots = tested.has(b.id);
          const isSelected = b.id === selectedBuilding;
          return outlineRings(b.outline).map((ring, i) => (
            <Polygon
              key={`${b.id}/${i}`}
              coordinates={ring}
              fillColor={hasSpots ? t.poche : t.emptyFill}
              strokeColor={hasSpots || isSelected ? t.ink : t.emptyStroke}
              strokeWidth={isSelected ? 2 : StyleSheet.hairlineWidth}
              lineDashPattern={hasSpots ? undefined : [4, 3]}
            />
          ));
        })}
        {tags.map((s) => {
          const isSelected = selectedSpot !== null && sameSpot(s, selectedSpot);
          const colors = isSelected
            ? t.tag.solid
            : t.tag[speedTier(s.download_mbps)];
          return (
            <Marker
              key={`${s.building_id}/${s.cell[0]},${s.cell[1]}`}
              coordinate={{ latitude: s.lat, longitude: s.lon }}
              anchor={{ x: 0.5, y: 0.5 }}
              zIndex={isSelected ? 1 : 0}
              onPress={() => props.onOpenSpot(s)}
              accessibilityRole="button"
              accessibilityLabel={spotSpeech(s)}
            >
              <View style={styles.target}>
                <Animated.View
                  // A new reading changes last_seen, so the tag remounts and draws in again.
                  key={`${s.floor}/${s.last_seen}`}
                  entering={reduced ? FADE_IN : DRAW_IN}
                  style={[
                    styles.tag,
                    { backgroundColor: colors.fill, borderColor: t.ink },
                    isSelected && styles.selectedTag,
                  ]}
                >
                  <Text
                    style={[type.subhead, type.figure, { color: colors.text }]}
                    maxFontSizeMultiplier={1.5}
                  >
                    {mbpsText(s.download_mbps)}
                  </Text>
                </Animated.View>
              </View>
            </Marker>
          );
        })}
      </MapView>
      <Text
        style={[
          type.caption,
          styles.credit,
          {
            bottom: props.bottomInset + 6,
            color: t.inkSoft,
            backgroundColor: t.paper,
          },
        ]}
      >
        © OpenStreetMap contributors
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  // The tag draws small, but the transparent box around it is a full 44 pt target.
  target: {
    minWidth: 44,
    minHeight: 44,
    alignItems: "center",
    justifyContent: "center",
  },
  tag: {
    minWidth: 36,
    minHeight: 26,
    paddingHorizontal: 6,
    alignItems: "center",
    justifyContent: "center",
    borderWidth: StyleSheet.hairlineWidth,
  },
  // Solid blue is also the fastest tier, so the selected tag carries a heavier rule too.
  selectedTag: { borderWidth: 2 },
  credit: { position: "absolute", right: 8, paddingHorizontal: 4 },
});
