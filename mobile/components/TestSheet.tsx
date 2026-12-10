// Takes the buildings, spots and device id, and gives back the test sheet: it asks for location,
// finds the building, takes the floor, runs the speed test and shows what the server answered.
import NetInfo from "@react-native-community/netinfo";
import * as Crypto from "expo-crypto";
import * as Haptics from "expo-haptics";
import * as Location from "expo-location";
import { SymbolView } from "expo-symbols";
import { useState } from "react";
import {
  ActivityIndicator,
  Linking,
  Modal,
  Platform,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from "react-native";
import Animated, { useReducedMotion } from "react-native-reanimated";

import { postReading, type AcceptedReading, type Spot } from "../lib/api";
import {
  buildingNear,
  rejectionText,
  type Building,
  type Point,
} from "../lib/campus";
import { API_URL } from "../lib/config";
import { buildReading } from "../lib/reading";
import { mbpsText, PHASES, phaseFor, type Phase } from "../lib/screen";
import { runSpeedTest } from "../lib/speedtest";
import { shape, type, useTheme } from "../theme";
import { PressableScale } from "./PressableScale";
import { SectionKey } from "./SectionKey";

type Step =
  | { name: "ask" }
  | { name: "denied" }
  | { name: "locating" }
  | { name: "ready" }
  | { name: "notWifi" }
  | { name: "running"; phase: Phase }
  | { name: "accepted"; reading: AcceptedReading }
  | { name: "rejected"; reasons: string[]; retryMin: number | null }
  | { name: "failed"; text: string; retry: () => void };

type Props = {
  visible: boolean;
  buildings: Building[];
  spots: Spot[];
  deviceId: string | null;
  onClose: () => void;
  onLocated: (point: Point) => void;
};

const NO_FIX =
  "Your phone couldn't find its location. Step near a window or outside and try again.";

export function TestSheet(props: Props) {
  const { buildings, deviceId } = props;
  const t = useTheme();
  const [step, setStep] = useState<Step>({ name: "locating" });
  const [coords, setCoords] = useState<Location.LocationObjectCoords | null>(
    null,
  );
  const [building, setBuilding] = useState<Building | null>(null);
  const [floor, setFloor] = useState<number | null>(null);

  async function begin() {
    const { granted } = await Location.getForegroundPermissionsAsync();
    if (granted) locate();
    else setStep({ name: "ask" });
  }

  async function allow() {
    const { granted } = await Location.requestForegroundPermissionsAsync();
    if (granted) locate();
    else setStep({ name: "denied" });
  }

  async function locate() {
    setStep({ name: "locating" });
    try {
      const { coords } = await Location.getCurrentPositionAsync({
        accuracy: Location.Accuracy.High,
      });
      const point = { latitude: coords.latitude, longitude: coords.longitude };
      const found = buildingNear(buildings, point, coords.accuracy ?? 0);
      props.onLocated(point);
      setCoords(coords);
      if (found?.id !== building?.id) setFloor(null);
      setBuilding(found);
      setStep({ name: "ready" });
    } catch {
      setStep({ name: "failed", text: NO_FIX, retry: locate });
    }
  }

  async function start() {
    if (!coords || !deviceId) return;
    const network = await NetInfo.fetch();
    if (network.type !== "wifi") {
      setStep({ name: "notWifi" });
      return;
    }
    setStep({ name: "running", phase: "latency" });
    const tracked: typeof fetch = (input, init) => {
      const phase = phaseFor(String(input));
      if (phase) setStep({ name: "running", phase });
      return fetch(input, init);
    };
    try {
      const test = await runSpeedTest(tracked, API_URL, deviceId, (data) =>
        Crypto.digest(Crypto.CryptoDigestAlgorithm.SHA256, data),
      );
      setStep({ name: "running", phase: "saving" });
      const built = buildReading({
        token: test.token,
        deviceId,
        location: coords,
        // NetInfo gives null where the reading wants undefined (always null on iOS).
        network: {
          type: network.type,
          details: { strength: network.details.strength ?? undefined },
        },
        floor: building ? floor : null,
        platform: Platform.OS === "android" ? "android" : "ios",
        now: new Date(),
      });
      if (!built.ok) {
        setStep(
          built.reason === "not_wifi"
            ? { name: "notWifi" }
            : { name: "failed", text: NO_FIX, retry: locate },
        );
        return;
      }
      const answer = await postReading(fetch, API_URL, built.body);
      if (answer.kind === "accepted") {
        Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success);
        setStep({ name: "accepted", reading: answer.reading });
        return;
      }
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error);
      setStep(
        answer.kind === "rejected"
          ? { name: "rejected", reasons: answer.reasons, retryMin: null }
          : {
              name: "rejected",
              reasons: ["rate_limited"],
              retryMin: Math.ceil(answer.retry_after_s / 60),
            },
      );
    } catch {
      setStep({
        name: "failed",
        text: "The test couldn't reach SignalMap. Check that you're still on Wi-Fi and try again.",
        retry: start,
      });
    }
  }

  const body = [type.body, { color: t.ink }];
  const soft = [type.subhead, { color: t.inkSoft }];

  const close = <Action label="Close" onPress={props.onClose} />;

  function content() {
    switch (step.name) {
      case "ask":
        return (
          <>
            <Text style={body}>
              SignalMap uses your location only while a speed test runs, to
              place it on the right building and floor.
            </Text>
            <Action label="Allow location" primary onPress={allow} />
          </>
        );
      case "denied":
        return (
          <>
            <Text style={body}>
              Location is off for SignalMap, so a test can&apos;t be placed on a
              building. Turn it on in Settings, then come back.
            </Text>
            <Action
              label="Open Settings"
              primary
              onPress={() => Linking.openSettings()}
            />
            {close}
          </>
        );
      case "locating":
        return (
          <View style={styles.inline}>
            <ActivityIndicator color={t.ink} />
            <Text style={body}>Finding your building…</Text>
          </View>
        );
      case "ready":
        return (
          <>
            <Text style={body}>
              {building
                ? `You're in ${building.name ?? "an unnamed building"}. Pick your floor.`
                : "You're outside the buildings on the map, so the test counts as outdoors."}
            </Text>
            {building && (
              <SectionKey
                building={building}
                spots={props.spots}
                selected={floor}
                onSelect={setFloor}
              />
            )}
            <Text style={soft}>
              The test downloads 10 MB and uploads 5 MB. Stay on campus Wi-Fi
              until it ends.
            </Text>
            <Action
              label="Start test"
              primary
              disabled={!deviceId || (building !== null && floor === null)}
              onPress={start}
            />
          </>
        );
      case "notWifi":
        return (
          <>
            <Text style={body}>{rejectionText("not_wifi")}</Text>
            <Action label="Try again" primary onPress={start} />
            {close}
          </>
        );
      case "running":
        return <Progress phase={step.phase} />;
      case "accepted": {
        const r = step.reading;
        return (
          <>
            <View
              accessible
              accessibilityLabel={`${mbpsText(r.download_mbps)} megabits per second down`}
            >
              <Text
                style={[type.figure, styles.big, { color: t.ink }]}
                maxFontSizeMultiplier={1.5}
              >
                {mbpsText(r.download_mbps)}
              </Text>
              <Text style={soft}>Mbps down, measured by the server</Text>
            </View>
            <View style={[styles.table, { borderColor: t.rule }]}>
              {[
                ["Upload", `${mbpsText(r.upload_mbps)} Mbps`],
                ["Latency", `${Math.round(r.latency_ms)} ms`],
              ].map(([label, value]) => (
                <View key={label} style={[styles.row, { borderColor: t.rule }]}>
                  <Text style={[type.body, { color: t.inkSoft }]}>{label}</Text>
                  <Text style={[type.body, type.figure, { color: t.ink }]}>
                    {value}
                  </Text>
                </View>
              ))}
            </View>
            <Text style={body}>
              {r.outlier
                ? "Saved. It reads far from the other tests here, so it's kept but left out of this spot's numbers for now."
                : "Saved. Your spot shows up on the map for everyone in a moment."}
            </Text>
            <Action label="Done" primary onPress={props.onClose} />
          </>
        );
      }
      case "rejected":
        return (
          <>
            <Text style={[type.headline, { color: t.ink }]}>
              This test didn&apos;t count
            </Text>
            <View style={[styles.table, { borderColor: t.rule }]}>
              {step.reasons.map((reason) => (
                <View
                  key={reason}
                  style={[styles.reason, { borderColor: t.rule }]}
                >
                  <SymbolView
                    name="exclamationmark.triangle"
                    size={17}
                    tintColor={t.ink}
                  />
                  <Text style={[body, styles.reasonText]}>
                    {rejectionText(reason)}
                  </Text>
                </View>
              ))}
            </View>
            {step.retryMin !== null ? (
              <Text style={soft}>
                You can test again in {step.retryMin} min.
              </Text>
            ) : (
              <Action label="Try again" primary onPress={locate} />
            )}
            {close}
          </>
        );
      case "failed":
        return (
          <>
            <Text style={body}>{step.text}</Text>
            <Action label="Try again" primary onPress={step.retry} />
            {close}
          </>
        );
    }
  }

  return (
    <Modal
      visible={props.visible}
      presentationStyle="pageSheet"
      animationType="slide"
      onShow={begin}
      onRequestClose={props.onClose}
    >
      <ScrollView
        style={{ backgroundColor: t.paper }}
        contentContainerStyle={styles.sheet}
      >
        <View style={styles.header}>
          <Text
            style={[type.title, styles.title, { color: t.ink }]}
            accessibilityRole="header"
          >
            Test here
          </Text>
          <PressableScale
            onPress={props.onClose}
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
        {content()}
      </ScrollView>
    </Modal>
  );
}

