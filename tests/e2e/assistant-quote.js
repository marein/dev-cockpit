const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant.js runs these on an assistant of their
// own that they delete again. Quote over a selection inside one message of
// the thread (@dc/chat-quote and @dc/chat-quote-tray): under a mouse the
// toolbar shows beside the selection's end once the mouse lets go, on a phone
// as a pill with a preview above the composer, apart from the selection.
// Quote queues the selection into the quote tray while keeping any existing
// draft text untouched, focused and saved as the draft. Several quotes stack
// in order, a list keeps its bullets and numbers, a code block its indentation
// and a link its text. A selection across two messages, outside them or in the
// box offers nothing, a triple click on the last paragraph does. A manual "> "
// quote shows as a quote, the bubble written before the server's swaps for it
// without a move, and a selection a streaming answer draws again still quotes
// what was selected.

const BOX = "dc-assistant [data-assistant-input]";
const POP = "dc-assistant [data-assistant-quote-pop]";
const QUOTE = "dc-assistant [data-assistant-quote]";
const PREVIEW = "dc-assistant [data-assistant-quote-preview]";
const ANSWER = '[data-assistant-log] [data-role="assistant"]';
const LINES = [
  "First paragraph with a [link to docs](https://example.com/docs) inside.",
  "",
  "- item one",
  "- item **two**",
  "",
  "1. first step",
  "2. second step",
  "",
  "```",
  "git log --oneline",
  "  indented line",
  "```",
  "",
  "Last paragraph.",
];

function box(page) {
  return page.evaluate((sel) => {
    const b = document.querySelector(sel);
    return { value: b.value, focused: document.activeElement === b, caret: [b.selectionStart, b.selectionEnd], placeholder: b.placeholder };
  }, BOX);
}

function quoteBox(page) {
  return page.evaluate((sel) => {
    const q = document.querySelector(sel);
    const r = q.getBoundingClientRect();
    const shown = getComputedStyle(q).display !== "none" && r.width > 0 && r.height > 0;
    return { shown, left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  }, POP);
}

function trayQuotes(page) {
  return page.evaluate(() => [...document.querySelectorAll("dc-assistant [data-quote-tray-card]")].map((card) => ({
    id: card.getAttribute("data-quote-id") || "",
    tone: card.getAttribute("data-quote-tone") || "",
    author: card.querySelector(".dc-quote-author")?.textContent?.trim() || "",
    text: card.querySelector("[data-quote-tray-body]")?.textContent || "",
    comment: card.querySelector("[data-quote-tray-reply-input]")?.value || "",
  })));
}

function pick(page, from, to, role = "assistant") {
  return page.evaluate(({ from, to, role }) => {
    const msg = [...document.querySelectorAll(`[data-assistant-log] [data-role="${role}"]`)].filter((m) => m.textContent.includes(from)).pop();
    const find = (needle, root) => {
      const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const i = needle.endsWith(" ") ? (n.data === needle ? 0 : -1) : n.data.indexOf(needle);
        if (i >= 0) return [n, i];
      }
      return null;
    };
    const a = find(from, msg);
    const b = find(to, msg);
    const range = document.createRange();
    range.setStart(a[0], a[1]);
    range.setEnd(b[0], b[1] + to.length);
    const s = getSelection();
    s.removeAllRanges();
    s.addRange(range);
    return s.toString();
  }, { from, to, role });
}

function spot(page, needle, end) {
  return page.evaluate(({ sel, needle, end }) => {
    const msg = [...document.querySelectorAll(sel)].pop();
    const walk = document.createTreeWalker(msg, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const i = n.data.indexOf(needle);
      if (i < 0) continue;
      const at = end ? i + needle.length - 1 : i;
      const r = document.createRange();
      r.setStart(n, at);
      r.setEnd(n, at + 1);
      const b = r.getBoundingClientRect();
      return { x: end ? b.right - 1 : b.left + 1, y: b.top + b.height / 2 };
    }
    return null;
  }, { sel: ANSWER, needle, end });
}

async function draftData(page, id) {
  return page.evaluate(async (p) => (await fetch(p, { headers: { Accept: "application/json" } })).json(), `/assistants/${id}/draft`);
}

