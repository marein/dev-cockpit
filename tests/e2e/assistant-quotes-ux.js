const http = require("http");
const https = require("https");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;
const { surfaceChecks } = require("./assistant-quotes-ux-surfaces");
const { placeChecks } = require("./assistant-quote-place");
const { sendChecks } = require("./assistant-quote-send");

// Quotes of an assistant's thread (internal/assistant/quotes.go,
// internal/web/assistantquotes.go, chat_quote.gohtml, chat-quote.css,
// @dc/chat-quote, @dc/chat-quote-tray, @dc/chat-quote-spot): desktop selection
// toolbar with Quote, Q, Copy and Esc, whole message quoting of user,
// assistant and cockpit notes, composer tray stacking, cap, duplicate pulse,
// per quote inline replies, shared multi quote replies, paired cards swapping
// without shift, send rollback, live draft sync across tabs, paginated jump
// with passage highlight, overflow toggles with ChatFollow pinned, voice,
// slash skill, manual quotes, Markdown blockquotes, light and dark contrast,
// plus 390px phone, editor tab and read only guest link checks in
// assistant-quotes-ux-surfaces.js, where a mouse finds Quote in
// assistant-quote-place.js and the button that turns into Quote for a finger in
// assistant-quote-send.js.
//
// Chromium only. Instance: tests/e2e/fakes ahead of real CLIs on PATH and a
// scratch HOME. Deletes its assistants, project and share link.

const TAG = Date.now().toString(36).slice(-5);
const PROJECT = `zzqux-${TAG}`;
const BOX = "dc-assistant [data-assistant-input]";
const POP = "dc-assistant [data-assistant-quote-pop]";
const QUOTE = "dc-assistant [data-assistant-quote]";
const COPY = "dc-assistant [data-assistant-quote-copy]";
const TRAY = "dc-assistant [data-assistant-quotes]";
const ANSWERS = '[data-assistant-log] [data-role="assistant"]';
const DIALOG = ".swal2-container";

const SEED_LINES = [
  "Opening paragraph with a [guide link](https://example.com/guide) and distinct early target phrase.",
  "",
  "- alpha item",
  "- beta **bold**",
  "",
  "1. step one",
  "2. step two",
  "",
  "```",
  "git status --short",
  "  indented code line",
  "```",
  "",
  "> markdown insight line one",
  "> markdown insight line two",
  "",
  "Closing short marker.",
];

const LONG_QUOTE = [
  "Long quote line one with enough detail to wrap clearly.",
  "Long quote line two continuing the quoted passage.",
  "Long quote line three adding further context.",
  "Long quote line four reaching the four line clamp.",
  "Long quote line five pushing strictly past four lines.",
  "Long quote line six ensuring real layout overflow.",
].join("\n");

const MEDIUM_QUOTE = "Medium length single paragraph passage crafted so that on a narrow 390 pixel viewport it wraps across more than four lines and requires an expand toggle, while on a wide desktop viewport it settles comfortably within three lines without overflowing.";

function fetchRaw(url, { method = "GET", body = "", headers = {} } = {}) {
  return new Promise((resolve, reject) => {
    const mod = url.startsWith("https:") ? https : http;
    const opts = {
      method,
      headers: { ...headers, ...(body ? { "Content-Length": Buffer.byteLength(body) } : {}) },
      ...(url.startsWith("https:") ? { rejectUnauthorized: false } : {}),
    };
    const req = mod.request(url, opts, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, body: raw, headers: res.headers }));
    });
    req.on("error", reject);
    req.end(body);
  });
}

async function postAs(page, path, body) {
  return page.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(path, {
      method: "POST",
      headers: { "X-CSRF-Token": token, Accept: "application/json" },
      body: new URLSearchParams(body),
    });
    return { ok: res.ok, status: res.status, text: await res.text() };
  }, { path, body });
}

