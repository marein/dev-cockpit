const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant.js runs these on an assistant of their
// own that they delete again. Quote over a selection inside one message of
// the thread (@dc/chat-quote): under a mouse it shows beside the selection's
// end once the mouse lets go, on a phone above the composer, apart from the
// selection; Quote adds the selection under what the box holds as "> " lines,
// an empty line and the caret after it, focused and saved as the draft.
// Several quotes add up in order, a list keeps its bullets and numbers, a
// code block its indentation and a link its text. A selection across two
// messages, outside them or in the box offers nothing, a triple click on the
// last paragraph does. The sent message shows the quote as a quote, the
// bubble written before the server's swaps for it without a move, and a
// selection a streaming answer draws again still quotes what was selected.
// Gotchas:
// - headless Chromium never selects by a touch long press, so the phone's
//   selection is set by script after a tap on the message,
// - nothing in the answer may name a fake keyword (MAGIC, SLOW, FAIL ...).

const BOX = "dc-assistant [data-assistant-input]";
const QUOTE = "dc-assistant [data-assistant-quote]";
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
    return { value: b.value, focused: document.activeElement === b, caret: [b.selectionStart, b.selectionEnd] };
  }, BOX);
}

function quoteBox(page) {
  return page.evaluate((sel) => {
    const q = document.querySelector(sel);
    const r = q.getBoundingClientRect();
    const shown = getComputedStyle(q).display !== "none" && r.width > 0 && r.height > 0;
    return { shown, left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  }, QUOTE);
}

// pick selects from `from` in one text node to the end of `to` in another,
// inside the last message of a role holding them, by script. A needle that
// ends in a blank names a text node of exactly that text.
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

// spot is the viewport point of the first or the last character of needle in
// the last answer.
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

async function draftText(page, id) {
  return page.evaluate(async (p) => (await (await fetch(p, { headers: { Accept: "application/json" } })).json()).text || "", `/assistants/${id}/draft`);
}

async function settledDraft(page, id, want) {
  const until = Date.now() + 8000;
  let text = "";
  while (Date.now() < until) {
    text = await draftText(page, id);
    if (text === want) return;
    await sleep(200);
  }
  assert(false, `the draft reads ${JSON.stringify(text)}, want ${JSON.stringify(want)}`);
}

async function quoteChecks({ page, run, mobilePage, helpers }) {
  const { openAssistant, useClaude, newConversation, idle, postForm } = helpers;
  let id = "";

  await run("a mouse selection inside a message offers Quote beside its end once the mouse lets go, and Quote puts it under the draft", async () => {
    await openAssistant(page);
    await useClaude(page);
    id = await newConversation(page);
    await page.fill(BOX, ["ECHO_ANSWER", ...LINES].join("\n"));
    await page.keyboard.press("Enter");
    await page.waitForFunction((sel) => [...document.querySelectorAll(sel)].pop()?.dataset.state === "complete", ANSWER, { timeout: 30000 });
    await idle(page);
    await page.fill(BOX, "draft words");
    await settledDraft(page, id, "draft words");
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
    assert(dx < 40 && dy < 40, `Quote stands ${Math.round(dx)}px aside and ${Math.round(dy)}px off the selection's end`);
    await page.click(QUOTE);
    const want = "draft words\n\n> paragraph with a link to docs\n\n";
    const st = await box(page);
    assert(st.value === want, `the box holds ${JSON.stringify(st.value)}`);
    assert(st.focused && st.caret[0] === want.length && st.caret[1] === want.length, `the caret stands at ${st.caret}, focused ${st.focused}`);
    assert(!(await quoteBox(page)).shown, "Quote stays after it quoted");
    assert(await page.evaluate(() => getSelection().isCollapsed), "the selection stays after the quote");
    await settledDraft(page, id, want);
    return `Quote ${Math.round(dx)}px beside the end, the box and the draft read the draft, the quote, an empty line and the caret`;
  });

  await run("several quotes add up in order, a list keeps its bullets and numbers, code its indentation", async () => {
    assert(id, "the first quote check did not run");
    await page.evaluate(() => document.querySelector("dc-assistant [data-assistant-input]").blur());
    const listed = await pick(page, "item ", "second step");
    assert(listed.startsWith("item two"), `the list selection reads ${JSON.stringify(listed)}`);
    await sleep(200);
    await page.click(QUOTE);
    await pick(page, "--oneline", "indented line");
    await sleep(200);
    await page.click(QUOTE);
    const want = "draft words\n\n> paragraph with a link to docs\n\n> - item two\n> 1. first step\n> 2. second step\n\n> --oneline\n>   indented line\n\n";
    const st = await box(page);
    assert(st.value === want, `the box holds ${JSON.stringify(st.value)}`);
    assert(st.focused && st.caret[0] === want.length, `the caret stands at ${st.caret}`);
    return "three quotes in the order taken";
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
    await page.mouse.click(last.x + 20, last.y);
    await sleep(250);
    assert(!(await quoteBox(page)).shown, "Quote stays after the selection went");
    return "nothing over two messages, the head and the box, Quote for the triple click, gone with the selection";
  });

  await run("a sent quote shows as a quote, the bubble written first swaps for the server's without a move", async () => {
    assert(id, "the first quote check did not run");
    await page.fill(BOX, "> quoted line\n> second line\n\nMAGIC reply");
    const before = await page.locator('[data-assistant-log] [data-role="user"]').count();
    await page.keyboard.press("Enter");
    await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="user"]').length > n, before);
    const read = () => page.evaluate(() => {
      const node = [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].pop();
      window.quoteWritten = window.quoteWritten || node;
      const text = node.querySelector("[data-assistant-text]");
      return { height: node.getBoundingClientRect().height, html: text.innerHTML, quote: text.querySelector("blockquote")?.innerText || "" };
    });
    const written = await read();
    await page.waitForFunction(() => !window.quoteWritten.isConnected, null, { timeout: 15000 });
    const served = await read();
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
  await run("on a phone a touch selection offers Quote above the composer, apart from the selection, and a tap quotes it into the focused box", async () => {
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
    const geo = await mp.evaluate(() => {
      const r = getSelection().getRangeAt(0).getBoundingClientRect();
      const foot = document.querySelector("dc-assistant [data-assistant-footer]").getBoundingClientRect();
      const end = document.querySelector("[data-chat-end]").getBoundingClientRect();
      return { sel: { top: r.top, bottom: r.bottom }, foot: foot.top, end: { left: end.left, top: end.top, bottom: end.bottom }, width: innerWidth };
    });
    assert(q.shown, "Quote does not show for a touch selection");
    assert(q.height >= 44 && Math.abs((q.left + q.right) / 2 - geo.width / 2) < 2, `Quote is ${q.height}px high at ${q.left}..${q.right}`);
    assert(q.bottom <= geo.foot && q.bottom > geo.foot - 80, `Quote ends at ${q.bottom}, the composer starts at ${geo.foot}`);
    assert(q.top > geo.sel.bottom || q.bottom < geo.sel.top, "Quote covers the selection");
    assert(q.right < geo.end.left || q.bottom < geo.end.top || q.top > geo.end.bottom, "Quote covers the jump to the end");
    await mp.touchscreen.tap((q.left + q.right) / 2, (q.top + q.bottom) / 2);
    await sleep(300);
    const st = await box(mp);
    assert(st.value === "> link to docs\n\n" && st.focused && st.caret[0] === st.value.length, `the box reads ${JSON.stringify(st)}`);
    assert(!(await quoteBox(mp)).shown, "Quote stays after the tap");
    return `Quote ${q.height}px high, centred ${Math.round(geo.foot - q.bottom)}px over the composer`;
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
    await mp.touchscreen.tap((q.left + q.right) / 2, (q.top + q.bottom) / 2);
    await sleep(300);
    const st = await box(mp);
    assert(st.value === "> streamed words\n\n", `the box reads ${JSON.stringify(st.value)}`);
    await mp.fill(BOX, "");
    return "the selection went with the redraw, Quote stayed and quoted it";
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
