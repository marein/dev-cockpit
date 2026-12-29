const L = require("./lib");
const { BASE, assert, sleep } = L;

// The fold of an assistant's aside, Watching (`assistant_watching_button.gohtml`
// with `dc-aside-fold`, `toggleAsideFold` of `@dc/ctx`, the inline script of
// `app_start.gohtml` setting `data-aside-folded` on `.dc-app`), Chromium only.
// From xl up the last button of the thread's head, the list fold's mirror,
// folds the aside away and brings it back: real visibility of the aside, the
// thread taking its width, the eye gone there, the button's icon by the state
// (`ti-layout-sidebar-right-collapse` open, `-expand` folded, its glyph drawn),
// one plain look open and folded, a hover and a keyboard focus reading as the
// list fold's, in dark and light, its label, title and aria-expanded, the focus
// after a click, Enter and Space, the badge with the open jobs and triggers
// only while folded and moving live with a new trigger. The fold per device
// for every assistant across a reload and a boosted navigation, a sampler of
// every frame proving a folded aside and an open icon never paint; the dragged
// width, the tab and the exact scroll back after an unfold, also after a folded
// reload (`@dc/assistant-place`); the button's state after the assistant swaps
// its surface in; the thread across the whole width with the list column
// folded too; between lg and xl (1100px) and on a 390px phone the eye instead,
// opening the sheet whatever the fold, a window narrowed and widened again
// opening no sheet from xl up; the editor's assistant tab keeping its own eye
// and sheet; a guest of a link folding under `dc-guest:` apart from the owner.
// Needs a throwaway instance with the fake coders on PATH; it makes a project,
// two assistants, a coder with a job, triggers and a link, and removes them.

const TAG = Date.now().toString(36);
const PROJECT = `afold${TAG}`;
const WIDE = { width: 1600, height: 980 };
const SHORT = { width: 1600, height: 520 };
const KEY = "dc-ctx-aside-fold:assistants";
const TRIGGERS = 10;

