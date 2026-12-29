const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { relay } = require("./relay");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-follow.js runs these on a thread and new
// assistants of their own, on the owner's page and on a guest's of a link.
// Each check forces an order of things that otherwise comes by chance, on a
// busy host or a slow device. raceChecks covers:
// - an answer whose frames the browser draws one by one, the end followed on
//   every frame, on a desktop and a phone,
// - a thread that gets a pixel shorter per frame while the reader comes down
//   to its end, and one that gets shorter under a hand that rests a little
//   above it: the reader stands at the end and is followed again,
// - a thread at its bound, the end followed on every frame when the messages
//   that come are as tall as those that leave, and when the room over the
//   thread comes out a pixel short, what the browser's rounding does now and
//   then,
// - the end of a first answer that arrives after the signal of the same moment,
//   and one the page missed with its stream: the head shows the new name,
// - an answer sent elsewhere that ends while the phone that reads it has no
//   connection, also with the next one running by the time it is back: the
//   phone shows it whole and as over.
// The instance's state directory has to be mounted at STATE_DIR.

const COUNT = 170;
const TALL = Array.from({ length: 14 }, (_, i) => `Line ${i} of a message that takes room on every screen.`).join("\n");
const STREAMED = ["ECHO_ANSWER", ...Array.from({ length: 8 }, (_, i) => `- line ${i + 1} of an answer that keeps coming`)].join("\n");
const SCROLL = "[data-assistant-scroll], [data-share-scroll]";
const LOG = "[data-assistant-log], [data-share-log]";

// seed writes the thread into the assistant's transcript the way the store
// holds it.
function seed(id) {
  const file = path.join(process.env.STATE_DIR, "assistant", "instances", id, "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const start = Date.UTC(2026, 10, 1, 8, 0, 0);
  doc.messages = Array.from({ length: COUNT }, (_, i) => ({
    id: i.toString(16).padStart(16, "0"), role: i % 2 ? "assistant" : "user", createdAt: new Date(start + i * 60000).toISOString(), state: "complete",
    ...(i % 2 ? { runId: `r${i}` } : {}), content: i > COUNT - 6 ? `Message ${i}\n${TALL}` : `Message ${i}`,
  }));
  doc.messageCount = doc.messages.length;
  doc.lastMessageAt = doc.messages.at(-1).createdAt;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc));
  fs.renameSync(`${file}.seed`, file);
}

// streamed changes how an assistant's stream reaches the page: drawn is how
// many frames the browser draws between two of the stream's, late how many ms
// the end of an answer is held back. The signals of /events that the
// assistants moved then come while the answer runs, never before its start.
// lost drops that end, and the stream connects anew instead.
const streamed = (page, { drawn = 0, late = 0, lost = false }) => page.addInitScript(({ drawn, late, lost }) => {
  const add = EventSource.prototype.addEventListener;
  const paint = () => new Promise((done) => {
    let left = drawn;
    const next = () => (left-- > 0 ? requestAnimationFrame(next) : setTimeout(done));
    next();
  });
  let begin;
  const begun = new Promise((done) => { begin = done; });
  EventSource.prototype.addEventListener = function (type, fn, ...rest) {
    if (late && type === "dc") return add.call(this, type, (event) => { if (/"type":"assistant"/.test(event.data)) void begun.then(() => fn(event)); else fn(event); }, ...rest);
    if (type !== "assistant") return add.call(this, type, fn, ...rest);
    let last = Promise.resolve();
    return add.call(this, type, (event) => {
      const wait = /"kind":"end"/.test(event.data) ? late : 0;
      last = last.then(async () => {
        if (wait) await new Promise((done) => setTimeout(done, wait));
        if (wait && lost) this.dispatchEvent(new Event("open"));
        else fn(event);
        if (/"kind":"start"/.test(event.data)) begin();
        await paint();
      });
    }, ...rest);
  };
}, { drawn, late, lost });

// behind hands a pulled message to the page right after the page brought its
// reader to a new end, before the scroll of that move is told.
const behind = (page) => page.addInitScript((sel) => {
  const real = window.fetch;
  const moved = () => new Promise((done) => {
    const until = performance.now() + 1500;
    const look = () => {
      const scroller = document.querySelector(sel);
      const top = scroller.scrollTop;
      setTimeout(() => (scroller.scrollTop > top || performance.now() > until ? done() : requestAnimationFrame(look)));
    };
    requestAnimationFrame(look);
  });
  window.fetch = async (input, init) => {
    const response = await real(input, init);
    if (!/\/messages\/[0-9a-f]+$/.test(new URL(String(input), location.href).pathname)) return response;
    const body = await response.text();
    await moved();
    return { ok: response.ok, status: response.status, headers: response.headers, text: async () => body };
  };
}, SCROLL);

