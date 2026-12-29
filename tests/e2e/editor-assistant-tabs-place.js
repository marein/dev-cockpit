const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: editor-assistant-tabs.js runs these on the thread
// earlierChecks built. placeChecks covers an assistant tab keeping its place
// while another tab of its group stands in front, on the desktop and on a
// phone: a tab the editor brings back on a reload stands at the end from its
// first frame (chromium, fourfold CPU throttle; its surface goes in once its
// element is loaded, before that it stood at its top), a reader at the end
// comes back at the end and follows the next
// answer, a reader up in history comes back on the message they read, on
// every frame from the first, also when a turn ended behind the other tab and
// when the tab pulled itself again meanwhile (the last message dropped from
// the tab stands for a frame the stream never brought, a rename sends the
// signal it pulls on). Its scroller has no box there, which once read as
// standing at the end. And sends in a row with Enter in a desktop tab, a turn
// plus queued ones, keep the follower at the end on every frame, ten runs,
// under a fourfold CPU throttle (chromium) and with every pull of a message
// held back, so the answer to a send lands while the slot its pull reserved
// is still empty and the bubble moves from above the screen into it: a move
// that changes no height, which the browser's scroll anchoring once turned
// into a scroll up.
// Frames are read the way assistant-follow.js reads them, a fresh
// ResizeObserver per animation frame, delivered after the page's own and
// before the paint. jumpCheck, on an assistant of the runner, covers the
// button that leads a reader who scrolled up back to the end.

