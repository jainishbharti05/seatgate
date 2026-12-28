// What one shopper does. Each k6 user is one of them, behaves like the web app,
// and at the end writes one line about what it was told. api/cmd/loadtest
// compares those lines with Postgres and fakepay. spike.js, sale.js and cancel.js
// use this.
import http from "k6/http";
import { sleep } from "k6";
import { Counter, Rate, Trend } from "k6/metrics";

const SHOPPERS = Number(__ENV.SHOPPERS);
const EVENT = __ENV.EVENT_ID;
const API = "http://web/api";
const PAYMENTS = "http://fakepay:8090/v1/payment_intents";
// k6 can't read server-sent events. This program has the live seat map of each
// shopper open and says which seats it shows. See api/cmd/loadtest/pages.go.
const PAGE = `http://pages:9000/pages/${__VU}`;

const ARRIVE_WITHIN = 10; // seconds, like all times here
const PATIENCE = 60; // how long someone looks for seats
const WAIT_IN_LINE = 600; // how long someone stays in line
const CONFIRM_WITHIN = 120; // more than a payment can take
// Set by compare.sh, where a payment has 30 seconds: people who first have to
// find their phone and approve the card there. A third of them are too late.
const SLOW_PAYMENTS = __ENV.SLOW_PAYMENTS === "1";

// Set by run.sh for cancel.js: many buyers change their mind. When everything is
// sold out, the others wait for their seats instead of leaving.
const CANCEL = __ENV.SCENARIO === "cancel";

