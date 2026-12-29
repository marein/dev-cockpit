const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: assistant-stress.js runs these before its seeded
// runs, on its thread of 2000 messages. Each check plays one bug a seeded run
// found, without chance, with the batches at full speed but the one it holds
// back.
//
// - A finger on the room under the thread while Jump to the end brings the
//   last messages: the room goes with the batch, so the finger lifts off a
//   node that left the page and nothing of that reaches the scroller. The
//   follower hears it all the same. A jerk of the wheel that leaves the reader
//   at the end then holds the page for a moment and no longer, and a message
//   from elsewhere is followed (seeds 3006 and 70082742, guest phone).
// - The reader's own message from far up: the tap on Send brings the thread's
//   last messages, and the send waits for the same ones. It asks for them
//   once, also when the reader opens another message before they arrived and
//   the surface that asked is gone, and once when they fail, with one error
//   and the words still in the box (seed 71660875, owner phone).
// - Jump to the end after the last messages failed: the button is gone once it
//   was pressed, so the press has to ask for them again, or the reader stands in
//   the empty room (seen beside seed 26822500, every surface).
//
// Another one plays on the thread of assistant-follow.js, which has tall
// messages right above its last ones (assistant-follow-drawn.js): messages a
// fresh page brought undrawn grew to their real height above a reader on the
// way back up from a jump to the end (seed 73806472, owner desktop).

const idOf = (index) => index.toString(16).padStart(16, "0");

