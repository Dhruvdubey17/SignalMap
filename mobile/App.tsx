// Takes nothing, and gives back SignalMap: the campus map with its live spots, the selected
// building's section key, and the sheets that open over it.
import * as Location from "expo-location";
import { StatusBar } from "expo-status-bar";
import { useEffect, useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { CampusMap } from "./components/CampusMap";
import { SectionKey } from "./components/SectionKey";
import { getSpots, type Spot } from "./lib/api";
import type { Building, Point } from "./lib/campus";
import { API_URL } from "./lib/config";
import { applySpot, connectLive } from "./lib/live";
import { sameSpot } from "./lib/screen";
import { shape, type, useTheme } from "./theme";

async function getBuildings(): Promise<Building[]> {
  const res = await fetch(`${API_URL}/v1/buildings`);
  if (res.status !== 200) throw new Error(`buildings answered ${res.status}`);
  return res.json();
}

export default function App() {
  const t = useTheme();
  const { height } = useWindowDimensions();
  const panelHeight = Math.round(height * 0.4);

  const [buildings, setBuildings] = useState<Building[]>([]);
  const [spots, setSpots] = useState(new Map<string, Spot>());
  const [here, setHere] = useState<Point | null>(null);
  const [selectedBuilding, setSelectedBuilding] = useState<number | null>(null);
  const [selectedSpot, setSelectedSpot] = useState<Spot | null>(null);

  useEffect(() => {
    Promise.all([
      getBuildings(),
      getSpots(fetch, API_URL, { min_devices: 1, limit: 200 }),
    ]).then(([loadedBuildings, loadedSpots]) => {
      setBuildings(loadedBuildings);
      // Spots the socket delivered while this loaded are newer, so they win.
      setSpots(
        (live) =>
          new Map([...loadedSpots.reduce(applySpot, new Map()), ...live]),
      );
    });
  }, []);

  useEffect(
    () =>
      connectLive(WebSocket, API_URL, (spot) =>
        setSpots((s) => applySpot(s, spot)),
      ),
    [],
  );

  // Only an earlier test grants location; the app never asks just for opening.
  useEffect(() => {
    Location.getForegroundPermissionsAsync().then(async ({ granted }) => {
      if (!granted) return;
      const { coords } = await Location.getCurrentPositionAsync({});
      setHere({ latitude: coords.latitude, longitude: coords.longitude });
    });
  }, []);

  const all = [...spots.values()];
  const building = buildings.find((b) => b.id === selectedBuilding) ?? null;
  const currentSpot =
    selectedSpot &&
    (all.find((s) => sameSpot(s, selectedSpot)) ?? selectedSpot);

  return (
    <View style={[styles.screen, { backgroundColor: t.paper }]}>
      <CampusMap
        buildings={buildings}
        spots={all}
        selectedBuilding={selectedBuilding}
        selectedSpot={currentSpot}
        located={here !== null}
        bottomInset={panelHeight}
        onSelectBuilding={setSelectedBuilding}
        onOpenSpot={setSelectedSpot}
      />
      {building && (
        <SafeAreaView
          edges={["top"]}
          style={[styles.key, { maxHeight: height - panelHeight - 12 }]}
        >
          <Text
            style={[
              type.footnote,
              type.figure,
              styles.keyTitle,
              { color: t.ink, borderColor: t.ink, backgroundColor: t.paper },
            ]}
            numberOfLines={2}
          >
            {building.name ?? "Unnamed building"}
          </Text>
          <SectionKey building={building} spots={all} />
        </SafeAreaView>
      )}
      <StatusBar style="auto" />
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1 },
  key: { position: "absolute", top: 12, right: 12, width: 112 },
  keyTitle: { ...shape.hairline, borderBottomWidth: 0, padding: 8 },
});
