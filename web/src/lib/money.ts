/** 12050 becomes "$120.50". Uses integers only, never a float for money. */
export function money(cents: number): string {
  const dollars = Math.trunc(cents / 100).toLocaleString("en-US");
  return `$${dollars}.${String(cents % 100).padStart(2, "0")}`;
}

/** The same, but 900 becomes "$9". For lists, where most prices are whole. */
export const price = (cents: number) => (cents % 100 === 0 ? money(cents).slice(0, -3) : money(cents));

/**
 * "120.50" becomes 12050, and what isn't an amount becomes undefined. The digits
 * are read as whole numbers, because 1.15 * 100 is not 115.
 */
export function parseMoney(text: string): number | undefined {
  const match = text.trim().match(/^\$?(\d+|\d{1,3}(?:,\d{3})+)(?:\.(\d{1,2}))?$/);
  if (!match) return undefined;
  return Number(match[1]!.replaceAll(",", "")) * 100 + Number((match[2] ?? "").padEnd(2, "0"));
}
