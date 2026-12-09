import { getDeviceId } from "./device";

function fakeStorage(start: Record<string, string> = {}) {
  const items = { ...start };
  return {
    items,
    getItem: async (key: string) => items[key] ?? null,
    setItem: async (key: string, value: string) => {
      items[key] = value;
    },
  };
}

test("a saved device id is reused", async () => {
  const storage = fakeStorage({ device_id: "saved-id" });
  const makeId = jest.fn(() => "new-id");
  expect(await getDeviceId(storage, makeId)).toBe("saved-id");
  expect(makeId).not.toHaveBeenCalled();
});

test("the first run makes an id, saves it and gives it back", async () => {
  const storage = fakeStorage();
  expect(await getDeviceId(storage, () => "new-id")).toBe("new-id");
  expect(await getDeviceId(storage, () => "other-id")).toBe("new-id");
});
