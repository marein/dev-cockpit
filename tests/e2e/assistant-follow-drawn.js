const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: assistant-follow-paging.js runs this on its
// thread, on the owner's page and on a guest's (Chromium, a desktop).
//
// A page that holds more than its last messages, a notification's address
// (?from=<id>#message-<id>), stands on the message it names with those under
// it never drawn: content-visibility skips them at a guessed height. A reader
// who jumps to the end and scrolls back up would see each one grow to its
// real height above them. A browser that anchors hides that, iOS does not.
// The page draws what it brought once, so the height above the message read
// stays what it was on every frame of the way up (stress seed 73806472, owner
// desktop). The check reads, on every frame, how far the message read on the
// frame before moved in the scroller's content.

const watch = (page, v) => page.evaluate(({ scroll, log }) => {
  const w = (window.__drawn = { shift: 0, frames: 0, place: null, on: true });
  const tick = () => {
    if (!w.on) return;
    const s = document.querySelector(scroll);
    const top = s.getBoundingClientRect().top;
    const at = (node) => node.getBoundingClientRect().top - top + s.scrollTop;
    const held = [...s.querySelector(log).children];
    const before = w.place && held.find((node) => node.dataset.messageId === w.place.id);
    if (before) {
      w.frames += 1;
      w.shift = Math.max(w.shift, Math.abs(at(before) - w.place.at));
    }
    const read = held.find((node) => node.getBoundingClientRect().bottom > top + 1);
    w.place = read ? { id: read.dataset.messageId, at: at(read) } : null;
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}, { scroll: v.scroll, log: v.log });

async function drawnChecks({ browser, engine, bag, run, forms, h, fx, surfaces }) {
  if (engine !== "chromium") return;
  const desktop = forms.find(([form]) => form === "desktop")[1];
  for (const v of surfaces) {
    const who = v.who === "owner" ? "" : "guest ";
    await run(`${who}desktop: after a notification's address and Jump to the end, the way back up through the messages between leaves the height above the message read as it was on every frame`, async () => {
      const live = await h.opened(browser, engine, bag, desktop, v.options);
      const p = live.page;
      try {
        const from = fx.ids[fx.ids.length - 80];
        await h.landed(p, `${v.url}?from=${from}#message-${from}`, v.ready);
        const held = await p.$$eval(`${v.log} > [data-assistant-message]`, (nodes) => nodes.length);
        assert(held >= 80, `the page holds ${held} messages from the one its address names, the check says nothing`);
        await p.click("[data-chat-end]");
        await p.waitForFunction((scroll) => {
          const s = document.querySelector(scroll);
          return s.scrollHeight - s.scrollTop - s.clientHeight <= 2;
        }, v.scroll, { timeout: 5000 });
        await sleep(400);
        const start = await p.$eval(v.scroll, (s) => s.scrollTop);
        await watch(p, v);
        const at = await p.$eval(v.scroll, (s) => {
          const box = s.getBoundingClientRect();
          return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
        });
        await p.mouse.move(at.x, at.y);
        for (let i = 0; i < 12; i += 1) {
          await p.mouse.wheel(0, -500);
          await sleep(150);
        }
        await sleep(600);
        const read = await p.evaluate(() => {
          window.__drawn.on = false;
          return window.__drawn;
        });
        const went = start - (await p.$eval(v.scroll, (s) => s.scrollTop));
        const tall = await p.$$eval(`${v.log} > [data-assistant-message]`, (nodes) => nodes.filter((node) => node.getBoundingClientRect().height > 600 && node.getBoundingClientRect().bottom > 0).length);
        assert(read.frames > 20 && tall > 0, `the way up took ${read.frames} frames past ${tall} tall messages, the check says nothing`);
        assert(read.shift <= 2, `the height above the message read changed by up to ${Math.round(read.shift)}px on the way up`);
        assert(went > 3000, `the wheel took the reader ${went}px up only, the check says nothing`);
        return `${went}px up over ${read.frames} frames, the height above the message read within ${Math.round(read.shift * 10) / 10}px`;
      } finally {
        await live.ctx.close();
      }
    });
  }
}

module.exports = { drawnChecks };
