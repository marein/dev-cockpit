const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// Pins of an assistant's thread: the pin in a message's head (`chat_pin` in
// chat_message.gohtml, @dc/chat-pins) pins it with one click or tap and an
// orange mark stands there, a click on the mark unpins. Every kind can be
// pinned, a user message (with files, from the questions of an answer), an
// answer, a check's report, a trigger's answer and a stopped answer with
// words; a compaction line, an answer without words that failed and one still
// streaming carry no pin. The pins live on the server per assistant
// (POST /assistants/:id with form=pin, pins.json in its directory): a reload,
// a batch of the windowed thread, a compaction and a restart keep them, a
// second tab and a phone follow them live over the conversation's stream
// (the pins frame), two quick clicks end in the state of the last one, a
// batch that was rendered before a pin moved shows the pin the stream
// brought. The assistant's editor tab pins like its page. A guest of a shared
// link sees the marks live and no control, its post is refused. A queued
// message that is taken back drops its pin without an error, deleting the
// assistant deletes its pins. Pinned, the control is the orange button
// itself: hover and focus change it and draw no frame of another color.
//
// Chromium, the desktop of lib (1360x900) and a phone (390x844, touch).
//
// Instance: the assistant shape of the README (tests/e2e/fakes ahead of the
// real CLIs on PATH, a scratch HOME), with its state directory mounted at
// STATE_DIR: the runner writes a long thread into the transcript the way the
// store holds it and reads pins.json. One check restarts the instance
// (RESTART_CHAT), point this runner at a throwaway only. The run makes one
// assistant, one project and one link and deletes them.

