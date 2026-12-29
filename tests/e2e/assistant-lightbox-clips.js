const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// A clip of an assistant's thread opens in the picture viewer (dc-lightbox
// over PhotoSwipe) through the View control the server renders under every
// clip, while the clip itself keeps playing inline on its own controls. The
// viewer shows the clip big and plays it with its own controls, taking over
// from the inline player where it stood and pausing it. The gallery walks
// pictures and clips together in reading order, an audio and a clip in a
// link elsewhere stay out, and a clip pauses once it is walked away from or
// the viewer closes. On the desktop Space plays and pauses, with the player
// focused too, the arrow keys walk, a click is the player's, a click beside
// a portrait clip and Escape close, and the focus is back on the control. A
// clip whose size nobody read takes its own shape once its player read it.
// On a phone a tap on the control opens, a tap on the clip and a drag along
// its seek bar stay the player's, a swipe over the clip walks, a portrait
// clip fills the height in portrait and landscape, the page never zooms, the
// thread never scrolls, and back closes the viewer in place. A clip in a
// check report joins once its note is unfolded, a clip just sent and one that
// arrives by the stream open without a reload, and so do the editor's
// assistant tab and a guest of a shared link.
//
// The clips are made in Chromium at the start (MediaRecorder), the phone's
// gestures go through CDP (Input.dispatchTouchEvent), so the run is
// Chromium's.
//
// Instance: like assistant-lightbox.js's (tests/e2e/fakes first on PATH for
// the fake claude, a scratch HOME), with its state directory mounted at
// STATE_DIR: the check report is written into the transcript the way the
// store holds it. The run makes one assistant, one project and one link and
// deletes them.

