const fs = require("fs");
const os = require("os");
const path = require("path");
const L = require("./lib");
const X = require("./browser-extension-fixture");
const R = require("./browser-extension-races");
const { assert, sleep } = L;

// The extension's side panel per tab (internal/browserextension addon.go,
// whose Chrome manifest names no panel for every tab, the addon's
// background.js, which opens a tab's own panel and ends picking and drawing
// in the tab whose panel closed, and panel.js, which keeps to the tab its
// address names), Chromium only, every page granted. Without a Playwright
// viewport a page is as wide as the browser shows it, so a panel beside a tab
// narrows it. The panel is closed through chrome.sidePanel.close, the way its
// X closes it; Chrome tells the worker from version 142 on, the copy whose
// api.js says otherwise takes the path of Firefox and older Chrome, the
// panel's port. Instance and sites as for browser-extension.js.

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
const { TAG, ORIGIN, SITE_A, drawBar, sheet, stroke } = X;
const TOKEN_NAME = `Panel ${TAG}`;
const NOTE_A = `Note of A ${TAG}`;
const NOTE_B = `Note of B ${TAG}`;
const NARROWER = 150;

const stored = (ext, key) => ext.worker.evaluate(async (k) => (await chrome.storage.session.get(k))[k] ?? null, key);
const trayOf = (ext, tabId) => ext.worker.evaluate(async (k) => (await chrome.storage.local.get(k))[k] ?? null, `tray:${tabId}`);
const closePanel = (ext, tabId) => ext.worker.evaluate((id) => chrome.sidePanel.close({ tabId: id }), tabId);
const widthOf = (page) => page.evaluate(() => ({ inner: innerWidth, outer: outerWidth }));
const seenIn = (panel) => panel.eval(() => document.visibilityState);

// What a person sees: the page narrowed beside the panel and the panel's page
// shown, or the page at its whole width.
async function shows(ext, page, panel) {
  const width = await widthOf(page);
  return { beside: width.outer - width.inner >= NARROWER, seen: panel ? await seenIn(panel) : "", tabs: await X.panelTabs(ext) };
}

// A tab shown without a panel keeps its whole width: read after the browser
// had time to lay it out anew.
async function settled(ext, page, panel) {
  await sleep(700);
  return shows(ext, page, panel);
}

const besideIt = (ext, page, panel, label) => X.until(() => shows(ext, page, panel), (v) => v.beside && v.seen === "visible", label);

async function takesClicks(page, selector) {
  const before = await page.evaluate(() => window.clicks);
  await page.click(selector);
  return (await page.evaluate(() => window.clicks)) > before;
}

const trayShown = async (panel) => ({ ...(await X.panelState(panel)), chips: (await X.chips(panel)).map((one) => one.title).join("|") });

async function open(ext, url) {
  const page = await ext.context.newPage();
  await page.goto(url);
  return { page, id: await X.tabIdOf(ext, page) };
}

async function pickWithNote(ext, tab, panel, selector, note) {
  await X.until(() => X.panelState(panel), (p) => p.picking, "the button did not pick");
  await X.pickAt(tab.page, selector);
  await panel.click("[data-note]");
  await panel.type(note);
  await X.until(() => trayOf(ext, tab.id), (t) => t && t.note === note && t.items.length === 1, "the pick and the note did not reach the tray");
}

async function startDrawing(ext, tab) {
  const panel = await X.openPanel(ext, tab.page);
  await panel.click("[data-draw]");
  await X.until(() => drawBar(panel), (d) => d.on, "Draw did not start");
  const fix = await X.boxOf(tab.page, "#fix");
  await stroke(tab.page, { x: fix.x - 10, y: fix.y + fix.height / 2 }, { x: fix.x + fix.width + 10, y: fix.y + fix.height / 2 });
  await X.until(() => stored(ext, `draw:${tab.id}`), (d) => d && d.on && d.count === 1, "the mark did not land");
  return panel;
}

