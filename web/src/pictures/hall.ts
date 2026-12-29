import { drawSeat, fitCanvas, readColour } from "./seatShape";

/** Fills a canvas with rows of seats, each in the colour of a CSS variable. */
export function paintRows(canvas: HTMLCanvasElement, rows: string[][]) {
  const { width, height } = canvas.getBoundingClientRect();
  const longest = Math.max(0, ...rows.map((row) => row.length));
  if (width === 0 || longest === 0) return;
  const cell = width / longest;
  const g = fitCanvas(canvas, width, height);
  // Reading a colour makes the browser compute styles, so once for each is enough.
  const colours = new Map([...new Set(rows.flat())].map((variable) => [variable, readColour(canvas, variable)]));
  rows.forEach((row, r) => {
    const left = ((longest - row.length) / 2) * cell; // shorter rows are in the middle
    row.forEach((variable, n) => drawSeat(g, colours.get(variable)!, left + (n + 0.1) * cell, (r + 0.1) * cell, cell * 0.8));
  });
}
