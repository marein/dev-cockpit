const L = require("./lib");
const { BASE, assert, sleep } = L;

// The fold of the list column (`list_fold.gohtml`, `dc-list-fold`, `@dc/ctx`,
// the inline script of `app_start.gohtml`, `.dc-app[data-list-folded]`),
// Chromium only. From lg up the first control of the work head beside a list
// column folds the column away and brings it back: on Projects, Terminals (a
// shell's page), an assistant, Docs, Settings and a settings page with a head
// of its own, never on the editor or a page without a column. Real visibility
// of the column, the work column taking the rail's edge, both icons, the
// label, title, aria-expanded and the focus after a click and after Enter and
// Space. The fold per area across a boosted navigation and a reload, a sampler
// of every frame proving a folded column never paints (and painting an open
// one), the dragged width and the exact scroll position back after an unfold,
// the remembered scroll of the projects column and the active row in view
// after a reload that came back folded, the toggle's words after an assistant
// swapped its surface in, the shell's terminal refitting to the new width both
// ways (its resize posts and the screen's box), the window between lg and xl
// (1100px), a desktop window narrowed to 390px, a 390px phone with a folded
// key where nothing changes and the list sheet opens as before, the settings
// and the docs column at their kept scroll after a click, Back and a reload,
// the docs with the topic of the address on the page, a settings row outside
// the kept scroll brought just into view, and a guest of a link whose fold stands apart from the owner's in the same browser. Needs
// a throwaway instance; it makes a project, two shells, sibling directories
// that fill the projects column, an assistant and a link, and removes them.

const TAG = Date.now().toString(36);
const PROJECT = `lfold${TAG}`;
const MANY = `lfold${TAG}x`;
const SHORT = { width: 1360, height: 420 };
const WIDE = { width: 1360, height: 900 };

async function postAs(page, path, body, { json = false } = {}) {
  return page.evaluate(async ({ path, body, json }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(path, {
      method: "POST",
      headers: { "X-CSRF-Token": token, Accept: "application/json", ...(json ? { "Content-Type": "application/json" } : {}) },
      body: json ? JSON.stringify(body) : new URLSearchParams(body),
    });
    return { ok: res.ok, status: res.status, text: await res.text() };
  }, { path, body, json });
}

async function shellRun(page, id, command) {
  const marker = `done-${TAG}-${Math.random().toString(36).slice(2, 8)}`;
  const res = await postAs(page, `/shells/${id}/input`, { items: [{ text: `${command}; echo ${marker}` }, { control: "enter" }] }, { json: true });
  assert(res.ok, `typing into shell ${id} answered ${res.status}`);
  const until = Date.now() + 15000;
  while (Date.now() < until) {
    const text = await page.evaluate(async (p) => {
      const r = await fetch(p, { headers: { Accept: "application/json" } });
      return r.ok ? (await r.json()).text : "";
    }, `/shells/${id}/copy?lines=200`);
    if (new RegExp(`\\n${marker}`).test(text)) return;
    await sleep(300);
  }
  throw new Error(`${command} never finished`);
}