function sampler(host) {
  const state = { on: true, frames: [] };
  window.__place = state;
  const tick = () => {
    if (!state.on) return;
    const scroller = document.querySelector(`${host} [data-assistant-scroll]`);
    if (scroller) {
      const observer = new ResizeObserver(() => {
        observer.disconnect();
        if (!scroller.isConnected || !scroller.clientHeight) return;
        const top = scroller.getBoundingClientRect().top;
        const message = [...scroller.querySelectorAll("[data-assistant-message][data-message-id]")].find((node) => node.getBoundingClientRect().bottom > top);
        const button = document.querySelector(`${host} [data-chat-end]`);
        state.frames.push({
          rest: Math.round(scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop),
          id: message?.getAttribute("data-message-id") || null,
          off: message ? Math.round(message.getBoundingClientRect().top - top) : null,
          button: !!button && !button.hidden && button.getBoundingClientRect().width > 0,
        });
      });
      observer.observe(scroller);
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

const sample = (p, host) => p.evaluate(sampler, host);
const collect = (p) => p.evaluate(() => {
  window.__place.on = false;
  return window.__place.frames;
});

async function jumpCheck({ page, run, id, hostSel, inputSel, waitAnswer, shown }) {
  await run("desktop: the jump to end button brings a reader who scrolled up back to the end", async () => {
    for (let i = 0; i < 4; i++) {
      await page.fill(inputSel(id), `MAGIC filler ${i}\n` + "line\n".repeat(10));
      await page.keyboard.press("Enter");
      await waitAnswer(page, id, "AIRPORT");
      await sleep(400);
    }
    // A real wheel, the answers still come in: the page hears of a scroll set
    // by a script only a frame later, and an answer that ends in between
    // brings the thread back to its end.
    await page.hover(`${hostSel(id)} [data-assistant-scroll]`);
    await page.mouse.wheel(0, -20000);
    await page.waitForFunction((s) => { const b = document.querySelector(`${s} [data-chat-end]`); return b && !b.hidden && b.getBoundingClientRect().width > 0 && document.querySelector(`${s} [data-assistant-scroll]`).scrollTop === 0; }, hostSel(id), { timeout: 5000 });
    await page.click(`${hostSel(id)} [data-chat-end]`);
    await page.waitForFunction((s) => { const e = document.querySelector(`${s} [data-assistant-scroll]`); return e.scrollHeight - e.clientHeight - e.scrollTop <= 4; }, hostSel(id), { timeout: 5000 });
    assert(!(await shown(page, `${hostSel(id)} [data-chat-end]`)), "the jump button stayed after the jump");
  });
}

async function placeChecks({ browser, engine, bag, page, run, h, id }) {
  if (!id) return;
  const host = h.hostSel(id);
  const tab = `//assistant/${id}`;
  const idle = async (p) => {
    for (let t = 0; t < 40000; t += 300) {
      const html = await p.evaluate(async (u) => (await fetch(u)).text(), `/assistants/${id}`);
      if (!/<dc-assistant\b[^>]*\srunning[\s>]/.test(html) && !/data-state="queued"/.test(html)) return;
      await sleep(300);
    }
    throw new Error(`the assistant ${id} never finished its turns`);
  };
  const opened = async (p, phone, open) => {
    await h.openEditor(p);
    await p.evaluate(({ project, open, tab }) => localStorage.setItem(`dc-editor-tabs:${project}`, JSON.stringify({ open, active: tab })), { project: h.project, open, tab });
    await p.reload({ waitUntil: "domcontentloaded" });
    await h.ready(p, id);
    if (phone && await p.evaluate(() => { const b = document.querySelector("[data-editor-backdrop]"); return !!b && b.getBoundingClientRect().width > 0 && getComputedStyle(b).display !== "none"; })) {
      await p.tap("[data-editor-backdrop]", { position: { x: 370, y: 400 } });
    }
    await sleep(800);
  };
  const place = (p) => p.evaluate((s) => {
    const scroller = document.querySelector(`${s} [data-assistant-scroll]`);
    const top = scroller.getBoundingClientRect().top;
    const message = [...scroller.querySelectorAll("[data-assistant-message][data-message-id]")].find((node) => node.getBoundingClientRect().bottom > top);
    const button = document.querySelector(`${s} [data-chat-end]`);
    return {
      rest: Math.round(scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop),
      id: message?.getAttribute("data-message-id") || null,
      off: message ? Math.round(message.getBoundingClientRect().top - top) : null,
      button: !!button && !button.hidden,
    };
  }, host);

  for (const form of ["desktop", "phone"]) {
    if (engine === "chromium") await run(`${form}: an assistant tab the editor brings back on a reload stands at the end of its thread on every frame from the first, under a fourfold CPU throttle`, async () => {
      const phone = form === "phone";
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...(phone ? { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } } : { viewport: { width: 1440, height: 900 } }) });
      const p = await ctx.newPage();
      L.wirePage(p, bag);
      try {
        await L.login(p);
        await h.openEditor(p);
        await p.evaluate(({ project, open, tab }) => localStorage.setItem(`dc-editor-tabs:${project}`, JSON.stringify({ open, active: tab })), { project: h.project, open: ["notes.txt", { type: "assistant", id }], tab });
        await p.addInitScript(sampler, host);
        const cdp = await ctx.newCDPSession(p);
        await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
        await p.reload({ waitUntil: "domcontentloaded" });
        await h.ready(p, id);
        await sleep(1200);
        const frames = await collect(p);
        const off = frames.filter((f) => f.rest > 2);
        assert(frames.length > 3 && !off.length, `${off.length} of ${frames.length} frames of the restored tab stood off the end: ${JSON.stringify(off.slice(0, 4))}`);
        return `${frames.length} frames at the end`;
      } finally {
        await ctx.close();
      }
    });

    await run(`${form}: an assistant tab behind another tab of its group keeps its place, a reader at the end comes back at the end and follows, one up in history on the same message on every frame, also after a turn and a pull behind the other tab`, async () => {
      const phone = form === "phone";
      const ctx = phone ? await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: engine === "chromium", viewport: { width: 390, height: 844 } }) : null;
      const p = phone ? await ctx.newPage() : page;
      if (phone) {
        L.wirePage(p, bag);
        await L.login(p);
      }
      const to = async (path) => {
        const sel = `.editor-tab[data-path="${path}"]`;
        if (phone) await p.tap(sel);
        else await p.click(sel);
        await sleep(400);
      };
      try {
        await opened(p, phone, ["notes.txt", { type: "assistant", id }]);
        const start = await place(p);
        assert(start.rest <= 2 && !start.button, `the tab opened at ${JSON.stringify(start)}, want its end`);

        await to("notes.txt");
        assert((await h.postAs(p, `/assistants/${id}`, { form: "message", message: `MAGIC behind the file ${form}` })).ok, "sending behind the file failed");
        await sleep(300);
        await idle(p);
        await sleep(600);
        await sample(p, host);
        await to(tab);
        await sleep(1200);
        let frames = await collect(p);
        let off = frames.filter((f) => f.rest > 2 || f.button);
        assert(frames.length > 20 && !off.length, `${off.length} of ${frames.length} frames back from the file stood off the end: ${JSON.stringify(off.slice(0, 4))}`);
        assert((await h.postAs(p, `/assistants/${id}`, { form: "message", message: `MAGIC in front ${form}` })).ok, "sending in front failed");
        await sleep(300);
        await idle(p);
        await sleep(1200);
        const followed = await place(p);
        assert(followed.rest <= 2 && !followed.button, `the next answer left the tab at ${JSON.stringify(followed)}, want it followed`);

        await p.evaluate((s) => { const e = document.querySelector(`${s} [data-assistant-scroll]`); e.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true })); e.scrollTop = Math.round((e.scrollHeight - e.clientHeight) * 0.4); }, host);
        await sleep(800);
        const read = await place(p);
        assert(read.id && read.rest > 200 && read.button, `scrolling up stood at ${JSON.stringify(read)}`);
        await to("notes.txt");
        assert((await h.postAs(p, `/assistants/${id}`, { form: "message", message: `MAGIC behind the file, read up ${form}` })).ok, "sending behind the file failed");
        await sleep(300);
        await idle(p);
        await sleep(600);
        await sample(p, host);
        await to(tab);
        await sleep(1200);
        frames = await collect(p);
        off = frames.filter((f) => f.id !== read.id || Math.abs(f.off - read.off) > 2);
        assert(frames.length > 20 && !off.length, `${off.length} of ${frames.length} frames back from the file had the message read off ${read.off}px after a turn: ${JSON.stringify(off.slice(0, 4))}`);

        await to("notes.txt");
        const dropped = await p.evaluate((s) => {
          const all = document.querySelectorAll(`${s} [data-assistant-log] > [data-assistant-message][data-message-id]`);
          const last = all[all.length - 1];
          last.remove();
          return last.getAttribute("data-message-id");
        }, host);
        assert((await h.postAs(p, `/assistants/${id}`, { form: "rename", title: `gamma-${form}` })).ok, "renaming the assistant failed");
        await sleep(1500);
        assert(!(await p.$(`${host} [data-message-id="${dropped}"]`)), "the tab pulled itself and swapped while the file stood in front");
        await sample(p, host);
        await to(tab);
        await p.waitForSelector(`${host} [data-message-id="${dropped}"]`, { state: "attached", timeout: 10000 });
        await sleep(1200);
        frames = await collect(p);
        off = frames.filter((f) => f.id !== read.id || Math.abs(f.off - read.off) > 2);
        assert(frames.length > 20 && !off.length, `${off.length} of ${frames.length} frames back from the file had the message read off ${read.off}px after a pull: ${JSON.stringify(off.slice(0, 4))}`);
        const after = await place(p);
        assert(after.button, "the jump to end button went away though the reader stands up in history");
        return `back at the end on ${frames.length} frames and followed, up in history the message stood at ${read.off}px on every frame after a turn and a pull`;
      } finally {
        if (ctx) await ctx.close();
      }
    });
  }

  await run(`desktop: sends in a row with Enter in an assistant tab, a turn plus queued ones, stay at the end on every frame, ten runs${engine === "chromium" ? " under a fourfold CPU throttle" : ""} with the pulls of the messages held back`, async () => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1440, height: 900 } });
    const p = await ctx.newPage();
    L.wirePage(p, bag);
    try {
      await L.login(p);
      await opened(p, false, [{ type: "assistant", id }]);
      await p.route((url) => url.pathname.startsWith(`/assistants/${id}/messages/`), async (route) => {
        await sleep(500);
        await route.continue().catch(() => {});
      });
      if (engine === "chromium") {
        const cdp = await ctx.newCDPSession(p);
        await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 });
      }
      const runs = [];
      for (let r = 0; r < 10; r += 1) {
        await p.click(`${host} [data-assistant-input]`);
        await sample(p, host);
        await p.keyboard.type(`ECHO_ANSWER run ${r}\n- one\n- two\n- three\n- four\n- five\n- six`);
        await p.keyboard.press("Enter");
        await sleep(500);
        await idle(p);
        await sleep(1500);
        const frames = await collect(p);
        const off = frames.filter((f) => f.rest > 2 || f.button);
        runs.push(`${off.length}/${frames.length}`);
        assert(frames.length > 20 && !off.length, `run ${r + 1}: ${off.length} of ${frames.length} frames stood off the end: ${JSON.stringify(off.slice(0, 4))}`);
      }
      return `ten runs of seven sends at the end on every frame (${runs.join(" ")})`;
    } finally {
      await ctx.close();
    }
  });
}

module.exports = { jumpCheck, placeChecks };