async function pickingEnded(ext, tab, selector, note) {
  await X.until(() => stored(ext, `pick:${tab.id}`), (p) => p && !p.on && !p.resume, "picking went on after the tab's panel closed");
  const tray = await trayOf(ext, tab.id);
  assert(tray && tray.note === note && tray.items.length === 1 && tray.items[0].item.selector === selector, `the tray or the note went with the panel: ${JSON.stringify(tray)?.slice(0, 300)}`);
  const outline = await X.overlay(tab.page);
  assert(!outline.host || (!outline.glass.shown && !outline.hover.shown), `the picker stays over the page: ${JSON.stringify(outline)}`);
  assert(await takesClicks(tab.page, selector), "the tab takes no click after its panel closed");
}

async function drawingEnded(ext, tab) {
  await X.until(() => stored(ext, `draw:${tab.id}`), (d) => d && !d.on && d.count === 1, "drawing went on after the tab's panel closed, or its mark went");
  const kept = await sheet(tab.page);
  assert(kept.host && kept.canvas && !kept.glass, `the drawing did not stay, or its glass did: ${JSON.stringify(kept)}`);
  assert(await takesClicks(tab.page, "#fix"), "the drawing tab takes no click after its panel closed");
}

async function stillDrawing(ext, tab, panel) {
  const state = await stored(ext, `draw:${tab.id}`);
  const glass = await sheet(tab.page);
  assert(state?.on && state.count === 1 && glass.glass && (await drawBar(panel)).on, `the other tab stopped drawing: ${JSON.stringify({ state, glass })}`);
}

function otherPanel() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), `dc-ext-other-${TAG}-`));
  fs.writeFileSync(path.join(dir, "manifest.json"), JSON.stringify({ manifest_version: 3, name: "Another panel", version: "1.0", permissions: ["sidePanel"], action: {}, side_panel: { default_path: "other.html" }, background: { service_worker: "other.js" } }));
  fs.writeFileSync(path.join(dir, "other.html"), "<!doctype html><title>Another panel</title><p>Another panel</p>");
  fs.writeFileSync(path.join(dir, "other.js"), "chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true });\n");
  return dir;
}

