const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { clip, BOUND } = require("./assistant-follow-paging");
const { picture } = require("./assistant-follow-window");
const { watch } = require("./assistant-stress-page");
const { reproChecks } = require("./assistant-stress-repro");

// A stress test of a long thread's bounded window (dc/chat-earlier.js with
// dc/chat-follow.js): a reader zigzags wildly through 2000 messages with
// pictures, clips, long and short messages while batches are on their way in
// both directions, and the thread has to stay one whole. Chromium only.
//
// Every action comes from a seed the run prints, so a failure plays again with
// STRESS_SEED=<seed>. Per surface the reader does, at random:
// - phone (390x844, CDP touches): flings of random speed up and down, a
//   reversal in the middle of a fling, several flings in a row, a finger that
//   comes down on a fling and holds, a slow nudge,
// - desktop (1440x900): bursts of the wheel both ways, Page Up, Page Down,
//   Home and End,
// - both: a tap on Jump to the end in the middle of a move, a landing on a
//   random message by its address (#message-<id>, boosted and by a full
//   load, a notification's ?from= too), a message from elsewhere with a
//   streamed answer, the owner's own message through the composer from
//   wherever they stand, the screen changing its height, a move as a hand on the
//   scrollbar or a tap on the status bar makes it, seconds in which every
//   batch fails, and waits,
// - the editor's tab: another tab in front of it for a moment.
// The batches (GET .../messages) answer after 0 to 1500ms at random and one
// in twenty fails with a 500, the page's pulls of itself after 0 to 600ms.
// Runs whose seed divides by three run under a fourfold CPU throttle.
//
// The page checks itself on every frame (assistant-stress-page.js): the
// thread a run of the whole one in order, at most 150 messages, the message
// read in place, no write to the scroller under a scroll that runs, one
// batch at a time per side and none without reason. The runner adds, every
// few actions with all input stopped: the page comes to rest (nothing on its
// way, the scroller and the thread still for 2s) without a chain of batches
// and with the reader where they stood, and no reader rests in the empty
// room with nothing on its way. At the end of a run, with the batches at full
// speed: End (the button on a phone) shows the thread's true last message,
// and the top (Home, on a phone the move a tap on the status bar makes) its
// true first one.
//
// Surfaces: the owner's page on a phone and on a desktop, a guest's page of a
// link on a phone, an assistant tab in the editor (desktop).
//
// The bugs a run found each have a check of their own that plays them without
// chance (assistant-stress-repro.js), run before the seeded ones.
//
// Env: STRESS_SEED (seeds, comma separated, for every surface picked),
// STRESS_LONG=1 (five seeds a surface and 120 actions instead of one and 40),
// STRESS_STEPS (actions a run), STRESS_SURFACE (comma separated parts of
// surface names), STRESS_OUT (a mounted directory that takes what broke, with
// the page's last events, as stress-<surface>-<seed>.json).
//
// Instance: like assistant-follow.js's (tests/e2e/fakes first on PATH, a
// scratch HOME), with its state directory mounted at STATE_DIR: the runner
// writes the 2000 messages into the assistant's transcript itself. The run
// makes two assistants, a link and a project, and deletes them.

const SEEDED = 2000;
const TOL = 6;
const LONG = !!process.env.STRESS_LONG;
const STEPS = Number(process.env.STRESS_STEPS) || (LONG ? 120 : 40);
const OUT = process.env.STRESS_OUT || "";
const TAG = Date.now().toString(36).slice(-5);
const DESKTOP = { viewport: { width: 1440, height: 900 } };
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };

function random(seed) {
  let a = seed >>> 0;
  const next = () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  next.between = (low, high) => Math.floor(low + next() * (high - low + 1));
  next.pick = (list) => list[Math.floor(next() * list.length)];
  return next;
}

