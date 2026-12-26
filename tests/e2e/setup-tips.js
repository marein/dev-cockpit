const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { save, stored, showSetup } = require("./setup-page");
const { until } = require("./slack-page");

// The tips of the Setup page (setupTips of internal/web/setuptips.go, setup_tip
// of setup.gohtml over dc-setup, form=read of POST /setup), chromium, a 390x844
// touch phone beside a desktop: folded rows below the items, the install tip
// first; one read by opening it, gray on both devices without a reload, still
// to be opened, counted nowhere; the local socket without any.
// setup-tips-use.js follows what the tips say.
//
// Read is for good, so it needs a fresh instance, of the shape of setup.js,
// with git and the fake claude, and its local API socket (APISOCK). SHOTS_DIR
// takes a picture per state.

const APISOCK = process.env.APISOCK || "";
const SHOTS = process.env.SHOTS_DIR || "";
const RING = ".dc-status dc-setup-ring";
const TIPS = ["install", "share", "switcher", "file-links", "mention", "skill", "quote", "trigger", "line-comments", "split", "swipe", "worktree-script", "status-line"];

const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, `tips-${name}.png`) }) : null);
const tip = (id) => `[data-setup-tip="${id}"]`;
const mark = (page) => page.evaluate(() => { window.__dcSamePage = true; });
const same = (page) => page.evaluate(() => window.__dcSamePage === true);

async function open(page, where, ...elements) {
  await page.goto(`${BASE}${where}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  const missing = await L.waitUpgraded(page, ["dc-notifications", ...elements]);
  assert(!missing.length, `not upgraded: ${missing}`);
  await sleep(400);
}

const read = (page) => page.evaluate(() => {
  const tips = [...document.querySelectorAll("[data-setup-tip]")];
  const seen = (el) => Boolean(el) && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().width > 0;
  return {
    ids: tips.map((t) => t.dataset.setupTip),
    read: tips.filter((t) => t.querySelector("[data-setup-tip-read]")).map((t) => t.dataset.setupTip).join(" "),
    open: tips.filter((t) => t.open).map((t) => t.dataset.setupTip).join(" "),
    count: document.querySelector("[data-setup-count]")?.textContent.trim() || "",
    dot: [...document.querySelectorAll("[data-setup-dot], [data-cockpit-dot]")].some(seen),
    wide: document.documentElement.scrollWidth > innerWidth || document.querySelector(".dc-work-body").scrollWidth > innerWidth,
    low: tips.filter((t) => t.firstElementChild.getBoundingClientRect().height < 44).length,
    below: tips.length > 0 && tips[0].getBoundingClientRect().top > document.querySelector("[data-setup-list]").getBoundingClientRect().bottom,
  };
});
const reads = (page, what, want) => until(what, async () => { const st = await read(page); return want(st) && st; }, 8000);

const color = (page, id) => page.evaluate((sel) => getComputedStyle(document.querySelector(`${sel} summary > span`)).color, tip(id));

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

L.runFeature("setup-tips", async ({ browser, page, run, mobilePage }) => {
  assert(APISOCK, "APISOCK is not set, see the head of this file");
  const phone = await mobilePage();
  for (const one of [page, phone]) one.setDefaultTimeout(10000);
  assert((await stored(page)).every(([, state]) => state === "open"), "this instance has done items already, it needs a fresh one");
  await showSetup(page);

  await run("thirteen folded tips stand below the items, the install one first, on the phone without a scroll to the side", async () => {
    for (const [name, one] of [["phone", phone], ["desktop", page]]) {
      await open(one, "/setup", "dc-setup");
      const st = await read(one);
      assert(st.ids.join() === TIPS.join() && !st.read && !st.open && st.below && !st.wide && !st.low, `${name} reads ${JSON.stringify(st)}`);
      await one.locator(tip("install")).scrollIntoViewIfNeeded();
      await shot(one, `fresh-${name}`);
    }
  });

  await run("a tap opens a tip and marks it as read on both devices, it opens again and moves no count", async () => {
    const before = await read(phone);
    const bright = await color(page, "install");
    await mark(page);
    await phone.locator(`${tip("install")} summary`).tap();
    for (const one of [phone, page]) await reads(one, "the tip read", (st) => st.read === "install");
    const st = await read(phone);
    assert(st.open === "install" && st.count === before.count && st.dot && !st.wide && (await same(page)), `reads ${JSON.stringify(st)}`);
    assert(await color(page, "install") !== bright, "a read tip looks like a new one");
    const text = await phone.locator(tip("install")).innerText();
    for (const way of ["iPhone and iPad", "Add to Home Screen", "Android", "Install", "Desktop", "Add to Dock"]) assert(text.includes(way), `the tip lacks ${way}`);
    await shot(phone, "install");
    await phone.locator(`${tip("install")} summary`).tap();
    await reads(phone, "folded", (one) => !one.open);
    await phone.locator(`${tip("install")} summary`).tap();
    await reads(phone, "open again", (one) => one.open === "install" && one.read === "install");
  });

  await run("by keyboard on the desktop: Enter opens a tip, it stays open and keeps the focus over the pull", async () => {
    await page.focus(`${tip("install")} summary`);
    await page.keyboard.press("Tab");
    await page.keyboard.press("Enter");
    const st = await reads(page, "the second read", (one) => one.read === "install share");
    assert(st.open === "share" && await page.evaluate(() => document.activeElement.parentNode.dataset.setupTip) === "share", `reads ${JSON.stringify(st)}`);
    await shot(page, "open-desktop");
  });

  await run("read holds in another browser, and with every item hidden the ring goes and the tips stay", async () => {
    const other = await L.newDesktop(browser, "chromium");
    const second = await other.newPage();
    await L.login(second);
    await open(second, "/setup", "dc-setup");
    assert((await read(second)).read === "install share", `the other browser reads ${(await read(second)).read}`);
    await save(page, { form: "hide", id: "push" });
    for (const id of ["messengers", "browser-extension", "forge"]) await save(page, { form: "hide", id });
    const st = await reads(second, "no dot", (one) => !one.dot);
    assert(st.ids.length === TIPS.length, "the tips went with the items");
    await until("the ring gone", async () => !(await second.locator(RING).isVisible()), 5000);
    await other.close();
    await showSetup(page);
  });

  await run("the local socket sees and reads no tip", async () => {
    const refused = await overSocket("POST", "/setup", "form=read&id=switcher");
    assert(refused.status === 403 && (await overSocket("GET", "/setup/items")).status === 403, `the socket got ${refused.status}`);
    await open(page, "/setup", "dc-setup");
    assert(!(await read(page)).read.includes("switcher"), "the socket read a tip");
  });
});
