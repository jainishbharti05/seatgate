import { expect, test } from "vitest";
import { colourOf, pictureOf } from "./colours";
import { DRAWINGS } from "./drawings";
import { nearestColour } from "./sampleSeats";
import { shareSeats } from "./seatField";

test("a show without a picture of its own gets the one of its category", () => {
  expect(pictureOf({ artwork: "train", category: "movie" })).toBe("train");
  expect(pictureOf({ artwork: "", category: "movie" })).toBe("reel");
  expect(pictureOf({ artwork: "from a newer version", category: "sport" })).toBe("basketball");
});

const luminance = (hex: string) => {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};

test("white text can be read on the colour of every show", () => {
  for (const artwork of Object.keys(DRAWINGS)) {
    const contrast = 1.05 / (luminance(colourOf({ artwork, category: "movie" })) + 0.05);
    expect(contrast, artwork).toBeGreaterThanOrEqual(4.5);
  }
});

test("a seat has a colour of the drawing, never one in between", () => {
  const nearest = nearestColour(["#000000", "#ffffff", "#ff0000"]);
  expect(nearest(250, 240, 245)).toBe("#ffffff");
  expect(nearest(200, 40, 40)).toBe("#ff0000");
});

test("everyone has a seat while there are enough", () => {
  expect(shareSeats([3, 1, 0], 10)).toEqual([3, 1, 0]);
});

test("a crowd shares the seats, and even one person among thousands is seen", () => {
  const shares = shareSeats([5000, 1, 4999, 0], 840);
  expect(shares.reduce((a, b) => a + b)).toBe(840);
  expect(shares[1]).toBe(1);
  expect(shares[3]).toBe(0);
  expect(Math.abs(shares[0]! - shares[2]!)).toBeLessThanOrEqual(2);
});
