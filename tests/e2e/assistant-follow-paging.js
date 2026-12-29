const L = require("./lib");
const { assert, BASE, sleep } = L;
const { unanchored, counted, scripted } = require("./assistant-follow-run");

// Not a runner of its own: assistant-follow.js runs these on a thread of their
// own, five batches long, whose first messages are an answered question and a
// picture and a clip, on the owner's page and on a guest's of a link to it
// (dc-share-chat), which pages under the link's address. pagingChecks covers
// the earlier messages coming as the reader scrolls up:
// a load stands at the end, holds room over the thread for the messages
// before it and asks for no batch, a move up within four screens of the
// thread's first message brings the 50 messages before it in place, before
// the reader sees that first message, one request at a time, up to the first
// message of all, and after that nothing asks anymore and the room is gone
// once the reader rests; the thread holds a run of 150 messages at most
// meanwhile, those farthest below the reader leave it. The message read moves with the reader alone on
// every frame, by the wheel and by a finger. A batch stands at its real
// heights from its first frame: nothing above the reader grows after it. A
// batch that answers slowly shows the line Loading earlier messages at the
// top and no button, is asked for once however the reader moves, and lands
// with the message read still on every frame. A load that fails shows one
// error, is not asked for again while the reader stands or goes on with the
// same move, and again by a move up after a pause, at the top by the input
// alone. A window shorter than its screen (3000px tall) brings the batch
// before by itself until the thread reaches below its top, at the end on
// every frame. Page Up brings a batch like the wheel does and Home all of
// them, down to the first message at the top. A sync after
// a new message pulls the page from its window alone, keeps every loaded batch
// and the reading place on every frame. A full load of a message's address
// above the window, and of the old whole thread's address ?all=1, lands on it
// with the batch that starts at it and nothing else (the guest never had ?all=1), also
// for one right above the window, whose messages stand in view and would hold
// still while those between grow to their real heights, and a move up from it
// brings the batch before with the message where the reader left it. An
// address that names
// the message in its query too (?from=<id>#message-<id>, a notification's)
// stands on it from the first frame with no message on screen undrawn and asks
// for no batch, also while its parse stalls a few messages below it, a plain
// load stands at the end while its parse stalls in the window, and one of a
// message the thread does not hold, unknown or another assistant's, stands at
// the end on every frame with no request refused and nothing in the console. A
// loaded batch shows its question
// answered with the pick, its picture and its clip, which plays (Chromium,
// whose MediaRecorder made it). On a phone at full speed flings up through the
// thread bring every batch under the moving finger with the thread's first
// message never in view before the first message of all and the message read
// moving no faster than the fling (Chromium). A scroller that puts itself at
// its own place on every frame of a run, whatever the page wrote meanwhile,
// is what iOS does after a finger lifts, and a script plays it (Chromium, with
// its anchoring and with none; no iOS, which only a device shows), counting
// every write of the page to the scroller: a nudge up brings one batch into
// room too short for it and a run through three batches finds each in the
// moment it answers, with nothing written under the finger or the run, the
// message read moving with the run alone on every frame, the line Loading
// earlier messages on every frame of a reader up in the room, no batch asked
// for in the seconds after, and the room set right once the page was left
// alone or a finger comes down again, with the message read still.

const LINE = "[data-assistant-earlier]:not([hidden])";
// The thread holds at most this many messages at a time, BOUND in
// chat-earlier.js, and a batch is this long.
const BOUND = 150;
const BATCH = 50;
const ASK = ["ECHO_ANSWER", "Pick one first.", "", "```ask", "Which one ships?", "- This one", "- That one", "```", ""].join("\n");
// The messages right above the window stand far taller than the size a
// message off screen guesses and the window's own are short, so a batch drawn
// at its guess would grow above the reader by more than the window is long.
// Five batches: a fling runs through three of them and stops short of the
// thread's first message.
const SAYS = 112;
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

// run says whether now is a run of the whole thread's messages in order, no
// longer than the bound.
const isRun = (fx, now) => now.length > 0 && now.length <= BOUND && JSON.stringify(now) === JSON.stringify(fx.ids.slice(fx.ids.indexOf(now[0]), fx.ids.indexOf(now[0]) + now.length));

// line reads the line over the thread that names the batch before: the batch
// it asks for, whether its hint shows inside the transcript, and whether
// anything in it could be pressed. Null once the thread is whole.
const line = (page, v) => page.evaluate(({ scroll, sel }) => {
  const s = document.querySelector(scroll);
  const l = s.querySelector(sel);
  if (!l) return null;
  const hint = l.querySelector("[data-assistant-earlier-hint]");
  const box = hint.getBoundingClientRect();
  const view = s.getBoundingClientRect();
  return {
    url: l.getAttribute("data-assistant-earlier-url"),
    hint: getComputedStyle(hint).visibility === "visible" && box.height > 0,
    seen: box.bottom > view.top && box.top < view.bottom,
    text: hint.textContent.trim(),
    pressable: [...l.querySelectorAll("a, button")].filter((b) => b.getBoundingClientRect().height > 0).length,
  };
}, { scroll: v.scroll, sel: LINE });