function readFold(page) {
  return page.evaluate(() => {
    const app = document.querySelector(".dc-app");
    const ctx = app.querySelector(":scope > .dc-ctx");
    const work = app.querySelector(":scope > .dc-work");
    const rail = app.querySelector(":scope > .dc-rail");
    const shown = (el) => Boolean(el) && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().width > 0;
    const buttons = [...document.querySelectorAll("[data-fold-list]")];
    const btn = buttons.find(shown) || work?.querySelector(".dc-work-head [data-fold-list]") || null;
    const head = btn?.closest(".dc-work-head");
    const boxes = (el) => (getComputedStyle(el).display === "contents" ? [...el.children].flatMap(boxes) : [el]);
    const first = head ? [...head.children].flatMap(boxes).find(shown) : null;
    const body = ctx?.querySelector(".dc-ctx-body");
    const active = ctx?.querySelector(".dc-ctx-body .active");
    const inView = (row) => {
      if (!row || !shown(body)) return false;
      const r = row.getBoundingClientRect();
      const b = body.getBoundingClientRect();
      return r.height > 0 && r.top >= b.top - 1 && r.bottom <= b.bottom + 1;
    };
    return {
      area: app.dataset.area,
      folded: app.hasAttribute("data-list-folded"),
      ctx: Boolean(ctx),
      ctxShown: shown(ctx),
      ctxWidth: ctx ? Math.round(ctx.getBoundingClientRect().width) : 0,
      workLeft: work ? Math.round(work.getBoundingClientRect().left) : -1,
      workWidth: work ? Math.round(work.getBoundingClientRect().width) : -1,
      railRight: rail && shown(rail) ? Math.round(rail.getBoundingClientRect().right) : 0,
      shownButtons: buttons.filter(shown).length,
      btnShown: shown(btn),
      btnFirst: Boolean(btn) && first === btn,
      btnOffset: btn && head ? Math.round(btn.getBoundingClientRect().left - head.getBoundingClientRect().left) : -1,
      collapseIcon: shown(btn?.querySelector(".ti-layout-sidebar-left-collapse")),
      expandIcon: shown(btn?.querySelector(".ti-layout-sidebar-left-expand")),
      expanded: btn?.getAttribute("aria-expanded") || "",
      label: btn?.getAttribute("aria-label") || "",
      title: btn?.title || "",
      tabIndex: btn ? btn.tabIndex : -1,
      focused: Boolean(btn) && document.activeElement === btn,
      scrollTop: body ? Math.round(body.scrollTop) : -1,
      scrollRange: body ? body.scrollHeight - body.clientHeight : 0,
      activeInView: inView(active),
      hasActive: Boolean(active),
      stored: localStorage.getItem(`dc-ctx-list-fold:${app.dataset.area}`),
      guestStored: localStorage.getItem(`dc-guest:dc-ctx-list-fold:${app.dataset.area}`),
      viewport: window.innerWidth,
    };
  });
}

function assertOpen(s, where) {
  assert(!s.folded && s.ctxShown && s.ctxWidth > 150, `${where}: the column does not stand open: ${JSON.stringify(s)}`);
  assert(s.workLeft >= s.railRight + s.ctxWidth - 1, `${where}: the work column overlaps the list: ${JSON.stringify(s)}`);
  assert(s.btnShown && s.btnFirst && s.btnOffset <= 16, `${where}: the toggle is not the head's first control: ${JSON.stringify(s)}`);
  assert(s.collapseIcon && !s.expandIcon, `${where}: the open column wears the wrong icon: ${JSON.stringify(s)}`);
  assert(s.expanded === "true" && s.label === "Hide the list" && s.title === "Hide the list", `${where}: the open toggle says ${s.expanded} ${s.label} ${s.title}`);
  assert(s.shownButtons === 1 && s.tabIndex === 0, `${where}: ${s.shownButtons} toggles, tab index ${s.tabIndex}`);
}

function assertFolded(s, where) {
  assert(s.folded && !s.ctxShown && s.ctxWidth === 0, `${where}: the column still shows: ${JSON.stringify(s)}`);
  assert(Math.abs(s.workLeft - s.railRight) <= 1 && Math.abs(s.workWidth - (s.viewport - s.railRight)) <= 1, `${where}: the work column does not take the freed width: ${JSON.stringify(s)}`);
  assert(s.btnShown && s.btnFirst && s.btnOffset <= 16, `${where}: the folded toggle is not the head's first control: ${JSON.stringify(s)}`);
  assert(s.expandIcon && !s.collapseIcon, `${where}: the folded column wears the wrong icon: ${JSON.stringify(s)}`);
  assert(s.expanded === "false" && s.label === "Show the list" && s.title === "Show the list", `${where}: the folded toggle says ${s.expanded} ${s.label} ${s.title}`);
}

const toggle = (page) => page.locator(".dc-work-head [data-fold-list]:visible");

async function clickFold(page, want, where) {
  await toggle(page).click();
  const s = await readFold(page);
  if (want === "folded") assertFolded(s, where);
  else assertOpen(s, where);
  assert(s.focused, `${where}: the focus left the toggle`);
  return s;
}

async function open(page, path, ready = ".dc-work-head") {
  await page.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector(ready, { timeout: 15000 });
  await page.waitForFunction(() => customElements.get("dc-ctx-sheet") && customElements.get("dc-list-fold"), null, { timeout: 15000 });
}

const resetFrames = (page) => page.evaluate(() => { window.__ctxFrames = []; });
const readFrames = (page, area) => page.evaluate((a) => window.__ctxFrames.filter((f) => f.area === a).map((f) => f.shown), area);