// seeds are the runs of a surface: the ones asked for, or fresh ones, every
// other of which divides by three and so runs throttled.
function seeds(surface) {
  if (process.env.STRESS_SEED) return process.env.STRESS_SEED.split(",").map((s) => Number(s.trim())).filter((n) => Number.isFinite(n));
  const base = (Date.now() % 100000000) + surface * 104729;
  return Array.from({ length: LONG ? 5 : 1 }, (_, i) => {
    const seed = base + i * 7919;
    const throttled = (surface + i) % 2 === 1;
    if (throttled) return seed - (seed % 3);
    return seed % 3 ? seed : seed + 1;
  });
}

async function postAs(page, url, body) {
  return page.evaluate(async ({ url, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: res.ok, status: res.status, text: await res.text() };
  }, { url, body });
}

async function postJSON(page, url, body) {
  const res = await postAs(page, url, body);
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text.trim().startsWith("{") ? JSON.parse(res.text) : {};
}

async function waitIdle(page, id) {
  const until = Date.now() + 60000;
  while (Date.now() < until) {
    const html = await page.evaluate(async (p) => (await fetch(p)).text(), `/assistants/${id}`);
    if (!/<dc-assistant\b[^>]*\srunning[\s>]/.test(html)) return;
    await sleep(300);
  }
  throw new Error(`the assistant ${id} never finished its turn`);
}

const transcript = (id) => path.join(process.env.STATE_DIR, "assistant", "instances", id, "transcript.json");
const threadIds = (id) => JSON.parse(fs.readFileSync(transcript(id), "utf8")).messages.map((m) => m.id);

// seed writes the long thread into the assistant's transcript the way the
// store holds it: ids that count up, answers of no line and of 120, two
// stretches of one line messages whose batches are shorter than four
// screens, a picture every eighth message and a clip every twenty second.
function seed(id, files) {
  const file = transcript(id);
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const start = Date.UTC(2026, 10, 1, 8, 0, 0);
  const short = (i) => (i >= 600 && i < 780) || (i >= 1300 && i < 1420);
  doc.messages = Array.from({ length: SEEDED }, (_, i) => {
    const message = { id: i.toString(16).padStart(16, "0"), role: i % 2 ? "assistant" : "user", createdAt: new Date(start + i * 60000).toISOString(), state: "complete" };
    if (i % 2 === 0) return { ...message, content: i % 14 === 6 && !short(i) ? `Question ${i}:\n${"a line of a long question that wraps on a phone\n".repeat(12)}` : `Question ${i}: what about part ${i / 2}?` };
    const count = short(i) ? 0 : i % 37 === 5 ? 120 : i % 11 === 3 ? 40 : (i * 7) % 19;
    const lines = [`**Answer ${i}**`, ...Array.from({ length: count }, (_, k) => `Line ${k} of answer ${i}, long enough to wrap on a phone's screen sooner or later.`)];
    if (i % 8 === 1 && !short(i)) lines.push("", `![picture ${i}](user-upload/${files[0].name})`);
    if (i % 22 === 3 && !short(i)) lines.push("", `![clip ${i}](user-upload/${files[1].name})`);
    return { ...message, runId: `r${i}`, content: lines.join("\n") };
  });
  doc.messageCount = doc.messages.length;
  doc.lastMessageAt = doc.messages.at(-1).createdAt;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc));
  fs.renameSync(`${file}.seed`, file);
  return doc.messages.map((m) => m.id);
}

