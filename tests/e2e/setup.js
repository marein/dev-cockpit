const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { save, stored, hideSetup, showSetup } = require("./setup-page");
const { until, postTo, assistants } = require("./slack-page");
const telegram = require("./telegram-page");
const { startFakeTelegram } = require("./fakes/telegram");
const { startFakeForge } = require("./forge-fake");

// The Setup page (GET and POST /setup, GET /setup/items, setup.gohtml over
// dc-setup, internal/setup), its items and its blue dots, chromium, on a
// 390x844 touch phone with a desktop beside it: the four items with their
// pictures, each leading to its place in the settings; Hide and Show again
// folding and unfolding an item at its place on both devices without a reload,
// a jump or a lost focus, what was folded by hand staying so; the dots on the
// rail's Settings, the Setup row and the phone's Cockpit tab, live, named,
// beside the backup count and the news; every item done the moment it works,
// made on the other device, a refused forge token and a bot without an owner
// not; the last one ringing Setup is complete on the page it was made on; done
// after the token, the device and the bot are gone, after a reload, in another
// browser and after a restart; the local socket and a guest seeing none of it.
//
// Done is for good, so it needs a fresh instance, of the shape of
// telegram-ties.js: tests/e2e/fakes first on PATH, the Telegram API URL on the
// fake's loopback port, its local API socket (APISOCK) and its state directory
// (STATE_DIR). SHOTS_DIR takes the page per state.

const APISOCK = process.env.APISOCK || "";
const STATE_DIR = process.env.STATE_DIR || "";
const SHOTS = process.env.SHOTS_DIR || "";
const COCKPIT = '.dc-tabbar button[data-ctx-area="cockpit"]';
const SHEET = "dc-ctx-sheet:not([hidden])";
const DIALOG = ".swal2-popup.dc-ask";
const FORGE_PORT = Number(process.env.FORGE_PORT || 3157);
const FORGE_TOKEN = `glpat-e2e${Date.now().toString(36)}Se6wR2sT9uV4`;
const ALL = "messengers=open push=open browser-extension=open forge=open";
const EVERY = "messengers push browser-extension forge";
const NEWS = "something to set up";

const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, `setup-${name}.png`) }) : null);

async function open(page) {
  await page.goto(`${BASE}/setup`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  const missing = await L.waitUpgraded(page, ["dc-setup", "dc-notifications"]);
  assert(!missing.length, `not upgraded: ${missing}`);
  await sleep(600);
}

// read answers the items with their state, the sentence above them, the count,
// which items are unfolded, each dot as it is seen, the Cockpit tab's name, the
// row with the focus and whether anything is wider than the screen or cut.
const read = (page) => page.evaluate(() => {
  const seen = (el) => Boolean(el) && getComputedStyle(el).display !== "none" && el.getClientRects().length > 0 && el.getBoundingClientRect().width > 0;
  const rows = [...document.querySelectorAll("[data-setup-item]")];
  return {
    items: rows.map((c) => `${c.dataset.setupItem}=${c.dataset.setupState}`).join(" "),
    said: document.querySelector("[data-setup-said]")?.textContent.trim() || "",
    count: [...document.querySelectorAll("[data-setup-count]")].filter((el) => getComputedStyle(el).visibility === "visible").map((el) => el.textContent.trim()).join(),
    open: rows.filter((c) => c.querySelector("[data-setup-picture]").checkVisibility()).map((c) => c.dataset.setupItem).join(" "),
    marks: rows.map((c) => c.querySelector("summary").innerText.trim().replace(/\s*\n\s*/g, " ")).join(", "),
    focus: document.activeElement?.matches("[data-setup-item] > summary") ? document.activeElement.parentNode.dataset.setupItem : "",
    rail: seen(document.querySelector(".dc-rail-foot [data-setup-dot]")),
    row: seen(document.querySelector('.dc-app > .dc-ctx a[href="/setup"] [data-setup-dot]')),
    tab: seen(document.querySelector("[data-cockpit-dot]")),
    name: document.querySelector('.dc-tabbar [data-ctx-area="cockpit"]').getAttribute("aria-label") || "",
    wide: document.documentElement.scrollWidth > innerWidth || document.querySelector(".dc-work-body").scrollWidth > innerWidth,
    cut: rows.filter((c) => c.open).filter((c) => { const p = c.querySelector("[data-setup-picture]"); return p.scrollHeight > p.clientHeight + 1 || p.scrollWidth > p.clientWidth + 1 || p.clientHeight < 100; }).map((c) => c.dataset.setupItem).join(" "),
  };
});

const reads = (page, what, want) => until(what, async () => {
  const st = await read(page);
  return want(st) && st;
}, 15000);
const shows = (page, what, items) => reads(page, what, (st) => st.items === items);

const button = (id, name) => `[data-setup-item="${id}"] [data-setup-${name}]`;
const row = (id) => `[data-setup-item="${id}"] > summary`;
const topOf = (page, id) => page.$eval(row(id), (el) => el.getBoundingClientRect().top);

const mark = (page) => page.evaluate(() => { window.__dcSamePage = true; });
const same = (page) => page.evaluate(() => window.__dcSamePage === true);

function overSocket(method, target, body = "") {
  return new Promise((resolve, reject) => {
    const req = http.request({ socketPath: APISOCK, path: target, method, headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" } }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, text: raw }));
    });
    req.on("error", reject);
    req.end(body);
  });
}

function streamOverSocket(ms, during) {
  return new Promise((resolve, reject) => {
    const req = http.request({ socketPath: APISOCK, path: "/events" }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      Promise.resolve(during()).then(() => setTimeout(() => { req.destroy(); resolve(raw); }, ms));
    });
    req.on("error", (error) => (error.code === "ECONNRESET" ? null : reject(error)));
    req.end();
  });
}

