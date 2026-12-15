import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

const site = "http://127.0.0.1:8098";
const strict = "http://127.0.0.1:8096";
const check = (path) => `/?url=${encodeURIComponent(site + path)}`;
const phone = { width: 390, height: 844 };

// Every state, with the sentence it must lead with.
const states = {
  "/": null,
  "/good": "Nothing to fix. All six apps show your picture large.",
  "/narrow": "Your link works, but the picture is too narrow to show large.",
  "/summary": "Your link works, but X and Discord show the picture small.",
  "/square": "Your link works, but X, LinkedIn and Facebook cut off the top and bottom of the picture.",
  "/banner": "Your link works, but X, LinkedIn and Facebook cut off the sides of the picture.",
  "/two": "Your link works, but X cuts off the top and bottom of the picture.",
  "/nopicture": "Your link works, but there is no picture.",
  "/gone": "Your link works, but the picture does not load.",
  "/tiny": "Your link works, but apps cannot use the picture.",
  "/notags": "This page has no preview tags.",
  "/bare": "This page has no preview tags and no title.",
  "/long": "Your link works, but all six apps cut the title short.",
  "/unbroken": "Your link works, but all six apps cut the title short.",
  "/relative": "Your link works, but the picture’s address is incomplete.",
  "/description": "Your link looks right, but Facebook cuts the description short.",
  "/forbidden": "That site turned the check away with error 403.",
  "/file.jpg": "That link is a picture, not a page.",
};

const errors = new WeakMap();
test.beforeEach(({ page }) => {
  const seen = [];
  errors.set(page, seen);
  page.on("console", (m) => { if (m.type() === "error") seen.push(m.text()); });
  page.on("pageerror", (e) => seen.push(String(e)));
});

