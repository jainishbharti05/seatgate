// The pictures, drawn with a few flat shapes. Nobody sees them like this:
// sampleSeats.ts reads one colour for each seat out of them. So they are coarse
// on purpose, and what is smaller than a seat gets lost.
import type { PictureName } from "./colours";

/** The part of a drawing that is always visible, in the drawing's own units. */
export const WIDTH = 48;
export const HEIGHT = 27;
// A wide picture shows more to the left and right, so the ground and the sky go
// on for this long.
const FAR = 90;

type Context = CanvasRenderingContext2D;

export type Drawing = {
  /** Behind everything. */
  sky: string;
  /** All other colours in it. A seat has one of them, never a mixture. */
  colours: string[];
  draw: (g: Context) => void;
};

function box(g: Context, colour: string, x: number, y: number, width: number, height: number) {
  g.fillStyle = colour;
  g.fillRect(x, y, width, height);
}

function oval(g: Context, colour: string, x: number, y: number, rx: number, ry = rx, turn = 0, from = 0, to = 7) {
  g.fillStyle = colour;
  g.beginPath();
  g.ellipse(x, y, rx, ry, turn, from, to);
  g.fill();
}

function shape(g: Context, colour: string, ...points: number[]) {
  g.fillStyle = colour;
  trace(g, points);
  g.fill();
}

function line(g: Context, colour: string, width: number, ...points: number[]) {
  g.strokeStyle = colour;
  g.lineWidth = width;
  trace(g, points);
  g.stroke();
}

function trace(g: Context, points: number[]) {
  g.beginPath();
  for (let i = 0; i < points.length; i += 2) g.lineTo(points[i]!, points[i + 1]!);
}

const ground = (g: Context, colour: string, y: number) => box(g, colour, -FAR, y, 2 * FAR + WIDTH, HEIGHT);