// opened is a page of a surface under the page's own watch, with the batches
// slow and failing at random until chaos.on goes false.
async function opened(browser, bag, fx, v, seed, { calm = false, address = v.url } = {}) {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...(v.who === "guest" ? {} : { storageState: fx.state }), ...(v.form === "phone" ? PHONE : DESKTOP) });
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  const cdp = await ctx.newCDPSession(page);
  const rate = seed % 3 === 0 ? 4 : 1;
  await cdp.send("Emulation.setCPUThrottlingRate", { rate });
  await page.addInitScript(watch, { host: v.host, scroll: v.scroll, log: v.log, batches: "/messages", seeded: SEEDED, bound: BOUND, tol: TOL });
  const chaos = { on: !calm, rand: random(seed ^ 0x9e3779b9), asked: 0, failed: 0, down: 0 };
  await page.route((url) => url.pathname === `${v.path}/messages`, async (route) => {
    chaos.asked += 1;
    if (!chaos.on) return route.continue().catch(() => {});
    const wait = Math.floor(chaos.rand() * 1500);
    const fail = chaos.rand() < 0.05;
    await sleep(wait);
    if (!fail && Date.now() > chaos.down) return route.continue().catch(() => {});
    chaos.failed += 1;
    return route.fulfill({ status: 500, contentType: "text/plain", body: "stress: this batch failed" }).catch(() => {});
  });
  // The page's pulls of itself answer late too, they race the batches.
  const late = random(seed ^ 0x51ed270b);
  await page.route((url) => url.pathname === v.path || url.pathname === `${v.path}/tab`, async (route) => {
    if (chaos.on && route.request().headers()["x-dc-pull"]) await sleep(Math.floor(late() * 600));
    return route.continue().catch(() => {});
  });
  const live = { ctx, page, cdp, chaos, rate, v, found: [], counts: {}, tall: true };
  await v.land(live, address);
  return live;
}

const read = (live) => live.page.evaluate(() => window.__stress?.read?.() ?? null).catch(() => null);

async function arm(live, fx) {
  await live.page.evaluate((extra) => {
    const S = window.__stress;
    S.extra = extra;
    S.on = true;
  }, fx.all.slice(SEEDED));
}

// collect takes what the page found so far: a full load starts its watch
// anew.
async function collect(live) {
  const got = await live.page.evaluate(() => {
    const S = window.__stress;
    if (!S) return null;
    const out = { bad: S.bad.splice(0), n: { ...S.n }, seen: { ...S.seen } };
    for (const key of Object.keys(S.n)) S.n[key] = 0;
    S.seen = {};
    return out;
  }).catch(() => null);
  if (!got) return;
  live.found.push(...got.bad);
  for (const [key, value] of Object.entries(got.n)) live.counts[key] = key === "most" || key === "shift" ? Math.max(live.counts[key] || 0, value) : (live.counts[key] || 0) + value;
}

const until = async (test, ms) => {
  const end = Date.now() + ms;
  let last = null;
  while (Date.now() < end) {
    last = await test();
    if (last.ok) return last;
    await sleep(100);
  }
  return last;
};

// rests waits, with all input stopped, for the page to come to rest: the
// scroller's own run over, no batch on its way, the scroller and the thread
// still for 2s. A reader who stood on a message with no room in view asks
// for no chain of batches meanwhile and still stands where they stood.
async function rests(live, why) {
  const cap = Date.now() + (live.rate > 1 ? 180000 : 100000);
  let start = null;
  let quiet = 0;
  let last = "";
  let state = null;
  while (Date.now() < cap) {
    await sleep(100);
    state = await read(live);
    if (!state) {
      quiet = 0;
      continue;
    }
    if (!start && !state.moving) start = { ...state, asks: await live.page.evaluate(() => window.__stress.n.asks) };
    const key = `${state.top}|${state.first}|${state.last}|${state.held}`;
    quiet = state.moving || state.flying || state.loading || !state.live || key !== last ? 0 : quiet + 100;
    last = key;
    if (quiet < 2000) continue;
    const asks = (await live.page.evaluate(() => window.__stress.n.asks)) - start.asks;
    const stood = !start.blank && !start.roomUp && !start.roomDown && !start.pinned && !start.flying;
    assert(!stood || asks <= 2, `runaway after ${why}: ${asks} batches asked for at rest with the reader on a message and no room in view, from ${JSON.stringify(start)} to ${JSON.stringify(state)}`);
    const snapped = !state.earlier && start.room > 0 && state.room === 0;
    if (stood && !snapped && !state.pinned && start.screen && state.screen && start.screen.id === state.screen.id) assert(Math.abs(start.screen.at - state.screen.at) <= TOL, `runaway after ${why}: the message read moved ${state.screen.at - start.screen.at}px at rest, from ${JSON.stringify(start)} to ${JSON.stringify(state)}`);
    assert(!state.held, `after ${why} the page still holds a finger that lifted: ${JSON.stringify(state)}`);
    assert(!((state.roomUp || state.roomDown) && state.blank) || state.failed.length, `stranded after ${why}: the reader rests in the empty room with nothing on its way and nothing failed: ${JSON.stringify(state)}`);
    return state;
  }
  throw new Error(`runaway after ${why}: the page did not come to rest: ${JSON.stringify(state)}`);
}