for (const [path, headline] of Object.entries(states)) {
  for (const size of ["desktop", "phone"]) {
    test(`${path} on a ${size}`, async ({ page }) => {
      if (size === "phone") await page.setViewportSize(phone);
      else await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(path === "/" ? "/" : check(path));
      if (headline) await expect(page.locator("h1")).toHaveText(headline);

      const axe = await new AxeBuilder({ page }).analyze();
      const serious = axe.violations.filter((v) => ["serious", "critical"].includes(v.impact));
      expect(serious.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(" ")}`)).toEqual([]);

      const sideways = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      expect(sideways).toBeLessThanOrEqual(0);
      expect(errors.get(page)).toEqual([]);
    });
  }
}

// internal/proof decides where text is cut by estimating widths. If its
// estimate were off, the browser would wrap onto more lines than the app has.
test("text the server cut fits the lines each card has", async ({ page }) => {
  const lines = { imessage: [2, 0], x: [1, 0], linkedin: [2, 0], facebook: [2, 2], slack: [2, 5], discord: [2, 6] };
  for (const path of ["/long", "/unbroken", "/description"]) {
    await page.goto(check(path));
    const found = await page.evaluate(() => Object.fromEntries([...document.querySelectorAll(".app")].map((app) => {
      const count = (nodes) => {
        const range = document.createRange();
        const bottoms = [];
        for (const n of nodes) {
          range.selectNodeContents(n);
          for (const r of range.getClientRects()) if (r.width > 0) bottoms.push(r.bottom);
        }
        bottoms.sort((a, b) => a - b);
        return bottoms.filter((b, i) => i === 0 || b - bottoms[i - 1] > 8).length;
      };
      const title = app.querySelector(".t") ?? app.querySelector(".tx b");
      const rest = [];
      let after = false;
      for (const n of app.querySelector(".tx")?.childNodes ?? []) {
        if (n === title) after = true;
        else if (after && n.nodeName !== "BR" && !n.classList?.contains("m")) rest.push(n);
      }
      return [app.dataset.app, [count([title]), count(rest)]];
    })));
    for (const [app, [title, desc]] of Object.entries(lines)) {
      expect(found[app][0], `${path} ${app} title`).toBeLessThanOrEqual(title);
      expect(found[app][1], `${path} ${app} description`).toBeLessThanOrEqual(desc);
    }
  }
});

test("pointing at an app shows its crop, and picking one keeps it", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(check("/summary"));
  const view = page.locator(".view:visible");
  await expect(view).toHaveCount(1);
  await expect(view).toHaveAttribute("data-apps", "x discord");
  await page.locator('.app[data-app="slack"]').hover();
  await expect(view).toHaveAttribute("data-apps", /slack/);
  await page.locator("h1").hover();
  await expect(view).toHaveAttribute("data-apps", "x discord");
  await page.getByLabel("Facebook").check();
  await expect(view).toHaveAttribute("data-apps", /facebook/);
});

test("a proof taller than the window can still be scrolled to its end", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 640 });
  await page.goto(check("/square"));
  await page.locator(".pick").scrollIntoViewIfNeeded();
  await expect(page.locator(".pick")).toBeInViewport({ ratio: 1 });
  await page.mouse.wheel(0, 5000);
  await expect(page.locator(".pick")).toBeInViewport({ ratio: 1 }); // and then it stays
});

test("the crop drawn on the proof is the crop on the card", async ({ page }) => {
  await page.goto(check("/narrow"));
  const keep = page.locator(".view:visible .keep");
  const drawn = await keep.evaluate((r) => ["x", "y", "width", "height"].map((a) => r.getAttribute(a)).join(" "));
  expect(drawn).toBe("0 224 575 575");
  for (const svg of await page.locator(".app .th").all()) await expect(svg).toHaveAttribute("viewBox", drawn);
});

test("a check from the keyboard alone", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("Tab"); // cropmark
  await page.keyboard.press("Tab"); // the link
  await page.keyboard.type(`${site}/summary`);
  await page.keyboard.press("Enter");
  await expect(page.locator("h1")).toHaveText(states["/summary"]);
  await expect(page.locator("h1")).toBeFocused();
  expect(page.url()).toContain("/?url=");
  await page.keyboard.press("Tab");
  await expect(page.locator(".pick input:checked")).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(page.locator(".view:visible")).toHaveAttribute("data-apps", /linkedin/);
  await page.keyboard.press("Tab");
  await expect(page.getByRole("button", { name: "Copy tags" })).toBeFocused();
});

test("while a check runs, and when it is replaced by another", async ({ page }) => {
  await page.goto("/");
  const link = page.getByLabel("Link to check");
  await link.fill(`${site}/slow`);
  await link.press("Enter");
  await expect(page.locator("h1")).toHaveText("Checking 127.0.0.1");
  await expect(page.getByRole("button", { name: "Checking" })).toBeVisible();
  await expect(page.getByRole("status")).toHaveText("Checking 127.0.0.1");
  await link.fill(`${site}/nopicture`);
  await link.press("Enter");
  await expect(page.locator("h1")).toHaveText(states["/nopicture"]);
  await page.waitForTimeout(4500); // the slow answer must not arrive late and take over
  await expect(page.locator("h1")).toHaveText(states["/nopicture"]);
});

test("back and forward", async ({ page }) => {
  await page.goto("/");
  const link = page.getByLabel("Link to check");
  await link.fill(`${site}/good`);
  await link.press("Enter");
  await expect(page.locator("h1")).toHaveText(states["/good"]);
  await page.goBack();
  await expect(page.locator("h1")).toHaveText("Paste a link to see its preview in six apps.");
  await expect(link).toHaveValue("");
  await page.goForward();
  await expect(page.locator("h1")).toHaveText(states["/good"]);
  await expect(link).toHaveValue(`${site}/good`);
});

test("copying the new tags", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(check("/narrow"));
  await page.getByRole("button", { name: "Copy tags" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  expect(copied).toBe(`<meta property="og:image" content="${site}/your-picture.jpg">\n<meta name="twitter:card" content="summary_large_image">\n`);
});

test("a refused link is explained and marked", async ({ page }) => {
  await page.goto(`${strict}/`);
  const link = page.getByLabel("Link to check");
  await link.fill("http://192.168.1.1/");
  await link.press("Enter");
  await expect(page.locator("h1")).toHaveText("That address is not on the public internet.");
  await expect(link).toHaveAttribute("aria-invalid", "true");
  const axe = await new AxeBuilder({ page }).analyze();
  expect(axe.violations.filter((v) => ["serious", "critical"].includes(v.impact))).toEqual([]);
});

test("cropmark itself is unreachable", async ({ page }) => {
  await page.goto("/");
  await page.route("**/?url=*", (route) => route.abort());
  await page.getByLabel("Link to check").fill("example.com");
  await page.getByRole("button", { name: "Check link" }).click();
  await expect(page.locator("h1")).toHaveText("The check did not finish.");
});

test.describe("without scripts", () => {
  test.use({ javaScriptEnabled: false });
  test("the form still works", async ({ page }) => {
    await page.goto("/");
    await page.getByLabel("Link to check").fill(`${site}/square`);
    await page.getByRole("button", { name: "Check link" }).click();
    await expect(page.locator("h1")).toHaveText(states["/square"]);
    await page.getByLabel("Slack").check();
    await expect(page.locator(".view:visible")).toHaveAttribute("data-apps", /slack/);
    await expect(page.getByRole("button", { name: "Copy tags" })).toHaveCount(0);
  });
});
