import { speedTier, themes } from "./theme";

// WCAG relative luminance of a #RRGGBB color.
function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

test("speeds under 25 Mbps get the pale tag, under 100 the mid one, the rest solid", () => {
  expect(speedTier(0)).toBe("pale");
  expect(speedTier(24.9)).toBe("pale");
  expect(speedTier(25)).toBe("mid");
  expect(speedTier(99.9)).toBe("mid");
  expect(speedTier(100)).toBe("solid");
  expect(speedTier(900)).toBe("solid");
});

test.each(["light", "dark"] as const)(
  "every text color in %s mode reads at 4.5:1 or better on its background",
  (scheme) => {
    const t = themes[scheme];
    const pairs = [
      [t.ink, t.paper],
      [t.inkSoft, t.paper],
      [t.onAccent, t.accent],
      [t.tag.pale.text, t.tag.pale.fill],
      [t.tag.mid.text, t.tag.mid.fill],
      [t.tag.solid.text, t.tag.solid.fill],
    ];
    for (const [text, background] of pairs) {
      expect(contrast(text, background)).toBeGreaterThanOrEqual(4.5);
    }
  },
);