// driver is the reader's hands on a surface.
function driver(live, fx, rand, acts) {
  const { page, cdp, v } = live;
  const mark = (name) => page.evaluate((n) => window.__stress?.events.push([Math.round(performance.now()), "act", n]), name).catch(() => {});
  const touch = (type, x, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: y === null ? [] : [{ x, y }] });
  const box = async () => (await read(live))?.box ?? null;
  // stroke is a finger's travel down the screen (up when negative), in steps
  // gap ms apart, lifted in motion or after resting.
  const stroke = async (travel, steps, gap, hold = 0) => {
    const b = await box();
    if (!b) return;
    const reach = b.bottom - b.top - 100;
    const by = Math.max(-reach, Math.min(reach, travel));
    const from = (b.top + b.bottom) / 2 - by / 2;
    await touch("touchStart", b.x, from);
    for (let i = 1; i <= steps; i += 1) {
      await touch("touchMove", b.x, from + (by * i) / steps);
      await sleep(gap);
    }
    if (hold) await sleep(hold);
    await touch("touchEnd", b.x, null);
  };
  const fling = (dir) => stroke(dir * rand.between(150, 700), rand.between(3, 8), rand.between(4, 16));
  const wheel = async (dir) => {
    const b = await box();
    if (!b) return;
    await page.mouse.move(b.x, (b.top + b.bottom) / 2);
    for (let i = rand.between(1, 12); i > 0; i -= 1) {
      await page.mouse.wheel(0, dir * rand.between(100, 1200));
      await sleep(rand.between(8, 60));
    }
  };
  // keys go where the pointer last pressed, a place in the transcript that
  // belongs to no message.
  const keys = async (list) => {
    const at = await page.evaluate(({ host, scroll }) => {
      const s = document.querySelector(host)?.querySelector(scroll);
      if (!s) return null;
      const r = s.getBoundingClientRect();
      for (const x of [r.right - 6, r.right - 14, r.left + 4]) {
        for (let y = r.top + 30; y < r.bottom - 30; y += 40) {
          const hit = document.elementFromPoint(x, y);
          if (hit && s.contains(hit) && !hit.closest("[data-assistant-message], a, button, input, textarea, [data-chat-end]")) return { x, y };
        }
      }
      return null;
    }, { host: v.host, scroll: v.scroll });
    if (at) await page.mouse.click(at.x, at.y);
    for (const key of list) {
      await page.keyboard.press(key);
      await sleep(rand.between(30, 160));
    }
  };
  const jump = async () => {
    const state = await read(live);
    if (!state?.button) return;
    await page.evaluate(() => { window.__stress.jumping = performance.now(); });
    const button = page.locator(`${v.host} [data-chat-end]`);
    await (v.form === "phone" ? button.tap({ timeout: 1500 }) : button.click({ timeout: 1500 })).catch(() => {});
  };
  const landOn = async (index) => {
    const id = fx.all[index];
    if (v.boosts && rand() < 0.5) {
      await page.evaluate((address) => {
        window.__stress.landing = performance.now();
        Promise.resolve(window.app.navigate(address)).catch(() => {});
      }, `${v.path}#message-${id}`);
      return;
    }
    await collect(live);
    live.loads = (live.loads || 0) + 1;
    const from = v.who === "owner" && rand() < 0.3 ? `&from=${id}` : "";
    await v.land(live, `${v.url}?n=${live.loads}${from}#message-${id}`);
    await page.evaluate(() => { window.__stress.landing = performance.now(); });
    await arm(live, fx);
  };
  const say = () => {
    if (fx.turn) return;
    fx.said = (fx.said || 0) + 1;
    const lines = Array.from({ length: rand.between(3, 9) }, (_, i) => `- line ${i + 1} of a streamed answer that keeps coming`);
    fx.turn = (async () => {
      await postJSON(fx.control, `/assistants/${fx.id}`, { form: "message", message: [`ECHO_ANSWER stress ${fx.said}`, ...lines, ""].join("\n") });
      await sleep(300);
      await waitIdle(fx.control, fx.id);
      fx.all = threadIds(fx.id);
      await page.evaluate((extra) => { if (window.__stress) window.__stress.extra = extra; }, fx.all.slice(SEEDED)).catch(() => {});
    })().catch((error) => { fx.turnError = error; }).finally(() => { fx.turn = null; });
  };
  const resize = async () => {
    live.tall = !live.tall;
    const size = v.form === "phone" ? { width: 390, height: live.tall ? 844 : 520 } : { width: 1440, height: live.tall ? 900 : 600 };
    await page.evaluate(() => { window.__stress.relax = performance.now() + 1500; }).catch(() => {});
    await page.setViewportSize(size);
  };
  const drag = (screens) => page.evaluate((by) => window.__stress?.drag(by), Math.round(screens * (v.form === "phone" ? 700 : 800))).catch(() => {});
  const far = () => (rand() < 0.2 ? rand.between(10, 60) : rand.between(1, 8)) * (rand() < 0.5 ? -1 : 1);
  // send is the reader's own message through the composer, which takes them
  // to the thread's end from wherever they stand.
  const send = async () => {
    if (fx.turn) return;
    fx.said = (fx.said || 0) + 1;
    const lines = Array.from({ length: rand.between(2, 6) }, (_, i) => `- line ${i + 1} of an answer to the reader's own message`);
    await page.fill(`${v.host} [data-assistant-input]`, [`ECHO_ANSWER own ${fx.said}`, ...lines, ""].join("\n"), { timeout: 3000 }).catch(() => {});
    await page.evaluate(() => { window.__stress.jumping = performance.now(); }).catch(() => {});
    const button = page.locator(`${v.host} [data-assistant-send]`);
    await (v.form === "phone" ? button.tap({ timeout: 1500 }) : button.click({ timeout: 1500 })).catch(() => {});
    // The words leave the box once the thread holds its end, or never where
    // the reader went elsewhere first.
    const held = fx.all.length;
    fx.turn = (async () => {
      for (let i = 0; i < 40 && threadIds(fx.id).length === held; i += 1) await sleep(200);
      await waitIdle(fx.control, fx.id);
      fx.all = threadIds(fx.id);
      await page.evaluate((extra) => { if (window.__stress) window.__stress.extra = extra; }, fx.all.slice(SEEDED)).catch(() => {});
    })().catch((error) => { fx.turnError = error; }).finally(() => { fx.turn = null; });
  };
  const shared = [
    [4, "jump", jump],
    [4, "say", async () => say()],
    [2, "resize", resize],
    [3, "drag", () => drag(far())],
    [4, "wait", () => sleep(rand.between(100, 1500))],
  ];
  shared.push([2, "outage", async () => { live.chaos.down = Date.now() + rand.between(1500, 4000); }]);
  if (v.lands) shared.push([3, "land", () => landOn(rand.between(60, SEEDED - 60))]);
  // An assistant tab behind another has no box: what arrives meanwhile waits
  // for it to show again.
  if (v.other) {
    shared.push([3, "tab away", async () => {
      await page.click(`.editor-tab[data-path="//assistant/${v.other}"]`, { timeout: 2000 }).catch(() => {});
      await sleep(rand.between(300, 2500));
      const box = await page.evaluate(({ host, scroll }) => document.querySelector(host)?.querySelector(scroll)?.clientHeight ?? -1, { host: v.host, scroll: v.scroll }).catch(() => -1);
      live.away = (live.away || 0) + (box === 0 ? 1 : 0);
      live.stayed = (live.stayed || 0) + (box === 0 ? 0 : 1);
      await page.click(`.editor-tab[data-path="//assistant/${fx.id}"]`, { timeout: 2000 }).catch(() => {});
      await sleep(150);
    }]);
  }
  if (v.who === "owner") shared.push([2, "send", send]);
  const phone = [
    [10, "fling up", () => fling(1)],
    [10, "fling down", () => fling(-1)],
    [8, "reversal", async () => {
      const dir = rand() < 0.5 ? 1 : -1;
      await fling(dir);
      await sleep(rand.between(0, 350));
      await fling(-dir);
    }],
    [6, "flings", async () => {
      const dir = rand() < 0.5 ? 1 : -1;
      for (let i = rand.between(2, 6); i > 0; i -= 1) {
        await fling(dir);
        await sleep(rand.between(60, 250));
      }
    }],
    [4, "hold", async () => {
      await fling(rand() < 0.5 ? 1 : -1);
      await sleep(rand.between(40, 300));
      await stroke(rand.between(-12, 12), 2, 30, rand.between(200, 900));
    }],
    [4, "nudge", () => stroke(rand.between(-140, 140), 6, 40, 250)],
  ];
  const desktop = [
    [10, "wheel up", () => wheel(-1)],
    [10, "wheel down", () => wheel(1)],
    [8, "reversal", async () => {
      const dir = rand() < 0.5 ? 1 : -1;
      await wheel(dir);
      await sleep(rand.between(0, 200));
      await wheel(-dir);
    }],
    [5, "page up", () => keys(Array.from({ length: rand.between(1, 6) }, () => "PageUp"))],
    [5, "page down", () => keys(Array.from({ length: rand.between(1, 6) }, () => "PageDown"))],
    [1, "home", () => keys(["Home"])],
    [2, "end", () => keys(["End"])],
  ];
  const all = [...(v.form === "phone" ? phone : desktop), ...shared];
  const weight = all.reduce((sum, [w]) => sum + w, 0);
  const act = async (name, does) => {
    acts.push(name);
    await mark(name);
    await does();
  };
  return {
    stroke, keys, jump, drag, landOn,
    act,
    any: async () => {
      let at = rand() * weight;
      const [, name, does] = all.find(([w]) => (at -= w) < 0) ?? all[0];
      await act(name, does);
      await sleep(rand() < 0.6 ? rand.between(0, 150) : rand.between(150, 900));
    },
  };
}

