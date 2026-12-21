// The monitor, end to end, on local Supabase with the seed loaded.
//   pnpm --filter web test:e2e
import { expect, test, type Page } from "@playwright/test";
import { randomBytes } from "node:crypto";

const FUNCTIONS = process.env.E2E_FUNCTIONS_URL ?? "http://127.0.0.1:54321/functions/v1";
// The seed's local-only dev agent (supabase/seed.sql). Not a secret.
const DEV_TOKEN = "sa_dev_local_only_0000000000000000000000000000";
const FEED = "00000000-0000-4000-8000-00000000d001";

async function signIn(page: Page, email = "demo@example.com", password = "demo-password") {
  await page.goto("/login");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await page.waitForURL("**/feeds");
}

/** Sends one cue as the agent would, through the real Edge Function. */
async function sendCue(eventId: number) {
  const uid = `e2e-${randomBytes(8).toString("hex")}`;
  const now = new Date();
  const splice = new Date(now.getTime() + 4000);
  const res = await fetch(`${FUNCTIONS}/agent-events`, {
    method: "POST",
    headers: { authorization: `Bearer ${DEV_TOKEN}`, "content-type": "application/json" },
    body: JSON.stringify({
      events: [{
        uid, feed_id: FEED, type: "cue", at: now.toISOString(), is_out: true,
        summary: `Ad break start, event ${eventId}, 30s`,
        cue: {
          pid: 496, received_at: now.toISOString(), command: "splice_insert", command_type: 5, crc_ok: true,
          pts_adjustment: 0, tier: 4095, splice_time_pts: 1234567, splice_time: splice.toISOString(),
          splice_insert: { event_id: eventId, cancel: false, out_of_network: true, program_splice: true, immediate: false,
            duration_seconds: 30, auto_return: true, unique_program_id: 1, avail_num: 1, avails_expected: 1 },
          raw_hex: "fc302500000000000000fff01405000000657feffe00546960fe005265c00001010300001e1310eb",
        },
      }],
    }),
  });
  expect(res.ok).toBe(true);
  expect((await res.json()).accepted).toBe(1);
  return uid;
}

test("signed-out visitors are sent to sign in", async ({ page }) => {
  await page.goto("/feeds/" + FEED);
  await expect(page).toHaveURL(/\/login\?next=/);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Every ad break");
});

test("demo user sees the demo feed and a new cue appears live within 2 s", async ({ page }) => {
  await signIn(page);
  await expect(page.getByRole("link", { name: /Test stream/ })).toBeVisible();
  await page.getByRole("link", { name: /Test stream/ }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Test stream" })).toBeVisible();
  await expect(page.getByText("Updating live")).toBeVisible({ timeout: 15_000 });

  const eventId = 900000 + Math.floor(Math.random() * 99999);
  const sentAt = Date.now();
  const uid = await sendCue(eventId);
  const row = page.locator(`tr[data-cue-uid="${uid}"]`);
  await expect(row).toBeVisible({ timeout: 5_000 });
  const latency = Date.now() - sentAt;
  console.log(`cue visible ${latency} ms after the agent sent it`);
  expect(latency).toBeLessThan(2_000);
  await expect(row).toContainText("Ad break started");
  await expect(row).toContainText("planned 0:30");

  // Details, then Advanced shows every field and the raw bytes.
  await row.getByRole("button").click();
  const panel = page.getByRole("complementary", { name: "Cue details" });
  await expect(panel).toContainText("Planned length");
  await expect(panel).toContainText("Checksum OK");
  await expect(page.getByTestId("raw-hex")).toHaveCount(0);
  await panel.getByLabel("Advanced").check();
  await expect(page.getByTestId("raw-hex")).toContainText("fc 30 25 00");
  await expect(panel).toContainText("splice_insert.event_id");
  await expect(panel).toContainText(String(eventId));
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
});

test("a new account creates its workspace and cannot see other workspaces' feeds", async ({ page }) => {
  const email = `e2e-${randomBytes(4).toString("hex")}@example.com`;
  await page.goto("/login");
  await page.getByRole("tab", { name: "Create account" }).click();
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill("e2e-password-123");
  await page.getByRole("button", { name: "Create account", exact: true }).click();
  await page.waitForURL("**/welcome");
  await page.getByLabel("Workspace name").fill("E2E Broadcasting");
  await page.getByRole("button", { name: "Create workspace" }).click();
  await page.waitForURL("**/feeds");
  await expect(page.getByText("No feeds yet")).toBeVisible();
  await expect(page.getByText("E2E Broadcasting")).toBeVisible();

  // The demo feed belongs to another workspace: RLS hides it. (The page
  // streams, so the not-found view arrives after a 200 status line.)
  await page.goto("/feeds/" + FEED);
  await expect(page.getByRole("heading", { level: 1, name: "Feed not found" })).toBeVisible();
  await expect(page.getByText("Test stream")).toHaveCount(0);
});
