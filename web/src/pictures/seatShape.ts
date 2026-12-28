// What all canvases of seats have in common.

/** Draws one seat into a square: round at the top, nearly square at the bottom. */
export function drawSeat(g: CanvasRenderingContext2D, colour: string, x: number, y: number, size: number) {
  g.fillStyle = colour;
  g.beginPath();
  g.roundRect(x, y, size, size, [size * 0.36, size * 0.36, size * 0.14, size * 0.14]);
  g.fill();
}

/** Gives a canvas as many pixels as it takes on the screen. From then on, one unit is one CSS pixel. */
export function fitCanvas(canvas: HTMLCanvasElement, width: number, height: number): CanvasRenderingContext2D {
  // Never below 1, which a page has when it is zoomed out. The canvas would then
  // be larger than its width and height in pixels, and clearing it would miss a part.
  const density = Math.min(2, Math.max(1, devicePixelRatio || 1));
  canvas.width = Math.round(width * density);
  canvas.height = Math.round(height * density);
  const g = canvas.getContext("2d")!;
  g.setTransform(density, 0, 0, density, 0, 0);
  return g;
}

/** The colour that something like "--empty" has at this element, in the mode of the moment. */
export function readColour(element: HTMLElement, variable: string): string {
  const before = element.style.color;
  element.style.color = `var(${variable})`;
  const colour = getComputedStyle(element).color;
  element.style.color = before;
  return colour;
}

export const wantsCalm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
