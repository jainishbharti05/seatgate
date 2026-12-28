import { drawSeat, fitCanvas, readColour } from "./seatShape";

/**
 * Shares a number of seats among groups by their size. While there are enough,
 * each member gets one. A group with members always gets at least one seat, or
 * nobody would see it.
 */
export function shareSeats(sizes: number[], seats: number): number[] {
  const all = sizes.reduce((sum, size) => sum + size, 0);
  if (all <= seats) return sizes;
  const shares = sizes.map((size) => (size === 0 ? 0 : Math.max(1, Math.floor((size / all) * seats))));
  // What rounding left over, or took too much, goes to the largest group.
  const largest = sizes.indexOf(Math.max(...sizes));
  shares[largest]! += seats - shares.reduce((sum, share) => sum + share, 0);
  return shares;
}

/** Groups of people or seats, each in the colour of a CSS variable. */
export type Group = [size: number, variable: string];

/** Fills a canvas with rows of seats, one group after the other. The rest stays empty. */
export function paintSeatField(canvas: HTMLCanvasElement, groups: Group[], columns: number) {
  const { width, height } = canvas.getBoundingClientRect();
  if (width === 0) return;
  const cell = width / columns;
  const seats = columns * Math.floor(height / cell + 0.01);
  const g = fitCanvas(canvas, width, height);
  const shares = shareSeats(groups.map(([size]) => size), seats);
  const colours = shares.flatMap((share, i) => Array<string>(share).fill(readColour(canvas, groups[i]![1])));
  const empty = readColour(canvas, "--empty");
  for (let i = 0; i < seats; i++) {
    drawSeat(g, colours[i] ?? empty, ((i % columns) + 0.1) * cell, (Math.floor(i / columns) + 0.1) * cell, cell * 0.8);
  }
}
