const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-follow.js runs these on a thread of their
// own, three batches long, whose first messages are an answered question and a
// picture and a clip, on the owner's page and on a guest's of a link to it
// (dc-share-chat), which pages under the link's address. pagingChecks covers
// Show earlier messages paging back:
// each press brings the 50 messages before the first one shown in place, the
// count counts down and the button goes at the first message, the message read
// at the top stands still on every frame and every load is quick. A batch
// stands at its real heights from its first frame: nothing above the reader
// grows after it, so the scroller holds its offset and an engine without
// scroll anchoring has nothing to make up for. A sync after
// a new message pulls the page from its window alone, keeps every loaded batch
// and the reading place on every frame. A full load of a message's address
// above the window, and of the old whole thread's address ?all=1, lands on it
// with what lies between and nothing older (the guest never had ?all=1), also
// for one right above the window, whose messages stand in view and would hold
// still while those between grow to their real heights. An address that names
// the message in its query too (?from=<id>#message-<id>, a notification's)
// stands on it from the first frame with no message on screen undrawn and asks
// for no batch, also while its parse stalls a few messages below it, a plain
// load stands at the end while its parse stalls in the window, and one of a
// message the thread does not hold, unknown or another assistant's, stands at
// the end on every frame with no request refused and nothing in the console. A
// loaded batch shows its question
// answered with the pick, its picture and its clip, which plays (Chromium,
// whose MediaRecorder made it). On a phone at full speed a tap right after the
// finger brought the button keeps the message read at the top (Chromium).

const EARLIER = "[data-assistant-earlier-url]";
const ASK = ["ECHO_ANSWER", "Pick one first.", "", "```ask", "Which one ships?", "- This one", "- That one", "```", ""].join("\n");
// The messages right above the window stand far taller than the size a
// message off screen guesses and the window's own are short, so a batch drawn
// at its guess would grow above the reader by more than the window is long.
const LINES = Array.from({ length: 40 }, (_, i) => `line ${i} of a message that takes room on every screen`).join("\n");

async function clip() {
  const browser = await L.launch("chromium");
  try {
    const page = await browser.newPage();
    const data = await page.evaluate(async () => {
      const canvas = document.createElement("canvas");
      canvas.width = 320;
      canvas.height = 180;
      const g = canvas.getContext("2d");
      const recorder = new MediaRecorder(canvas.captureStream(30), { mimeType: "video/webm;codecs=vp8", videoBitsPerSecond: 200000 });
      const chunks = [];
      recorder.ondataavailable = (event) => chunks.push(event.data);
      const stopped = new Promise((resolve) => { recorder.onstop = resolve; });
      recorder.start();
      const t0 = performance.now();
      await new Promise((resolve) => {
        const tick = () => {
          g.fillStyle = `hsl(${(performance.now() - t0) / 3 % 360} 60% 45%)`;
          g.fillRect(0, 0, 320, 180);
          if (performance.now() - t0 < 1500) requestAnimationFrame(tick);
          else resolve();
        };
        tick();
      });
      recorder.stop();
      await stopped;
      const bytes = new Uint8Array(await new Blob(chunks).arrayBuffer());
      let s = "";
      for (const b of bytes) s += String.fromCharCode(b);
      return btoa(s);
    });
    return Buffer.from(data, "base64");
  } finally {
    await browser.close();
  }
}

// A surface is where a thread pages back: the owner's page or a guest's.
function surfaces(h, fx) {
  return [
    { who: "owner", url: fx.url, path: `/assistants/${fx.id}`, ready: h.READY.owner, log: "[data-assistant-log]", scroll: "[data-assistant-scroll]", options: {} },
    { who: "guest", url: `${fx.link}/assistants/${fx.id}`, path: `${new URL(fx.link).pathname}/assistants/${fx.id}`, ready: h.READY.guest, log: "[data-share-log]", scroll: "[data-share-scroll]", options: { owner: false } },
  ];
}

const messages = (v) => `${v.log} > [data-assistant-message]`;
const ids = (page, v) => page.$$eval(messages(v), (nodes) => nodes.map((n) => n.dataset.messageId));
const button = (page) => page.evaluate((sel) => {
  const b = document.querySelector(sel);
  if (!b) return null;
  const r = b.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && getComputedStyle(b).visibility !== "hidden" ? b.textContent.trim() : null;
}, EARLIER);
const label = (left) => `Show ${left} earlier message${left === 1 ? "" : "s"}`;

