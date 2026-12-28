// What the api sends and takes, as docs/openapi.yaml describes it.

export type User = { id: string; email: string };

export type Category = "movie" | "concert" | "comedy" | "theatre" | "sport";

export type Title = {
  id: string;
  name: string;
  category: Category;
  /** A drawing in pictures/drawings.ts. Empty means the one of the category. */
  artwork: string;
  /** Empty when there is only the drawing. */
  poster_url: string;
  /** Null when it isn't from TMDB. */
  tmdb_id: number | null;
  description: string;
  languages: string[];
  /** Null when not known. */
  duration_minutes: number | null;
  /** 0 means everyone, null not known. */
  min_age: number | null;
};

/** Roughly how much is sold, and up to 10 seconds old. */
export type Availability = "available" | "filling_fast" | "almost_full" | "sold_out";

export type Showtime = {
  event_id: string;
  starts_at: string;
  sale_starts_at: string;
  /** The cheapest seat. */
  from_cents: number;
  availability: Availability;
};

export type ListedShowtime = Showtime & { venue: string; city: string; time_zone: string };

/** A title in the list on the home page. */
export type ListedTitle = Title & { showtimes: ListedShowtime[] };

export type Venue = {
  id: string;
  name: string;
  city: string;
  address: string;
  time_zone: string;
  showtimes: Showtime[];
};

export type TitleWithVenues = Title & { venues: Venue[] };

/** One showtime of a title, with its own seats and waiting room. */
export type Event = {
  id: string;
  title_id: string;
  name: string;
  category: Category;
  artwork: string;
  poster_url: string;
  tmdb_id: number | null;
  venue: string;
  city: string;
  /** Of the venue. */
  time_zone: string;
  starts_at: string;
  /** Until then, an order can be cancelled. */
  cancel_until: string;
  sale_starts_at: string;
  /** How many people the waiting room lets in. */
  admit_per_minute: number;
  max_seats_per_hold: number;
  /** What one person can have in all of their orders together. */
  max_seats_per_user: number;
};

export type Seat = { id: number; number: number; state: "available" | "held" | "sold" };

export type Section = {
  id: number;
  name: string;
  price_cents: number;
  rows: { label: string; seats: Seat[] }[];
};

/** Pairs of a seat's id and its state, as the live seat map sends them. */
export type SeatStates = [seatId: number, state: Seat["state"]][];

export type SeatMap = { event_id: string; sections: Section[] };

export type Hold = {
  id: string;
  event_id: string;
  status: "active" | "paying" | "booked" | "released" | "expired";
  seat_ids: number[];
  total_cents: number;
  expires_at: string;
  /** From the moment the card is authorized. Only "confirmed" means sold. */
  booking?: { id: string; status: "pending_capture" | "confirmed" | "capture_failed" | "canceled" };
};

export type OrderedSeat = {
  id: number;
  section: string;
  row: string;
  number: number;
  /** Only in a single order, and only once it is confirmed. */
  ticket?: { code: string; /** Rows of squares, "1" for black. */ qr: string[] };
};

/** What the API calls a booking. */
export type Order = {
  id: string;
  status: "pending_capture" | "confirmed" | "capture_failed" | "canceled";
  event: Event;
  seats: OrderedSeat[];
  total_cents: number;
  created_at: string;
  /** Only when cancelled, like the refund. */
  canceled_at?: string;
  /** Missing if nothing was paid. */
  refund?: "pending" | "done";
};

export type QueueStatus =
  | { status: "admitted"; admission_token: string; admission_expires_at: string }
  | {
      status: "waiting";
      position: number;
      queue_length: number;
      /** Missing before the sale opens and while nobody is let in. */
      estimated_wait_seconds?: number;
      poll_after_ms: number;
      ticket: string;
    };

export type NewEvent = {
  /** Chosen here, so that sending the same event twice creates one. */
  id: string;
  name: string;
  category: Category;
  /** The next four are only used for a title that is new. */
  description: string;
  languages: string[];
  duration_minutes: number | null;
  min_age: number;
  venue: string;
  city: string;
  /** These two are only used for a venue that is new. */
  address: string;
  time_zone: string;
  starts_at: string;
  sale_starts_at: string;
  admit_per_minute: number;
  sections: { name: string; price_cents: number; rows: number; seats_per_row: number }[];
};

export type Stats = {
  /** Null while Redis is down, like admitted_active. */
  queue_length: number | null;
  admitted_active: number | null;
  admit_per_minute: number;
  seats: Record<Seat["state"], number>;
  revenue_cents: number;
};

/** What the gate says about a ticket. Only "admitted" lets someone in. */
export type ScanAnswer =
  | { result: "admitted" | "already_used"; seat: { section: string; row: string; number: number }; used_at: string }
  | { result: "other_event"; /** Where the ticket belongs. */ event: Event }
  | { result: "not_valid" };

export type Checkout = { client_secret: string; amount_cents: number; expires_at: string };
