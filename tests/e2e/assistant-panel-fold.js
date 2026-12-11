const L = require("./lib");
const { assert, sleep, BASE } = L;

// The two side panels of the assistant page folding to a strip (@dc/ctx,
// foldable), chromium and webkit: the list column and the Watching aside each
// carry a button at their foot, a click folds the panel to a strip that keeps
// only the button that opens it again, the thread takes the width, the state
// stays per panel on this device (dc-ctx-fold:assistants,
// dc-ctx-aside-fold:assistants) and comes back over a reload without a frame
// of the open panel. Unfolded, a panel has the width it was dragged to and its
// handle still drags it. Below xl the aside is the sheet and does not fold, on
// a phone the list column's sheet does not either, the editor's tab carries no
// button. A guest of a link folds alike under dc-guest:, apart from the owner.
//
// Instance: the shared :3010 shape (.dev/e2e.sh or tests/e2e/README.md), one
// coder CLI on PATH is enough, no turn runs.
const CTX = ".dc-app > .dc-ctx";
const ASIDE = ".dc-assistant-body > .dc-assistant-aside";
const MAIN = ".dc-assistant-body > .dc-assistant-main";
const CTX_KEY = "dc-ctx-fold:assistants";
const ASIDE_KEY = "dc-ctx-aside-fold:assistants";

