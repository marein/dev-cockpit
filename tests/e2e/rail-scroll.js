#!/usr/bin/env node
const L = require("./lib");
const { assert, sleep, BASE } = L;

// The scrolling areas of the rail in a low window (`dc-rail-areas`,
// `rail-areas.js`), chromium. The fade is read from the mask and the pixels and
// compared with the entries hidden at that edge. The README's row lists the
// checks.
//
// Needs a throwaway instance with python3 on its PATH and no plugins, their rail
// entries change what fits. Setup has an open item, it lights the dot of
// Settings. No update is offered, its button takes room from the areas and its
// dialog covers them: the instance is a dev build started with
// DEV_COCKPIT_UPDATE_API_URL pointing at a stub that answers []. The runner
// installs the example plugin hello from its path on the instance's host and
// removes it at the end:
//   -e EXAMPLE_HOST=$PWD/examples/plugins/hello

const EXAMPLE_HOST = process.env.EXAMPLE_HOST || "";
const RAIL = ".dc-rail-areas";
const HELLO = `${RAIL} a[href="/plugins/hello/"]`;
const ROW = '[data-plugin-row="hello"]';
const TALL = { width: 1280, height: 900 };
const FLAT = { width: 1280, height: 400 };

const rail = (page) => page.evaluate((sel) => {
  const el = document.querySelector(sel);
  const box = el.getBoundingClientRect();
  const entries = [...el.querySelectorAll(".dc-rail-btn")].map((n) => ({ href: n.getAttribute("href"), active: n.classList.contains("active"), box: n.getBoundingClientRect() }));
  const fade = (name) => parseFloat(getComputedStyle(el).getPropertyValue(name)) || 0;
  const active = entries.find((e) => e.active);
  const [top, bottom] = [fade("--dc-fade-top"), fade("--dc-fade-bottom")];
  return {
    top, bottom, at: el.scrollTop, end: el.scrollHeight - el.clientHeight, height: box.height,
    above: entries.some((e) => e.box.top < box.top - 0.5), below: entries.some((e) => e.box.bottom > box.bottom + 0.5),
    active: active?.href || "", clear: !!active && active.box.top >= box.top + top - 0.5 && active.box.bottom <= box.bottom - bottom + 0.5,
  };
}, RAIL);

async function waitRail(page, what, test, timeout = 8000) {
  const deadline = Date.now() + timeout;
  let last;
  while (Date.now() < deadline) {
    last = await rail(page).catch((e) => ({ error: e.message }));
    if (!last.error && test(last)) return last;
    await sleep(50);
  }
  throw new Error(`${what}, the rail is ${JSON.stringify(last)}`);
}

// drawn compares the strip at an edge with the same strip under an opaque mask.
// Without any mask the browser smooths the text differently.
async function drawn(page, edge) {
  const box = await page.locator(RAIL).boundingBox();
  const clip = { x: box.x, y: edge === "top" ? box.y : box.y + box.height - 16, width: box.width, height: 16 };
  const mask = (value) => page.locator(RAIL).evaluate((el, v) => { el.style.maskImage = v; el.style.webkitMaskImage = v; }, value);
  const shot = () => page.screenshot({ clip, animations: "disabled" });
  const masked = await shot();
  await mask("linear-gradient(#000, #000)");
  const plain = await shot();
  await mask("");
  return !masked.equals(plain);
}

async function fades(page, top, bottom, where) {
  const s = await waitRail(page, `${where}: expected fade at the top ${top}, at the bottom ${bottom}`, (r) => r.top > 0 === top && r.bottom > 0 === bottom);
  assert(s.above === top && s.below === bottom, `${where}: the fade does not match the hidden entries, ${JSON.stringify(s)}`);
  await page.mouse.move(700, 200);
  await sleep(250);
  assert(await drawn(page, "top") === top, `${where}: the top edge is painted ${top ? "without" : "with"} a fade`);
  assert(await drawn(page, "bottom") === bottom, `${where}: the bottom edge is painted ${bottom ? "without" : "with"} a fade`);
  return s;
}

async function wheelTo(page, target) {
  await page.locator(RAIL).hover();
  await page.mouse.wheel(0, target - (await rail(page)).at);
  await waitRail(page, `the wheel did not reach ${target}`, (r) => Math.abs(r.at - target) <= 1);
}

const ready = (page) => L.waitUpgraded(page, ["dc-rail-areas", "dc-plugin-region"]);

async function open(page, path) {
  await page.goto(`${BASE}${path}`, { waitUntil: "load" });
  await ready(page);
}

// boosted clicks a link in the rail and waits until pe.js has replaced the rail.
async function boosted(page, selector, path, active = path) {
  await page.evaluate((sel) => { document.querySelector(sel).dataset.before = "1"; }, RAIL);
  await page.click(selector);
  await page.waitForFunction(([sel, want]) => location.pathname.startsWith(want) && document.querySelector(sel) && !document.querySelector(sel).dataset.before, [RAIL, path], { timeout: 15000 });
  await waitRail(page, `${path} opened, expected the active entry "${active}"`, (r) => r.active === active);
}