async function postJSON(page, path, body) {
  const res = await postAs(page, path, body);
  assert(res.ok, `POST ${path} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return JSON.parse(res.text || "{}");
}

async function openAssistant(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await sleep(300);
}

async function waitIdle(page, id) {
  assert(id, "waitIdle requires an assistant id");
  const until = Date.now() + 30000;
  while (Date.now() < until) {
    const html = await page.evaluate(async (p) => (await fetch(p)).text(), `/assistants/${id}`);
    if (!/<dc-assistant\b[^>]*\srunning[\s>]/.test(html)) return;
    await sleep(200);
  }
  throw new Error(`assistant ${id} never finished its turn`);
}

function snapshotTurn(page, scope = "dc-assistant") {
  return page.evaluate((sel) => {
    const root = document.querySelector(sel);
    const ids = (role) => [...(root?.querySelectorAll(`[data-assistant-log] [data-role="${role}"][id^="message-"][data-message-id]`) || [])]
      .map((n) => n.getAttribute("data-message-id"));
    return { users: ids("user"), answers: ids("assistant") };
  }, scope);
}

async function waitTurnSettled(page, before, scope = "dc-assistant") {
  await page.waitForSelector(`${scope}[ready]`, { timeout: 15000 });
  await page.waitForFunction(({ sel, users, answers }) => {
    const root = document.querySelector(sel);
    if (!root || !root.hasAttribute("ready") || root.hasAttribute("running")) return false;
    if (root.querySelector("[data-assistant-log] [data-assistant-slot]")) return false;
    if (root.querySelector('[data-assistant-log] [data-role="user"]:not([id^="message-"])')) return false;
    const seenUsers = new Set(users);
    const seenAnswers = new Set(answers);
    const hasNewUser = [...root.querySelectorAll('[data-assistant-log] [data-role="user"][id^="message-"][data-message-id]')]
      .some((n) => !seenUsers.has(n.getAttribute("data-message-id")));
    const hasNewAnswer = [...root.querySelectorAll('[data-assistant-log] [data-role="assistant"][id^="message-"][data-message-id]')]
      .some((n) => !seenAnswers.has(n.getAttribute("data-message-id")) && n.getAttribute("data-state") === "complete");
    return hasNewUser && hasNewAnswer;
  }, { sel: scope, users: before.users, answers: before.answers }, { timeout: 30000 });
}

async function sendEcho(page, id, lines) {
  const res = await postJSON(page, `/assistants/${id}`, { form: "message", message: ["ECHO_ANSWER", ...lines].join("\n") });
  await waitIdle(page, id);
  return res;
}

function visibleBox(page, sel) {
  return page.evaluate((s) => {
    const el = document.querySelector(s);
    if (!el) return { shown: false };
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    const shown = cs.display !== "none" && cs.visibility !== "hidden" && !el.hidden && r.width > 0 && r.height > 0;
    return { shown, left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  }, sel);
}

function pickInScope(page, from, to, { scope = "dc-assistant", role = "assistant", msgId = "", scroll = true } = {}) {
  return page.evaluate(({ from, to, scope, role, msgId, scroll }) => {
    const root = document.querySelector(scope);
    const sel = msgId ? `[data-message-id="${CSS.escape(msgId)}"]` : `[data-assistant-log] [data-role="${role}"]`;
    const msg = [...root.querySelectorAll(sel)].filter((m) => m.textContent.includes(from)).pop();
    if (!msg) return "";
    const find = (needle) => {
      const walk = document.createTreeWalker(msg, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        if (n.parentElement?.closest(".dc-quote-stack")) continue;
        const i = n.data.indexOf(needle);
        if (i >= 0) return [n, i];
      }
      return null;
    };
    const a = find(from);
    const b = find(to);
    if (!a || !b) return "";
    if (scroll) b[0].parentElement?.scrollIntoView({ block: "center", behavior: "instant" });
    const range = document.createRange();
    range.setStart(a[0], a[1]);
    range.setEnd(b[0], b[1] + to.length);
    const s = getSelection();
    s.removeAllRanges();
    s.addRange(range);
    return s.toString();
  }, { from, to, scope, role, msgId, scroll });
}

function readTray(page, scope = "dc-assistant") {
  return page.evaluate((s) => [...document.querySelectorAll(`${s} [data-quote-tray-card]`)].map((card) => ({
    id: card.getAttribute("data-quote-id") || "",
    tone: card.getAttribute("data-quote-tone") || "",
    author: card.querySelector(".dc-quote-author")?.textContent?.trim() || "",
    headline: card.querySelector(".dc-quote-headline")?.textContent?.trim() || "",
    icon: card.querySelector(".dc-quote-icon")?.className || "",
    text: card.querySelector("[data-quote-tray-body]")?.textContent || "",
    comment: card.querySelector("[data-quote-tray-reply-input]")?.value ?? null,
    expanded: card.hasAttribute("data-quote-expanded"),
    expandShown: (() => {
      const btn = card.querySelector("[data-quote-tray-expand]");
      if (!btn || btn.hidden) return false;
      const r = btn.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && getComputedStyle(btn).display !== "none";
    })(),
    pulsed: card.classList.contains("dc-quote-pulse"),
  })), scope);
}

function readEntries(page, bubbleSel) {
  return page.evaluate((s) => {
    const bubble = [...document.querySelectorAll(s)].pop();
    if (!bubble) return null;
    return {
      id: bubble.getAttribute("data-message-id") || "",
      height: bubble.getBoundingClientRect().height,
      text: bubble.querySelector("[data-assistant-text]")?.textContent || "",
      entries: [...bubble.querySelectorAll("[data-quote-entry]")].map((entry) => {
        const card = entry.querySelector("[data-quote-card]");
        const toggle = card?.querySelector("[data-quote-toggle]");
        const toggleRect = toggle ? toggle.getBoundingClientRect() : null;
        return {
          id: card?.getAttribute("data-quote-id") || "",
          tone: card?.getAttribute("data-quote-tone") || "",
          author: card?.querySelector(".dc-quote-author")?.textContent?.trim() || "",
          headline: card?.querySelector(".dc-quote-headline")?.textContent?.trim() || "",
          text: card?.querySelector("[data-quote-body]")?.textContent || "",
          reply: entry.querySelector("[data-quote-reply]")?.textContent || "",
          expanded: Boolean(card?.hasAttribute("data-quote-expanded")),
          toggleShown: Boolean(toggle && !toggle.hidden && toggleRect.width > 0 && toggleRect.height > 0 && getComputedStyle(toggle).display !== "none"),
          toggleText: toggle?.textContent?.trim() || "",
        };
      }),
    };
  }, bubbleSel);
}

async function readLastPromptFile(page) {
  const href = await page.evaluate((sel) => {
    const answer = [...document.querySelectorAll(sel)].pop();
    return answer?.querySelector('a[href*="prompt.txt"]')?.getAttribute("href") || "";
  }, ANSWERS);
  assert(href, "fake claude answer did not link prompt.txt");
  const text = await page.evaluate(async (u) => (await fetch(u)).text(), href);
  return text;
}

async function readFollowState(page, scrollerSel = "dc-assistant [data-assistant-scroll]", endSel = "dc-assistant [data-chat-end]") {
  return page.evaluate(({ scrollerSel, endSel }) => {
    const scroller = document.querySelector(scrollerSel);
    const end = document.querySelector(endSel);
    const gap = scroller ? scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight : 999;
    const endRect = end ? end.getBoundingClientRect() : null;
    const endShown = Boolean(end && !end.hidden && endRect.width > 0 && endRect.height > 0 && getComputedStyle(end).display !== "none" && getComputedStyle(end).visibility !== "hidden");
    return { gap, endShown };
  }, { scrollerSel, endSel });
}

async function verifySpotlight(page, targetId, wantText, scrollerSel = "dc-assistant [data-assistant-scroll]") {
  await page.waitForFunction(({ id }) => {
    const el = document.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
    return Boolean(el && el.getAttribute("data-quote-spot") === "range" && CSS.highlights?.has("dc-quote-spot"));
  }, { id: targetId }, { timeout: 10000 });
  const active = await page.evaluate(({ id, scrollerSel }) => {
    const el = document.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
    const scroller = document.querySelector(scrollerSel);
    const eb = el.getBoundingClientRect();
    const sb = scroller.getBoundingClientRect();
    const hl = CSS.highlights.get("dc-quote-spot");
    const ranges = hl ? [...hl].map((r) => r.toString().replace(/[\s\u00a0]+/g, " ").trim()) : [];
    return { inView: eb.bottom > sb.top && eb.top < sb.bottom, ranges };
  }, { id: targetId, scrollerSel });
  assert(active.inView, `target message ${targetId} did not scroll into view`);
  assert(active.ranges.length === 1 && active.ranges[0].includes(wantText), `spotlight ranges read ${JSON.stringify(active.ranges)}, want ${JSON.stringify(wantText)}`);
  await page.waitForFunction(({ id }) => {
    const el = document.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
    return !CSS.highlights?.has("dc-quote-spot") && (!el || !el.hasAttribute("data-quote-spot"));
  }, { id: targetId }, { timeout: 6000 });
}

L.runFeature("ASSISTANT-QUOTES-UX", async ({ engine, browser, ctx, page, run, mobilePage, bag }) => {
  if (engine !== "chromium") return;
  const fx = { project: PROJECT, assistants: [], linkId: "" };

  await ctx.addInitScript(L.recordCopies);
  await ctx.addInitScript(() => {
    if (!navigator.mediaDevices) {
      Object.defineProperty(navigator, "mediaDevices", {
        value: { getUserMedia: async () => { throw new Error("stub"); } },
        configurable: true,
      });
    }
  });

  try {
    await run("setup creates scratch assistants, project and initial thread content", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      await L.createProject(page, PROJECT);
      await postJSON(page, `/projects/${PROJECT}/editor/create`, { path: "notes.txt" });
      fx.id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      fx.assistants.push(fx.id);
      await postJSON(page, `/assistants/${fx.id}`, { form: "rename", title: `quotes-${TAG}` });
      await sendEcho(page, fx.id, SEED_LINES);
      await sendEcho(page, fx.id, [LONG_QUOTE]);
      await sendEcho(page, fx.id, [MEDIUM_QUOTE]);
      await openAssistant(page, fx.id);
      const ids = await page.evaluate(() => ({
        users: [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].map((n) => n.dataset.messageId),
        answers: [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].map((n) => n.dataset.messageId),
      }));
      assert(ids.users.length >= 3 && ids.answers.length >= 3, `unexpected initial messages: ${JSON.stringify(ids)}`);
      fx.earlyUserId = ids.users[0];
      fx.earlyAnswerId = ids.answers[0];
      fx.longAnswerId = ids.answers[1];
      fx.mediumAnswerId = ids.answers[2];
      return `assistant ${fx.id.slice(0, 8)} seeded`;
    });

    await run("desktop selection popover copies formatted text with check feedback, quotes on Q outside inputs, ignores Q in box and dismisses on Esc", async () => {
      await openAssistant(page, fx.id);
      await page.evaluate(() => { window.__copies = []; document.activeElement?.blur(); });
      const picked = await pickInScope(page, "beta ", "indented code line", { msgId: fx.earlyAnswerId });
      assert(picked.includes("beta") && picked.includes("indented code line"), `selection read ${JSON.stringify(picked)}`);
      await sleep(200);
      const pop = await page.evaluate(({ popSel, quoteSel, copySel }) => {
        const p = document.querySelector(popSel);
        const q = document.querySelector(quoteSel);
        const kbd = q?.querySelector("kbd");
        const c = document.querySelector(copySel);
        const shown = (el) => Boolean(el && !el.hidden && getComputedStyle(el).display !== "none" && el.getBoundingClientRect().width > 0);
        return { pop: shown(p), quote: shown(q), kbd: shown(kbd) ? kbd.textContent.trim() : "", copy: shown(c) };
      }, { popSel: POP, quoteSel: QUOTE, copySel: COPY });
      assert(pop.pop && pop.quote && pop.kbd === "Q" && pop.copy, `popover state: ${JSON.stringify(pop)}`);

      await page.click(COPY);
      await page.waitForFunction((sel) => {
        const c = document.querySelector(sel);
        return Boolean(c?.classList.contains("is-copied") && c.querySelector("i")?.classList.contains("ti-check"));
      }, COPY, { timeout: 3000 });
      const copies = await page.evaluate(() => window.__copies.slice());
      const copied = copies.at(-1)?.text || "";
      assert(copied.includes("- beta bold") && copied.includes("1. step one") && copied.includes("2. step two") && copied.includes("  indented code line"), `copied text read ${JSON.stringify(copied)}`);
      await page.waitForFunction((sel) => {
        const c = document.querySelector(sel);
        return Boolean(c && !c.classList.contains("is-copied") && c.querySelector("i")?.classList.contains("ti-copy"));
      }, COPY, { timeout: 3000 });

      await page.keyboard.press("Escape");
      await sleep(150);
      assert(!(await visibleBox(page, POP)).shown, "Esc did not hide popover");
      assert(await page.evaluate(() => getSelection().isCollapsed), "Esc did not clear selection");

      await pickInScope(page, "distinct early target phrase", "distinct early target phrase", { msgId: fx.earlyAnswerId });
      await sleep(150);
      assert((await visibleBox(page, POP)).shown, "popover did not reopen for Q shortcut");
      await page.keyboard.press("q");
      await sleep(200);
      assert(!(await visibleBox(page, POP)).shown, "popover stayed after Q");
      assert(await page.evaluate(() => getSelection().isCollapsed), "selection stayed after Q");
      const cards = await readTray(page);
      assert(cards.length === 1 && cards[0].text === "distinct early target phrase", `Q shortcut tray: ${JSON.stringify(cards)}`);

      await page.focus(BOX);
      await page.keyboard.press("q");
      assert((await page.inputValue(BOX)) === "q", "pressing Q in textarea did not type q");
      assert((await readTray(page)).length === 1, "pressing Q in textarea added an unexpected quote");
      await page.fill(BOX, "");
      await page.click("dc-assistant [data-quote-tray-remove]");
      await sleep(150);
      return "Copy feedback, Q shortcut, input isolation and Esc verified";
    });

    await run("whole message quoting stamps user, assistant and cockpit note provenance and honors selection inside the same message", async () => {
      await openAssistant(page, fx.id);
      await page.locator(`[data-message-id="${fx.earlyUserId}"] [data-assistant-quote-msg]`).click();
      await page.locator(`[data-message-id="${fx.earlyAnswerId}"] [data-assistant-quote-msg]`).click();
      let cards = await readTray(page);
      assert(cards.length === 2, `expected 2 whole message cards, got ${cards.length}`);
      assert(cards[0].tone === "user" && cards[0].author === "You" && cards[0].id === fx.earlyUserId, `user card: ${JSON.stringify(cards[0])}`);
      assert(cards[1].tone === "assistant" && cards[1].author === "Claude" && cards[1].id === fx.earlyAnswerId && cards[1].text.includes("Opening paragraph"), `assistant card: ${JSON.stringify(cards[1])}`);
      await page.click("dc-assistant [data-quote-tray-clear]");

      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "Closing short marker", "Closing short marker", { msgId: fx.earlyAnswerId });
      await sleep(150);
      await page.locator(`[data-message-id="${fx.earlyAnswerId}"] [data-assistant-quote-msg]`).click();
      cards = await readTray(page);
      assert(cards.length === 1 && cards[0].text === "Closing short marker", `head Quote ignored selection inside same message: ${JSON.stringify(cards)}`);
      await page.click("dc-assistant [data-quote-tray-remove]");

      fx.agyId = (await postJSON(page, "/assistants/new", { form: "new", coder: "antigravity" })).id;
      fx.assistants.push(fx.agyId);
      await openAssistant(page, fx.agyId);
      const beforeDeny = await snapshotTurn(page);
      await page.fill(BOX, `COCKPIT: project-delete ${PROJECT}`);
      await page.keyboard.press("Enter");
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { timeout: 20000 });
      await page.click(`${DIALOG} .swal2-deny`);
      await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
      await page.waitForSelector('[data-assistant-note="approval"][data-assistant-approval-note="declined"]', { timeout: 15000 });
      await waitTurnSettled(page, beforeDeny);
      const noteMsgId = await page.evaluate(() => document.querySelector('[data-assistant-note="approval"][data-assistant-approval-note="declined"]')?.closest("[data-message-id]")?.dataset.messageId || "");
      assert(noteMsgId, "declined cockpit approval note not found");
      await page.locator(`[data-message-id="${noteMsgId}"] [data-assistant-quote-msg]`).click();
      cards = await readTray(page);
      assert(cards.length === 1 && cards[0].tone === "info" && cards[0].author === "Cockpit" && cards[0].headline.includes(`Delete project ${PROJECT}`) && cards[0].icon.includes("ti-shield-check"), `cockpit note card: ${JSON.stringify(cards[0])}`);
      await page.click("dc-assistant [data-quote-tray-remove]");
      return "user, assistant and cockpit note provenance verified";
    });

    await run("tray stacks quotes with bounded scroll, placeholder updates, single remove, duplicate pulse and 10 quote cap toast", async () => {
      await openAssistant(page, fx.id);
      await page.fill(BOX, "");
      assert((await page.getAttribute(BOX, "placeholder")) === "What to do?", "initial placeholder mismatch");

      const phrases = ["Opening paragraph", "guide link", "alpha item", "step one", "step two", "git status", "indented code line", "markdown insight line one", "markdown insight line two", "Closing short marker"];
      await pickInScope(page, phrases[0], phrases[0], { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      assert((await page.getAttribute(BOX, "placeholder")) === "Reply to quote", "1 quote placeholder mismatch");
      assert(!(await visibleBox(page, "dc-assistant [data-quote-tray-count]")).shown, "count header should stay hidden for 1 quote");

      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, phrases[0], phrases[0], { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      const afterDup = await readTray(page);
      assert(afterDup.length === 1 && afterDup[0].pulsed, `duplicate quote did not pulse without duplicating: ${JSON.stringify(afterDup)}`);

      for (const phrase of phrases.slice(1, 3)) {
        await page.evaluate(() => document.activeElement?.blur());
        await pickInScope(page, phrase, phrase, { msgId: fx.earlyAnswerId });
        await page.click(QUOTE);
      }
      assert((await page.locator("dc-assistant [data-quote-tray-count]").textContent()) === "3 quotes", "count header should read 3 quotes");
      assert((await page.getAttribute(BOX, "placeholder")) === "Reply to 3 quotes", "multi quote placeholder mismatch");

      await page.locator("dc-assistant [data-quote-tray-remove]").first().click();
      assert((await readTray(page)).length === 2, "single remove failed");

      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, phrases[0], phrases[0], { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      for (const phrase of phrases.slice(3)) {
        await page.evaluate(() => document.activeElement?.blur());
        await pickInScope(page, phrase, phrase, { msgId: fx.earlyAnswerId });
        await page.click(QUOTE);
      }
      assert((await readTray(page)).length === 10, "expected 10 queued quotes");
      const scrollMetrics = await page.evaluate(() => {
        const list = document.querySelector("dc-assistant .dc-quote-tray-list");
        const cs = getComputedStyle(list);
        return { maxHeight: parseFloat(cs.maxHeight), overflowY: cs.overflowY, scrollHeight: list.scrollHeight, clientHeight: list.clientHeight };
      });
      assert(scrollMetrics.overflowY === "auto" && scrollMetrics.maxHeight > 0 && scrollMetrics.maxHeight <= 180 && scrollMetrics.scrollHeight > scrollMetrics.clientHeight, `tray scroll metrics: ${JSON.stringify(scrollMetrics)}`);

      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "Long quote line one", "Long quote line one", { msgId: fx.longAnswerId });
      await page.click(QUOTE);
      await page.waitForFunction(() => document.body.innerText.includes("At most 10 quotes per message."), null, { timeout: 5000 });
      assert((await readTray(page)).length === 10, "11th quote exceeded 10 card cap");

      await page.click("dc-assistant [data-quote-tray-clear]");
      await sleep(150);
      assert(!(await visibleBox(page, TRAY)).shown, "tray did not hide after Clear all");
      assert((await page.getAttribute(BOX, "placeholder")) === "What to do?", "placeholder did not reset after Clear all");
      return "10 card cap, scroll cap, duplicate pulse and clear verified";
    });

    await run("point by point snapping, pre existing text safety, inline reply editing, paired rendering with zero shift swap and prompt framing", async () => {
      await openAssistant(page, fx.id);
      await page.fill(BOX, "preexisting text stays put");
      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "alpha item", "alpha item", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "step one", "step one", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      let cards = await readTray(page);
      assert((await page.inputValue(BOX)) === "preexisting text stays put" && cards.length === 2 && cards[0].comment === null && cards[1].comment === null, `preexisting text was stolen: ${JSON.stringify(cards)}`);
      await page.click("dc-assistant [data-quote-tray-clear]");
      await page.fill(BOX, "");

      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "alpha item", "alpha item", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      await page.fill(BOX, "Reply for alpha");
      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "step two", "step two", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      cards = await readTray(page);
      assert(cards.length === 2 && cards[0].comment === "Reply for alpha" && cards[1].comment === null, `snapping failed: ${JSON.stringify(cards)}`);
      assert((await page.inputValue(BOX)) === "" && (await page.evaluate((s) => document.activeElement === document.querySelector(s), BOX)), "main box was not cleared and focused after snap");

      await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-comment]").click();
      const secondReply = page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-reply-input]");
      await secondReply.fill("temp edit");
      await secondReply.fill("");
      await secondReply.press("Escape");
      assert((await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-reply-input]").count()) === 0, "clearing inline reply and pressing Esc did not collapse field");

      await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-comment]").click();
      await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-reply-input]").fill("Reply for step two SHOW_PROMPT");
      assert((await page.getAttribute(BOX, "placeholder")) === "Add a note", "all commented placeholder mismatch");

      const beforePaired = await snapshotTurn(page);
      const beforeUsers = await page.locator('[data-assistant-log] [data-role="user"]').count();
      let held = false;
      let releaseSend = () => {};
      const holdSend = new Promise((resolve) => {
        releaseSend = resolve;
      });
      const holdHandler = async (route) => {
        const req = route.request();
        if (!held && req.method() === "POST" && (req.postData() || "").includes("form=message")) {
          held = true;
          await holdSend;
        }
        await route.continue().catch(() => {});
      };
      let written;
      await page.route(`**/assistants/${fx.id}`, holdHandler);
      try {
        await page.click("dc-assistant [data-assistant-send]");
        await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="user"]').length > n, beforeUsers, { timeout: 10000 });
        written = await page.evaluate(() => {
          const node = [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].pop();
          window.__dcQuoteOpt = node;
          return {
            hasId: node.hasAttribute("data-message-id"),
            height: node.getBoundingClientRect().height,
            pairs: [...node.querySelectorAll("[data-quote-entry]")].map((e) => ({
              text: e.querySelector("[data-quote-body]")?.textContent || "",
              reply: e.querySelector("[data-quote-reply]")?.textContent || "",
            })),
          };
        });
        assert(!written.hasId, "captured bubble already had a server message id");
        releaseSend();
        await page.waitForFunction(() => !window.__dcQuoteOpt?.isConnected, null, { timeout: 15000 });
      } finally {
        releaseSend();
        await page.unroute(`**/assistants/${fx.id}`, holdHandler);
      }
      const served = await readEntries(page, '[data-assistant-log] [data-role="user"]');
      assert(Math.abs(served.height - written.height) < 0.5, `optimistic bubble height moved from ${written.height}px to ${served.height}px`);
      assert(written.pairs.length === 2 && written.pairs[0].reply === "Reply for alpha" && written.pairs[1].reply === "Reply for step two SHOW_PROMPT", `optimistic paired bubble mismatch: ${JSON.stringify(written)}`);
      assert(served.entries.length === 2 && served.entries[0].reply === "Reply for alpha" && served.entries[1].reply === "Reply for step two SHOW_PROMPT" && served.text === "", `paired bubble mismatch: ${JSON.stringify(served)}`);

      await waitTurnSettled(page, beforePaired);
      const prompt = await readLastPromptFile(page);
      const idxA = prompt.indexOf("alpha item");
      const idxRA = prompt.indexOf("Reply for alpha");
      const idxB = prompt.indexOf("step two");
      const idxRB = prompt.indexOf("Reply for step two SHOW_PROMPT");
      assert(idxA >= 0 && idxRA > idxA && idxB > idxRA && idxRB > idxB, `framed prompt did not pair replies in order:\n${prompt}`);
      return `paired swap delta ${Math.abs(served.height - written.height).toFixed(2)}px, prompt verified`;
    });

    await run("send error rollback restores quotes and inline comments, and shared multi quote sends one reply", async () => {
      await openAssistant(page, fx.id);
      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "alpha item", "alpha item", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      await page.evaluate(() => document.activeElement?.blur());
      await pickInScope(page, "step one", "step one", { msgId: fx.earlyAnswerId });
      await page.click(QUOTE);
      await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-comment]").click();
      await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-reply-input]").fill("keep me on rollback");
      await page.fill(BOX, "Shared question SHOW_PROMPT");

      const handler = async (route) => {
        const req = route.request();
        if (req.method() === "POST" && (req.postData() || "").includes("form=message")) {
          await route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "Simulated send error." }) });
          return;
        }
        await route.continue();
      };
      await page.route(`**/assistants/${fx.id}`, handler);
      try {
        await page.click("dc-assistant [data-assistant-send]");
        await page.waitForFunction(() => document.body.innerText.includes("Simulated send error."), null, { timeout: 5000 });
        await sleep(200);
        const restored = await readTray(page);
        assert(restored.length === 2 && restored[0].comment === "keep me on rollback" && restored[1].comment === null && (await page.inputValue(BOX)) === "Shared question SHOW_PROMPT", `rollback state: ${JSON.stringify(restored)}`);
      } finally {
        await page.unroute(`**/assistants/${fx.id}`, handler);
      }

      await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-reply-input]").fill("");
      await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-reply-input]").press("Escape");
      const beforeShared = await snapshotTurn(page);
      await page.click("dc-assistant [data-assistant-send]");
      await waitTurnSettled(page, beforeShared);
      const sent = await readEntries(page, '[data-assistant-log] [data-role="user"]');
      assert(sent.entries.length === 2 && sent.entries.every((e) => e.reply === "") && sent.text === "Shared question SHOW_PROMPT", `shared multi quote bubble: ${JSON.stringify(sent)}`);
      const prompt = await readLastPromptFile(page);
      assert(prompt.indexOf("alpha item") >= 0 && prompt.indexOf("step one") > prompt.indexOf("alpha item") && prompt.indexOf("Shared question SHOW_PROMPT") > prompt.indexOf("step one"), `shared prompt mismatch:\n${prompt}`);
      return "rollback restored comments and shared multi quote sent cleanly";
    });

    await run("cross device SSE draft sync updates, reloads and clears a second page live", async () => {
      const page2 = await ctx.newPage();
      L.wirePage(page2, bag);
      try {
        await openAssistant(page, fx.id);
        await openAssistant(page2, fx.id);
        await page.evaluate(() => document.activeElement?.blur());
        await pickInScope(page, "distinct early target phrase", "distinct early target phrase", { msgId: fx.earlyAnswerId });
        await page.click(QUOTE);
        await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-comment]").click();
        await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-reply-input]").fill("synced note");
        await page2.waitForFunction(() => {
          const card = document.querySelector("dc-assistant [data-quote-tray-card]");
          const input = card?.querySelector("[data-quote-tray-reply-input]");
          return card?.querySelector("[data-quote-tray-body]")?.textContent === "distinct early target phrase" && input?.value === "synced note";
        }, null, { timeout: 10000 });

        await page2.reload({ waitUntil: "domcontentloaded" });
        await page2.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
        const reloaded = await readTray(page2);
        assert(reloaded.length === 1 && reloaded[0].text === "distinct early target phrase" && reloaded[0].comment === "synced note", `reloaded page2 tray: ${JSON.stringify(reloaded)}`);

        await page.click("dc-assistant [data-quote-tray-remove]");
        await page2.waitForFunction(() => document.querySelectorAll("dc-assistant [data-quote-tray-card]").length === 0, null, { timeout: 10000 });

        await page.evaluate(() => document.activeElement?.blur());
        await pickInScope(page, "Closing short marker", "Closing short marker", { msgId: fx.earlyAnswerId });
        await page.click(QUOTE);
        await page2.waitForFunction(() => document.querySelectorAll("dc-assistant [data-quote-tray-card]").length === 1, null, { timeout: 10000 });
        const beforeClear = await snapshotTurn(page);
        await page.fill(BOX, "MAGIC clear on send");
        await page.keyboard.press("Enter");
        await waitTurnSettled(page, beforeClear);
        await page2.waitForFunction(() => document.querySelectorAll("dc-assistant [data-quote-tray-card]").length === 0, null, { timeout: 10000 });
        return "SSE draft sync live across add, edit, reload, clear and send";
      } finally {
        await page2.close().catch(() => {});
      }
    });

    await run("paginated jump loads earlier batch with CSS spotlight, overflow toggles follow layout and resize keeps ChatFollow pinned", async () => {
      for (let i = 0; i < 8; i += 1) {
        await postJSON(page, `/assistants/${fx.id}`, { form: "message", message: `MAGIC filler ${i + 1}` });
        await waitIdle(page, fx.id);
      }
      await postJSON(page, `/assistants/${fx.id}`, {
        form: "message",
        message: "MAGIC overflow and paginated anchor check",
        quotes: JSON.stringify([
          { messageId: fx.earlyAnswerId, text: "distinct early target phrase", comment: "Back to early message", whole: false },
          { messageId: fx.longAnswerId, text: LONG_QUOTE, comment: "", whole: false },
          { messageId: fx.mediumAnswerId, text: MEDIUM_QUOTE, comment: "", whole: false },
        ]),
      });
      await waitIdle(page, fx.id);

      await openAssistant(page, fx.id);
      const beforePaginated = await page.evaluate((id) => ({
        inDom: Boolean(document.querySelector(`[data-message-id="${CSS.escape(id)}"]`)),
        earlierCount: Number(document.querySelector("[data-assistant-earlier]")?.getAttribute("data-assistant-earlier-count") || "0"),
      }), fx.earlyAnswerId);
      assert(!beforePaginated.inDom && beforePaginated.earlierCount > 0, `expected early message paginated out: ${JSON.stringify(beforePaginated)}`);

      const sent = await readEntries(page, '[data-assistant-log] [data-role="user"]');
      assert(sent.entries.length === 3, `expected 3 cards in latest user bubble: ${JSON.stringify(sent)}`);
      assert(!sent.entries[0].toggleShown && sent.entries[1].toggleShown && sent.entries[1].toggleText === "Show more" && !sent.entries[2].toggleShown, `initial overflow toggles: ${JSON.stringify(sent.entries)}`);

      const longToggle = page.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-quote-card]").nth(1).locator("[data-quote-toggle]");
      await longToggle.click();
      assert((await longToggle.textContent()).trim() === "Show less", "long quote did not expand to Show less");

      await postJSON(page, `/assistants/${fx.id}`, {
        form: "draft",
        message: "",
        quotes: JSON.stringify([
          { messageId: fx.earlyAnswerId, text: "distinct early target phrase", comment: "", whole: false },
          { messageId: fx.longAnswerId, text: LONG_QUOTE, comment: "", whole: false },
        ]),
      });
      await openAssistant(page, fx.id);
      const trayCards = await readTray(page);
      assert(trayCards.length === 2 && !trayCards[0].expandShown && trayCards[1].expandShown, `tray real overflow: ${JSON.stringify(trayCards)}`);
      await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-expand]").click();
      assert((await readTray(page))[1].expanded, "tray expand toggle did not expand card");
      await page.locator("dc-assistant [data-quote-tray-card]").nth(1).locator("[data-quote-tray-expand]").click();

      await page.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-quote-card]").nth(1).locator("[data-quote-toggle]").click();
      await page.locator("dc-aside-fold [data-fold-aside]").click();
      await sleep(300);
      let follow = await readFollowState(page);
      assert(follow.gap <= 1.5 && !follow.endShown, `ChatFollow unpinned after aside fold: ${JSON.stringify(follow)}`);
      await page.locator("dc-aside-fold [data-fold-aside]").click();
      await sleep(300);
      follow = await readFollowState(page);
      assert(follow.gap <= 1.5 && !follow.endShown, `ChatFollow unpinned after aside unfold: ${JSON.stringify(follow)}`);

      for (const width of [1280, 1360]) {
        await page.setViewportSize({ width, height: 900 });
        await sleep(300);
        follow = await readFollowState(page);
        assert(follow.gap <= 1.5 && !follow.endShown, `ChatFollow unpinned at width ${width}: ${JSON.stringify(follow)}`);
      }

      await page.setViewportSize({ width: 390, height: 900 });
      await sleep(350);
      const medToggle = page.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-quote-card]").nth(2).locator("[data-quote-toggle]");
      assert(await medToggle.isVisible(), "medium quote did not overflow at 390px");
      await medToggle.click();
      await page.evaluate(() => {
        const s = document.querySelector("dc-assistant [data-assistant-scroll]");
        s.scrollTop = s.scrollHeight;
      });
      await sleep(250);
      await page.setViewportSize({ width: 1360, height: 900 });
      await sleep(400);
      const afterWiden = await readEntries(page, '[data-assistant-log] [data-role="user"]');
      follow = await readFollowState(page);
      assert(!afterWiden.entries[2].expanded && !afterWiden.entries[2].toggleShown, `medium quote did not auto collapse on widen: ${JSON.stringify(afterWiden.entries[2])}`);
      assert(follow.gap <= 1.5 && !follow.endShown, `ChatFollow unpinned on narrow to wide auto collapse: ${JSON.stringify(follow)}`);

      await page.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-quote-card]").first().click();
      await verifySpotlight(page, fx.earlyAnswerId, "distinct early target phrase");

      await openAssistant(page, fx.id);
      await page.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-jump]").click();
      await verifySpotlight(page, fx.earlyAnswerId, "distinct early target phrase");
      await page.click("dc-assistant [data-quote-tray-clear]");
      return "paginated jump, CSS spotlight, real overflow and ChatFollow verified";
    });

    await placeChecks({ page, run, fx, helpers: { postJSON, openAssistant, sendEcho } });

    await sendChecks({ page, run, mobilePage, fx, helpers: { postJSON, openAssistant, sendEcho } });

    await surfaceChecks({
      browser, page, run, mobilePage, bag, fx,
      helpers: { TAG, BOX, POP, fetchRaw, postAs, postJSON, openAssistant, waitIdle, snapshotTurn, waitTurnSettled, sendEcho, visibleBox, pickInScope, readTray, readEntries, readLastPromptFile, readFollowState, verifySpotlight },
    });
  } finally {
    await page.evaluate(() => {
      localStorage.removeItem("dc-theme");
      localStorage.removeItem("dc-ctx-aside-fold:assistants");
    }).catch(() => {});
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    if (fx.linkId) await postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" }).catch(() => {});
    for (const id of fx.assistants) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
