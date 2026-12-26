const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { save, stored, showSetup } = require("./setup-page");
const { until, postTo, restartThrough } = require("./slack-page");

// What leads to the Setup page and on from it, chromium, a 390x844 touch phone
// beside a desktop: the ring of the status line (setup_ring.gohtml over
// dc-setup-ring, GET /setup/ring), the Cockpit sheet's Setup row, the line on an
// item's settings (setup_way.gohtml over dc-setup-way, GET /setup/way/<id>), and
// what an update adds: the ring, the dots and one notification, and the one for
// the last item done (setup.Service.Meet). An update is played by taking items out of
// setup-known-items and setup-hidden-items in the instance's settings.json
// before a restart.
//
// Done is for good, so it needs a fresh instance without a project, of the
// shape of setup.js: tests/e2e/fakes first on PATH, started so the fake claude
// may restart it (RESTART_CHAT), its state directory mounted (STATE_DIR).
// SHOTS_DIR takes a picture per state.

const STATE = process.env.STATE_DIR || "/state";
const SHOTS = process.env.SHOTS_DIR || "";
const SETTINGS = path.join(STATE, "settings.json");
const COCKPIT = '.dc-tabbar button[data-ctx-area="cockpit"]';
const SHEET = "dc-ctx-sheet:not([hidden])";
const RING = ".dc-status dc-setup-ring";
const ROW = `${SHEET} [data-cockpit-section=settings] a[href="/setup"]`;
const WAY = "dc-setup-way";

const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, `guide-${name}.png`) }) : null);
const settings = () => (fs.existsSync(SETTINGS) ? JSON.parse(fs.readFileSync(SETTINGS, "utf8")) : {});
const known = () => settings()["setup-known-items"];
const forget = (...ids) => {
  const all = settings();
  for (const key of ["setup-known-items", "setup-hidden-items"]) all[key] = (all[key] || "").split(",").filter((id) => !ids.includes(id)).join(",");
  fs.writeFileSync(`${SETTINGS}.e2e`, JSON.stringify(all));
  fs.renameSync(`${SETTINGS}.e2e`, SETTINGS);
};

const news = (page) => page.evaluate(async () => (await (await fetch("/notifications", { headers: { Accept: "application/json" } })).json()).notifications.filter((n) => n.targetId === "setup"));
const mark = (page) => page.evaluate(() => { window.__dcSamePage = true; });
const same = (page) => page.evaluate(() => window.__dcSamePage === true);
const makeToken = (page, name) => postTo(page, `${BASE}/settings/browser`, { form: "new-token", name });

async function open(page, where) {
  await page.goto(`${BASE}${where}`, { waitUntil: "domcontentloaded" });
  const missing = await L.waitUpgraded(page, ["dc-notifications", "dc-setup-ring"]);
  assert(!missing.length, `not upgraded: ${missing}`);
}

const readRing = (page) => page.evaluate((sel) => {
  const ring = document.querySelector(sel);
  const menu = ring.querySelector("[data-setup-ring-menu]");
  const box = menu.getBoundingClientRect();
  return {
    seen: ring.getBoundingClientRect().width > 0 && getComputedStyle(ring).display !== "none",
    count: ring.querySelector("[data-setup-ring-count]").textContent.trim(),
    items: [...menu.querySelectorAll("[data-setup-ring-item]")].map((a) => a.dataset.setupRingItem).join(" "),
    rows: [...menu.querySelectorAll("a, button")].map((row) => row.textContent.trim()).join(", "),
    open: menu.classList.contains("show") && box.width > 0,
    inside: box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight,
    reached: menu.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2)),
  };
}, RING);