// finale reads the thread's two ends with the batches at full speed.
async function finale(live, fx, hands) {
  const { page, v } = live;
  live.chaos.on = false;
  if (fx.turn) await fx.turn;
  if (fx.turnError) throw fx.turnError;
  // A message the reader sent goes out late where the thread's end had to
  // come first: the thread is whole once no turn runs and none started.
  for (let same = 0, held = -1; same < 3; same = fx.all.length === held ? same + 1 : 0) {
    held = fx.all.length;
    await sleep(500);
    await waitIdle(fx.control, fx.id);
    fx.all = threadIds(fx.id);
  }
  await page.evaluate((extra) => {
    window.__stress.extra = extra;
    window.__stress.fast = true;
  }, fx.all.slice(SEEDED));
  await rests(live, "the last action");
  const last = fx.all.at(-1);
  const atEnd = async () => {
    const state = await read(live);
    return { ok: !!state && state.last === last && !state.later && state.rest <= 2 && state.pinned && !state.button && state.state === "complete", state };
  };
  let end = await atEnd();
  for (let i = 0; i < 3 && !end.ok; i += 1) {
    if (v.form === "desktop") await hands.act("End", () => hands.keys(["End"]));
    else if (end.state?.button) await hands.act("Jump to the end", hands.jump);
    else await hands.act("nudge down", () => hands.stroke(-120, 6, 40, 250));
    end = await until(atEnd, 12000);
  }
  assert(end.ok, `End does not show the thread's last message ${last}: ${JSON.stringify(end.state)}`);
  await rests(live, "End");
  const first = fx.all[0];
  // A move to the scroller's top stops short where the room over the thread
  // was guessed too small: the thread's start then stands out of reach until
  // the reader rests, and the next move goes on from there.
  let top = null;
  const there = () => top.first === first && !top.earlier && top.firstTop >= -1 && top.room === 0;
  for (live.tops = 0; live.tops < 12 && !(top && there()); live.tops += 1) {
    if (v.form === "desktop") await hands.act("Home", () => hands.keys(["Home"]));
    else await hands.act("to the top", () => hands.drag(-100000));
    top = await rests(live, "the move to the top");
  }
  assert(there(), `the top does not show the thread's first message ${first} after ${live.tops} moves to it: ${JSON.stringify(top)}`);
}

