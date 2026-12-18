const L = require("./lib");
const { assert, BASE, sleep } = L;

// The search across every assistant's thread (`GET /assistants/search`,
// `Hits` in internal/assistant, assistant_search.gohtml,
// `dc-assistant-search`).
//
// The magnifier beside the brain in the list column's head opens the sheet
// titled Search. Its field takes the keys on a fine pointer. A word lists one
// row per message that carries it, newest first. Each row names the
// assistant and who spoke, and marks the match as it was written. The arrows
// walk from the field through the rows and back. Escape closes the sheet.
//
// Enter in the field opens the first hit on its message. A click on a hit
// older than the window opens the thread from that message on (`?from=`).
// The message landed on flashes; the flash is recorded from before the
// click, so a slow run cannot miss it. The sheet is gone both times. A
// pinned hit lands on its message under the pin bar. A hit in the open
// thread lands on it, and back returns to the page before.
//
// Typing fast ends on the last word. Odd characters answer without markup
// or error. A word nobody wrote answers no row. The clear button empties
// the field. On a 390px phone the magnifier in the assistants sheet opens
// the search over it, and a tap on a hit lands on its message. A renamed
// assistant is found by its name: a row marked Name without a time, which
// opens the thread plainly with nothing flashing.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH for the fake
// claude, a scratch HOME). The run makes two assistants and deletes them. It
// names them first, so no name taken from a message carries the words it
// searches.

const TAG = `needle${Date.now().toString(36).slice(-5)}`;
const SHEET = "#assistant-search";
const FIELD = `${SHEET} [data-assistant-search-input]`;
const HIT = `${SHEET} [data-assistant-hit]`;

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

