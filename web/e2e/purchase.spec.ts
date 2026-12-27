import { expect, test } from "@playwright/test";
import { deleteEvents, newEvent, seatIds } from "./database";

const FAKEPAY = "http://localhost:8090";

test.afterEach(deleteEvents);

// The card form comes next. Until then this pays at fakepay directly, as the
// form will do, and proves that nginx, the api, the worker and the webhooks
// work together.
test("a hold becomes a confirmed booking after the card is authorized", async ({ request }) => {
  const eventId = newEvent(300);
  await request.post("/api/session", { data: { email: `${crypto.randomUUID()}@example.com` } });
  const key = () => ({ "Idempotency-Key": crypto.randomUUID() });
  const held = await request.post(`/api/events/${eventId}/holds`, { data: { seat_ids: seatIds(eventId).slice(0, 2) }, headers: key() });
  expect(held.status()).toBe(201);
  const hold = `/api/holds/${(await held.json()).id}`;

  const checkout = await request.post(`${hold}/checkout`, { headers: key() });
  expect(checkout.status()).toBe(200);
  const { client_secret, amount_cents } = await checkout.json();
  expect(amount_cents).toBe(10_000);

  const pay = (card: string) =>
    request.post(`${FAKEPAY}/v1/payment_intents/${client_secret.split("_secret_")[0]}/confirm`, {
      form: { client_secret, payment_method: card },
    });
  expect((await pay("pm_card_visa_chargeDeclined")).status()).toBe(402);
  expect((await pay("pm_card_visa")).status()).toBe(200);

  // Without a webhook, the worker asks after 15 seconds and then every 30.
  await expect
    .poll(async () => (await (await request.get(hold)).json()).booking?.status, { timeout: 25_000 })
    .toBe("confirmed");
  const map = await (await request.get(`/api/events/${eventId}/seats`)).json();
  const states = map.sections[0].rows[0].seats.map((s: { state: string }) => s.state);
  expect(states.slice(0, 3)).toEqual(["sold", "sold", "available"]);
});
