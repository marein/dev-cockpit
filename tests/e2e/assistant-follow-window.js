const fs = require("fs");
const path = require("path");
const zlib = require("zlib");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { counted } = require("./assistant-follow-run");
const { clip, fling, asks, BOUND } = require("./assistant-follow-paging");

// Not a runner of its own: assistant-follow.js runs these on a thread of
// their own, 2000 messages long, whose answers carry a picture or a clip
// every few messages, on the owner's page and on a guest's of a link to it,
// on a phone at full speed (Chromium, real touches). No turn of a fake makes
// 2000 messages in the time a runner has, so the runner writes them into the
// assistant's transcript itself: the instance's state directory has to be
// mounted at STATE_DIR, and the check fails without it. windowChecks covers
// the thread standing as a bounded window: wild flings up through it and back
// down keep at most the bound's messages in the page at every moment, read at
// every change of the thread and on every frame, the thread a run of the
// whole one's messages in order, with nothing written to the scroller, the
// scroller as tall as it was, one request at a time and a message on screen
// on nearly every frame; the room under the thread takes what left there and
// the line under it names the batch after its last message. Its pictures load
// lazily and decode off the scrolling thread, its clips fetch nothing before
// they play, and a clip that played lets go of its file once its message left
// the page. Back at the end the thread follows again, the room and the line
// under it gone. A reader who gets ahead of the batches, up in the room over
// the thread (a move of 100000px, as a drag on the scrollbar makes it), stays
// where they stand until the thread reaches them, on a desktop and a phone.
// Far up, a message from elsewhere lands nowhere in the page and moves
// nothing, Jump to the end brings the last messages with it at the end, and a
// reader who moves off the end while those are on their way (held back 1.5s)
// stands as far above the end as they went, in the last messages, with no
// batch after it. A guest far up pulls the page once a message of a streamed
// answer, not once a frame. Back at the end with the thread at its bound
// (desktop, the wheel), messages from elsewhere and the owner's own send keep
// the reader at the end on every frame, the room over the thread taking what
// left. The owner's send from far up stands at the end with its answer. A
// link to a message far back lands on it with the batch that starts there and
// room on both sides, by its address and by a notification's. A reader at the
// thread's first message who reads down until the first messages leave, with
// the wheel on a desktop and with flings on a phone, sees the message read
// move 0px in the scroller on every frame: the line over the thread, unseen
// until then, takes its place in the room over it.

const SEEDED = 2000;
const STREAMED = ["ECHO_ANSWER", ...Array.from({ length: 15 }, (_, i) => `- line ${i + 1} of an answer that keeps coming`)].join("\n");

// picture is a PNG of a size worth laying out and decoding.
function picture(width, height) {
  const table = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (data) => {
    let c = 0xffffffff;
    for (const byte of data) c = table[(c ^ byte) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type), data]);
    const head = Buffer.alloc(4);
    head.writeUInt32BE(data.length);
    const tail = Buffer.alloc(4);
    tail.writeUInt32BE(crc(body));
    return Buffer.concat([head, body, tail]);
  };
  const rows = Buffer.alloc(height * (1 + width * 3));
  for (let y = 0; y < height; y += 1) {
    for (let x = 0; x < width; x += 1) {
      const at = y * (1 + width * 3) + 1 + x * 3;
      rows[at] = (x * 255) / width;
      rows[at + 1] = (y * 255) / height;
      rows[at + 2] = (x ^ y) & 255;
    }
  }
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", header), chunk("IDAT", zlib.deflateSync(rows)), chunk("IEND", Buffer.alloc(0))]);
}

// seed writes the long thread into the assistant's transcript the way the
// store holds it, and answers its messages' ids.
function seed(id, files) {
  const file = path.join(process.env.STATE_DIR, "assistant", "instances", id, "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const start = Date.UTC(2026, 10, 1, 8, 0, 0);
  doc.messages = Array.from({ length: SEEDED }, (_, i) => {
    const message = { id: i.toString(16).padStart(16, "0"), role: i % 2 ? "assistant" : "user", createdAt: new Date(start + i * 60000).toISOString(), state: "complete" };
    if (i % 2 === 0) return { ...message, content: `Question ${i}: what about part ${i / 2}?` };
    const lines = [`**Answer ${i}**`, ...Array.from({ length: (i * 7) % 19 }, (_, k) => `Line ${k} of answer ${i}, long enough to wrap on a phone's screen sooner or later.`)];
    if (i % 8 === 1) lines.push("", `![picture ${i}](user-upload/${files[0].name})`);
    if (i % 22 === 3) lines.push("", `![clip ${i}](user-upload/${files[1].name})`);
    return { ...message, runId: `r${i}`, content: lines.join("\n") };
  });
  doc.messageCount = doc.messages.length;
  doc.lastMessageAt = doc.messages.at(-1).createdAt;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc));
  fs.renameSync(`${file}.seed`, file);
  return doc.messages.map((m) => m.id);
}

