const L = require("./lib");
const { assert, BASE, sleep } = L;
const { guestPage } = require("./project-share-guest");
const { typedEarly } = require("./filter-early");

// The search through the assistants' list filter (`ctx_filter.gohtml` with
// Wide, `filterRows` in ctx-sheet.js, `dc-assistant-search`, `GET
// /assistants/search`, `Hits` in internal/assistant, assistant_search.gohtml).
//
// Desktop: the list filter stands above the assistants in the list column as
// the one field, with no magnifier and no search sheet. It narrows the rows by
// their text as the phone's filter does. The messages that hold every typed
// word stand under the rows, newest first, naming the assistant and who
// spoke, every word marked as written. Enter opens the first row left, else
// the first message. A message lands on itself from its place on (`?from=`)
// and flashes, the flash is recorded from before the click. The field and the
// messages come back after a landing and after back. A message or a row
// opened from a long list changes only the right side: on every frame the
// column keeps its messages and its scroll position without a new request,
// and it marks the opened message as current. A pinned message lands under
// the pin bar. Typing fast ends on the last word, odd characters answer
// without markup or error, a word nobody wrote answers no row, the clear
// button brings the rows back and takes the messages away. The terminals
// column hides its filter on a desktop.
//
// Spinner: a search the runner holds back shows a spinner where the messages
// go, centered with room above and below, 300ms after its request, with the
// box busy for screen readers, and the messages replace it. A fast search never shows it. Clearing the field takes
// it away at once and the late answer shows nothing, no match and a failure
// take its place, a newer text keeps it until its own messages show and the
// older answer never shows. The phone's sheet shows it the same way.
//
// Phone (390px, touch): the assistants sheet holds the same one field,
// unfocused. A tap and typing narrow the rows and list the messages under
// them, a tap on a message lands on it. Back and the sheet opened again bring
// the word and the messages back. A filter cleared in the sheet stays clear
// through an assistant event while the sheet is closed. A name narrows the
// rows to its assistant, Enter opens it. The sheet opened again after a
// landing shows the same messages at the same scroll position at once.
//
// Phone and desktop: the same queries give the same rows and messages in the
// same order with the same marks: "notes release", a word of a name and of
// three messages, words of one message in another order, Grüße. Enter opens
// the first row on both.
//
// Guest: a link's assistant page filters its rows on both views and asks for
// no message.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH for the fake
// claude, a scratch HOME). The run makes three assistants and a link and
// deletes the assistants, which ends the link. It names the assistants before
// their first message, so no title made from a message holds the words it
// searches. SHOTS_DIR, when set, takes a desktop and a phone screenshot of the
// same query.

const TAG = `needle${Date.now().toString(36).slice(-5)}`;
const KIWI = `kiwi${Date.now().toString(36).slice(-5)}`;
const DESK = ".dc-app > .dc-ctx";
const PHONE = "dc-ctx-sheet:not([hidden])";
const field = (root) => `${root} [data-ctx-filter]`;
const hit = (root) => `${root} [data-assistant-hit]`;
const box = (root) => `${root} dc-assistant-search`;
const SHOTS = process.env.SHOTS_DIR || "";
const ORIGIN = new URL(BASE).origin;

async function csrfOf(page) {
  return page.evaluate(() => document.querySelector('meta[name="csrf-token"]')?.content || "");
}

async function newAssistant(page) {
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  const created = await page.request.post(`${BASE}/assistants/new`, { form: { csrf_token: await csrfOf(page), form: "new", coder: "claude" }, headers: { Accept: "application/json" } });
  const id = (await created.json().catch(() => ({}))).id || "";
  assert(id, `no assistant: ${created.status()}`);
  return id;
}

async function rename(page, id, title) {
  const res = await page.request.post(`${BASE}/assistants/${id}`, { form: { csrf_token: await csrfOf(page), form: "rename", title }, headers: { Accept: "application/json" } });
  assert(res.ok(), `rename: ${res.status()}`);
}

async function idle(page) {
  await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
}

async function send(page, text) {
  await idle(page);
  const before = await page.locator('[data-role="assistant"]').count();
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
  await page.waitForFunction((count) => {
    const answers = document.querySelectorAll('[data-role="assistant"]');
    return answers.length > count && answers[answers.length - 1].getAttribute("data-state") !== "streaming";
  }, before, { timeout: 30000 });
  await idle(page);
}

// The module of the list column filters the rows, so the page is ready only
// with it. filter-early.js types before it came.
async function open(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  assert(!(await L.waitUpgraded(page, ["dc-ctx-sheet"])).length, "the module of the list column never loaded");
}

// A view as it shows: the rows the filter leaves, then the messages, each
// with where it leads and the words it marks.
function view(target, root) {
  return target.evaluate((root) => {
    const shown = (n) => n.getClientRects().length > 0;
    const marks = (n) => [...n.querySelectorAll("mark")].map((m) => m.textContent);
    const rows = [...document.querySelectorAll(`${root} [data-assistant-body] [data-assistant-instance]`)].filter(shown).map((n) => ({ href: n.getAttribute("href"), marks: marks(n) }));
    const hits = [...document.querySelectorAll(`${root} [data-assistant-hit]`)].filter(shown).map((a) => ({
      href: a.getAttribute("href"),
      marks: marks(a),
      text: a.textContent.replace(/\s+/g, " ").trim(),
      time: !!a.querySelector("dc-time"),
    }));
    return { rows, hits };
  }, root);
}

