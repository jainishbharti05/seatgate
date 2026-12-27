// Everyone arrives within 10 seconds and nothing holds them back. The event
// admits 100,000 people a minute, so the waiting room lets everyone in. Each k6 user
// is one shopper who does what the web app would do, and at the end writes one
// line about what it was told. api/cmd/loadtest compares those lines with
// Postgres and fakepay.
import http from "k6/http";
import { sleep } from "k6";
import { Counter, Rate, Trend } from "k6/metrics";

const SHOPPERS = Number(__ENV.SHOPPERS);
const EVENT = __ENV.EVENT_ID;
const API = "http://web/api";
const PAYMENTS = "http://fakepay:8090/v1/payment_intents";

const ARRIVE_WITHIN = 10; // seconds, like all times here
const REFRESH = 2; // how often the web app loads the seat map
const PATIENCE = 60; // how long someone looks for seats
const CONFIRM_WITHIN = 120; // more than a payment can take

export const options = {
  scenarios: {
    spike: { executor: "per-vu-iterations", vus: SHOPPERS, iterations: 1, maxDuration: "5m" },
  },
  summaryTrendStats: ["med", "p(95)", "p(99)", "max", "count"],
  // Bodies are kept only where the script reads them, which saves memory.
  discardResponseBodies: true,
};

const seatMapTime = new Trend("seat_map_ms", true);
const signInTime = new Trend("sign_in_ms", true);
const queueTime = new Trend("queue_ms", true);
const holdTime = new Trend("hold_ms", true);
const checkoutTime = new Trend("checkout_ms", true);
const confirmTime = new Trend("confirm_ms", true);
const serverErrors = new Rate("server_errors");
const seatsUnavailable = new Counter("seats_unavailable");

const between = (min, max) => min + Math.random() * (max - min);
const unanswered = (res) => res.status === 0 || res.status >= 500;

function call(method, path, { body, key, admission, time, read = true } = {}) {
  const headers = { "Accept-Encoding": "gzip", "Content-Type": "application/json" };
  if (key) headers["Idempotency-Key"] = key;
  if (admission) headers["X-Admission-Token"] = admission;
  const res = http.request(method, API + path, body && JSON.stringify(body), {
    headers,
    responseType: read ? "text" : "none",
    timeout: "20s",
    tags: { name: path.replace(/[0-9a-f-]{36}/g, "ID") },
  });
  serverErrors.add(unanswered(res));
  if (time) time.add(res.timings.duration);
  return res;
}

/** Sends a request until the server answers it, always with the same key. */
function persist(method, path, options) {
  for (let attempt = 1; ; attempt++) {
    const res = call(method, path, options);
    if (!unanswered(res) || attempt === 5) return res;
    sleep(between(1, 3));
  }
}

const newKey = (what) => `${what}-${__VU}-${Math.random().toString(36).slice(2)}`;

/** Goes through the waiting room and returns the admission token. */
function enter() {
  const giveUpAt = Date.now() + PATIENCE * 1000;
  let res = persist("POST", `/events/${EVENT}/queue`, { time: queueTime });
  while (res.status === 200 && Date.now() < giveUpAt) {
    const status = res.json();
    if (status.status === "admitted") return status.admission_token;
    sleep(status.poll_after_ms / 1000);
    res = persist("GET", `/events/${EVENT}/queue`, { time: queueTime });
  }
}

/** Waits like a person with the page open, which keeps loading the seat map. */
function wait(seconds) {
  const end = Date.now() + seconds * 1000;
  for (let left = seconds; left > 0; left = (end - Date.now()) / 1000) {
    sleep(Math.min(left, REFRESH));
    if (left > REFRESH) call("GET", `/events/${EVENT}/seats`, { time: seatMapTime, read: false });
  }
}

/** 1 to 4 seats next to each other, mostly among the best ones, as everyone does. */
function pickSeats() {
  const res = call("GET", `/events/${EVENT}/seats`, { time: seatMapTime });
  if (res.status !== 200) return { seats: [], soldOut: false };
  const all = res.json().sections.flatMap((s) => s.rows.flatMap((r) => r.seats));
  const free = all.filter((s) => s.state === "available").map((s) => s.id);
  const count = Math.ceil(Math.random() * 4);
  const start = Math.floor(Math.random() ** 3 * Math.max(1, free.length - count + 1));
  return { seats: free.slice(start, start + count), soldOut: all.every((s) => s.state === "sold") };
}

