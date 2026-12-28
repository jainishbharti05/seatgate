const EDGE = 4; // squares, which scanners need

/** Always black on white, because many scanners can't read the opposite. */
export function QrCode({ rows, label }: { rows: string[]; label: string }) {
  const size = rows.length + 2 * EDGE;
  const squares = rows
    .flatMap((row, y) => [...row.matchAll(/1+/g)].map((run) => `M${run.index} ${y}h${run[0].length}v1h-${run[0].length}z`))
    .join("");
  return (
    <svg className="qr" viewBox={`${-EDGE} ${-EDGE} ${size} ${size}`} role="img" aria-label={label} shapeRendering="crispEdges">
      <path fill="#fff" d={`M${-EDGE} ${-EDGE}h${size}v${size}h-${size}z`} />
      <path fill="#000" d={squares} />
    </svg>
  );
}