// The messages stand for the query once the box says it answered it.
async function answered(target, root, query) {
  await target.waitForFunction(({ sel, query }) => document.querySelector(sel)?.dataset.query === query, { sel: box(root), query }, { timeout: 8000 }).catch(async (error) => {
    const at = await target.evaluate((sel) => ({ query: document.querySelector(sel)?.dataset.query, boxes: document.querySelectorAll(sel).length, url: location.href }), box(root));
    throw new Error(`${root} never answered ${JSON.stringify(query)}: ${JSON.stringify(at)} (${error.message.split("\n")[0]})`);
  });
  return view(target, root);
}

async function search(target, root, query) {
  await target.fill(field(root), query);
  return answered(target, root, query.trim());
}

function recordFlashes() {
  if (window.dcFlashed) return;
  window.dcFlashed = [];
  new MutationObserver((records) => {
    for (const r of records) if (r.target.classList?.contains("dc-flash") && r.target.id) window.dcFlashed.push(r.target.id);
  }).observe(document, { attributes: true, attributeFilter: ["class"], subtree: true });
}

async function watchFlashes(page) {
  await page.addInitScript(recordFlashes);
  await page.evaluate(recordFlashes);
}

function forgetFlashes(page) {
  return page.evaluate(() => { window.dcFlashed.length = 0; });
}

function landed(page) {
  return page.evaluate(() => {
    const id = decodeURIComponent(window.location.hash.slice("#message-".length));
    const node = document.getElementById(`message-${id}`);
    const scroller = document.querySelector("dc-assistant [data-assistant-scroll]");
    if (!node || !scroller) return { found: false };
    const box = node.getBoundingClientRect();
    const port = scroller.getBoundingClientRect();
    return { found: true, inView: box.bottom > port.top && box.top < port.bottom, flashed: (window.dcFlashed || []).includes(node.id), messages: document.querySelectorAll("[data-assistant-message]").length };
  });
}

async function waitLanded(page, url) {
  await page.waitForURL(url, { timeout: 15000 });
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  for (let i = 0; i < 40; i += 1) {
    const at = await landed(page);
    if (at.found && at.inView) return at;
    await sleep(100);
  }
  return landed(page);
}

// What a column shows on every painted frame while an action opens a page:
// its messages and its scroll position.
async function framesOf(target, root, act) {
  await target.evaluate((root) => {
    window.dcFrames = [];
    const tick = () => {
      const column = document.querySelector(root);
      if (column) window.dcFrames.push({ hits: column.querySelectorAll("[data-assistant-hit]").length, top: Math.round(column.querySelector(".dc-ctx-body").scrollTop) });
      window.dcFrame = requestAnimationFrame(tick);
    };
    tick();
  }, root);
  await act();
  await sleep(600);
  return target.evaluate(() => { cancelAnimationFrame(window.dcFrame); return window.dcFrames; });
}

// Scrolls a column's list down into its messages and names a message in view.
async function scrollDown(target, root) {
  return target.evaluate((root) => {
    const body = document.querySelector(`${root} .dc-ctx-body`);
    body.scrollTop = Math.round((body.scrollHeight - body.clientHeight) * 0.7);
    const box = body.getBoundingClientRect();
    const hits = [...body.querySelectorAll("[data-assistant-hit]")];
    const nth = hits.findIndex((hit) => { const r = hit.getBoundingClientRect(); return r.top > box.top + 60 && r.bottom < box.bottom - 20; });
    return { top: Math.round(body.scrollTop), hits: hits.length, nth, href: hits[nth]?.getAttribute("href") || "" };
  }, root);
}

// What a box shows on every painted frame from now on: a spinner, whether it
// is busy, the query it answered and its messages. spinFrames stops and
// answers them.
function recordSpin(sel) {
  cancelAnimationFrame(window.dcSpinFrame);
  window.dcSpin = [];
  const start = performance.now();
  const tick = () => {
    const box = document.querySelector(sel);
    const spinner = box?.querySelector(".spinner-border");
    window.dcSpin.push({
      at: Math.round(performance.now() - start),
      spin: !!spinner && spinner.getClientRects().length > 0 && getComputedStyle(spinner).visibility !== "hidden",
      busy: box?.getAttribute("aria-busy") === "true",
      query: box?.dataset.query ?? null,
      hits: box?.querySelectorAll("[data-assistant-hit]").length || 0,
    });
    window.dcSpinFrame = requestAnimationFrame(tick);
  };
  tick();
}

function spinFrames(target) {
  return target.evaluate(() => { cancelAnimationFrame(window.dcSpinFrame); return window.dcSpin; });
}

// The spinner as it stands in a column.
function spinnerIn(target, root) {
  return target.evaluate((root) => {
    const column = document.querySelector(root);
    const box = column.querySelector("dc-assistant-search");
    const spinner = box.querySelector(".spinner-border");
    if (!spinner) return { spinner: false, busy: box.getAttribute("aria-busy") === "true" };
    const r = spinner.getBoundingClientRect();
    const c = column.getBoundingClientRect();
    const line = spinner.parentElement;
    return {
      spinner: r.width > 0 && getComputedStyle(spinner).visibility !== "hidden",
      busy: box.getAttribute("aria-busy") === "true",
      role: spinner.getAttribute("role"),
      label: spinner.getAttribute("aria-label") || "",
      under: r.top >= column.querySelector("[data-assistant-body]").getBoundingClientRect().bottom - 1,
      inside: r.left >= c.left && r.right <= c.right && r.bottom <= c.bottom,
      size: Math.round(r.width),
      centered: Math.abs((r.left + r.right - c.left - c.right) / 2) <= 1,
      above: spinner.offsetTop - line.offsetTop,
      below: line.offsetTop + line.offsetHeight - spinner.offsetTop - spinner.offsetHeight,
      hits: box.querySelectorAll("[data-assistant-hit]").length,
    };
  }, root);
}