function findHold(admission) {
  const giveUpAt = Date.now() + PATIENCE * 1000;
  while (Date.now() < giveUpAt) {
    const { seats, soldOut } = pickSeats();
    if (soldOut) return { outcome: "sold_out" };
    if (seats.length === 0) {
      sleep(REFRESH);
      continue;
    }
    sleep(between(1, 3)); // choosing
    const res = persist("POST", `/events/${EVENT}/holds`, { body: { seat_ids: seats }, key: newKey("hold"), admission, time: holdTime });
    if (res.status === 201) return { hold: res.json() };
    if (res.status === 403) return { outcome: "admission_refused" };
    if (res.status === 409) seatsUnavailable.add(1);
    else sleep(REFRESH);
  }
  return { outcome: "found_no_seats" };
}

function walkAway(hold) {
  // The page is closed, and the timer has to do the rest. Looking again one
  // second after the end is only for the test.
  sleep(Math.max(0, (Date.parse(hold.expires_at) - Date.now()) / 1000) + 1);
  const res = persist("GET", `/holds/${hold.id}`);
  return { outcome: "walked_away", late: res.status !== 200 || res.json().status !== "expired" };
}

function pay(hold) {
  const checkout = persist("POST", `/holds/${hold.id}/checkout`, { key: newKey("checkout"), time: checkoutTime });
  if (checkout.status === 410) return { outcome: "hold_ended" };
  if (checkout.status !== 200) return { outcome: `checkout_answered_${checkout.status}` };
  const { client_secret: secret } = checkout.json();
  const intent = secret.split("_secret_")[0];

  // Some cards are declined, and then the shopper tries another one.
  let paid = false;
  for (let card = 1; card <= 4 && !paid; card++) {
    wait(between(2, 6)); // typing the card number
    const form = { payment_method: "pm_card_visa", client_secret: secret };
    paid = http.post(`${PAYMENTS}/${intent}/confirm`, form).status === 200;
  }
  if (!paid) return { outcome: "every_card_declined" };

  const start = Date.now();
  while (Date.now() < start + CONFIRM_WITHIN * 1000) {
    const res = call("GET", `/holds/${hold.id}`);
    if (res.status === 200) {
      const now = res.json();
      if (now.booking && now.booking.status === "confirmed") {
        confirmTime.add(Date.now() - start);
        return { outcome: "confirmed", hold_id: hold.id, seat_ids: now.seat_ids };
      }
      if (now.status === "expired") return { outcome: "hold_ended" };
    }
    sleep(1);
  }
  return { outcome: "never_confirmed" };
}

function shop() {
  sleep(between(0, ARRIVE_WITHIN));
  call("GET", `/events/${EVENT}`, { read: false });
  const email = `shopper-${__VU}-${EVENT}@example.com`;
  const signIn = persist("POST", "/session", { body: { email }, time: signInTime, read: false });
  if (signIn.status !== 200) return { outcome: "could_not_sign_in" };

  const admission = enter();
  if (!admission) return { outcome: "never_admitted" };
  const found = findHold(admission);
  if (!found.hold) return found;
  const choice = Math.random();
  if (choice < 0.15) return walkAway(found.hold);
  wait(between(1, 4)); // checking the price
  if (choice < 0.25) {
    const released = persist("DELETE", `/holds/${found.hold.id}`, { read: false });
    return { outcome: released.status === 204 ? "canceled" : `cancel_answered_${released.status}` };
  }
  return pay(found.hold);
}

export default function () {
  // Goes to shoppers.jsonl, see run.sh. An error in this script writes no such
  // line, and the check then misses a shopper.
  console.log(JSON.stringify({ shopper: __VU, ...shop() }));
}

export const handleSummary = (data) => ({ "/results/summary.json": JSON.stringify(data) });