async function main() {
  const results = [];
  const bag = { consoleErrors: [], pageErrors: [], cdnNoise: [] };
  const run = async (name, fn) => {
    if (!(process.env.CHECK ? process.env.CHECK.split(",").some((t) => name.toLowerCase().includes(t.trim().toLowerCase())) : true)) return;
    const t0 = Date.now();
    try { const d = await fn(); results.push({ name: `[chromium] ${name}`, status: "PASS", detail: d || "", ms: Date.now() - t0 }); }
    catch (e) { results.push({ name: `[chromium] ${name}`, status: "FAIL", detail: e.message.split("\n")[0], ms: Date.now() - t0 }); }
  };
  const sites = await X.start(ORIGIN);
  const browser = await L.launch("chromium");
  const ctx = await L.newDesktop(browser, "chromium");
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  const s = { dirs: [], exts: [], panels: [] };
  const keep = (panel) => {
    s.panels.push(panel);
    return panel;
  };
  try {
    await L.login(page);
    await L.dismissUpdate(page);
    s.token = await X.makeToken(page, TOKEN_NAME);
    s.files = X.unzip((await X.download(page, "chrome")).bytes);
    s.dir = X.unpack(s.files, X.EVERY_PAGE);
    s.dirs.push(s.dir);
    s.ext = await X.launchWith(s.dir, { scale: 1 });
    s.exts.push(s.ext);
    const set = await X.setUp(s.ext, ORIGIN, s.token);
    assert(!set.error, set.said);
    await set.page.close();
    s.a = await open(s.ext, `${SITE_A}/plain`);
    s.b = await open(s.ext, `${SITE_A}/second`);

    await run("the zip names no panel for every tab and the browser shows none before the button is pressed", async () => {
      const manifest = JSON.parse(s.files["manifest.json"]);
      const global = await s.ext.worker.evaluate(() => chrome.sidePanel.getOptions({}));
      const a = await shows(s.ext, s.a.page);
      const b = await shows(s.ext, s.b.page);
      assert(!manifest.side_panel && manifest.permissions.includes("sidePanel") && !global.path && !a.beside && !b.beside && a.tabs.length === 0, JSON.stringify({ side: manifest.side_panel, global, a, b }));
    });

    await run("the button opens the panel in its tab alone: the tab narrows beside it, another tab of the window shows none at its whole width and no picker", async () => {
      await X.press(s.ext, s.a.page);
      s.panelA = keep(await X.panelOf(s.ext, s.a.page));
      await X.until(() => X.panelState(s.panelA), (p) => p.picking, "the button did not pick");
      await X.pickAt(s.a.page, "#buy");
      await X.until(() => X.chips(s.panelA), (c) => c.length === 1, "no pick in A");
      await s.panelA.click("[data-note]");
      await s.panelA.type(NOTE_A);
      await X.until(() => trayOf(s.ext, s.a.id), (t) => t && t.note === NOTE_A, "the note of A was not kept");
      const inA = await besideIt(s.ext, s.a.page, s.panelA, "A's panel does not stand beside it");
      assert(JSON.stringify(inA.tabs) === JSON.stringify([s.a.id]), JSON.stringify(inA));
      await s.b.page.bringToFront();
      await X.until(() => seenIn(s.panelA), (v) => v === "hidden", "A's panel stayed in view in B");
      const inB = await settled(s.ext, s.b.page, s.panelA);
      assert(!inB.beside && JSON.stringify(inB.tabs) === JSON.stringify([s.a.id]) && !(await X.overlay(s.b.page)).host, JSON.stringify(inB));
    });

    await run("back in the first tab its panel shows again with that tab's tray, note and picking", async () => {
      await s.a.page.bringToFront();
      const back = await besideIt(s.ext, s.a.page, s.panelA, "A's panel did not show again");
      const state = await trayShown(s.panelA);
      assert(state.chips === "#buy" && state.note === NOTE_A && state.picking && (await X.overlay(s.a.page)).glass.shown, JSON.stringify({ back, state }));
    });

    await run("a second tab's panel holds its own tray, note and mode, each tab shows its own panel", async () => {
      await X.press(s.ext, s.b.page);
      s.panelB = keep(await X.panelOf(s.ext, s.b.page));
      await X.until(() => X.panelState(s.panelB), (p) => p.picking, "the button did not pick in B");
      await X.pickAt(s.b.page, "#other");
      await s.panelB.click("[data-note]");
      await s.panelB.type(NOTE_B);
      await s.b.page.keyboard.press("Escape");
      const inB = await X.until(() => trayShown(s.panelB), (p) => p.chips === "#other" && p.note === NOTE_B && !p.picking, "B's panel did not take its pick and note");
      await X.until(() => shows(s.ext, s.b.page, s.panelB), (v) => v.beside && v.seen === "visible", "B's own panel does not stand beside it");
      assert((await seenIn(s.panelA)) === "hidden", `A's panel shows in B: ${JSON.stringify(inB)}`);
      await s.a.page.bringToFront();
      await X.until(async () => [await seenIn(s.panelA), await seenIn(s.panelB)], ([a, b]) => a === "visible" && b === "hidden", "A's panel did not take the place of B's");
      const inA = await trayShown(s.panelA);
      assert(inA.chips === "#buy" && inA.note === NOTE_A && inA.picking && JSON.stringify(await X.panelTabs(s.ext)) === JSON.stringify([s.a.id, s.b.id].sort((x, y) => x - y)), JSON.stringify(inA));
    });

    await run("a reload and another page keep the tab's panel open with its tray and note, picking goes on", async () => {
      await s.a.page.bringToFront();
      await s.a.page.reload();
      await X.until(() => X.overlay(s.a.page), (o) => o.host && o.glass.shown, "no picker after the reload");
      const reloaded = { view: await besideIt(s.ext, s.a.page, s.panelA, "A's panel went with the reload"), state: await trayShown(s.panelA) };
      assert(reloaded.view.beside && reloaded.view.seen === "visible" && reloaded.state.chips === "#buy" && reloaded.state.note === NOTE_A && reloaded.state.picking, JSON.stringify(reloaded));
      await s.a.page.goto(`${SITE_A}/edge`);
      await X.until(() => X.overlay(s.a.page), (o) => o.host && o.glass.shown, "no picker on the other page");
      const moved = { view: await besideIt(s.ext, s.a.page, s.panelA, "A's panel went with the other page"), state: await trayShown(s.panelA) };
      assert(moved.view.beside && moved.view.seen === "visible" && moved.state.chips === "#buy" && moved.state.note === NOTE_A && moved.state.picking, JSON.stringify(moved));
      await s.a.page.goto(`${SITE_A}/plain`);
      await X.until(() => X.overlay(s.a.page), (o) => o.host && o.glass.shown, "no picker back on the first page");
    });

    await run("a new tab starts closed, also one a page with its panel opens", async () => {
      s.c = await open(s.ext, `${SITE_A}/second?c=1`);
      const fresh = await settled(s.ext, s.c.page);
      await s.a.page.bringToFront();
      const [opened] = await Promise.all([s.ext.context.waitForEvent("page"), s.a.page.evaluate((url) => window.open(url), `${SITE_A}/second?opened=1`)]);
      await opened.waitForLoadState("load");
      const child = await settled(s.ext, opened);
      const childTab = await X.tabIdOf(s.ext, opened);
      assert(!fresh.beside && !fresh.tabs.includes(s.c.id) && !child.beside && !child.tabs.includes(childTab) && !(await X.overlay(opened)).host, JSON.stringify({ fresh, child }));
      await opened.close();
    });

    await run("a tab moved to another window keeps its panel there, the window it left shows the panel of the tab in front or none", async () => {
      const win = await s.ext.worker.evaluate((id) => chrome.windows.create({ tabId: id }).then((w) => w.id), s.b.id);
      await s.b.page.bringToFront();
      const moved = await besideIt(s.ext, s.b.page, s.panelB, "B's panel did not go along to the new window");
      const state = await trayShown(s.panelB);
      assert(state.chips === "#other" && state.note === NOTE_B && (await s.ext.worker.evaluate((id) => chrome.tabs.get(id).then((t) => t.windowId), s.b.id)) === win, JSON.stringify({ moved, state }));
      await s.c.page.bringToFront();
      assert(!(await settled(s.ext, s.c.page)).beside, "the window B left shows a panel in a tab without one");
      await s.a.page.bringToFront();
      await besideIt(s.ext, s.a.page, s.panelA, "A lost its panel when B left the window");
    });

    await run("closing the panel in a tab ends picking and drawing there alone: the page takes clicks again, the tray and the note stay, the other tabs keep their panel and their mode; opened again it shows the pick and the note but neither mode", async () => {
      s.d = await open(s.ext, `${SITE_A}/draw`);
      const drawing = keep(await startDrawing(s.ext, s.d));
      await X.press(s.ext, s.c.page);
      const picking = keep(await X.panelOf(s.ext, s.c.page));
      await X.until(() => X.panelState(picking), (p) => p.picking, "the button did not pick in C");
      await s.a.page.bringToFront();
      assert((await stored(s.ext, `pick:${s.a.id}`)).on, "A stopped picking");
      await closePanel(s.ext, s.a.id);
      await X.until(() => X.panelTabs(s.ext), (tabs) => !tabs.includes(s.a.id), "A's panel stayed open");
      await X.until(() => shows(s.ext, s.a.page), (v) => !v.beside, "A stays narrowed after its panel closed");
      await pickingEnded(s.ext, s.a, "#buy", NOTE_A);
      assert((await stored(s.ext, `pick:${s.c.id}`)).on && (await X.panelTabs(s.ext)).includes(s.c.id), "picking ended in C, or C's panel went");
      await stillDrawing(s.ext, s.d, drawing);
      await s.d.page.bringToFront();
      await besideIt(s.ext, s.d.page, drawing, "the drawing tab lost its panel");
      await closePanel(s.ext, s.d.id);
      await X.until(() => X.panelTabs(s.ext), (tabs) => !tabs.includes(s.d.id), "the drawing tab's panel stayed open");
      await drawingEnded(s.ext, s.d);
      assert((await stored(s.ext, `pick:${s.c.id}`)).on, "picking ended in C when the drawing tab's panel closed");
      await s.ext.worker.evaluate(() => chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true }));
      await X.press(s.ext, s.a.page);
      await s.ext.worker.evaluate(() => chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: false }));
      const again = keep(await X.panelOf(s.ext, s.a.page));
      const state = await X.until(() => trayShown(again), (p) => p.chips === "#buy", "the panel opened again lost the pick");
      assert(!state.picking && state.note === NOTE_A, JSON.stringify(state));
      await besideIt(s.ext, s.a.page, again, "A's panel opened again does not stand beside it");
      await s.c.page.bringToFront();
      await s.c.page.keyboard.press("Escape");
      await X.until(() => X.panelState(picking), (p) => !p.picking, "Escape did not end picking in C");
    });

    await run("a press counts although the panel draws itself anew before it ends: on a chip, on an entry's + while the page logs on, on a chip's ×", async () => {
      const e = await open(s.ext, `${SITE_A}/plain?press`);
      const panel = keep(await X.openPanel(s.ext, e.page));
      await panel.click("[data-pick]");
      for (const [n, selector] of ["#buy", "h1"].entries()) {
        await X.until(() => X.panelState(panel), (p) => p.picking, "Pick did not start");
        await X.pickAt(e.page, selector);
        await X.until(() => X.chips(panel), (c) => c.length === n + 1 && c.at(-1).active, `the pick of ${selector} made no chip`);
      }
      const [first, second] = await X.chips(panel);
      await R.pressOver(panel, `[data-key="${first.key}"] [data-chip-show]`);
      await X.until(() => X.chips(panel), (c) => c[0].active && !c[1].active, "the press on the chip was lost", 3000);
      await e.page.evaluate(() => console.error("Before the press"));
      await R.untilLogged(panel, "Before the press");
      await R.pressOver(panel, "[data-log-id] [data-log-add]", async () => {
        await e.page.evaluate(() => console.error("During the press"));
        await R.untilLogged(panel, "During the press");
      });
      await X.until(() => X.chips(panel), (c) => c.length === 3 && c[2].title === "Before the press", "the press on the entry's + was lost", 3000);
      await R.pressOver(panel, `[data-key="${second.key}"] [data-chip-remove]`);
      const left = await X.until(() => X.chips(panel), (c) => c.length === 2, "the press on the chip's × was lost", 3000);
      assert(left[0].key === first.key && left[1].title === "Before the press", JSON.stringify(left));
    });

    await run("an entry the page logs while its panel loads stays listed", async () => {
      const e = await open(s.ext, `${SITE_A}/plain?load`);
      const panel = keep(await X.openPanel(s.ext, e.page));
      await e.page.evaluate(() => console.error("Before the load"));
      await R.untilLogged(panel, "Before the load");
      await R.loadOver(panel, async () => {
        await e.page.evaluate(() => console.error("During the load"));
        await R.untilLogged(panel, "During the load");
      });
      const list = await R.logged(panel);
      assert(list.join() === "Before the load,During the load", `the console lists ${JSON.stringify(list)}`);
    });

    await run("a picture, a note and the Send menu opened while the panel loads a second time stay", async () => {
      const e = await open(s.ext, `${SITE_A}/draw?twice`);
      const panel = keep(await startDrawing(s.ext, e));
      await panel.click("[data-picture-add]");
      await X.until(() => X.chips(panel), (c) => c.length === 1, "the drawing made no chip");
      const draw = async (on) => {
        await panel.eval((id) => { void chrome.runtime.sendMessage({ op: "draw", tabId: id.tab, on: id.on }); }, { tab: e.id, on });
        await X.until(() => stored(s.ext, `draw:${e.id}`), (d) => d && d.on === on, `drawing did not go ${on ? "on" : "off"}`);
      };
      const shown = () => panel.eval(() => ({
        picture: !document.querySelector("[data-preview]").hidden && Boolean(document.querySelector("[data-preview-image]")?.naturalWidth),
        note: document.querySelector("[data-note]").value,
        menu: [...document.querySelectorAll("[data-menu]")].some((menu) => !menu.hidden && menu.getBoundingClientRect().height > 0),
      }));
      await R.loadTwice(panel, () => draw(false), async () => {
        await panel.click("[data-chip-show]");
        await X.until(shown, (now) => now.picture, "the click on the chip opened no picture");
        await panel.click("[data-note]");
        await panel.type("still typing");
      });
      const typed = await shown();
      assert(typed.picture && typed.note === "still typing", `after the second load: ${JSON.stringify(typed)}`);
      await R.loadTwice(panel, () => draw(true), async () => {
        await panel.click("[data-send]");
        await X.until(shown, (now) => now.menu, "Send opened no menu");
      });
      const sending = await shown();
      assert(sending.menu && sending.note === "still typing", `after the second load: ${JSON.stringify(sending)}`);
    });

    await run("another extension's side panel taking a tab's place ends picking in that tab alone, its page takes clicks again", async () => {
      const other = otherPanel();
      s.dirs.push(other);
      const ext = await X.launchWith(s.dir, { beside: [other] });
      s.exts.push(ext);
      const a = await open(ext, `${SITE_A}/plain`);
      const b = await open(ext, `${SITE_A}/second`);
      await X.press(ext, a.page);
      const panelA = keep(await X.panelOf(ext, a.page));
      await X.until(() => X.panelState(panelA), (p) => p.picking, "the button did not pick in A");
      await X.press(ext, b.page);
      const panelB = keep(await X.panelOf(ext, b.page));
      await X.until(() => X.panelState(panelB), (p) => p.picking, "the button did not pick in B");
      await a.page.bringToFront();
      const otherId = new URL((await X.until(() => ext.context.serviceWorkers().find((one) => one.url().endsWith("/other.js")), Boolean, "the other extension has no worker")).url()).host;
      const { targetInfos } = await ext.session.send("Target.getTargets", { filter: [{ type: "tab" }] });
      await ext.session.send("Extensions.triggerAction", { id: otherId, targetId: targetInfos.find((one) => one.url === `${SITE_A}/plain`).targetId });
      await X.until(() => stored(ext, `pick:${a.id}`), (p) => p && !p.on, "picking went on behind the other panel");
      assert((await seenIn(panelA)) === "hidden", "the extension's panel is not the one hidden");
      assert(await takesClicks(a.page, "#buy"), "the page takes no click behind the other panel");
      await X.until(() => X.panelState(panelA), (p) => !p.picking, "the hidden panel still says it picks");
      assert((await stored(ext, `pick:${b.id}`)).on, "picking ended in B too");
    });

    await run("as in Firefox and Chrome before 142, the panel's port ends picking and drawing in its own tab once it closes, the tray and the note stay, while another tab's panel draws on", async () => {
      const source = String(s.files["api.js"]);
      const told = "export const PANEL_CLOSED = Boolean(api.sidePanel?.onClosed);";
      assert(source.includes(told), "api.js no longer asks for Chrome's event");
      const dir = X.unpack(s.files, X.EVERY_PAGE, { "api.js": source.replace(told, "export const PANEL_CLOSED = false;") });
      s.dirs.push(dir);
      const ext = await X.launchWith(dir);
      s.exts.push(ext);
      const a = await open(ext, `${SITE_A}/plain`);
      await X.press(ext, a.page);
      const panelA = keep(await X.panelOf(ext, a.page));
      await pickWithNote(ext, a, panelA, "#buy", NOTE_A);
      const d = await open(ext, `${SITE_A}/draw`);
      const drawing = keep(await startDrawing(ext, d));
      await a.page.bringToFront();
      await sleep(300);
      await closePanel(ext, a.id);
      await X.until(() => X.panelTabs(ext), (tabs) => !tabs.includes(a.id), "A's panel stayed open");
      await pickingEnded(ext, a, "#buy", NOTE_A);
      await stillDrawing(ext, d, drawing);
      await d.page.bringToFront();
      await closePanel(ext, d.id);
      await drawingEnded(ext, d);
    });
  } catch (e) {
    results.push({ name: "[chromium] FATAL", status: "FAIL", detail: e.stack || e.message });
  } finally {
    try {
      for (const panel of s.panels) await panel.close();
      for (const ext of s.exts) await ext.close();
      for (const dir of s.dirs) fs.rmSync(dir, { recursive: true, force: true });
      await X.revokeToken(page, TOKEN_NAME);
    } catch (e) {
      results.push({ name: "[chromium] cleanup", status: "FAIL", detail: e.message });
    }
    sites.close();
    await ctx.close().catch(() => {});
    await browser.close().catch(() => {});
  }
  process.exit(L.report("BROWSER EXTENSION PANEL", results, bag) ? 1 : 0);
}

main();