// readWay answers the line, null where none is seen: its state and words,
// whether it stands between the head and the scrolling body without lying over
// either, and the place that is marked.
const readWay = (page) => page.evaluate((sel) => {
  const way = document.querySelector(sel);
  if (!way || !way.getBoundingClientRect().height) return null;
  const box = way.getBoundingClientRect();
  const body = document.querySelector(".dc-work-body").getBoundingClientRect();
  const text = way.querySelector('[role="status"]');
  return {
    item: way.getAttribute("item"),
    state: way.dataset.setupWay,
    text: text.textContent.trim(),
    cut: text.scrollWidth > text.clientWidth + 1,
    next: way.querySelector(".btn-primary")?.getAttribute("aria-label") || "",
    slim: box.height <= 44,
    apart: box.bottom <= body.top + 0.5 && box.top >= document.querySelector(".dc-work-head").getBoundingClientRect().bottom - 0.5,
    wide: document.documentElement.scrollWidth > innerWidth,
    marked: [...document.querySelectorAll(".dc-flash")].map((el) => el.id).join(" "),
  };
}, WAY);

const wayReads = (page, what, want) => until(what, async () => {
  const way = await readWay(page);
  return want(way) && (way || true);
}, 10000);

async function openSheet(phone) {
  await phone.tap(COCKPIT);
  await phone.waitForSelector(ROW);
  await sleep(300);
}