async function reproChecks({ run, h }) {
  const { fx } = h;
  const phones = h.surfaces.filter((v) => v.form === "phone");

  for (const v of phones) {
    await run(`${v.name}: a finger that lifts off the room under the thread after Jump to the end replaced it is gone, the end follows a message from elsewhere`, async () => {
      const live = await h.opened(v, { address: `${v.url}#message-${idOf(700)}` });
      const { ctx, page: p, cdp } = live;
      try {
        await p.route((url) => url.pathname === `${v.path}/messages` && !url.search, async (route) => {
          await sleep(1500);
          await route.continue().catch(() => {});
        });
        await p.locator(`${v.host} [data-chat-end]`).tap();
        await sleep(300);
        const at = await p.evaluate(({ host, scroll }) => {
          const s = document.querySelector(host).querySelector(scroll);
          const box = s.getBoundingClientRect();
          const point = { x: Math.round(box.left + box.width / 2), y: Math.round(box.top + box.height / 2) };
          window.__touched = document.elementFromPoint(point.x, point.y);
          return window.__touched?.matches("[data-assistant-later-space]") ? point : null;
        }, { host: v.host, scroll: v.scroll });
        assert(at, "the room under the thread does not stand under the finger, the check says nothing");
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [at] });
        await p.waitForFunction(() => !window.__touched.isConnected, null, { timeout: 10000 });
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        const there = await h.until(async () => {
          const state = await h.read(live);
          return { ok: !!state && !state.later && state.rest <= 2 && state.pinned, state };
        }, 5000);
        assert(there.ok, `Jump to the end did not land at the thread's end: ${JSON.stringify(there.state)}`);
        await sleep(400);
        await p.mouse.move(at.x, at.y);
        await p.mouse.wheel(0, -2);
        await sleep(600);
        const nudged = await h.read(live);
        assert(nudged.rest <= 4 && nudged.pinned, `a jerk of the wheel took the reader ${nudged.rest}px off the end, the check says nothing`);
        await h.postJSON(fx.control, `/assistants/${fx.id}`, { form: "message", message: `MAGIC after the finger ${Date.now().toString(36)}` });
        await sleep(300);
        await h.waitIdle(fx.control, fx.id);
        fx.all = h.threadIds(fx.id);
        const last = fx.all.at(-1);
        const end = await h.until(async () => {
          const state = await h.read(live);
          return { ok: !!state && state.last === last && state.state === "complete" && state.rest <= 2 && state.pinned, state };
        }, 8000);
        assert(end.ok, `after the finger lifted the end does not follow the message from elsewhere ${last}: ${JSON.stringify(end.state)}`);
        return `the finger lifted off a room that had left the page, then the end followed ${fx.all.length - 2000} newer messages`;
      } finally {
        await ctx.close();
      }
    });
  }

  for (const v of h.surfaces) {
    await run(`${v.name}: Jump to the end asks again for last messages that failed, once a press and never by itself`, async () => {
      const live = await h.opened(v, { address: v.lands ? `${v.url}#message-${idOf(700)}` : v.url });
      const p = live.page;
      try {
        let asked = 0;
        await p.route((url) => url.pathname === `${v.path}/messages` && !url.search, (route) => {
          asked += 1;
          return asked < 3 ? route.fulfill({ status: 500, contentType: "text/plain", body: "the last messages failed" }).catch(() => {}) : route.continue().catch(() => {});
        });
        const stands = (what, test, ms = 8000) => h.until(async () => {
          const state = await h.read(live);
          return { ok: !!state && test(state), state };
        }, ms).then((got) => assert(got.ok, `${what}: asked ${asked} times, ${JSON.stringify(got.state)}`));
        const up = async (test) => {
          for (let i = 0; i < 60 && !test(await h.read(live)); i += 1) {
            await p.evaluate(() => window.__stress.drag(-700));
            await sleep(150);
          }
          await sleep(400);
        };
        await up((state) => state?.later && !state.pinned && !state.flying);
        const button = p.locator(`${v.host} [data-chat-end]`);
        for (const press of [1, 2]) {
          await (v.form === "phone" ? button.tap() : button.click());
          await stands(`press ${press} on Jump to the end asked for nothing`, (state) => asked === press && !state.loading && state.failed.includes("later"));
          await sleep(1200);
          assert(asked === press, `the last messages failed ${press} times and were asked for ${asked} times`);
          await up((state) => !state.pinned && state.button);
          assert(asked === press, `a move up asked for the last messages, ${asked} times`);
        }
        await (v.form === "phone" ? button.tap() : button.click());
        const last = fx.all.at(-1);
        await stands("the third press did not bring the thread's end", (state) => asked === 3 && state.last === last && !state.later && state.rest <= 2 && !state.blank);
        return "two presses that failed asked once each, the third brought the end";
      } finally {
        await live.ctx.close();
      }
    });
  }

  for (const v of h.surfaces.filter((one) => one.name.startsWith("owner"))) {
    await run(`${v.name}: the reader's own message from far up asks for the thread's last messages once, also when another message is opened before they arrived, and once when they fail`, async () => {
      const words = "words that wait for the thread's end";
      const send = async (p) => {
        await p.fill(`${v.host} [data-assistant-input]`, words);
        const button = p.locator(`${v.host} [data-assistant-send]`);
        await (v.form === "phone" ? button.tap() : button.click());
      };
      const last = (url) => url.pathname === `${v.path}/messages` && !url.search;
      const held = h.threadIds(fx.id).length;
      let live = await h.opened(v, { address: `${v.url}#message-${idOf(700)}` });
      try {
        let asked = 0;
        await live.page.route(last, async (route) => {
          asked += 1;
          await sleep(1200);
          await route.continue().catch(() => {});
        });
        await send(live.page);
        await sleep(300);
        assert(asked === 1, `the send asked for the last messages ${asked} times before they arrived, the check says nothing`);
        await live.page.evaluate((address) => { Promise.resolve(window.app.navigate(address)).catch(() => {}); }, `${v.path}#message-${idOf(300)}`);
        await live.page.waitForFunction((id) => window.location.hash === `#message-${id}`, idOf(300), { timeout: 10000 });
        await sleep(2500);
        assert(asked === 1, `after the reader opened another message the page asked for the last messages ${asked} times`);
        await live.ctx.close();
        live = await h.opened(v, { address: `${v.url}?n=1#message-${idOf(700)}` });
        asked = 0;
        await live.page.route(last, (route) => {
          asked += 1;
          return route.fulfill({ status: 500, contentType: "text/plain", body: "the last messages failed" }).catch(() => {});
        });
        await send(live.page);
        await sleep(2000);
        const after = await live.page.evaluate((host) => ({
          box: document.querySelector(`${host} [data-assistant-input]`).value,
          errors: [...document.querySelectorAll("[data-dc-toasts] .toast")].filter((toast) => toast.getBoundingClientRect().height > 0).length,
        }), v.host);
        assert(asked === 1 && after.errors === 1 && after.box === words, `the last messages failed: asked ${asked} times, ${after.errors} errors shown, the box holds ${JSON.stringify(after.box)}`);
        assert(h.threadIds(fx.id).length === held, "a message went out although the thread's end never came");
        return "asked once with the surface gone, once with one error and the words kept when they failed";
      } finally {
        await live.ctx.close();
        await h.postJSON(fx.control, `/assistants/${fx.id}`, { form: "draft", message: "" });
      }
    });
  }
}

module.exports = { reproChecks };