async function settledDraft(page, id, wantText, wantQuoteTexts = null) {
  const until = Date.now() + 8000;
  let last = null;
  while (Date.now() < until) {
    last = await draftData(page, id);
    const quotesOk = wantQuoteTexts === null || JSON.stringify((last.quotes || []).map((q) => q.text)) === JSON.stringify(wantQuoteTexts);
    if ((last.text || "") === wantText && quotesOk) return;
    await sleep(200);
  }
  assert(false, `the draft reads ${JSON.stringify(last)}, want text ${JSON.stringify(wantText)} quotes ${JSON.stringify(wantQuoteTexts)}`);
}

async function quoteChecks({ page, run, mobilePage, helpers }) {
  const { openAssistant, useClaude, newConversation, idle, postForm } = helpers;
  let id = "";

  await run("a mouse selection inside a message offers Quote beside its end once the mouse lets go, and Quote queues it in the tray without altering the draft", async () => {
    await openAssistant(page);
    await useClaude(page);
    id = await newConversation(page);
    await page.fill(BOX, ["ECHO_ANSWER", ...LINES].join("\n"));
    await page.keyboard.press("Enter");
    await page.waitForFunction((sel) => [...document.querySelectorAll(sel)].pop()?.dataset.state === "complete", ANSWER, { timeout: 30000 });
    await idle(page);
    await page.fill(BOX, "draft words");
    await settledDraft(page, id, "draft words", []);
    assert(!(await quoteBox(page)).shown, "Quote shows without a selection");
    const from = await spot(page, "paragraph with", false);
    const to = await spot(page, "link to docs", true);
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    await page.mouse.move((from.x + to.x) / 2, to.y, { steps: 4 });
    await page.mouse.move(to.x, to.y, { steps: 4 });
    assert(!(await quoteBox(page)).shown, "Quote shows while the mouse still drags");
    await page.mouse.up();
    await sleep(200);
    const q = await quoteBox(page);
    assert(q.shown, "Quote does not show after the mouse let go");
    const dx = Math.abs((q.left + q.right) / 2 - to.x);
    const dy = Math.min(Math.abs(q.top - to.y), Math.abs(q.bottom - to.y));
    assert(dx < 45 && dy < 45, `Quote stands ${Math.round(dx)}px aside and ${Math.round(dy)}px off the selection's end`);
    await page.click(QUOTE);
    const st = await box(page);
    const cards = await trayQuotes(page);
    assert(st.value === "draft words", `the box holds ${JSON.stringify(st.value)}`);
    assert(st.focused && st.caret[0] === 11 && st.caret[1] === 11, `the caret stands at ${st.caret}, focused ${st.focused}`);
    assert(cards.length === 1 && cards[0].text === "paragraph with a link to docs" && cards[0].tone === "assistant", `tray reads ${JSON.stringify(cards)}`);
    assert(!(await quoteBox(page)).shown, "Quote stays after it quoted");
    assert(await page.evaluate(() => getSelection().isCollapsed), "the selection stays after the quote");
    await settledDraft(page, id, "draft words", ["paragraph with a link to docs"]);
    return `Quote ${Math.round(dx)}px beside the end, tray card queued and draft saved`;
  });

  await run("several quotes stack in order in the tray, a list keeps its bullets and numbers, code its indentation", async () => {
    assert(id, "the first quote check did not run");
    await page.evaluate(() => document.querySelector("dc-assistant [data-assistant-input]").blur());
    const listed = await pick(page, "item ", "second step");
    assert(listed.startsWith("item two"), `the list selection reads ${JSON.stringify(listed)}`);
    await sleep(200);
    await page.click(QUOTE);
    await pick(page, "--oneline", "indented line");
    await sleep(200);
    await page.click(QUOTE);
    const st = await box(page);
    const cards = await trayQuotes(page);
    const wantTexts = ["paragraph with a link to docs", "- item two\n1. first step\n2. second step", "--oneline\n  indented line"];
    assert(st.value === "draft words" && st.focused && st.caret[0] === 11, `the box reads ${JSON.stringify(st)}`);
    assert(JSON.stringify(cards.map((c) => c.text)) === JSON.stringify(wantTexts), `tray texts read ${JSON.stringify(cards)}`);
    assert(await page.locator("dc-assistant [data-quote-tray-count]").textContent() === "3 quotes", "missing count header");
    await page.click("dc-assistant [data-quote-tray-clear]");
    await settledDraft(page, id, "draft words", []);
    return "three quotes stacked in order and cleared";
  });

  await run("Quote stays away from a selection across two messages, outside them or in the box, and comes for a triple click on the last paragraph", async () => {
    assert(id, "the first quote check did not run");
    await page.evaluate(() => {
      const user = document.querySelector('[data-assistant-log] [data-role="user"] [data-assistant-text]');
      const answer = [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"] [data-assistant-text]')].pop();
      const range = document.createRange();
      range.setStart(user.firstChild, 3);
      range.setEnd(answer.querySelector("p").firstChild, 5);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
    });
    await sleep(200);
    assert(!(await quoteBox(page)).shown, "Quote shows over two messages");
    await page.evaluate(() => {
      const title = document.querySelector("[data-assistant-title]");
      getSelection().selectAllChildren(title);
    });
    await sleep(200);
    assert(!(await quoteBox(page)).shown, "Quote shows over the head");
    await page.locator(BOX).evaluate((el) => { el.focus(); el.setSelectionRange(0, 11); });
    await sleep(200);
    assert(!(await quoteBox(page)).shown, "Quote shows over the box");
    const last = await spot(page, "Last paragraph", false);
    await page.mouse.click(last.x + 20, last.y, { clickCount: 3 });
    await sleep(250);
    assert((await quoteBox(page)).shown, "a triple click on the last paragraph offers nothing");
    await page.keyboard.press("Escape");
    await sleep(150);
    assert(!(await quoteBox(page)).shown, "Escape did not dismiss Quote");
    return "nothing over two messages, the head and the box, Quote for the triple click, Escape dismisses";
  });

  await run("a sent quote shows as a quote, the bubble written first swaps for the server's without a move", async () => {
    assert(id, "the first quote check did not run");
    await page.fill(BOX, "> quoted line\n> second line\n\nMAGIC reply");
    const before = await page.locator('[data-assistant-log] [data-role="user"]').count();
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
    const read = (capture) => page.evaluate((save) => {
      const node = [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].pop();
      if (save) window.quoteWritten = node;
      const text = node.querySelector("[data-assistant-text]");
      return {
        hasId: node.hasAttribute("data-message-id"),
        height: node.getBoundingClientRect().height,
        html: text.innerHTML,
        quote: text.querySelector("blockquote")?.innerText || "",
      };
    }, capture);
    let written;
    await page.route(`**/assistants/${id}`, holdHandler);
    try {
      await page.keyboard.press("Enter");
      await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="user"]').length > n, before);
      written = await read(true);
      assert(!written.hasId, "captured bubble already had a server message id");
      releaseSend();
      await page.waitForFunction(() => !window.quoteWritten.isConnected, null, { timeout: 15000 });
    } finally {
      releaseSend();
      await page.unroute(`**/assistants/${id}`, holdHandler);
    }
    const served = await read(false);
    assert(written.quote === "quoted line\nsecond line" && written.html.endsWith("</blockquote>MAGIC reply"), `the written bubble reads ${written.html}`);
    assert(served.html === written.html, `the server's bubble reads ${served.html}, the written one ${written.html}`);
    assert(Math.abs(served.height - written.height) < 0.5, `the bubble moved from ${written.height}px to ${served.height}px`);
    await idle(page);
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const again = await page.locator('[data-assistant-log] [data-role="user"] blockquote').last().innerText();
    assert(again === "quoted line\nsecond line", `after a reload the quote reads ${JSON.stringify(again)}`);
    return `one quote over the words, ${Math.round(served.height)}px high before and after the swap`;
  });

  let mp = null;
  await run("on a phone a touch selection offers the Quote pill above the composer, apart from the selection, and a tap quotes it into the tray", async () => {
    assert(id, "the first quote check did not run");
    mp = await mobilePage();
    await openAssistant(mp, id);
    await mp.fill(BOX, "");
    const para = mp.locator(ANSWER).first().locator("p").first();
    await para.scrollIntoViewIfNeeded();
    const b = await para.boundingBox();
    await mp.touchscreen.tap(b.x + 30, b.y + b.height / 2);
    await pick(mp, "link to docs", "link to docs");
    await sleep(250);
    const q = await quoteBox(mp);
    const geo = await mp.evaluate((previewSel) => {
      const r = getSelection().getRangeAt(0).getBoundingClientRect();
      const foot = document.querySelector("dc-assistant [data-assistant-footer]").getBoundingClientRect();
      const end = document.querySelector("[data-chat-end]").getBoundingClientRect();
      const prev = document.querySelector(previewSel);
      return {
        sel: { top: r.top, bottom: r.bottom },
        foot: foot.top,
        end: { left: end.left, top: end.top, bottom: end.bottom },
        width: innerWidth,
        preview: prev && !prev.hidden ? prev.textContent.trim() : "",
      };
    }, PREVIEW);
    assert(q.shown, "Quote does not show for a touch selection");
    assert(geo.preview === "link to docs", `touch preview reads ${JSON.stringify(geo.preview)}`);
    assert(q.height >= 44 && Math.abs((q.left + q.right) / 2 - geo.width / 2) < 2, `Quote is ${q.height}px high at ${q.left}..${q.right}`);
    assert(q.bottom <= geo.foot && q.bottom > geo.foot - 80, `Quote ends at ${q.bottom}, the composer starts at ${geo.foot}`);
    assert(q.top > geo.sel.bottom || q.bottom < geo.sel.top, "Quote covers the selection");
    assert(q.right < geo.end.left || q.bottom < geo.end.top || q.top > geo.end.bottom, "Quote covers the jump to the end");
    const btnBox = await mp.locator(QUOTE).boundingBox();
    await mp.touchscreen.tap(btnBox.x + btnBox.width / 2, btnBox.y + btnBox.height / 2);
    await sleep(300);
    const st = await box(mp);
    const cards = await trayQuotes(mp);
    assert(cards.length === 1 && cards[0].text === "link to docs", `phone tray reads ${JSON.stringify(cards)}`);
    assert(st.value === "" && st.focused && st.placeholder === "Reply to quote", `phone box reads ${JSON.stringify(st)}`);
    assert(!(await quoteBox(mp)).shown, "Quote stays after the tap");
    await mp.locator("dc-assistant [data-quote-tray-remove]").tap();
    await sleep(200);
    return `Quote pill ${Math.round(q.height)}px high with preview, centred ${Math.round(geo.foot - q.bottom)}px over the composer`;
  });

  await run("a selection in an answer that is drawn again while it streams still quotes what was selected", async () => {
    assert(mp, "the phone check did not run");
    await mp.fill(BOX, ["ECHO_ANSWER", "alpha streamed words", "beta", "gamma", "delta", "epsilon", "end"].join("\n"));
    const send = await mp.locator("dc-assistant [data-assistant-send]").boundingBox();
    await mp.touchscreen.tap(send.x + send.width / 2, send.y + send.height / 2);
    await mp.waitForFunction((sel) => {
      const n = [...document.querySelectorAll(sel)].pop();
      return n?.dataset.state === "streaming" && n.textContent.includes("alpha streamed");
    }, ANSWER, { timeout: 20000 });
    await mp.evaluate(() => document.activeElement?.blur());
    const b = await mp.locator(ANSWER).last().boundingBox();
    await mp.touchscreen.tap(b.x + 30, b.y + 40);
    await pick(mp, "streamed words", "streamed words");
    await sleep(200);
    assert((await quoteBox(mp)).shown, "Quote does not show over the streaming answer");
    await mp.waitForFunction((sel) => [...document.querySelectorAll(sel)].pop()?.dataset.state === "complete", ANSWER, { timeout: 30000 });
    await sleep(300);
    assert(await mp.evaluate(() => getSelection().isCollapsed), "the settled answer kept the selection, nothing was drawn again");
    const q = await quoteBox(mp);
    assert(q.shown, "Quote went with the answer drawn again");
    await mp.fill(BOX, "");
    await mp.evaluate(() => document.activeElement?.blur());
    const btnBox = await mp.locator(QUOTE).boundingBox();
    await mp.touchscreen.tap(btnBox.x + btnBox.width / 2, btnBox.y + btnBox.height / 2);
    await sleep(300);
    const cards = await trayQuotes(mp);
    const settledId = await mp.evaluate((sel) => [...document.querySelectorAll(sel)].pop()?.dataset.messageId || "", ANSWER);
    assert(cards.length === 1 && cards[0].text === "streamed words" && cards[0].id === settledId, `tray after redraw reads ${JSON.stringify(cards)}, want id ${settledId}`);
    await mp.locator("dc-assistant [data-quote-tray-remove]").tap();
    await mp.fill(BOX, "");
    return "the selection went with the redraw, Quote stayed and queued it with provenance";
  });

  await run("the quote runner's assistant is deleted", async () => {
    if (!id) return "nothing to delete";
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    const gone = await postForm(page, id, { form: "delete" });
    assert(gone.status === 200, `the assistant could not be deleted: ${gone.status}`);
    return "deleted";
  });
}

module.exports = { quoteChecks };
