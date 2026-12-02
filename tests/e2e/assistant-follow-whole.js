const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: assistant-follow.js runs these on its thread, which
// is longer than the window by then, loaded from its first message on the
// owner's page (?from=<first>). wholeChecks covers what content-visibility
// does there: every message but the last 20 skips its layout and its paint
// while it stands off screen and keeps the size it was last drawn at, the last
// 20 always draw, so a load stands at the true end from its first frame. A
// swap from the server renders the window afresh, without a size drawn, and
// the page hands each the size it stood at, the messages above it come along
// as they stand: a reader among the earliest messages stays in place on every
// frame. What a message skips is read through checkVisibility's
// contentVisibilityAuto, which that check trusts in Chromium alone.

const LOG = "[data-assistant-log] > [data-assistant-message]";

async function wholeChecks({ browser, engine, bag, page, run, forms, ownerURL, h }) {
  const whole = `${ownerURL}?from=${(await h.threadIDs(page, ownerURL))[0]}`;
  for (const [form, options] of forms) {
    if (engine === "chromium") await run(`${form}: a thread loaded from its first message draws its last 20 messages and what stands near the screen, the others at the size they were last drawn at`, async () => {
      const { ctx, page: p } = await h.opened(browser, engine, bag, options);
      try {
        const list = await h.landed(p, whole, h.READY.owner);
        h.off(list, (f) => f.rest <= 2, "stood off the end");
        const read = () => p.$$eval(LOG, (nodes) => nodes.map((n) => ({
          skips: getComputedStyle(n).contentVisibility,
          size: getComputedStyle(n).containIntrinsicBlockSize,
          drawn: n.firstElementChild.checkVisibility({ contentVisibilityAuto: true }),
          height: Math.round(n.getBoundingClientRect().height * 10) / 10,
        })));
        const all = await read();
        assert(all.length > 24, `the thread holds ${all.length} messages, too few to leave any off the last 20`);
        const earlier = all.slice(0, -20);
        const last = all.slice(-20);
        assert(earlier.every((m) => m.skips === "auto") && last.every((m) => m.skips === "visible"), `want content-visibility auto before the last 20 and visible on them: ${JSON.stringify(all.map((m) => m.skips))}`);
        assert(all.every((m) => m.size.startsWith("auto")), `want every message to keep the size it was drawn at: ${JSON.stringify(all.map((m) => m.size))}`);
        assert(!all[0].drawn && last.every((m) => m.drawn), `want the first message skipped at the end and the last 20 drawn: ${JSON.stringify(all.map((m) => m.drawn))}`);
        await p.$eval("[data-assistant-scroll]", (s) => { s.scrollTop = 0; });
        await sleep(600);
        const top = await read();
        assert(top[0].drawn, "the first message did not draw once it stood on screen");
        await p.$eval("[data-assistant-scroll]", (s) => { s.scrollTop = s.scrollHeight; });
        await sleep(600);
        const back = await read();
        assert(!back[0].drawn && back[0].height === top[0].height, `want the first message skipped again at the size it was drawn at, ${top[0].height}px, got ${back[0].height}px drawn ${back[0].drawn}`);
        return `${earlier.length} messages skip off screen, the first at its drawn ${top[0].height}px, ${list.length} frames at the end`;
      } finally {
        await ctx.close();
      }
    });

    await run(`${form}: a swap of a thread loaded from its first message keeps a reader among its earliest messages in place on every frame`, async () => {
      const opening = await h.opened(browser, engine, bag, options);
      const { ctx, page: p } = opening;
      try {
        await h.landed(p, whole, h.READY.owner);
        await p.$eval("[data-assistant-scroll]", (s) => {
          const third = s.querySelectorAll("[data-assistant-log] > [data-assistant-message]")[2];
          s.scrollTop += third.getBoundingClientRect().top - s.getBoundingClientRect().top - 40;
        });
        await h.move(opening, form, -60);
        await h.still(p);
        const anchor = await p.evaluate(() => {
          const s = document.querySelector("[data-assistant-scroll]");
          const top = s.getBoundingClientRect().top;
          const nodes = [...s.querySelectorAll("[data-assistant-log] > [data-assistant-message]")];
          const m = nodes.find((n) => n.getBoundingClientRect().bottom > top);
          return { id: m.dataset.messageId, screen: Math.round(m.getBoundingClientRect().top), index: nodes.indexOf(m), skipped: nodes.length - 20 };
        });
        assert(anchor.index < anchor.skipped, `the reader stands on message ${anchor.index}, not among the ${anchor.skipped} that skip`);
        const old = await p.evaluateHandle(() => document.querySelector("dc-assistant"));
        await p.evaluate((id) => { window.__follow.probe = id; window.__follow.frames.splice(0); window.__follow.on = true; }, anchor.id);
        await p.evaluate(() => {
          const surface = document.querySelector("dc-assistant");
          surface.setAttribute("blocked", "");
          return surface.syncFromServer();
        });
        await p.waitForFunction((o) => document.querySelector("dc-assistant") !== o && document.querySelector("dc-assistant[ready]"), old, { timeout: 15000 });
        await sleep(900);
        const list = (await h.frames(p)).filter((f) => f.surface > 1 && f.screen !== null);
        assert(list.length > 3, `only ${list.length} frames of the swapped surface`);
        h.off(list, (f) => Math.abs(f.screen - anchor.screen) <= 2, `moved message ${anchor.index} off ${anchor.screen}px`);
        return `${list.length} frames kept message ${anchor.index} at ${anchor.screen}px`;
      } finally {
        await ctx.close();
      }
    });
  }
}

module.exports = { wholeChecks };