const TAG = Date.now().toString(36).slice(-5);
const PFX = `p1${TAG}`.padEnd(10, "0");
const SEEDED = 330;
const PROJECT = `zzpin-${TAG}`;
const PHONE = { ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const PIN = "[data-assistant-pin]";
const sid = (i) => `${PFX}${i.toString(16).padStart(6, "0")}`;
const K = { user: sid(40), file: sid(41), ask: sid(42), answered: sid(43), code: sid(44), done: sid(45), blocked: sid(46), auto: sid(47), compact: sid(48), failed: sid(49), stopped: sid(50), plain: sid(51) };
const PINNABLE = ["user", "file", "ask", "answered", "code", "done", "blocked", "auto", "stopped", "plain"];
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC", "base64");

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
const stored = (id) => {
  try {
    return JSON.parse(fs.readFileSync(path.join(instanceDir(id), "pins.json"), "utf8")).pins.map((p) => p.message);
  } catch {
    return [];
  }
};

// seed writes the long thread under the exchange the fake really answered,
// every kind of message in a block far above the first window.
function seed(id) {
  const file = path.join(instanceDir(id), "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const picture = `pin-${TAG}.png`;
  const upload = path.join(instanceDir(id), "workspace", "user-upload");
  fs.mkdirSync(upload, { recursive: true });
  fs.writeFileSync(path.join(upload, picture), PNG);
  const start = Date.UTC(2026, 10, 1, 8, 0, 0);
  const long = "The checkout works on the phone and on the desktop. ".repeat(5);
  const kinds = {
    [K.user]: { role: "user", content: "Which database do we take?" },
    [K.file]: { role: "user", content: "Look at this.", attachments: [{ name: picture, path: path.join(upload, picture), media: "image", size: PNG.length }] },
    [K.ask]: { role: "assistant", content: "Which way?\n\n```ask\nWhich database?\n- Postgres\n- SQLite\n```\n" },
    [K.answered]: { role: "user", content: "Which database?\nPostgres", answers: { message: K.ask, picks: [{ option: 0 }] } },
    [K.code]: { role: "assistant", content: `Code:\n\n\`\`\`go\nfunc main() {}\n\`\`\`\n\n- one\n- two\n\n![chart](user-upload/${picture})` },
    [K.done]: { role: "cockpit", content: `Report. ${long}`, note: { source: "check", headline: "DONE: build", verdict: "done", terminal: "c0ffee00", name: "build", project: "demo" } },
    [K.blocked]: { role: "cockpit", content: "The coder waits for a decision.", note: { source: "check", headline: "BLOCKED: schema", verdict: "blocked", terminal: "c0ffee01", name: "schema", project: "demo" } },
    [K.auto]: { role: "assistant", content: `The nightly run passed. ${long}`, auto: true, origin: { source: "event", headline: "Nightly run", verdict: "tick", trigger: "t1", task: "Report it.", count: 1 } },
    [K.compact]: { role: "cockpit", content: "", compact: { outcome: "compacted" } },
    [K.failed]: { role: "assistant", content: "", state: "failed", error: "The coder could not answer this message." },
    [K.stopped]: { role: "assistant", content: "Half an answer", state: "cancelled" },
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

// read is a message's pin as the reader sees it: whether its control and its
// mark show, the control's width, the mark's colors and its place in the head.
function read(page, id, host = "body") {
  return page.evaluate(({ id, host }) => {
    const bubble = document.querySelector(`${host} [data-assistant-message][data-message-id="${id}"]`);
    if (!bubble) return null;
    const shown = (el) => !!el && getComputedStyle(el).display !== "none" && getComputedStyle(el).visibility === "visible" && el.getBoundingClientRect().width > 0;
    const control = bubble.querySelector("[data-assistant-pin]");
    const marks = [...bubble.querySelectorAll("[data-pin-on]")];
    const mark = marks.findLast((el) => shown(el)) || marks.at(-1);
    const head = bubble.querySelector(":scope > div");
    const style = mark ? getComputedStyle(control || mark) : null;
    return {
      control: shown(control),
      pressed: control?.getAttribute("aria-pressed") || "",
      mark: shown(mark),
      width: control ? Math.round(control.getBoundingClientRect().width) : 0,
      inHead: !!control && head?.contains(control),
      bg: style?.backgroundColor || "",
      fg: style?.color || "",
      pinned: bubble.hasAttribute("data-pinned"),
    };
  }, { id, host });
}

function contrast(a, b) {
  const lum = (c) => {
    const unit = c.startsWith("color(") ? 1 : 255;
    const [r, g, bl] = c.match(/[\d.]+/g).slice(0, 3).map(Number).map((v) => v / unit).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
  };
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

// waitPinned reads the mark by its style: a tab behind another lays out none
// of a thread's bubbles that wear content-visibility, so their boxes are empty.
async function waitPinned(page, id, pinned, host = "body") {
  await page.waitForFunction(({ id, pinned, host }) => {
    const bubble = document.querySelector(`${host} [data-assistant-message][data-message-id="${id}"]`);
    const mark = bubble && [...bubble.querySelectorAll("[data-pin-on]")].at(-1);
    return !!mark && (getComputedStyle(mark).display !== "none") === pinned && bubble.hasAttribute("data-pinned") === pinned;
  }, { id, pinned, host }, { timeout: 8000 }).catch(async (e) => {
    const seen = await page.evaluate(({ id, host }) => {
      const bubble = document.querySelector(`${host} [data-assistant-message][data-message-id="${id}"]`);
      return bubble ? { pinned: bubble.hasAttribute("data-pinned"), rev: bubble.dataset.pinRev } : "no bubble";
    }, { id, host }).catch((err) => err.message);
    throw new Error(`${page.url()} never showed ${id} ${pinned ? "pinned" : "unpinned"}: ${JSON.stringify(seen)}, ${e.message}`);
  });
}

async function waitStored(id, want) {
  const until = Date.now() + 8000;
  while (Date.now() < until) {
    if (JSON.stringify(stored(id)) === JSON.stringify(want)) return;
    await sleep(100);
  }
  throw new Error(`pins.json holds ${JSON.stringify(stored(id))}, want ${JSON.stringify(want)}`);
}

// tapPin taps a message's pin, through the menu of its head's dots where a
// narrow thread folded its controls.
async function tapPin(page, id) {
  const dots = page.locator(`[data-message-id="${id}"] dc-head-fold`);
  if (!(await dots.isVisible())) {
    await page.locator(`[data-message-id="${id}"] [data-assistant-pin]`).tap();
    return;
  }
  await dots.tap();
  await page.locator(".dc-context-menu .dropdown-item").first().tap();
}

async function answered(page, id, before) {
  await page.waitForFunction(({ n }) => document.querySelectorAll('[data-role="assistant"][data-state="complete"]').length > n, { n: before }, { timeout: 30000 });
}

const fx = {};

L.runFeature("assistant-pins", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  const thread = (from) => `${BASE}/assistants/${fx.id}${from ? `?from=${from}#message-${from}` : ""}`;

  await run("the owner makes an assistant with a long thread of every kind of message", async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the header");
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = JSON.parse(await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    await postAs(page, `/assistants/${fx.id}`, { form: "rename", title: `pins-${TAG}` });
    await openThread(page, thread());
    await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "MAGIC" });
    await answered(page, fx.id, 0);
    seed(fx.id);
    await openThread(page, thread());
    fx.last = await page.evaluate(() => [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].at(-1)?.dataset.messageId);
    const count = await page.locator("[data-assistant-log] > [data-assistant-message]").count();
    assert(fx.last && count <= 22, `the thread opens with ${count} messages and its answer ${fx.last}`);
    return `${SEEDED + 2} messages`;
  });
  if (!fx.id) return;

  try {
    await run("desktop: the pin stands in the head of every kind of message, none on a compaction line or an answer that failed without words", async () => {
      await openThread(page, thread(K.user));
      const seen = {};
      for (const kind of Object.keys(K)) seen[kind] = await read(page, K[kind]);
      for (const kind of PINNABLE) assert(seen[kind]?.control && seen[kind].inHead && seen[kind].pressed === "false" && !seen[kind].mark, `${kind} reads ${JSON.stringify(seen[kind])}`);
      for (const kind of ["compact", "failed"]) assert(seen[kind] && !seen[kind].control && !seen[kind].mark, `${kind} carries a pin: ${JSON.stringify(seen[kind])}`);
      return `${PINNABLE.length} kinds with a pin`;
    });

    await run("desktop: one click pins each kind with the orange mark in the control's own size, a click on the mark unpins, the server keeps them newest first", async () => {
      const width = (await read(page, K.done)).width;
      for (const kind of PINNABLE) {
        await page.locator(`[data-message-id="${K[kind]}"] ${PIN}`).click();
        await waitPinned(page, K[kind], true);
      }
      await waitStored(fx.id, [...PINNABLE].reverse().map((k) => K[k]));
      const done = await read(page, K.done);
      assert(done.mark && done.width === width && done.pressed === "true" && contrast(done.fg, done.bg) >= 2.8, `the mark reads ${JSON.stringify(done)}, the control was ${width} wide`);
      await page.locator(`[data-message-id="${K.plain}"] ${PIN}`).click();
      await waitPinned(page, K.plain, false);
      await waitStored(fx.id, [...PINNABLE].reverse().filter((k) => k !== "plain").map((k) => K[k]));
      assert(!(await read(page, K.plain)).pinned, "the unpinned message still carries data-pinned");
      return `contrast ${contrast(done.fg, done.bg).toFixed(2)}`;
    });

    await run("desktop: the marks read in the dark theme too and stand after a reload", async () => {
      await page.emulateMedia({ colorScheme: "dark" });
      await openThread(page, thread(K.user));
      const dark = await read(page, K.auto);
      const page_ = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
      await page.emulateMedia({ colorScheme: "light" });
      assert(dark.mark && contrast(dark.fg, dark.bg) >= 2.8 && contrast(dark.bg, page_) >= 1.5, `the dark mark reads ${JSON.stringify(dark)} on ${page_}`);
      for (const kind of PINNABLE.filter((k) => k !== "plain")) assert((await read(page, K[kind])).mark, `${kind} lost its mark after a reload`);
    });

    await run("desktop: hover and focus of a pinned mark change the orange button itself, no frame or ring of another color, light and dark", async () => {
      // look reads the control's colors as sRGB through a canvas, whatever
      // notation the engine computes them in.
      const look = () => page.evaluate((id) => {
        const s = getComputedStyle(document.querySelector(`[data-message-id="${id}"] [data-assistant-pin]`));
        const ctx = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
        const rgb = (color) => {
          ctx.clearRect(0, 0, 1, 1);
          ctx.fillStyle = color;
          ctx.fillRect(0, 0, 1, 1);
          return [...ctx.getImageData(0, 0, 1, 1).data];
        };
        return { bg: rgb(s.backgroundColor), border: rgb(s.borderTopColor), shadow: s.boxShadow, outline: s.outlineStyle === "none" ? null : rgb(s.outlineColor) };
      }, K.done);
      const clear = (c) => c[3] === 0;
      // ring is a part of the focus shadow that is neither the button's own
      // resting shadow nor clear.
      const ring = (rest, focus) => (focus.match(/(?:[^,(]|\([^)]*\))+/g) || []).map((part) => part.trim()).some((part) => part !== rest.trim() && part !== "none" && !/^(rgba\(0, 0, 0, 0\)|transparent)/.test(part));
      const orange = (c) => c[3] > 0 && c[0] - c[2] > 60;
      const seen = [];
      for (const scheme of ["light", "dark"]) {
        await page.emulateMedia({ colorScheme: scheme });
        await openThread(page, thread(K.user));
        const button = page.locator(`[data-message-id="${K.done}"] ${PIN}`);
        await button.scrollIntoViewIfNeeded();
        await page.mouse.move(2, 2);
        await sleep(300);
        const rest = await look();
        await button.hover();
        await sleep(300);
        const hover = await look();
        if (process.env.SHOTS_DIR) await button.screenshot({ path: path.join(process.env.SHOTS_DIR, `pin-mark-hover-${scheme}.png`) });
        await page.mouse.move(2, 2);
        await button.focus();
        await page.keyboard.press("Shift+Tab");
        await page.keyboard.press("Tab");
        await sleep(300);
        const focus = await look();
        seen.push({ scheme, rest, hover, focus });
        assert(orange(rest.bg) && (clear(rest.border) || orange(rest.border)), `${scheme} at rest: ${JSON.stringify(rest)}`);
        assert(orange(hover.bg) && hover.bg.join() !== rest.bg.join() && (clear(hover.border) || orange(hover.border)), `${scheme} hovered: ${JSON.stringify({ rest, hover })}`);
        assert(orange(focus.bg) && focus.bg.join() !== rest.bg.join() && (clear(focus.border) || orange(focus.border)) && !ring(rest.shadow, focus.shadow) && (!focus.outline || clear(focus.outline)), `${scheme} focused: ${JSON.stringify({ rest, focus })}`);
      }
      await page.emulateMedia({ colorScheme: "light" });
      return seen.map((s) => `${s.scheme} rgb(${s.rest.bg.slice(0, 3)}) hovered rgb(${s.hover.bg.slice(0, 3)}) focused rgb(${s.focus.bg.slice(0, 3)})`).join(", ");
    });

    await run("desktop: a pinned message far up keeps its mark when a batch brings it back, after a compaction and after a restart", async () => {
      await openThread(page, thread());
      await page.evaluate(() => { location.hash = ""; });
      for (let i = 0; i < 80 && !(await read(page, K.done)); i += 1) {
        await page.evaluate(() => { document.querySelector("[data-assistant-scroll]").scrollTop = 0; });
        await sleep(250);
      }
      assert((await read(page, K.done))?.mark, "the report brought back by a batch has no mark");
      await postAs(page, `/assistants/${fx.id}`, { form: "compact" });
      let compacted = false;
      for (let i = 0; i < 30 && !compacted; i += 1) {
        await sleep(1000);
        await openThread(page, thread());
        compacted = await page.evaluate((pfx) => [...document.querySelectorAll("[data-assistant-compaction]")].some((n) => !n.dataset.messageId.startsWith(pfx) && n.dataset.assistantCompaction === "compacted"), PFX);
      }
      assert(compacted, "the compaction never ended");
      await openThread(page, thread(K.user));
      assert((await read(page, K.done)).mark && (await read(page, K.user)).mark, "a compaction took a mark");
      await openThread(page, thread());
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "RESTART_CHAT" });
      await sleep(4000);
      for (let i = 0; i < 60; i += 1) {
        const ok = await page.evaluate(async () => (await fetch("/health").catch(() => null))?.ok).catch(() => false);
        if (ok) break;
        await sleep(500);
      }
      await openThread(page, thread());
      await page.waitForFunction(() => !document.querySelector("dc-assistant[running]"), null, { timeout: 30000 });
      await openThread(page, thread(K.user));
      for (const kind of PINNABLE.filter((k) => k !== "plain")) assert((await read(page, K[kind])).mark, `${kind} lost its mark after the restart`);
      return "batch, compaction and restart";
    });

    await run("a second tab and a phone follow a pin without a reload, both ways", async () => {
      const second = await page.context().newPage();
      L.wirePage(second, bag);
      const phoneCtx = await browser.newContext(PHONE);
      try {
        const phone = await phoneCtx.newPage();
        L.wirePage(phone, bag);
        await L.login(phone);
        await openThread(second, thread(K.user));
        await openThread(phone, thread(K.user));
        for (const p of [second, phone]) await p.evaluate(() => { window.__stayed = true; });
        await openThread(page, thread(K.user));
        const posted = page.waitForResponse((r) => r.request().method() === "POST" && (r.request().postData() || "").includes("form=pin"), { timeout: 8000 });
        await page.locator(`[data-message-id="${K.plain}"] ${PIN}`).click();
        const answer = await posted;
        assert(answer.ok(), `the pin answered ${answer.status()}: ${await answer.text()}`);
        await waitPinned(second, K.plain, true);
        await waitPinned(phone, K.plain, true);
        await tapPin(phone, K.plain);
        await waitPinned(page, K.plain, false);
        await waitPinned(second, K.plain, false);
        const stayed = await Promise.all([second, phone].map((p) => p.evaluate(() => window.__stayed === true)));
        assert(stayed.every(Boolean), `a page loaded again: ${stayed}`);
      } finally {
        await second.close().catch(() => {});
        await phoneCtx.close().catch(() => {});
      }
    });

    await run("two quick clicks end in the state of the last one, also while the first is on its way, on every page and on the server", async () => {
      const id = K.plain;
      const before = stored(fx.id);
      await openThread(page, thread(K.user));
      await page.locator(`[data-message-id="${id}"] ${PIN}`).dblclick();
      await sleep(1200);
      assert(!(await read(page, id)).pinned && JSON.stringify(stored(fx.id)) === JSON.stringify(before), "a double click left it pinned");
      const posts = [];
      await page.route(`**/assistants/${fx.id}`, async (route) => {
        const body = route.request().postData() || "";
        if (route.request().method() !== "POST" || !body.includes("form=pin")) return route.continue();
        posts.push(new URLSearchParams(body).get("pinned"));
        await sleep(700);
        return route.continue();
      });
      const button = page.locator(`[data-message-id="${id}"] ${PIN}`);
      await button.click();
      await button.click();
      await sleep(2500);
      const two = { posts: [...posts], pinned: (await read(page, id)).pinned, stored: stored(fx.id).includes(id) };
      posts.length = 0;
      await button.click();
      await button.click();
      await button.click();
      await sleep(2500);
      const three = { posts: [...posts], pinned: (await read(page, id)).pinned, stored: stored(fx.id).includes(id) };
      await page.unroute(`**/assistants/${fx.id}`);
      assert(JSON.stringify(two) === JSON.stringify({ posts: ["true", "false"], pinned: false, stored: false }), `two clicks: ${JSON.stringify(two)}`);
      assert(three.pinned && three.stored && three.posts.at(-1) === "true", `three clicks: ${JSON.stringify(three)}`);
      await openThread(page, thread(K.user));
      assert((await read(page, id)).pinned, "the reload disagrees with the last click");
      await page.locator(`[data-message-id="${id}"] ${PIN}`).click();
      await waitStored(fx.id, before);
      return `posts ${two.posts.join(",")} then ${three.posts.join(",")}`;
    });

    await run("a batch rendered before a pin moved shows the pin the stream brought", async () => {
      const behindCtx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 }, storageState: await page.context().storageState() });
      const behind = await behindCtx.newPage();
      L.wirePage(behind, bag);
      try {
        await openThread(behind, thread());
        const first = await behind.evaluate(() => document.querySelector("[data-assistant-log] > [data-assistant-message]")?.dataset.messageId);
        const target = await page.evaluate(async ({ id, first }) => {
          const html = await (await fetch(`/assistants/${id}/messages?before=${first}`)).text();
          const ids = [...new DOMParser().parseFromString(html, "text/html").querySelectorAll("[data-assistant-message][data-pin-rev]")].map((n) => n.dataset.messageId);
          return ids.at(-2);
        }, { id: fx.id, first });
        let release;
        const held = new Promise((resolve) => { release = resolve; });
        let rendered;
        const fetched = new Promise((resolve) => { rendered = resolve; });
        let holding = true;
        await behind.route((url) => url.pathname.endsWith("/messages") && url.searchParams.has("before"), async (route) => {
          if (!holding) return route.continue().catch(() => {});
          holding = false;
          try {
            const response = await route.fetch();
            rendered(await response.text());
            await held;
            await route.fulfill({ response });
          } catch {
            rendered("");
          }
        });
        await behind.evaluate((id) => {
          window.__landed = null;
          const log = document.querySelector("[data-assistant-log]");
          new MutationObserver(() => {
            const bubble = log.querySelector(`[data-message-id="${id}"]`);
            if (!bubble || window.__landed) return;
            const mark = [...bubble.querySelectorAll("[data-pin-on]")].at(-1);
            window.__landed = { pinned: bubble.hasAttribute("data-pinned"), shown: getComputedStyle(mark).display !== "none" };
          }).observe(log, { childList: true });
        }, target);
        await behind.evaluate(() => { document.querySelector("[data-assistant-scroll]").scrollTop = 0; });
        const body = await fetched;
        assert(new RegExp(`data-message-id="${target}"[^>]*data-pin-rev`).test(body) && !new RegExp(`data-message-id="${target}"[^>]*data-pinned`).test(body), "the held batch does not hold the message unpinned");
        await openThread(page, thread(target));
        await page.locator(`[data-message-id="${target}"] ${PIN}`).click();
        await waitPinned(page, target, true);
        await sleep(1500);
        release();
        await behind.waitForFunction(() => window.__landed, null, { timeout: 10000 });
        const landed = await behind.evaluate(() => window.__landed);
        assert(landed.pinned && landed.shown, `the batch landed with ${JSON.stringify(landed)}`);
        await page.locator(`[data-message-id="${target}"] ${PIN}`).click();
        await waitPinned(page, target, false);
        return target;
      } finally {
        await behindCtx.close().catch(() => {});
      }
    });

    await run("phone: the menu of the head's dots pins and unpins, the dot on them marks it, landscape keeps the pin in the head: a tap on it and around it, the mark in the control's size, the author whole and the speaker its target", async () => {
      const ctx = await browser.newContext(PHONE);
      try {
        const phone = await ctx.newPage();
        L.wirePage(phone, bag);
        await L.login(phone);
        await openThread(phone, thread());
        const id = fx.last;
        await tapPin(phone, id);
        await waitPinned(phone, id, true);
        await tapPin(phone, id);
        await waitPinned(phone, id, false);
        await tapPin(phone, id);
        await waitPinned(phone, id, true);
        const folded = await read(phone, id);
        assert(folded.mark && !folded.control, `the folded head reads ${JSON.stringify(folded)}`);
        for (let i = 0; i < 40 && stored(fx.id)[0] !== id; i += 1) await sleep(100);
        assert(stored(fx.id)[0] === id, `the phone's pin is not the newest: ${JSON.stringify(stored(fx.id))}`);
        await tapPin(phone, id);
        await waitPinned(phone, id, false);
        await phone.setViewportSize({ width: 844, height: 390 });
        await sleep(500);
        // The box is read before every tap: the first pin brings the pin bar
        // and moves the thread under it, and turned to landscape the message
        // may stand above the screen.
        const tapAt = async (dy) => {
          const pin = phone.locator(`[data-message-id="${id}"] ${PIN}`);
          await pin.scrollIntoViewIfNeeded();
          const at = await pin.boundingBox();
          await phone.touchscreen.tap(at.x + at.width / 2, dy < 0 ? at.y + dy : at.y + at.height / 2);
          return at;
        };
        await tapAt(-5);
        await waitPinned(phone, id, true);
        await tapAt(0);
        await waitPinned(phone, id, false);
        const box = await tapAt(0);
        await waitPinned(phone, id, true);
        await sleep(300);
        const seen = await read(phone, id);
        const head = await phone.evaluate((id) => {
          const bubble = document.querySelector(`[data-message-id="${id}"]`);
          const author = bubble.querySelector(":scope > div span.text-truncate");
          const speak = bubble.querySelector("[data-assistant-speak]");
          let target = true;
          if (speak) {
            const r = speak.getBoundingClientRect();
            target = !!document.elementFromPoint(r.left - 4, r.top + r.height / 2)?.closest("[data-assistant-speak]");
          }
          return { cut: author.scrollWidth > author.clientWidth, target };
        }, id);
        assert(seen.mark && seen.control && Math.abs(seen.width - box.width) < 1 && head.target && !head.cut, `landscape reads ${JSON.stringify({ ...seen, ...head })}`);
        await phone.locator(`[data-message-id="${id}"] ${PIN}`).tap();
        await waitPinned(phone, id, false);
      } finally {
        await ctx.close().catch(() => {});
      }
    });

    await run("a streaming answer has no pin, a waiting message taken back drops its pin without an error", async () => {
      await openThread(page, thread());
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "SLOW please" });
      await page.waitForSelector('[data-assistant-log] [data-state="streaming"]', { timeout: 15000 });
      assert(await page.locator(`[data-state="streaming"] ${PIN}`).count() === 0, "a streaming answer carries a pin");
      const queued = JSON.parse(await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "Waiting one" }));
      const waiting = queued.userMessageId;
      assert(queued.queued && waiting, `the second message did not wait: ${JSON.stringify(queued)}`);
      await page.waitForSelector(`[data-message-id="${waiting}"] ${PIN}`, { timeout: 10000 });
      await page.locator(`[data-message-id="${waiting}"] ${PIN}`).click();
      await waitPinned(page, waiting, true);
      assert(stored(fx.id).includes(waiting), "the waiting message's pin is not stored");
      await page.evaluate(() => {
        window.__toasts = 0;
        new MutationObserver((records) => records.forEach((r) => r.addedNodes.forEach((n) => { if (n.nodeType === 1 && (n.matches(".dc-toast") || n.querySelector?.(".dc-toast"))) window.__toasts += 1; }))).observe(document.body, { childList: true, subtree: true });
      });
      await page.locator(`[data-assistant-discard="${waiting}"]`).click();
      await page.waitForSelector(`[data-message-id="${waiting}"]`, { state: "detached", timeout: 10000 });
      await page.locator("[data-assistant-cancel]").click();
      await page.waitForFunction(() => !document.querySelector("dc-assistant[running]"), null, { timeout: 20000 });
      const toasts = await page.evaluate(() => window.__toasts);
      await openThread(page, thread());
      const stopped = await page.evaluate(() => [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].at(-1)?.dataset.messageId);
      await page.locator(`[data-message-id="${stopped}"] ${PIN}`).click();
      await waitPinned(page, stopped, true);
      assert(toasts === 0 && !stored(fx.id).includes(waiting), `the taken back message left ${toasts} toasts and ${JSON.stringify(stored(fx.id))}`);
      await page.locator(`[data-message-id="${stopped}"] ${PIN}`).click();
      await waitPinned(page, stopped, false);
    });

    await run("editor tab: the assistant's tab pins like its page and the page follows", async () => {
      await L.createProject(page, PROJECT);
      fx.project = true;
      await page.goto(`${BASE}/projects/${PROJECT}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-group]", { state: "attached", timeout: 20000 });
      await sleep(600);
      await page.keyboard.press("Control+i");
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), fx.id, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${fx.id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      await sleep(800);
      const other = await page.context().newPage();
      L.wirePage(other, bag);
      try {
        await openThread(other, thread());
        await page.locator(`${host} [data-message-id="${fx.last}"] ${PIN}`).click();
        await waitPinned(page, fx.last, true, host);
        await waitPinned(other, fx.last, true);
        await other.locator(`[data-message-id="${fx.last}"] ${PIN}`).click();
        await waitPinned(page, fx.last, false, host);
      } finally {
        await other.close().catch(() => {});
      }
    });

    await run("guest: a guest of a shared link sees the marks live and no control, its post is refused", async () => {
      await openThread(page, thread());
      const made = await postAs(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `pins-${TAG}`, assistant: fx.id });
      const link = new URL((made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]);
      fx.share = link.pathname;
      const ctx = await browser.newContext(PHONE);
      try {
        const guest = await ctx.newPage();
        L.wirePage(guest, bag);
        await openThread(guest, `${BASE}${link.pathname}/assistants/${fx.id}`);
        assert(await guest.locator(PIN).count() === 0, "the guest has a pin control");
        await page.locator(`[data-message-id="${fx.last}"] ${PIN}`).click();
        await waitPinned(guest, fx.last, true);
        const mark = await read(guest, fx.last);
        assert(mark.mark && !mark.control, `the guest's mark reads ${JSON.stringify(mark)}`);
        const status = await guest.evaluate(async ({ base, id, message }) => (await fetch(`${base}/assistants/${id}`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: `form=pin&message=${message}&pinned=false` })).status, { base: link.pathname, id: fx.id, message: fx.last });
        assert([403, 404, 405].includes(status) && stored(fx.id).includes(fx.last), `the guest's unpin answered ${status}`);
        await page.locator(`[data-message-id="${fx.last}"] ${PIN}`).click();
        await waitPinned(guest, fx.last, false);
        return `guest post ${status}`;
      } finally {
        await ctx.close().catch(() => {});
      }
    });
  } finally {
    await run("deleting the assistant takes its pins, the run deletes its link and project", async () => {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      const row = await page.evaluate((a) => document.querySelector(`[data-share-assistant="${a}"]`)?.closest("[data-share-row]")?.dataset.shareRow || "", fx.id);
      if (row) await postAs(page, `/settings/sharing/${row}`, { form: "revoke" });
      if (fx.project) await L.deleteProject(page, PROJECT);
      assert(fs.existsSync(path.join(instanceDir(fx.id), "pins.json")), "no pins.json before the delete");
      await postAs(page, `/assistants/${fx.id}`, { form: "delete" });
      assert(!fs.existsSync(path.join(instanceDir(fx.id), "pins.json")) && !fs.existsSync(instanceDir(fx.id)), "the pins outlived the assistant");
    });
  }
});