// asks notes every batch the page asks for and how many were on their way at
// once.
function asks(page, v) {
  const log = { asked: [], flying: 0, most: 0 };
  const batch = (req) => new URL(req.url()).pathname === `${v.path}/messages`;
  page.on("request", (req) => {
    if (!batch(req)) return;
    log.asked.push(new URL(req.url()).search);
    log.flying += 1;
    log.most = Math.max(log.most, log.flying);
  });
  const done = (req) => { if (batch(req)) log.flying -= 1; };
  page.on("requestfinished", done);
  page.on("requestfailed", done);
  return log;
}

// reading is the message at the top of the transcript, where the reader
// reads, where it stands on the screen, and how far the thread's first
// message stands above the top of the screen.
const reading = (page, v) => page.evaluate(({ sel, scroll, log }) => {
  const s = document.querySelector(scroll);
  const top = s.getBoundingClientRect().top;
  const m = [...s.querySelectorAll(sel)].find((n) => n.getBoundingClientRect().bottom > top + 1);
  const above = Math.round(top - s.querySelector(log).getBoundingClientRect().top);
  return { id: m.dataset.messageId, screen: Math.round(m.getBoundingClientRect().top), top: Math.round(s.scrollTop), above, view: s.clientHeight };
}, { sel: messages(v), scroll: v.scroll, log: v.log });

const probe = (page, id) => page.evaluate((i) => { window.__follow.probe = i; window.__follow.frames.splice(0); window.__follow.on = true; }, id);

// toTop takes the reader to the top of the thread as it stands, its first
// message a little below the top of the screen with the line over it in view,
// the way a reader scrolls: the follower lets go on the move up.
async function toTop(h, page, v) {
  await page.$eval(v.scroll, (s, log) => {
    s.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true }));
    if (window.__writes) window.__writes.own = true;
    s.scrollTop -= s.getBoundingClientRect().top - s.querySelector(log).getBoundingClientRect().top + 60;
    if (window.__writes) window.__writes.own = false;
  }, v.log);
  await h.still(page);
}

const room = (page, v) => page.$eval(v.scroll, (s) => Number(s.querySelector("[data-assistant-earlier-space]")?.dataset.assistantEarlierSpace ?? 0));
const roomless = (page, v) => page.waitForFunction((scroll) => !document.querySelector(`${scroll} [data-assistant-earlier-space]`), v.scroll, { timeout: 5000 });

// loadAll brings the reader to the thread's first message: each move to the
// top brings the batch before, at most count of them, and without a count the
// room over the thread goes once the reader rests on its first messages.
async function loadAll(h, page, v, count = 12) {
  for (let i = 0; i < count && await line(page, v); i += 1) {
    const first = (await ids(page, v))[0];
    await toTop(h, page, v);
    await page.waitForFunction(({ sel, id }) => document.querySelector(sel).dataset.messageId !== id, { sel: messages(v), id: first }, { timeout: 15000 });
    await sleep(300);
  }
  if (count < 12) return;
  assert(!(await line(page, v)), "the thread does not start at its first message after a move to the top per batch");
  await roomless(page, v);
}

const toasts = (page) => page.$$eval("[data-dc-toasts] .toast", (nodes) => nodes.filter((n) => n.getBoundingClientRect().height > 0).map((n) => n.textContent.trim()));

// up moves the reader up by step with the form's gesture and reads every
// frame until the batches it asked for stand: the message read at the top
// moves down the screen with the reader alone, never back and never further
// than the move, whatever comes in above it meanwhile. The wheel moves the
// page at once, by the step or to the top that stood, a finger by the step
// less the slack before each stroke's drag starts, and past the top that
// stood once a batch came in under it.
async function up(h, live, form, v, step, log) {
  const p = live.page;
  const at = await reading(p, v);
  await probe(p, at.id);
  await h.move(live, form, -step);
  await h.still(p);
  for (let i = 0; i < 200 && log.flying; i += 1) await sleep(50);
  await sleep(300);
  await h.still(p);
  await h.sampling(p, false);
  const list = (await h.frames(p)).filter((f) => f.screen !== null);
  assert(list.length > 3, `only ${list.length} frames through a move up`);
  const least = Math.min(step, at.top);
  const most = form === "desktop" ? least : step;
  const bad = [];
  let last = at.screen;
  for (const f of list) {
    if (f.screen < last - 2 || f.screen > at.screen + most + 2) bad.push(f);
    last = Math.max(last, f.screen);
  }
  assert(!bad.length, `${bad.length} of ${list.length} frames moved the message read otherwise than the reader did, from ${at.screen}px by at most ${most}px: ${JSON.stringify(bad.slice(0, 3))}`);
  const moved = list.at(-1).screen - at.screen;
  const slack = form === "desktop" ? 2 : 20 * Math.ceil(step / 400);
  assert(moved >= least - slack, `the message read moved ${moved}px with a move up of ${least}px to ${most}px`);
  return { list, at, moved };
}