const TAG = Date.now().toString(36).slice(-5);
const PHONE = { ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const CLIPS = "dc-lightbox video.dc-assistant-media";
const PROJECT = `zzlc-${TAG}`;
const name = (kind, ext) => `${kind}-${TAG}.${ext}`;
const TALL = 360 / 780;

async function makeMedia() {
  const browser = await L.launch("chromium");
  try {
    const page = await browser.newPage();
    const clip = (type, width, height) => page.evaluate(async ({ type, width, height }) => {
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const g = canvas.getContext("2d");
      const recorder = new MediaRecorder(canvas.captureStream(30), { mimeType: type, videoBitsPerSecond: 300000 });
      const chunks = [];
      recorder.ondataavailable = (event) => chunks.push(event.data);
      const stopped = new Promise((resolve) => { recorder.onstop = resolve; });
      recorder.start();
      const t0 = performance.now();
      await new Promise((resolve) => {
        const tick = () => {
          const t = performance.now() - t0;
          g.fillStyle = `hsl(${(t / 20) % 360} 55% 45%)`;
          g.fillRect(0, 0, width, height);
          g.fillStyle = "#fff";
          g.fillRect(((t / 5000) * width) % width, height / 3, width / 8, height / 3);
          if (t < 5000) requestAnimationFrame(tick);
          else resolve();
        };
        tick();
      });
      recorder.stop();
      await stopped;
      let s = "";
      for (const b of new Uint8Array(await new Blob(chunks).arrayBuffer())) s += String.fromCharCode(b);
      return btoa(s);
    }, { type, width, height });
    const board = await page.evaluate(async () => {
      const canvas = document.createElement("canvas");
      canvas.width = 1200;
      canvas.height = 800;
      const g = canvas.getContext("2d");
      g.fillStyle = "#f4f1e8";
      g.fillRect(0, 0, 1200, 800);
      g.fillStyle = "#c33";
      g.fillRect(300, 200, 600, 400);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
      let s = "";
      for (const b of new Uint8Array(await blob.arrayBuffer())) s += String.fromCharCode(b);
      return btoa(s);
    });
    const file = (kind, ext, mimeType, base64) => ({ name: name(kind, ext), mimeType, buffer: Buffer.from(base64, "base64") });
    return {
      wide: file("wide", "mp4", "video/mp4", await clip("video/mp4;codecs=avc1", 640, 360)),
      tall: file("tall", "webm", "video/webm", await clip("video/webm;codecs=vp8", 360, 780)),
      board: file("board", "png", "image/png", board),
      tone: { name: name("tone", "wav"), mimeType: "audio/wav", buffer: wav() },
    };
  } finally {
    await browser.close();
  }
}

function wav() {
  const rate = 8000;
  const samples = rate / 2;
  const out = Buffer.alloc(44 + samples * 2);
  out.write("RIFF", 0);
  out.writeUInt32LE(36 + samples * 2, 4);
  out.write("WAVEfmt ", 8);
  out.writeUInt32LE(16, 16);
  out.writeUInt16LE(1, 20);
  out.writeUInt16LE(1, 22);
  out.writeUInt32LE(rate, 24);
  out.writeUInt32LE(rate * 2, 28);
  out.writeUInt16LE(2, 32);
  out.writeUInt16LE(16, 34);
  out.write("data", 36);
  out.writeUInt32LE(samples * 2, 40);
  for (let i = 0; i < samples; i += 1) out.writeInt16LE(Math.round(Math.sin((i / rate) * 2 * Math.PI * 440) * 8000), 44 + i * 2);
  return out;
}

async function postAs(page, url, body) {
  const res = await page.evaluate(async ({ url, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { url, body });
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text;
}

const answers = (p) => p.locator('[data-role="assistant"][data-state="complete"]').count();

async function answered(p, before) {
  await p.waitForFunction((n) => document.querySelectorAll('[data-role="assistant"][data-state="complete"]').length > n, before, { timeout: 30000 });
}

// seedReport writes a finished check's DONE with a clip and a picture into
// the transcript, the way the cockpit's notes stand there.
function seedReport(id) {
  const file = path.join(process.env.STATE_DIR, "assistant", "instances", id, "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  doc.messages.push({
    id: `5eedc11b${TAG.padStart(8, "0")}`,
    role: "cockpit",
    createdAt: new Date().toISOString(),
    state: "complete",
    content: `The cart works on the phone and on the desktop. Under 640 px the total stands below the list and the Checkout button is fully visible. The check recorded the run:\n\n![run](user-upload/${fx.media.tall.name})\n\n![after](user-upload/${fx.media.board.name})`,
    note: { source: "check", headline: "DONE: clip-check", verdict: "done", terminal: "c0ffee00", name: "clip-check", project: PROJECT },
  });
  doc.messageCount = doc.messages.length;
  doc.lastMessageAt = doc.messages.at(-1).createdAt;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc), { mode: 0o600 });
  fs.renameSync(`${file}.seed`, file);
}

async function openThread(page, url = `${BASE}/assistants/${fx.id}`) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForFunction(() => customElements.get("dc-lightbox") && document.querySelector("dc-lightbox [data-lightbox-clip]"), null, { timeout: 15000 });
  await sleep(600);
}