// watched notes the most messages the thread ever held, at every change of
// it and on every frame, and how many frames showed no message at three
// heights of the screen. Once placed, it notes on every frame how far the
// message read on the frame before moved in the scroller's content, which
// only a change of the height above it does.
const watched = (page, v) => page.addInitScript(({ scroll, log }) => {
  const w = (window.__window = { most: 0, frames: 0, blank: 0, on: false, placed: false, place: null, places: 0, shift: 0 });
  const note = () => { w.most = Math.max(w.most, document.querySelector(log)?.children.length ?? 0); };
  new MutationObserver(note).observe(document, { childList: true, subtree: true });
  const tick = () => {
    note();
    const s = document.querySelector(scroll);
    if (s && w.on) {
      const box = s.getBoundingClientRect();
      w.frames += 1;
      if (![box.top + 40, box.top + box.height / 2, box.bottom - 40].some((y) => document.elementFromPoint(box.left + box.width / 2, y)?.closest("[data-assistant-message]"))) w.blank += 1;
    }
    if (s && w.placed) {
      const top = s.getBoundingClientRect().top;
      const at = (node) => node.getBoundingClientRect().top - top + s.scrollTop;
      const held = [...s.querySelector(log).children];
      const before = w.place && held.find((n) => n.dataset.messageId === w.place.id);
      if (before) {
        w.places += 1;
        w.shift = Math.max(w.shift, Math.abs(at(before) - w.place.at));
      }
      const read = held.find((n) => n.getBoundingClientRect().bottom > top + 1);
      w.place = read ? { id: read.dataset.messageId, at: at(read) } : null;
    }
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}, { scroll: v.scroll, log: v.log });

// read is where the thread stands: its messages, the message read at the top
// of the screen, the gap between two messages, where a reader stands on the
// thread too with the next message that far down (read skips one that shows
// a last pixel), the scroller, the rooms and lines around the thread, and
// what watched and counted noted since the last read.
const read = (page, v) => page.evaluate(({ scroll, log }) => {
  const s = document.querySelector(scroll);
  const box = s.getBoundingClientRect();
  const nodes = [...s.querySelector(log).children];
  const top = nodes.find((n) => n.getBoundingClientRect().bottom > box.top + 1);
  const line = (side) => {
    const l = s.querySelector(`[data-assistant-${side}]`);
    return { shown: !!l && !l.hidden, count: Number(l?.getAttribute(`data-assistant-${side}-count`)), url: l?.getAttribute(`data-assistant-${side}-url`) ?? "", room: Number(s.querySelector(`[data-assistant-${side}-space]`)?.getAttribute(`data-assistant-${side}-space`) ?? 0) };
  };
  const w = window.__window;
  const writes = window.__writes;
  const out = {
    ids: nodes.map((n) => n.dataset.messageId), read: top?.dataset.messageId, screen: top ? Math.round(top.getBoundingClientRect().top - box.top) : null,
    height: s.scrollHeight, rest: Math.round(s.scrollHeight - s.scrollTop - s.clientHeight), earlier: line("earlier"), later: line("later"),
    most: w.most, frames: w.frames, blank: w.blank, writes: writes.n, by: writes.by.slice(0, 4), button: !document.querySelector("[data-chat-end]").hidden,
    above: Math.round(box.top - s.querySelector(log).getBoundingClientRect().top), gap: parseFloat(getComputedStyle(s.querySelector(log)).rowGap),
    places: w.places, shift: Math.round(w.shift * 10) / 10,
  };
  w.most = nodes.length;
  w.frames = 0;
  w.blank = 0;
  w.places = 0;
  w.shift = 0;
  writes.n = 0;
  writes.by.splice(0);
  return out;
}, { scroll: v.scroll, log: v.log });

const sampled = (page, on) => page.evaluate((v) => { window.__window.on = v; }, on);
const placed = (page, on) => page.evaluate((v) => { window.__window.placed = v; }, on);
const ids = (page, v) => page.$$eval(`${v.log} > *`, (nodes) => nodes.map((n) => n.dataset.messageId));

async function flings(live, v, count, travel, log) {
  for (let i = 0; i < count; i += 1) {
    await fling(live, v, travel);
    await sleep(250);
  }
  await sleep(1500);
  for (let i = 0; i < 200 && log.flying; i += 1) await sleep(50);
  await sleep(500);
}

// flingsUntil flings until done holds and answers how many it took. How far a
// fling runs is up to the ones before it and to the host, so no number of them
// is enough: they go on for as long as the reader moves.
async function flingsUntil(live, v, count, travel, log, done) {
  let thrown = 0;
  for (let last = null; !(await done()); thrown += count) {
    const top = await live.page.$eval(v.scroll, (s) => s.scrollTop);
    if (top === last) break;
    last = top;
    await flings(live, v, count, travel, log);
  }
  return thrown;
}

// farUp flings up until the thread let go of its end.
const farUp = (live, v, log) => flingsUntil(live, v, 5, 600, log, async () => (await read(live.page, v)).later.shown);

// isRun says whether now is a run of the whole thread's messages in order.
const isRun = (all, now) => now.length > 0 && JSON.stringify(now) === JSON.stringify(all.slice(all.indexOf(now[0]), all.indexOf(now[0]) + now.length));

async function windowChecks({ browser, engine, bag, page, run, forms, h }) {
  if (engine !== "chromium") return;
  const fx = {};
  const phone = forms.find(([form]) => form === "phone")[1];
  const desktop = forms.find(([form]) => form === "desktop")[1];
  await run(`the owner builds a thread of ${SEEDED} messages with pictures and clips and shares it on a link`, async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the README");
    fx.id = (await h.postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    assert(fx.id, "no assistant was made");
    fx.url = `${BASE}/assistants/${fx.id}`;
    await page.goto(fx.url, { waitUntil: "domcontentloaded" });
    await page.waitForSelector(h.READY.owner, { timeout: 20000 });
    fx.files = [
      { name: `window-${h.TAG}.png`, mimeType: "image/png", buffer: picture(900, 600) },
      { name: `window-${h.TAG}.webm`, mimeType: "video/webm", buffer: await clip() },
    ];
    await page.setInputFiles("input[data-assistant-file]", fx.files);
    await page.waitForFunction(() => document.querySelectorAll("[data-assistant-attachment-remove]").length === 2, null, { timeout: 20000 });
    await page.fill("[data-assistant-input]", `MAGIC ${h.TAG} window`);
    await page.click("[data-assistant-send]");
    await sleep(300);
    await h.waitIdle(page, fx.id);
    fx.ids = seed(fx.id, fx.files);
    const res = await h.postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `window-${h.TAG}`], ["assistant", fx.id]]);
    fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    fx.linkId = (res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1] || "";
    assert(res.ok && fx.link, `making the link answered ${res.status}`);
    return `${fx.ids.length} messages`;
  });
  if (!fx.link) return;

  const surfaces = [
    { who: "owner", url: fx.url, path: `/assistants/${fx.id}`, ready: h.READY.owner, log: "[data-assistant-log]", scroll: "[data-assistant-scroll]", options: {} },
    { who: "guest", url: `${fx.link}/assistants/${fx.id}`, path: `${new URL(fx.link).pathname}/assistants/${fx.id}`, ready: h.READY.guest, log: "[data-share-log]", scroll: "[data-share-scroll]", options: { owner: false } },
  ];
  // open is a page of a surface on a form, a phone's without one, with the
  // last messages, the batch a jump to the end asks for, held back late ms.
  const open = async (v, address = v.url, { form = phone, late = 0 } = {}) => {
    const live = await h.opened(browser, engine, bag, form, v.options);
    await live.cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
    await counted(live.page);
    await watched(live.page, v);
    const log = asks(live.page, v);
    const media = [];
    const pulls = [];
    live.page.on("request", (req) => {
      if (new URL(req.url()).pathname.includes("/media/")) media.push(new URL(req.url()).pathname.split("/").pop());
      if (req.headers()["x-dc-pull"]) pulls.push(new URL(req.url()).search);
    });
    if (late) {
      await live.page.route((url) => url.pathname === `${v.path}/messages` && !url.search, async (route) => {
        await sleep(late);
        await route.continue().catch(() => {});
      });
    }
    await h.landed(live.page, address, v.ready);
    return { ...live, log, media, pulls };
  };
  // settled waits until no batch is on its way and the scroller rests.
  const settled = async (live, v) => {
    for (let calm = 0, last = -1, i = 0; calm < 5 && i < 300; i += 1) {
      await sleep(150);
      const top = await live.page.$eval(v.scroll, (s) => s.scrollTop);
      calm = live.log.flying === 0 && top === last ? calm + 1 : 0;
      last = top;
    }
  };
  // arrived waits for a message from elsewhere to stand complete at the end
  // of the thread.
  const arrived = (p, v, id) => p.waitForFunction(({ log, id }) => {
    const last = document.querySelector(log).lastElementChild;
    return last?.dataset.messageId === id && last.dataset.state === "complete";
  }, { log: v.log, id }, { timeout: 30000 });

  for (const v of surfaces) {
    const who = v.who === "owner" ? "" : "guest ";
    await run(`${who}phone: wild flings up through ${SEEDED} messages with pictures and clips and back down to the end keep at most ${BOUND} messages in the page at every moment, a run of the thread in order, nothing written to the scroller under them, the scroller as tall as it was, and the end follows again`, async () => {
      const live = await open(v);
      const { ctx, page: p, log, media } = live;
      try {
        const start = await read(p, v);
        assert(start.ids.length === 20 && start.rest <= 2 && !start.later.shown && start.earlier.count === fx.ids.length - 20, `the page opens ${JSON.stringify({ ...start, ids: start.ids.length })}`);
        await sampled(p, true);
        // The flings stop well before the thread's end and short of its first message.
        const thrown = await flingsUntil(live, v, 5, 600, log, async () => fx.ids.indexOf((await ids(p, v))[0]) <= 1400);
        const up = await read(p, v);
        const first = fx.ids.indexOf(up.ids[0]);
        assert(up.most <= BOUND && up.ids.length === BOUND && isRun(fx.ids, up.ids), `after the flings up the thread holds ${up.ids.length} messages from ${up.ids[0]}, ${up.most} at most`);
        assert(first > 0 && first <= 1400, `${thrown} flings up left the thread at message ${first} of ${fx.ids.length}, the check says nothing`);
        assert(!up.writes, `the page wrote the scroller ${up.writes} times under the flings up (${up.by.join(", ")})`);
        assert(Math.abs(up.height - start.height) <= 2, `the scroller went from ${start.height}px to ${up.height}px`);
        assert(up.frames > 200 && up.blank <= up.frames / 50, `${up.blank} of ${up.frames} frames of the flings up showed no message`);
        assert(log.most === 1 && log.asked.every((ask) => ask.startsWith("?before=")), `the flings up asked ${log.asked.length} batches, ${log.most} at once: ${JSON.stringify(log.asked.slice(0, 3))}`);
        const last = up.ids.at(-1);
        assert(up.later.shown && up.later.count === fx.ids.length - 1 - fx.ids.indexOf(last) && up.later.url.endsWith(`?after=${last}`) && up.later.room > 0 && up.earlier.count === first && up.button, `far up the lines read ${JSON.stringify({ earlier: up.earlier, later: up.later, button: up.button })}`);
        const lean = await p.$eval(v.log, (node) => ({
          pictures: [...node.querySelectorAll("img.dc-assistant-media")].map((i) => `${i.loading} ${i.decoding}`),
          clips: [...node.querySelectorAll("video")].map((c) => `${c.preload} ${c.networkState}`),
        }));
        assert(lean.pictures.length > 3 && lean.pictures.every((i) => i === "lazy async") && lean.clips.length > 0 && lean.clips.every((c) => c === "none 1"), `the thread's media read ${JSON.stringify(lean)}`);
        assert(!media.some((name) => name.endsWith(".webm")), `a clip nobody played was asked for: ${JSON.stringify(media.filter((name) => name.endsWith(".webm")).slice(0, 3))}`);
        const asked = log.asked.length;
        const there = () => p.$eval(v.scroll, (s, { log, id }) => s.querySelector(log).lastElementChild.dataset.messageId === id && s.scrollHeight - s.scrollTop - s.clientHeight <= 2, { log: v.log, id: fx.ids.at(-1) });
        await flingsUntil(live, v, 5, -600, log, there);
        const down = await read(p, v);
        assert(down.most <= BOUND && isRun(fx.ids, down.ids) && down.ids.at(-1) === fx.ids.at(-1), `after the flings down the thread holds ${down.ids.length} messages, ${down.most} at most, to ${down.ids.at(-1)}`);
        assert(down.rest <= 2 && !down.button && !down.later.shown && !down.later.room, `back at the end the thread stands ${down.rest}px off it, the lines ${JSON.stringify({ later: down.later, button: down.button })}`);
        assert(down.writes <= 4, `the flings down to the end wrote the scroller ${down.writes} times (${down.by.join(", ")}), more than the end's own`);
        assert(down.blank <= down.frames / 50 && log.most === 1 && log.asked.slice(asked).every((ask) => ask.startsWith("?after=")), `${down.blank} of ${down.frames} frames of the flings down showed no message, asked ${JSON.stringify(log.asked.slice(asked, asked + 3))}`);
        return `${asked} batches by ${thrown} flings up to message ${first}, ${log.asked.length - asked} down, ${Math.max(up.most, down.most)} messages at most, ${up.frames + down.frames} frames, ${up.blank + down.blank} without a message, the scroller ${start.height}px throughout`;
      } finally {
        await ctx.close();
      }
    });

    await run(`${who}phone: a clip that played lets go of its file once its message left the page`, async () => {
      const live = await open(v, `${v.url}#message-${fx.ids[1015]}`);
      const { ctx, page: p, log } = live;
      try {
        await p.waitForSelector(`#message-${fx.ids[1015]} video`, { timeout: 15000 });
        const played = await p.evaluate(async (id) => {
          const video = document.querySelector(`#message-${id} video`);
          window.__clip = video;
          video.muted = true;
          await video.play().catch(() => {});
          for (let i = 0; i < 50 && !(video.currentTime > 0); i += 1) await new Promise((r) => setTimeout(r, 100));
          return { time: video.currentTime, state: video.networkState };
        }, fx.ids[1015]);
        assert(played.time > 0, `the clip did not play: ${JSON.stringify(played)}`);
        await flingsUntil(live, v, 5, -600, log, () => p.evaluate(() => !window.__clip.isConnected));
        const left = await p.evaluate(() => ({ held: window.__clip.isConnected, src: window.__clip.getAttribute("src"), state: window.__clip.networkState, paused: window.__clip.paused }));
        assert(!left.held && left.src === null && left.state === 0 && left.paused, `the clip of a message that left reads ${JSON.stringify(left)}`);
        return `played to ${played.time}s, then empty and off the page`;
      } finally {
        await ctx.close();
      }
    });

    for (const [name, form] of [["desktop", desktop], ["phone", phone]]) {
      await run(`${who}${name}: a reader who gets ahead of the batches, up in the room over the thread, stays where they stand until the thread reaches them`, async () => {
        const live = await open(v, v.url, { form });
        const { ctx, page: p, log } = live;
        try {
          const start = await read(p, v);
          await p.$eval(v.scroll, (s) => {
            window.__writes.own = true;
            s.scrollTop -= 100000;
            window.__writes.own = false;
          });
          await sleep(100);
          const moved = await read(p, v);
          assert(moved.rest - start.rest >= 99990 && moved.above < 0, `the move up left the reader ${moved.rest}px off the end, the thread ${-moved.above}px below the top of the screen, the check says nothing`);
          for (let i = 0; i < 200 && (log.flying || (await read(p, v)).above < 0); i += 1) await sleep(200);
          await settled(live, v);
          const at = await read(p, v);
          const first = fx.ids.indexOf(at.ids[0]);
          assert(Math.abs(at.rest - moved.rest) <= 2 && Math.abs(at.height - start.height) <= 2 && !at.writes, `the reader went from ${moved.rest}px off the end to ${at.rest}px, the scroller from ${start.height}px to ${at.height}px, ${at.writes} writes (${at.by.join(", ")})`);
          assert(at.above >= 0 && fx.ids.includes(at.read) && at.screen <= at.gap + 1 && first > 0 && isRun(fx.ids, at.ids) && at.most <= BOUND, `the thread stands ${-at.above}px below the top of the screen, ${at.ids.length} messages from message ${first}, ${at.most} at most, the message read ${at.read} at ${at.screen}px`);
          assert(log.most === 1 && log.asked.length >= 3 && log.asked.every((ask) => ask.startsWith("?before=")), `the batches asked ${JSON.stringify(log.asked.slice(0, 3))}, ${log.asked.length} in all, ${log.most} at once`);
          return `${moved.rest}px off the end throughout, the thread there after ${log.asked.length} batches, from message ${first}`;
        } finally {
          await ctx.close();
        }
      });
    }

    await run(`${who}phone: far up a message from elsewhere lands nowhere in the page and moves nothing, and Jump to the end brings the last messages with it at the end`, async () => {
      const live = await open(v);
      const { ctx, page: p, log } = live;
      try {
        await farUp(live, v, log);
        await h.still(p);
        const before = await read(p, v);
        assert(before.later.shown && before.button, `the flings up left the thread at its end: ${JSON.stringify(before.later)}`);
        const sent = await h.postJSON(page, `/assistants/${fx.id}`, { form: "message", message: `MAGIC ${h.TAG} ${who}elsewhere` });
        await sleep(300);
        await h.waitIdle(page, fx.id);
        await sleep(1500);
        const after = await read(p, v);
        assert(JSON.stringify(after.ids) === JSON.stringify(before.ids) && after.read === before.read && Math.abs(after.screen - before.screen) <= 2 && !after.writes, `the message from elsewhere left the thread at ${after.ids.length} messages to ${after.ids.at(-1)}, the message read ${after.read} at ${after.screen}px from ${before.read} at ${before.screen}px, ${after.writes} writes`);
        fx.ids.push(sent.userMessageId, sent.messageId);
        await p.tap("[data-chat-end]");
        await p.waitForFunction(({ log, id }) => document.querySelector(log).lastElementChild?.dataset.messageId === id, { log: v.log, id: sent.messageId }, { timeout: 15000 });
        await sleep(1200);
        const end = await read(p, v);
        assert(end.rest <= 2 && !end.button && !end.later.shown && !end.later.room && end.most <= BOUND && isRun(fx.ids, end.ids) && end.ids.length === 50, `after Jump to the end the thread holds ${end.ids.length} messages to ${end.ids.at(-1)}, ${end.rest}px off the end, ${JSON.stringify(end.later)}`);
        const text = await p.$eval(`${v.log} > :last-child [data-assistant-text]`, (n) => n.textContent.trim());
        assert(text === "AIRPORT", `the last message reads ${JSON.stringify(text)}`);
        return `the thread stood through the message, then its last ${end.ids.length} at the end`;
      } finally {
        await ctx.close();
      }
    });

    await run(`${who}phone: a reader who moves off the end while Jump to the end brings the last messages stands as far above the end as they went, in the last messages, and no batch comes after`, async () => {
      const live = await open(v, v.url, { late: 1500 });
      const { ctx, page: p, log } = live;
      try {
        await farUp(live, v, log);
        await h.still(p);
        const before = await read(p, v);
        assert(before.later.shown && before.button, `the flings up left the thread at its end: ${JSON.stringify(before.later)}`);
        const asked = log.asked.length;
        await p.tap("[data-chat-end]");
        await p.waitForFunction((scroll) => getComputedStyle(document.querySelector(`${scroll} [data-assistant-later-hint]`)).visibility === "visible", v.scroll, { timeout: 5000 });
        await h.move(live, "phone", -245);
        const moved = await read(p, v);
        assert(moved.rest > 150 && moved.later.shown && moved.button, `the finger left the reader ${moved.rest}px off the end, the thread ${JSON.stringify(moved.later)}, the check says nothing`);
        await p.waitForFunction(({ log, id }) => document.querySelector(log).lastElementChild?.dataset.messageId === id, { log: v.log, id: fx.ids.at(-1) }, { timeout: 15000 });
        await sleep(2500);
        const end = await read(p, v);
        assert(end.ids.length === 50 && isRun(fx.ids, end.ids) && end.ids.at(-1) === fx.ids.at(-1) && !end.later.shown && !end.later.room, `the thread holds ${end.ids.length} messages to ${end.ids.at(-1)}, ${JSON.stringify(end.later)}`);
        assert(Math.abs(end.rest - moved.rest) <= 2 && Math.abs(end.height - before.height) <= 2 && end.button && !end.writes, `the reader went from ${moved.rest}px off the end to ${end.rest}px, the scroller from ${before.height}px to ${end.height}px, button ${end.button}, ${end.writes} writes (${end.by.join(", ")})`);
        assert(end.ids.includes(end.read) && end.screen <= end.gap + 1 && end.above >= 0, `the message read is ${end.read} at ${end.screen}px, the thread ${-end.above}px below the top of the screen`);
        assert(JSON.stringify(log.asked.slice(asked)) === JSON.stringify([""]), `the jump asked ${JSON.stringify(log.asked.slice(asked, asked + 5))}, ${log.asked.length - asked} in all`);
        return `${end.rest}px above the end in the last ${end.ids.length} messages, one request`;
      } finally {
        await ctx.close();
      }
    });

    for (const [name, query] of [["its address", ""], ["a notification's address", `?from=${fx.ids[500]}`]]) {
      await run(`${who}phone: a message far back lands by ${name} with the batch that starts at it and room on both sides, and moves from it bring the batches around it`, async () => {
        const target = fx.ids[500];
        const live = await open(v, `${v.url}${query}#message-${target}`);
        const { ctx, page: p, log } = live;
        try {
          await p.waitForSelector(`#message-${target}`, { state: "attached", timeout: 15000 });
          await sleep(900);
          const at = await read(p, v);
          assert(JSON.stringify(at.ids) === JSON.stringify(fx.ids.slice(500, 550)) && at.read === target && Math.abs(at.screen) <= 4, `the page holds ${at.ids.length} messages from ${at.ids[0]}, reading ${at.read} at ${at.screen}px`);
          assert(at.earlier.shown && at.earlier.count === 500 && at.earlier.room > 0 && at.later.shown && at.later.count === fx.ids.length - 550 && at.later.room > 0 && at.button, `around it the lines read ${JSON.stringify({ earlier: at.earlier, later: at.later })}`);
          assert(JSON.stringify(log.asked) === JSON.stringify(query ? [] : [`?from=${target}`]), `the landing asked ${JSON.stringify(log.asked)}`);
          const asked = (key) => log.asked.filter((ask) => ask.startsWith(`?${key}=`)).length;
          await flingsUntil(live, v, 3, -600, log, () => asked("after"));
          await flingsUntil(live, v, 3, 600, log, () => asked("before"));
          const moved = await read(p, v);
          assert(moved.most <= BOUND && isRun(fx.ids, moved.ids) && asked("after") && asked("before") && log.most === 1, `after moves around it the thread holds ${moved.ids.length} messages from ${moved.ids[0]}, ${moved.most} at most, ${log.most} requests at once, asked ${JSON.stringify(log.asked)}, the message read ${moved.read}`);
          return `50 messages from it, then ${asked("after")} batches after and ${asked("before")} before, ${moved.ids.length} messages from message ${fx.ids.indexOf(moved.ids[0])}`;
        } finally {
          await ctx.close();
        }
      });
    }

    for (const [name, form] of [["desktop", desktop], ["phone", phone]]) {
      await run(`${who}${name}: a reader at the thread's first message who reads down until the first messages leave sees the message read move 0px in the scroller on every frame, the line over the thread taking its place in the room`, async () => {
        const live = await open(v, `${v.url}#message-${fx.ids[0]}`, { form });
        const { ctx, page: p, log } = live;
        try {
          await p.waitForSelector(`#message-${fx.ids[0]}`, { state: "attached", timeout: 15000 });
          await sleep(900);
          const start = await read(p, v);
          assert(JSON.stringify(start.ids) === JSON.stringify(fx.ids.slice(0, 50)) && start.read === fx.ids[0] && !start.earlier.shown && !start.earlier.room, `the page holds ${start.ids.length} messages from ${start.ids[0]}, reading ${start.read}, over them ${JSON.stringify(start.earlier)}`);
          const down = async () => {
            if (name === "phone") await fling(live, v, -600);
            else await h.move(live, name, 700);
            await sleep(name === "phone" ? 400 : 150);
          };
          await placed(p, true);
          let moves = 0;
          for (; moves < 300 && (await ids(p, v))[0] === fx.ids[0]; moves += 1) await down();
          for (let i = 0; i < 3; i += 1) await down();
          await settled(live, v);
          await placed(p, false);
          const end = await read(p, v);
          const first = fx.ids.indexOf(end.ids[0]);
          assert(first >= 50 && isRun(fx.ids, end.ids) && end.most <= BOUND && end.places > 50, `${moves} moves down left the thread at ${end.ids.length} messages from message ${first}, ${end.most} at most, the message read placed on ${end.places} frames`);
          assert(end.shift <= 0.5, `the message read moved ${end.shift}px in the scroller under a reader moving down`);
          assert(Math.abs(end.height - start.height) <= 2 && !end.writes, `the scroller went from ${start.height}px to ${end.height}px, ${end.writes} writes (${end.by.join(", ")})`);
          assert(end.earlier.shown && end.earlier.count === first && end.earlier.room > 0 && log.most === 1, `over the thread the line reads ${JSON.stringify(end.earlier)}, ${log.most} requests at once`);
          return `${moves} moves down, the thread from message ${first}, the message read moved ${end.shift}px on ${end.places} frames, the scroller ${end.height}px throughout`;
        } finally {
          await ctx.close();
        }
      });
    }
  }

  await run(`phone: a send from far up brings the thread's end and stands there with its answer`, async () => {
    const v = surfaces[0];
    const live = await open(v);
    const { ctx, page: p, log } = live;
    try {
      await farUp(live, v, log);
      const before = await read(p, v);
      assert(before.later.shown, `the flings up left the thread at its end: ${JSON.stringify(before.later)}`);
      await p.fill("[data-assistant-input]", `MAGIC ${h.TAG} from far up`);
      await p.tap("[data-assistant-send]");
      await p.waitForFunction((log) => document.querySelector(log).lastElementChild?.querySelector("[data-assistant-text]")?.textContent.trim() === "AIRPORT" && document.querySelector(log).lastElementChild.dataset.state === "complete", v.log, { timeout: 30000 });
      await h.waitIdle(page, fx.id);
      await sleep(1200);
      const end = await read(p, v);
      const texts = await p.$$eval(`${v.log} > *`, (nodes) => nodes.slice(-2).map((n) => n.querySelector("[data-assistant-text]").textContent.trim()));
      // Before the assert, the checks after this one count on every message.
      fx.ids.push(...end.ids.slice(-2));
      assert(end.rest <= 2 && !end.button && !end.later.shown && end.most <= BOUND && isRun(fx.ids, end.ids), `after the send the thread holds ${end.ids.length} messages, ${end.rest}px off the end, ${JSON.stringify(end.later)}`);
      assert(texts[0] === `MAGIC ${h.TAG} from far up` && texts[1] === "AIRPORT" && await p.$eval("[data-assistant-input]", (i) => i.value) === "", `the thread ends with ${JSON.stringify(texts)}`);
      return `${end.ids.length} messages at the end, the sent one and its answer last`;
    } finally {
      await ctx.close();
    }
  });

  // The checks from here on leave short messages at the thread's end, which
  // the checks before read the room over the thread off.
  await run(`guest phone: far up a streamed answer is pulled once a message, not once a frame`, async () => {
    const v = surfaces[1];
    const live = await open(v);
    const { ctx, page: p, log, pulls } = live;
    try {
      await farUp(live, v, log);
      await h.still(p);
      const before = await read(p, v);
      assert(before.later.shown, `the flings up left the thread at its end: ${JSON.stringify(before.later)}`);
      const pulled = pulls.length;
      const began = Date.now();
      const sent = await h.postJSON(page, `/assistants/${fx.id}`, { form: "message", message: STREAMED });
      await sleep(300);
      await h.waitIdle(page, fx.id);
      const took = Date.now() - began;
      await sleep(1500);
      fx.ids.push(sent.userMessageId, sent.messageId);
      const after = await read(p, v);
      assert(took > 3000, `the answer took ${took}ms, too short to tell a frame from a message`);
      assert(pulls.length - pulled <= 4, `the answer made the page pull itself ${pulls.length - pulled} times in ${took}ms`);
      assert(JSON.stringify(after.ids) === JSON.stringify(before.ids) && after.read === before.read && !after.writes, `the answer left the thread at ${after.ids.length} messages to ${after.ids.at(-1)}, reading ${after.read} from ${before.read}, ${after.writes} writes`);
      return `${pulls.length - pulled} pulls for an answer of ${took}ms`;
    } finally {
      await ctx.close();
    }
  });

  for (const v of surfaces) {
    const who = v.who === "owner" ? "" : "guest ";
    await run(`${who}desktop: back at the end with the thread at its bound, messages from elsewhere${v.who === "owner" ? " and a send of the reader's own" : ""} keep them at the end on every frame, the room over the thread taking what left`, async () => {
      const live = await open(v, v.url, { form: desktop });
      const { ctx, page: p } = live;
      try {
        for (let i = 0; i < 40 && !((await read(p, v)).later.shown); i += 1) {
          await h.move(live, "desktop", -3000);
          await sleep(150);
        }
        await settled(live, v);
        const up = await read(p, v);
        assert(up.ids.length === BOUND && up.later.shown && up.button, `the wheel up left the thread at ${up.ids.length} messages, ${JSON.stringify(up.later)}`);
        // Down again short of the scroller's end, where a reader brings the
        // last messages alone, until the batches brought the thread's end.
        for (let i = 0; i < 120; i += 1) {
          const now = await read(p, v);
          if (!now.later.shown) break;
          await h.move(live, "desktop", now.rest > 2500 ? Math.min(3000, now.rest - 2000) : 60);
          await settled(live, v);
        }
        for (let i = 0; i < 20 && (await read(p, v)).rest > 2; i += 1) {
          await h.move(live, "desktop", 8000);
          await sleep(150);
        }
        await settled(live, v);
        const down = await read(p, v);
        assert(down.ids.length === BOUND && down.rest <= 2 && !down.button && !down.later.shown && isRun(fx.ids, down.ids) && down.ids.at(-1) === fx.ids.at(-1), `back down the thread holds ${down.ids.length} messages to ${down.ids.at(-1)}, ${down.rest}px off the end, button ${down.button}, ${JSON.stringify(down.later)}`);
        await h.frames(p);
        await h.sampling(p, true);
        for (let i = 0; i < 2; i += 1) {
          const sent = await h.postJSON(page, `/assistants/${fx.id}`, { form: "message", message: `MAGIC ${h.TAG} ${who}bound ${i}` });
          fx.ids.push(sent.userMessageId, sent.messageId);
          await arrived(p, v, sent.messageId);
          await sleep(800);
        }
        if (v.who === "owner") {
          const words = `MAGIC ${h.TAG} at the bound`;
          await p.fill("[data-assistant-input]", words);
          await p.press("[data-assistant-input]", "Enter");
          await p.waitForFunction(({ log, words }) => {
            const last = document.querySelector(log).lastElementChild;
            const text = (node) => node?.querySelector("[data-assistant-text]")?.textContent.trim();
            return text(last) === "AIRPORT" && last.dataset.state === "complete" && !!last.dataset.messageId && text(last.previousElementSibling) === words && !!last.previousElementSibling.dataset.messageId;
          }, { log: v.log, words }, { timeout: 30000 });
        }
        await sleep(1200);
        const list = await h.frames(p);
        await h.sampling(p, false);
        const end = await read(p, v);
        if (v.who === "owner") fx.ids.push(...end.ids.slice(-2));
        h.off(list, (f) => f.rest <= 2 && !f.button, "stood off the end or showed the button");
        assert(list.length > 20 && end.rest <= 2 && !end.button && end.most <= BOUND && isRun(fx.ids, end.ids) && end.ids.at(-1) === fx.ids.at(-1), `the thread holds ${end.ids.length} messages to ${end.ids.at(-1)}, ${end.most} at most, ${end.rest}px off the end, button ${end.button}, ${list.length} frames`);
        assert(end.earlier.room > down.earlier.room && end.height >= down.height, `the room over the thread went from ${down.earlier.room}px to ${end.earlier.room}px, the scroller from ${down.height}px to ${end.height}px`);
        return `${list.length} frames at the end through ${v.who === "owner" ? 3 : 2} turns, ${end.ids.length} messages, the room over them ${Math.round(end.earlier.room - down.earlier.room)}px taller`;
      } finally {
        await ctx.close();
      }
    });
  }

  await run(`the thread of ${SEEDED} messages and its link are deleted again`, async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    if (fx.linkId) await h.postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" });
    await h.postJSON(page, `/assistants/${fx.id}`, { form: "delete" });
  });
}

module.exports = { windowChecks, picture };