async function plugins(page) {
  await open(page, "/settings/plugins");
  await L.waitUpgraded(page, ["dc-plugin-list"]);
}

async function act(page, action, state) {
  await page.locator(`${ROW} [data-plugin-action="${action}"]`).click();
  if (action === "remove") {
    await L.confirmSwal(page);
    await page.waitForSelector(ROW, { state: "detached", timeout: 15000 });
    return;
  }
  await page.waitForSelector(`${ROW}[data-plugin-state="${state}"]`, { timeout: 20000 });
}

L.runFeature("rail-scroll", async ({ ctx, page, run, bag }) => {
  const other = await ctx.newPage();
  L.wirePage(other, bag);
  await L.dismissUpdate(page);
  await page.setViewportSize(TALL);

  await run("nothing fades while every entry fits", async () => {
    await open(page, "/projects");
    const s = await fades(page, false, false, "a tall window");
    assert(s.end === 0, "the tall window scrolls");
  });

  for (const scheme of ["light", "dark"]) {
    await run(`only an edge with hidden entries fades, ${scheme}`, async () => {
      await page.emulateMedia({ colorScheme: scheme });
      await page.setViewportSize(FLAT);
      await open(page, "/projects");
      assert(await page.evaluate(() => document.documentElement.dataset.bsTheme || "light") === scheme, `the page is not ${scheme}`);
      const { end } = await fades(page, false, true, "at the top");
      assert(end > 60, `the window is not low enough, ${end}px to scroll`);
      await wheelTo(page, Math.round(end / 2));
      await fades(page, true, true, "in the middle");
      await wheelTo(page, end);
      await fades(page, true, false, "at the end");
      await wheelTo(page, 0);
      await fades(page, false, true, "back at the top");
    });
  }
  await page.emulateMedia({ colorScheme: "light" });

  await run("a page change and a reload keep the scroll position", async () => {
    await page.setViewportSize({ width: 1280, height: 440 });
    await open(page, "/terminals");
    const kept = await page.evaluate((sel) => {
      const el = document.querySelector(sel);
      return Math.ceil(el.querySelector('[href="/assistants"]').getBoundingClientRect().bottom - el.getBoundingClientRect().bottom) + 24;
    }, RAIL);
    assert(kept > 24 && kept < (await rail(page)).end - 4, `${kept} is not between the top and the end`);
    await wheelTo(page, kept);
    await boosted(page, `${RAIL} a[href="/assistants"]`, "/assistants");
    let s = await rail(page);
    assert(Math.abs(s.at - kept) <= 1, `the page change moved the rail from ${kept} to ${s.at}`);
    await page.reload({ waitUntil: "load" });
    await ready(page);
    s = await waitRail(page, "after the reload Assistants is not active or the top does not fade", (r) => r.active === "/assistants" && r.top > 0);
    assert(Math.abs(s.at - kept) <= 1, `the reload moved the rail from ${kept} to ${s.at}`);
    await boosted(page, '.dc-rail-foot a[href="/docs"]', "/docs", "");
    s = await rail(page);
    assert(Math.abs(s.at - kept) <= 1, `a page opened from the foot moved the rail from ${kept} to ${s.at}`);
  });

  await run("a page change and a reload keep the rail at its end while an update is offered", async () => {
    const running = await page.$eval("dc-update-check", (el) => el.dataset.version);
    const offer = { supported: true, available: true, current: running, latest: "9.9.9", writable: true, releases: [] };
    const seed = (state) => page.evaluate((v) => localStorage.setItem("dc-update", JSON.stringify(v)), state);
    await page.route("**/update/check*", (route) => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(offer) }));
    try {
      await seed({ status: offer, prompted: Date.now(), promptedVersion: offer.latest });
      await page.setViewportSize({ width: 1280, height: 440 });
      await open(page, "/triggers");
      const offered = () => page.locator(".dc-rail .js-update-flag").waitFor({ state: "visible", timeout: 8000 });
      await offered();
      const { end } = await rail(page);
      assert(end > 40, `the window is not low enough, ${end}px to scroll`);
      await wheelTo(page, end);
      const kept = async (what) => {
        await offered();
        await sleep(300);
        const s = await rail(page);
        assert(Math.abs(s.end - end) <= 1 && Math.abs(s.at - end) <= 1, `${what} moved the rail from its end at ${end} to ${s.at} of ${s.end}`);
      };
      await boosted(page, '.dc-rail-foot a[href="/docs"]', "/docs", "");
      await kept("a page opened from the foot");
      await boosted(page, `${RAIL} a[href="/triggers"]`, "/triggers");
      await kept("a page opened from the areas");
      await page.reload({ waitUntil: "load" });
      await ready(page);
      await kept("the reload");
    } finally {
      await page.unroute("**/update/check*");
      await seed({});
    }
  });

  await run("the active entry is clear of the fade after a load and a page change", async () => {
    await page.setViewportSize(FLAT);
    await open(page, "/projects");
    await wheelTo(page, 0);
    await open(page, "/triggers");
    await waitRail(page, "a load leaves Triggers hidden", (r) => r.active === "/triggers" && r.clear && r.at > 0);
    await wheelTo(page, (await rail(page)).end);
    await boosted(page, ".dc-rail-mark", "/projects");
    await waitRail(page, "a page change leaves Projects hidden", (r) => r.clear && r.at === 0);
    for (const path of ["/terminals", "/assistants", "/triggers"]) {
      await page.locator(`${RAIL} a[href="${path}"]`).scrollIntoViewIfNeeded();
      await boosted(page, `${RAIL} a[href="${path}"]`, path);
      await waitRail(page, `a page change leaves ${path} hidden`, (r) => r.clear);
    }
  });

  await run("a low window hides the labels of Settings and Docs and keeps their names as tooltips and for screen readers", async () => {
    const foot = () => page.$$eval(".dc-rail-foot > .dc-rail-btn", (els) => els.map((el) => {
      const shown = (n) => { const b = n?.getBoundingClientRect(); return !!b && b.width > 2 && b.height > 2 && getComputedStyle(n).visibility === "visible"; };
      const dot = el.querySelector("[data-setup-dot]");
      return { title: el.title, icon: shown(el.querySelector(".ti")), label: shown(el.querySelector(":scope > span:not([class])")), dot: shown(dot), height: el.getBoundingClientRect().height };
    }));
    await page.setViewportSize({ width: 1280, height: 561 });
    await open(page, "/projects");
    const tall = await foot();
    await page.setViewportSize({ width: 1280, height: 560 });
    const flat = await foot();
    assert(tall.length === 2 && tall.every((e) => e.icon && e.label), `561px high: ${JSON.stringify(tall)}`);
    assert(flat.every((e, i) => e.icon && !e.label && e.height < tall[i].height), `560px high: ${JSON.stringify(flat)}`);
    assert(tall[0].dot && flat[0].dot, "the setup dot of Settings is not on the screen at both heights");
    assert(flat.map((e) => e.title).join() === "Settings,Docs", `the tooltips read ${flat.map((e) => e.title)}`);
    const tree = await page.locator(".dc-rail-foot").ariaSnapshot();
    for (const name of ["Settings", "Docs"]) assert(new RegExp(`link "[^"]*\\b${name}\\b[^"]*"`).test(tree), `no link is named ${name}: ${tree}`);
  });

  await run("the fade follows a window resize", async () => {
    await page.setViewportSize(TALL);
    await open(page, "/projects");
    await fades(page, false, false, "tall");
    await page.setViewportSize(FLAT);
    await fades(page, false, true, "made low");
    await page.setViewportSize(TALL);
    await fades(page, false, false, "made tall again");
    await page.setViewportSize({ width: 991, height: FLAT.height });
    assert(!await page.locator(".dc-rail").isVisible(), "the rail shows below 992px");
    await open(page, "/triggers");
    await page.setViewportSize(FLAT);
    await waitRail(page, "widened from below 992px the rail hides Triggers", (r) => r.clear && r.at > 0 && r.top > 0);
  });

  await run("the fade follows a plugin entry that comes and goes live", async () => {
    assert(EXAMPLE_HOST, "EXAMPLE_HOST is not set");
    try {
      await page.setViewportSize({ width: 1280, height: 564 });
      await open(page, "/projects");
      await fades(page, false, false, "without the plugin");
      await page.evaluate(() => { window.__stayed = true; });

      await plugins(other);
      await other.fill("#plugin-path", EXAMPLE_HOST);
      await other.click("[data-plugin-install-button]");
      await other.waitForSelector(`${ROW}[data-plugin-state="running"]`, { timeout: 20000 });
      await page.waitForSelector(HELLO, { state: "attached", timeout: 15000 });
      await fades(page, false, true, "with the plugin");

      await act(other, "disable", "disabled");
      await page.waitForSelector(HELLO, { state: "detached", timeout: 15000 });
      await fades(page, false, false, "with the plugin off");

      await act(other, "enable", "running");
      await page.waitForSelector(HELLO, { state: "attached", timeout: 15000 });
      await wheelTo(page, (await rail(page)).end);
      await fades(page, true, false, "scrolled to the plugin");
      await act(other, "disable", "disabled");
      await fades(page, false, false, "with the plugin off again");

      await page.setViewportSize(FLAT);
      await waitRail(page, "a low window does not scroll", (r) => r.end > 0);
      await wheelTo(page, (await rail(page)).end);
      await fades(page, true, false, "low, at the end without the plugin");
      await act(other, "enable", "running");
      await fades(page, true, true, "low, the plugin entry added below the end");
      await act(other, "disable", "disabled");
      await fades(page, true, false, "low, the plugin entry removed");
      assert(await page.evaluate(() => window.__stayed === true), "the page reloaded");
    } finally {
      await plugins(other);
      if (await other.locator(ROW).count()) await act(other, "remove");
    }
  });
  await other.close();
});