L.runFeature("setup-guide", async ({ page, run, mobilePage }) => {
  const phone = await mobilePage();
  for (const one of [page, phone]) one.setDefaultTimeout(10000);
  assert((await stored(page)).every(([, state]) => state === "open"), "this instance has done items already, it needs a fresh one");
  await showSetup(page);
  const made = await postTo(page, "/assistants/new", { form: "new", coder: "claude" });
  const assistant = JSON.parse(made.text).id;
  const restart = async () => {
    await restartThrough(page, assistant);
    await until("the list met after the restart", () => ["messengers", "push", "browser-extension", "forge"].every((id) => known().split(",").includes(id)), 30000);
  };
  try {
    await run("the first start announces nothing, the ring stands at 0 of 4", async () => {
      await until("the first list met", () => known() === "messengers,push,browser-extension,forge", 20000);
      await open(page, "/projects");
      assert(!(await news(page)).length, "the first start announced something");
      const ring = await readRing(page);
      assert(ring.seen && ring.count === "0 of 4 done" && ring.items === "messengers push browser-extension forge", `the ring reads ${JSON.stringify(ring)}`);
    });

    await run("the ring's menu by keyboard: the open items, then Open Setup, nothing else, above the status line", async () => {
      await open(page, "/docs");
      await page.focus(`${RING} [data-setup-ring]`);
      await page.keyboard.press("Enter");
      const ring = await until("the menu", async () => { const r = await readRing(page); return r.open && r; }, 5000);
      assert(ring.inside && ring.reached && ring.rows === "Messengers, Push notifications, Browser extension, Forge token, Open Setup", `the menu reads ${JSON.stringify(ring)}`);
      await shot(page, "menu-desktop");
      await page.keyboard.press("ArrowDown");
      await page.keyboard.press("Enter");
      await page.waitForURL(/\/settings\//);
      const way = await wayReads(page, "the line", (w) => w);
      assert(way.item === "push" || way.item === "messengers", `the menu led to ${JSON.stringify(way)}`);
      await page.click(`${RING} [data-setup-ring]`);
      await page.click(`${RING} [data-setup-ring-page]`);
      await page.waitForURL(`${BASE}/setup`);
    });

    await run("on the phone the Setup row of the Cockpit sheet wears the dot and leads to Setup", async () => {
      await open(phone, "/docs");
      assert(!(await readRing(phone)).seen, "the status line's ring shows on a phone");
      await openSheet(phone);
      assert(await phone.locator(`${ROW} [data-setup-dot]`).isVisible(), "the Setup row has no dot");
      await shot(phone, "sheet-phone");
      await phone.tap(ROW);
      await phone.waitForURL(`${BASE}/setup`);
      assert(await phone.locator(SHEET).count() === 0, "the sheet stays over Setup");
    });

    await run("Set up marks the place and shows the line, slim and over nothing, for every item", async () => {
      for (const [id, name, spot] of [["messengers", "Messengers", "settings-messengers"], ["push", "Push notifications", "settings-webpush"], ["browser-extension", "Browser extension", "settings-browser-extension"], ["forge", "Forge token", "settings-forge-hosts"]]) {
        await open(phone, "/setup");
        await phone.tap(`[data-setup-item="${id}"] [data-setup-open]`);
        const way = await wayReads(phone, `the line of ${id}`, (w) => w?.item === id && w.marked);
        assert(way.state === "open" && way.text === name && way.slim && way.apart && !way.wide && !way.cut && !way.next, `the line reads ${JSON.stringify(way)}`);
        assert(way.marked === spot, `${id} marks "${way.marked}"`);
        await phone.waitForURL((url) => url.hash === `#${spot}` && url.search === "");
        await shot(phone, `way-${id}`);
        await until("the mark gone", async () => !(await readWay(phone)).marked, 4000);
      }
    });

    await run("the messengers' line stands on both tabs, a switch marks nothing, the sentence above stays in view", async () => {
      await open(phone, "/setup");
      await phone.tap('[data-setup-item="messengers"] [data-setup-open]');
      await wayReads(phone, "the mark on slack", (w) => w?.marked === "settings-messengers");
      await until("the mark gone", async () => !(await readWay(phone)).marked, 4000);
      for (const bot of ["slack", "telegram"]) {
        await phone.waitForURL((url) => url.pathname === `/settings/messengers/${bot}`);
        await sleep(400);
        const way = await readWay(phone);
        assert(way?.item === "messengers" && way.state === "open" && !way.marked && way.apart && !way.wide, `on ${bot} the line reads ${JSON.stringify(way)}`);
        const said = await phone.$eval(".dc-narrow > .text-secondary", (el) => el.getBoundingClientRect().top >= el.closest(".dc-work-body").getBoundingClientRect().top);
        assert(said, `the sentence on what ${bot} is for is scrolled away`);
        await phone.tap(`[data-messenger-sections] a[href$="/${bot === "slack" ? "telegram" : "slack"}"]`);
      }
    });

    await run("every settings page of an item has its line, also below it and without Setup before, a field stays free, other pages have none", async () => {
      for (const [where, item] of [["/settings/notifications", "push"], ["/settings/browser", "browser-extension"], ["/settings/forges", "forge"], ["/settings/forges/new", "forge"]]) {
        await open(phone, where);
        await L.waitUpgraded(phone, [WAY]);
        const way = await readWay(phone);
        assert(way?.item === item && way.state === "open" && !way.marked, `the line on ${where} reads ${JSON.stringify(way)}`);
      }
      await phone.setViewportSize({ width: 390, height: 430 });
      const free = await phone.evaluate(() => {
        const field = document.querySelector('.dc-work-body input[type="url"], .dc-work-body input[type="text"], .dc-work-body input:not([type])');
        field.focus();
        field.scrollIntoView({ block: "nearest" });
        const box = field.getBoundingClientRect();
        return document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2) === field;
      });
      await phone.setViewportSize({ width: 390, height: 844 });
      assert(free, "a field is covered with the keyboard up");
      for (const where of ["/setup", "/settings/approvals", "/settings/backup", "/docs"]) {
        await open(phone, where);
        assert(await phone.locator(WAY).count() === 0, `${where} carries a line`);
      }
    });

    await run("the moment the item works the line says so and leads on, an open menu stays open", async () => {
      await open(phone, "/setup");
      await phone.tap('[data-setup-item="browser-extension"] [data-setup-open]');
      await wayReads(phone, "the line", (w) => w?.item === "browser-extension");
      await mark(phone);
      await open(page, "/docs");
      await page.click(`${RING} [data-setup-ring]`);
      await until("the menu", async () => (await readRing(page)).open, 5000);
      await makeToken(phone, "Guide e2e");
      const way = await wayReads(phone, "the line done", (w) => w?.state === "done");
      assert(way.text === "Done: Browser extension" && way.next === "Next: Forge token" && way.slim && way.apart && !way.wide && !way.cut && (await same(phone)), `the line reads ${JSON.stringify(way)}`);
      await shot(phone, "way-done");
      const ring = await until("the ring moved", async () => { const r = await readRing(page); return r.count === "1 of 4 done" && r; }, 8000);
      assert(ring.open && ring.items === "messengers push forge", `the open menu reads ${JSON.stringify(ring)}`);
      await phone.tap(`${WAY} .btn-primary`);
      const next = await wayReads(phone, "the next item", (w) => w?.item === "forge" && w.marked);
      assert(next.state === "open" && next.marked === "settings-forge-hosts", `the next line reads ${JSON.stringify(next)}`);
      await phone.tap(`${WAY} a[href="/setup"]`);
      await phone.waitForURL(`${BASE}/setup`);
      await open(phone, "/settings/browser");
      const again = await readWay(phone);
      assert(again?.state === "done" && again.next === "Next: Forge token" && !again.marked, `opened again the line reads ${JSON.stringify(again)}`);
    });

    await run("an item hidden or shown elsewhere changes the line without a reload", async () => {
      await mark(phone);
      await save(page, { form: "hide", id: "forge" });
      await wayReads(phone, "the next item moved on", (w) => w?.next === "Next: Messengers");
      assert(await same(phone), "the phone reloaded");
      await save(page, { form: "show", id: "forge" });
      await open(phone, "/settings/forges");
      await L.waitUpgraded(phone, [WAY]);
      await mark(phone);
      await save(page, { form: "hide", id: "forge" });
      await wayReads(phone, "the hidden item's line gone", (w) => !w);
      await save(page, { form: "show", id: "forge" });
      await wayReads(phone, "the line back", (w) => w?.item === "forge" && w.state === "open");
      assert(await same(phone), "the phone reloaded");
    });

    await run("with the open items hidden the ring and the dots go on both devices, and come back", async () => {
      await open(phone, "/projects");
      await openSheet(phone);
      await open(page, "/projects");
      for (const id of ["messengers", "push", "forge"]) await save(page, { form: "hide", id });
      await until("the ring gone", async () => !(await readRing(page)).seen, 8000);
      await until("the row's dot gone", async () => !(await phone.locator(`${ROW} [data-setup-dot]`).isVisible()), 8000);
      assert(await page.locator("[data-setup-dot]:visible").count() === 0, "a dot stays");
      assert((await stored(page)).map((one) => one.join("=")).join(" ") === "messengers=hidden push=hidden browser-extension=done forge=hidden", "the items read something else");
      await showSetup(page);
      await until("the ring back", async () => (await readRing(page)).seen, 8000);
      await until("the row's dot back", () => phone.locator(`${ROW} [data-setup-dot]`).isVisible(), 8000);
      await phone.keyboard.press("Escape");
    });

    await run("an update's item brings the ring and the dots back on both devices and rings once, the bell opens Setup", async () => {
      for (const id of ["messengers", "push", "forge"]) await save(page, { form: "hide", id });
      await open(page, "/docs");
      await open(phone, "/docs");
      const label = async () => (await phone.getAttribute(COCKPIT, "aria-label")) || "";
      assert(!(await readRing(page)).seen && await page.locator("[data-setup-dot]:visible").count() === 0 && !(await label()).includes("something to set up"), "the ring or a dot shows with nothing open");
      forget("browser-extension", "forge");
      await restart();
      const ring = await until("the ring back", async () => { const r = await readRing(page); return r.seen && r; }, 20000);
      assert(ring.count === "1 of 2 done" && ring.items === "forge", `the ring reads ${JSON.stringify(ring)}`);
      await until("the desktop's dot back", async () => await page.locator("[data-setup-dot]:visible").count() > 0, 8000);
      await until("the phone's dot back", async () => (await label()).includes("something to set up") && phone.locator(`${COCKPIT} [data-cockpit-dot]`).isVisible(), 20000);
      await until("the news", async () => (await news(page)).length > 0, 10000);
      const [rung, ...more] = await news(page);
      assert(!more.length && !rung.read && rung.title === "Setup has new items." && rung.detail === "Forge token" && rung.url === "/setup", `rang ${JSON.stringify([rung, ...more])}`);
      const unread = () => phone.$eval(`${COCKPIT} [data-cockpit-dot]`, (dot) => Number(dot.dataset.unread));
      await until("the phone counting it beside the assistant's answer", async () => (await unread()) === 2, 10000);
      await page.click(".dc-rail-foot .dc-notify-bell");
      await page.waitForSelector('.dc-rail-foot a[data-notify-target="setup"]');
      await shot(page, "new-desktop");
      await page.click('.dc-rail-foot a[data-notify-target="setup"]');
      await page.waitForURL(`${BASE}/setup`);
      await until("the notification read", async () => (await news(page)).every((n) => n.read), 5000);
      await until("the answer alone unread on the phone", async () => (await unread()) === 1, 8000);
    });

    await run("two new items make one notification, a tap on it opens Setup and reads it, a restart rings nothing again", async () => {
      forget("messengers", "push");
      await restart();
      const rung = await until("the news", async () => { const all = (await news(page)).filter((n) => !n.read); return all.length && all; }, 10000);
      assert(rung.length === 1 && rung[0].detail === "Messengers, Push notifications", `rang ${JSON.stringify(rung)}`);
      await open(phone, "/docs");
      await openSheet(phone);
      const entry = phone.locator(`${SHEET} [data-cockpit-section=news] a[data-notify-target="setup"]`).first();
      await entry.scrollIntoViewIfNeeded();
      await shot(phone, "new-phone");
      await entry.tap();
      await phone.waitForURL(`${BASE}/setup`);
      const read = await until("the notification read", async () => { const all = await news(page); return all.every((n) => n.read) && all; }, 5000);
      await restart();
      await sleep(12000);
      assert((await news(page)).length === read.length && (await news(page)).every((n) => n.read), "a restart rang again");
    });

    await run("the last item done takes the line, the ring and the dots away on both devices and rings Setup is complete once, unread until it is opened", async () => {
      for (const id of ["messengers", "forge"]) await save(page, { form: "hide", id });
      const had = (await news(page)).length;
      await open(page, "/settings/browser");
      await open(phone, "/settings/notifications");
      for (const one of [page, phone]) {
        await L.waitUpgraded(one, [WAY]);
        assert(await readWay(one), "no line with an item open");
        await mark(one);
      }
      const key = (size) => Buffer.alloc(size, 4).toString("base64url");
      const device = { endpoint: "https://push.example.test/setup-guide", p256dh: key(65), auth: key(16), label: "Setup guide" };
      await page.evaluate((body) => fetch("/push/subscribe", { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: JSON.stringify(body) }), device);
      for (const one of [page, phone]) {
        await one.locator(".dc-toast", { hasText: "Setup is complete." }).waitFor();
        await wayReads(one, "the line gone", (w) => !w);
        assert(await same(one), "the page reloaded");
      }
      await shot(phone, "complete-phone");
      await shot(page, "complete-desktop");
      assert(!(await readRing(page)).seen && await page.locator("[data-setup-dot]:visible").count() === 0, "the ring or a dot stays");
      await save(page, { form: "read", id: "install" });
      await phone.reload({ waitUntil: "domcontentloaded" });
      await L.waitUpgraded(phone, [WAY]);
      await sleep(1000);
      assert(!(await readWay(phone)), "a reload brings the line back");
      const [rung, ...older] = await news(page);
      assert(older.length === had && !rung.read && older.every((n) => n.read) && rung.title === "Setup is complete." && rung.url === "/setup", `rang ${JSON.stringify([rung, ...older])}`);
      await mark(phone);
      await save(page, { form: "show", id: "forge" });
      await wayReads(phone, "a page opened without a line gets one", (w) => w?.state === "done" && w.next === "Next: Forge token");
      assert(await same(phone) && !(await news(page))[0].read, "the phone reloaded, or the news is read");
      await openSheet(phone);
      await phone.locator(`${SHEET} [data-cockpit-section=news] a[data-notify-target="setup"]`).first().tap();
      await phone.waitForURL(`${BASE}/setup`);
      await until("the notification read", async () => (await news(page)).every((n) => n.read), 5000);
      await open(phone, "/settings/notifications");
      await save(page, { form: "hide", id: "forge" });
      await wayReads(phone, "the line gone with the last one hidden", (w) => !w);
      await postTo(page, `${BASE}/push/unsubscribe`, { endpoint: device.endpoint });
      await restart();
      await sleep(12000);
      assert((await news(page)).length === had + 1, "hiding the last one or a restart rang again");
    });
  } finally {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await postTo(page, `${BASE}/assistants/${assistant}`, { form: "delete" });
    await showSetup(page);
  }
});
