// Takes AsyncStorage-like storage and an id maker, and gives back this phone's device id,
// making and saving one on the first run.
const KEY = "device_id";

type Storage = {
  getItem(key: string): Promise<string | null>;
  setItem(key: string, value: string): Promise<void>;
};

export async function getDeviceId(
  storage: Storage,
  makeId: () => string,
): Promise<string> {
  const saved = await storage.getItem(KEY);
  if (saved) return saved;
  const id = makeId();
  await storage.setItem(KEY, id);
  return id;
}