// toTop takes the reader up to the button, the way a reader scrolls: the
// follower lets go on the move up.
async function toTop(h, page, v) {
  await page.$eval(v.scroll, (s) => {
    s.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true }));
    s.scrollTop = 0;
  });
  await h.still(page);
}

// press presses Show earlier as the form does and waits for the batch.
async function press(page, form, v) {
  const before = (await ids(page, v)).length;
  if (form === "phone") await page.tap(EARLIER);
  else await page.click(EARLIER);
  await page.waitForFunction(({ sel, n }) => document.querySelectorAll(sel).length > n, { sel: messages(v), n: before }, { timeout: 15000 });
  return before;
}

async function loadAll(h, page, form, v) {
  while (await button(page)) {
    await toTop(h, page, v);
    await press(page, form, v);
    await sleep(300);
  }
}

async function pagingChecks({ browser, engine, bag, page, run, forms, ownerURL, h }) {
  const fx = {};
  await run("the owner builds a thread of three batches that starts with an answered question, a picture and a clip", async () => {
    fx.id = (await h.postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    assert(fx.id, "no assistant was made");
    fx.url = `${BASE}/assistants/${fx.id}`;
    await page.goto(fx.url, { waitUntil: "domcontentloaded" });
    await page.waitForSelector(h.READY.owner, { timeout: 20000 });
    await h.say(page, fx.id, ASK);
    fx.asked = (await h.threadIDs(page, fx.url)).at(-1);
    await h.postJSON(page, `/assistants/${fx.id}`, { form: "answers", message_id: fx.asked, "pick-0": "1" });
    await sleep(300);
    await h.waitIdle(page, fx.id);
    const files = [
      { name: `paging-${h.TAG}.png`, mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC", "base64") },
      { name: `paging-${h.TAG}.webm`, mimeType: "video/webm", buffer: await clip() },
    ];
    await page.setInputFiles("input[data-assistant-file]", files);
    await page.waitForFunction(() => document.querySelectorAll("[data-assistant-attachment-remove]").length === 2, null, { timeout: 20000 });
    await page.fill("[data-assistant-input]", `ECHO_ANSWER\nthe picture ![pic](user-upload/${files[0].name}) and [the clip](user-upload/${files[1].name})`);
    await page.click("[data-assistant-send]");
    await sleep(300);
    await h.waitIdle(page, fx.id);
    for (let i = 0; i < 36; i += 1) await h.say(page, fx.id, `MAGIC ${h.TAG} page ${i}${i >= 14 && i < 26 ? `\n${LINES}` : ""}`);
    fx.ids = await h.threadIDs(page, fx.url);
    assert(fx.ids.length > 70 && fx.ids.indexOf(fx.asked) === 1, `the thread holds ${fx.ids.length} messages, the question at ${fx.ids.indexOf(fx.asked)}`);
    return `${fx.ids.length} messages`;
  });
  if (!fx.ids) return;
  await run("the owner shares the thread of three batches on a link", async () => {
    const res = await h.postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `paging-${h.TAG}`], ["assistant", fx.id]]);
    fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    fx.linkId = (res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1] || "";
    assert(res.ok && fx.link, `making the link answered ${res.status}`);
  });

  for (const v of surfaces(h, fx)) {
    if (v.who === "guest" && !fx.link) continue;
    const who = v.who === "owner" ? "" : "guest ";
    for (const [form, options] of forms) {
      await run(`${who}${form}: Show earlier brings 50 messages at a time in place, counts down and goes at the first message, the message read at the top stands on every frame`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        try {
          await h.landed(p, v.url, v.ready);
          let left = fx.ids.length - 20;
          assert((await ids(p, v)).length === 20 && await button(p) === label(left), `the page opens with ${(await ids(p, v)).length} messages under ${await button(p)}`);
          const times = [];
          let frames = 0;
          while (left > 0) {
            await toTop(h, p, v);
            const anchor = await p.evaluate(({ sel, scroll }) => {
              const s = document.querySelector(scroll);
              const top = s.getBoundingClientRect().top;
              const m = [...s.querySelectorAll(sel)].find((n) => n.getBoundingClientRect().bottom > top);
              return { id: m.dataset.messageId, screen: Math.round(m.getBoundingClientRect().top) };
            }, { sel: messages(v), scroll: v.scroll });
            await p.evaluate((id) => { window.__follow.probe = id; window.__follow.frames.splice(0); window.__follow.on = true; }, anchor.id);
            const t0 = Date.now();
            const before = await press(p, form, v);
            times.push(Date.now() - t0);
            await sleep(900);
            const list = (await h.frames(p)).filter((f) => f.screen !== null);
            assert(list.length > 3, `only ${list.length} frames after the batch came in`);
            h.off(list, (f) => Math.abs(f.screen - anchor.screen) <= 2, `moved the message read at the top off ${anchor.screen}px`);
            const stands = list.slice(Math.max(0, list.findIndex((f) => f.height !== list[0].height)));
            const grown = stands.filter((f) => f.height !== stands[0].height || Math.abs(f.top - stands[0].top) > 1);
            assert(stands.length > 3 && !grown.length, `the thread above the reader changed on ${grown.length} of ${stands.length} frames after the batch came in: ${JSON.stringify(grown.slice(0, 3))}`);
            frames += list.length;
            const brought = Math.min(50, left);
            left -= brought;
            const now = await ids(p, v);
            assert(now.length === before + brought, `a press brought ${now.length - before} messages, want ${brought}`);
            const shown = await button(p);
            assert(left ? shown === label(left) : shown === null && !(await p.$(EARLIER)), `${left} left, the button reads ${shown}`);
          }
          assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids), "the thread does not stand whole and in order after the last batch");
          assert(Math.max(...times) < 4000, `a load took ${Math.max(...times)}ms`);
          return `${times.length} loads in ${times.join(", ")}ms to the first message, ${frames} frames still`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a sync after a new message pulls the window alone and keeps every loaded batch and the reading place on every frame`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        const pulls = [];
        try {
          await h.landed(p, v.url, v.ready);
          await loadAll(h, p, form, v);
          const loaded = await ids(p, v);
          const target = loaded[30];
          await p.evaluate(({ id, scroll }) => {
            const s = document.querySelector(scroll);
            s.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true }));
            s.scrollTop += document.getElementById(`message-${id}`).getBoundingClientRect().top - s.getBoundingClientRect().top - 120;
          }, { id: target, scroll: v.scroll });
          await h.still(p);
          const screen = await p.evaluate((id) => Math.round(document.getElementById(`message-${id}`).getBoundingClientRect().top), target);
          p.on("response", async (res) => {
            const url = new URL(res.url());
            if (res.request().method() !== "GET" || url.pathname !== v.path) return;
            const body = await res.text().catch(() => "");
            pulls.push({ query: url.search, messages: (body.match(/ data-assistant-message data-no-pe /g) || []).length });
          });
          await p.evaluate((id) => { window.__follow.probe = id; window.__follow.frames.splice(0); window.__follow.on = true; }, target);
          await h.postJSON(page, `/assistants/${fx.id}`, { form: "message", message: `MAGIC ${h.TAG} ${who}${form} sync` });
          await p.waitForFunction(({ sel, n }) => document.querySelectorAll(sel).length >= n, { sel: messages(v), n: loaded.length + 2 }, { timeout: 30000 });
          await h.waitIdle(page, fx.id);
          await sleep(1500);
          const list = (await h.frames(p)).filter((f) => f.screen !== null);
          assert(list.length > 10, `only ${list.length} frames through the sync`);
          h.off(list, (f) => Math.abs(f.screen - screen) <= 2, `moved the message read off ${screen}px`);
          const after = await ids(p, v);
          assert(JSON.stringify(after.slice(0, loaded.length)) === JSON.stringify(loaded) && after.length === loaded.length + 2, `the thread holds ${after.length} messages after the sync, want the ${loaded.length} loaded and two new`);
          assert(pulls.length && pulls.every((pull) => /^\?from=[0-9a-f]+$/.test(pull.query) && pull.messages <= 24), `the pulls read ${JSON.stringify(pulls)}`);
          fx.ids = after;
          return `${list.length} frames still, ${pulls.length} pulls of ${pulls.map((pull) => pull.messages).join(", ")} messages`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a message above the window lands by its address${v.who === "owner" ? " and by the old whole thread's address" : ""}, also right above it, with what lies between and nothing older`, async () => {
        const out = [];
        const near = ["the address of one right above the window", fx.ids.length - 24, ""];
        const addresses = v.who === "owner" ? [["its address", 12, ""], near, ["the old ?all=1 address", 3, "?all=1"]] : [["its address", 12, ""], near];
        for (const [name, at, query] of addresses) {
          const target = fx.ids[at];
          const { ctx, page: p } = await h.opened(browser, engine, bag, options, v.options);
          const batches = [];
          p.on("request", (req) => { if (new URL(req.url()).pathname === `${v.path}/messages`) batches.push(new URL(req.url()).search); });
          try {
            await p.goto(`${v.url}${query}#message-${target}`, { waitUntil: "domcontentloaded" });
            await p.waitForSelector(v.ready, { timeout: 20000 });
            await p.waitForSelector(`#message-${target}`, { state: "attached", timeout: 15000 });
            await sleep(900);
            await h.sampling(p, false);
            const list = (await h.frames(p)).filter((f) => f.probe !== null);
            assert(list.length > 3, `${name}: only ${list.length} frames held the message`);
            h.off(list, (f) => Math.abs(f.probe) <= 4, `${name}: stood off the message`);
            const url = new URL(p.url());
            assert(url.pathname === v.path && !url.search && url.hash === `#message-${target}`, `${name} ended on ${p.url()}`);
            assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(at)), `${name}: the thread holds ${(await ids(p, v)).length} messages, want the ${fx.ids.length - at} from the message on`);
            assert(batches.length === 1 && batches[0].includes(`since=${target}`), `${name}: the batches asked ${JSON.stringify(batches)}`);
            assert(await button(p) === label(at), `${name}: the button reads ${await button(p)}`);
            out.push(`${name} on ${list.length} frames`);
          } finally {
            await ctx.close();
          }
        }
        return out.join(", ");
      });

      await run(`${who}${form}: an address naming a message above the window in its query stands on it drawn from the first frame, also while its parse stalls, a plain load at the end while it stalls, an unknown or another assistant's message stands at the end quietly`, async () => {
        const out = [];
        const theirs = (await h.threadIDs(page, ownerURL))[0];
        const addresses = [["the deep one", 12], ["the one right above the window", fx.ids.length - 24], ["a plain load", -1, ""], ["an unknown one", -1, "0123456789abcdef"], ["another assistant's", -1, theirs]];
        for (const [name, at, foreign] of addresses) {
          const target = foreign ?? fx.ids[at];
          const query = foreign === undefined ? `?from=${target}` : "";
          const { ctx, page: p } = await h.opened(browser, engine, bag, options, { ...v.options, hold: true });
          if (foreign === undefined) await h.stall(p, v.path, target, 12);
          if (foreign === "") await h.stall(p, v.path, "", 10);
          const batches = [];
          const refused = [];
          const errors = [];
          p.on("request", (req) => { if (new URL(req.url()).pathname === `${v.path}/messages`) batches.push(new URL(req.url()).search); });
          const own = (address) => { try { return new URL(address).origin === new URL(BASE).origin; } catch { return false; } };
          p.on("response", (res) => { if (res.status() >= 400 && own(res.url())) refused.push(`${res.status()} ${new URL(res.url()).pathname}`); });
          p.on("console", (m) => { if (m.type() === "error" && own(m.location()?.url || p.url())) errors.push(m.text()); });
          try {
            await p.goto(`${v.url}${query}${target ? `#message-${target}` : ""}`, { waitUntil: "domcontentloaded" });
            await p.waitForSelector(v.ready, { timeout: 20000 });
            await sleep(900);
            await h.sampling(p, false);
            const list = await h.frames(p);
            assert(list.length > 3 && list.some((f) => !f.defined), `${name}: ${list.length} frames, none before the element upgraded`);
            if (foreign !== undefined) {
              h.off(list, (f) => f.rest <= 2 && f.probe === null, `${name}: stood off the end`);
              assert(!refused.length && !errors.length, `${name}: refused ${JSON.stringify(refused)}, console ${JSON.stringify(errors)}`);
              assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(-20)), `${name}: the thread holds ${(await ids(p, v)).length} messages, want the window`);
              out.push(`${name} at the end on ${list.length} frames`);
              continue;
            }
            h.off(list, (f) => f.probe !== null && Math.abs(f.probe) <= 4 && f.blank === 0, `${name}: stood off the message or left one undrawn on screen`);
            assert(!batches.length, `${name}: the batches asked ${JSON.stringify(batches)}`);
            assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(at)), `${name}: the thread holds ${(await ids(p, v)).length} messages, want the ${fx.ids.length - at} from the message on`);
            assert(await button(p) === label(at), `${name}: the button reads ${await button(p)}`);
            out.push(`${name} on ${list.length} frames`);
          } finally {
            await ctx.close();
          }
        }
        return out.join(", ");
      });

      await run(`${who}${form}: a loaded batch shows its question answered with the pick, its picture and its clip, which plays`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        try {
          await h.landed(p, v.url, v.ready);
          await loadAll(h, p, form, v);
          const choices = await p.evaluate((id) => {
            const block = document.querySelector(`#message-${id} dc-assistant-choices`);
            return block && { state: block.dataset.choicesState, picked: [...block.querySelectorAll("input:checked")].map((i) => i.value), open: block.hasAttribute("post-url") };
          }, fx.asked);
          assert(choices && choices.state === "answered" && JSON.stringify(choices.picked) === '["1"]' && !choices.open, `the question reads ${JSON.stringify(choices)}`);
          const media = await p.evaluate(async (log) => {
            const pic = document.querySelector(`${log} [data-role="assistant"] img[src*="paging-"]`);
            const video = document.querySelector(`${log} [data-role="assistant"] video[src*="paging-"]`);
            if (!pic || !video) return { pic: !!pic, video: !!video };
            const lazy = pic.loading === "lazy" && video.preload === "none";
            pic.scrollIntoView({ block: "center" });
            for (let i = 0; i < 50 && !(pic.complete && pic.naturalWidth); i += 1) await new Promise((r) => setTimeout(r, 100));
            video.scrollIntoView({ block: "center" });
            video.muted = true;
            await video.play().catch(() => {});
            for (let i = 0; i < 50 && !(video.currentTime > 0); i += 1) await new Promise((r) => setTimeout(r, 100));
            return { lazy, pic: pic.naturalWidth, video: video.currentTime, box: Math.round(video.getBoundingClientRect().height) };
          }, v.log);
          assert(media.lazy && media.pic > 0 && media.box > 0, `the batch's media read ${JSON.stringify(media)}`);
          if (engine === "chromium") assert(media.video > 0, `the clip of the batch did not play: ${JSON.stringify(media)}`);
          return `question answered with its pick, picture ${media.pic}px wide, clip at ${media.video}s`;
        } finally {
          await ctx.close();
        }
      });
    }

    // At full speed a batch lands while the finger that tapped still steers, and
    // whatever moves the page then reads as the reader's own scroll.
    if (engine === "chromium") await run(`${who}phone: a tap right after a finger scrolled up to the button keeps the message read at the top, at full speed`, async () => {
      const opening = await h.opened(browser, engine, bag, forms.find(([form]) => form === "phone")[1], v.options);
      const { ctx, page: p } = opening;
      try {
        await opening.cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
        await h.landed(p, v.url, v.ready);
        const out = [];
        for (let round = 1; round <= 2; round += 1) {
          for (let i = 0; i < 8; i += 1) {
            const top = await p.$eval(v.scroll, (s) => s.scrollTop);
            if (top < 2) break;
            await h.move(opening, "phone", -(top + 50));
          }
          await h.still(p);
          const anchor = await p.evaluate(({ sel, scroll }) => {
            const s = document.querySelector(scroll);
            const m = [...s.querySelectorAll(sel)].find((n) => n.getBoundingClientRect().bottom > s.getBoundingClientRect().top);
            return { id: m.dataset.messageId, screen: Math.round(m.getBoundingClientRect().top) };
          }, { sel: messages(v), scroll: v.scroll });
          await press(p, "phone", v);
          await sleep(800);
          const now = await p.evaluate((id) => ({ screen: Math.round(document.getElementById(`message-${id}`).getBoundingClientRect().top), end: !document.querySelector("[data-chat-end]").hidden }), anchor.id);
          assert(Math.abs(now.screen - anchor.screen) <= 2 && now.end, `press ${round}: the message read at the top went from ${anchor.screen}px to ${now.screen}px, the jump to the end ${now.end ? "shows" : "is gone"}`);
          out.push(`${anchor.screen}px`);
        }
        return `the message stood at ${out.join(" and ")}`;
      } finally {
        await ctx.close();
      }
    });
  }

  await run("the thread of three batches and its link are deleted again", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    if (fx.linkId) await h.postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" });
    await h.postJSON(page, `/assistants/${fx.id}`, { form: "delete" });
  });
}

module.exports = { pagingChecks };