export const options = {
  scenarios: {
    shoppers: { executor: "per-vu-iterations", vus: SHOPPERS, iterations: 1, maxDuration: "15m" },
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
const waitedTime = new Trend("waited_ms", true);
const confirmTime = new Trend("confirm_ms", true);
const cancelTime = new Trend("cancel_ms", true);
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

/** Opens the event page: the seat map once, and from then on its live changes. */
function openPage() {
  call("GET", `/events/${EVENT}`, { read: false });
  call("GET", `/events/${EVENT}/seats`, { time: seatMapTime, read: false });
  http.put(PAGE);
}

const closePage = () => http.del(PAGE);

/** What the open page shows right now. */
function look() {
  const res = http.get(PAGE, { responseType: "text" });
  return res.status === 200 ? res.json() : { free: [], sold_out: false };
}

/** 1 to 4 seats next to each other, mostly among the best ones, as everyone does. */
function pickSeats({ free }) {
  const count = Math.ceil(Math.random() * 4);
  const start = Math.floor(Math.random() ** 3 * Math.max(1, free.length - count + 1));
  sleep(between(1, 3)); // choosing
  return free.slice(start, start + count);
}

/**
 * Goes through the waiting room. Those who have to wait are on the waiting
 * page, which doesn't show any seats, and come back to the event page.
 */
function enter() {
  const start = Date.now();
  let res = persist("POST", `/events/${EVENT}/queue`, { time: queueTime });
  let waited = false;
  while (res.status === 200 && Date.now() < start + WAIT_IN_LINE * 1000) {
    const status = res.json();
    if (status.status === "admitted") {
      if (waited) {
        waitedTime.add(Date.now() - start);
        openPage();
      }
      return { admission: status.admission_token, waited, admitted_until: status.admission_expires_at };
    }
    if (!waited) closePage();
    waited = true;
    sleep(status.poll_after_ms / 1000);
    res = persist("GET", `/events/${EVENT}/queue`, { time: queueTime });
  }
  return { waited };
}

function findHold(admission, chosen) {
  const giveUpAt = Date.now() + PATIENCE * 1000;
  while (Date.now() < giveUpAt) {
    const page = look();
    if (page.sold_out && !CANCEL) return { outcome: "sold_out" };
    // The page drops seats from the choice as soon as someone else has them.
    const seats = chosen.filter((id) => page.free.includes(id));
    chosen = [];
    if (seats.length === 0) {
      if (page.free.length === 0) sleep(1);
      else chosen = pickSeats(page);
      continue;
    }
    const res = persist("POST", `/events/${EVENT}/holds`, { body: { seat_ids: seats }, key: newKey("hold"), admission, time: holdTime });
    if (res.status === 201) return { hold: res.json() };
    if (res.status === 403) return { outcome: "admission_refused" };
    if (res.status === 409) seatsUnavailable.add(1);
    else sleep(2);
  }
  return { outcome: "found_no_seats" };
}

function walkAway(hold) {
  // The timer has to do the rest. Looking again one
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
    if (SLOW_PAYMENTS && card === 1) sleep(between(15, 45));
    else sleep(between(2, 6)); // typing the card number
    const form = { payment_method: "pm_card_visa", client_secret: secret };
    const { status } = http.post(`${PAYMENTS}/${intent}/confirm`, form);
    if (status === 400) return { outcome: "hold_ended" }; // canceled in the meantime
    paid = status === 200;
  }
  if (!paid) return { outcome: "every_card_declined" };

  const start = Date.now();
  while (Date.now() < start + CONFIRM_WITHIN * 1000) {
    const res = call("GET", `/holds/${hold.id}`);
    if (res.status === 200) {
      const now = res.json();
      if (now.booking && now.booking.status === "confirmed") {
        confirmTime.add(Date.now() - start);
        const bought = { hold_id: hold.id, seat_ids: now.seat_ids, owned_from: new Date().toISOString() };
        if (CANCEL && Math.random() < 0.4) return changeMind(now.booking.id, bought);
        return { outcome: "confirmed", ...bought };
      }
      // The card was accepted, and still there are no seats. The money is
      // never taken in either case.
      if (now.status === "expired") return { outcome: "paid_too_late" };
      if (now.status === "released") return { outcome: "seat_already_sold" };
    }
    sleep(1);
  }
  return { outcome: "never_confirmed" };
}

/** Clicks "cancel" twice at almost the same moment, as impatient people do. */
function changeMind(booking, bought) {
  sleep(between(1, 5));
  const asked = new Date().toISOString();
  const request = { method: "POST", url: `${API}/bookings/${booking}/cancel`, params: { responseType: "text", timeout: "20s", tags: { name: "/bookings/ID/cancel" } } };
  for (const res of http.batch([request, request])) {
    serverErrors.add(unanswered(res));
    cancelTime.add(res.timings.duration);
    if (res.status !== 200 || res.json().status !== "canceled") {
      return { ...bought, outcome: `cancel_answered_${res.status}` };
    }
  }
  return { ...bought, outcome: "booking_canceled", owned_until: asked };
}

function shop() {
  sleep(between(0, ARRIVE_WITHIN));
  openPage();
  const chosen = pickSeats(look());
  const email = `shopper-${__VU}-${EVENT}@example.com`;
  const signIn = persist("POST", "/session", { body: { email }, time: signInTime, read: false });
  if (signIn.status !== 200) return { outcome: "could_not_sign_in" };

  const { admission, ...entry } = enter();
  if (!admission) return { outcome: "never_admitted", ...entry };
  return { ...entry, ...buy(admission, chosen) };
}

function buy(admission, chosen) {
  const found = findHold(admission, chosen);
  if (!found.hold) return found;
  const choice = Math.random();
  if (choice < 0.15) {
    closePage();
    return walkAway(found.hold);
  }
  sleep(between(1, 4)); // checking the price
  if (choice < 0.25) {
    const released = persist("DELETE", `/holds/${found.hold.id}`, { read: false });
    return { outcome: released.status === 204 ? "canceled" : `cancel_answered_${released.status}` };
  }
  return pay(found.hold);
}

export default function () {
  const told = shop();
  closePage();
  // Goes to shoppers.jsonl, see run.sh. An error in this script writes no such
  // line, and the check then misses a shopper.
  console.log(JSON.stringify({ shopper: __VU, ...told }));
}

export const handleSummary = (data) => ({ "/results/summary.json": JSON.stringify(data) });