async function make(page) {
  const made = await page.evaluate(async () => {
    const body = new URLSearchParams({ form: "new", csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const res = await fetch("/assistants/new", { method: "POST", headers: { Accept: "application/json" }, body });
    return { status: res.status, json: await res.json().catch(() => ({})) };
  });
  assert(made.json.id, `the run could not start an assistant (${made.status}): ${JSON.stringify(made.json)}`);
  return made.json.id;
}

// sampler records the widths of both panels and whether their content shows
// on every frame from the first one of a load.
function sampler() {
  window.__frames = [];
  let ticks = 0;
  const tick = () => {
    const ctx = document.querySelector(".dc-app > .dc-ctx");
    const aside = document.querySelector(".dc-assistant-body > .dc-assistant-aside");
    if (ctx || aside) {
      window.__frames.push({
        ctx: ctx ? Math.round(ctx.getBoundingClientRect().width) : -1,
        aside: aside ? Math.round(aside.getBoundingClientRect().width) : -1,
        rows: !!ctx?.querySelector(".dc-ctx-body")?.checkVisibility(),
        tabs: !!aside?.querySelector(".dc-assistant-aside-body")?.checkVisibility(),
      });
    }
    if (++ticks < 120) requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

// read measures both panels, the thread and the fold buttons as the screen
// shows them.
function read(page) {
  return page.evaluate(({ CTX, ASIDE, MAIN }) => {
    const box = (el) => (el && el.getClientRects().length ? el.getBoundingClientRect() : null);
    const shown = (el) => !!el && el.checkVisibility({ visibilityProperty: true, opacityProperty: true });
    const panel = (sel, body, handle) => {
      const el = document.querySelector(sel);
      const button = el?.querySelector(":scope > .dc-panel-fold [data-ctx-fold]");
      const r = box(el);
      const b = box(button);
      const icon = [...(button?.querySelectorAll("i") || [])].find(shown);
      const glyph = !!icon && !["none", "normal", '""'].includes(getComputedStyle(icon, "::before").content);
      return {
        width: r ? Math.round(r.width) : 0,
        content: shown(el?.querySelector(body)),
        handle: shown(el?.querySelector(handle)),
        button: shown(button),
        atFoot: !!(r && b) && Math.abs(r.bottom - b.bottom) <= 12 && b.left >= r.left - 1 && b.right <= r.right + 1,
        expanded: button?.getAttribute("aria-expanded") || "",
        label: button?.getAttribute("aria-label") || "",
        icon: glyph ? [...icon.classList].find((c) => c.startsWith("ti-chevrons")) : "",
      };
    };
    return {
      ctx: panel(CTX, ".dc-ctx-body", "[data-ctx-resize]"),
      aside: panel(ASIDE, ".dc-assistant-aside-body", "[data-ctx-resize=aside]"),
      main: Math.round(box(document.querySelector(MAIN))?.width || 0),
    };
  }, { CTX, ASIDE, MAIN });
}

const stored = (page, key) => page.evaluate((k) => localStorage.getItem(k), key);

async function drag(page, handle, dx) {
  const r = await page.locator(handle).boundingBox();
  const x = r.x + r.width / 2;
  const y = r.y + r.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + dx / 2, y, { steps: 4 });
  await page.mouse.move(x + dx, y, { steps: 4 });
  await page.mouse.up();
  await sleep(250);
}

async function load(page, url) {
  await page.goto(`${BASE}${url}`);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await sleep(300);
}

async function linkFor(page, id) {
  const res = await page.evaluate(async (assistant) => {
    const body = new URLSearchParams([["csrf_token", document.querySelector('meta[name="csrf-token"]').content], ["amount", "1"], ["unit", "hours"], ["name", "fold"], ["assistant", assistant]]);
    const r = await fetch("/settings/sharing/new", { method: "POST", headers: { Accept: "text/html" }, body });
    return { status: r.status, text: await r.text() };
  }, id);
  const link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
  assert(link, `making a link of the assistant answered ${res.status}`);
  return new URL(link, BASE).pathname.replace(/\/$/, "");
}

L.runFeature("assistant-panel-fold", async ({ browser, ctx, page, run, mobilePage, bag }) => {
  const fx = {};
  await ctx.addInitScript(sampler);
  fx.id = await make(page);
  fx.url = `/assistants/${fx.id}`;
  await load(page, fx.url);
  await page.evaluate(() => { for (const key of Object.keys(localStorage)) if (key.startsWith("dc-ctx-")) localStorage.removeItem(key); });
  await load(page, fx.url);

  await run("both panels stand open with a fold button at their foot", async () => {
    const st = await read(page);
    for (const [name, p] of Object.entries({ list: st.ctx, aside: st.aside })) {
      assert(p.width > 150 && p.content && p.handle, `the ${name} is not open: ${JSON.stringify(p)}`);
      assert(p.button && p.atFoot, `the ${name}'s fold button does not stand at its foot: ${JSON.stringify(p)}`);
      assert(p.expanded === "true", `the ${name}'s button says expanded=${p.expanded}`);
    }
    assert(st.ctx.label === "Collapse the list" && st.ctx.icon === "ti-chevrons-left", `the list's button reads ${st.ctx.label} ${st.ctx.icon}`);
    assert(st.aside.label === "Collapse Watching" && st.aside.icon === "ti-chevrons-right", `the aside's button reads ${st.aside.label} ${st.aside.icon}`);
    fx.open = st;
  });

  await run("a drag sets the widths the panels come back to", async () => {
    await drag(page, `${CTX} > [data-ctx-resize]`, 40);
    await drag(page, `${ASIDE} > [data-ctx-resize=aside]`, -30);
    const st = await read(page);
    assert(Math.abs(st.ctx.width - fx.open.ctx.width - 40) <= 6, `the list did not widen by its drag: ${fx.open.ctx.width} to ${st.ctx.width}`);
    assert(Math.abs(st.aside.width - fx.open.aside.width - 30) <= 6, `the aside did not widen by its drag: ${fx.open.aside.width} to ${st.aside.width}`);
    fx.open = st;
  });

  await run("the list's button folds it to a strip, the thread takes the width", async () => {
    await page.click(`${CTX} [data-ctx-fold]`);
    await sleep(150);
    const st = await read(page);
    assert(st.ctx.width <= 48 && !st.ctx.content && !st.ctx.handle, `the list is not a strip: ${JSON.stringify(st.ctx)}`);
    assert(st.ctx.button && st.ctx.atFoot && st.ctx.expanded === "false" && st.ctx.label === "Expand the list" && st.ctx.icon === "ti-chevrons-right", `the strip's button: ${JSON.stringify(st.ctx)}`);
    assert(st.main - fx.open.main >= fx.open.ctx.width - st.ctx.width - 3, `the thread did not take the width: ${fx.open.main} to ${st.main}`);
    assert(await stored(page, CTX_KEY) === "1", "the list's fold is not stored");
    assert(await stored(page, ASIDE_KEY) === null, "the list's fold stored the aside's");
  });

  await run("the aside's button folds it to a strip, the thread takes that width too", async () => {
    const before = await read(page);
    await page.click(`${ASIDE} [data-ctx-fold=aside]`);
    await sleep(150);
    const st = await read(page);
    assert(st.aside.width <= 48 && !st.aside.content && !st.aside.handle, `the aside is not a strip: ${JSON.stringify(st.aside)}`);
    assert(st.aside.button && st.aside.atFoot && st.aside.expanded === "false" && st.aside.label === "Expand Watching" && st.aside.icon === "ti-chevrons-left", `the strip's button: ${JSON.stringify(st.aside)}`);
    assert(st.main - before.main >= before.aside.width - st.aside.width - 3, `the thread did not take the width: ${before.main} to ${st.main}`);
    assert(await stored(page, ASIDE_KEY) === "1", "the aside's fold is not stored");
  });

  await run("a reload shows both strips from the first frame", async () => {
    await page.reload();
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await page.waitForFunction(() => window.__frames.length >= 60, null, { timeout: 10000 });
    const frames = await page.evaluate(() => window.__frames);
    const open = frames.filter((f) => (f.ctx > 48 || f.rows) || (f.aside > 48 || f.tabs));
    assert(frames.length && !open.length, `${open.length} of ${frames.length} frames showed an open panel, first ${JSON.stringify(open[0])}`);
    const st = await read(page);
    assert(st.ctx.expanded === "false" && st.aside.expanded === "false", "the buttons do not say folded after the reload");
  });

  await run("the strips open again at their dragged widths, the handles still drag", async () => {
    await page.click(`${CTX} [data-ctx-fold]`);
    await page.click(`${ASIDE} [data-ctx-fold=aside]`);
    await sleep(150);
    let st = await read(page);
    assert(Math.abs(st.ctx.width - fx.open.ctx.width) <= 2 && st.ctx.content && st.ctx.handle, `the list came back at ${st.ctx.width}, not ${fx.open.ctx.width}`);
    assert(Math.abs(st.aside.width - fx.open.aside.width) <= 2 && st.aside.content && st.aside.handle, `the aside came back at ${st.aside.width}, not ${fx.open.aside.width}`);
    assert(st.ctx.expanded === "true" && st.aside.expanded === "true", "the buttons do not say expanded");
    assert(await stored(page, CTX_KEY) === null && await stored(page, ASIDE_KEY) === null, "an open panel is still stored folded");
    await drag(page, `${CTX} > [data-ctx-resize]`, -20);
    await drag(page, `${ASIDE} > [data-ctx-resize=aside]`, 20);
    st = await read(page);
    assert(Math.abs(fx.open.ctx.width - 20 - st.ctx.width) <= 6 && Math.abs(fx.open.aside.width - 20 - st.aside.width) <= 6, `the handles did not drag: ${st.ctx.width} ${st.aside.width}`);
  });

  await run("the aside's scroll comes back with it", async () => {
    await page.evaluate(() => {
      const body = document.querySelector(".dc-assistant-aside-body");
      const pad = document.createElement("div");
      pad.style.height = "3000px";
      pad.dataset.foldPad = "";
      body.querySelector("dc-assistant-list.tab-pane.active").append(pad);
      body.scrollTop = 400;
    });
    await sleep(250);
    await page.click(`${ASIDE} [data-ctx-fold=aside]`);
    await page.click(`${ASIDE} [data-ctx-fold=aside]`);
    await sleep(100);
    const top = await page.evaluate(() => Math.round(document.querySelector(".dc-assistant-aside-body").scrollTop));
    await page.evaluate(() => document.querySelector("[data-fold-pad]")?.remove());
    assert(Math.abs(top - 400) <= 2, `the aside came back at scroll ${top}`);
  });

  await run("below xl the aside is the sheet and keeps everything, the list still folds", async () => {
    await page.click(`${CTX} [data-ctx-fold]`);
    await page.click(`${ASIDE} [data-ctx-fold=aside]`);
    await page.setViewportSize({ width: 1100, height: 900 });
    await load(page, fx.url);
    const st = await read(page);
    assert(st.ctx.width <= 48 && st.ctx.button, `the list is not folded at 1100: ${JSON.stringify(st.ctx)}`);
    assert(!st.aside.button, "the aside's fold button shows below xl");
    await page.click("[data-assistant-watching-button]");
    await page.waitForSelector("#assistant-aside.show", { timeout: 5000 });
    await sleep(400);
    const sheet = await page.evaluate(() => {
      const aside = document.querySelector("#assistant-aside");
      return { width: Math.round(aside.getBoundingClientRect().width), tabs: aside.querySelector(".dc-assistant-aside-body").checkVisibility(), fold: !!aside.querySelector("[data-ctx-fold]")?.checkVisibility() };
    });
    assert(sheet.width > 200 && sheet.tabs && !sheet.fold, `the sheet is not whole: ${JSON.stringify(sheet)}`);
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 1360, height: 900 });
  });

  await run("the phone's list sheet does not fold", async () => {
    const mp = await mobilePage();
    await mp.goto(`${BASE}${fx.url}`);
    await mp.evaluate(([a, b]) => { localStorage.setItem(a, "1"); localStorage.setItem(b, "1"); }, [CTX_KEY, ASIDE_KEY]);
    await mp.goto(`${BASE}${fx.url}`);
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await L.dismissUpdate(mp);
    await mp.locator(".dc-tabbar [data-ctx-area=assistants]").first().tap();
    await mp.waitForSelector("[data-ctx-sheet] .dc-ctx [data-assistant-instance]", { state: "visible", timeout: 8000 });
    const sheet = await mp.evaluate(() => {
      const col = document.querySelector("[data-ctx-sheet] .dc-ctx");
      return { rows: col.querySelector(".dc-ctx-body").checkVisibility(), fold: !!col.querySelector("[data-ctx-fold]")?.checkVisibility() };
    });
    assert(sheet.rows && !sheet.fold, `the phone's sheet: ${JSON.stringify(sheet)}`);
  });

  await run("the editor's assistant tab carries no fold button", async () => {
    const html = await page.evaluate(async (u) => (await fetch(`${u}/tab`)).text(), fx.url);
    assert(html.includes("data-assistant-aside") && !html.includes("data-ctx-fold"), "the tab's surface carries a fold button");
  });

  await run("a guest folds alike, under its own keys, apart from the owner's", async () => {
    fx.share = await linkFor(page, fx.id);
    assert(await stored(page, CTX_KEY) === "1" && await stored(page, ASIDE_KEY) === "1", "the owner's panels are not folded before the guest's look");
    const gp = await ctx.newPage();
    L.wirePage(gp, bag);
    try {
      await gp.goto(`${BASE}${fx.share}/assistants/${fx.id}`);
      await gp.waitForSelector(`${CTX} [data-ctx-fold]`, { timeout: 15000 });
      await sleep(300);
      let st = await read(gp);
      assert(st.ctx.width > 150 && st.aside.width > 150, `the owner's folds folded the guest's panels: ${st.ctx.width} ${st.aside.width}`);
      await gp.click(`${CTX} [data-ctx-fold]`);
      await gp.click(`${ASIDE} [data-ctx-fold=aside]`);
      assert(await stored(gp, `dc-guest:${CTX_KEY}`) === "1" && await stored(gp, `dc-guest:${ASIDE_KEY}`) === "1", "the guest's folds are not stored under dc-guest:");
      await gp.reload();
      await gp.waitForSelector(`${CTX} [data-ctx-fold]`, { timeout: 15000 });
      await gp.waitForFunction(() => window.__frames.length >= 60, null, { timeout: 10000 });
      const frames = await gp.evaluate(() => window.__frames);
      const open = frames.filter((f) => f.ctx > 48 || f.aside > 48);
      assert(frames.length && !open.length, `${open.length} of ${frames.length} frames of the guest's reload showed an open panel`);
      st = await read(gp);
      assert(st.ctx.width <= 48 && st.aside.width <= 48 && st.ctx.button && st.aside.button, `the guest's strips: ${JSON.stringify(st)}`);
      await gp.click(`${CTX} [data-ctx-fold]`);
      await gp.click(`${ASIDE} [data-ctx-fold=aside]`);
      assert(await stored(gp, `dc-guest:${CTX_KEY}`) === null && await stored(gp, CTX_KEY) === "1" && await stored(gp, ASIDE_KEY) === "1", "the guest's unfold touched the owner's keys");
    } finally {
      await gp.close().catch(() => {});
    }
  });
});
