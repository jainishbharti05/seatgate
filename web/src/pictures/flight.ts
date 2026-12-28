// The seats of a show's picture fly into the hall when someone chooses a time.
// The hall is on the next page, so the tab remembers where they started.
import { tabStorage } from "../lib/storage";
import { pictureOf, type Pictured } from "./colours";
import { HEIGHT, WIDTH } from "./drawings";
import { sampleSeats } from "./sampleSeats";
import { wantsCalm } from "./seatShape";

const KEY = "seatgate-flight";
const OLDEST_MS = 10_000; // after that, nobody remembers the picture
const MOST_SEATS = 600; // more would stutter

type Flight = { eventId: string; at: number; left: number; top: number; width: number; height: number; colours: string[] };

export function takeOff(eventId: string, picture: Element, show: Pictured) {
  const { left, top, width, height } = picture.getBoundingClientRect();
  const seats = sampleSeats(pictureOf(show), WIDTH, HEIGHT, 0.5);
  const colours = Array.from({ length: 60 }, (_, i) => seats[(i * 211) % seats.length]!);
  tabStorage.set(KEY, JSON.stringify({ eventId, at: Date.now(), left, top, width, height, colours } satisfies Flight));
}

/** Moves the seats from there to their places. Does nothing if nobody took off just now. */
export function land(eventId: string, hall: HTMLElement, seats: HTMLElement[]) {
  const from = tabStorage.getJson(KEY) as Flight | null;
  tabStorage.remove(KEY);
  if (!from || from.eventId !== eventId || Date.now() - from.at > OLDEST_MS || seats.length > MOST_SEATS || wantsCalm()) return;

  // A hall that scrolls would hide the seats until they are inside.
  if (hall.scrollWidth <= hall.clientWidth) hall.style.overflow = "visible";
  const places = seats.map((seat) => seat.getBoundingClientRect()); // all before the first change
  const flights = seats.map((seat, i) => {
    const place = places[i]!;
    // Spread over the picture without a pattern that anyone could see.
    const x = from.left + (((i * 53) % 120) / 120) * from.width - place.left;
    const y = from.top + (((i * 29) % 97) / 97) * from.height - place.top;
    return seat.animate(
      [{ transform: `translate(${x}px, ${y}px) scale(0.5)`, backgroundColor: from.colours[i % from.colours.length] }, { transform: "none" }],
      { duration: 900, delay: (i % 12) * 14 + (i / seats.length) * 260, easing: "cubic-bezier(.3,.9,.25,1)", fill: "backwards" },
    );
  });
  void Promise.allSettled(flights.map((flight) => flight.finished)).then(() => hall.style.removeProperty("overflow"));
}
