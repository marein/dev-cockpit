const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The pin bar over an assistant's thread (`dc-pin-bar` over
// `assistant_pins.gohtml`, @dc/chat-pins): no bar and no room without pins;
// with pins one slim bar between the head and the thread that shows a pin,
// the newest first, with Pin N of M, who wrote it (You, the coder, a check's
// or a trigger's badge and headline) and its first words as plain text, cut
// to one line, and a mark at its start that says where that pin stands. A
// click or a tap lands on the message where the thread does not show it, far
// above the window too (its batch through @dc/chat-earlier), marks it and the
// bar stays on it; while the thread shows it, the next one lands on the next
// older pin and points the bar there, so taps walk all pins and wrap, and Jump
// to the end follows the end after it. No landing is kept: after the page came
// again at the end, a scroll away, a reload, or the end with a new answer, the
// tap lands on the bar's pin first, a pin scrolled into view by hand goes on.
// The list button,
// the size of the template picker's gear with room to the bar's edges, opens
// every pin, newest first, in one dropdown on every width that stays inside
// the screen and scrolls inside itself, each row built like a message's head
// (who, when and an Unpin the size of the thread's pin on one line, the first
// words under who), a row lands, points the bar at its pin and closes the
// list, the next tap on the bar goes on from there, Escape and a click or a
// tap outside close it. A new pin, from this tab or another, shows in the bar.
// An Unpin of the shown pin moves the bar on, one of another pin keeps it
// where it stands, a second tab follows pins and unpins without a reload. The editor's assistant tab and a guest of a shared link
// (no Unpin) do the same. A waiting message pinned and taken back leaves the
// bar.
//
// Chromium, the desktop of lib (1360x900), a narrow window (640x800) and a
// phone (390x844 and 844x390, touch). SHOTS_DIR, when set and mounted, takes
// screenshots.
//
// Instance: the assistant shape of the README (tests/e2e/fakes ahead of the
// real CLIs on PATH, a scratch HOME), with its state directory mounted at
// STATE_DIR: the runner writes a long thread into the transcript the way the
// store holds it. The run makes one assistant, one project and one link and
// deletes them.

