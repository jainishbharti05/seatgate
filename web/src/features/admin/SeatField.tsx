import { useEffect, useRef } from "react";
import type { Stats } from "../../api/types";
import { paintSeatField } from "../../pictures/seatField";
import { onThemeChange } from "../../theme/theme";

const MOST_COLUMNS = 40;
const MOST_ROWS = 13; // a larger hall is shown in proportion

/** How full the hall is, in seats. The numbers below it say the same. */
export function SeatField({ seats: { sold, held, available } }: { seats: Stats["seats"] }) {
  const all = sold + held + available;
  const columns = Math.max(1, Math.min(MOST_COLUMNS, all));
  const rows = Math.max(1, Math.min(MOST_ROWS, Math.ceil(all / columns)));
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const paint = () => paintSeatField(canvas.current!, [[sold, "--ink"], [held, "--half"], [available, "--lit"]], columns);
    const resized = new ResizeObserver(paint); // calls back at once, too
    resized.observe(canvas.current!);
    const stopTheme = onThemeChange(paint);
    return () => {
      resized.disconnect();
      stopTheme();
    };
  }, [sold, held, available, columns]);
  return <canvas ref={canvas} style={{ width: "100%", maxWidth: columns * 24, aspectRatio: `${columns} / ${rows}` }} aria-hidden="true" />;
}
