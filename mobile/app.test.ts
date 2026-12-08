// Checks the app config the phone shows: the name under the icon.
import config from "./app.json";

test("the app is named SignalMap", () => {
  expect(config.expo.name).toBe("SignalMap");
});
