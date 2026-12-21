// Screenshots of every screen for design review (not a test).
//   node e2e/screenshots.mjs <out dir>
import { chromium } from "@playwright/test";

const out = process.argv[2] ?? "screenshots";
const base = process.env.E2E_BASE_URL ?? "http://localhost:3000";
const browser = await chromium.launch();
for (const scheme of ["dark", "light"]) {
  for (const [w, h] of [[1440, 900], [390, 844]]) {
    const ctx = await browser.newContext({ viewport: { width: w, height: h }, colorScheme: scheme });
    const page = await ctx.newPage();
    const tag = `${scheme}-${w}`;
    await page.goto(base + "/login");
    await page.screenshot({ path: `${out}/login-${tag}.png` });
    await page.getByLabel("Email").fill("demo@example.com");
    await page.getByLabel("Password").fill("demo-password");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await page.waitForURL("**/feeds");
    await page.waitForTimeout(1500);
    await page.screenshot({ path: `${out}/feeds-${tag}.png` });
    await page.getByRole("link", { name: /Test stream/ }).click();
    await page.getByText("Updating live").waitFor({ timeout: 15000 });
    await page.waitForTimeout(11000); // one heartbeat of live stats
    await page.screenshot({ path: `${out}/feed-${tag}.png`, fullPage: true });
    const row = page.locator("tbody tr").first();
    if (await row.count()) {
      await row.getByRole("button").click();
      await page.getByLabel("Advanced").check();
      await page.screenshot({ path: `${out}/panel-${tag}.png` });
    }
    await ctx.close();
  }
}
await browser.close();
console.log("saved to", out);