const post = (page, url, body) => page.evaluate(async ({ url, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const r = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { ok: r.ok, status: r.status, text: await r.text() };
}, { url, body });

async function postJSON(page, url, body) {
  const res = await post(page, url, body);
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return JSON.parse(res.text || "{}");
}

function readFold(page) {
  return page.evaluate((key) => {
    const app = document.querySelector(".dc-app");
    const aside = document.querySelector(".dc-assistant-body > [data-assistant-aside]");
    const main = document.querySelector(".dc-assistant-body > .dc-assistant-main");
    const work = app.querySelector(":scope > .dc-work");
    const rail = app.querySelector(":scope > .dc-rail");
    const btn = document.querySelector(".dc-work-head [data-fold-aside]");
    const eye = document.querySelector(".dc-work-head [data-assistant-watching-button]");
    const head = btn?.closest(".dc-work-head");
    const badge = btn?.querySelector(".dc-steer-badge");
    const eyeBadge = eye?.querySelector(".dc-steer-badge");
    const shown = (el) => Boolean(el) && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().width > 0 && el.checkVisibility({ visibilityProperty: true });
    const boxes = (el) => (getComputedStyle(el).display === "contents" ? [...el.children].flatMap(boxes) : [el]);
    const last = head ? [...head.children].flatMap(boxes).filter(shown).pop() : null;
    const icons = btn ? [...btn.querySelectorAll(".ti")].filter(shown) : [];
    const glyph = icons.length === 1 ? getComputedStyle(icons[0], "::before").content : "";
    const looks = {};
    if (head) {
      const probe = document.createElement("button");
      probe.className = "btn btn-icon btn-ghost-secondary";
      probe.style.transition = "none";
      head.append(probe);
      looks.plain = getComputedStyle(probe).backgroundColor;
      looks.plainColor = getComputedStyle(probe).color;
      probe.style.backgroundColor = "var(--tblr-btn-hover-bg)";
      looks.hover = getComputedStyle(probe).backgroundColor;
      probe.remove();
    }
    const look = (el) => (el ? { bg: getComputedStyle(el).backgroundColor, color: getComputedStyle(el).color, border: getComputedStyle(el).borderColor, shadow: getComputedStyle(el).boxShadow, outline: `${getComputedStyle(el).outlineStyle} ${getComputedStyle(el).outlineWidth}`, focusVisible: el.matches(":focus-visible"), hover: el.matches(":hover") } : null);
    const body = aside?.querySelector(".dc-assistant-aside-body");
    const rect = (el) => (el ? el.getBoundingClientRect() : { left: -1, right: -1, width: -1 });
    // The button wears its look only once a running transition ended.
    for (const move of btn?.getAnimations() || []) move.finish();
    const own = btn ? look(btn) : null;
    return {
      area: app.dataset.area,
      folded: app.hasAttribute("data-aside-folded"),
      listFolded: app.hasAttribute("data-list-folded"),
      asideShown: shown(aside),
      asideWidth: Math.round(rect(aside).width),
      sheet: Boolean(aside?.classList.contains("show")),
      backdrop: Boolean(document.querySelector(".offcanvas-backdrop")),
      mainRight: Math.round(rect(main).right),
      mainWidth: Math.round(rect(main).width),
      workLeft: Math.round(rect(work).left),
      workRight: Math.round(rect(work).right),
      railRight: rail && shown(rail) ? Math.round(rect(rail).right) : 0,
      btnShown: shown(btn),
      btnLast: Boolean(btn) && last === btn,
      wrapped: Boolean(btn?.parentElement?.matches("dc-aside-fold")),
      icon: icons.length === 1 ? (icons[0].classList.contains("ti-layout-sidebar-right-collapse") ? "collapse" : icons[0].classList.contains("ti-layout-sidebar-right-expand") ? "expand" : icons[0].className) : `${icons.length} icons`,
      glyph: Boolean(glyph) && glyph !== "none" && glyph !== "normal" && glyph !== '""',
      look: own,
      listLook: look(document.querySelector(".dc-work-head [data-fold-list]")),
      plainBg: looks.plain,
      plainColor: looks.plainColor,
      hoverBg: looks.hover,
      plain: Boolean(own) && own.bg === looks.plain && own.color === looks.plainColor,
      dark: document.documentElement.getAttribute("data-bs-theme") === "dark",
      expanded: btn?.getAttribute("aria-expanded") ?? null,
      label: btn?.getAttribute("aria-label") || "",
      title: btn?.title || "",
      focused: Boolean(btn) && document.activeElement === btn,
      badgeShown: shown(badge),
      badge: Number(badge?.textContent) || 0,
      eyeShown: shown(eye),
      eyeLabel: eye?.getAttribute("aria-label") || "",
      eyeExpanded: eye?.getAttribute("aria-expanded") ?? null,
      eyeFocused: Boolean(eye) && document.activeElement === eye,
      eyeBadgeShown: shown(eyeBadge),
      eyeBadge: Number(eyeBadge?.textContent) || 0,
      tab: aside?.querySelector(".tab-pane.active")?.getAttribute("pane") || "",
      top: body ? Math.round(body.scrollTop) : -1,
      range: body ? body.scrollHeight - body.clientHeight : 0,
      stored: localStorage.getItem(key),
      guestStored: localStorage.getItem(`dc-guest:${key}`),
      viewport: window.innerWidth,
    };
  }, KEY);
}

function assertButton(s, where) {
  assert(s.btnShown && s.btnLast && s.wrapped && !s.eyeShown, `${where}: the fold is not the head's last control or the eye still shows: ${JSON.stringify(s)}`);
  assert(s.glyph, `${where}: the ${s.icon} icon draws no glyph`);
  assert(s.plain || s.look.hover || s.look.focusVisible, `${where}: the button wears a look of its own at rest: ${JSON.stringify(s.look)}, plain ${s.plainBg} ${s.plainColor}`);
}

function assertOpen(s, where) {
  assert(!s.folded && s.asideShown && s.asideWidth > 300 && !s.sheet && !s.backdrop, `${where}: Watching does not stand beside the thread: ${JSON.stringify(s)}`);
  assert(s.mainRight <= s.workRight - s.asideWidth + 1, `${where}: the thread runs under Watching: ${JSON.stringify(s)}`);
  assertButton(s, where);
  assert(s.icon === "collapse" && s.expanded === "true" && s.label === "Hide Watching" && s.title === "Hide Watching", `${where}: the button of an open Watching reads ${s.icon}, ${s.expanded}, ${s.label}, ${s.title}`);
  assert(!s.badgeShown, `${where}: the badge shows beside an open Watching`);
}

function assertFolded(s, where) {
  assert(s.folded && !s.asideShown && s.asideWidth === 0 && !s.sheet && !s.backdrop, `${where}: Watching still shows: ${JSON.stringify(s)}`);
  assert(Math.abs(s.mainRight - s.workRight) <= 1, `${where}: the thread does not take the freed width: ${JSON.stringify(s)}`);
  assertButton(s, where);
  assert(s.icon === "expand" && s.expanded === "false" && s.label === "Show Watching" && s.title === "Show Watching", `${where}: the button of a folded Watching reads ${s.icon}, ${s.expanded}, ${s.label}, ${s.title}`);
  assert(s.badgeShown && s.badge > 0, `${where}: the folded button shows no count: ${JSON.stringify(s)}`);
}

const fold = (page) => page.locator(".dc-work-head [data-fold-aside]");
const eye = (page) => page.locator(".dc-work-head [data-assistant-watching-button]");

async function clickFold(page, want, where) {
  await fold(page).click();
  await page.mouse.move(800, 5);
  const s = await readFold(page);
  if (want === "folded") assertFolded(s, where);
  else assertOpen(s, where);
  assert(s.focused, `${where}: the focus left the button`);
  return s;
}

async function open(page, path, { folded = false } = {}) {
  const key = path.startsWith("/share/") ? `dc-guest:${KEY}` : KEY;
  await page.evaluate(({ key, folded }) => (folded ? localStorage.setItem(key, "1") : localStorage.removeItem(key)), { key, folded }).catch(() => {});
  await page.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForFunction(() => customElements.get("dc-aside-fold") && customElements.get("dc-assistant-list") && document.querySelector(".dc-work-head [data-fold-aside]"), null, { timeout: 15000 });
  await page.mouse.move(800, 5);
  await sleep(200);
}

const resetFrames = (page) => page.evaluate(() => { window.__asideFrames = []; });
const readFrames = (page) => page.evaluate(() => window.__asideFrames);

async function badgeReads(page, want) {
  await page.waitForFunction((n) => {
    const badge = document.querySelector(".dc-work-head [data-fold-aside] .dc-steer-badge");
    return badge && Number(badge.textContent) === n && badge.getClientRects().length > 0;
  }, want, { timeout: 15000 });
}

L.runFeature("ASIDE FOLD", async ({ ctx, page, run, mobilePage }) => {
  await ctx.addInitScript(() => {
    window.__asideFrames = [];
    const tick = () => {
      const aside = document.querySelector(".dc-assistant-body > [data-assistant-aside]");
      const btn = document.querySelector("dc-aside-fold > [data-fold-aside]");
      const open = btn?.querySelector(".ti-layout-sidebar-right-collapse");
      if (aside && btn) window.__asideFrames.push({ id: aside.dataset.assistantAside, folded: !!aside.closest("[data-aside-folded]"), shown: aside.getClientRects().length > 0 && getComputedStyle(aside).display !== "none", openIcon: Boolean(open) && getComputedStyle(open).display !== "none", t: Math.round(performance.now()) });
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
  const fx = { assistants: [], triggers: [], coders: [], link: "" };
  try {
    await page.setViewportSize(WIDE);
    await L.createProject(page, PROJECT);
    const dir = await L.projectPath(page, PROJECT);
    await page.evaluate(() => Object.keys(localStorage).filter((k) => /^(dc-guest:)?(dc-ctx-|dc-assistant-aside:)/.test(k)).forEach((k) => localStorage.removeItem(k)));

    await run("setup: two assistants, a job and triggers", async () => {
      fx.a = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      fx.b = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      fx.assistants.push(fx.a, fx.b);
      const coder = await postJSON(page, "/coders/new", { name: `afold-${TAG}`, project: dir, coder: "claude", automatic_approval: "on", prompt: "job" });
      assert(coder.id, `no coder made: ${JSON.stringify(coder)}`);
      fx.coders.push(coder.id);
      await postJSON(page, "/assistants/jobs", { form: "steer", assistant: fx.a, terminal: coder.id, task: "Fold check", done_when: "It is done" });
      for (let i = 0; i < TRIGGERS; i++) {
        fx.triggers.push((await postJSON(page, "/assistants/triggers", { form: "new", assistant: fx.a, event: "cron", spec: `0 ${i + 1} * * *`, task: `EVENT_NOTHING fold ${i}`, batch: "0" })).id);
      }
      fx.triggers.push((await postJSON(page, "/assistants/triggers", { form: "new", assistant: fx.b, event: "cron", spec: "0 20 * * *", task: "EVENT_NOTHING theirs", batch: "0" })).id);
      return `${fx.a} with a job and ${TRIGGERS} triggers, ${fx.b} with one`;
    });

    await run("desktop: the sidebar button stands last in the thread's head in place of the eye", async () => {
      await open(page, `/assistants/${fx.a}`);
      const s = await readFold(page);
      assertOpen(s, "a fresh page");
      assert(s.plain, `the button of an open Watching wears ${JSON.stringify(s.look)}, plain is ${s.plainBg} ${s.plainColor}`);
      assert(s.area === "assistants" && s.stored === null, `the page stands in ${s.area} with ${s.stored}`);
      assert(s.badge === TRIGGERS + 1, `the button counts ${s.badge}, not the job and ${TRIGGERS} triggers`);
    });

    await run("desktop: a click folds Watching away and back, the thread takes its width, the button carries the count", async () => {
      await open(page, `/assistants/${fx.a}`);
      const before = await readFold(page);
      const folded = await clickFold(page, "folded", "a click");
      assert(folded.stored === "1", `the fold is kept as ${folded.stored}`);
      assert(folded.mainWidth >= before.mainWidth + before.asideWidth - 1, `the thread grew from ${before.mainWidth} to ${folded.mainWidth}, Watching was ${before.asideWidth}`);
      assert(folded.badge === TRIGGERS + 1 && folded.plain, `the folded button counts ${folded.badge}, plain ${folded.plain}`);
      const back = await clickFold(page, "open", "a second click");
      assert(back.stored === null && back.asideWidth === before.asideWidth && back.mainWidth === before.mainWidth, `the unfold came back as ${JSON.stringify(back)}, was ${JSON.stringify(before)}`);
      return `thread ${before.mainWidth} -> ${folded.mainWidth} -> ${back.mainWidth}`;
    });

    await run("desktop: Enter and Space fold and unfold from the keyboard", async () => {
      await open(page, `/assistants/${fx.a}`);
      await fold(page).focus();
      await page.keyboard.press("Enter");
      let s = await readFold(page);
      assertFolded(s, "Enter");
      assert(s.focused && s.look.focusVisible, "Enter took the focus off the button");
      await page.keyboard.press("Space");
      s = await readFold(page);
      assertOpen(s, "Space");
      assert(s.focused && s.look.focusVisible, "Space took the focus off the button");
    });

    await run("desktop: open or folded, rest, hover and keyboard focus look like the list's button, dark and light", async () => {
      const seen = [];
      const same = (a, b) => a.bg === b.bg && a.color === b.color && a.border === b.border && a.shadow === b.shadow && a.outline === b.outline;
      try {
        for (const scheme of ["dark", "light"]) {
          await page.emulateMedia({ colorScheme: scheme });
          await open(page, `/assistants/${fx.a}`);
          const list = page.locator(".dc-work-head [data-fold-list]");
          await list.hover();
          await sleep(400);
          const listHover = (await readFold(page)).listLook;
          await page.mouse.move(800, 5);
          await sleep(400);
          for (const state of ["open", "folded"]) {
            const rest = await readFold(page);
            if (state === "open") assertOpen(rest, `${scheme}: at rest`);
            else assertFolded(rest, `${scheme}: at rest`);
            assert(rest.dark === (scheme === "dark") && rest.plain && same(rest.look, rest.listLook), `${scheme}, ${state}: at rest the button wears ${JSON.stringify(rest.look)}, the list's ${JSON.stringify(rest.listLook)}`);
            await fold(page).hover();
            await sleep(400);
            const hover = await readFold(page);
            assert(hover.look.hover && hover.look.bg === hover.hoverBg && same(hover.look, listHover), `${scheme}, ${state}: a hover reads ${JSON.stringify(hover.look)}, the list's ${JSON.stringify(listHover)}`);
            await page.mouse.move(800, 5);
            await fold(page).focus();
            await page.keyboard.press("Enter");
            await page.keyboard.press("Enter");
            await sleep(400);
            const focus = await readFold(page);
            await list.focus();
            await sleep(400);
            const listFocus = (await readFold(page)).listLook;
            assert(focus.focused && focus.look.focusVisible && listFocus.focusVisible && same(focus.look, listFocus), `${scheme}, ${state}: a keyboard focus reads ${JSON.stringify(focus.look)}, the list's ${JSON.stringify(listFocus)}`);
            await page.evaluate(() => document.activeElement.blur());
            if (state === "open") await clickFold(page, "folded", `${scheme}: folded`);
            await page.evaluate(() => document.activeElement.blur());
            await page.mouse.move(800, 5);
            await sleep(400);
            if (state === "open") seen.push(`${scheme} rest ${rest.look.bg}, hover ${hover.look.bg}, focus ${focus.look.shadow}`);
          }
          await clickFold(page, "open", `${scheme}: back`);
        }
      } finally {
        await page.emulateMedia({ colorScheme: null });
      }
      return seen.join("; ");
    });

    await run("desktop: the folded button's count follows a new trigger and its removal live", async () => {
      await open(page, `/assistants/${fx.a}`);
      await clickFold(page, "folded", "before the trigger");
      const extra = (await postJSON(page, "/assistants/triggers", { form: "new", assistant: fx.a, event: "cron", spec: "0 22 * * *", task: "EVENT_NOTHING live", batch: "0" })).id;
      fx.triggers.push(extra);
      await badgeReads(page, TRIGGERS + 2);
      await postJSON(page, "/assistants/triggers", { form: "remove", id: extra });
      fx.triggers.pop();
      await badgeReads(page, TRIGGERS + 1);
      assertFolded(await readFold(page), "after the trigger went");
      await clickFold(page, "open", "after the live count");
    });

    await run("desktop: the fold holds for every assistant, a reload and a navigation never paint it open", async () => {
      await open(page, `/assistants/${fx.a}`);
      await clickFold(page, "folded", "assistant A");
      await resetFrames(page);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("dc-aside-fold > [data-fold-aside]")?.getAttribute("aria-expanded") === "false", null, { timeout: 15000 });
      await sleep(500);
      assertFolded(await readFold(page), "A after a reload");
      let frames = await readFrames(page);
      assert(frames.length > 0 && !frames.some((f) => f.shown || f.openIcon), `the reload painted Watching or the open icon in ${frames.filter((f) => f.shown || f.openIcon).length} of ${frames.length} frames`);
      const reloadFrames = frames.length;
      await resetFrames(page);
      await Promise.all([
        page.waitForFunction((id) => document.querySelector("dc-assistant")?.getAttribute("assistant-id") === id, fx.b, { timeout: 15000 }),
        page.click(`.dc-ctx a[data-assistant-instance="${fx.b}"]`),
      ]);
      await page.waitForFunction(() => document.querySelector("dc-aside-fold > [data-fold-aside]")?.getAttribute("aria-expanded") === "false", null, { timeout: 15000 });
      await page.mouse.move(800, 5);
      await sleep(500);
      const b = await readFold(page);
      assertFolded(b, "B after a boosted navigation");
      assert(b.badge === 1, `B's button counts ${b.badge}`);
      frames = (await readFrames(page)).filter((f) => f.id === fx.b);
      assert(frames.length > 0 && !frames.some((f) => f.shown || f.openIcon), `the navigation painted B's Watching or the open icon in ${frames.filter((f) => f.shown || f.openIcon).length} of ${frames.length} frames: ${JSON.stringify(frames.slice(0, 6))}`);
      await clickFold(page, "open", "assistant B");
      await open(page, `/assistants/${fx.a}`);
      assertOpen(await readFold(page), "A after B unfolded");
      return `${reloadFrames} frames after the reload, ${frames.length} after the navigation, none open`;
    });

    await run("desktop: unfold brings Watching back at its width, its tab and its scroll, also after a folded reload", async () => {
      await page.setViewportSize(SHORT);
      await open(page, `/assistants/${fx.a}`);
      const handle = await page.locator(".dc-assistant-aside > [data-ctx-resize=aside]").boundingBox();
      await page.mouse.move(handle.x + handle.width / 2, handle.y + 100);
      await page.mouse.down();
      await page.mouse.move(handle.x + handle.width / 2 - 80, handle.y + 100, { steps: 6 });
      await page.mouse.up();
      await page.click(".dc-assistant-body [data-assistant-triggers-tab]");
      await page.waitForFunction(() => document.querySelector(".dc-assistant-aside .tab-pane.active")?.getAttribute("pane") === "triggers");
      await page.mouse.move(800, 5);
      await sleep(300);
      const before = await readFold(page);
      assert(before.asideWidth > 440 && before.range > 120, `no wide, scrolling Watching to test: ${JSON.stringify(before)}`);
      await page.locator(".dc-assistant-aside .dc-assistant-aside-body").evaluate((b) => { b.scrollTop = Math.round((b.scrollHeight - b.clientHeight) * 0.6); });
      await sleep(400);
      const top = (await readFold(page)).top;
      assert(top > 60, `Watching did not scroll: ${top}`);
      await clickFold(page, "folded", "Watching scrolled");
      const back = await clickFold(page, "open", "Watching scrolled");
      assert(back.asideWidth === before.asideWidth && back.tab === "triggers" && back.top === top, `came back at ${back.asideWidth} on ${back.tab} at ${back.top}, was ${before.asideWidth} on triggers at ${top}`);
      await clickFold(page, "folded", "before the reload");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("dc-aside-fold > [data-fold-aside]")?.getAttribute("aria-expanded") === "false" && !document.querySelector(".dc-aside-landing"), null, { timeout: 15000 });
      await sleep(300);
      const again = await clickFold(page, "open", "after a folded reload");
      assert(again.asideWidth === before.asideWidth && again.tab === "triggers" && again.top === top, `after a folded reload it came back at ${again.asideWidth} on ${again.tab} at ${again.top}, was ${before.asideWidth} on triggers at ${top}`);
      await page.locator(".dc-assistant-aside > [data-ctx-resize=aside]").dblclick();
      await page.click(".dc-assistant-body [data-assistant-projects-tab]");
      await page.setViewportSize(WIDE);
      return `width ${again.asideWidth}, triggers at ${again.top}`;
    });

    await run("desktop: a surface the assistant swaps in reads the fold", async () => {
      await open(page, `/assistants/${fx.a}`);
      await clickFold(page, "folded", "before the swap");
      const swap = async () => {
        const old = await page.evaluateHandle(() => document.querySelector("dc-assistant"));
        await page.evaluate(() => {
          const surface = document.querySelector("dc-assistant");
          surface.toggleAttribute("blocked");
          return surface.syncFromServer();
        });
        await page.waitForFunction((o) => document.querySelector("dc-assistant") !== o && document.querySelector("dc-assistant[ready]"), old, { timeout: 15000 });
        await page.mouse.move(800, 5);
        await sleep(300);
      };
      await swap();
      assertFolded(await readFold(page), "folded after a swap");
      await clickFold(page, "open", "after the swap");
      await swap();
      assertOpen(await readFold(page), "open after a second swap");
    });

    await run("desktop: with the list column folded too the thread runs across the whole width", async () => {
      await open(page, `/assistants/${fx.a}`);
      await page.click(".dc-work-head [data-fold-list]");
      const s = await clickFold(page, "folded", "both folded");
      assert(s.listFolded && Math.abs(s.workLeft - s.railRight) <= 1 && Math.abs(s.mainRight - s.viewport) <= 1, `the thread does not span the page: ${JSON.stringify(s)}`);
      assert(s.mainWidth >= s.viewport - s.railRight - 1, `the thread is ${s.mainWidth} wide in ${s.viewport - s.railRight}`);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("dc-aside-fold > [data-fold-aside]")?.getAttribute("aria-expanded") === "false", null, { timeout: 15000 });
      const r = await readFold(page);
      assert(r.listFolded && r.folded && Math.abs(r.mainRight - r.viewport) <= 1 && Math.abs(r.workLeft - r.railRight) <= 1, `both folds after a reload: ${JSON.stringify(r)}`);
      await clickFold(page, "open", "list still folded");
      await page.click(".dc-work-head [data-fold-list]");
      return `thread ${s.mainWidth} of ${s.viewport}`;
    });

    await run("desktop: between lg and xl the eye opens the sheet whatever the fold", async () => {
      await page.setViewportSize({ width: 1100, height: 900 });
      for (const folded of [true, false]) {
        await open(page, `/assistants/${fx.a}`, { folded });
        const s = await readFold(page);
        assert(s.eyeShown && !s.btnShown && !s.asideShown && s.eyeExpanded === null && s.eyeLabel === "Watching" && s.eyeBadgeShown && s.eyeBadge === TRIGGERS + 1, `at 1100, folded ${folded}: ${JSON.stringify(s)}`);
        await eye(page).click();
        await page.waitForFunction(() => document.querySelector("[data-assistant-aside].show")?.getBoundingClientRect().width > 300, null, { timeout: 5000 });
        const sheet = await readFold(page);
        assert(sheet.sheet && sheet.asideShown && sheet.backdrop, `the sheet did not open at 1100: ${JSON.stringify(sheet)}`);
        await page.click("[data-assistant-aside] .btn-close");
        await page.waitForFunction(() => !document.querySelector("[data-assistant-aside].show") && !document.querySelector(".offcanvas-backdrop"), null, { timeout: 5000 });
        assert((await readFold(page)).eyeFocused, `at 1100, folded ${folded}: the focus did not come back to the eye`);
      }
      await page.evaluate((key) => localStorage.removeItem(key), KEY);
      await page.setViewportSize(WIDE);
    });

    await run("desktop: narrowed and widened again the fold holds and no sheet opens from xl up", async () => {
      await open(page, `/assistants/${fx.a}`);
      await clickFold(page, "folded", "wide");
      await page.setViewportSize({ width: 1100, height: 900 });
      await sleep(300);
      let s = await readFold(page);
      assert(!s.asideShown && !s.btnShown && s.eyeShown && !s.sheet, `narrowed: ${JSON.stringify(s)}`);
      await eye(page).click();
      await page.waitForFunction(() => document.querySelector("[data-assistant-aside].show"), null, { timeout: 5000 });
      await page.setViewportSize(WIDE);
      await page.waitForFunction(() => !document.querySelector("[data-assistant-aside].show") && !document.querySelector(".offcanvas-backdrop"), null, { timeout: 5000 });
      await page.mouse.move(800, 5);
      await sleep(400);
      assertFolded(await readFold(page), "widened with the sheet open");
      const back = await clickFold(page, "open", "widened");
      s = await readFold(page);
      assert(!s.sheet && !s.backdrop && back.asideShown, `a click from xl up opened a sheet: ${JSON.stringify(s)}`);
      const lock = await page.evaluate(() => ({ overflow: document.body.style.overflow, modal: document.querySelector("[data-assistant-aside]").getAttribute("aria-modal") }));
      assert(lock.overflow !== "hidden" && lock.modal === null, `the page is locked as under a sheet: ${JSON.stringify(lock)}`);
    });

    await run("phone: the eye opens the Watching sheet whatever the fold", async () => {
      const mp = await mobilePage();
      for (const folded of [true, false]) {
        await mp.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
        await L.dismissUpdate(mp);
        await mp.evaluate(({ key, folded }) => (folded ? localStorage.setItem(key, "1") : localStorage.removeItem(key)), { key: KEY, folded });
        await mp.reload({ waitUntil: "domcontentloaded" });
        await mp.waitForFunction(() => customElements.get("dc-aside-fold") && customElements.get("dc-assistant-list"), null, { timeout: 15000 });
        const s = await readFold(mp);
        assert(s.eyeShown && !s.btnShown && !s.asideShown && s.eyeExpanded === null && s.eyeBadgeShown, `a phone, folded ${folded}: ${JSON.stringify(s)}`);
        await eye(mp).tap();
        await mp.waitForFunction(() => {
          const aside = document.querySelector("[data-assistant-aside].show");
          return aside && aside.getBoundingClientRect().width > 300 && aside.querySelector("[data-assistant-projects-tab]")?.getBoundingClientRect().height > 0;
        }, null, { timeout: 5000 });
        await mp.locator("[data-assistant-aside] .btn-close").tap();
        await mp.waitForFunction(() => !document.querySelector("[data-assistant-aside].show"), null, { timeout: 5000 });
      }
      await mp.evaluate((key) => localStorage.removeItem(key), KEY);
      await mp.goto(`${BASE}/settings/terminals`, { waitUntil: "domcontentloaded" });
    });

    await run("editor: an assistant tab keeps its own eye and sheet", async () => {
      await page.evaluate((key) => localStorage.setItem(key, "1"), KEY);
      await page.goto(`${BASE}/projects/${PROJECT}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-drawer-toggle]", { state: "visible", timeout: 15000 });
      await sleep(500);
      const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/editor", { timeout: 10000 }).catch(() => null);
      await page.keyboard.press("Control+i");
      await read;
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), fx.a, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${fx.a}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${fx.a}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      const tab = await page.evaluate((h) => {
        const btn = document.querySelector(`${h} [data-assistant-watching-button]`);
        return { fold: Boolean(document.querySelector(`${h} dc-aside-fold, ${h} [data-fold-aside]`)), popup: btn.getAttribute("aria-haspopup"), expanded: btn.getAttribute("aria-expanded"), shown: btn.getBoundingClientRect().width > 0 };
      }, host);
      assert(tab.shown && !tab.fold && tab.popup === "dialog" && tab.expanded === null, `the tab's eye: ${JSON.stringify(tab)}`);
      await page.click(`${host} [data-assistant-watching-button]`);
      await page.waitForFunction(() => document.querySelector("[data-editor-sheet-title]")?.textContent === "Watching" && !document.querySelector("[data-editor-sheet]").hidden && document.querySelector("[data-editor-sheet-body] [data-assistant-aside]")?.getBoundingClientRect().height > 0, null, { timeout: 5000 });
      await page.keyboard.press("Escape");
      await page.waitForSelector("[data-editor-sheet]", { state: "hidden", timeout: 5000 });
      await page.evaluate((key) => localStorage.removeItem(key), KEY);
    });

    await run("guest: a link's fold stands apart from the owner's", async () => {
      await open(page, `/assistants/${fx.a}`);
      const res = await post(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `afold${TAG}`, assistant: fx.a });
      fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1] || "";
      assert(res.ok && fx.link, `making a link answered ${res.status}`);
      const guest = `${new URL(fx.link).pathname}/assistants/${fx.a}`;
      await open(page, guest);
      assertOpen(await readFold(page), "the guest's page");
      const folded = await clickFold(page, "folded", "the guest's page");
      assert(folded.guestStored === "1" && folded.stored === null, `the guest's fold is kept as ${folded.guestStored}, the owner's as ${folded.stored}`);
      await resetFrames(page);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector("dc-aside-fold > [data-fold-aside]")?.getAttribute("aria-expanded") === "false", null, { timeout: 15000 });
      await sleep(400);
      assertFolded(await readFold(page), "the guest after a reload");
      const frames = await readFrames(page);
      assert(frames.length > 0 && !frames.some((f) => f.shown), `the guest's reload painted Watching in ${frames.filter((f) => f.shown).length} frames`);
      await open(page, `/assistants/${fx.a}`);
      assertOpen(await readFold(page), "the owner's page beside a folded guest");
      await open(page, guest, { folded: true });
      await clickFold(page, "open", "the guest's page");
    });
  } finally {
    await page.setViewportSize(WIDE).catch(() => {});
    await page.goto(`${BASE}/settings/terminals`, { waitUntil: "domcontentloaded" }).catch(() => {});
    await page.evaluate(() => Object.keys(localStorage).filter((k) => /^(dc-guest:)?(dc-ctx-|dc-assistant-aside:)/.test(k)).forEach((k) => localStorage.removeItem(k))).catch(() => {});
    if (fx.link) {
      const id = await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).then(() => page.evaluate((name) => [...document.querySelectorAll("[data-share-row]")].find((row) => row.querySelector("[data-share-name]")?.textContent.trim() === name)?.dataset.shareRow || "", `afold${TAG}`)).catch(() => "");
      if (id) await post(page, `/settings/sharing/${id}`, { form: "revoke" }).catch(() => {});
    }
    for (const id of fx.triggers) await post(page, "/assistants/triggers", { form: "remove", id }).catch(() => {});
    for (const id of fx.coders) await post(page, `/coders/${id}/delete`, {}).catch(() => {});
    for (const id of fx.assistants) await post(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
