// Takes nothing, and gives back SignalMap: the campus map with its live spots, the selected
// building's section key, and the sheets that open over it.
import AsyncStorage from "@react-native-async-storage/async-storage";
import * as Crypto from "expo-crypto";
import * as Location from "expo-location";
import { StatusBar } from "expo-status-bar";
import { useEffect, useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { CAMPUS_CENTER, CampusMap } from "./components/CampusMap";
import { FastestPanel } from "./components/FastestPanel";
import { SectionKey } from "./components/SectionKey";
import { SpotSheet } from "./components/SpotSheet";
import { TestSheet } from "./components/TestSheet";
import { getSpots, type Spot } from "./lib/api";
import { spotsNear, type Building, type Point } from "./lib/campus";
import { API_URL } from "./lib/config";
import { getDeviceId } from "./lib/device";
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
  const [spotOpen, setSpotOpen] = useState(false);
  const [testOpen, setTestOpen] = useState(false);
  // A new key each time the test sheet opens, so every test starts from a clean sheet.
  const [testRun, setTestRun] = useState(0);
  const [testAfterSpot, setTestAfterSpot] = useState(false);
  const [deviceId, setDeviceId] = useState<string | null>(null);
  const [load, setLoad] = useState<"loading" | "failed" | "loaded">("loading");
  const [now, setNow] = useState(new Date());

  useEffect(() => {
    if (load !== "loading") return;
    Promise.all([
      getBuildings(),
      getSpots(fetch, API_URL, { min_devices: 1, limit: 200 }),
    ])
      .then(([loadedBuildings, loadedSpots]) => {
        setBuildings(loadedBuildings);
        // Spots the socket delivered while this loaded are newer, so they win.
        setSpots(
          (live) =>
            new Map([...loadedSpots.reduce(applySpot, new Map()), ...live]),
        );
        setLoad("loaded");
      })
      .catch(() => setLoad("failed"));
  }, [load]);

  useEffect(() => {
    getDeviceId(AsyncStorage, Crypto.randomUUID)
      .then(setDeviceId)
      // Without storage the phone still tests, as a new device until the app restarts.
      .catch(() => setDeviceId(Crypto.randomUUID()));
  }, []);

  // Ages like "12 min ago" are worked out on the phone, so they need a ticking clock.
  useEffect(() => {
    const tick = setInterval(() => setNow(new Date()), 30_000);
    return () => clearInterval(tick);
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
    Location.getForegroundPermissionsAsync()
      .then(async ({ granted }) => {
        if (!granted) return;
        const { coords } = await Location.getCurrentPositionAsync({});
        setHere({ latitude: coords.latitude, longitude: coords.longitude });
      })
      // No fix leaves the list sorted from the campus center, which the panel says.
      .catch(() => {});
  }, []);

  const all = [...spots.values()];
  const building = buildings.find((b) => b.id === selectedBuilding) ?? null;
  const near = spotsNear(all, here ?? CAMPUS_CENTER, 600);
  const currentSpot =
    selectedSpot &&
    (all.find((s) => sameSpot(s, selectedSpot)) ?? selectedSpot);

  function openTest() {
    setTestRun((n) => n + 1);
    setTestOpen(true);
  }

  function openSpot(spot: Spot) {
    setSelectedSpot(spot);
    setSelectedBuilding(spot.building_id);
    setSpotOpen(true);
  }

  return (
    <View style={[styles.screen, { backgroundColor: t.paper }]}>
      <CampusMap
        buildings={buildings}
        spots={all}
        selectedBuilding={selectedBuilding}
        selectedSpot={spotOpen ? currentSpot : null}
        located={here !== null}
        bottomInset={panelHeight}
        onSelectBuilding={setSelectedBuilding}
        onOpenSpot={openSpot}
      />
      {building && (
        <SafeAreaView
          edges={["top"]}
          style={[styles.key, { maxHeight: height - panelHeight - 24 }]}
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
          <SectionKey building={building} spots={all} onOpenSpot={openSpot} />
        </SafeAreaView>
      )}
      <FastestPanel
        near={near}
        anyOnCampus={all.length > 0}
        state={load}
        fromCampusCenter={here === null}
        now={now}
        height={panelHeight}
        onTest={openTest}
        onOpenSpot={openSpot}
        onRetry={() => setLoad("loading")}
      />
      <SpotSheet
        spot={currentSpot}
        visible={spotOpen}
        now={now}
        onClose={() => setSpotOpen(false)}
        onTest={() => {
          setTestAfterSpot(true);
          setSpotOpen(false);
        }}
        // iOS shows one sheet at a time, so the test sheet waits for this one to leave.
        onDismiss={() => {
          if (!testAfterSpot) return;
          setTestAfterSpot(false);
          openTest();
        }}
      />
      <TestSheet
        key={testRun}
        visible={testOpen}
        buildings={buildings}
        spots={all}
        deviceId={deviceId}
        onClose={() => setTestOpen(false)}
        onLocated={setHere}
      />
      <StatusBar style="auto" />
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1 },
  key: { position: "absolute", top: 12, right: 12, width: 112 },
  keyTitle: { ...shape.hairline, borderBottomWidth: 0, padding: 8 },
});