const viewer = (p) => p.evaluate(() => {
  const root = document.querySelector(".pswp");
  const holder = root && [...root.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false");
  const clip = holder?.querySelector("video");
  const img = holder?.querySelector("img.pswp__img:not(.pswp__img--placeholder)");
  const box = (clip || img)?.getBoundingClientRect();
  const focus = document.activeElement;
  return {
    open: !!root?.classList.contains("pswp--open"),
    counter: root?.querySelector(".pswp__counter")?.textContent || "",
    name: root?.querySelector(".pswp__name")?.textContent || "",
    download: root?.querySelector(".pswp__button--download")?.href || "",
    kind: clip ? "clip" : img ? "picture" : "",
    box: box ? { x: Math.round(box.left), y: Math.round(box.top), width: Math.round(box.width), height: Math.round(box.height) } : null,
    time: clip ? clip.currentTime : null,
    paused: clip ? clip.paused : null,
    controls: clip ? clip.controls : null,
    playing: root ? [...root.querySelectorAll("video")].filter((v) => !v.paused).map((v) => v.src.split("/").pop()) : [],
    scale: window.visualViewport.scale,
    focus: focus?.matches?.("[data-lightbox-clip]") ? `View ${focus.previousElementSibling.getAttribute("src").split("/").pop()}` : focus?.tagName || "",
  };
});

// clip marks the viewer's current player, so a check can read it after the
// viewer let it go.
const markClip = (p) => p.evaluate(() => {
  window.__clip = [...document.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false")?.querySelector("video") || null;
});

async function playing(p) {
  await p.waitForFunction(() => {
    const holder = [...document.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false");
    const v = holder?.querySelector("video");
    return v && !v.paused && v.currentTime > 0.2;
  }, null, { timeout: 10000 });
  return viewer(p);
}

const scrollTop = (p, host = "") => p.$eval(`${host} dc-lightbox`, (s) => s.scrollTop);

async function opened(p) {
  await p.waitForSelector(".pswp--open", { timeout: 10000 });
  await sleep(700);
  return viewer(p);
}

async function closed(p) {
  await p.waitForFunction(() => !document.querySelector(".pswp"), null, { timeout: 5000 });
  await sleep(200);
  return viewer(p);
}

// control is the View control of the nth clip of the thread whose file is
// named, its clip scrolled into the middle of the thread.
async function control(p, file, nth = 0, host = "") {
  const clip = p.locator(`${host} ${CLIPS}[src$="/${file}"]`).nth(nth);
  await clip.evaluate((el) => el.scrollIntoView({ block: "center" }));
  await sleep(400);
  return clip.locator("xpath=following-sibling::*[1][@data-lightbox-clip]");
}

async function walk(p) {
  const seen = [];
  for (let i = 0; i < 40; i += 1) {
    const v = await viewer(p);
    seen.push(`${v.kind} ${v.name}`);
    const [at, of] = v.counter.split(" / ").map(Number);
    if (at === of) break;
    await p.keyboard.press("ArrowRight");
    await sleep(500);
  }
  return seen;
}

const fx = {};

L.runFeature("assistant-lightbox-clips", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  await run("the owner builds a thread of clips, pictures and an audio, a clip just sent opens without a reload", async () => {
    assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the header");
    fx.media = await makeMedia();
    const { wide, tall, board, tone } = fx.media;
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = JSON.parse(await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    await postAs(page, `/assistants/${fx.id}`, { form: "rename", title: `clips-${TAG}` });
    await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const answer = [
      "ECHO_ANSWER",
      "Clips and pictures:",
      "",
      `- ![tall](user-upload/${tall.name})`,
      `- ![board](user-upload/${board.name})`,
      "",
      "| clip |",
      "| --- |",
      `| ![wide](user-upload/${wide.name}) |`,
      "",
      `[![elsewhere](user-upload/${wide.name})](https://example.test/)`,
    ].join("\n");
    await page.setInputFiles("input[data-assistant-file]", [wide, board, tone, tall]);
    await page.waitForFunction(() => document.querySelectorAll("[data-assistant-attachment-remove]").length === 4, null, { timeout: 20000 });
    const before = await answers(page);
    await page.fill("[data-assistant-input]", answer);
    await page.click("[data-assistant-send]");
    const sent = page.locator(`[data-role="user"] video[src$="/${wide.name}"] + [data-lightbox-clip]`).last();
    await sent.waitFor({ state: "visible", timeout: 10000 });
    await answered(page, before);
    await sent.click();
    const v = await opened(page);
    assert(v.kind === "clip" && v.name === wide.name && v.counter === "1 / 6", `the clip just sent opens as ${JSON.stringify(v)}`);
    await page.keyboard.press("Escape");
    await closed(page);
    const words = "a long line that wraps across the thread and pushes the clips up ".repeat(40);
    const grown = await answers(page);
    await postAs(page, `/assistants/${fx.id}`, { form: "message", message: `ECHO_ANSWER\n${Array.from({ length: 6 }, (_, k) => `${k} ${words}`).join("\n\n")}\n` });
    await answered(page, grown);
    seedReport(fx.id);
    await postAs(page, `/assistants/${fx.id}`, { form: "rename", title: `clips-${TAG}` });
    // The next turn carries the report in its prompt, the fake answers it plainly.
    const noted = await answers(page);
    await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "Noted." });
    await answered(page, noted);
    fx.order = [`clip ${wide.name}`, `picture ${board.name}`, `clip ${tall.name}`, `clip ${tall.name}`, `picture ${board.name}`, `clip ${wide.name}`];
  });
  if (!fx.id) return;

  try {
    await run("desktop: every clip has its View control under it, an audio and a clip in a link elsewhere have none", async () => {
      await openThread(page);
      const read = await page.$$eval(CLIPS, (clips) => clips.map((v) => {
        const next = v.nextElementSibling;
        const shown = next?.matches("[data-lightbox-clip]") && next.getClientRects().length > 0;
        return { name: v.getAttribute("src").split("/").pop(), view: !!next?.matches("[data-lightbox-clip]"), under: shown ? Math.round(next.getBoundingClientRect().top - v.getBoundingClientRect().bottom) : null, label: next?.textContent.trim() || "", linked: !!v.closest("a") };
      }));
      const audio = await page.$$eval("dc-lightbox audio", (n) => n.map((a) => !!a.nextElementSibling?.matches("[data-lightbox-clip]")));
      const linked = read.filter((c) => c.linked);
      const free = read.filter((c) => !c.linked);
      assert(linked.length === 1 && !linked[0].view, `the clip in a link elsewhere reads ${JSON.stringify(linked)}`);
      assert(free.length === 5 && free.every((c) => c.view && c.label === "View"), `not every clip has its control: ${JSON.stringify(free)}`);
      assert(free.filter((c) => c.under !== null).every((c) => c.under >= 0 && c.under <= 16), `a control does not stand under its clip: ${JSON.stringify(free)}`);
      assert(audio.length === 1 && !audio[0], `the audio has a control: ${JSON.stringify(audio)}`);
      return `${free.length} controls, ${free.filter((c) => c.under !== null).length} in view of the folded thread`;
    });

    await run("desktop: the control opens the clip big and playing with its own controls, it takes over from the inline player, the gallery walks pictures and clips in reading order", async () => {
      const clip = page.locator(`${CLIPS}[src$="/${fx.media.wide.name}"]`).first();
      const view = await control(page, fx.media.wide.name);
      await clip.evaluate(async (v) => { v.muted = true; await v.play(); });
      await page.waitForFunction((n) => [...document.querySelectorAll("dc-lightbox video")].find((v) => v.getAttribute("src").endsWith(`/${n}`) && v.currentTime > 1.2), fx.media.wide.name, { timeout: 10000 });
      const thumb = await clip.boundingBox();
      await view.click();
      await opened(page);
      const v = await playing(page);
      const inline = await clip.evaluate((el) => ({ paused: el.paused, time: el.currentTime }));
      assert(v.kind === "clip" && v.name === fx.media.wide.name && v.counter === `1 / ${fx.order.length}` && v.controls, `the viewer reads ${JSON.stringify(v)}`);
      assert(v.box.width >= page.viewportSize().width - 2 && v.box.width > thumb.width * 2 && Math.abs(v.box.width / v.box.height - 16 / 9) < 0.02, `the clip is not shown big in its shape: ${JSON.stringify(v.box)} against ${JSON.stringify(thumb)}`);
      assert(inline.paused && v.time >= inline.time, `the inline clip did not hand over: inline ${JSON.stringify(inline)}, viewer at ${v.time}`);
      await markClip(page);
      const seen = await walk(page);
      assert(JSON.stringify(seen) === JSON.stringify(fx.order), `the gallery walks ${seen.join(", ")}`);
      const left = await page.evaluate(() => window.__clip.paused);
      assert(left, "the clip walked away from still plays");
      await page.keyboard.press("Escape");
      await closed(page);
      return `${seen.length} items`;
    });

    await run("desktop: Space plays and pauses the clip, a click is the player's and the keys still work after it, the arrows walk, Escape closes, the close pauses it and the focus is back on the control", async () => {
      const view = await control(page, fx.media.tall.name);
      const top = await scrollTop(page);
      await view.click();
      await opened(page);
      const start = await playing(page);
      await page.keyboard.press(" ");
      await sleep(300);
      const paused = await viewer(page);
      await page.keyboard.press(" ");
      await sleep(300);
      const again = await viewer(page);
      assert(start.counter === "3 / 6" && paused.paused && !again.paused, `Space read ${[start, paused, again].map((v) => `${v.counter} ${v.paused}`).join(", ")}`);
      const { x, y, width, height } = again.box;
      await page.mouse.click(x + width / 2, y + height / 2);
      await sleep(400);
      const clicked = await viewer(page);
      await page.keyboard.press(" ");
      await sleep(300);
      const focused = await viewer(page);
      assert(clicked.open && clicked.paused && !focused.paused, `a click and Space after it read ${JSON.stringify([clicked, focused].map((v) => [v.open, v.paused, v.focus]))}`);
      await page.keyboard.press("ArrowRight");
      await sleep(500);
      const next = await viewer(page);
      await page.keyboard.press("ArrowLeft");
      await sleep(500);
      assert(next.counter === "4 / 6" && (await viewer(page)).counter === "3 / 6", `the arrows walk to ${next.counter} and back to ${(await viewer(page)).counter}`);
      await markClip(page);
      await page.keyboard.press("Escape");
      const after = await closed(page);
      const stopped = await page.evaluate(() => window.__clip.paused);
      assert(stopped && after.focus === `View ${fx.media.tall.name}`, `after Escape the clip plays (${!stopped}) or the focus is on ${after.focus}`);
      assert(await scrollTop(page) === top, `the thread moved from ${top} to ${await scrollTop(page)}`);
    });

    await run("desktop: a drag along the clip's seek bar is the player's, the viewer stays on the clip and its keys still work", async () => {
      await (await control(page, fx.media.wide.name)).click();
      await opened(page);
      const v = await playing(page);
      const duration = await page.evaluate(() => {
        const clip = [...document.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false").querySelector("video");
        clip.pause();
        clip.currentTime = 0.1;
        return clip.duration;
      });
      const { x, y, width, height } = v.box;
      await page.mouse.move(x + width / 2, y + height / 2);
      await sleep(300);
      await page.mouse.move(x + width * 0.1, y + height - 18);
      await page.mouse.down();
      await page.mouse.move(x + width * 0.7, y + height - 18, { steps: 8 });
      await page.mouse.up();
      await sleep(400);
      const sought = await viewer(page);
      assert(sought.open && sought.counter === v.counter && sought.time > duration * 0.4, `a drag along the seek bar read ${JSON.stringify(sought)} of ${duration}s`);
      await page.keyboard.press(" ");
      await sleep(300);
      const played = await viewer(page);
      await page.keyboard.press("ArrowRight");
      await sleep(500);
      const next = await viewer(page);
      await page.keyboard.press("Escape");
      const after = await page.waitForFunction(() => !document.querySelector(".pswp"), null, { timeout: 3000 }).then(() => true, () => false);
      assert(!played.paused && next.counter !== v.counter && after, `after the drag Space read ${played.paused ? "paused" : "playing"}, the arrow walked to ${next.counter}, Escape closed: ${after}`);
      await closed(page);
    });

    await run("desktop: a portrait clip fills the height, a click beside it closes the viewer", async () => {
      await (await control(page, fx.media.tall.name)).click();
      const v = await opened(page);
      const view = page.viewportSize();
      assert(v.box.height >= view.height - 80 && v.box.y + v.box.height <= view.height + 1 && Math.abs(v.box.width / v.box.height - TALL) < 0.02, `the portrait clip stands at ${JSON.stringify(v.box)}`);
      await page.mouse.click(v.box.x / 2, view.height / 2);
      assert(!(await closed(page)).open, "a click beside the clip did not close the viewer");
    });

    await run("desktop: a clip whose size nobody read takes its own shape once its player read it", async () => {
      await openThread(page);
      const view = await control(page, fx.media.tall.name, 1);
      await view.evaluate((b) => {
        const clip = b.previousElementSibling;
        clip.removeAttribute("width");
        clip.removeAttribute("height");
        clip.removeAttribute("style");
      });
      await view.click();
      await opened(page);
      await playing(page);
      await sleep(500);
      const v = await viewer(page);
      assert(Math.abs(v.box.width / v.box.height - TALL) < 0.02 && v.box.height >= page.viewportSize().height - 80, `the clip stands at ${JSON.stringify(v.box)}`);
      await page.keyboard.press("Escape");
      await closed(page);
      await openThread(page);
    });

    await run("desktop: a clip of a check report joins the gallery once its note is unfolded", async () => {
      const report = page.locator('[data-role="cockpit"]').last();
      await report.scrollIntoViewIfNeeded();
      const hidden = await report.locator("video.dc-assistant-media").evaluate((v) => v.getClientRects().length === 0);
      await (await control(page, fx.media.wide.name)).click();
      const folded = await opened(page);
      await page.keyboard.press("Escape");
      await closed(page);
      await report.locator("button[aria-expanded=\"false\"]").first().click();
      await page.waitForFunction(() => [...document.querySelectorAll('[data-role="cockpit"] [data-lightbox-clip]')].some((b) => b.getClientRects().length), null, { timeout: 8000 });
      await sleep(500);
      await report.locator("[data-lightbox-clip]").click();
      const v = await opened(page);
      const total = fx.order.length + 2;
      assert(hidden && folded.counter === `1 / ${fx.order.length}`, `the folded report's clip was in the gallery: ${folded.counter}`);
      assert(v.kind === "clip" && v.name === fx.media.tall.name && v.counter === `${total - 1} / ${total}`, `the report's clip opens as ${JSON.stringify(v)}`);
      await page.keyboard.press("ArrowRight");
      await sleep(500);
      assert((await viewer(page)).name === fx.media.board.name, "the report's picture does not follow its clip");
      await page.keyboard.press("Escape");
      await closed(page);
    });

    await run("desktop: a clip of an answer that arrives by the stream opens without a reload", async () => {
      const before = await answers(page);
      const views = await page.locator(`${CLIPS} + [data-lightbox-clip]`).count();
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: `ECHO_ANSWER\nOnce more ![again](user-upload/${fx.media.wide.name})` });
      await answered(page, before);
      await page.waitForFunction((n) => document.querySelectorAll("dc-lightbox video.dc-assistant-media + [data-lightbox-clip]").length > n, views, { timeout: 10000 });
      const last = page.locator(`${CLIPS} + [data-lightbox-clip]`).last();
      await last.scrollIntoViewIfNeeded();
      await last.click();
      await opened(page);
      const v = await playing(page);
      const total = fx.order.length + 3;
      assert(v.kind === "clip" && v.name === fx.media.wide.name && v.counter === `${total} / ${total}`, `the streamed clip opens as ${JSON.stringify(v)}`);
      await page.keyboard.press("Escape");
      await closed(page);
      fx.order.push(`clip ${fx.media.wide.name}`);
    });

    await run("desktop: back closes the viewer of a clip without a load, the focus is back on the control, a second back leaves the page", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await openThread(page);
      const url = page.url();
      await page.evaluate(() => { window.__host = document.querySelector("dc-assistant"); });
      await (await control(page, fx.media.wide.name)).click();
      await opened(page);
      await markClip(page);
      await page.goBack();
      const back = await closed(page);
      const same = await page.evaluate(() => window.__host === document.querySelector("dc-assistant") && window.__clip.paused);
      assert(page.url() === url && same && back.focus === `View ${fx.media.wide.name}`, `back left ${page.url()}, loaded the page again, left the clip playing or put the focus on ${back.focus}`);
      await page.goBack({ waitUntil: "domcontentloaded" });
      assert(new URL(page.url()).pathname === "/projects", `the second back stayed at ${page.url()}`);
    });

    const ctx = await browser.newContext(PHONE);
    const phone = await ctx.newPage();
    L.wirePage(phone, bag);
    const cdp = await ctx.newCDPSession(phone);
    const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], i) => ({ x, y, id: i + 1 })) });
    const tap = async (x, y) => { await touch("touchStart", [[x, y]]); await sleep(30); await touch("touchEnd", []); };
    const drag = async (from, to, steps = 10, hold = 0) => {
      await touch("touchStart", [from]);
      if (hold) await sleep(hold);
      for (let i = 1; i <= steps; i += 1) {
        await touch("touchMove", [[from[0] + ((to[0] - from[0]) * i) / steps, from[1] + ((to[1] - from[1]) * i) / steps]]);
        await sleep(16);
      }
      await touch("touchEnd", []);
      await sleep(700);
    };
    const tapControl = async (file, nth = 0) => {
      const box = await (await control(phone, file, nth)).boundingBox();
      await tap(box.x + box.width / 2, box.y + box.height / 2);
      return opened(phone);
    };

    try {
      await run("phone: a tap on the control opens the clip playing, a tap on the clip and a drag along its seek bar stay the player's, a swipe over it walks and pauses it, the page never zooms and the thread never scrolls", async () => {
        await L.login(phone);
        await openThread(phone);
        await tapControl(fx.media.wide.name);
        const start = await playing(phone);
        const top = await scrollTop(phone);
        const { x, y, width, height } = start.box;
        assert(start.counter === `1 / ${fx.order.length}` && width === 390, `a tap opened ${JSON.stringify(start)}`);
        await tap(x + width / 2, y + height / 2);
        await sleep(700);
        const tapped = await viewer(phone);
        assert(tapped.open && tapped.counter === start.counter, `a tap on the clip closed or moved the viewer: ${JSON.stringify(tapped)}`);
        await phone.evaluate(() => {
          const v = [...document.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false").querySelector("video");
          v.pause();
          v.currentTime = 0.1;
        });
        await sleep(300);
        const duration = await phone.evaluate(() => [...document.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false").querySelector("video").duration);
        await drag([x + width * 0.1, y + height - 18], [x + width * 0.85, y + height - 18], 10, 120);
        const sought = await viewer(phone);
        assert(sought.open && sought.counter === start.counter && sought.time > duration * 0.4, `a drag along the seek bar read ${JSON.stringify(sought)} of ${duration}s`);
        await markClip(phone);
        // From near its end the clip would stop by itself and not by the swipe.
        await phone.evaluate(() => { window.__clip.currentTime = 0.1; return window.__clip.play(); });
        await drag([x + width * 0.85, y + height / 2], [x + width * 0.1, y + height / 2]);
        const next = await viewer(phone);
        const left = await phone.evaluate(() => window.__clip.paused && !window.__clip.ended);
        await drag([40, 422], [350, 422]);
        const back = await playing(phone);
        assert(next.counter === `2 / ${fx.order.length}` && next.kind === "picture" && left, `a swipe over the clip walked to ${next.counter} ${next.kind} and left it playing: ${!left}`);
        assert(back.counter === start.counter, `the swipe back reads ${back.counter}`);
        assert([start, tapped, sought, next, back].every((v) => v.scale === 1) && await scrollTop(phone) === top, `the page zoomed or the thread scrolled: ${top} to ${await scrollTop(phone)}`);
        await tap(195, 120);
        await closed(phone);
      });

      await run("phone: a portrait clip fills the height, turned to landscape too, a swipe down closes it", async () => {
        await tapControl(fx.media.tall.name);
        const portrait = await playing(phone);
        await phone.setViewportSize({ width: 844, height: 390 });
        await sleep(900);
        const landscape = await viewer(phone);
        await phone.setViewportSize({ width: 390, height: 844 });
        await sleep(700);
        await drag([195, 300], [195, 700]);
        await closed(phone);
        const fills = (v, h) => v.box.height >= h - 80 && v.box.y + v.box.height <= h + 1 && Math.abs(v.box.width / v.box.height - TALL) < 0.02;
        assert(fills(portrait, 844) && fills(landscape, 390), `the portrait clip stands at ${JSON.stringify(portrait.box)} and in landscape at ${JSON.stringify(landscape.box)}`);
      });

      await run("phone: back closes the viewer of a clip without a load, the thread stays, the focus is back on the control", async () => {
        const url = phone.url();
        await phone.evaluate(() => { window.__host = document.querySelector("dc-assistant"); });
        await tapControl(fx.media.tall.name);
        const top = await scrollTop(phone);
        await phone.goBack();
        const v = await closed(phone);
        const same = await phone.evaluate(() => window.__host === document.querySelector("dc-assistant"));
        assert(phone.url() === url && same && v.focus === `View ${fx.media.tall.name}` && await scrollTop(phone) === top, `back left ${phone.url()}, loaded the page again, moved the thread or put the focus on ${v.focus}`);
      });
    } finally {
      await ctx.close();
    }

    await run("editor tab: a clip of the assistant's tab opens in the viewer by its control", async () => {
      await L.createProject(page, PROJECT);
      fx.project = true;
      await page.goto(`${BASE}/projects/${PROJECT}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-group]", { state: "attached", timeout: 20000 });
      await sleep(600);
      await page.keyboard.press("Control+i");
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), fx.id, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${fx.id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      await sleep(800);
      await (await control(page, fx.media.wide.name, 0, host)).click();
      await opened(page);
      const v = await playing(page);
      assert(v.kind === "clip" && v.name === fx.media.wide.name, `the tab's viewer reads ${JSON.stringify(v)}`);
      await page.keyboard.press("Escape");
      const after = await closed(page);
      assert(after.focus === `View ${fx.media.wide.name}`, `the focus is on ${after.focus}`);
    });

    await run("guest: a guest of a shared link opens a clip by its control, it plays and its download stays inside the link", async () => {
      const made = await postAs(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `clips-${TAG}`, assistant: fx.id });
      const link = new URL((made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]);
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      fx.link = await page.locator("[data-share-row]", { has: page.locator(`[data-share-assistant="${fx.id}"]`) }).first().getAttribute("data-share-row");
      const guestCtx = await browser.newContext(PHONE);
      try {
        const guest = await guestCtx.newPage();
        L.wirePage(guest, bag);
        await openThread(guest, `${BASE}${link.pathname}/assistants/${fx.id}`);
        const box = await (await control(guest, fx.media.tall.name)).boundingBox();
        await guest.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
        await opened(guest);
        const v = await playing(guest);
        assert(v.kind === "clip" && v.name === fx.media.tall.name, `the guest's viewer reads ${JSON.stringify(v)}`);
        assert(new URL(v.download).pathname.startsWith(`${link.pathname}/assistants/${fx.id}/media/`), `the guest's download leaves the link: ${v.download}`);
        await guest.goBack();
        assert(!(await closed(guest)).open, "back did not close the guest's viewer");
      } finally {
        await guestCtx.close();
      }
    });
  } finally {
    await run("the run deletes its link, project and assistant", async () => {
      if (fx.link) await postAs(page, `/settings/sharing/${fx.link}`, { form: "revoke" });
      if (fx.project) await L.deleteProject(page, PROJECT);
      await postAs(page, `/assistants/${fx.id}`, { form: "delete" });
    });
  }
});