export const DRAWINGS: Record<PictureName, Drawing> = {
  lanterns: {
    sky: "#3a2a5c",
    colours: ["#ff8b66", "#e8643f", "#ffc56e", "#f0a03c", "#7a62a6", "#271b42"],
    draw(g) {
      const lanterns = [[10, 9, 5, "#ff8b66", "#e8643f"], [24, 13, 7.4, "#ffc56e", "#f0a03c"], [38, 8, 4.6, "#ff8b66", "#e8643f"]] as const;
      for (const [x, y, r, paper, rib] of lanterns) {
        box(g, "#7a62a6", x - 0.5, -9, 1, y - r + 9);
        oval(g, paper, x, y, r);
        for (let k = -r + 2; k < r; k += 3) {
          const half = Math.sqrt(r * r - k * k);
          box(g, rib, x - half, y + k, 2 * half, 1);
        }
        box(g, "#7a62a6", x - 1, y + r, 2, 2);
      }
      for (let x = -FAR; x < FAR; x += 5) oval(g, "#271b42", x + 2, 27, 2.6);
    },
  },
  shoes: {
    sky: "#ffd447",
    colours: ["#2f56c6", "#1c3789", "#ffffff", "#f2b91f"],
    draw(g) {
      ground(g, "#f2b91f", 23);
      // Footprints from a dance chart. Both are left feet.
      for (const [x, y, colour, floor] of [[14, 13, "#2f56c6", "#ffd447"], [33, 15, "#1c3789", "#f2b91f"]] as const) {
        g.save();
        g.translate(x, y);
        g.rotate(-0.12);
        oval(g, colour, 0, -2, 5, 7.4, 0.12);
        box(g, colour, 0.4, -2, 3.8, 9);
        oval(g, colour, 1.8, 8.4, 3.4);
        box(g, floor, -5, 4.2, 12, 1.4);
        g.restore();
      }
      for (const [x, y] of [[21, 5], [24, 4], [27, 5]] as const) box(g, "#ffffff", x, y, 1.6, 1.6);
    },
  },
  lighthouse: {
    sky: "#bfe2ee",
    colours: ["#fff3b8", "#ffffff", "#e14b52", "#1f6c88", "#4f9bb5", "#f7c94b"],
    draw(g) {
      shape(g, "#fff3b8", 16, 6, FAR, -14, FAR, 19);
      ground(g, "#1f6c88", 21);
      for (let x = -FAR; x < FAR; x += 8) {
        box(g, "#4f9bb5", x, 22, 4, 1);
        box(g, "#4f9bb5", x + 4, 25, 4, 1);
      }
      shape(g, "#ffffff", 12, 8, 18, 8, 20, 22, 10, 22);
      box(g, "#e14b52", 11, 11, 8, 3);
      box(g, "#e14b52", 10, 17, 10, 3);
      box(g, "#f7c94b", 13, 4, 4, 4);
      shape(g, "#e14b52", 11, 4, 15, 0, 19, 4);
    },
  },
  basketball: {
    sky: "#28468f",
    colours: ["#f07f35", "#7a3110", "#ffffff", "#e14b52", "#3d61b8"],
    draw(g) {
      ground(g, "#3d61b8", 23);
      oval(g, "#f07f35", 14, 13, 8.4);
      box(g, "#7a3110", 13.5, 4.6, 1, 17);
      box(g, "#7a3110", 5.6, 12.5, 17, 1);
      // The curved seams, but only on the ball.
      g.save();
      g.beginPath();
      g.arc(14, 13, 8.4, 0, 7);
      g.clip();
      g.strokeStyle = "#7a3110";
      g.lineWidth = 1;
      for (const x of [2, 26]) {
        g.beginPath();
        g.arc(x, 13, 7.6, 0, 7);
        g.stroke();
      }
      g.restore();
      box(g, "#ffffff", 42, 1, 2, 13);
      box(g, "#e14b52", 31, 11, 11, 1.4);
      for (let i = 0; i < 4; i++) line(g, "#ffffff", 0.8, 32 + i * 3, 12.5, 33.5 + i * 2, 19);
    },
  },
  train: {
    sky: "#f8c9cf",
    colours: ["#fff0c9", "#b984aa", "#84598f", "#2f3b77", "#ffd873", "#5a3f6e"],
    draw(g) {
      oval(g, "#fff0c9", 35, 8, 5);
      for (const [left, top, y, right] of [[-60, -34, 7, -10], [-12, 10, 6, 24], [30, 52, 5, 74]] as const) shape(g, "#b984aa", left, 22, top, y, right, 22);
      for (const [left, top, y, right] of [[-34, -16, 11, 2], [8, 24, 10, 42], [50, 68, 10, 90]] as const) shape(g, "#84598f", left, 22, top, y, right, 22);
      ground(g, "#5a3f6e", 21);
      box(g, "#2f3b77", -FAR, 16, FAR + 36, 6);
      shape(g, "#2f3b77", 36, 16, 41, 20, 41, 22, 36, 22);
      for (let x = -88; x < 34; x += 5) box(g, "#ffd873", x, 17, 3, 2);
    },
  },
  umbrella: {
    sky: "#dfeaf3",
    colours: ["#c92f66", "#e8638f", "#7ba6c6", "#33425f"],
    draw(g) {
      for (let column = -FAR / 6; column < FAR / 6; column++) {
        for (let y = column % 2 === 0 ? -4 : 1; y < 30; y += 10) line(g, "#7ba6c6", 1, column * 6 + 2, y, column * 6, y + 4);
      }
      box(g, "#dfeaf3", 12, 14, 24, 13); // dry
      oval(g, "#c92f66", 24, 15, 13, 13, 0, Math.PI, 2 * Math.PI);
      oval(g, "#e8638f", 24, 15, 5, 13, 0, Math.PI, 2 * Math.PI);
      box(g, "#33425f", 23.5, 15, 1.2, 9);
      box(g, "#33425f", 23.5, 24, 5, 1.2);
      box(g, "#33425f", 27.4, 22, 1.2, 3);
      box(g, "#33425f", 23.5, 0, 1.2, 2);
    },
  },
  horn: {
    sky: "#0f5147",
    colours: ["#f4bb3a", "#c98a16", "#ffe39a", "#1f7566"],
    draw(g) {
      oval(g, "#1f7566", 24, 13, 12.5);
      shape(g, "#f4bb3a", 4, 3, 7, 3, 16, 10, 16, 14, 7, 21, 4, 21);
      box(g, "#ffe39a", 3, 3, 2, 18);
      box(g, "#f4bb3a", 15, 11, 28, 2.2);
      box(g, "#c98a16", 43, 10, 2, 4);
      line(g, "#f4bb3a", 2, 19, 12, 36, 12, 36, 20, 19, 20, 19, 11);
      for (const x of [23, 27, 31]) {
        box(g, "#ffe39a", x, 7, 2, 14);
        box(g, "#c98a16", x, 6, 2, 1.4);
      }
    },
  },
  mask: {
    sky: "#f3d3e2",
    colours: ["#8d2450", "#ffffff", "#3d1230", "#d9759f"],
    draw(g) {
      oval(g, "#d9759f", 33, 11, 9, 11, 0.2);
      oval(g, "#8d2450", 18, 14, 10, 12, -0.15);
      box(g, "#ffffff", 11, 10, 5, 2);
      box(g, "#ffffff", 20, 9, 5, 2);
      oval(g, "#ffffff", 18.5, 16, 5, 5, 0, 0, Math.PI);
      box(g, "#3d1230", 32, 8, 3, 2);
      box(g, "#3d1230", 37, 8, 3, 2);
      line(g, "#3d1230", 1.2, 32, 17, 35, 15, 38, 17);
    },
  },
  microphone: {
    sky: "#ffe1bd",
    colours: ["#e14b52", "#2f3654", "#8d97b8", "#ffffff"],
    draw(g) {
      oval(g, "#e14b52", 24, 12, 11.5);
      oval(g, "#8d97b8", 24, 8, 5);
      for (const y of [5, 8, 11]) box(g, "#2f3654", 19.4, y, 9.2, 1);
      box(g, "#2f3654", 20, 13, 8, 2);
      shape(g, "#2f3654", 21, 15, 27, 15, 25.5, 29, 22.5, 29);
    },
  },
  greenhouse: {
    sky: "#dcefd9",
    colours: ["#e8638f", "#f4bb3a", "#5b74d6", "#2f7d5b", "#ffffff"],
    draw(g) {
      for (const [x, y, colour] of [[8, 9, "#e8638f"], [19, 14, "#5b74d6"], [30, 8, "#e8638f"], [41, 13, "#5b74d6"]] as const) {
        box(g, "#2f7d5b", x - 0.5, y, 1.2, 30);
        for (let petal = 0; petal < 5; petal++) {
          const angle = (petal / 5) * 2 * Math.PI - Math.PI / 2;
          oval(g, colour, x + 3.4 * Math.cos(angle), y + 3.4 * Math.sin(angle), 2.5);
        }
        oval(g, "#f4bb3a", x, y, 1.8);
      }
    },
  },
  pool: {
    sky: "#18305e",
    colours: ["#fff0c9", "#2d62a8", "#5e97d3", "#ff8b66"],
    draw(g) {
      oval(g, "#fff0c9", 34, 8, 5.5);
      ground(g, "#2d62a8", 16);
      for (let y = 17; y < 27; y += 3) for (let x = -FAR + y; x < FAR; x += 9) box(g, "#5e97d3", x, y, 5, 1);
      for (const y of [16, 19, 22]) box(g, "#fff0c9", 31, y, 6, 1);
      oval(g, "#ff8b66", 14, 16, 2.4);
      line(g, "#ff8b66", 1.5, 16, 18, 22, 14, 25, 17);
    },
  },
  // The doors stand open, and the operator is in there.
  lift: {
    sky: "#f3c9a5",
    colours: ["#a14a20", "#5b2a16", "#ffe6a8", "#2f3654", "#d98e4f"],
    draw(g) {
      ground(g, "#d98e4f", 24);
      box(g, "#5b2a16", 11, 3, 26, 22);
      box(g, "#ffe6a8", 17, 6, 14, 19);
      box(g, "#a14a20", 12, 6, 5, 19);
      box(g, "#a14a20", 31, 6, 5, 19);
      oval(g, "#ffe6a8", 24, 4.5, 1.5);
      oval(g, "#a14a20", 24, 12, 2.6);
      box(g, "#2f3654", 21, 8.4, 6, 2);
      shape(g, "#2f3654", 21, 15, 27, 15, 28, 25, 20, 25);
      box(g, "#ffe6a8", 23.4, 16, 1.2, 1.2);
      box(g, "#ffe6a8", 23.4, 19, 1.2, 1.2);
    },
  },
  // One big seat, for a show about seats.
  seat: {
    sky: "#cfc6f1",
    colours: ["#4b3a8f", "#7a68c4", "#2a1f57", "#b3a6e4"],
    draw(g) {
      ground(g, "#b3a6e4", 23);
      box(g, "#4b3a8f", 16, 8, 16, 10);
      oval(g, "#4b3a8f", 24, 8, 8, 6);
      for (const x of [19.5, 23.5, 27.5]) box(g, "#7a68c4", x, 5, 1, 11);
      box(g, "#7a68c4", 15, 17, 18, 4);
      box(g, "#2a1f57", 12, 12, 3, 11);
      box(g, "#2a1f57", 33, 12, 3, 11);
      box(g, "#2a1f57", 17, 21, 3, 4);
      box(g, "#2a1f57", 28, 21, 3, 4);
    },
  },
  // A projector's reel and its light.
  reel: {
    sky: "#1d3b40",
    colours: ["#ffe9ad", "#f4bb3a", "#2c5d63", "#e8643f"],
    draw(g) {
      shape(g, "#2c5d63", 15, 13, FAR, -12, FAR, 38);
      shape(g, "#ffe9ad", 15, 13, FAR, 4, FAR, 22);
      oval(g, "#f4bb3a", 14, 13, 10);
      for (let hole = 0; hole < 5; hole++) {
        const angle = (hole / 5) * 2 * Math.PI - Math.PI / 2;
        oval(g, "#1d3b40", 14 + 5.8 * Math.cos(angle), 13 + 5.8 * Math.sin(angle), 2.3);
      }
      oval(g, "#e8643f", 14, 13, 1.6);
    },
  },
  note: {
    sky: "#f6d5e6",
    colours: ["#94306f", "#d9649f", "#f4bb3a", "#ffffff"],
    draw(g) {
      oval(g, "#ffffff", 24, 13, 12.5);
      shape(g, "#94306f", 17, 5, 34, 2, 34, 6.5, 17, 9.5);
      box(g, "#94306f", 17, 6, 2, 14);
      box(g, "#94306f", 32, 4, 2, 13);
      oval(g, "#d9649f", 15, 20, 4.4, 3.2, -0.3);
      oval(g, "#d9649f", 30, 17, 4.4, 3.2, -0.3);
      for (const x of [-40, -22, -6, 6, 42, 54, 70, 88]) oval(g, "#f4bb3a", x, 6 + (Math.abs(x) % 4) * 4, 1.6);
    },
  },
};
