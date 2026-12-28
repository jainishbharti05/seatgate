import type { PictureName } from "./colours";
import { DRAWINGS, HEIGHT, WIDTH } from "./drawings";

const PIXELS_PER_SEAT = 3; // the middle one is read, so that edges don't matter

type Rgb = [number, number, number];
const toRgb = (hex: string): Rgb => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as Rgb;

/**
 * Finds the colour of the palette that is nearest to a pixel. Edges in a drawing
 * are smooth, and without this some seats would have a colour in between.
 */
export function nearestColour(palette: string[]): (r: number, g: number, b: number) => string {
  const colours = palette.map((hex) => ({ hex, rgb: toRgb(hex) }));
  return (r, g, b) => {
    let best = colours[0]!;
    let smallest = Infinity;
    for (const colour of colours) {
      const distance = (colour.rgb[0] - r) ** 2 + (colour.rgb[1] - g) ** 2 + (colour.rgb[2] - b) ** 2;
      if (distance < smallest) [best, smallest] = [colour, distance];
    }
    return best.hex;
  };
}

const sampled = new Map<string, string[]>();

/**
 * One colour for each seat, row by row. The drawing always has its full height.
 * `align` says which part of the width is visible or gets more room: 0 puts the
 * drawing to the left, 1 to the right.
 */
export function sampleSeats(name: PictureName, columns: number, rows: number, align: number): string[] {
  const key = [name, columns, rows, align].join();
  const known = sampled.get(key);
  if (known) return known;

  const { sky, colours, draw } = DRAWINGS[name];
  const canvas = document.createElement("canvas");
  canvas.width = columns * PIXELS_PER_SEAT;
  canvas.height = rows * PIXELS_PER_SEAT;
  const g = canvas.getContext("2d", { willReadFrequently: true })!;
  g.fillStyle = sky;
  g.fillRect(0, 0, canvas.width, canvas.height);
  const scale = canvas.height / HEIGHT;
  g.setTransform(scale, 0, 0, scale, (canvas.width - WIDTH * scale) * align, 0);
  draw(g);

  const { data } = g.getImageData(0, 0, canvas.width, canvas.height);
  const nearest = nearestColour([sky, ...colours]);
  const seats: string[] = [];
  for (let row = 0; row < rows; row++) {
    for (let column = 0; column < columns; column++) {
      const pixel = ((row * PIXELS_PER_SEAT + 1) * canvas.width + column * PIXELS_PER_SEAT + 1) * 4;
      seats.push(nearest(data[pixel]!, data[pixel + 1]!, data[pixel + 2]!));
    }
  }
  sampled.set(key, seats);
  return seats;
}