L.runFeature("setup", async ({ browser, page, run, mobilePage, bag }) => {
  assert(APISOCK && STATE_DIR, "APISOCK and STATE_DIR are not set, see the head of this file");
  const fakeTelegram = await startFakeTelegram({ port: Number(process.env.FAKE_TELEGRAM_PORT || 3198), token: telegram.TOKEN });
  await startFakeForge({ port: FORGE_PORT, tlsPort: FORGE_PORT + 1, token: FORGE_TOKEN });
  const phone = await mobilePage();
  for (const one of [page, phone]) one.setDefaultTimeout(10000);
  assert((await stored(page)).every(([, state]) => state === "open"), "this instance has done items already, it needs a fresh one");
  await showSetup(page);
  try {
    await run("the page shows four items with their pictures, on the phone without a scroll to the side", async () => {
      for (const [name, one] of [["phone", phone], ["desktop", page]]) {
        await open(one);
        const st = await read(one);
        assert(st.items === ALL && st.count === "0 of 4 done" && st.open === EVERY && !st.wide && !st.cut, `${name} reads ${JSON.stringify(st)}`);
        await shot(one, `fresh-${name}`);
      }
      const small = await phone.$$eval("[data-setup-open], [data-setup-hide]", (els) => els.filter((el) => el.getBoundingClientRect().height < 36 || el.getBoundingClientRect().width < 44).length);
      assert(small === 0, `${small} buttons are too small for a finger`);
      const focusable = await page.$$eval("[data-setup-picture]", (els) => els.every((el) => el.inert));
      assert(focusable, "a picture takes the focus");
    });

    await run("Set up leads to the place in the settings, which is in view, and back returns", async () => {
      for (const [id, target, spot] of [
        ["messengers", "/settings/messengers/slack#settings-messengers", '[data-slack-step="app"]'],
        ["push", "/settings/notifications#settings-webpush", "#settings-webpush"],
        ["browser-extension", "/settings/browser#settings-browser-extension", "#settings-browser-extension"],
        ["forge", "/settings/forges#settings-forge-hosts", '[data-forge-host="https://github.com"] [data-forge-token-link]'],
      ]) {
        await open(phone);
        await phone.locator(`[data-setup-item="${id}"] [data-setup-open]`).tap();
        await phone.waitForURL(`${BASE}${target}`);
        await until(`${spot} in view`, () => phone.$eval(spot, (el) => { const box = el.getBoundingClientRect(); return box.top >= 0 && box.top < innerHeight - 100; }), 8000);
        await phone.goBack();
        await shows(phone, "the page after back", ALL);
      }
    });

    await run("the dots stand on the rail's Settings, the Setup row and the Cockpit tab, and their names say why", async () => {
      await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      let st = await reads(phone, "the Cockpit dot", (s) => s.tab);
      assert(st.name.endsWith(NEWS) && !st.name.includes("news"), `the tab reads ${st.name}`);
      await phone.tap(COCKPIT);
      const first = phone.locator(`${SHEET} [data-settings-nav] a`).first();
      await first.locator("[data-setup-dot]").waitFor({ state: "visible" });
      assert((await first.getAttribute("href")) === "/setup", "Setup is not the first row of the sheet");
      await shot(phone, "sheet");
      await first.tap();
      await phone.waitForURL(`${BASE}/setup`);
      await open(page);
      st = await read(page);
      assert(st.rail && st.row, `the desktop reads ${JSON.stringify(st)}`);
      for (const name of [/Something to set up\s*Settings/, /Setup\s*Something to set up/]) assert(await page.getByRole("link", { name }).count() === 1, `no link is named ${name}`);
    });

    await run("Hide folds an item at its place on both devices, nothing jumps, what was folded by hand stays", async () => {
      await open(page);
      await mark(page);
      await open(phone);
      await mark(phone);
      await phone.tap(row("messengers"));
      await page.click(row("push"));
      await phone.locator(row("browser-extension")).evaluate((el) => { document.querySelector(".dc-work-body").scrollTop += el.getBoundingClientRect().top - 200; });
      await sleep(600);
      const top = await topOf(phone, "browser-extension");
      await phone.tap(button("browser-extension", "hide"));
      const left = "messengers=open push=open browser-extension=hidden forge=open";
      for (const [one, unfolded] of [[phone, "push forge"], [page, "messengers forge"]]) {
        const st = await shows(one, "one hidden", left);
        assert(st.open === unfolded && st.marks.includes("Browser extension Hidden") && st.count === "0 of 3 done" && (await same(one)), `reads ${JSON.stringify(st)}`);
      }
      await sleep(200);
      assert(Math.abs(await topOf(phone, "browser-extension") - top) < 2, `the row jumped from ${top} to ${await topOf(phone, "browser-extension")}`);
      assert((await read(phone)).focus === "browser-extension", "the focus left the row after Hide");
      await shot(phone, "hidden-phone");
      await phone.tap(row("browser-extension"));
      assert(await phone.locator(button("browser-extension", "open")).innerText() === "Set up" && await phone.locator(button("browser-extension", "show")).isVisible(), "a hidden item offers no Set up and Show again");
      await shot(phone, "hidden-open-phone");
      await page.click(button("messengers", "hide"));
      const far = await shows(phone, "two hidden", "messengers=hidden push=open browser-extension=hidden forge=open");
      assert(far.open === "push browser-extension forge" && far.count === "0 of 2 done", `the phone reads ${JSON.stringify(far)}`);
      await phone.tap(button("browser-extension", "show"));
      for (const [one, unfolded] of [[phone, "push browser-extension forge"], [page, "browser-extension forge"]]) {
        const st = await shows(one, "it alone shown again", "messengers=hidden push=open browser-extension=open forge=open");
        assert(st.open === unfolded, `reads ${JSON.stringify(st)}`);
      }
      assert((await read(phone)).focus === "browser-extension", "the focus left the row after Show again");
      await showSetup(page);
      await shows(phone, "all back", ALL);
    });

    await run("a change above what the phone reads moves nothing, a Hide below its row's head brings the row back", async () => {
      await open(phone);
      const place = async (id, at) => {
        await phone.locator(row(id)).evaluate((el, y) => { document.querySelector(".dc-work-body").scrollTop += el.getBoundingClientRect().top - y; }, at);
        await sleep(600);
        return topOf(phone, id);
      };
      const top = await place("browser-extension", 80);
      await save(page, { form: "hide", id: "messengers" });
      await shows(phone, "one above hidden", "messengers=hidden push=open browser-extension=open forge=open");
      await sleep(200);
      assert(Math.abs(await topOf(phone, "browser-extension") - top) < 2, `the row read jumped from ${top} to ${await topOf(phone, "browser-extension")}`);
      await place("push", -120);
      await phone.tap(button("push", "hide"));
      await reads(phone, "push hidden", (st) => st.items.includes("push=hidden"));
      await sleep(200);
      const seen = await phone.evaluate((sel) => {
        const box = document.querySelector(sel).getBoundingClientRect();
        return document.querySelector(sel).contains(document.elementFromPoint(box.left + 60, box.top + box.height / 2));
      }, row("push"));
      assert(seen && (await read(phone)).focus === "push", "the hidden row is out of view");
      await showSetup(page);
      await shows(phone, "all back", ALL);
    });

    await run("by keyboard on the desktop: Hide with Enter, then unfold and Show again", async () => {
      await open(page);
      await page.focus(button("messengers", "open"));
      await page.keyboard.press("Tab");
      await page.keyboard.press("Enter");
      let st = await shows(page, "hidden by Enter", "messengers=hidden push=open browser-extension=open forge=open");
      assert(st.focus === "messengers" && !st.open.includes("messengers"), `after Hide ${JSON.stringify(st)}`);
      await page.keyboard.press("Enter");
      assert((await read(page)).open === EVERY, "Enter unfolds no hidden item");
      await page.keyboard.press("Tab");
      await page.keyboard.press("Tab");
      await page.keyboard.press("Enter");
      st = await shows(page, "shown by Enter", ALL);
      assert(st.focus === "messengers" && st.open === EVERY, `after Show again ${JSON.stringify(st)}`);
    });

    await run("Set up of a hidden item leads to its place and marks it", async () => {
      await save(page, { form: "hide", id: "push" });
      await open(phone);
      await phone.tap(row("push"));
      await phone.tap(button("push", "open"));
      await phone.waitForURL(`${BASE}/settings/notifications#settings-webpush`);
      await phone.waitForSelector("#settings-webpush.dc-flash");
      assert(!(await phone.locator("dc-setup-way").isVisible()), "a hidden item's settings carry the line");
      await showSetup(page);
    });

    await run("with everything hidden the dots go on both devices, also on another page, and a new page has none", async () => {
      await phone.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
      await reads(phone, "the dot before", (st) => st.tab);
      await mark(phone);
      await open(page);
      const height = () => page.$eval("[data-setup-summary]", (el) => el.getBoundingClientRect().height);
      const before = await height();
      for (const id of EVERY.split(" ")) await page.click(button(id, "hide")).then(() => reads(page, `${id} hidden`, (st) => st.items.includes(`${id}=hidden`)));
      const st = await read(page);
      assert(!st.rail && !st.row && !st.count && !st.open && st.said === "All items are hidden." && await height() === before, `with everything hidden ${JSON.stringify(st)}`);
      const far = await reads(phone, "the dot gone", (s) => !s.tab);
      assert(!far.name.includes(NEWS) && (await same(phone)), `the tab reads ${far.name}`);
      await shot(page, "all-hidden");
      await open(phone);
      assert(!(await read(phone)).tab, "a new page shows the dot");
      await showSetup(page);
      await reads(phone, "the dot back", (s) => s.tab && s.items === ALL);
    });

    await run("the dot stands beside the backup count and the news and breaks neither", async () => {
      const file = path.join(STATE_DIR, "import-review.json");
      const review = (list) => { fs.writeFileSync(`${file}.tmp`, JSON.stringify(list)); fs.renameSync(`${file}.tmp`, file); };
      review([{ id: "setup-e2e", path: path.join(STATE_DIR, "setup-e2e-missing.json"), section: "settings", createdAt: new Date().toISOString() }]);
      try {
        await open(page);
        const rail = await page.evaluate(() => {
          const box = (s) => { const b = document.querySelector(s).getBoundingClientRect(); return { left: b.left, right: b.right, top: b.top, bottom: b.bottom, wide: b.width }; };
          return { dot: box(".dc-rail-foot [data-setup-dot]"), count: box(".dc-rail-foot [data-backup-reviews]") };
        });
        const apart = rail.dot.right <= rail.count.left || rail.count.right <= rail.dot.left || rail.dot.bottom <= rail.count.top || rail.count.bottom <= rail.dot.top;
        assert(rail.dot.wide > 0 && rail.count.wide > 0 && apart, `the marks lie over each other: ${JSON.stringify(rail)}`);
        await shot(page, "with-backup");
        await open(phone);
        let st = await read(phone);
        assert(/, news, something to set up$/.test(st.name), `with a review the tab reads ${st.name}`);
        await hideSetup(page);
        st = await reads(phone, "the setup gone", (s) => !s.name.includes(NEWS));
        assert(st.tab && st.name.endsWith("news"), `the review's dot went along: ${JSON.stringify(st)}`);
      } finally {
        review([]);
        await showSetup(page);
      }
    });

    await run("the extension is done on the phone the moment the desktop makes a token, and stays done after its revoke", async () => {
      await open(phone);
      await mark(phone);
      await page.goto(`${BASE}/settings/browser`, { waitUntil: "domcontentloaded" });
      await L.waitUpgraded(page, ["dc-browser-extension-tokens"]);
      await page.click("[data-browser-extension-token-new]");
      await page.waitForSelector(`${DIALOG} input`);
      await page.keyboard.type("Setup e2e");
      await page.keyboard.press("Enter");
      const done = "messengers=open push=open browser-extension=done forge=open";
      const st = await shows(phone, "the extension done", done);
      assert(st.count === "1 of 4 done" && st.open === "messengers push forge" && st.marks.includes("Browser extension Done") && (await same(phone)), `reads ${JSON.stringify(st)}`);
      await shot(phone, "one-done");
      await page.goto(`${BASE}/settings/browser`, { waitUntil: "domcontentloaded" });
      const id = await page.getAttribute("[data-browser-extension-token]", "data-browser-extension-token");
      await postTo(page, `${BASE}/settings/browser`, { form: "revoke-token", id });
      await open(phone);
      assert((await read(phone)).items === done, "the revoked token took the done away");
      await phone.tap(row("browser-extension"));
      assert((await phone.locator(button("browser-extension", "open")).innerText()) === "Open settings" && await phone.locator(`${button("browser-extension", "hide")}, ${button("browser-extension", "show")}`).count() === 0, "a done item offers something else");
      await phone.tap(button("browser-extension", "open"));
      await phone.waitForURL(`${BASE}/settings/browser#settings-browser-extension`);
    });

    await run("with the open items hidden the page counts the done one alone", async () => {
      await open(phone);
      await hideSetup(page);
      const st = await shows(phone, "the open ones hidden", "messengers=hidden push=hidden browser-extension=done forge=hidden");
      assert(st.said === "All items are done or hidden." && st.count === "1 of 1 done" && !st.open, `reads ${JSON.stringify(st)}`);
      await shot(phone, "rest-hidden");
      await showSetup(page);
      const back = await shows(phone, "the open ones back", "messengers=open push=open browser-extension=done forge=open");
      assert(back.said === "Optional features that are off until you set them up.", `with open items it reads ${back.said}`);
    });

    await run("a forge is done with a token it accepts, not with one it refuses", async () => {
      await open(phone);
      await mark(phone);
      await page.goto(`${BASE}/settings/forges`, { waitUntil: "domcontentloaded" });
      await postTo(page, `${BASE}/settings/forges/new`, { kind: "gitlab", web_url: `http://127.0.0.1:${FORGE_PORT}/gl` });
      await page.goto(`${BASE}/settings/forges`, { waitUntil: "domcontentloaded" });
      const token = await page.locator("[data-forge-token-link]").last().getAttribute("href");
      await page.goto(`${BASE}${token}`, { waitUntil: "domcontentloaded" });
      const type = async (value) => {
        await page.fill('.dc-work-body input[name="token"]', value);
        await page.keyboard.press("Enter");
      };
      await type("glpat-refused-0123456789");
      await until("the refusal", () => page.evaluate(() => document.body.innerText.includes("refused the token")), 10000);
      await sleep(800);
      assert((await read(phone)).items.endsWith("forge=open"), "a refused token counts as done");
      for (const id of ["messengers", "push"]) await save(page, { form: "hide", id });
      await type(FORGE_TOKEN);
      await shows(phone, "the forge done", "messengers=hidden push=hidden browser-extension=done forge=done");
      assert(await same(phone), "the phone reloaded");
      await page.waitForURL((url) => url.pathname === "/settings/forges");
      await page.locator(".dc-toast", { hasText: "Setup is complete." }).waitFor();
      await showSetup(page);
      await postTo(page, `${BASE}${token}`, { token_remove: "1" });
      await postTo(page, `${BASE}${token.replace(/\/token$/, "")}`, { form: "delete" });
      await open(phone);
      assert((await read(phone)).items.endsWith("forge=done"), "the removed token took the done away");
    });

    await run("push is done once a device is registered and stays done without it", async () => {
      await open(phone);
      const key = (size) => Buffer.alloc(size, 4).toString("base64url");
      const device = { endpoint: "https://push.example.test/setup-e2e", p256dh: key(65), auth: key(16), label: "Setup e2e" };
      const status = await page.evaluate(async (body) => (await fetch("/push/subscribe", { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: JSON.stringify(body) })).status, device);
      assert(status === 200, `registering answered ${status}`);
      await shows(phone, "push done", "messengers=open push=done browser-extension=done forge=done");
      await postTo(page, `${BASE}/push/unsubscribe`, { endpoint: device.endpoint });
      await open(phone);
      assert((await read(phone)).items.includes("push=done"), "the removed device took the done away");
    });

    await run("a bot is done with its owner, then no dot is left anywhere", async () => {
      await open(phone);
      await mark(phone);
      await telegram.saveToken(page, telegram.TOKEN);
      await until("connected", async () => (await telegram.status(page)).state === "connected", 20000);
      await sleep(800);
      assert((await read(phone)).items.startsWith("messengers=open"), "a bot without an owner counts as done");
      await telegram.bind(page, fakeTelegram);
      const st = await reads(phone, "all done", (s) => s.count === "4 of 4 done");
      assert(!st.name.includes(NEWS) && !st.items.includes("open") && st.said === "All items are done." && (await same(phone)), `reads ${JSON.stringify(st)}`);
      await page.locator(".dc-toast", { hasText: "Setup is complete." }).waitFor();
      await open(page);
      await reads(phone, "the notification's dot gone with Setup opened", (s) => !s.tab);
      const wide = await read(page);
      assert(!wide.rail && !wide.row && !wide.cut, `the desktop reads ${JSON.stringify(wide)}`);
      assert(!wide.open, `${wide.open} stay unfolded`);
      for (const id of EVERY.split(" ")) await page.click(row(id));
      assert(!(await read(page)).cut, "a picture of a done item is cut");
      assert(await page.locator("[data-setup-open]:visible").count() === 4 && await page.locator("[data-setup-hide], [data-setup-show]").count() === 0, "the done items do not lead to their settings alone");
      await shot(page, "all-done-desktop");
      await shot(phone, "all-done-phone");
    });

    await run("done holds over a restart and without the bot, in another browser too", async () => {
      const before = (await assistants(page)).map((a) => a.id);
      await telegram.control(fakeTelegram, "message", { user: telegram.OWNER, text: "RESTART_CHAT" });
      const log = process.env.SERVE_LOG;
      const starts = () => (log ? (fs.readFileSync(log, "utf8").match(/listening on/g) || []).length : 0);
      const had = starts();
      await until("the restart", async () => (log ? starts() > had : (await assistants(page)).length > before.length), 60000);
      await until("the cockpit back", async () => (await page.evaluate(() => fetch("/health").then((r) => r.status))) === 200, 30000);
      await open(page);
      for (const one of await assistants(page)) if (!before.includes(one.id)) await postTo(page, `${BASE}/assistants/${one.id}`, { form: "delete" });
      for (const form of ["unbind", "remove"]) await postTo(page, telegram.TAB, { form });
      const other = await L.newDesktop(browser, "chromium");
      const second = await other.newPage();
      L.wirePage(second, bag);
      await L.login(second);
      await open(second);
      const st = await read(second);
      assert(st.count === "4 of 4 done" && !st.rail && !st.row, `the other browser reads ${JSON.stringify(st)}`);
      await other.close();
    });

    await run("the local socket and a guest see and change nothing of it", async () => {
      for (const [method, target, body] of [["GET", "/setup"], ["GET", "/setup/items"], ["POST", "/setup", "form=hide&id=push"]]) {
        const got = await overSocket(method, target, body);
        assert(got.status === 403 && got.text.includes("Only the user opens and changes Setup"), `${method} ${target} answered ${got.status}: ${got.text.slice(0, 120)}`);
      }
      const stream = await streamOverSocket(800, () => save(page, { form: "hide", id: "push" }).then(() => save(page, { form: "show", id: "push" })));
      assert(stream.includes('"type":"terminals"') && !stream.includes('"type":"setup"'), "the stream of the local socket carries the setup");
      const project = "zzsetup";
      await L.createProject(page, project);
      try {
        await page.goto(`${BASE}/settings/sharing/new`, { waitUntil: "domcontentloaded" });
        const html = await page.evaluate(async (name) => {
          const csrf = document.querySelector('meta[name="csrf-token"]').content;
          const res = await fetch("/settings/sharing/new", { method: "POST", body: new URLSearchParams({ csrf_token: csrf, name: "Setup e2e", project: name, amount: "1", unit: "hours" }) });
          return res.text();
        }, project);
        const link = html.match(/\/share\/[A-Za-z0-9_-]+/)?.[0];
        assert(link, "no link was made");
        const guest = await L.newMobile(browser);
        const seen = await guest.newPage();
        await seen.goto(`${BASE}${link}`, { waitUntil: "domcontentloaded" });
        assert(await seen.locator("[data-setup-dot], [data-setup-item], [data-cockpit-dot]").count() === 0, "a guest's page carries the setup");
        for (const target of ["/setup", "/setup/items"]) assert((await seen.request.get(`${BASE}${link}${target}`)).status() === 404, `a guest reaches ${target}`);
        await guest.close();
      } finally {
        await L.deleteProject(page, project);
      }
    });
  } finally {
    await fakeTelegram.close();
  }
});