L.runFeature("LIST COLUMN FOLD", async ({ ctx, page, run, mobilePage }) => {
  await ctx.addInitScript(() => {
    window.__ctxFrames = [];
    const tick = () => {
      const column = document.querySelector(".dc-app > .dc-ctx");
      if (column) window.__ctxFrames.push({ area: column.parentElement.dataset.area, shown: column.getClientRects().length > 0 && getComputedStyle(column).display !== "none" });
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
  const shells = [];
  let parent = "";
  let assistant = "";
  let linkName = "";
  try {
    await L.createProject(page, PROJECT);
    parent = (await L.projectPath(page, PROJECT)).replace(/\/[^/]+$/, "");
    shells.push(await L.createShell(page, PROJECT));
    shells.push(await L.createShell(page, PROJECT));
    const shellId = (url) => new URL(url).pathname.split("/").pop();
    await shellRun(page, shellId(shells[0]), `for i in $(seq 10 25); do mkdir -- '${parent}/${MANY}'$i || exit 1; done`);
    await page.evaluate(() => Object.keys(localStorage).filter((k) => /^(dc-guest:)?dc-ctx-(list-fold|width|scroll):/.test(k)).forEach((k) => localStorage.removeItem(k)));

    await run("desktop: every page with a column carries the toggle first in its head", async () => {
      const made = await postAs(page, "/assistants/new", { form: "new", coder: "claude" });
      assistant = (JSON.parse(made.text || "{}").id) || "";
      assert(assistant, `no assistant for the check: ${made.status} ${made.text.slice(0, 200)}`);
      const pages = [["/projects", "projects"], [new URL(shells[0]).pathname, "terminals"], [`/assistants/${assistant}`, "assistants"], ["/triggers", "triggers"], ["/docs", "docs"], ["/settings/terminals", "settings"], ["/settings/projects/tags", "settings"]];
      for (const [path, area] of pages) {
        await open(page, path);
        const s = await readFold(page);
        assert(s.area === area, `${path} stands in ${s.area}`);
        assertOpen(s, path);
      }
      return pages.map(([path]) => path).join(" ");
    });

    await run("desktop: no toggle on the editor or a page without a column", async () => {
      for (const path of [`/projects/${PROJECT}/editor`, "/costs", "/projects/new"]) {
        await page.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector(".dc-app", { timeout: 15000 });
        await sleep(400);
        const s = await readFold(page);
        assert(!s.ctx && s.shownButtons === 0, `${path} shows ${s.shownButtons} toggles beside ${s.ctx ? "a" : "no"} column`);
        if (path.endsWith("/editor")) {
          await page.waitForSelector("[data-editor-drawer-toggle]", { state: "visible", timeout: 15000 });
          assert(await page.locator("[data-editor-drawer-toggle]:visible").count() === 1, "the editor's own tree toggle is not alone");
        }
      }
    });

    await run("desktop: a click folds every column away and back, the focus stays", async () => {
      const pages = ["/projects", new URL(shells[0]).pathname, `/assistants/${assistant}`, "/docs", "/settings/terminals"];
      for (const path of pages) {
        await open(page, path);
        const folded = await clickFold(page, "folded", path);
        assert(folded.stored === "1", `${path}: the fold is not kept: ${folded.stored}`);
        const back = await clickFold(page, "open", path);
        assert(back.stored === null, `${path}: an open column still stores ${back.stored}`);
      }
    });

    await run("desktop: Enter and Space fold and unfold from the keyboard", async () => {
      await open(page, "/docs");
      await toggle(page).focus();
      await page.keyboard.press("Enter");
      let s = await readFold(page);
      assertFolded(s, "Enter");
      assert(s.focused, "Enter took the focus off the toggle");
      await page.keyboard.press("Space");
      s = await readFold(page);
      assertOpen(s, "Space");
      assert(s.focused, "Space took the focus off the toggle");
    });

    await run("desktop: the fold is per area and never paints after a reload or a navigation", async () => {
      await open(page, "/docs");
      await clickFold(page, "folded", "docs");
      await resetFrames(page);
      await Promise.all([page.waitForURL(/\/setup$/), page.click('.dc-rail .dc-rail-btn[href="/setup"]')]);
      await page.waitForFunction(() => document.querySelector(".dc-app")?.dataset.area === "settings");
      await sleep(300);
      assertOpen(await readFold(page), "settings after docs folded");
      const openFrames = await readFrames(page, "settings");
      assert(openFrames.some(Boolean), `the sampler never saw the open settings column: ${openFrames.length} frames`);
      await resetFrames(page);
      await Promise.all([page.waitForURL(/\/docs$/), page.click('.dc-rail .dc-rail-btn[href="/docs"]')]);
      await page.waitForFunction(() => document.querySelector(".dc-app")?.dataset.area === "docs");
      await sleep(300);
      assertFolded(await readFold(page), "docs after a boosted navigation");
      let frames = await readFrames(page, "docs");
      assert(frames.length > 0 && !frames.some(Boolean), `the boosted navigation painted the folded column in ${frames.filter(Boolean).length} of ${frames.length} frames`);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("[data-fold-list]")?.title === "Show the list", null, { timeout: 15000 });
      await sleep(500);
      assertFolded(await readFold(page), "docs after a reload");
      frames = await readFrames(page, "docs");
      assert(frames.length > 0 && !frames.some(Boolean), `the reload painted the folded column in ${frames.filter(Boolean).length} of ${frames.length} frames`);
      await clickFold(page, "open", "docs after the reload");
      return `${frames.length} frames after the reload, none with the column`;
    });

    await run("desktop: unfold brings back the dragged width and the exact scroll position", async () => {
      await page.setViewportSize(SHORT);
      await open(page, "/settings/terminals");
      const handle = await page.locator(".dc-app > .dc-ctx .dc-ctx-resize").boundingBox();
      await page.mouse.move(handle.x + handle.width / 2, handle.y + 100);
      await page.mouse.down();
      await page.mouse.move(handle.x + handle.width / 2 + 90, handle.y + 100, { steps: 6 });
      await page.mouse.up();
      await sleep(300);
      const before = await readFold(page);
      assert(before.ctxWidth > 360 && before.scrollRange > 80, `no wide, scrolling column to test: ${JSON.stringify(before)}`);
      await page.locator(".dc-app > .dc-ctx .dc-ctx-body").evaluate((b) => { b.scrollTop = Math.round((b.scrollHeight - b.clientHeight) * 0.6); });
      const top = (await readFold(page)).scrollTop;
      assert(top > 40, `the column did not scroll: ${top}`);
      await clickFold(page, "folded", "settings scrolled");
      const back = await clickFold(page, "open", "settings scrolled");
      assert(back.ctxWidth === before.ctxWidth, `the width came back as ${back.ctxWidth}, was ${before.ctxWidth}`);
      assert(back.scrollTop === top, `the scroll position came back as ${back.scrollTop}, was ${top}`);
      await page.locator(".dc-app > .dc-ctx .dc-ctx-resize").dblclick();
      return `width ${back.ctxWidth}, scroll ${back.scrollTop}`;
    });

    await run("desktop: a reload that came back folded unfolds to the active row and the kept scroll", async () => {
      await open(page, "/settings/terminals");
      await clickFold(page, "folded", "terminals");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("[data-fold-list]")?.title === "Show the list", null, { timeout: 15000 });
      const s = await clickFold(page, "open", "terminals after the reload");
      assert(s.hasActive && s.activeInView && s.scrollTop > 0, `the active row is out of view after the unfold: ${JSON.stringify(s)}`);

      await open(page, "/projects");
      const first = await readFold(page);
      assert(first.scrollRange > 200, `the projects column does not scroll: ${first.scrollRange}`);
      await page.locator(".dc-app > .dc-ctx .dc-ctx-body").evaluate((b) => { b.scrollTop = 200; });
      await page.waitForFunction(() => localStorage.getItem("dc-ctx-scroll:projects") === "200", null, { timeout: 5000 });
      await clickFold(page, "folded", "projects scrolled");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("[data-fold-list]")?.title === "Show the list", null, { timeout: 15000 });
      await sleep(300);
      assert(await page.evaluate(() => localStorage.getItem("dc-ctx-scroll:projects")) === "200", "the folded reload lost the kept scroll position");
      const p = await clickFold(page, "open", "projects after the reload");
      assert(p.scrollTop === 200, `the projects column came back at ${p.scrollTop}, not 200`);

      await open(page, `/assistants/${assistant}`);
      await clickFold(page, "folded", "assistant");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("[data-fold-list]")?.title === "Show the list" && customElements.get("dc-assistant-list"), null, { timeout: 15000 });
      const a = await clickFold(page, "open", "assistant after the reload");
      assert(a.hasActive && a.activeInView, `the assistant's row is out of view: ${JSON.stringify(a)}`);
      await page.setViewportSize(WIDE);
      return `terminals row at ${s.scrollTop}, projects at ${p.scrollTop}`;
    });

    await run("desktop: the settings and docs columns keep their scroll after a click, Back and a reload, a row outside it is scrolled just into view", async () => {
      await page.setViewportSize(SHORT);
      const list = page.locator(".dc-app > .dc-ctx .dc-ctx-body");
      const row = (href) => page.locator(`.dc-app > .dc-ctx a[href="${href}"]`);
      const settled = async (path) => {
        await page.waitForURL(`**${path}`);
        await page.waitForFunction(() => document.querySelector(".dc-app > .dc-ctx")?.dataset.ctxLayout, null, { timeout: 15000 });
        await sleep(300);
      };
      const active = () => list.evaluate((b) => {
        const r = b.querySelector(".list-group-item.active").getBoundingClientRect();
        const box = b.getBoundingClientRect();
        return { top: Math.round(b.scrollTop), above: Math.round(r.top - box.top), below: Math.round(box.bottom - r.bottom) };
      });
      const walk = async (area, top, [first, second], check) => {
        await list.evaluate((b, at) => { b.scrollTop = at; }, top);
        await page.waitForFunction(([key, at]) => localStorage.getItem(key) === String(at), [`dc-ctx-scroll:${area}`, top], { timeout: 5000 });
        const kept = async (href, where) => {
          await settled(href.startsWith("#") ? `/docs${href}` : href);
          const at = await list.evaluate((b) => Math.round(b.scrollTop));
          assert(at === top, `${where}: the ${area} column stands at ${at}, not ${top}`);
          await check(href, where);
        };
        await row(first).click();
        await kept(first, "a click");
        await row(second).click();
        await kept(second, "the next click");
        await page.goBack();
        await kept(first, "Back");
        await page.reload({ waitUntil: "domcontentloaded" });
        await kept(first, "a reload");
      };

      await open(page, "/setup");
      await walk("settings", 200, ["/settings/docker", "/settings/costs"], async (href, where) => {
        const s = await active();
        assert(await row(href).evaluate((a) => a.classList.contains("active")) && s.above >= 0 && s.below >= 0, `${where}: ${href} is not the active row in view: ${JSON.stringify(s)}`);
      });
      await open(page, "/setup");
      const up = await active();
      assert(up.top === 0 && up.above === 0, `the first row is not just in view: ${JSON.stringify(up)}`);
      await open(page, "/settings/notifications");
      const down = await active();
      assert(down.top > 0 && Math.abs(down.below) <= 1, `a row below the kept scroll is not just in view: ${JSON.stringify(down)}`);

      await open(page, "/docs");
      await walk("docs", 120, ["#editor", "#docker"], async (href, where) => {
        const off = await page.evaluate((id) => Math.round(document.getElementById(id).getBoundingClientRect().top - document.querySelector(".dc-work-body").getBoundingClientRect().top), href.slice(1));
        assert(Math.abs(off) <= 30, `${where}: the page does not show ${href}, it is ${off}px off`);
      });
      await page.setViewportSize(WIDE);
      return `settings at 200, docs at 120, Notifications brought in at ${down.top}`;
    });

    await run("desktop: a head that comes in by an assistant's own swap reads the fold", async () => {
      await open(page, `/assistants/${assistant}`, "dc-assistant[ready]");
      await clickFold(page, "folded", "assistant");
      const old = await page.evaluateHandle(() => document.querySelector("dc-assistant"));
      await page.evaluate(() => {
        const surface = document.querySelector("dc-assistant");
        surface.toggleAttribute("blocked");
        return surface.syncFromServer();
      });
      await page.waitForFunction((o) => document.querySelector("dc-assistant") !== o && document.querySelector("dc-assistant[ready]"), old, { timeout: 15000 });
      assertFolded(await readFold(page), "assistant after its swap");
      await clickFold(page, "open", "assistant after its swap");
      await page.evaluate(() => {
        const surface = document.querySelector("dc-assistant");
        surface.toggleAttribute("blocked");
        return surface.syncFromServer();
      });
      await page.waitForFunction((o) => document.querySelector("dc-assistant") !== o && document.querySelector("dc-assistant[ready]"), old, { timeout: 15000 });
      await sleep(300);
      assertOpen(await readFold(page), "assistant after a second swap");
    });

    await run("desktop: the shell's terminal refits to the width both ways", async () => {
      const id = shellId(shells[1]);
      const sizes = [];
      const onRequest = (r) => {
        if (r.method() === "POST" && new URL(r.url()).pathname === `/shells/${id}/resize`) sizes.push(Number(new URLSearchParams(r.postData() || "").get("cols")));
      };
      page.on("request", onRequest);
      try {
        await open(page, `/shells/${id}`, `terminal-attach[terminal-id="${id}"] .xterm-screen canvas`);
        await sleep(1200);
        const box = () => page.evaluate((tid) => {
          const host = document.querySelector(`terminal-attach[terminal-id="${tid}"]`);
          return { host: host.getBoundingClientRect().width, screen: host.querySelector(".xterm-screen").getBoundingClientRect().width };
        }, id);
        const wait = async (test, what) => {
          const until = Date.now() + 5000;
          while (Date.now() < until && !test()) await sleep(100);
          assert(test(), `${what}: resize posts ${JSON.stringify(sizes)}`);
        };
        const open1 = await box();
        assert(open1.screen > 200, `no terminal to measure: ${JSON.stringify(open1)}`);
        sizes.length = 0;
        const folded = await clickFold(page, "folded", "shell");
        await wait(() => sizes.length > 0, "no resize after the fold");
        await sleep(400);
        const wide = await box();
        const wideCols = sizes[sizes.length - 1];
        const cell = wide.screen / wideCols;
        const openCols = Math.round(open1.screen / cell);
        const gap = (b) => b.host - b.screen;
        assert(wide.host - open1.host >= folded.ctxWidth - 2 && wideCols > openCols, `the terminal did not widen: open ${JSON.stringify(open1)} (${openCols} cols), folded ${JSON.stringify(wide)} (${wideCols} cols), column was ${folded.ctxWidth}`);
        assert(gap(wide) >= -1 && gap(wide) <= gap(open1) + cell, `the wide screen does not fill its box: open ${JSON.stringify(open1)}, folded ${JSON.stringify(wide)}`);
        sizes.length = 0;
        await clickFold(page, "open", "shell");
        await wait(() => sizes.length > 0 && sizes[sizes.length - 1] === openCols, "no resize back after the unfold");
        await sleep(400);
        const back = await box();
        assert(Math.abs(back.screen - open1.screen) <= 1, `the screen did not come back: ${JSON.stringify(open1)} -> ${JSON.stringify(back)}`);
        return `cols ${openCols} -> ${wideCols} -> ${sizes[sizes.length - 1]}`;
      } finally {
        page.off("request", onRequest);
      }
    });

    await run("desktop: between lg and xl the toggle folds and unfolds", async () => {
      await page.setViewportSize({ width: 1100, height: 900 });
      for (const path of ["/projects", new URL(shells[0]).pathname, "/settings/terminals"]) {
        await open(page, path);
        assertOpen(await readFold(page), `${path} at 1100`);
        await clickFold(page, "folded", `${path} at 1100`);
        await clickFold(page, "open", `${path} at 1100`);
      }
      await page.setViewportSize(WIDE);
    });

    await run("desktop: narrowed below lg a folded area behaves as a phone", async () => {
      await open(page, "/projects");
      await clickFold(page, "folded", "projects");
      await page.setViewportSize({ width: 390, height: 844 });
      await sleep(300);
      const narrow = await readFold(page);
      assert(narrow.shownButtons === 0 && !narrow.ctxShown, `below lg: ${JSON.stringify(narrow)}`);
      await page.setViewportSize(WIDE);
      await sleep(300);
      assertFolded(await readFold(page), "projects widened again");
      await clickFold(page, "open", "projects widened again");
    });

    await run("phone: no toggle, the list sheet opens as before", async () => {
      const mp = await mobilePage();
      for (const [path, area] of [["/projects", "projects"], [new URL(shells[0]).pathname, "terminals"], ["/docs", "cockpit"]]) {
        for (const folded of [false, true]) {
          await mp.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
          await L.dismissUpdate(mp);
          await mp.evaluate(({ area, folded }) => {
            const key = `dc-ctx-list-fold:${document.querySelector(".dc-app").dataset.area}`;
            if (folded) localStorage.setItem(key, "1");
            else localStorage.removeItem(key);
          }, { area, folded });
          await mp.reload({ waitUntil: "domcontentloaded" });
          await mp.waitForFunction(() => customElements.get("dc-ctx-sheet"), null, { timeout: 15000 });
          const s = await readFold(mp);
          assert(s.shownButtons === 0 && !s.ctxShown && s.workLeft === 0, `${path} on a phone, folded ${folded}: ${JSON.stringify(s)}`);
          await mp.locator(`.dc-tabbar [data-ctx-area="${area}"]`).tap();
          await mp.waitForFunction(() => {
            const sheet = document.querySelector("dc-ctx-sheet");
            const column = sheet?.querySelector(".dc-ctx");
            return sheet && !sheet.hidden && column && column.getBoundingClientRect().height > 100 && column.querySelector(".dc-ctx-body")?.children.length > 0;
          }, null, { timeout: 8000 });
          await mp.locator(`.dc-tabbar [data-ctx-area="${area}"]`).tap();
          await mp.waitForFunction(() => document.querySelector("dc-ctx-sheet")?.hidden, null, { timeout: 8000 });
        }
      }
      await mp.evaluate(() => Object.keys(localStorage).filter((k) => k.startsWith("dc-ctx-list-fold:")).forEach((k) => localStorage.removeItem(k)));
    });

    await run("guest: a link's fold stands apart from the owner's", async () => {
      await open(page, "/settings/terminals");
      linkName = `lfold${TAG}`;
      const res = await postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", linkName], ["project", PROJECT]]);
      const link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(res.ok && link, `making a link answered ${res.status}`);
      const guestShell = `${new URL(link).pathname}/shells/${shellId(shells[0])}`;
      await open(page, guestShell);
      const g = await readFold(page);
      assert(g.area === "terminals", `the guest's shell stands in ${g.area}`);
      assertOpen(g, "guest shell");
      const folded = await clickFold(page, "folded", "guest shell");
      assert(folded.guestStored === "1" && folded.stored === null, `the guest's fold is kept as ${folded.guestStored}, the owner's as ${folded.stored}`);
      await resetFrames(page);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("[data-fold-list]")?.title === "Show the list", null, { timeout: 15000 });
      await sleep(300);
      assertFolded(await readFold(page), "guest shell after a reload");
      const frames = await readFrames(page, "terminals");
      assert(frames.length > 0 && !frames.some(Boolean), `the guest's reload painted the column in ${frames.filter(Boolean).length} frames`);
      await open(page, new URL(shells[0]).pathname);
      assertOpen(await readFold(page), "the owner's shell beside a folded guest");
      await open(page, guestShell);
      await clickFold(page, "open", "guest shell");
    });
  } finally {
    await page.setViewportSize(WIDE).catch(() => {});
    await page.goto(`${BASE}/settings/terminals`, { waitUntil: "domcontentloaded" }).catch(() => {});
    await page.evaluate(() => Object.keys(localStorage).filter((k) => /^(dc-guest:)?dc-ctx-(list-fold|width|scroll):/.test(k)).forEach((k) => localStorage.removeItem(k))).catch(() => {});
    if (linkName) {
      const id = await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).then(() => page.evaluate((name) => [...document.querySelectorAll("[data-share-row]")].find((row) => row.querySelector("[data-share-name]")?.textContent.trim() === name)?.dataset.shareRow || "", linkName)).catch(() => "");
      if (id) await postAs(page, `/settings/sharing/${id}`, { form: "revoke" }).catch(() => {});
    }
    if (assistant) await postAs(page, `/assistants/${assistant}`, { form: "delete" }).catch(() => {});
    if (parent && shells.length) await shellRun(page, new URL(shells[0]).pathname.split("/").pop(), `for i in $(seq 10 25); do rmdir -- '${parent}/${MANY}'$i; done`).catch(() => {});
    for (const url of shells.reverse()) await L.deleteShell(page, url).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