function Action(p: {
  label: string;
  onPress: () => void;
  primary?: boolean;
  disabled?: boolean;
}) {
  const t = useTheme();
  return (
    <PressableScale
      onPress={p.onPress}
      disabled={p.disabled}
      accessibilityRole="button"
      style={[
        shape.capsule,
        p.primary
          ? { backgroundColor: t.accent }
          : [shape.hairline, { borderColor: t.ink }],
      ]}
    >
      <Text style={[type.headline, { color: p.primary ? t.onAccent : t.ink }]}>
        {p.label}
      </Text>
    </PressableScale>
  );
}

// The bar fills in steps, one per phase, since the download gives no byte count as it goes.
function Progress({ phase }: { phase: Phase }) {
  const t = useTheme();
  const reduced = useReducedMotion();
  const soft = [type.subhead, { color: t.inkSoft }];
  const order = Object.keys(PHASES) as Phase[];
  const at = order.indexOf(phase);
  return (
    <>
      <View
        style={[styles.track, { backgroundColor: t.rule }]}
        accessibilityRole="progressbar"
        accessibilityLabel={PHASES[phase].text}
        accessibilityValue={{
          min: 0,
          max: 100,
          now: Math.round(PHASES[phase].start * 100),
        }}
      >
        <Animated.View
          style={[
            styles.fill,
            {
              backgroundColor: t.accent,
              transform: [{ scaleX: PHASES[phase].start }],
              transitionProperty: "transform",
              transitionDuration: reduced ? 0 : 300,
              transitionTimingFunction: "linear",
            },
          ]}
        />
      </View>
      {order.map((p, i) => (
        <View key={p} style={styles.inline}>
          <View style={styles.mark}>
            {i < at && (
              <SymbolView name="checkmark" size={15} tintColor={t.ink} />
            )}
            {i === at && <ActivityIndicator size="small" color={t.ink} />}
          </View>
          <Text style={i === at ? [type.headline, { color: t.ink }] : soft}>
            {PHASES[p].text}
          </Text>
        </View>
      ))}
    </>
  );
}

const styles = StyleSheet.create({
  sheet: { padding: 20, gap: 20 },
  header: { flexDirection: "row", alignItems: "center", gap: 12 },
  title: { flex: 1 },
  close: {
    width: 44,
    height: 44,
    alignItems: "center",
    justifyContent: "center",
  },
  inline: {
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
    minHeight: 32,
  },
  mark: { width: 20, alignItems: "center" },
  big: { fontSize: 64 },
  table: { borderTopWidth: StyleSheet.hairlineWidth },
  row: {
    minHeight: 44,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  reason: {
    flexDirection: "row",
    alignItems: "flex-start",
    gap: 12,
    paddingVertical: 12,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  reasonText: { flex: 1 },
  track: { height: 6, overflow: "hidden" },
  fill: { ...StyleSheet.absoluteFill, transformOrigin: "left" },
});
