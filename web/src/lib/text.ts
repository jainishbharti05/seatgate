/** "1 seat" or "3 seats". */
export function count(n: number, noun: string, plural = noun + "s"): string {
  return `${n} ${n === 1 ? noun : plural}`;
}

/** [5, 6, 7, 9] becomes "seats 5 to 7 and 9". The numbers have to be sorted. */
export function seatNumbers(numbers: number[]): string {
  const runs: number[][] = [];
  for (const n of numbers) {
    const run = runs.at(-1);
    if (run?.at(-1) === n - 1) run.push(n);
    else runs.push([n]);
  }
  const parts = runs.flatMap((run) => (run.length > 2 ? `${run[0]} to ${run.at(-1)}` : run.map(String)));
  const last = parts.pop();
  return `${numbers.length === 1 ? "seat" : "seats"} ${parts.length > 0 ? `${parts.join(", ")} and ${last}` : last}`;
}