const TAG = Date.now().toString(36).slice(-5);
const PFX = `p2${TAG}`.padEnd(10, "0");
const SEEDED = 330;
const PROJECT = `zzpinbar-${TAG}`;
const PHONE = { ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const sid = (i) => `${PFX}${i.toString(16).padStart(6, "0")}`;
const K = { user: sid(40), code: sid(44), done: sid(45), blocked: sid(46), auto: sid(47) };
const NEXT = "dc-pin-bar [data-pin-bar-next]";
const OPEN = "dc-pin-bar [data-pin-list-open]";
const jumpOf = (id, scope = "") => `${scope} [data-assistant-pin-jump="${id}"]:visible`;

async function postAs(page, url, body) {
  const res = await page.evaluate(async ({ url, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { url, body });
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text;
}

const instanceDir = (id) => path.join(process.env.STATE_DIR, "assistant", "instances", id);

// seed writes the long thread under the exchange the fake really answered,
// the pinned kinds in a block far above the first window.
function seed(id) {
  const file = path.join(instanceDir(id), "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const start = Date.UTC(2026, 10, 1, 8, 0, 0);
  const kinds = {
    [K.user]: { role: "user", content: "Which database do we take for the *shop*? We need it before the release next week, the team waits for it." },
    [K.code]: { role: "assistant", content: "**Postgres** it is:\n\n```go\nfunc main() {}\n```\n\n- one\n- two" },
    [K.done]: { role: "cockpit", content: "Report. The checkout works on the phone and on the desktop.", note: { source: "check", headline: "DONE: build", verdict: "done", terminal: "c0ffee00", name: "build", project: "demo" } },
    [K.blocked]: { role: "cockpit", content: "The coder waits for a decision.", note: { source: "check", headline: "BLOCKED: schema", verdict: "blocked", terminal: "c0ffee01", name: "schema", project: "demo" } },
    [K.auto]: { role: "assistant", content: "The nightly run passed.", auto: true, origin: { source: "event", headline: "Nightly run", verdict: "tick", trigger: "t1", task: "Report it.", count: 1 } },
  };
  const seeded = Array.from({ length: SEEDED }, (_, i) => {
    const id = sid(i);
    const base = { id, createdAt: new Date(start + i * 60000).toISOString(), state: "complete" };
    if (kinds[id]) return { ...base, ...kinds[id] };
    return i % 2 ? { ...base, role: "assistant", runId: `r${i}`, content: `**Answer ${i}**\n\nLine of answer ${i}.` } : { ...base, role: "user", content: `Question ${i}` };
  });
  doc.messages = [...seeded, ...doc.messages];
  doc.messageCount = doc.messages.length;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc), { mode: 0o600 });
  fs.renameSync(`${file}.seed`, file);
}

async function openThread(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat [data-share-log]", { timeout: 15000 });
  await sleep(700);
}

async function shot(page, name) {
  if (process.env.SHOTS_DIR) await page.screenshot({ path: path.join(process.env.SHOTS_DIR, `pm-s2-build-${name}.png`) });
}

// bar reads the pin bar in scope as the reader sees it: whether it shows and
// how tall, the pin it points at with its label and text and whether the text
// is cut, where its mark stands on the track, and whether it stands between
// the head and the thread inside the window.
function bar(page, scope = "body") {
  return page.evaluate((scope) => {
    const root = document.querySelector(scope);
    const el = root.querySelector("dc-pin-bar");
    const shown = (n) => !!n && n.checkVisibility({ visibilityProperty: true }) && n.getBoundingClientRect().height > 0;
    const row = el && [...el.querySelectorAll("[data-pin-bar-row]")].find(shown);
    const thumb = el?.querySelector("[data-pin-bar-thumb]");
    const t = thumb?.parentElement.getBoundingClientRect();
    const h = thumb?.getBoundingClientRect();
    const head = root.querySelector("[data-assistant-head], .dc-work-head").getBoundingClientRect();
    const scroller = root.querySelector("[data-assistant-scroll], [data-share-scroll]").getBoundingClientRect();
    const box = el?.getBoundingClientRect();
    const text = row?.lastElementChild;
    return {
      shown: shown(el),
      height: box ? Math.round(box.height) : 0,
      id: row?.dataset.pinBarRow || "",
      label: row ? [...row.firstElementChild.children].map((part) => part.textContent.trim()).filter(Boolean).join(" ") : "",
      badge: row?.querySelector(".badge")?.getAttribute("aria-label") || "",
      text: text?.textContent.trim() || "",
      cut: !!text && text.scrollWidth > text.clientWidth,
      oneLine: !!text && text.getBoundingClientRect().height < 24,
      thumb: t?.height ? { top: +((h.top - t.top) / t.height).toFixed(2), size: +(h.height / t.height).toFixed(2) } : null,
      between: !!box && box.top >= head.bottom - 1 && box.top - head.bottom < 24 && Math.abs(scroller.top - box.bottom) < 2,
      fits: !!box && box.left >= -0.5 && box.right <= window.innerWidth + 0.5,
      room: Math.round(scroller.top - head.bottom),
    };
  }, scope);
}

async function waitBar(page, id, scope = "body") {
  await page.waitForFunction(({ id, scope }) => {
    const el = document.querySelector(`${scope} dc-pin-bar`);
    const row = el && [...el.querySelectorAll("[data-pin-bar-row]")].find((r) => !r.hidden);
    return id ? !el.hidden && row?.dataset.pinBarRow === id : !!el && el.hidden;
  }, { id, scope }, { timeout: 10000 }).catch(async (e) => {
    throw new Error(`the bar reads ${JSON.stringify(await bar(page, scope))}, want ${id || "none"}: ${e.message}`);
  });
}

// pinAt says whether the bar shows pin id as Pin n of all, its mark at that
// place on the track.
const pinAt = (seen, id, n, all) => seen.id === id && seen.label.startsWith(`Pin ${n} of ${all} `) && !!seen.thumb && Math.abs(seen.thumb.top - (all > 1 ? ((n - 1) / (all - 1)) * (1 - seen.thumb.size) : 0)) <= 0.02;

// listed reads the bar's dropdown in scope: whether it shows, its room to
// the screen's edges, whether it scrolls inside itself, and each row with
// who, when, its words and Unpin, whether who, when and Unpin stand on one
// line and the words start under who, and Unpin's box against the thread's
// pin.
function listed(page, scope = "body") {
  return page.evaluate((scope) => {
    const shown = (n) => !!n && n.checkVisibility({ visibilityProperty: true }) && n.getBoundingClientRect().height > 0;
    const menu = document.querySelector(`${scope} [data-pin-menu]`);
    const box = menu.getBoundingClientRect();
    const pin = document.querySelector(`${scope} [data-assistant-log] [data-assistant-pin], [data-share-log] [data-pin-on]:not([hidden])`)?.getBoundingClientRect();
    const mid = (r) => r.top + r.height / 2;
    return {
      shown: shown(menu),
      room: Math.round(Math.min(box.left, window.innerWidth - box.right, box.top, window.innerHeight - box.bottom)),
      scrolls: menu.scrollHeight > menu.clientHeight + 1 && getComputedStyle(menu).overflowY === "auto",
      rows: [...menu.querySelectorAll("[data-assistant-pin-entry]")].map((row) => {
        const who = row.querySelector("[data-assistant-pin-jump]");
        const time = row.querySelector("dc-time");
        const unpin = row.querySelector("[data-assistant-unpin]");
        const text = row.querySelector("[data-assistant-pin-text]");
        const w = who.getBoundingClientRect();
        const lead = row.querySelector(".badge")?.getBoundingClientRect() || w;
        const line = [w, time?.getBoundingClientRect(), shown(unpin) ? unpin.getBoundingClientRect() : null].filter(Boolean);
        return {
          id: row.dataset.assistantPinEntry,
          who: who.textContent.trim(),
          time: time?.textContent.trim() || "",
          text: text?.textContent.trim() || "",
          unpin: shown(unpin),
          flush: Math.max(...line.map(mid)) - Math.min(...line.map(mid)) <= 2,
          under: !text || Math.abs(text.getBoundingClientRect().left - lead.left) <= 1,
          size: shown(unpin) && pin ? [Math.round(unpin.getBoundingClientRect().width - pin.width), Math.round(unpin.getBoundingClientRect().height - pin.height)] : null,
          fits: row.getBoundingClientRect().right <= box.right + 0.5,
        };
      }),
    };
  }, scope);
}

async function waitList(page, open, scope = "body") {
  await page.waitForFunction(({ open, scope }) => {
    const menu = document.querySelector(`${scope} [data-pin-menu]`);
    const shown = !!menu && menu.checkVisibility({ visibilityProperty: true }) && menu.getBoundingClientRect().height > 0;
    return shown === open;
  }, { open, scope }, { timeout: 5000 });
}

// button reads the bar's list button: its box and its room to the bar's
// top, bottom and end.
function button(page, scope = "body") {
  return page.evaluate((scope) => {
    const bar = document.querySelector(`${scope} dc-pin-bar`).getBoundingClientRect();
    const b = document.querySelector(`${scope} [data-pin-list-open]`).getBoundingClientRect();
    return { w: Math.round(b.width), h: Math.round(b.height), top: Math.round(b.top - bar.top), bottom: Math.round(bar.bottom - b.bottom), end: Math.round(bar.right - b.right) };
  }, scope);
}

// landed reads where a message stands in its thread: its top against the
// scroller's, whether it wears the mark and whether the end button shows.
function landed(page, id, host = "body") {
  return page.evaluate(({ id, host }) => {
    const root = document.querySelector(host);
    const scroller = root.querySelector("[data-assistant-scroll], [data-share-scroll]");
    const bubble = root.querySelector(`[data-assistant-log] [data-message-id="${id}"], [data-share-log] [data-message-id="${id}"]`);
    const end = root.querySelector("[data-chat-end]");
    if (!bubble) return null;
    return {
      offset: Math.round(bubble.getBoundingClientRect().top - scroller.getBoundingClientRect().top),
      marked: bubble.classList.contains("dc-flash"),
      end: !!end && end.checkVisibility(),
    };
  }, { id, host });
}

async function waitLanded(page, id, host = "body") {
  await page.waitForFunction(({ id, host }) => {
    const root = document.querySelector(host);
    const scroller = root.querySelector("[data-assistant-scroll], [data-share-scroll]");
    const bubble = root.querySelector(`[data-assistant-log] [data-message-id="${id}"], [data-share-log] [data-message-id="${id}"]`);
    return !!bubble && bubble.classList.contains("dc-flash") && Math.abs(bubble.getBoundingClientRect().top - scroller.getBoundingClientRect().top) < 30;
  }, { id, host }, { timeout: 10000 }).catch(async (e) => {
    throw new Error(`${id} did not land: ${JSON.stringify(await landed(page, id, host))}, ${e.message}`);
  });
}

// inView reads whether the thread shows a message the way the bar asks it:
// half of it, or half the scroller where it is taller, inside the scroller.
function inView(page, id) {
  return page.evaluate((id) => {
    const scroller = document.querySelector("[data-assistant-scroll]");
    const bubble = document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`);
    if (!bubble) return false;
    const view = scroller.getBoundingClientRect();
    const box = bubble.getBoundingClientRect();
    const seen = Math.min(box.bottom, view.bottom) - Math.max(box.top, view.top);
    return seen > 0 && seen >= Math.min(box.height, view.height) / 2;
  }, id);
}

async function atEnd(page) {
  await page.waitForFunction(() => { const s = document.querySelector("[data-assistant-scroll]"); return s.scrollHeight - s.scrollTop - s.clientHeight <= 2; }, null, { timeout: 10000 });
  await sleep(500);
}

async function answered(page, n) {
  await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="assistant"][data-state="complete"]').length > n, n, { timeout: 30000 });
}

const fx = {};

L.runFeature("assistant-pin-bar", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  const thread = (from) => `${BASE}/assistants/${fx.id}${from ? `?from=${from}#message-${from}` : ""}`;
  const ORDER = () => [K.code, K.auto, K.done, K.user];

  await run("the owner makes an assistant with a long thread", async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the header");
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = JSON.parse(await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    await postAs(page, `/assistants/${fx.id}`, { form: "rename", title: `pinbar-${TAG}` });
    await openThread(page, thread());
    await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "MAGIC" });
    await answered(page, 0);
    seed(fx.id);
    await openThread(page, thread());
    fx.last = await page.evaluate(() => [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].at(-1)?.dataset.messageId);
    const count = await page.locator("[data-assistant-log] > [data-assistant-message]").count();
    assert(fx.last && count <= 22, `the thread opens with ${count} messages and its answer ${fx.last}`);
    return `${SEEDED + 2} messages`;
  });
  if (!fx.id) return;

  try {
    await run("desktop: without pins there is no bar and the thread starts under the head", async () => {
      const seen = await bar(page);
      assert(!seen.shown && seen.room < 2, `without pins the bar reads ${JSON.stringify(seen)}`);
    });

    await run("desktop: pins set elsewhere bring the bar without a reload, one slim line between head and thread on the newest pin", async () => {
      await page.evaluate(() => { window.__stayed = true; });
      for (const kind of ["user", "done", "auto", "code"]) {
        await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: K[kind], pinned: "true" });
        await waitBar(page, K[kind]);
      }
      const seen = await bar(page);
      assert(await page.evaluate(() => window.__stayed === true), "the page loaded again");
      assert(seen.shown && seen.between && seen.fits && seen.height <= 56 && seen.oneLine, `the bar reads ${JSON.stringify(seen)}`);
      assert(seen.label === "Pin 1 of 4 · Claude" && seen.text === "Postgres it is: func main() {} one two", `the newest pin reads ${JSON.stringify(seen)}`);
      assert(seen.thumb && seen.thumb.top === 0 && Math.abs(seen.thumb.size - 0.25) < 0.05, `the mark stands at ${JSON.stringify(seen.thumb)}`);
      const open = await button(page);
      assert(open.w <= 32 && open.h <= 32 && open.top >= 4 && open.bottom >= 4 && open.end >= 8, `the list button reads ${JSON.stringify(open)}`);
      await shot(page, "desktop-bar");
      return `${seen.height}px`;
    });

    await run("desktop: a click on the bar lands on its pin far above the window with the mark and the bar stays, each next click lands on the next older pin and shows it, the walk wraps, the end follows after", async () => {
      await openThread(page, thread());
      const fresh = await bar(page);
      assert(fresh.id === K.code && fresh.label.startsWith("Pin 1 of 4") && fresh.thumb.top === 0, `a fresh page reads ${JSON.stringify(fresh)}`);
      const walked = [];
      for (const [i, id] of [...ORDER(), K.code].entries()) {
        await page.locator(NEXT).click();
        await waitLanded(page, id);
        const after = await bar(page);
        walked.push(`${after.label.split(" · ")[0]} at ${after.thumb.top}`);
        if (i === 0) await shot(page, "desktop-landed");
        assert(pinAt(after, id, (i % 4) + 1, 4), `click ${i + 1} landed on ${id}, the bar reads ${JSON.stringify(after)}`);
      }
      const at = await landed(page, K.code);
      assert(at.end && page.url() === thread(), `after the walk ${JSON.stringify(at)} at ${page.url()}`);
      await page.locator("[data-chat-end]").click();
      await page.waitForFunction((id) => !!document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`), fx.last, { timeout: 10000 });
      await page.waitForFunction(() => { const s = document.querySelector("[data-assistant-scroll]"); return s.scrollHeight - s.scrollTop - s.clientHeight <= 2; }, null, { timeout: 10000 });
      const n = await page.locator('[data-assistant-log] [data-role="assistant"][data-state="complete"]').count();
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "MAGIC" });
      await answered(page, n);
      await sleep(800);
      assert(await page.evaluate(() => { const s = document.querySelector("[data-assistant-scroll]"); return s.scrollHeight - s.scrollTop - s.clientHeight <= 2; }), "the thread did not follow the new answer to the end");
      return walked.join(", ");
    });

    await run("desktop: the list button opens every pin as a dropdown with who, when, first words and Unpin, a row lands and closes it, Escape and a click outside close it", async () => {
      await openThread(page, thread());
      await page.locator(OPEN).click();
      await waitList(page, true);
      const seen = await listed(page);
      const by = Object.fromEntries(seen.rows.map((r) => [r.id, r]));
      assert(seen.shown && seen.room >= 8 && seen.rows.map((r) => r.id).join(" ") === ORDER().join(" "), `the dropdown reads ${JSON.stringify(seen)}`);
      assert(by[K.user].who === "You" && by[K.code].who === "Claude" && by[K.done].who === "DONE: build" && by[K.auto].who === "Nightly run", `the authors read ${JSON.stringify(seen.rows)}`);
      assert(seen.rows.every((r) => r.time && r.text && r.unpin && r.flush && r.under && r.fits && r.size.every((d) => Math.abs(d) <= 1)), `a row is off: ${JSON.stringify(seen.rows)}`);
      await shot(page, "desktop-list");
      await page.keyboard.press("Escape");
      await waitList(page, false);
      await page.locator(OPEN).click();
      await waitList(page, true);
      await page.mouse.click(600, 500);
      await waitList(page, false);
      await page.locator(OPEN).click();
      await waitList(page, true);
      await page.locator(jumpOf(K.done)).click();
      await waitLanded(page, K.done);
      await waitList(page, false);
      assert(pinAt(await bar(page), K.done, 3, 4), `after a row the bar reads ${JSON.stringify(await bar(page))}`);
      await page.locator(NEXT).click();
      await waitLanded(page, K.user);
      assert(pinAt(await bar(page), K.user, 4, 4), `the click after a row reads ${JSON.stringify(await bar(page))}`);
      await page.emulateMedia({ colorScheme: "dark" });
      await page.locator(OPEN).click();
      await waitList(page, true);
      await sleep(300);
      await shot(page, "desktop-list-dark");
      await page.keyboard.press("Escape");
      await page.emulateMedia({ colorScheme: "light" });
    });

    await run("desktop: Unpin of the shown pin moves the bar on, one of another pin keeps it where it stands, a second tab follows pins and unpins without a reload", async () => {
      const second = await page.context().newPage();
      L.wirePage(second, bag);
      try {
        await openThread(page, thread());
        await openThread(second, thread(K.user));
        await second.evaluate(() => { window.__stayed = true; });
        await page.locator(NEXT).click();
        await waitLanded(page, K.code);
        await page.locator(NEXT).click();
        await waitLanded(page, K.auto);
        assert((await bar(page)).id === K.auto, "the bar did not stay on the trigger's answer");
        await page.locator(OPEN).click();
        await waitList(page, true);
        await page.locator(`[data-pin-menu] [data-assistant-pin-entry="${K.auto}"] [data-assistant-unpin]`).click();
        await waitBar(page, K.done);
        const left = await listed(page);
        assert(left.shown && left.rows.map((r) => r.id).join(" ") === [K.code, K.done, K.user].join(" "), `after the unpin the list reads ${JSON.stringify(left)}`);
        assert((await bar(page)).label.startsWith("Pin 2 of 3"), "the bar does not count three pins");
        await page.keyboard.press("Escape");
        await second.waitForFunction((id) => !document.querySelector(`dc-pin-bar [data-pin-bar-row="${id}"]`), K.auto, { timeout: 8000 });
        await second.waitForFunction((id) => !document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`)?.hasAttribute("data-pinned"), K.auto, { timeout: 8000 });
        await page.locator(NEXT).click();
        await waitLanded(page, K.done);
        assert(pinAt(await bar(page), K.done, 2, 3), "the bar did not stay on the pin it moved to");
        await second.locator(OPEN).click();
        await waitList(second, true);
        await second.locator(`[data-pin-menu] [data-assistant-pin-entry="${K.code}"] [data-assistant-unpin]`).click();
        await page.waitForFunction(() => document.querySelectorAll("dc-pin-bar [data-pin-bar-row]").length === 2, null, { timeout: 8000 });
        assert(pinAt(await bar(page), K.done, 1, 2), `after an unpin of another pin the bar reads ${JSON.stringify(await bar(page))}`);
        await page.locator(NEXT).click();
        await waitLanded(page, K.user);
        assert(pinAt(await bar(page), K.user, 2, 2), "the click after an unpin elsewhere did not go on from the pin the bar stood on");
        await second.keyboard.press("Escape");
        await waitList(second, false);
        await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: K.code, pinned: "true" });
        await waitBar(page, K.code);
        await second.locator(`[data-assistant-log] [data-message-id="${K.blocked}"] [data-assistant-pin]`).click();
        await waitBar(page, K.blocked);
        await waitBar(second, K.blocked);
        await second.locator(OPEN).click();
        await waitList(second, true);
        await second.locator(`[data-pin-menu] [data-assistant-pin-entry="${K.blocked}"] [data-assistant-unpin]`).click();
        await page.waitForFunction((id) => !document.querySelector(`dc-pin-bar [data-pin-bar-row="${id}"]`), K.blocked, { timeout: 8000 });
        await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: K.auto, pinned: "true" });
        await waitBar(page, K.auto);
        assert(await second.evaluate(() => window.__stayed === true), "the second tab loaded again");
      } finally {
        await second.close().catch(() => {});
      }
    });

    await run("desktop: a narrow window keeps the bar in its width and the dropdown inside it", async () => {
      await page.setViewportSize({ width: 640, height: 800 });
      try {
        await openThread(page, thread());
        for (const id of [K.auto, K.code, K.done, K.user]) {
          await page.locator(NEXT).click();
          await waitLanded(page, id);
        }
        const seen = await bar(page);
        assert(seen.shown && seen.fits && seen.between && seen.id === K.user && seen.cut && seen.oneLine, `the narrow bar reads ${JSON.stringify(seen)}`);
        await page.locator(OPEN).click();
        await waitList(page, true);
        const list = await listed(page);
        assert(list.shown && list.room >= 8 && list.rows.length === 4 && list.rows.every((r) => r.flush && r.under && r.fits), `the narrow list reads ${JSON.stringify(list)}`);
        await shot(page, "narrow-list");
        await page.keyboard.press("Escape");
        await waitList(page, false);
      } finally {
        await page.setViewportSize({ width: 1360, height: 900 });
      }
    });

    await run("phone: the bar stands under the head, taps and rows walk the pins (fresh, tap, tap, a row, tap, the top row, the second, the bottom, the wrap), the dropdown stays inside the screen, scrolls inside itself, closes on a tap outside and on the jump, landscape too", async () => {
      const ctx = await browser.newContext(PHONE);
      try {
        const phone = await ctx.newPage();
        L.wirePage(phone, bag);
        await L.login(phone);
        await openThread(phone, thread());
        const seen = await bar(phone);
        assert(seen.shown && seen.between && seen.fits && seen.oneLine && seen.label === "Pin 1 of 4 · Nightly run", `the phone's bar reads ${JSON.stringify(seen)}`);
        await shot(phone, "phone-bar");
        const P = [K.auto, K.code, K.done, K.user];
        const walk = [`fresh Pin 1`];
        const tap = () => phone.locator(NEXT).tap();
        const row = (id) => async () => {
          await phone.locator(OPEN).tap();
          await waitList(phone, true);
          await phone.locator(jumpOf(id)).tap();
        };
        for (const [name, act, n] of [["tap", tap, 1], ["tap", tap, 2], ["row 3", row(P[2]), 3], ["tap", tap, 4], ["top row", row(P[0]), 1], ["row 2", row(P[1]), 2], ["bottom row", row(P[3]), 4], ["tap", tap, 1]]) {
          await act();
          await waitLanded(phone, P[n - 1]);
          await waitList(phone, false);
          const now = await bar(phone);
          walk.push(`${name} Pin ${n}`);
          await shot(phone, `phone-walk-${walk.length - 1}`);
          assert(pinAt(now, P[n - 1], n, 4), `${walk.join(", ")}: the phone's bar reads ${JSON.stringify(now)}`);
        }
        const extra = Array.from({ length: 8 }, (_, i) => sid(100 + 2 * i));
        for (const id of extra) await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: id, pinned: "true" });
        await waitBar(phone, extra.at(-1));
        await phone.locator(OPEN).tap();
        await waitList(phone, true);
        const list = await listed(phone);
        assert(list.shown && list.room >= 8 && list.scrolls && list.rows.length === 12 && list.rows.every((r) => r.fits && r.unpin && r.flush && r.under), `the phone's dropdown reads ${JSON.stringify(list)}`);
        await shot(phone, "phone-list");
        for (const id of extra) await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: id, pinned: "false" });
        await phone.waitForFunction(() => document.querySelectorAll("dc-pin-bar [data-pin-bar-row]").length === 4, null, { timeout: 8000 });
        await phone.touchscreen.tap(195, 700);
        await waitList(phone, false);
        await phone.locator(OPEN).tap();
        await waitList(phone, true);
        await phone.locator(jumpOf(K.user)).tap();
        await waitLanded(phone, K.user);
        await waitList(phone, false);
        await phone.locator("[data-chat-end]").tap();
        await phone.waitForFunction((id) => !!document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`), fx.last, { timeout: 10000 });
        await phone.setViewportSize({ width: 844, height: 390 });
        await sleep(500);
        const wide = await bar(phone);
        assert(wide.shown && wide.fits && wide.between, `landscape reads ${JSON.stringify(wide)}`);
        await phone.locator(OPEN).tap();
        await waitList(phone, true);
        const wideList = await listed(phone);
        assert(wideList.shown && wideList.room >= 8, `landscape's dropdown reads ${JSON.stringify(wideList)}`);
        await shot(phone, "phone-landscape");
        await phone.locator(jumpOf(K.code)).tap();
        await waitLanded(phone, K.code);
        return walk.join(", ");
      } finally {
        await ctx.close().catch(() => {});
      }
    });

    await run("phone: the bar reads the thread at the tap and keeps no landing (tap, tap, tap, the page again at the end, tap, tap while it shows, a scroll away, tap, the wrap, a pin scrolled into view by hand, tap, a reload at the end, tap, the end with a new answer, tap)", async () => {
      const ctx = await browser.newContext(PHONE);
      try {
        const phone = await ctx.newPage();
        L.wirePage(phone, bag);
        await L.login(phone);
        await openThread(phone, thread());
        const P = [K.auto, K.code, K.done, K.user];
        const walk = [];
        const tap = async (name, n) => {
          await phone.locator(NEXT).tap();
          await waitLanded(phone, P[n - 1]);
          const now = await bar(phone);
          walk.push(`${name} Pin ${n}`);
          assert(pinAt(now, P[n - 1], n, 4), `${walk.join(", ")}: the bar reads ${JSON.stringify(now)}`);
        };
        const away = async (id) => {
          await phone.evaluate(() => { const s = document.querySelector("[data-assistant-scroll]"); s.scrollTop += 2 * s.clientHeight; });
          await sleep(400);
          assert(!(await inView(phone, id)), `${walk.join(", ")}: ${id} still shows after the scroll`);
        };
        await tap("tap", 1);
        await tap("tap", 2);
        await tap("tap", 3);
        await phone.evaluate(() => { document.querySelector("dc-assistant").dataset.before = "1"; });
        await phone.evaluate((href) => window.pe.navigate(href), `/assistants/${fx.id}`);
        await phone.waitForFunction(() => { const a = document.querySelector("dc-assistant[ready]"); return !!a && !a.dataset.before; }, null, { timeout: 15000 });
        await atEnd(phone);
        const again = await bar(phone);
        assert(pinAt(again, K.done, 3, 4) && !(await inView(phone, K.done)), `the page came again at the end with the bar on ${JSON.stringify(again)}`);
        await tap("page again at the end, tap", 3);
        await shot(phone, "phone-again-landed");
        await tap("tap while it shows", 4);
        await away(K.user);
        await tap("scroll away, tap", 4);
        await tap("tap while it shows", 1);
        await away(K.auto);
        await phone.evaluate((id) => document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`).scrollIntoView({ block: "center", behavior: "instant" }), K.auto);
        await sleep(400);
        assert(await inView(phone, K.auto), `${walk.join(", ")}: the pin scrolled back by hand does not show`);
        await tap("scrolled into view by hand, tap", 2);
        await phone.reload({ waitUntil: "domcontentloaded" });
        await phone.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
        await atEnd(phone);
        const reloaded = await bar(phone);
        assert(pinAt(reloaded, K.auto, 1, 4) && !(await inView(phone, K.auto)), `after a reload at the end the bar reads ${JSON.stringify(reloaded)}`);
        await tap("reload at the end, tap", 1);
        await tap("tap while it shows", 2);
        await phone.locator("[data-chat-end]").tap();
        await phone.waitForFunction((id) => !!document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`), fx.last, { timeout: 10000 });
        await atEnd(phone);
        const n = await phone.locator('[data-assistant-log] [data-role="assistant"][data-state="complete"]').count();
        await postAs(phone, `/assistants/${fx.id}`, { form: "message", message: "MAGIC" });
        await answered(phone, n);
        await atEnd(phone);
        const loaded = await phone.evaluate((id) => !!document.querySelector(`[data-assistant-log] [data-message-id="${id}"]`), K.code);
        assert(!(await inView(phone, K.code)) && pinAt(await bar(phone), K.code, 2, 4), `${walk.join(", ")}: at the end after a new answer the bar reads ${JSON.stringify(await bar(phone))}`);
        await tap(`the end with a new answer${loaded ? "" : " outside the window"}, tap`, 2);
        return walk.join(", ");
      } finally {
        await ctx.close().catch(() => {});
      }
    });

    await run("editor tab: the bar stands over the tab's thread, a click lands there, its list lands and closes", async () => {
      await L.createProject(page, PROJECT);
      fx.project = true;
      await page.goto(`${BASE}/projects/${PROJECT}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-group]", { state: "attached", timeout: 20000 });
      await sleep(1500);
      await page.keyboard.press("Control+i");
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), fx.id, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${fx.id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      await sleep(800);
      const seen = await bar(page, host);
      assert(seen.shown && seen.between && seen.id === K.auto, `the tab's bar reads ${JSON.stringify(seen)}`);
      await page.locator(`${host} [data-pin-bar-next]`).click();
      await waitLanded(page, K.auto, host);
      await page.locator(`${host} [data-pin-list-open]`).click();
      await waitList(page, true, host);
      await shot(page, "editor-list");
      await page.locator(jumpOf(K.user, host)).click();
      await waitLanded(page, K.user, host);
      await waitList(page, false, host);
      await shot(page, "editor-landed");
    });

    await run("guest: a guest of a shared link has the bar and the list without Unpin, lands and follows a new pin", async () => {
      await openThread(page, thread());
      const made = await postAs(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `pinbar-${TAG}`, assistant: fx.id });
      const link = new URL((made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]);
      const ctx = await browser.newContext(PHONE);
      try {
        const guest = await ctx.newPage();
        L.wirePage(guest, bag);
        await openThread(guest, `${BASE}${link.pathname}/assistants/${fx.id}`);
        const seen = await bar(guest);
        assert(seen.shown && seen.between && seen.label === "Pin 1 of 4 · Nightly run", `the guest's bar reads ${JSON.stringify(seen)}`);
        await guest.locator(NEXT).tap();
        await waitLanded(guest, K.auto);
        await guest.locator(OPEN).tap();
        await waitList(guest, true);
        const list = await listed(guest);
        assert(list.shown && list.rows.length === 4 && list.rows.every((r) => !r.unpin && r.flush && r.under) && await guest.locator("[data-assistant-unpin]").count() === 0, `the guest's list reads ${JSON.stringify(list)}`);
        const href = await guest.locator(jumpOf(K.user)).getAttribute("href");
        assert(href.startsWith(`${link.pathname}/assistants/${fx.id}?from=`), `the guest's pin leads to ${href}`);
        await shot(guest, "guest-list");
        await guest.locator(jumpOf(K.user)).tap();
        await waitLanded(guest, K.user);
        await waitList(guest, false);
        await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: K.blocked, pinned: "true" });
        await waitBar(guest, K.blocked);
        await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: K.blocked, pinned: "false" });
        await guest.waitForFunction((id) => !document.querySelector(`dc-pin-bar [data-pin-bar-row="${id}"]`), K.blocked, { timeout: 8000 });
      } finally {
        await ctx.close().catch(() => {});
      }
    });

    await run("a waiting message pinned and taken back leaves the bar without an error", async () => {
      await openThread(page, thread());
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "SLOW please" });
      await page.waitForSelector('[data-assistant-log] [data-state="streaming"]', { timeout: 15000 });
      const queued = JSON.parse(await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "Waiting one" }));
      const waiting = queued.userMessageId;
      assert(queued.queued && waiting, `the second message did not wait: ${JSON.stringify(queued)}`);
      await page.waitForSelector(`[data-message-id="${waiting}"] [data-assistant-pin]`, { timeout: 10000 });
      await page.locator(`[data-message-id="${waiting}"] [data-assistant-pin]`).click();
      await waitBar(page, waiting);
      await page.evaluate(() => {
        window.__toasts = 0;
        new MutationObserver((records) => records.forEach((r) => r.addedNodes.forEach((n) => { if (n.nodeType === 1 && (n.matches(".dc-toast") || n.querySelector?.(".dc-toast"))) window.__toasts += 1; }))).observe(document.body, { childList: true, subtree: true });
      });
      await page.locator(`[data-assistant-discard="${waiting}"]`).click();
      await page.waitForFunction((id) => !document.querySelector(`dc-pin-bar [data-pin-bar-row="${id}"]`), waiting, { timeout: 8000 });
      await page.locator("[data-assistant-cancel]").click();
      await page.waitForFunction(() => !document.querySelector("dc-assistant[running]"), null, { timeout: 20000 });
      assert(await page.evaluate(() => window.__toasts) === 0, "taking the message back showed a toast");
      assert((await bar(page)).label.startsWith("Pin 1 of 4"), "the bar does not count four pins again");
    });

    await run("desktop: the last unpin takes the bar away", async () => {
      await openThread(page, thread());
      for (const id of ORDER()) await postAs(page, `/assistants/${fx.id}`, { form: "pin", message: id, pinned: "false" });
      await waitBar(page, "");
      const seen = await bar(page);
      assert(!seen.shown && seen.room < 2, `after the last unpin the bar reads ${JSON.stringify(seen)}`);
    });
  } finally {
    await run("the run deletes its link, project and assistant", async () => {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      const row = await page.evaluate((a) => document.querySelector(`[data-share-assistant="${a}"]`)?.closest("[data-share-row]")?.dataset.shareRow || "", fx.id);
      if (row) await postAs(page, `/settings/sharing/${row}`, { form: "revoke" });
      if (fx.project) await L.deleteProject(page, PROJECT);
      await postAs(page, `/assistants/${fx.id}`, { form: "delete" });
      assert(!fs.existsSync(instanceDir(fx.id)), "the assistant outlived the run");
    });
  }
});