L.runFeature("assistant-stress", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  const fx = { control: page };
  const project = `zzstress-${TAG}`;
  await run(`the owner builds a thread of ${SEEDED} messages with pictures, clips, long and short messages, shares it on a link and makes a project`, async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the README");
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    fx.other = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    assert(fx.id && fx.other, "no assistant was made");
    await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 20000 });
    const files = [
      { name: `stress-${TAG}.png`, mimeType: "image/png", buffer: picture(900, 600) },
      { name: `stress-${TAG}.webm`, mimeType: "video/webm", buffer: await clip() },
    ];
    await page.setInputFiles("input[data-assistant-file]", files);
    await page.waitForFunction(() => document.querySelectorAll("[data-assistant-attachment-remove]").length === 2, null, { timeout: 20000 });
    await page.fill("[data-assistant-input]", `MAGIC ${TAG} stress`);
    await page.click("[data-assistant-send]");
    await sleep(300);
    await waitIdle(page, fx.id);
    fx.all = seed(fx.id, files);
    const res = await postAs(page, "/settings/sharing/new", [["amount", "3"], ["unit", "hours"], ["name", `stress-${TAG}`], ["assistant", fx.id]]);
    fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    fx.linkId = (res.text.match(/\/settings\/sharing\/([0-9a-z-]+)/) || [])[1] || "";
    assert(res.ok && fx.link, `making the link answered ${res.status}`);
    await L.createProject(page, project);
    fx.project = project;
    fx.state = await page.context().storageState();
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    return `${fx.all.length} messages`;
  });
  if (!fx.link || !fx.project) return;

  const plain = async (live, address, ready) => {
    await live.page.goto(address, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(live.page);
    await live.page.waitForSelector(ready, { timeout: 30000 });
    await sleep(600);
  };
  const tab = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
  const owner = { who: "owner", url: `${BASE}/assistants/${fx.id}`, path: `/assistants/${fx.id}`, host: "dc-assistant", scroll: "[data-assistant-scroll]", log: "[data-assistant-log]", lands: true, boosts: true, land: (live, address) => plain(live, address, "dc-assistant[ready]") };
  const guestPath = `${new URL(fx.link).pathname}/assistants/${fx.id}`;
  const surfaces = [
    { name: "owner phone", form: "phone", ...owner },
    { name: "guest phone", form: "phone", who: "guest", url: `${fx.link}/assistants/${fx.id}`, path: guestPath, host: "dc-share-chat", scroll: "[data-share-scroll]", log: "[data-share-log]", lands: true, boosts: false, land: (live, address) => plain(live, address, "dc-share-chat:defined") },
    { name: "owner desktop", form: "desktop", ...owner },
    {
      name: "editor tab", form: "desktop", who: "owner", url: `${BASE}/projects/${project}/editor`, path: `/assistants/${fx.id}`, host: tab, scroll: "[data-assistant-scroll]", log: "[data-assistant-log]", lands: false, boosts: false, other: fx.other,
      land: async (live, address) => {
        const p = live.page;
        await p.goto(address, { waitUntil: "domcontentloaded" });
        await L.dismissUpdate(p);
        await p.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 30000 });
        await p.evaluate(({ name, id, other }) => localStorage.setItem(`dc-editor-tabs:${name}`, JSON.stringify({ open: [{ type: "assistant", id }, { type: "assistant", id: other }], active: `//assistant/${id}` })), { name: project, id: fx.id, other: fx.other });
        await p.reload({ waitUntil: "domcontentloaded" });
        await p.waitForSelector(`${tab}[ready]`, { timeout: 30000 });
        await sleep(800);
      },
    },
  ];
  const wanted = (process.env.STRESS_SURFACE || "").split(",").map((s) => s.trim().toLowerCase()).filter(Boolean);
  const picked = surfaces.filter((v) => !wanted.length || wanted.some((part) => v.name.includes(part)));

  const h = { fx, surfaces, opened: (v, options) => opened(browser, bag, fx, v, 1, { calm: true, ...options }), read, rests, until, threadIds, postJSON, waitIdle };
  await reproChecks({ run, h });

  for (const [index, v] of surfaces.entries()) {
    if (!picked.includes(v)) continue;
    for (const seedOf of seeds(index)) {
      await run(`${v.name}: a seeded zigzag through the thread keeps it whole, bounded and in place (seed ${seedOf})`, async () => {
        const rand = random(seedOf);
        const acts = [];
        fx.all = threadIds(fx.id);
        fx.turnError = null;
        const live = await opened(browser, bag, fx, v, seedOf);
        const errors = bag.consoleErrors.length + bag.pageErrors.length;
        let broke = null;
        try {
          const hands = driver(live, fx, rand, acts);
          await arm(live, fx);
          if (v.lands) await hands.act("land", () => hands.landOn(rand.between(300, SEEDED - 300)));
          for (let i = 0; i < STEPS && !broke; i += 1) {
            await hands.any();
            if (i % 10 === 9) {
              await rests(live, `action ${acts.length}`);
              await collect(live);
              if (live.found.length) break;
            }
          }
          if (!live.found.length) await finale(live, fx, hands);
        } catch (error) {
          broke = error;
        }
        if (fx.turn) await fx.turn;
        await collect(live);
        const state = await read(live);
        const events = broke ? await live.page.evaluate(() => window.__stress.events.slice(-200)).catch(() => []) : [];
        await live.ctx.close();
        const kinds = {};
        for (const one of live.found) kinds[one.kind] = (kinds[one.kind] || 0) + 1;
        if (!broke && live.stayed) broke = new Error(`the tab did not go behind the other one ${live.stayed} of ${live.stayed + (live.away || 0)} times, the run says less than it should`);
        const noise = bag.consoleErrors.length + bag.pageErrors.length - errors;
        const head = `seed ${seedOf}${live.rate > 1 ? ", CPU x4" : ""}, ${acts.length} actions, ${live.chaos.asked} batches (${live.chaos.failed} failed)`;
        if (broke || live.found.length || noise) {
          const report = { surface: v.name, seed: seedOf, throttled: live.rate > 1, broke: broke?.message ?? null, kinds, found: live.found, acts, state, errors: [...bag.consoleErrors.slice(-noise), ...bag.pageErrors].slice(-10), events };
          if (OUT) fs.writeFileSync(path.join(OUT, `stress-${v.name.replace(/ /g, "-")}-${seedOf}.json`), JSON.stringify(report, null, 1));
          const first = live.found[0];
          throw new Error(`${head}: ${broke ? `${broke.message.slice(0, 700)}; ` : ""}${Object.entries(kinds).map(([kind, count]) => `${kind} x${count}`).join("; ")}${first ? `; first: ${JSON.stringify(first.detail).slice(0, 400)}` : ""}${noise ? `; ${noise} errors in the console` : ""}; actions: ${acts.slice(-25).join(", ")}`);
        }
        const n = live.counts;
        return `${head}, at most ${n.most} messages, ${n.frames} frames (${n.moving} moving, ${n.blank} empty), ${n.writes} writes, ${n.nobody} scrolls of nobody's, ${n.snaps} leftover rooms gone, ${live.tops} moves to the top${v.other ? `, ${live.away || 0} times behind another tab` : ""}, ${n.shift}px most above the message read`;
      });
    }
  }

  await run("the run deletes its link, its assistant and its project", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    if (fx.linkId) await postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" });
    await postJSON(page, `/assistants/${fx.id}`, { form: "delete" });
    await postJSON(page, `/assistants/${fx.other}`, { form: "delete" });
    await L.deleteProject(page, project);
  });
});
