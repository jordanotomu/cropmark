// Captures every state at desktop, tablet and phone width.
//
//   node shots.mjs <output folder> [name ...]
//
// It expects the servers that playwright.config.mjs starts; `make shots` runs
// them.
import { chromium } from "@playwright/test";
import { mkdirSync } from "node:fs";

const app = "http://127.0.0.1:8097";
const strict = "http://127.0.0.1:8096";
const site = "http://127.0.0.1:8098";

const [out = "shots", ...only] = process.argv.slice(2);
const sizes = { desktop: [1440, 900], tablet: [1024, 768], phone: [390, 844] };
const check = (path) => `${app}/?url=${encodeURIComponent(site + path)}`;

const states = {
  empty: app,
  good: check("/good"),
  narrow: check("/narrow"),
  summary: check("/summary"),
  square: check("/square"),
  banner: check("/banner"),
  two: check("/two"),
  nopicture: check("/nopicture"),
  gone: check("/gone"),
  notags: check("/notags"),
  bare: check("/bare"),
  long: check("/long"),
  unbroken: check("/unbroken"),
  broken: check("/blog/broken/"),
  forbidden: check("/forbidden"),
  blocked: `${strict}/?url=${encodeURIComponent("http://192.168.1.1/admin")}`,
  unknown: `${strict}/?url=no-such-site.invalid`,
  checking: check("/slow"),
  // The one live site, only when asked for by name.
  ...(only.includes("live") && { live: `${strict}/?url=https://jordanotomu.com` }),
};

mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ channel: process.env.CI ? undefined : "chrome" });
for (const [size, [width, height]] of Object.entries(sizes)) {
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: size === "phone" ? 2 : 1 });
  for (const [name, url] of Object.entries(states)) {
    if (only.length && !only.includes(name)) continue;
    const page = await context.newPage();
    page.on("console", (m) => { if (m.type() === "error") console.log(`${name} ${size}: ${m.text()}`); });
    page.on("pageerror", (e) => console.log(`${name} ${size}: ${e}`));
    if (name === "checking") {
      await page.goto(app);
      await page.getByLabel("Link to check").fill(`${site}/slow`);
      await page.getByRole("button", { name: "Check link" }).click();
    } else {
      await page.goto(url);
    }
    await page.evaluate(() => document.fonts.ready);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
    if (wide > 0) console.log(`${name} ${size}: scrolls sideways by ${wide}px`);
    await page.screenshot({ path: `${out}/${name}-${size}.png`, fullPage: true });
    await page.close();
  }
  await context.close();
}
await browser.close();
