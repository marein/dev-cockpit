const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: editor-assistant-tabs.js runs these in its project's
// editor. earlierChecks covers the earlier messages of an assistant tab, on
// the desktop and on a phone: a move up to the thread's first message, with
// the room over it in view, brings the batch before it in place as on the
// page, behind the line Loading earlier messages while it is on its way, and the tab keeps pulling its own address
// (page-url) from its window. The message read at the top stays where it
// stood on every frame from the move on, and after it the tab follows its end
// through a sent message and its answer with the batch still above. The
// thread is an assistant of its own, longer than the window, built with the
// fake claude's MAGIC, and earlierChecks hands its id on to placeChecks.

async function earlierChecks({ browser, engine, bag, page, run, h }) {
  let id = "";
  const idle = async () => {
    for (let t = 0; t < 40000; t += 300) {
      const html = await page.evaluate(async (u) => (await fetch(u)).text(), `/assistants/${id}`);
      if (!/<dc-assistant\b[^>]*\srunning[\s>]/.test(html)) return;
      await sleep(300);
    }
    throw new Error(`the assistant ${id} never finished its turn`);
  };
  await run("the owner builds a thread longer than the window for an assistant tab", async () => {
    id = await h.newAssistant(`gamma-${Date.now().toString(36).slice(-5)}`);
    for (let i = 0; i < 12; i += 1) {
      const res = await h.postAs(page, `/assistants/${id}`, { form: "message", message: `MAGIC earlier ${i}\n${"a line that takes some room\n".repeat(4)}` });
      assert(res.ok, `sending turn ${i} answered ${res.status}`);
      await sleep(300);
      await idle();
    }
  });
  if (!id) return "";
  const host = h.hostSel(id);
  const opened = async (p, phone) => {
    await h.openEditor(p);
    await p.evaluate(({ project, id }) => localStorage.setItem(`dc-editor-tabs:${project}`, JSON.stringify({ open: [{ type: "assistant", id }], active: `//assistant/${id}` })), { project: h.project, id });
    await p.reload({ waitUntil: "domcontentloaded" });
    await h.ready(p, id);
    if (phone && await p.evaluate(() => { const b = document.querySelector("[data-editor-backdrop]"); return !!b && b.getBoundingClientRect().width > 0 && getComputedStyle(b).display !== "none"; })) {
      await p.tap("[data-editor-backdrop]", { position: { x: 370, y: 400 } });
    }
    await sleep(800);
  };

  for (const form of ["desktop", "phone"]) {
    await run(`${form}: a move up in an assistant tab brings the earlier messages in place behind their hint, the message read at the top stays where it stood on every frame, and the tab follows its end after it with them kept`, async () => {
      const phone = form === "phone";
      const ctx = phone ? await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: engine === "chromium", viewport: { width: 390, height: 844 } }) : null;
      const p = phone ? await ctx.newPage() : page;
      if (phone) {
        L.wirePage(p, bag);
        await L.login(p);
      }
      const batch = (url) => url.pathname === `/assistants/${id}/messages`;
      let asked = 0;
      await p.route(batch, async (route) => {
        asked += 1;
        await sleep(1500);
        await route.continue().catch(() => {});
      });
      try {
        await opened(p, phone);
        const before = await p.$$eval(`${host} [data-assistant-log] > [data-assistant-message]`, (n) => n.length);
        assert(before === 20 && !asked, `the tab holds ${before} messages and asked for ${asked} batches, want the window of 20 alone`);
        await p.evaluate((s) => {
          const e = document.querySelector(`${s} [data-assistant-scroll]`);
          e.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true }));
          e.scrollTop -= e.getBoundingClientRect().top - e.querySelector("[data-assistant-log]").getBoundingClientRect().top + 60;
        }, host);
        await sleep(600);
        const hint = await p.evaluate((s) => {
          const line = document.querySelector(`${s} [data-assistant-earlier]:not([hidden])`);
          const text = line?.querySelector("[data-assistant-earlier-hint]");
          return text && { shows: getComputedStyle(text).visibility === "visible" && text.getBoundingClientRect().height > 0, text: text.textContent.trim(), pressable: [...line.querySelectorAll("a, button")].filter((b) => b.getBoundingClientRect().height > 0).length };
        }, host);
        assert(hint && hint.shows && hint.text === "Loading earlier messages" && !hint.pressable && asked === 1, `while the batch is on its way the tab's line reads ${JSON.stringify(hint)}, asked ${asked}`);
        const anchor = await p.evaluate((s) => {
          const scroller = document.querySelector(`${s} [data-assistant-scroll]`);
          const top = scroller.getBoundingClientRect().top;
          const m = [...scroller.querySelectorAll("[data-assistant-message][data-message-id]")].find((n) => n.getBoundingClientRect().bottom > top);
          const at = Math.round(m.getBoundingClientRect().top);
          const frames = [];
          window.__earlier = frames;
          const tick = () => {
            const node = document.querySelector(`${s} [data-message-id="${m.dataset.messageId}"]`);
            frames.push(node ? Math.round(node.getBoundingClientRect().top) : null);
            if (frames.length < 90) requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
          return { id: m.dataset.messageId, at };
        }, host);
        await p.waitForFunction(({ s, n }) => document.querySelectorAll(`${s} [data-assistant-log] > [data-assistant-message]`).length > n, { s: host, n: before }, { timeout: 15000 });
        await p.waitForFunction(() => window.__earlier.length >= 90, null, { timeout: 15000 });
        const frames = await p.evaluate(() => window.__earlier);
        const off = frames.filter((y) => y === null || Math.abs(y - anchor.at) > 2);
        assert(!off.length, `${off.length} of ${frames.length} frames had the message off ${anchor.at}px: ${JSON.stringify(off.slice(0, 6))}`);
        const after = await p.evaluate((s) => ({
          url: document.querySelector(s).getAttribute("page-url"),
          count: document.querySelectorAll(`${s} [data-assistant-log] > [data-assistant-message]`).length,
          line: !!document.querySelector(`${s} [data-assistant-earlier]:not([hidden])`),
        }), host);
        assert(after.url === `/assistants/${id}/tab` && after.count > 20 && !after.line && asked === 1, `the tab after the batch reads ${JSON.stringify(after)}, asked ${asked}`);
        await p.unroute(batch);
        if (phone) await p.tap(`${host} [data-chat-end]`);
        else await p.click(`${host} [data-chat-end]`);
        await p.waitForFunction((s) => { const e = document.querySelector(`${s} [data-assistant-scroll]`); return e.scrollHeight - e.clientHeight - e.scrollTop <= 4; }, host, { timeout: 5000 });
        if (phone) await p.tap(`${host} [data-assistant-input]`);
        else await p.click(`${host} [data-assistant-input]`);
        await p.keyboard.type(`MAGIC after ${form}`);
        if (phone) await p.tap(`${host} [data-assistant-send]`);
        else await p.keyboard.press("Enter");
        await p.waitForFunction(({ s, n }) => document.querySelectorAll(`${s} [data-assistant-log] > [data-assistant-message]`).length >= n, { s: host, n: after.count + 2 }, { timeout: 30000 });
        await idle();
        await sleep(1200);
        const end = await p.evaluate((s) => {
          const e = document.querySelector(`${s} [data-assistant-scroll]`);
          return { rest: Math.round(e.scrollHeight - e.clientHeight - e.scrollTop), count: document.querySelectorAll(`${s} [data-assistant-log] > [data-assistant-message]`).length, url: document.querySelector(s).getAttribute("page-url") };
        }, host);
        assert(end.rest <= 4 && end.count >= after.count + 2 && end.url === `/assistants/${id}/tab`, `after the answer the tab reads ${JSON.stringify(end)}, want the end with the earlier messages kept`);
        return `the message stood at ${anchor.at}px on ${frames.length} frames, ${after.count} messages, then ${end.count} at the end`;
      } finally {
        if (ctx) await ctx.close();
      }
    });
  }
  return id;
}

module.exports = { earlierChecks };