async function open(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

function sheetShown(page) {
  return page.evaluate((sel) => {
    const node = document.querySelector(sel);
    if (!node) return false;
    const box = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    return style.visibility !== "hidden" && style.display !== "none" && box.width > 0 && box.right > 0 && box.left < window.innerWidth;
  }, SHEET);
}

async function sheetGone(page) {
  for (let i = 0; i < 40; i += 1) {
    if (!(await sheetShown(page))) return;
    await sleep(100);
  }
  throw new Error("the search sheet still stands");
}

function rows(page) {
  return page.$$eval(HIT, (links) => links.map((a) => ({
    href: a.getAttribute("href"),
    text: a.textContent.replace(/\s+/g, " ").trim(),
    mark: a.querySelector("mark")?.textContent || "",
    time: !!a.querySelector("dc-time"),
  })));
}

async function search(page, word, count) {
  await page.fill(FIELD, word);
  await page.waitForFunction(({ sel, count }) => document.querySelectorAll(sel).length === count, { sel: HIT, count }, { timeout: 8000 });
  return rows(page);
}

// From the document's start on, so a landing that loads the page anew is
// recorded too.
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
    const view = scroller.getBoundingClientRect();
    return { found: true, inView: box.bottom > view.top && box.top < view.bottom, flashed: (window.dcFlashed || []).includes(node.id), messages: document.querySelectorAll("[data-assistant-message]").length };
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

L.runFeature("assistant-search", async ({ engine, page, run, mobilePage }) => {
  const fx = { old: "", recent: "" };

  await run("setup: one assistant with the word older than the window, one with it in its last message", async () => {
    fx.old = await newAssistant(page);
    await rename(page, fx.old, "Search old");
    await open(page, fx.old);
    await send(page, `MAGIC the ${TAG.toUpperCase()} stands at the start`);
    for (let i = 0; i < 10; i += 1) await send(page, `MAGIC filler ${i}`);
    fx.recent = await newAssistant(page);
    await rename(page, fx.recent, "Search recent");
    await open(page, fx.recent);
    await send(page, `MAGIC a ${TAG} again`);
    await watchFlashes(page);
    return `${fx.old.slice(0, 8)} with 22 messages, ${fx.recent.slice(0, 8)}`;
  });

  await run("the magnifier beside the brain opens the search sheet with the field taking the keys", async () => {
    await open(page, fx.recent);
    const order = await page.$$eval(".dc-app > .dc-ctx .dc-ctx-tools > *", (nodes) => nodes.map((n) => n.getAttribute("aria-label") || n.textContent.trim()));
    assert(order[0] === "Search" && order[1] === "Memory", `the head's tools read ${JSON.stringify(order)}`);
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    assert(await sheetShown(page), "the sheet does not show");
    assert((await page.textContent(`${SHEET} .dc-ctx-title`)).trim() === "Search", "the sheet is not titled Search");
    await page.waitForFunction((sel) => document.activeElement === document.querySelector(sel), FIELD, { timeout: 4000 });
  });

  await run("a word lists every message that carries it, newest first, the match marked as written", async () => {
    const hits = await search(page, TAG, 2);
    const fromItself = (href, id) => {
      const message = href.split("#message-")[1];
      return href === `/assistants/${id}?from=${message}#message-${message}`;
    };
    assert(fromItself(hits[0].href, fx.recent), `the recent hit links ${hits[0].href}`);
    assert(fromItself(hits[1].href, fx.old), `the old hit links ${hits[1].href}`);
    assert(hits[0].mark === TAG && hits[1].mark === TAG.toUpperCase(), `marks read ${hits[0].mark} and ${hits[1].mark}`);
    assert(hits.every((h) => h.text.includes("You") && h.time), `a row names who spoke and when: ${JSON.stringify(hits)}`);
    return hits.map((h) => h.text).join(" | ");
  });

  await run("the arrows walk from the field through the rows and back, Escape closes the sheet", async () => {
    const focused = () => page.evaluate(() => {
      const el = document.activeElement;
      if (el?.matches("[data-assistant-search-input]")) return "field";
      return el?.matches("[data-assistant-hit]") ? [...document.querySelectorAll("#assistant-search [data-assistant-hit]")].indexOf(el) : "other";
    });
    await page.focus(FIELD);
    await page.keyboard.press("ArrowDown");
    assert(await focused() === 0, "ArrowDown does not reach the first row");
    await page.keyboard.press("ArrowDown");
    assert(await focused() === 1, "ArrowDown does not reach the second row");
    await page.keyboard.press("ArrowDown");
    assert(await focused() === 1, "ArrowDown leaves the last row");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowUp");
    assert(await focused() === "field", "ArrowUp does not lead back to the field");
    await page.keyboard.press("Escape");
    await sheetGone(page);
  });

  await run("Enter in the field opens the newest hit on its message and the sheet goes", async () => {
    await open(page, fx.old);
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await search(page, TAG, 2);
    await forgetFlashes(page);
    await page.focus(FIELD);
    await page.keyboard.press("Enter");
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.recent}\\?from=[^#]+#message-`));
    assert(at.found && at.inView && at.flashed, `the hit is not in view and flashing: ${JSON.stringify(at)}`);
    await sheetGone(page);
  });

  await run("a hit older than the window opens the thread from that message on", async () => {
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await search(page, TAG, 2);
    await forgetFlashes(page);
    await page.click(`${HIT} >> nth=1`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.old}\\?from=[^#]+#message-`));
    assert(at.found && at.inView && at.flashed, `the old hit is not in view and flashing: ${JSON.stringify(at)}`);
    assert(at.messages === 22, `the thread from the hit on shows ${at.messages} messages, want 22`);
    await sheetGone(page);
    return `${at.messages} messages`;
  });

  await run("a pinned hit older than the window lands on its message under the pin bar", async () => {
    const message = page.url().split("#message-")[1];
    const res = await page.request.post(`${BASE}/assistants/${fx.old}`, { form: { csrf_token: await csrfOf(page), form: "pin", message, pinned: "true" }, headers: { Accept: "application/json" } });
    assert(res.ok(), `pin: ${res.status()}`);
    await open(page, fx.recent);
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await search(page, TAG, 2);
    await page.click(`${HIT} >> nth=1`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.old}\\?from=${message}#message-${message}`));
    assert(at.found && at.inView, `the pinned hit is not in view: ${JSON.stringify(at)}`);
    await sheetGone(page);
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

  await run("a hit in the open thread lands on it, back returns to where the reader was", async () => {
    await open(page, fx.recent);
    const before = page.url();
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await search(page, TAG, 2);
    await page.click(`${HIT} >> nth=0`);
    const at = await waitLanded(page, new RegExp(`/assistants/${fx.recent}\\?from=[^#]+#message-`));
    assert(at.found && at.inView, `the hit in the open thread is not in view: ${JSON.stringify(at)}`);
    await sheetGone(page);
    await page.goBack();
    await page.waitForURL(before, { timeout: 8000 });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await sheetGone(page);
  });

  await run("typing fast ends on the last word, odd characters answer rows without markup", async () => {
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await page.fill(FIELD, "");
    await page.type(FIELD, `${TAG}zz`, { delay: 15 });
    for (let i = 0; i < TAG.length + 2; i += 1) await page.keyboard.press("Backspace", { delay: 5 });
    await page.type(FIELD, "MAGIC filler 7", { delay: 5 });
    await page.waitForFunction((sel) => {
      const rows = [...document.querySelectorAll(sel)];
      return rows.length === 1 && rows[0].querySelector("mark")?.textContent === "MAGIC filler 7";
    }, HIT, { timeout: 8000 });
    await sleep(600);
    const last = await rows(page);
    assert(last.length === 1 && last[0].mark === "MAGIC filler 7", `the list ended on an older word: ${JSON.stringify(last)}`);
    for (const word of ["<script>alert(1)</script>", "%", "#", `"'`, "x", "   "]) {
      await page.fill(FIELD, word);
      await page.waitForFunction((query) => document.querySelector("#assistant-search [data-assistant-search-hits]").dataset.query === query, word.trim(), { timeout: 8000 });
      const state = await page.evaluate(() => {
        const box = document.querySelector("#assistant-search [data-assistant-search-hits]");
        return { scripts: box.querySelectorAll("script").length, alert: !!box.querySelector("[role=alert]") };
      });
      assert(!state.scripts && !state.alert, `${word} broke the list: ${JSON.stringify(state)}`);
    }
    await page.fill(FIELD, TAG);
    await page.keyboard.press("Escape");
    await sheetGone(page);
  });

  await run("a word nobody wrote answers no row, the clear button empties the field", async () => {
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await page.fill(FIELD, `${TAG}zz`);
    await page.waitForFunction(() => /No message carries this/.test(document.querySelector("#assistant-search [data-assistant-search-hits]").textContent), null, { timeout: 8000 });
    assert((await page.$$(HIT)).length === 0, "rows stand for a word nobody wrote");
    await page.click(`${SHEET} [data-assistant-search-clear]`);
    assert(await page.inputValue(FIELD) === "", "the clear button left the field filled");
    await page.waitForFunction(() => /Every message of every assistant/.test(document.querySelector("#assistant-search [data-assistant-search-hits]").textContent), null, { timeout: 8000 });
    const clear = await page.$eval(`${SHEET} [data-assistant-search-clear]`, (b) => getComputedStyle(b).display);
    assert(clear === "none", `the clear button still shows (${clear})`);
    await page.keyboard.press("Escape");
    await sheetGone(page);
  });

  await run("on a phone the magnifier in the assistants sheet opens the search, a tap lands on the hit", async () => {
    if (engine !== "chromium") return "skipped, touch runs on chromium";
    const mp = await mobilePage();
    await open(mp, fx.recent);
    await mp.tap('.dc-tabbar button[data-ctx-area="assistants"]');
    await mp.waitForSelector("dc-ctx-sheet:not([hidden]) [data-assistant-search-button]", { timeout: 8000 });
    await mp.tap("dc-ctx-sheet [data-assistant-search-button]");
    await mp.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
    const focused = await mp.evaluate((sel) => document.activeElement === document.querySelector(sel), FIELD);
    assert(!focused, "the field took the focus on a coarse pointer, which opens the keyboard over the sheet");
    const width = await mp.$eval(SHEET, (n) => n.getBoundingClientRect().width);
    assert(width <= 390, `the sheet is ${width}px wide on a 390px phone`);
    await mp.fill(FIELD, TAG);
    await mp.waitForFunction((sel) => document.querySelectorAll(sel).length === 2, HIT, { timeout: 8000 });
    await mp.tap(`${HIT} >> nth=1`);
    const at = await waitLanded(mp, new RegExp(`/assistants/${fx.old}\\?from=[^#]+#message-`));
    assert(at.found && at.inView, `the old hit is not in view on the phone: ${JSON.stringify(at)}`);
    await sheetGone(mp);
  });

  await run("a renamed assistant is found by its name, a click opens the conversation", async () => {
    const name = `named${Date.now().toString(36)}${engine}`;
    await open(page, fx.recent);
    await rename(page, fx.old, name);
    await page.click(".dc-app > .dc-ctx [data-assistant-search-button]");
    await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
    const hits = await search(page, name.toUpperCase(), 1);
    assert(hits[0].href === `/assistants/${fx.old}` && hits[0].mark === name && hits[0].text.includes("Name"), `the name's hit reads ${JSON.stringify(hits[0])}`);
    assert(!hits[0].time, `the name's hit shows a time: ${hits[0].text}`);
    await forgetFlashes(page);
    await page.click(HIT);
    await page.waitForURL(`${BASE}/assistants/${fx.old}`, { timeout: 15000 });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await sheetGone(page);
    await sleep(300);
    const flashed = await page.evaluate(() => window.dcFlashed.length);
    assert(flashed === 0, `the name's hit flashes ${flashed} messages`);
    return hits[0].text;
  });

  if (engine === L.engineList().slice(-1)[0]) {
    await run("the run deletes its assistants", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const token = await csrfOf(page);
      for (const id of [fx.old, fx.recent].filter(Boolean)) {
        const res = await page.request.post(`${BASE}/assistants/${id}`, { form: { csrf_token: token, form: "delete" }, headers: { Accept: "application/json" } });
        assert(res.ok(), `delete ${id}: ${res.status()}`);
      }
    });
  }
});
