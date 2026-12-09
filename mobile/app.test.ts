// Checks the app config the phone shows: the name under the icon, dark mode and the location prompt.
import config from "./app.json";

const locationText =
  "SignalMap uses your location only while a speed test runs, to place it on the right building and floor.";

test("the app is named SignalMap", () => {
  expect(config.expo.name).toBe("SignalMap");
});

test("the app follows the phone's light or dark setting", () => {
  expect(config.expo.userInterfaceStyle).toBe("automatic");
});

test("iOS asks for location only while in use, with one explanation", () => {
  const plist = config.expo.ios.infoPlist;
  expect(plist.NSLocationWhenInUseUsageDescription).toBe(locationText);
  expect(plist.CADisableMinimumFrameDurationOnPhone).toBe(true);
  expect(config.expo.plugins).toContainEqual([
    "expo-location",
    { locationWhenInUsePermission: locationText },
  ]);
});