// pad gives the last message room at its foot, which the thread then loses.
const pad = (page, px) => page.$eval(LOG, (log, px) => { log.lastElementChild.style.paddingBottom = `${px}px`; }, px);

const stand = (page) => page.$eval(SCROLL, (s) => ({ rest: Math.round(s.scrollHeight - s.scrollTop - s.clientHeight), button: !document.querySelector("[data-chat-end]").hidden }));

async function raceChecks({ browser, engine, bag, page, run, forms, h }) {
  if (engine !== "chromium") return;
  const fx = {};
  const made = [];
  const assistant = async () => {
    const { id } = await h.postJSON(page, "/assistants/new", { form: "new", coder: "claude" });
    assert(id, "no assistant was made");
    made.push(id);
    return id;
  };
  const share = async (id) => {
    const res = await h.postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `races-${h.TAG}-${made.length}`], ["assistant", id]]);
    const link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    assert(res.ok && link, `making the link answered ${res.status}`);
    (fx.links ||= []).push((res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1]);
    return link;
  };

  await run(`the owner builds a thread of ${COUNT} messages for the races and shares it`, async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the README");
    fx.id = await assistant();
    await h.say(page, fx.id, `MAGIC ${h.TAG} races`);
    seed(fx.id);
    fx.link = await share(fx.id);
  });
  if (!fx.link) return;

  const surfaces = [
    { who: "owner", url: `${BASE}/assistants/${fx.id}`, ready: h.READY.owner, options: {} },
    { who: "guest", url: `${fx.link}/assistants/${fx.id}`, ready: h.READY.guest, options: { owner: false } },
  ];
  // open is a page of a surface at the thread's end, sampling every frame.
  const open = async (v, options, { url = v.url, stream = null, late = false } = {}) => {
    const live = await h.opened(browser, engine, bag, options, v.options);
    if (stream) await streamed(live.page, stream);
    if (late) await behind(live.page);
    await h.landed(live.page, url, v.ready);
    await h.sampling(live.page, true);
    const at = await stand(live.page);
    assert(at.rest <= 2 && !at.button, `the page opened ${at.rest}px off the end`);
    return live;
  };
  const send = (message) => h.postJSON(page, `/assistants/${fx.id}`, { form: "message", message });
  const atEnd = async (p) => {
    const list = await h.frames(p);
    assert(list.length > 5, `only ${list.length} frames were sampled`);
    h.off(list, (f) => f.rest <= 2 && !f.button, "stood off the end or showed the button");
    return list.length;
  };
  // followed sends a message from elsewhere and reads the reader at the end on
  // every frame until its answer stands.
  const followed = async (p, words) => {
    await h.frames(p);
    await send(words);
    await h.waitIdle(page, fx.id);
    await p.waitForFunction((log) => {
      const last = document.querySelector(log).lastElementChild;
      return last.dataset.role === "assistant" && last.dataset.state === "complete" && !document.querySelector("dc-assistant, dc-share-chat").hasAttribute("running");
    }, LOG, { timeout: 40000 });
    await sleep(600);
    return atEnd(p);
  };

  for (const v of surfaces) {
    const who = v.who === "owner" ? "" : "guest ";
    for (const [form, options] of forms) {
      await run(`${who}${form}: an answer the browser draws frame by frame is followed on every frame`, async () => {
        const { ctx, page: p } = await open(v, options, { stream: { drawn: 2 } });
        try {
          return `${await followed(p, STREAMED)} frames at the end`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a thread that gets shorter while the reader comes down to its end follows them there`, async () => {
        const live = await open(v, options);
        const { ctx, page: p } = live;
        try {
          await pad(p, 300);
          await sleep(300);
          await h.move(live, form, -300);
          await h.still(p);
          const up = await stand(p);
          assert(up.rest > 150 && up.button, `the move up left the reader ${up.rest}px off the end, button ${up.button}`);
          await p.$eval(SCROLL, (s, log) => {
            const last = s.querySelector(log).lastElementChild;
            let left = 300;
            const shrink = () => {
              if (s.scrollHeight - s.scrollTop - s.clientHeight <= 1) return;
              left -= 1;
              last.style.paddingBottom = `${left}px`;
              requestAnimationFrame(shrink);
            };
            requestAnimationFrame(shrink);
          }, LOG);
          await h.move(live, form, form === "desktop" ? 3000 : up.rest + 60);
          await sleep(900);
          const down = await stand(p);
          assert(down.rest <= 2 && !down.button, `down at ${down.rest}px off the end the page does not follow, button ${down.button}`);
          return `followed again, ${await followed(p, `MAGIC ${h.TAG} ${who}${form} shorter`)} frames at the end`;
        } finally {
          await ctx.close();
        }
      });

      await run(`${who}${form}: a thread that gets shorter under a hand resting above its end follows the reader it brought there`, async () => {
        const live = await open(v, options);
        const { ctx, page: p } = live;
        try {
          await pad(p, 60);
          await sleep(300);
          const box = await p.$eval(SCROLL, (s) => { const r = s.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; });
          // The desktop's thread gets shorter in the frame the wheel moved it.
          const shorten = (wait) => p.$eval(SCROLL, (s, { log, wait }) => {
            const rest = () => Math.round(s.scrollHeight - s.scrollTop - s.clientHeight);
            window.__up = null;
            const cut = () => {
              window.__up = { rest: rest(), button: !document.querySelector("[data-chat-end]").hidden };
              s.querySelector(log).lastElementChild.style.paddingBottom = "0px";
            };
            if (wait) s.addEventListener("scroll", cut, { once: true });
            else cut();
          }, { log: LOG, wait });
          const touch = (type, y) => live.cdp.send("Input.dispatchTouchEvent", { type, touchPoints: y === null ? [] : [{ x: box.x, y }] });
          if (form === "desktop") {
            await p.mouse.move(box.x, box.y);
            await shorten(true);
            await p.mouse.wheel(0, -30);
            await sleep(100);
          } else {
            await touch("touchStart", box.y);
            for (let i = 1; i <= 6; i += 1) {
              await touch("touchMove", box.y + 8 * i);
              await sleep(20);
            }
            await sleep(100);
            await shorten(false);
            await sleep(100);
            await touch("touchEnd", null);
          }
          const up = await p.evaluate(() => window.__up);
          assert(up && up.rest > 2 && up.rest < 60 && up.button, `the hand left the reader ${up?.rest}px off the end, button ${up?.button}`);
          await sleep(900);
          const down = await stand(p);
          assert(down.rest <= 2 && !down.button, `${down.rest}px off the end the page does not follow, button ${down.button}`);
          return `from ${up.rest}px above the end, ${await followed(p, `MAGIC ${h.TAG} ${who}${form} rested`)} frames at the end`;
        } finally {
          await ctx.close();
        }
      });
    }

    if (v.who === "owner") await run("desktop: the head takes the name of the reader's own first message when the answer's end was lost with the stream", async () => {
      const id = await assistant();
      const { ctx, page: p } = await h.opened(browser, engine, bag, forms[0][1], v.options);
      try {
        await streamed(p, { late: 400, lost: true });
        await h.landed(p, `${BASE}/assistants/${id}`, v.ready);
        const words = `MAGIC ${h.TAG} named here`;
        await p.fill("[data-assistant-input]", words);
        await p.press("[data-assistant-input]", "Enter");
        await p.waitForSelector('[data-role="assistant"][data-state="complete"]', { timeout: 40000 });
        await sleep(2500);
        const name = await p.$eval("[data-assistant-title]", (n) => n.textContent.trim());
        assert(name === words && !(await p.$("dc-assistant[running]")), `the head reads ${name} after the answer`);
      } finally {
        await ctx.close();
      }
    });

    await run(`${who}desktop: the head takes the name of a first message sent elsewhere, also when the answer's end comes after the signal`, async () => {
      const id = await assistant();
      const url = v.who === "owner" ? `${BASE}/assistants/${id}` : `${await share(id)}/assistants/${id}`;
      const live = await h.opened(browser, engine, bag, forms[0][1], v.options);
      const { ctx, page: p } = live;
      try {
        await streamed(p, { late: 400 });
        await h.landed(p, url, v.ready);
        const name = () => p.$eval("[data-assistant-title], [data-share-title]", (n) => n.textContent.trim());
        assert(await name() === "New assistant", `the head opened with ${await name()}`);
        const words = `MAGIC ${h.TAG} named ${v.who}`;
        await h.postJSON(page, `/assistants/${id}`, { form: "message", message: words });
        await p.waitForSelector('[data-role="assistant"][data-state="complete"]', { timeout: 40000 });
        await sleep(2500);
        assert(await name() === words, `the head reads ${await name()} after the answer`);
      } finally {
        await ctx.close();
      }
    });
  }

  for (const v of surfaces) {
    await run(`${v.who === "owner" ? "" : "guest "}phone: an answer sent elsewhere that ended while the connection was gone stands whole and over once it is back`, async () => {
      const id = await assistant();
      const link = v.who === "owner" ? "" : new URL(await share(id)).pathname;
      const line = await relay();
      // The console of a page without a connection is full of errors.
      const { ctx, page: p } = await h.opened(browser, engine, { consoleErrors: [], pageErrors: bag.pageErrors }, forms[1][1], v.options);
      const answer = (words, lines) => h.postJSON(page, `/assistants/${id}`, { form: "message", message: ["ECHO_ANSWER", ...Array.from({ length: lines }, (_, i) => `- ${words} ${i + 1} of ${lines}`)].join("\n") });
      const read = () => p.evaluate((log) => ({
        running: document.querySelector("dc-assistant, dc-share-chat").hasAttribute("running"),
        answers: [...document.querySelectorAll(`:is(${log}) > [data-role="assistant"]`)].map((n) => `${n.dataset.state} ${n.querySelector("[data-assistant-text]").innerText.trim().split("\n").at(-1)}`),
      }), LOG);
      const shows = (words) => p.waitForFunction(({ log, words }) => [...document.querySelectorAll(`:is(${log}) > [data-role="assistant"]`)].at(-1)?.innerText.includes(words), { log: LOG, words }, { timeout: 20000 });
      // settled waits for the page to be right and then for it to stay so.
      const settled = async (right, what) => {
        let now;
        for (const end = Date.now() + 12000; Date.now() < end; await sleep(200)) if (right(now = await read())) break;
        await sleep(500);
        now = await read();
        assert(right(now), `${what}: ${JSON.stringify(now)}`);
      };
      try {
        await h.landed(p, `${line.origin}${link}/assistants/${id}`, v.ready);
        await answer("first", 12);
        await shows("first 3 of 12");
        line.drop();
        await h.waitIdle(page, id);
        const lost = await read();
        assert(lost.running && lost.answers.length === 1 && lost.answers[0].startsWith("streaming") && !lost.answers[0].includes("12 of 12"), `without a connection the page read ${JSON.stringify(lost)}, the check says nothing`);
        line.restore();
        await settled((now) => !now.running && now.answers.length === 1 && now.answers[0] === "complete first 12 of 12", "back after the end the page reads");
        await answer("second", 12);
        await shows("second 3 of 12");
        line.drop();
        await h.waitIdle(page, id);
        await answer("third", 40);
        await sleep(1000);
        line.restore();
        await settled((now) => now.running && now.answers.length === 3 && now.answers[1] === "complete second 12 of 12" && /^streaming .*third/.test(now.answers[2]), "back under the next answer the page reads");
        return "whole and over after its end and under the next answer";
      } finally {
        await h.postJSON(page, `/assistants/${id}`, { form: "cancel" }).catch(() => {});
        await ctx.close();
        line.close();
      }
    });
  }

  // Of messages all as tall the one that comes leaves the thread as tall as it
  // was, and beside a turn that says nothing nothing else moves it. A room a
  // pixel short moves the reader up by it, right behind a move of the page.
  const bound = [
    ["messages as tall as those that leave", `SLOW ${h.TAG}`, "[data-assistant-log] > * { height: 80px; overflow: hidden; }", false],
    ["messages under a room that comes out a pixel short", STREAMED, "[data-assistant-log] > :nth-child(2) { margin-top: -1px; }", true],
  ];
  for (const [what, turn, css, late] of bound) {
    await run(`desktop: at the bound ${what} keep the reader at the end on every frame`, async () => {
      const ids = await h.threadIDs(page, surfaces[0].url);
      const { ctx, page: p } = await open(surfaces[0], forms[0][1], { url: `${surfaces[0].url}?from=${ids.at(-150)}`, late });
      try {
        const held = () => p.$eval(LOG, (log) => ({ count: log.children.length, first: log.firstElementChild.dataset.messageId }));
        const before = await held();
        assert(before.count === 150, `the page holds ${before.count} messages`);
        await p.addStyleTag({ content: css });
        await send(turn);
        await p.waitForFunction((log) => /still working|line 1 of/.test(document.querySelector(log).lastElementChild.textContent), LOG, { timeout: 20000 });
        await sleep(300);
        await h.frames(p);
        for (let n = 1; n <= 4; n += 1) {
          await send(`MAGIC ${h.TAG} bound ${n}`);
          await sleep(600);
        }
        const count = await atEnd(p);
        const after = await held();
        const left = ids.indexOf(after.first) - ids.indexOf(before.first);
        assert(after.count === 150 && left >= 6, `the thread holds ${after.count} messages, ${left} left, the check says nothing`);
        return `${count} frames at the end while ${left} messages left`;
      } finally {
        await h.postJSON(page, `/assistants/${fx.id}`, { form: "cancel" }).catch(() => {});
        await sleep(500);
        await h.waitIdle(page, fx.id);
        await ctx.close();
      }
    });
  }

  await run("the races' assistants and links are deleted again", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    for (const id of fx.links || []) if (id) await h.postAs(page, `/settings/sharing/${id}`, { form: "revoke" });
    for (const id of made) await h.postJSON(page, `/assistants/${id}`, { form: "delete" });
  });
}

module.exports = { raceChecks };
