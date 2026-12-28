import { onThemeChange } from "../theme/theme";
import type { PictureName } from "./colours";
import { sampleSeats } from "./sampleSeats";
import { drawSeat, fitCanvas, readColour, wantsCalm } from "./seatShape";

export type PictureOptions = {
  /** How wide a seat should be, in CSS pixels. The real width fills the picture exactly. */
  seatSize: number;
  /** Which part of the drawing matters most in a wide picture, from 0 for the left to 1 for the right. */
  align?: number;
  /** Shows empty seats, until someone points at the picture. */
  faceDown?: boolean;
  /** The seats come up in a wave when the picture appears. */
  entrance?: boolean;
  /** Seats rise under the pointer. */
  lively?: boolean;
  /** Something that lies on the lower left corner. No seats are drawn behind it. */
  hole?: HTMLElement | null;
};

const FEWEST_COLUMNS = 30;
const MOST_COLUMNS = 84;
const WAVE_SEATS_PER_SECOND = 62;
const WAVE_LENGTH = 11; // seats that are up at the same moment
const POINTER_REACH = 4.5; // seats around the pointer that rise

type Point = [column: number, row: number];
/** "enter" uncovers the seats as it passes, "wave" only lifts them. */
type Wave = { kind: "enter" | "wave"; from: Point; start: number };

/**
 * Draws a picture made of seats and moves them when someone points at it. If the
 * canvas is in a link, all of the link counts. Returns a function that ends it.
 */
export function mountSeatPicture(canvas: HTMLCanvasElement, name: PictureName, options: PictureOptions): () => void {
  const { seatSize, align = 0.5, faceDown = false, entrance = false, lively = false, hole } = options;
  const host: HTMLElement = canvas.closest("a") ?? canvas;
  const events = new AbortController();

  let g: CanvasRenderingContext2D | undefined;
  let columns = 0;
  let rows = 0;
  let cell = 0;
  let colours: string[] = [];
  let emptyColour = "";
  let hidden = new Set<number>();
  let wave: Wave | undefined;
  let pointer: Point | undefined;
  let uncovered = !faceDown;
  let frame = 0;

  function measure() {
    const { width, height } = canvas.getBoundingClientRect();
    if (width === 0) return;
    columns = Math.max(FEWEST_COLUMNS, Math.min(MOST_COLUMNS, Math.round(width / seatSize)));
    cell = width / columns;
    rows = Math.max(1, Math.round(height / cell));
    g = fitCanvas(canvas, width, height);
    colours = sampleSeats(name, columns, rows, align);
    emptyColour = readColour(canvas, "--empty");
    hidden = seatsBehind();
    paint(performance.now());
  }

  function seatsBehind(): Set<number> {
    const seats = new Set<number>();
    // On a phone the text is below the picture instead of on it.
    if (!hole || getComputedStyle(hole).position !== "absolute") return seats;
    const picture = canvas.getBoundingClientRect();
    const covered = hole.getBoundingClientRect();
    const right = Math.ceil((covered.right - picture.left) / cell);
    const top = Math.floor((covered.top - picture.top) / cell);
    for (let row = top; row < rows; row++) for (let column = 0; column < right; column++) seats.add(row * columns + column);
    return seats;
  }

  /** Draws all seats as they are at this moment, and says if they are still moving. */
  function paint(now: number): boolean {
    if (!g) return false;
    let moving = false;
    g.clearRect(0, 0, canvas.width, canvas.height);
    const waveFront = wave ? ((now - wave.start) / 1000) * WAVE_SEATS_PER_SECOND : 0;
    for (let row = 0; row < rows; row++) {
      for (let column = 0; column < columns; column++) {
        const i = row * columns + column;
        if (hidden.has(i)) continue;
        let colour = uncovered ? colours[i]! : emptyColour;
        let up = 0; // from 0 for down to 1 for up
        if (wave) {
          const passed = waveFront - Math.hypot(column - wave.from[0], row - wave.from[1]);
          if (passed < WAVE_LENGTH) moving = true;
          if (passed < 0 && wave.kind === "enter") colour = emptyColour;
          if (passed >= 0 && passed < WAVE_LENGTH) up = Math.sin((passed / WAVE_LENGTH) * Math.PI);
        }
        if (pointer) up = Math.max(up, 1 - Math.hypot(column + 0.5 - pointer[0], row + 0.5 - pointer[1]) / POINTER_REACH);
        const size = cell * (0.8 + 0.2 * up);
        const edge = (cell - size) / 2;
        drawSeat(g, colour, column * cell + edge, row * cell + edge - up * cell * 0.3, size);
      }
    }
    return moving;
  }

  function animate(now: number) {
    frame = 0;
    if (paint(now)) repaint();
    else wave = undefined;
  }
  function repaint() {
    if (!frame) frame = requestAnimationFrame(animate);
  }

  function startWave(kind: Wave["kind"], from: Point) {
    wave = wantsCalm() ? undefined : { kind, from, start: performance.now() };
    repaint();
  }
  function uncover(from: Point) {
    uncovered = true;
    startWave(faceDown ? "enter" : "wave", from);
  }
  function cover() {
    pointer = undefined;
    if (faceDown) {
      uncovered = false;
      wave = undefined;
    }
    repaint();
  }

  const seatAt = (e: PointerEvent): Point => {
    const box = canvas.getBoundingClientRect();
    return [(e.clientX - box.left) / cell, (e.clientY - box.top) / cell];
  };
  const { signal } = events;
  host.addEventListener("pointerenter", (e) => e.pointerType === "mouse" && uncover(seatAt(e)), { signal });
  host.addEventListener("pointerleave", cover, { signal });
  host.addEventListener("focus", () => host.matches(":focus-visible") && uncover([0, rows]), { signal });
  host.addEventListener("blur", cover, { signal });
  if (lively) {
    host.addEventListener("pointermove", (e) => {
      if (e.pointerType !== "mouse" || wantsCalm()) return;
      pointer = seatAt(e);
      repaint();
    }, { signal });
  }

  const resized = new ResizeObserver(measure); // calls back at once, too
  resized.observe(canvas);
  if (hole) resized.observe(hole);
  const stopTheme = onThemeChange(measure);
  measure();
  if (entrance && !faceDown) startWave("enter", [columns * 0.7, rows + 4]);

  return () => {
    events.abort();
    resized.disconnect();
    stopTheme();
    cancelAnimationFrame(frame);
  };
}
