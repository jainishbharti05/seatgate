// A few people who go far too fast, and a system that has lost a part of itself.
// run.sh runs this once per STEP, and changes the system in between. Each step
// is one user who sends many requests at once and looks at all the answers.
import http from "k6/http";
import { check, sleep } from "k6";
import { Counter } from "k6/metrics";

const STEP = __ENV.STEP;
const EVENT = __ENV.EVENT_ID;
const API = "http://web/api";
const PAYMENTS = "http://fakepay:8090/v1/payment_intents";

// The first step signs everyone in, and the later ones read who that was.
const SAVED = "/results/people.json";
const PEOPLE = ["normal", "fast", "polite", "after", "withoutRedis", "crowd0", "crowd1", "crowd2", "crowd3", "crowd4"];
const saved = STEP === "fast" ? undefined : JSON.parse(open(SAVED));

const finished = new Counter("finished");

export const options = {
  batch: 200,
  batchPerHost: 200,
  // An error in this script skips the checks after it, so reaching the end counts.
  thresholds: { checks: ["rate==1"], finished: ["count==1"] },
};

const newKey = () => `limits-${Math.random().toString(36).slice(2)}`;

const request = (method, path, person, body) => ({
  method,
  url: API + path,
  body: body && JSON.stringify(body),
  params: {
    timeout: "20s",
    headers: {
      "Content-Type": "application/json",
      ...(person && { Cookie: `sg_session=${person.session}`, "X-Admission-Token": person.admission, "Idempotency-Key": newKey() }),
    },
  },
});

function send(...args) {
  const { method, url, body, params } = request(...args);
  return http.request(method, url, body, params);
}

const code = (res) => (res.status >= 400 ? res.json("error.code") : "");
const retryAfter = (res) => Number(res.headers["Retry-After"]);

/** The answers that refuse with this code and say for how long. */
const refusals = (answers, why) => answers.filter((r) => r.status === 429 && code(r) === why && retryAfter(r) >= 1);

/** True if some requests got through, some were refused, and nothing else happened. */
function limited(answers) {
  const refused = refusals(answers, "rate_limited").length;
  const passed = answers.filter((r) => r.status === 200).length;
  return refused > 0 && passed > 0 && refused + passed === answers.length;
}

export function setup() {
  if (saved) return saved;
  const people = {};
  for (const name of PEOPLE) {
    const res = send("POST", "/session", undefined, { email: `${name}-${EVENT}@example.com` });
    const person = { session: res.cookies.sg_session[0].value };
    person.admission = send("POST", `/events/${EVENT}/queue`, person).json("admission_token");
    people[name] = person;
  }
  const seats = send("GET", `/events/${EVENT}/seats`).json("sections.#.rows.#.seats.#.id").flat(2);
  return { people, seats };
}

/** Buys one seat the way the page does, and returns every answer on the way. */
function buy(person, seat) {
  const held = send("POST", `/events/${EVENT}/holds`, person, { seat_ids: [seat] });
  const answers = [held];
  if (held.status !== 201) return { answers };
  const checkout = send("POST", `/holds/${held.json("id")}/checkout`, person);
  answers.push(checkout);
  if (checkout.status !== 200) return { answers };
  const secret = checkout.json("client_secret");
  http.post(`${PAYMENTS}/${secret.split("_secret_")[0]}/confirm`, { payment_method: "pm_card_visa", client_secret: secret });
  for (let second = 0; second < 60; second++) {
    const now = send("GET", `/holds/${held.json("id")}`, person);
    answers.push(now);
    if (now.status === 200 && now.json("booking.status") === "confirmed") return { answers, confirmed: true };
    sleep(1);
  }
  return { answers };
}

const smooth = ({ answers, confirmed }) => confirmed && answers.every((r) => r.status < 400);
const many = (n, make) => http.batch(Array.from({ length: n }, (_, i) => make(i)));

const steps = {
  fast({ people, seats }) {
    check(buy(people.normal, seats[0]), { "Someone who buys at a normal pace is never refused": smooth });

    const account = many(100, () => request("GET", "/session", people.fast));
    check(account, { "An account that sends 100 requests at once gets 429 with Retry-After": limited });
    check(send("GET", "/session", people.polite), { "Another account at the same address isn't affected": (r) => r.status === 200 });
    sleep(retryAfter(refusals(account, "rate_limited")[0]));
    check(send("GET", "/session", people.fast), { "After Retry-After the account is served again": (r) => r.status === 200 });

    check(many(100, (i) => request("POST", "/session", undefined, { email: `bot-${i}-${EVENT}@example.com` })), {
      "An address that signs in 100 accounts at once gets 429": limited,
    });
    check(many(1000, () => request("GET", "/events")), { "An address that sends 1,000 requests at once gets 429": limited });
    sleep(15); // the limit for this address has to recover before the next step
  },

  // Postgres stands still.
  full({ people, seats }) {
    const answers = many(200, (i) => request("POST", `/events/${EVENT}/holds`, people[`crowd${i % 5}`], { seat_ids: [seats[100 + i]] }));
    const refused = refusals(answers, "over_capacity");
    check(refused, {
      "When Postgres hangs, bookings above the cap get 429 with Retry-After": (r) => r.length >= 40,
      "and at least 40 of them within half a second": (r) => r.filter((x) => x.timings.duration < 500).length >= 40,
    });
    const rest = answers.filter((r) => !refused.includes(r));
    check(rest, { "The others get 503 with Retry-After": (all) => all.every((r) => r.status === 503 && retryAfter(r) >= 1) });
  },

  // Postgres goes on.
  after({ people, seats }) {
    let bought = buy(people.after, seats[1]);
    for (let i = 0; i < 5 && bought.answers[0].status === 503; i++) {
      sleep(retryAfter(bought.answers[0]));
      bought = buy(people.after, seats[1]);
    }
    check(bought, { "When Postgres is back, people can buy again": smooth });
  },

  // Redis is stopped.
  "without-redis"({ people, seats }) {
    check(http.get("http://web/readyz"), { "Redis is really down": (r) => r.json("redis") === "down" });
    const bought = buy(people.withoutRedis, seats[2]);
    check(bought, {
      "Without Redis, someone with an admission token can still buy": smooth,
      "and no answer takes longer than a second": ({ answers }) => answers.every((r) => r.timings.duration < 1000),
    });
    check(many(200, () => request("GET", "/session", people.fast)), { "Without Redis, too many requests still get 429": limited });
    check(send("POST", `/events/${EVENT}/queue`, people.polite), {
      "Without Redis, the waiting room answers 503 with Retry-After": (r) => r.status === 503 && retryAfter(r) >= 1,
    });
  },
};

export default function (data) {
  steps[STEP](data);
  finished.add(1);
}

export function handleSummary(data) {
  const lines = data.root_group.checks.map((c) => `  ${c.fails === 0 ? "ok  " : "FAIL"}  ${c.name}\n`);
  if (!data.metrics.finished) lines.push("  FAIL  The step did not reach its end\n");
  return { stdout: lines.join(""), ...(STEP === "fast" && { [SAVED]: JSON.stringify(data.setup_data) }) };
}
