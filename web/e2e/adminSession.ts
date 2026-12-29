import { expect, type APIRequest, type BrowserContext } from "@playwright/test";

export type Cookies = Parameters<BrowserContext["addCookies"]>[0];

/**
 * Signs in once for many tests, because only 10 sign-ins a minute are allowed.
 * The password is the local one from deploy/compose.yaml.
 */
export async function adminCookies(requests: APIRequest, baseURL: string | undefined): Promise<Cookies> {
  const visitor = await requests.newContext({ baseURL });
  const answer = await visitor.post("/api/admin/session", { data: { username: "admin", password: "seatgate" } });
  expect(answer.status()).toBe(204);
  const { cookies } = await visitor.storageState();
  await visitor.dispose();
  return cookies;
}