const isSearch = (url) => url.pathname.endsWith("/assistants/search");

const steady = (frames, at) => frames.length > 0 && frames.every((f) => f.hits === at.hits && Math.abs(f.top - at.top) <= 1);

const fromItself = (href, id) => {
  const message = href.split("#message-")[1];
  return !!message && href === `/assistants/${id}?from=${message}#message-${message}`;
};

L.runFeature("assistant-search", async ({ browser, bag, engine, page, run, mobilePage }) => {
  const fx = { old: "", recent: "", notes: "", link: "" };
  const searches = [];
  page.on("request", (r) => { if (new URL(r.url()).pathname.endsWith("/assistants/search")) searches.push(r.url()); });

  await run("setup: one assistant with the word older than the window, one with it in its last message, one of release notes", async () => {
    fx.old = await newAssistant(page);
    await rename(page, fx.old, "Search old");
    await open(page, fx.old);
    await send(page, `MAGIC the ${TAG.toUpperCase()} stands at the start`);
    for (let i = 0; i < 10; i += 1) await send(page, `MAGIC filler ${i}`);
    fx.recent = await newAssistant(page);
    await rename(page, fx.recent, "Search recent");
    await open(page, fx.recent);
    await send(page, `MAGIC a ${TAG} again`);
    fx.notes = await newAssistant(page);
    await rename(page, fx.notes, `Release notes ${KIWI} Grüße`);
    await open(page, fx.notes);
    await send(page, `MAGIC the notes for the next release ${KIWI}`);
    await send(page, `MAGIC Viele Grüße von ${KIWI}`);
    await send(page, `MAGIC ${KIWI} once more`);
    await open(page, fx.recent);
    await watchFlashes(page);
    return `${fx.old.slice(0, 8)} with 22 messages, ${fx.recent.slice(0, 8)}, ${fx.notes.slice(0, 8)}`;
  });

  await run("on desktop the list filter stands above the assistants in the list column as the one field, no magnifier and no search sheet, the terminals column hides its filter", async () => {
    await page.fill(field(DESK), "");
    const look = await page.evaluate((root) => {
      const shown = (n) => !!n && n.getClientRects().length > 0 && getComputedStyle(n).visibility !== "hidden";
      const column = document.querySelector(root);
      const filter = column.querySelector(".dc-ctx-filter");
      const rows = column.querySelector("[data-assistant-body]");
      return {
        filter: shown(filter) && filter.getBoundingClientRect().height > 0,
        above: filter.getBoundingClientRect().bottom <= rows.getBoundingClientRect().top + 1,
        fields: [...column.querySelectorAll("input:not([type=hidden])")].filter(shown).length,
        magnifier: !!document.querySelector("[data-assistant-search-button]"),
        sheet: !!document.querySelector("#assistant-search"),
        tools: [...column.querySelectorAll(".dc-ctx-tools > button")].map((b) => b.getAttribute("aria-label")),
      };
    }, DESK);
    assert(look.filter && look.above && look.fields === 1 && !look.magnifier && !look.sheet, `the column reads ${JSON.stringify(look)}`);
    assert(look.tools[0] === "Memory" && look.tools[1] === "Templates", `the head's tools read ${JSON.stringify(look.tools)}`);
    await page.goto(`${BASE}/terminals`, { waitUntil: "domcontentloaded" });
    const other = await page.evaluate((root) => {
      const filter = document.querySelector(`${root} .dc-ctx-filter`);
      return filter ? getComputedStyle(filter).display : "none";
    }, DESK);
    assert(other === "none", `the terminals column shows its filter on desktop (${other})`);
  });

  await run("the filter matches a row's whole text as before, the messages that hold every word stand under the rows", async () => {
    await open(page, fx.recent);
    // A row shows its last change too, so 22 alone is also a minute or a day
    // of the other rows. 77 is neither.
    const count = await search(page, DESK, "old 22 messages");
    assert(count.rows.length === 1 && count.rows[0].href === `/assistants/${fx.old}` && count.hits.length === 0, `"old 22 messages" left ${JSON.stringify(count)}`);
    const other = await search(page, DESK, "old 77 messages");
    assert(other.rows.length === 0 && other.hits.length === 0, `"old 77 messages" left ${JSON.stringify(other)}`);
    const found = await search(page, DESK, TAG);
    assert(found.rows.length === 0 && found.hits.length === 2, `the word left ${JSON.stringify(found)}`);
    assert(fromItself(found.hits[0].href, fx.recent) && fromItself(found.hits[1].href, fx.old), `the hits link ${found.hits.map((h) => h.href)}`);
    assert(found.hits[0].marks.join() === TAG && found.hits[1].marks.join() === TAG.toUpperCase(), `marks read ${JSON.stringify(found.hits.map((h) => h.marks))}`);
    assert(found.hits.every((h) => h.text.includes("You") && h.time), `a message names who spoke and when: ${JSON.stringify(found.hits)}`);
    const place = await page.evaluate((root) => {
      const column = document.querySelector(root);
      return {
        under: column.querySelector("dc-assistant-search").getBoundingClientRect().top >= column.querySelector("[data-assistant-body]").getBoundingClientRect().bottom - 1,
        head: [...column.querySelectorAll(".editor-palette-group-head")].map((n) => n.textContent.trim()),
      };
    }, DESK);
    assert(place.under && place.head.join() === "In messages", `the messages stand ${JSON.stringify(place)}`);
    return found.hits.map((h) => h.text).join(" | ");
  });

  await run("Enter lands on the newest message and flashes it, the field and the messages come back after the landing", async () => {
    await forgetFlashes(page);
    await page.focus(field(DESK));
    await page.keyboard.press("Enter");
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.recent}\\?from=[^#]+#message-`));
    assert(at.found && at.inView && at.flashed, `the hit is not in view and flashing: ${JSON.stringify(at)}`);
    const back = await answered(page, DESK, TAG);
    assert(await page.inputValue(field(DESK)) === TAG && back.hits.length === 2 && back.rows.length === 0, `after the landing the column reads ${JSON.stringify(back)}`);
  });

  await run("the older message opens its thread from itself on with 22 messages and flashes it", async () => {
    await forgetFlashes(page);
    await page.click(`${hit(DESK)} >> nth=1`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.old}\\?from=[^#]+#message-`));
    assert(at.found && at.inView && at.flashed, `the old hit is not in view and flashing: ${JSON.stringify(at)}`);
    assert(at.messages === 22, `the thread from the hit on shows ${at.messages} messages, want 22`);
    await answered(page, DESK, TAG);
    return `${at.messages} messages`;
  });

  await run("a pinned message older than the window lands on itself under the pin bar", async () => {
    const message = page.url().split("#message-")[1];
    const res = await page.request.post(`${BASE}/assistants/${fx.old}`, { form: { csrf_token: await csrfOf(page), form: "pin", message, pinned: "true" }, headers: { Accept: "application/json" } });
    assert(res.ok(), `pin: ${res.status()}`);
    await open(page, fx.recent);
    await answered(page, DESK, TAG);
    await page.click(`${hit(DESK)} >> nth=1`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.old}\\?from=${message}#message-${message}`));
    assert(at.found && at.inView, `the pinned hit is not in view: ${JSON.stringify(at)}`);
    const look = await page.evaluate((id) => {
      const bar = document.querySelector("dc-assistant dc-pin-bar");
      const node = document.getElementById(`message-${id}`);
      const barBox = bar?.getBoundingClientRect();
      return {
        bar: !!bar && getComputedStyle(bar).display !== "none" && barBox.height > 0,
        below: !!bar && node.getBoundingClientRect().bottom > barBox.bottom,
        pinned: node.hasAttribute("data-pinned"),
      };
    }, message);
    assert(look.bar && look.below && look.pinned, `the pinned hit under the bar reads ${JSON.stringify(look)}`);
  });

  await run("a message in the open thread lands on it, back returns to the page before with the field and the messages", async () => {
    await open(page, fx.recent);
    const before = page.url();
    await answered(page, DESK, TAG);
    await page.click(`${hit(DESK)} >> nth=0`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.recent}\\?from=[^#]+#message-`));
    assert(at.found && at.inView, `the hit in the open thread is not in view: ${JSON.stringify(at)}`);
    await page.goBack();
    await page.waitForURL(before, { timeout: 8000 });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const back = await answered(page, DESK, TAG);
    assert(back.hits.length === 2, `after back the column reads ${JSON.stringify(back)}`);
  });

  await run("a message opened from a long list changes only the right side, on every frame the column keeps its messages and scroll position without a new request and marks the message, after back and for a row alike", async () => {
    await page.setViewportSize({ width: 1360, height: 600 });
    try {
      await open(page, fx.recent);
      const before = page.url();
      await search(page, DESK, "MAGIC");
      const at = await scrollDown(page, DESK);
      assert(at.top > 50 && at.nth >= 0, `the list of MAGIC does not scroll: ${JSON.stringify(at)}`);
      await sleep(300);
      const asked = searches.length;
      const landing = await framesOf(page, DESK, async () => {
        await page.click(`${hit(DESK)} >> nth=${at.nth}`);
        await waitLanded(page, new RegExp(`\\?from=${at.href.split("#message-")[1]}#message-`));
      });
      const current = await page.$$eval(`${hit(DESK)}.active`, (hits) => hits.map((a) => a.getAttribute("href")));
      assert(steady(landing, at), `the column moved or blanked on the landing: ${JSON.stringify(landing.filter((f) => !steady([f], at)).slice(0, 3))} of ${landing.length} frames, want ${JSON.stringify(at)}`);
      assert(current.length === 1 && current[0] === at.href, `the current message reads ${JSON.stringify(current)}, want ${at.href}`);
      const look = await page.evaluate((root) => {
        const paint = (node) => { const style = getComputedStyle(node); return `${style.backgroundColor} ${style.boxShadow}`; };
        return { hit: paint(document.querySelector(`${root} [data-assistant-hit].active`)), row: paint(document.querySelector(`${root} [data-assistant-instance].active`)) };
      }, DESK);
      assert(look.hit === look.row && look.hit.includes("inset"), `the current message looks ${look.hit}, the current row ${look.row}`);
      const back = await framesOf(page, DESK, async () => {
        await page.goBack();
        await page.waitForURL(before, { timeout: 8000 });
        await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      });
      assert(steady(back, at) && !(await page.$(`${hit(DESK)}.active`)), `after back the column read ${JSON.stringify(back.slice(-1))} of ${back.length} frames, want ${JSON.stringify(at)}`);
      await search(page, DESK, KIWI);
      const row = { hits: 3, top: 0 };
      const asked2 = searches.length;
      const opened = await framesOf(page, DESK, async () => {
        await page.click(`${DESK} [data-assistant-body] [href="/assistants/${fx.notes}"]`);
        await page.waitForURL(`${BASE}/assistants/${fx.notes}`, { timeout: 15000 });
        await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      });
      assert(steady(opened, row) && searches.length === asked2, `the row's page read ${JSON.stringify(opened.slice(-1))} of ${opened.length} frames, asked ${searches.length - asked2} times`);
      assert(searches.length === asked2 && asked2 === asked + 1, `the landing and back asked for messages again: ${searches.length - asked - 1}`);
      return `${at.hits} messages at ${at.top}px, ${landing.length} and ${back.length} frames`;
    } finally {
      await page.setViewportSize({ width: 1360, height: 900 });
    }
  });

  await run("typing fast ends on the last word, odd characters answer without markup or error", async () => {
    await page.fill(field(DESK), "");
    await page.type(field(DESK), `${TAG}zz`, { delay: 15 });
    for (let i = 0; i < TAG.length + 2; i += 1) await page.keyboard.press("Backspace", { delay: 5 });
    await page.type(field(DESK), "MAGIC filler 7", { delay: 5 });
    const last = await answered(page, DESK, "MAGIC filler 7");
    await sleep(600);
    const still = await view(page, DESK);
    assert(last.hits.length === 1 && JSON.stringify(still) === JSON.stringify(last) && last.hits[0].marks.join() === "MAGIC,filler,7", `the list ended on ${JSON.stringify(still)}`);
    for (const word of ["<script>alert(1)</script>", "%", "#", `"'`, "x", "   "]) {
      await search(page, DESK, word);
      const state = await page.evaluate((sel) => {
        const node = document.querySelector(sel);
        return { scripts: node.querySelectorAll("script").length, alert: !!node.querySelector("[role=alert]") };
      }, box(DESK));
      assert(!state.scripts && !state.alert, `${word} broke the list: ${JSON.stringify(state)}`);
    }
  });

  await run("a word nobody wrote answers no row, the clear button brings the rows back and takes the messages away", async () => {
    const none = await search(page, DESK, `${TAG}zz`);
    const text = await page.textContent(box(DESK));
    assert(none.rows.length === 0 && none.hits.length === 0 && /No message matches/.test(text), `a word nobody wrote left ${JSON.stringify(none)} ${text}`);
    await page.click(`${DESK} [data-ctx-filter-clear]`);
    const cleared = await answered(page, DESK, "");
    const clear = await page.$eval(`${DESK} [data-ctx-filter-clear]`, (b) => getComputedStyle(b).display);
    assert(await page.inputValue(field(DESK)) === "" && cleared.rows.length >= 3 && cleared.hits.length === 0 && (await page.textContent(box(DESK))).trim() === "" && clear === "none", `the clear left ${JSON.stringify(cleared)}, its button ${clear}`);
  });

  // Holds every search request for slow.ms, then answers it, or fails it.
  const slow = { ms: 0, fail: false };
  const slowSearch = async (route) => {
    const { ms, fail } = slow;
    if (ms) await sleep(ms);
    if (fail) return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "The search broke." }) }).catch(() => {});
    return route.continue().catch(() => {});
  };

  await run("a slow search shows a spinner under the rows after a moment with the box busy, the messages replace it, a fast search shows none", async () => {
    await open(page, fx.recent);
    await search(page, DESK, TAG);
    await page.route(isSearch, slowSearch);
    try {
      slow.ms = 1200;
      await page.evaluate(recordSpin, box(DESK));
      await page.fill(field(DESK), KIWI);
      await page.waitForSelector(`${box(DESK)} .spinner-border`, { timeout: 3000 });
      const look = await spinnerIn(page, DESK);
      assert(look.spinner && look.busy && look.role === "status" && look.label && look.under && look.inside && look.centered && look.above >= 16 && look.below >= 16 && look.hits === 0 && look.size <= 24, `the spinner stands ${JSON.stringify(look)}`);
      const found = await answered(page, DESK, KIWI);
      await sleep(200);
      const frames = await spinFrames(page);
      const busyAt = frames.find((f) => f.busy)?.at;
      const spinAt = frames.find((f) => f.spin)?.at;
      const shownAt = frames.find((f) => f.query === KIWI)?.at;
      assert(found.hits.length === 3, `the slow search found ${JSON.stringify(found)}`);
      assert(spinAt - busyAt >= 250, `the spinner came ${spinAt - busyAt}ms after the request`);
      assert(frames.filter((f) => f.at >= shownAt).every((f) => !f.spin && !f.busy && f.hits === 3), `after the messages showed the box read ${JSON.stringify(frames.filter((f) => f.at >= shownAt && (f.spin || f.busy)).slice(0, 3))}`);
      slow.ms = 0;
      for (const query of [TAG, "MAGIC", `${TAG}zz`]) {
        await page.evaluate(recordSpin, box(DESK));
        await search(page, DESK, query);
        await sleep(400);
        const fast = await spinFrames(page);
        assert(!fast.some((f) => f.spin) && !fast.at(-1).busy, `a fast search of ${query} showed a spinner on ${fast.filter((f) => f.spin).length} frames, busy at the end: ${fast.at(-1).busy}`);
      }
      return `spinner ${spinAt - busyAt}ms after the request, messages at ${shownAt}ms`;
    } finally {
      slow.ms = 0;
      await page.unroute(isSearch, slowSearch);
    }
  });

  await run("the spinner goes at once when the field is cleared, when no message matches and when the search fails, a newer text keeps it until its own messages show", async () => {
    await open(page, fx.recent);
    await search(page, DESK, TAG);
    await page.route(isSearch, slowSearch);
    try {
      slow.ms = 1500;
      await page.fill(field(DESK), "MAGIC filler");
      await page.waitForSelector(`${box(DESK)} .spinner-border`, { timeout: 3000 });
      await page.click(`${DESK} [data-ctx-filter-clear]`);
      const cleared = await spinnerIn(page, DESK);
      assert(!cleared.spinner && !cleared.busy, `the clear left ${JSON.stringify(cleared)}`);
      await page.evaluate(recordSpin, box(DESK));
      await sleep(1900);
      const late = await spinFrames(page);
      const text = (await page.textContent(box(DESK))).trim();
      assert(!late.some((f) => f.spin || f.hits) && !late.at(-1).busy && text === "" && await page.inputValue(field(DESK)) === "", `the late answer showed ${JSON.stringify(late.filter((f) => f.spin || f.hits).slice(0, 2))}, the box reads ${JSON.stringify(text)}`);

      slow.ms = 800;
      await page.fill(field(DESK), `${TAG}zz`);
      await page.waitForSelector(`${box(DESK)} .spinner-border`, { timeout: 3000 });
      await answered(page, DESK, `${TAG}zz`);
      const none = await spinnerIn(page, DESK);
      assert(!none.spinner && !none.busy && /No message matches/.test(await page.textContent(box(DESK))), `no hit left ${JSON.stringify(none)}`);

      slow.fail = true;
      await page.fill(field(DESK), "MAGIC filler 3");
      await page.waitForSelector(`${box(DESK)} .spinner-border`, { timeout: 3000 });
      await page.waitForSelector(`${box(DESK)} [role=alert]`, { timeout: 3000 });
      const failed = await spinnerIn(page, DESK);
      const alert = await page.textContent(`${box(DESK)} [role=alert]`);
      assert(!failed.spinner && !failed.busy && alert.includes("The search broke."), `the failure left ${JSON.stringify(failed)}, ${alert}`);
      slow.fail = false;

      slow.ms = 1200;
      await page.fill(field(DESK), "MAGIC filler 4");
      await page.waitForSelector(`${box(DESK)} .spinner-border`, { timeout: 3000 });
      slow.ms = 0;
      await page.evaluate(recordSpin, box(DESK));
      await page.fill(field(DESK), KIWI);
      await answered(page, DESK, KIWI);
      await sleep(1400);
      const newer = await spinFrames(page);
      const shownAt = newer.find((f) => f.query === KIWI).at;
      assert(newer.filter((f) => f.at < shownAt).every((f) => f.spin && f.busy), `the spinner left before the newer messages: ${JSON.stringify(newer.filter((f) => f.at < shownAt && !(f.spin && f.busy)).slice(0, 2))}`);
      assert(newer.filter((f) => f.at >= shownAt).every((f) => !f.spin && !f.busy && f.query === KIWI && f.hits === 3), `the older answer showed: ${JSON.stringify(newer.filter((f) => f.at >= shownAt && f.query !== KIWI).slice(0, 2))}`);
      return `the newer messages after ${shownAt}ms of spinner`;
    } finally {
      slow.ms = 0;
      slow.fail = false;
      await page.unroute(isSearch, slowSearch);
    }
  });

  let mp = null;
  const openPhoneSheet = async () => {
    await mp.tap('.dc-tabbar button[data-ctx-area="assistants"]');
    await mp.waitForSelector(field(PHONE), { timeout: 8000 });
  };

  await run("on a phone the assistants sheet holds the one field, its filter narrows the rows and lists the messages under them", async () => {
    if (engine !== "chromium") return "skipped, touch runs on chromium";
    mp = await mobilePage();
    await open(mp, fx.recent);
    await openPhoneSheet();
    const look = await mp.evaluate((sheet) => {
      const shown = (node) => !!node && node.getClientRects().length > 0 && getComputedStyle(node).visibility !== "hidden";
      const fields = [...document.querySelectorAll(`${sheet} input:not([type=hidden])`)].filter(shown);
      return { fields: fields.length, filter: fields[0]?.matches("[data-ctx-filter]"), magnifier: !!document.querySelector("[data-assistant-search-button]"), focused: document.activeElement === fields[0] };
    }, PHONE);
    assert(look.fields === 1 && look.filter && !look.magnifier, `the sheet's fields read ${JSON.stringify(look)}`);
    assert(!look.focused, "the filter took the focus on a coarse pointer, which opens the keyboard over the sheet");
    await mp.tap(field(PHONE));
    await mp.keyboard.type(TAG, { delay: 20 });
    const found = await answered(mp, PHONE, TAG);
    assert(found.rows.length === 0 && found.hits.length === 2, `the phone's sheet reads ${JSON.stringify(found)}`);
    const place = await mp.$eval(hit(PHONE), (a) => {
      const r = a.getBoundingClientRect();
      return { left: r.left, right: r.right };
    });
    assert(place.left >= 0 && place.right <= 390, `the messages stand outside the sheet: ${JSON.stringify(place)}`);
    await mp.tap(`${hit(PHONE)} >> nth=1`);
    const at = await waitLanded(mp, new RegExp(`/assistants/${fx.old}\\?from=[^#]+#message-`));
    assert(at.found && at.inView, `the old hit is not in view on the phone: ${JSON.stringify(at)}`);
    await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
  });

  await run("on a phone back and the sheet opened again bring the word and the messages back, a cleared filter stays clear through an assistant event, a name narrows the rows and Enter opens it", async () => {
    if (!mp) return "skipped, touch runs on chromium";
    await mp.goBack();
    await mp.waitForURL(new RegExp(`/assistants/${fx.recent}$`), { timeout: 8000 });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await openPhoneSheet();
    const back = await answered(mp, PHONE, TAG);
    assert(await mp.inputValue(field(PHONE)) === TAG && back.hits.length === 2, `the sheet came back with ${JSON.stringify(back)}`);
    await mp.tap(`${PHONE} [data-ctx-filter-clear]`);
    const cleared = await answered(mp, PHONE, "");
    assert(cleared.rows.length >= 3 && cleared.hits.length === 0, `the clear left ${JSON.stringify(cleared)}`);
    await mp.tap(`${PHONE} .dc-sheet-close`);
    await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
    for (const title of ["Search renamed", "Search recent"]) {
      await rename(page, fx.recent, title);
      await mp.waitForFunction(({ sel, title }) => document.querySelector(sel)?.textContent.includes(title), { sel: `${DESK} [data-assistant-body] [href="/assistants/${fx.recent}"]`, title }, { timeout: 8000 });
    }
    await openPhoneSheet();
    await sleep(600);
    const kept = await view(mp, PHONE);
    assert(await mp.inputValue(field(PHONE)) === "" && kept.rows.length >= 3, `an assistant event put the old text back: ${await mp.inputValue(field(PHONE))}, ${JSON.stringify(kept)}`);
    await mp.tap(field(PHONE));
    await mp.keyboard.type("search old", { delay: 20 });
    const named = await answered(mp, PHONE, "search old");
    assert(named.rows.length === 1 && named.rows[0].href === `/assistants/${fx.old}` && named.hits.length === 0, `the name left ${JSON.stringify(named)}`);
    await mp.keyboard.press("Enter");
    await mp.waitForURL(`${BASE}/assistants/${fx.old}`, { timeout: 15000 });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  });

  await run("on a phone the sheet opened again after a landing shows the same messages at the same scroll position from its first frame, without a new request, the message marked", async () => {
    if (!mp) return "skipped, touch runs on chromium";
    const asked = [];
    const tap = (r) => { if (new URL(r.url()).pathname.endsWith("/assistants/search")) asked.push(r.url()); };
    mp.on("request", tap);
    try {
      await openPhoneSheet();
      await mp.tap(field(PHONE));
      await search(mp, PHONE, "MAGIC");
      await mp.evaluate(() => document.activeElement?.blur());
      const at = await scrollDown(mp, PHONE);
      assert(at.top > 50 && at.nth >= 0, `the sheet's list of MAGIC does not scroll: ${JSON.stringify(at)}`);
      await sleep(300);
      await mp.tap(`${hit(PHONE)} >> nth=${at.nth}`);
      await waitLanded(mp, new RegExp(`\\?from=${at.href.split("#message-")[1]}#message-`));
      await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
      const count = asked.length;
      const frames = await framesOf(mp, `${PHONE} .dc-ctx:not([data-ctx-sheet-placeholder])`, openPhoneSheet);
      const current = await mp.$$eval(`${hit(PHONE)}.active`, (hits) => hits.map((a) => a.getAttribute("href")));
      assert(steady(frames, at) && asked.length === count, `the sheet came back with ${JSON.stringify(frames.slice(0, 2))} of ${frames.length} frames, want ${JSON.stringify(at)}, asked ${asked.length - count} times`);
      assert(current.length === 1 && current[0] === at.href, `the current message reads ${JSON.stringify(current)}, want ${at.href}`);
      await mp.tap(`${PHONE} .dc-sheet-close`);
      await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
      return `${at.hits} messages at ${at.top}px, ${frames.length} frames`;
    } finally {
      mp.off("request", tap);
    }
  });

  await run("on a phone a slow search shows the spinner under the rows in the sheet, the messages replace it", async () => {
    if (!mp) return "skipped, touch runs on chromium";
    await mp.route(isSearch, slowSearch);
    try {
      await openPhoneSheet();
      await mp.tap(field(PHONE));
      await mp.fill(field(PHONE), "");
      await sleep(500);
      slow.ms = 1200;
      await mp.evaluate(recordSpin, box(PHONE));
      await mp.keyboard.type(KIWI, { delay: 20 });
      await mp.waitForSelector(`${box(PHONE)} .spinner-border`, { timeout: 3000 });
      const look = await spinnerIn(mp, PHONE);
      assert(look.spinner && look.busy && look.under && look.inside && look.centered && look.above >= 16 && look.below >= 16 && look.hits === 0, `the phone's spinner stands ${JSON.stringify(look)}`);
      const found = await answered(mp, PHONE, KIWI);
      await sleep(200);
      const frames = await spinFrames(mp);
      const shownAt = frames.find((f) => f.query === KIWI).at;
      assert(found.hits.length === 3 && frames.filter((f) => f.at >= shownAt).every((f) => !f.spin && !f.busy), `after the messages showed the sheet read ${JSON.stringify(found)}`);
      await mp.tap(`${PHONE} .dc-sheet-close`);
      await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
    } finally {
      slow.ms = 0;
      await mp.unroute(isSearch, slowSearch);
    }
  });

  await run("the same queries give the same rows and messages in the same order with the same marks on the phone and on desktop, Enter opens the first row on both", async () => {
    if (!mp) return "skipped, touch runs on chromium";
    const notes = `/assistants/${fx.notes}`;
    const row = { href: notes, marks: [] };
    const queries = [
      { q: "notes release", rows: [row], hits: [["notes", "release"]] },
      { q: KIWI.toUpperCase(), rows: [row], hits: [[KIWI], [KIWI], [KIWI]] },
      { q: `release ${KIWI} next`, rows: [], hits: [["next", "release", KIWI]] },
      { q: "Grüße", rows: [row], hits: [["Grüße"]] },
    ];
    await open(page, fx.recent);
    await open(mp, fx.recent);
    await openPhoneSheet();
    await mp.tap(field(PHONE));
    const seen = [];
    for (const { q, rows, hits } of queries) {
      const desk = await search(page, DESK, q);
      const phone = await search(mp, PHONE, q);
      const same = (v) => JSON.stringify({ rows: v.rows, hits: v.hits.map((h) => ({ href: h.href, marks: h.marks })) });
      assert(same(phone) === same(desk), `${q}: the phone shows ${same(phone)}, desktop ${same(desk)}`);
      const fits = JSON.stringify(desk.rows) === JSON.stringify(rows) && desk.hits.length === hits.length && hits.every((marks, i) => desk.hits[i].href.startsWith(`${notes}?from=`) && desk.hits[i].marks.join() === marks.join());
      assert(fits, `${q}: want ${JSON.stringify({ rows, hits })}, got ${same(desk)}`);
      seen.push(`${q}: ${desk.rows.length} row${desk.rows.length === 1 ? "" : "s"}, ${desk.hits.length} message${desk.hits.length === 1 ? "" : "s"}`);
    }
    await search(page, DESK, "notes release");
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/assistant-search-desktop.png` });
    await page.focus(field(DESK));
    await page.keyboard.press("Enter");
    await page.waitForURL(`${BASE}${notes}`, { timeout: 15000 });
    await search(mp, PHONE, "notes release");
    if (SHOTS) await mp.screenshot({ path: `${SHOTS}/assistant-search-phone.png` });
    await mp.keyboard.press("Enter");
    await mp.waitForURL(`${BASE}${notes}`, { timeout: 15000 });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await openPhoneSheet();
    await mp.tap(`${PHONE} [data-ctx-filter-clear]`);
    await sleep(600);
    const cleared = await view(mp, PHONE);
    assert(cleared.rows.length >= 3 && !cleared.hits.length && await mp.inputValue(field(PHONE)) === "", `the clear left ${JSON.stringify(cleared)}`);
    await mp.close();
    return seen.join(", ");
  });

  await run("words typed into the filter while the page still loads stand once it did, over the remembered ones", () => typedEarly({ ctx: page.context(), bag, path: `/assistants/${fx.recent}`, tag: "dc-ctx-sheet", module: "ctx-sheet", key: "dc-ctx-filter:assistants", field: field(DESK), row: `${DESK} [data-assistant-instance]` }));

  await run("a guest of a link filters the assistant rows on both views and asks for no message", async () => {
    if (engine !== "chromium") return "skipped, the guest runs on chromium";
    await open(page, fx.notes);
    const made = await page.evaluate(async (assistant) => {
      const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
      const res = await fetch("/settings/sharing/new", { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams([["amount", "1"], ["unit", "hours"], ["name", "search"], ["assistant", assistant]]) });
      return { status: res.status, text: await res.text() };
    }, fx.notes);
    fx.link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1] || "";
    assert(fx.link, `making a link answered ${made.status}`);
    const asked = [];
    for (const options of [{}, { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } }]) {
      const guest = await guestPage(browser, bag, { requests: asked }, ORIGIN, options);
      try {
        const gp = guest.page;
        await gp.goto(fx.link, { waitUntil: "domcontentloaded" });
        await gp.waitForSelector("dc-share-chat", { state: "attached", timeout: 15000 });
        await L.waitUpgraded(gp, ["dc-ctx-sheet"]);
        let root = DESK;
        if (options.isMobile) {
          await gp.tap('.dc-tabbar button[data-ctx-area="assistants"]');
          await gp.waitForSelector(field(PHONE), { timeout: 8000 });
          root = PHONE;
        }
        await gp.fill(field(root), `${KIWI} gone`);
        await sleep(500);
        const gone = await view(gp, root);
        await gp.fill(field(root), KIWI);
        await sleep(500);
        const kept = await view(gp, root);
        assert(gone.rows.length === 0 && kept.rows.length === 1 && !kept.hits.length && !(await gp.$("dc-assistant-search")), `the guest's column read ${JSON.stringify({ gone, kept })}`);
      } finally {
        await guest.ctx.close();
      }
    }
    assert(!asked.some((r) => r.includes("/search")), `the guest asked ${JSON.stringify(asked.filter((r) => r.includes("search")))}`);
  });

  if (engine === L.engineList().slice(-1)[0]) {
    await run("the run deletes its assistants, which ends the link", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const token = await csrfOf(page);
      for (const id of [fx.old, fx.recent, fx.notes].filter(Boolean)) {
        const res = await page.request.post(`${BASE}/assistants/${id}`, { form: { csrf_token: token, form: "delete" }, headers: { Accept: "application/json" } });
        assert(res.ok(), `delete ${id}: ${res.status()}`);
      }
      assert(searches.length > 0, "the owner's run never asked for messages");
    });
  }
});
