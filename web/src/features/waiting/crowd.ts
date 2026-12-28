import { paintSeatField } from "../../pictures/seatField";
import { onThemeChange } from "../../theme/theme";

/** How many people are before and after the visitor. */
type Crowd = { ahead: number; behind: number };

const canvas = document.getElementById("crowd") as HTMLCanvasElement;
let crowd: Crowd | undefined;

function paint() {
  const columns = canvas.clientWidth < 520 ? 32 : 60;
  paintSeatField(canvas, crowd ? [[crowd.ahead, "--lit"], [1, "--ink"], [crowd.behind, "--half"]] : [], columns);
}

/** Draws the line as seats, with the visitor among them. The text says the same in numbers. */
export function showCrowd(now: Crowd) {
  if (crowd?.ahead === now.ahead && crowd.behind === now.behind) return;
  crowd = now;
  paint();
}

new ResizeObserver(paint).observe(canvas); // calls back at once, too
onThemeChange(paint);