// fling drags a finger down the transcript fast and lifts it at speed, so the
// page runs on by itself.
async function fling(live, v, travel) {
  const at = await live.page.$eval(v.scroll, (s) => {
    const r = s.getBoundingClientRect();
    return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
  });
  const from = at.y - travel / 2;
  await live.cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: at.x, y: from }] });
  for (let i = 1; i <= 6; i += 1) {
    await live.cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: at.x, y: from + (travel * i) / 6 }] });
    await sleep(8);
  }
  await live.cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
}

// STALLED is how many messages from the one an address names stand parsed when
// the parse stalls.
const STALLED = 12;

async function pagingChecks({ browser, engine, bag, page, run, forms, ownerURL, h }) {
  const fx = {};
  await run("the owner builds a thread of five batches that starts with an answered question, a picture and a clip", async () => {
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
    for (let i = 0; i < SAYS; i += 1) await h.say(page, fx.id, `MAGIC ${h.TAG} page ${i}${i >= SAYS - 22 && i < SAYS - 10 ? `\n${LINES}` : ""}`);
    fx.ids = await h.threadIDs(page, fx.url);
    assert(fx.ids.length > 220 && fx.ids.indexOf(fx.asked) === 1, `the thread holds ${fx.ids.length} messages, the question at ${fx.ids.indexOf(fx.asked)}`);
    return `${fx.ids.length} messages`;
  });
  if (!fx.ids) return;
  await run("the owner shares the thread of five batches on a link", async () => {
    const res = await h.postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `paging-${h.TAG}`], ["assistant", fx.id]]);
    fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    fx.linkId = (res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1] || "";
    assert(res.ok && fx.link, `making the link answered ${res.status}`);
  });

  for (const v of surfaces(h, fx)) {
    if (v.who === "guest" && !fx.link) continue;
    const who = v.who === "owner" ? "" : "guest ";
    for (const [form, options] of forms) {
      await run(`${who}${form}: a load holds room over the thread and asks for no batch, scrolling up brings the 50 messages before in place before the thread's first message is seen, one request at a time, up to the first message and no further, the message read moves with the reader alone on every frame, and the room is gone once the reader rests`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        const log = asks(p, v);
        try {
          h.off(await h.landed(p, v.url, v.ready), (f) => f.rest <= 2, "stood off the end on the load");
          const start = await line(p, v);
          const held = await room(p, v);
          assert((await ids(p, v)).length === 20 && start && !start.hint && !start.pressable && !log.asked.length && held > 0, `the page opens with ${(await ids(p, v)).length} messages under ${JSON.stringify(start)} and room of ${held}px, asked ${JSON.stringify(log.asked)}`);
          // Half the way to the thread's first message at most: a move that
          // ends on it says nothing about a batch that should have come
          // before it.
          const far = form === "desktop" ? 1500 : 1200;
          let frames = 0;
          let moves = 0;
          for (; moves < 90 && await line(p, v); moves += 1) {
            const had = await ids(p, v);
            const step = Math.max(200, Math.min(far, Math.floor((await reading(p, v)).above / 2)));
            const { list } = await up(h, opening, form, v, step, log);
            frames += list.length;
            const now = await ids(p, v);
            if (await line(p, v)) h.off(list, (f) => f.above > 0, "showed the first message of a thread that is not whole");
            const came = fx.ids.indexOf(had[0]) - fx.ids.indexOf(now[0]);
            assert(isRun(fx, now) && (came % BATCH === 0 || now[0] === fx.ids[0]), `a move up brought ${came} messages to a thread of ${now.length} from ${now[0]}`);
            assert(now.length === Math.min(BOUND, had.length + came) && now.slice(came).every((id, i) => id === had[i]), `a batch of ${came} left ${now.length} messages of the ${had.length} that stood, or moved them`);
          }
          assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(0, BOUND)), "the thread does not hold its first messages in order, up to the bound, after the last batch");
          const want = Array.from({ length: Math.ceil((fx.ids.length - 20) / 50) }, (_, i) => `?before=${fx.ids[fx.ids.length - 20 - 50 * i]}`);
          assert(JSON.stringify(log.asked) === JSON.stringify(want) && log.most === 1, `the batches asked ${JSON.stringify(log.asked)}, ${log.most} at once, want ${JSON.stringify(want)} one at a time`);
          await roomless(p, v);
          await toTop(h, p, v);
          await h.move(opening, form, -300);
          await sleep(500);
          const top = await reading(p, v);
          assert(top.top === 0 && top.id === fx.ids[0] && log.asked.length === want.length, `at the top of the whole thread the reader stands at ${top.top}px on ${top.id}, asked ${JSON.stringify(log.asked.slice(want.length))}`);
          return `room of ${held}px, ${want.length} batches by ${moves} moves up to the first message, ${frames} frames with the message read moving with the reader alone, nothing asked after and no room left`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a batch that answers slowly shows Loading earlier messages at the top and nothing to press, is asked for once however the reader moves, and lands with the message read still on every frame`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        const log = asks(p, v);
        await p.route((url) => url.pathname === `${v.path}/messages`, async (route) => {
          await sleep(2500);
          await route.continue().catch(() => {});
        });
        try {
          await h.landed(p, v.url, v.ready);
          await toTop(h, p, v);
          await sleep(300);
          const waiting = await line(p, v);
          assert(waiting && waiting.hint && waiting.seen && waiting.text === "Loading earlier messages" && !waiting.pressable && log.asked.length === 1, `while the batch is on its way the line reads ${JSON.stringify(waiting)}, asked ${JSON.stringify(log.asked)}`);
          assert((await reading(p, v)).above <= 0, `the reader waits ${(await reading(p, v)).above}px below the thread's first message`);
          await h.move(opening, form, -300);
          assert(log.asked.length === 1, `a move up at the top asked again: ${JSON.stringify(log.asked)}`);
          await h.still(p);
          const at = await reading(p, v);
          const over = await line(p, v);
          assert(at.above < -200 && over.hint && over.seen, `up in the room, ${-at.above}px over the thread's first message, the line reads ${JSON.stringify(over)}`);
          await probe(p, at.id);
          await p.waitForFunction(({ sel }) => document.querySelectorAll(sel).length > 20, { sel: messages(v) }, { timeout: 15000 });
          await sleep(1500);
          await h.sampling(p, false);
          const list = (await h.frames(p)).filter((f) => f.screen !== null);
          assert(list.length > 10, `only ${list.length} frames through the wait and the batch`);
          h.off(list, (f) => Math.abs(f.screen - at.screen) <= 2, `moved the message read off ${at.screen}px`);
          const stands = list.filter((f) => f.count === 70);
          const grown = stands.filter((f) => Math.abs(f.over - stands[0].over) > 1);
          assert(stands.length > 3 && !grown.length, `the batch above the message read changed its height on ${grown.length} of ${stands.length} frames after it came in: ${JSON.stringify(grown.slice(0, 3))}`);
          const after = await line(p, v);
          assert(after && !after.hint && (await ids(p, v)).length === 70 && log.asked.length === 1 && log.most === 1, `after the batch the line reads ${JSON.stringify(after)} over ${(await ids(p, v)).length} messages, asked ${JSON.stringify(log.asked)}`);
          return `the hint stood at the top and up in the room, one request, ${list.length} frames with the message read at ${at.screen}px`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a load that fails shows one error and no hint, is not asked for again while the reader stands or goes on with the move, and is by a move up after a pause, at the top by the input alone`, async () => {
        const opening = await h.opened(browser, engine, bag, options, v.options);
        const { ctx, page: p } = opening;
        const log = asks(p, v);
        let failing = true;
        await p.route((url) => url.pathname === `${v.path}/messages`, (route) => (failing ? route.fulfill({ status: 500, contentType: "text/plain", body: "The batch broke." }) : route.continue()));
        try {
          await h.landed(p, v.url, v.ready);
          await toTop(h, p, v);
          await sleep(1200);
          const failed = await line(p, v);
          const shown = await toasts(p);
          assert(log.asked.length === 1 && failed && !failed.hint && shown.length === 1 && shown[0].includes("The batch broke.") && (await ids(p, v)).length === 20, `after the failed load asked ${JSON.stringify(log.asked)}, the line ${JSON.stringify(failed)}, toasts ${JSON.stringify(shown)}`);
          await p.$eval(v.scroll, async (s) => {
            for (let i = 0; i < 25; i += 1) {
              s.dispatchEvent(new WheelEvent("wheel", { deltaY: -120, bubbles: true }));
              await new Promise((r) => setTimeout(r, 40));
            }
          });
          await sleep(300);
          assert(log.asked.length === 2, `a second of moving up at the top after a pause asked ${log.asked.length - 1} times, want once`);
          failing = false;
          await sleep(600);
          const at = await reading(p, v);
          await h.move(opening, form, -200);
          await p.waitForFunction(({ sel }) => document.querySelectorAll(sel).length > 20, { sel: messages(v) }, { timeout: 15000 });
          await sleep(500);
          const screen = await p.evaluate((id) => Math.round(document.getElementById(`message-${id}`).getBoundingClientRect().top), at.id);
          const went = screen - at.screen;
          assert(log.asked.length === 3 && log.most === 1 && (await ids(p, v)).length === 70 && went >= -2 && went <= 202, `the move up after the failure asked ${JSON.stringify(log.asked)}, ${(await ids(p, v)).length} messages, the message read went from ${at.screen}px to ${screen}px`);
          return "one error, one request per move up after a pause, the batch in once the load answers";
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
          await loadAll(h, p, v, 2);
          const loaded = await ids(p, v);
          assert(loaded.length === 20 + 2 * BATCH, `two moves to the top left ${loaded.length} messages`);
          // Far enough below the thread's first message that the move there
          // brings no batch: one more past the bound would cost the end.
          const target = loaded[70];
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
          fx.ids = [...fx.ids, ...after.slice(-2)];
          assert(pulls.length && pulls.every((pull) => /^\?from=[0-9a-f]+$/.test(pull.query) && pull.messages <= 24), `the pulls read ${JSON.stringify(pulls)}`);
          return `${list.length} frames still, ${pulls.length} pulls of ${pulls.map((pull) => pull.messages).join(", ")} messages`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a message above the window lands by its address${v.who === "owner" ? " and by the old whole thread's address" : ""}, also right above it, with the batch that starts at it and nothing else, and a move up from it brings the batch before with the message where the reader left it`, async () => {
        const out = [];
        const near = ["the address of one right above the window", fx.ids.length - 24, ""];
        const addresses = v.who === "owner" ? [["its address", 12, ""], near, ["the old ?all=1 address", 3, "?all=1"]] : [["its address", 12, ""], near];
        for (const [name, at, query] of addresses) {
          const target = fx.ids[at];
          const opening = await h.opened(browser, engine, bag, options, v.options);
          const { ctx, page: p } = opening;
          const log = asks(p, v);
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
            assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(at, at + BATCH)), `${name}: the thread holds ${(await ids(p, v)).length} messages, want the batch from the message on`);
            assert(log.asked.length === 1 && log.asked[0] === `?from=${target}`, `${name}: the batches asked ${JSON.stringify(log.asked)}`);
            const over = await line(p, v);
            assert(over && over.url.endsWith(`?before=${target}`) && !over.hint, `${name}: the line over the thread reads ${JSON.stringify(over)}`);
            out.push(`${name} on ${list.length} frames`);
            if (name !== "its address") continue;
            const { moved } = await up(h, opening, form, v, 300, log);
            assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(0, at + BATCH)) && !(await line(p, v)) && log.asked.length === 2 && log.asked[1] === `?before=${target}`, `${name}: after a move up the thread holds ${(await ids(p, v)).length} messages, asked ${JSON.stringify(log.asked)}`);
            out.push(`a move up from it brought the ${at} before, the message ${moved}px down with the reader`);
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
          if (foreign === undefined) await h.stall(p, v.path, target, STALLED);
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
            // The browser may paint before the parse reached the stall. Without
            // the message there is nothing to stand on yet, and with less than a
            // screen under it the message stands as high as the thread scrolls.
            const parsing = (f) => !f.defined && f.count < STALLED && (f.probe === null ? f.count === 0 : f.rest <= 2);
            assert(list.some((f) => !f.defined && f.probe !== null), `${name}: no frame held the message before the element upgraded`);
            h.off(list, (f) => parsing(f) || (f.probe !== null && Math.abs(f.probe) <= 4 && f.blank === 0), `${name}: stood off the message or left one undrawn on screen`);
            assert(!batches.length, `${name}: the batches asked ${JSON.stringify(batches)}`);
            const end = fx.ids.length - at > BOUND ? at + BATCH : fx.ids.length;
            assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(at, end)), `${name}: the thread holds ${(await ids(p, v)).length} messages, want the ${end - at} from the message on`);
            const over = await line(p, v);
            assert(over && over.url.endsWith(`?before=${target}`) && !over.hint, `${name}: the line over the thread reads ${JSON.stringify(over)}`);
            const under = await p.$eval(v.scroll, (s) => { const l = s.querySelector("[data-assistant-later]"); return { shown: !l.hidden, count: Number(l.getAttribute("data-assistant-later-count")), room: Number(s.querySelector("[data-assistant-later-space]")?.getAttribute("data-assistant-later-space") ?? 0) }; });
            assert(under.shown === end < fx.ids.length && under.count === fx.ids.length - end && under.room > 0 === end < fx.ids.length, `${name}: under a thread that ends ${fx.ids.length - end} messages before the end the line reads ${JSON.stringify(under)}`);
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
          await loadAll(h, p, v);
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

    await run(`${who}tall screen: a window shorter than the screen brings the batch before by itself until the thread reaches below its top, at the end on every frame, and asks for no more`, async () => {
      const opening = await h.opened(browser, engine, bag, { viewport: { width: 1200, height: 3000 } }, v.options);
      const { ctx, page: p } = opening;
      const log = asks(p, v);
      try {
        await p.goto(v.url, { waitUntil: "domcontentloaded" });
        await p.waitForSelector(v.ready, { timeout: 20000 });
        await p.waitForFunction(({ sel }) => document.querySelectorAll(sel).length > 20, { sel: messages(v) }, { timeout: 15000 });
        await sleep(900);
        await h.sampling(p, false);
        const list = await h.frames(p);
        const short = list.filter((f) => f.count === 20 && f.above < 0);
        assert(short.length > 0, "the window of 20 messages reached the top of the screen, the check says nothing");
        h.off(list, (f) => f.rest <= 2 && !f.button, "stood off the end or showed the jump to it");
        const now = await reading(p, v);
        assert((await ids(p, v)).length === 70 && log.asked.length === 1 && log.most === 1 && now.above > 0 && await line(p, v), `the thread holds ${(await ids(p, v)).length} messages and starts ${now.above}px above the top of the screen after ${JSON.stringify(log.asked)}`);
        return `${short.length} frames short of the screen, one batch, ${list.length} frames at the end`;
      } finally {
        await ctx.close();
      }
    });

    await run(`${who}desktop: the keys that scroll up bring the earlier messages too, Home all of them and the first message to the top, with one more Home where the last batch found too little room`, async () => {
      const opening = await h.opened(browser, engine, bag, forms.find(([form]) => form === "desktop")[1], v.options);
      const { ctx, page: p } = opening;
      const log = asks(p, v);
      try {
        await h.landed(p, v.url, v.ready);
        const at = await p.$eval(v.scroll, (s) => {
          const r = s.getBoundingClientRect();
          return { x: r.right - 24, y: r.top + r.height / 2 };
        });
        await p.mouse.click(at.x, at.y);
        for (let i = 0; i < 12 && (await ids(p, v)).length === 20; i += 1) {
          await p.keyboard.press("PageUp");
          await sleep(250);
        }
        const paged = (await ids(p, v)).length;
        assert(paged === 70 && log.asked.length === 1, `Page Up brought the thread to ${paged} messages by ${JSON.stringify(log.asked)}`);
        // A batch too tall for its room starts above the scroller's top until
        // the reader rests, Home would stop there.
        await sleep(600);
        await p.keyboard.press("Home");
        await p.waitForFunction(({ sel, id }) => document.querySelector(sel).dataset.messageId === id, { sel: messages(v), id: fx.ids[0] }, { timeout: 15000 });
        await roomless(p, v);
        await h.still(p);
        // The last batch came into less room than it takes with the thread's
        // first message in view: that one kept its place, so the batch's
        // start stood above the scroller's top until the reader rested.
        const short = (await reading(p, v)).top;
        if (short) {
          await p.keyboard.press("Home");
          await h.still(p);
        }
        const top = await reading(p, v);
        const want = Math.ceil((fx.ids.length - 20) / 50);
        assert(log.asked.length === want && log.most === 1 && !(await line(p, v)) && top.top === 0 && top.id === fx.ids[0], `Home asked ${JSON.stringify(log.asked)}, ${log.most} at once, and left the reader ${top.top}px below the top on ${top.id}`);
        return `Page Up brought the batch before, Home the other ${want - 1} and the first message to the top${short ? `, by one more Home from ${short}px below it` : ""}`;
      } finally {
        await ctx.close();
      }
    });

    // At full speed a batch lands under a finger's fling, and whatever moves
    // the page then reads as the reader's own scroll. A frame is timed by its
    // own start, so a frame a batch made long says nothing against the fling.
    if (engine === "chromium") await run(`${who}phone: flings up at full speed bring every batch under the moving finger, the thread's first message never in view before the first message of all, the message read moving no faster than the fling and never back`, async () => {
      const opening = await h.opened(browser, engine, bag, forms.find(([form]) => form === "phone")[1], v.options);
      const { ctx, page: p } = opening;
      const log = asks(p, v);
      try {
        await opening.cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
        await h.landed(p, v.url, v.ready);
        let moving = 0;
        let frames = 0;
        let flings = 0;
        for (let last = null; await line(p, v); flings += 1) {
          // How far a fling runs is up to the host, so they go on for as long as the reader moves.
          const at = await reading(p, v);
          if (at.top === last) break;
          last = at.top;
          await probe(p, at.id);
          await fling(opening, v, 600);
          await sleep(1300);
          for (let i = 0; i < 200 && log.flying; i += 1) await sleep(50);
          await h.sampling(p, false);
          const list = (await h.frames(p)).filter((f) => f.screen !== null);
          const speed = (i) => (list[i].screen - list[i - 1].screen) / Math.max(1, list[i].time - list[i - 1].time);
          const calm = list.map((f, i) => (i && f.count === list[i - 1].count ? speed(i) : 0));
          const fastest = Math.max(0.5, ...calm);
          for (let i = 1; i < list.length; i += 1) {
            if (list[i].count === list[i - 1].count) continue;
            const ms = Math.max(1, list[i].time - list[i - 1].time);
            assert(list[i].screen >= list[i - 1].screen - 2 && speed(i) <= 2 * fastest + 4 / ms, `fling ${flings + 1}: the frame a batch came in on moved the message read from ${list[i - 1].screen}px to ${list[i].screen}px in ${Math.round(ms)}ms, the fling's fastest frame ran ${Math.round(fastest * 100) / 100}px/ms`);
            if (speed(i) > 0.3) moving += 1;
          }
          if (await line(p, v)) h.off(list, (f) => f.above > 0, `showed the first message of a thread that is not whole, fling ${flings + 1}`);
          frames += list.length;
        }
        assert(JSON.stringify(await ids(p, v)) === JSON.stringify(fx.ids.slice(0, BOUND)), `the thread holds ${(await ids(p, v)).length} messages from ${(await ids(p, v))[0]} after ${flings} flings, want its first ${BOUND}`);
        const want = Math.ceil((fx.ids.length - 20) / 50);
        const end = await p.evaluate(() => !document.querySelector("[data-chat-end]").hidden);
        assert(log.asked.length === want && log.most === 1 && moving > 0 && end, `asked ${JSON.stringify(log.asked)}, ${log.most} at once, ${moving} batches under a moving finger, the jump to the end ${end ? "shows" : "is gone"}`);
        return `${want} batches by ${flings} flings, ${moving} under the moving finger, ${frames} frames`;
      } finally {
        await ctx.close();
      }
    });

    // Chromium keeps the place under its own fling, so the run is played by
    // scripted, whose scroller takes no write of the page's. A batch answers
    // after 400ms, long enough for the run to pass the thread's first message
    // and stand in the room over it. This pins what the page does, not what
    // iOS does.
    if (engine === "chromium") await run(`${who}phone, a scroller that puts itself at its own place on every frame of a run, with the browser's anchoring and with none: a nudge up brings one batch into room too short for it and a run through three batches finds each in the moment it answers, nothing is written to the scroller under the finger or the run, the message read moves with the run alone on every frame, a reader up in the room sees Loading earlier messages, nothing is asked in the seconds after, and the room is set right at rest or under the next finger with the message read still`, async () => {
      const out = [];
      for (const [name, anchors] of [["anchoring", true], ["no anchoring", false]]) {
        const opening = await h.opened(browser, engine, bag, forms.find(([form]) => form === "phone")[1], v.options);
        const { ctx, page: p } = opening;
        const log = asks(p, v);
        await p.route((url) => url.pathname === `${v.path}/messages`, async (route) => {
          await sleep(400);
          await route.continue().catch(() => {});
        });
        try {
          await opening.cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
          await counted(p);
          if (!anchors) await unanchored(p);
          await h.landed(p, v.url, v.ready);
          const start = { ...(await reading(p, v)), room: await room(p, v), anchor: await p.$eval(`${v.log} > :first-child`, (n) => getComputedStyle(n).overflowAnchor) };
          assert(start.room > 0 && start.above > 0 && (anchors || start.anchor === "none") && !log.asked.length, `${name}: the page opens ${JSON.stringify(start)}, asked ${JSON.stringify(log.asked)}, the check says nothing`);

          const still = async (ran, what) => {
            await probe(p, ran.id);
            await sleep(2500);
            await h.sampling(p, false);
            const after = (await h.frames(p)).filter((f) => f.screen !== null);
            const moved = after.filter((f) => Math.abs(f.screen - ran.screen) > 2);
            assert(after.length > 10 && !moved.length, `${name}: ${what} the message read left its ${ran.screen}px on ${moved.length} of ${after.length} frames: ${JSON.stringify(moved.slice(0, 3))}`);
            return after.length;
          };
          const alone = (ran, what) => {
            const off = ran.frames.filter((f) => Math.abs(f.off) > 1);
            assert(!ran.writes && !ran.fought && !off.length, `${name}: ${what} of ${ran.went}px in ${ran.ms}ms, the page wrote the scroller ${ran.writes} times (${ran.by.join(", ")}), ${ran.fought} frames found it moved under the run, the message read stood off the run's place on ${off.length} of ${ran.frames.length} frames: ${JSON.stringify(off.slice(0, 3))}`);
          };

          const nudge = await scripted(p, v.scroll, messages(v), 250);
          alone(nudge, "a nudge");
          const under = nudge.frames.filter((f) => f.count === 70).length;
          assert(under > 10 && nudge.space < 0 && log.asked.length === 1 && nudge.waits.length === 1 && nudge.waits[0] <= 250, `${name}: the nudge's batch stood on ${under} of ${nudge.frames.length} frames of the run, ${nudge.waits}ms after its answer, in room of ${start.room}px that is ${nudge.space}px after it, asked ${JSON.stringify(log.asked)}`);
          const rested = await still(nudge, "after the nudge");
          const settled = await room(p, v);
          const writes = await p.evaluate(() => window.__writes.n);
          assert(log.asked.length === 1 && log.most === 1 && (await ids(p, v)).length === 70 && settled > 0 && (anchors || writes > 0), `${name}: in the seconds after the nudge the page asked ${JSON.stringify(log.asked)}, holds ${(await ids(p, v)).length} messages, room of ${settled}px, wrote the scroller ${writes} times`);
          out.push(`${name}: a nudge of ${nudge.went}px, nothing written, the batch ${nudge.waits[0]}ms after its answer into room ${-nudge.space}px short, set to ${settled}px at rest with ${writes} writes, ${rested} frames still, nothing more asked`);

          // Five screens below the thread's first message, where no batch is
          // asked for yet, by the reader's own move.
          await p.$eval(v.scroll, (s, sel) => {
            s.dispatchEvent(new WheelEvent("wheel", { deltaY: -600, bubbles: true }));
            window.__writes.own = true;
            s.scrollTop -= s.getBoundingClientRect().top - s.querySelector(sel).getBoundingClientRect().top - 5 * s.clientHeight;
            window.__writes.own = false;
          }, v.log);
          await h.still(p);
          await sleep(500);
          assert(log.asked.length === 1, `${name}: five screens below the thread's first message the page asked ${JSON.stringify(log.asked.slice(1))}`);
          const before = await room(p, v);
          const run3 = await scripted(p, v.scroll, messages(v), 10500);
          alone(run3, "a run");
          for (let i = 0; i < 100 && log.flying; i += 1) await sleep(50);
          const came = log.asked.length - 1;
          const up = run3.frames.filter((f) => f.room);
          const dark = up.filter((f) => !f.hint);
          const late = run3.waits.filter((ms) => ms > 250);
          assert(came >= 3 && log.most === 1 && run3.waits.length >= 3 && !late.length && up.length > 5 && !dark.length && await line(p, v), `${name}: the run brought ${came} batches, ${log.most} at once, ${JSON.stringify(run3.waits)}ms after their answers, ${up.length} frames up in the room, ${dark.length} of them without the line Loading earlier messages`);
          // The run left far more room than the messages before the thread
          // take. A finger that comes down holds the scroller, and the room
          // is set right under it, with no rest before.
          const touched = await p.$eval(v.scroll, (s) => {
            const space = () => Number(s.querySelector("[data-assistant-earlier-space]")?.dataset.assistantEarlierSpace ?? 0);
            const fire = (type, touches) => {
              const event = new Event(type, { bubbles: true });
              Object.defineProperty(event, "touches", { value: touches });
              s.dispatchEvent(event);
            };
            const before = space();
            fire("touchstart", [{ identifier: 1, target: s, clientX: 100, clientY: 300 }]);
            const under = space();
            fire("touchend", []);
            return { before, under };
          });
          assert(touched.under > 0 && touched.under < touched.before / 2, `${name}: under a finger that came down the room went from ${touched.before}px to ${touched.under}px`);
          const calm = await still(run3, "after the run and the finger");
          assert(log.asked.length === came + 1 && (await ids(p, v)).length === Math.min(BOUND, 20 + BATCH * (came + 1)) && isRun(fx, await ids(p, v)), `${name}: in the seconds after the run the page asked ${JSON.stringify(log.asked.slice(came + 1))} and holds ${(await ids(p, v)).length} messages`);
          out.push(`a run of ${run3.went}px in ${run3.ms}ms through ${came} batches, nothing written, each ${JSON.stringify(run3.waits)}ms after its answer, ${up.length} frames up in the room behind the line, room from ${before}px to ${run3.space}px and ${touched.under}px under the next finger, ${calm} frames still, nothing more asked`);
        } finally {
          await ctx.close();
        }
      }
      return out.join("; ");
    });
  }

  await require("./assistant-follow-drawn").drawnChecks({ browser, engine, bag, run, forms, h, fx, surfaces: surfaces(h, fx).filter((v) => v.who === "owner" || fx.link) });

  await run("the thread of five batches and its link are deleted again", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    if (fx.linkId) await h.postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" });
    await h.postJSON(page, `/assistants/${fx.id}`, { form: "delete" });
  });
}

module.exports = { pagingChecks, clip, fling, asks, BOUND };
