import { useMemo } from "react";
import type { Seat, Section, Stats } from "../../../api/types";
import { money, price } from "../../../lib/money";
import { Hall } from "../Hall";
import { Figure, Figures } from "./Figure";
import styles from "./Sales.module.css";

/** As in the shop, a seat that is free has the colour of the show. */
const COLOURS: Record<Seat["state"], string> = { sold: "--ink", held: "--half", available: "--lit" };

/** What is sold, in numbers and as the hall itself. */
export function Sales({ stats, sections }: { stats: Stats; /** Missing until the seat map is loaded. */ sections?: Section[] }) {
  const { sold, held, available } = stats.seats;
  const hall = useMemo(() => sections?.map((section) => {
    const seats = section.rows.flatMap((row) => row.seats);
    const taken = seats.filter((seat) => seat.state === "sold").length;
    return {
      key: section.id,
      name: section.name,
      detail: `${price(section.price_cents)}, ${taken.toLocaleString("en-US")} of ${seats.length.toLocaleString("en-US")} sold`,
      rows: section.rows.map((row) => row.seats.map((seat) => COLOURS[seat.state])),
    };
  }), [sections]);

  return (
    <section className={styles.sales} aria-labelledby="sales">
      <h2 id="sales">Sales</h2>
      <Figures>
        <Figure name="Sold" value={sold} colour={COLOURS.sold} />
        <Figure name="Held" value={held} colour={COLOURS.held} />
        <Figure name="Available" value={available} colour={COLOURS.available} />
        <Figure name="Revenue" value={money(stats.revenue_cents)} />
      </Figures>
      {hall && <Hall sections={hall} mostHeight={520} />}
    </section>
  );
}
