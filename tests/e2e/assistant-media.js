const L = require("./lib");
const { assert, BASE, sleep } = L;
const zlib = require("zlib");

// Every clip in an assistant's thread holds its box before the browser has
// read its metadata: the server reads the clip's size and renders it as the
// player's width and height, the way it does for a picture, so the thread does
// not jump while the clips load. A clip fetches nothing before it plays
// (preload none), so a long thread pulls none of them on a load. The runner
// holds every clip request back, measures the boxes, lets the requests through,
// checks that no clip asked for a byte, plays each one and checks that no box
// changed size when the metadata arrived and that each box has the shape of
// the clip the browser decoded. On the desktop and on a phone, for a loaded
// thread and for a clip just sent, whose box the page builds from the upload's
// answer. A clip of a thread opened through pe.js, as a click opens it, is
// made by the page's own document as pe.js parses it: Safari draws no
// picture for a video another document made. A picture far up the thread,
// attached and pointed at by the answer, loads only as it nears the screen
// (loading lazy), in the box of its size.
// A WebP and an SVG sized in points stand in their box while their bytes are
// held and keep it once drawn. An SVG that names only its viewBox and one
// that is no XML stand without a box, as every picture whose size nobody can
// read, and in a table the viewBox one leaves the WebP beside it its width.
//
// The clips are made at the start in Chromium (MediaRecorder): a portrait
// webm, a wide mp4 and a square H.264 file named .mov, which is what the
// server reads the size of. The picture is a png the runner writes, the WebP
// comes out of Chromium's encoder, the SVGs are written here.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH for the fake
// claude, a scratch HOME). The run makes one assistant and deletes it.

const TAG = Date.now().toString(36).slice(-5);
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const DESKTOP = { viewport: { width: 1440, height: 900 } };
const CLIPS = "[data-assistant-scroll] video";
const PICTURES = "[data-assistant-scroll] img.dc-assistant-media";

function png(width, height) {
  const table = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (buf) => {
    let c = 0xffffffff;
    for (const b of buf) c = table[(c ^ b) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const head = Buffer.alloc(8);
    head.writeUInt32BE(data.length, 0);
    head.write(type, 4, "ascii");
    const sum = Buffer.alloc(4);
    sum.writeUInt32BE(crc(Buffer.concat([head.subarray(4), data])), 0);
    return Buffer.concat([head, data, sum]);
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(width, 0);
  head.writeUInt32BE(height, 4);
  head[8] = 8;
  head[9] = 2;
  const row = Buffer.alloc(1 + width * 3, 120);
  row[0] = 0;
  const raw = Buffer.concat(Array.from({ length: height }, () => row));
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", head), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

async function makeClips() {
  const browser = await L.launch("chromium");
  try {
    const page = await browser.newPage();
    const clip = (type, width, height) => page.evaluate(async ({ type, width, height }) => {
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const g = canvas.getContext("2d");
      const recorder = new MediaRecorder(canvas.captureStream(30), { mimeType: type, videoBitsPerSecond: 200000 });
      const chunks = [];
      recorder.ondataavailable = (event) => chunks.push(event.data);
      const stopped = new Promise((resolve) => { recorder.onstop = resolve; });
      recorder.start();
      const t0 = performance.now();
      await new Promise((resolve) => {
        const tick = () => {
          const t = performance.now() - t0;
          g.fillStyle = `hsl(${(t / 3) % 360} 60% 45%)`;
          g.fillRect(0, 0, width, height);
          if (t < 600) requestAnimationFrame(tick);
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
    }, { type, width, height });
    const file = (name, mimeType, base64) => ({ name, mimeType, buffer: Buffer.from(base64, "base64") });
    return {
      tall: file(`tall-${TAG}.webm`, "video/webm", await clip("video/webm;codecs=vp8", 360, 640)),
      wide: file(`wide-${TAG}.mp4`, "video/mp4", await clip("video/mp4;codecs=avc1", 640, 360)),
      square: file(`square-${TAG}.mov`, "video/quicktime", await clip("video/mp4;codecs=avc1", 480, 480)),
    };
  } finally {
    await browser.close();
  }
}

async function makePictures() {
  const browser = await L.launch("chromium");
  try {
    const page = await browser.newPage();
    const webp = await page.evaluate(async () => {
      const canvas = document.createElement("canvas");
      canvas.width = 640;
      canvas.height = 400;
      const g = canvas.getContext("2d");
      g.fillStyle = "#2a6";
      g.fillRect(0, 0, 640, 400);
      g.fillStyle = "#c33";
      g.fillRect(160, 100, 320, 200);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/webp", 0.8));
      let s = "";
      for (const b of new Uint8Array(await blob.arrayBuffer())) s += String.fromCharCode(b);
      return btoa(s);
    });
    const svg = (name, text) => ({ name, mimeType: "image/svg+xml", buffer: Buffer.from(text) });
    const open = '<svg xmlns="http://www.w3.org/2000/svg"';
    return {
      photo: { name: `photo-${TAG}.webp`, mimeType: "image/webp", buffer: Buffer.from(webp, "base64") },
      chart: svg(`chart-${TAG}.svg`, `${open} width="240pt" height="150pt" viewBox="0 0 240 150"><rect width="240" height="150" fill="#36c"/></svg>`),
      wide: svg(`wide-${TAG}.svg`, `${open} viewBox="0 0 300 150"><rect width="300" height="150" fill="#c6c"/></svg>`),
      broken: svg(`broken-${TAG}.svg`, `${open} width="120" height="80"><rect width="120" height="80"></svg>`),
    };
  } finally {
    await browser.close();
  }
}

// heldPage is a signed in page whose clip requests wait at a gate. Routing
// also turns the HTTP cache off, so no clip arrives from an earlier load.
async function heldPage(browser, bag, options) {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options });
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  await L.login(page);
  await L.dismissUpdate(page);
  let open = () => {};
  let gate = null;
  const gates = {
    asked: [],
    hold: () => { gate = new Promise((resolve) => { open = resolve; }); },
    release: () => open(),
  };
  gates.hold();
  await page.route(/\/media\/.*\.(webm|mp4|mov)(\?|$)/, async (route) => {
    gates.asked.push(route.request().url().split("/").pop());
    await gate;
    await route.continue().catch(() => {});
  });
  return { ctx, page, gates };
}

async function openThread(page) {
  await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

// boxes measures every clip of the thread and watches each one from then on,
// recording every later size of a clip still in the page that differs from
// the one measured here.
const boxes = (page) => page.evaluate((selector) => {
  window.__resized ||= [];
  return [...document.querySelectorAll(selector)].map((v) => {
    const box = v.getBoundingClientRect();
    const name = v.getAttribute("src").split("/").pop();
    if (!v.__watched) {
      v.__watched = true;
      new ResizeObserver(() => {
        if (!v.isConnected) return;
        const now = v.getBoundingClientRect();
        if (Math.abs(now.width - box.width) > 0.5 || Math.abs(now.height - box.height) > 0.5) {
          window.__resized.push(`${name} ${Math.round(box.width)}x${Math.round(box.height)} to ${Math.round(now.width)}x${Math.round(now.height)} at readyState ${v.readyState}`);
        }
      }).observe(v);
    }
    return {
      name,
      ready: v.readyState,
      width: Number(v.getAttribute("width")),
      height: Number(v.getAttribute("height")),
      box: { width: box.width, height: box.height },
    };
  });
}, CLIPS);

// boxedBeforeMetadata asserts that every clip stands in the box its size
// gives it while none of the held ones has read its metadata yet.
function boxedBeforeMetadata(clips, where) {
  const held = clips.filter((c) => c.ready === 0);
  assert(held.length, `${where}: no clip was held before its metadata (${clips.map((c) => `${c.name} readyState ${c.ready}`).join(", ")})`);
  const unsized = clips.filter((c) => !c.width || !c.height);
  assert(!unsized.length, `${where}: clips without a size: ${unsized.map((c) => c.name).join(", ")}`);
  const bent = clips.filter((c) => !c.box.height || Math.abs((c.box.width / c.box.height) / (c.width / c.height) - 1) > 0.02);
  assert(!bent.length, `${where}: clips whose box is not their size: ${JSON.stringify(bent)}`);
  return held.length;
}

// kept lets the held clips through and checks that none of them asked for a
// byte before it played, then plays each one and checks, once every clip read
// its metadata or gave up, that no box changed size and that each one has the
// shape of the clip the browser decoded.
async function kept(page, gates, before, where) {
  gates.release();
  await sleep(1500);
  const loading = await page.$$eval(CLIPS, (nodes) => nodes.filter((v) => v.readyState > 0 || v.networkState === HTMLMediaElement.NETWORK_LOADING || v.preload !== "none").map((v) => v.getAttribute("src").split("/").pop()));
  assert(!gates.asked.length && !loading.length, `${where}: clips fetched before they played: ${[...gates.asked, ...loading].join(", ")}`);
  await page.$$eval(CLIPS, (nodes) => nodes.forEach((v) => {
    v.muted = true;
    v.play().catch(() => {});
  }));
  await page.waitForFunction((selector) => {
    const clips = [...document.querySelectorAll(selector)];
    return clips.length > 0 && clips.every((v) => v.readyState >= 1 || v.error);
  }, CLIPS, { timeout: 30000 });
  await sleep(500);
  const resized = await page.evaluate(() => window.__resized);
  assert(!resized.length, `${where}: boxes changed size when the metadata arrived: ${resized.slice(0, 6).join(", ")}`);
  const after = await page.$$eval(CLIPS, (nodes) => nodes.map((v) => {
    const box = v.getBoundingClientRect();
    return { name: v.getAttribute("src").split("/").pop(), box: { width: box.width, height: box.height }, clip: v.videoWidth ? v.videoWidth / v.videoHeight : 0 };
  }));
  assert(after.length === before.length, `${where}: ${before.length} clips before the metadata, ${after.length} after`);
  const moved = after.filter((c, i) => c.name !== before[i].name || Math.abs(c.box.width - before[i].box.width) > 0.5 || Math.abs(c.box.height - before[i].box.height) > 0.5);
  assert(!moved.length, `${where}: boxes differ after the metadata: ${JSON.stringify(moved)}`);
  const decoded = after.filter((c) => c.clip);
  assert(decoded.length, `${where}: no clip was decoded`);
  const bent = decoded.filter((c) => Math.abs((c.box.width / c.box.height) / c.clip - 1) > 0.02);
  assert(!bent.length, `${where}: clips out of shape: ${JSON.stringify(bent)}`);
  return `${before.length} clips kept their boxes, ${decoded.length} decoded`;
}

async function postJSON(page, path, body) {
  const res = await page.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(path, {
      method: "POST",
      headers: { "X-CSRF-Token": token, Accept: "application/json" },
      body: new URLSearchParams(body),
    });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { path, body });
  assert(res.ok, `POST ${path} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text.trim().startsWith("{") ? JSON.parse(res.text) : res.text;
}

// turn sends one message carrying files and waits for the fake claude's
// answer, which echoes the lines after the first and so embeds a clip of the
// workspace too. sent runs once the user's message stands in the thread.
async function turn(page, text, files, sent = async () => {}) {
  await page.setInputFiles("input[data-assistant-file]", files);
  await page.waitForFunction((count) => document.querySelectorAll("[data-assistant-attachment-remove]").length === count, files.length, { timeout: 20000 });
  const answered = await page.locator('[data-role="assistant"][data-state="complete"]').count();
  const asked = await page.locator('[data-role="user"]').count();
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
  await page.waitForFunction((n) => document.querySelectorAll('[data-role="user"]').length > n, asked, { timeout: 10000 });
  await sent();
  await page.waitForFunction(
    (n) => document.querySelectorAll('[data-role="assistant"][data-state="complete"]').length > n,
    answered,
    { timeout: 30000 },
  );
}

const fx = {};

L.runFeature("assistant-media", async ({ engine, browser, page, run, bag }) => {
  if (!fx.id) {
    await run("the owner builds a thread of clips", async () => {
      fx.clips = await makeClips();
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      fx.id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      assert(fx.id, "no assistant was made");
      await openThread(page);
      const { tall, wide, square } = fx.clips;
      for (const [i, [file, embed]] of [[tall, wide], [wide, square], [square, tall]].entries()) {
        await turn(page, `ECHO_ANSWER\nanswer ${i} ![clip](user-upload/${embed.name})`, [file]);
      }
      fx.picture = { name: `far-${TAG}.png`, mimeType: "image/png", buffer: png(640, 400) };
      await turn(page, `ECHO_ANSWER\nthe picture ![far](user-upload/${fx.picture.name})`, [fx.picture]);
      // Two answers of long lines after it put the picture a few screens up.
      const words = "a long line that wraps across the thread and pushes the picture far up ".repeat(50);
      for (let i = 0; i < 2; i += 1) await turn(page, `ECHO_ANSWER\n${Array.from({ length: 8 }, (_, k) => `${i}.${k} ${words}`).join("\n\n")}\n`, []);
      fx.pictures = await makePictures();
      const shown = Object.entries(fx.pictures).map(([alt, f]) => `![${alt}](user-upload/${f.name})`).join("\n\n");
      const table = `| webp | viewBox |\n| --- | --- |\n| ![photo](user-upload/${fx.pictures.photo.name}) | ![wide](user-upload/${fx.pictures.wide.name}) |`;
      await turn(page, `ECHO_ANSWER\nthe formats\n\n${shown}\n\n${table}`, Object.values(fx.pictures));
    });
  }
  if (!fx.id) return;

  for (const [form, options] of [["desktop", DESKTOP], ["phone", PHONE]]) {
    await run(`${form}: every clip of a loaded thread holds its box, fetches nothing before it plays and keeps the box once it plays`, async () => {
      const { ctx, page: p, gates } = await heldPage(browser, bag, options);
      try {
        await openThread(p);
        const before = await boxes(p);
        const held = boxedBeforeMetadata(before, `${form} load`);
        assert(held === before.length, `${form} load: ${before.length - held} clips read their metadata through the hold`);
        return await kept(p, gates, before, `${form} load`);
      } finally {
        await ctx.close();
      }
    });

    await run(`${form}: a clip just sent holds its box, fetches nothing before it plays and keeps the box once it plays`, async () => {
      const { ctx, page: p, gates } = await heldPage(browser, bag, options);
      try {
        await openThread(p);
        // An upload keeps its name, and the thread holds the wide clip already.
        // A name of its own picks the player just sent.
        const clip = { ...fx.clips.wide, name: `sent-${engine}-${form}-${TAG}.mp4` };
        let sent = null;
        const player = `[data-role="user"] video[src$="/${clip.name}"]`;
        await turn(p, `ECHO_ANSWER\nanswer ![clip](user-upload/${clip.name})`, [clip], async () => {
          await p.waitForSelector(player, { state: "attached", timeout: 10000 });
          sent = await p.$eval(player, (v) => ({ size: `${v.getAttribute("width")}x${v.getAttribute("height")}`, ready: v.readyState }));
          await boxes(p);
        });
        assert(sent.size === "640x360", `the clip just sent stands in the box ${sent.size}, want 640x360`);
        assert(sent.ready === 0, `the clip just sent read its metadata through the hold (readyState ${sent.ready})`);
        const before = await boxes(p);
        const held = boxedBeforeMetadata(before, `${form} sent`);
        assert(held === before.length, `${form} sent: ${before.length - held} clips read their metadata before they played`);
        return await kept(p, gates, before, `${form} sent`);
      } finally {
        await ctx.close();
      }
    });
  }

  await run("a clip of a thread opened through pe.js is made by the page's own document as pe.js parses it", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await page.evaluate(() => window.addEventListener("pe:navigate", (event) => event.detail.parsed.push((dom) => {
      window.__made = [...dom.querySelectorAll("video")].map((v) => v.ownerDocument === document);
    }), { once: true }));
    await page.evaluate((href) => window.pe.navigate(href), `/assistants/${fx.id}`);
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const made = await page.evaluate(() => window.__made);
    assert(made?.length && made.every(Boolean), `clips pe.js parsed, true where the page made them: ${JSON.stringify(made)}`);
  });

  for (const [form, options] of [["desktop", DESKTOP], ["phone", PHONE]]) {
    await run(`${form}: a picture far up the thread loads only as it nears the screen, in the box of its size`, async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options });
      const p = await ctx.newPage();
      L.wirePage(p, bag);
      const asked = [];
      p.on("request", (r) => { if (r.url().endsWith(`/${fx.picture.name}`)) asked.push(r.url()); });
      const read = () => p.$$eval(PICTURES, (nodes, name) => nodes.filter((n) => n.getAttribute("src").endsWith(`/${name}`)).map((n) => {
        const box = n.getBoundingClientRect();
        return { loading: n.loading, size: `${n.getAttribute("width")}x${n.getAttribute("height")}`, box: `${Math.round(box.width * 10) / 10}x${Math.round(box.height * 10) / 10}`, ratio: box.width / box.height, decoded: n.naturalWidth };
      }), fx.picture.name);
      // While the page parses, the thread stays at its end so far. A parse that
      // pauses behind the picture shows it there, and the browser loads it with
      // reason. So the page stays hidden until it is parsed.
      await p.addInitScript(() => {
        const hidden = new CSSStyleSheet();
        hidden.replaceSync("html { display: none }");
        document.adoptedStyleSheets = [hidden];
        document.addEventListener("readystatechange", () => { document.adoptedStyleSheets = []; }, { once: true });
      });
      try {
        await L.login(p);
        await openThread(p);
        await sleep(1500);
        const far = await read();
        const distance = await p.$eval(`${PICTURES}[src$="/${fx.picture.name}"]`, (n) => Math.round(n.closest("[data-assistant-scroll]").getBoundingClientRect().top - n.getBoundingClientRect().bottom));
        assert(far.length === 2 && distance > 4000, `want the attached picture and the answer's ${far.length} standing far up, ${distance}px above the screen`);
        assert(far.every((f) => f.loading === "lazy" && f.size === "640x400" && !f.decoded && Math.abs(f.ratio - 1.6) < 0.02), `want both pictures lazy and undecoded in a 640x400 box: ${JSON.stringify(far)}`);
        assert(!asked.length, `the picture was fetched ${distance}px off screen: ${asked.length} requests`);
        await p.$eval(`${PICTURES}[src$="/${fx.picture.name}"]`, (n) => n.scrollIntoView({ block: "center" }));
        await p.waitForFunction(({ selector, name }) => [...document.querySelectorAll(selector)].filter((n) => n.getAttribute("src").endsWith(`/${name}`)).every((n) => n.complete && n.naturalWidth > 0), { selector: PICTURES, name: fx.picture.name }, { timeout: 15000 });
        const near = await read();
        assert(asked.length >= 1, "the picture never was fetched on screen");
        assert(near.every((f, i) => f.box === far[i].box), `the boxes moved when the picture arrived: ${JSON.stringify({ far, near })}`);
        return `fetched only on screen, ${distance}px up before, its box ${far[0].box} kept`;
      } finally {
        await ctx.close();
      }
    });
  }

  for (const [form, options] of [["desktop", DESKTOP], ["phone", PHONE]]) {
    await run(`${form}: a WebP and an SVG hold their box while they load and keep it, a viewBox one and one that is no XML stand without a box`, async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options });
      const p = await ctx.newPage();
      L.wirePage(p, bag);
      const { photo, chart, wide, broken } = fx.pictures;
      const names = [photo, chart, wide, broken].map((f) => f.name);
      const asked = [];
      let open = () => {};
      const gate = new Promise((resolve) => { open = resolve; });
      await p.route(/\/media\/.*\.(webp|svg)(\?|$)/, async (route) => {
        asked.push(route.request().url().split("/").pop());
        await gate;
        await route.continue().catch(() => {});
      });
      const read = () => p.$$eval(PICTURES, (nodes, names) => nodes.filter((n) => names.includes(n.getAttribute("src").split("/").pop())).map((n) => {
        const box = n.getBoundingClientRect();
        return { name: n.getAttribute("src").split("/").pop(), width: n.getAttribute("width"), height: n.getAttribute("height"), box: { width: box.width, height: box.height }, natural: n.naturalWidth ? n.naturalWidth / n.naturalHeight : 0, complete: n.complete };
      }), names);
      try {
        await L.login(p);
        await openThread(p);
        const deadline = Date.now() + 15000;
        while (new Set(asked).size < names.length && Date.now() < deadline) await sleep(100);
        assert(new Set(asked).size === names.length, `the pictures at the end were not asked for: ${asked.join(", ")}`);
        const before = await read();
        const of = (list, file) => list.filter((f) => f.name === file.name);
        assert(before.length === 10 && before.every((f) => !f.natural), `want each picture twice, the table's two once more, and none drawn while held: ${JSON.stringify(before)}`);
        for (const [file, size] of [[photo, "640x400"], [chart, "320x200"]]) {
          assert(of(before, file).every((f) => `${f.width}x${f.height}` === size), `${file.name} stands as ${JSON.stringify(of(before, file))}, want ${size}`);
        }
        for (const file of [wide, broken]) {
          assert(of(before, file).every((f) => f.width === null && f.height === null), `${file.name} got a box: ${JSON.stringify(of(before, file))}`);
        }
        open();
        await p.$$eval(PICTURES, (nodes, names) => nodes.filter((n) => names.includes(n.getAttribute("src").split("/").pop())).forEach((n) => { n.loading = "eager"; }), names);
        await p.waitForFunction(({ selector, names }) => [...document.querySelectorAll(selector)].filter((n) => names.includes(n.getAttribute("src").split("/").pop())).every((n) => n.complete), { selector: PICTURES, names }, { timeout: 15000 });
        await sleep(300);
        const after = await read();
        const boxed = (list) => list.filter((f) => f.name !== wide.name && f.name !== broken.name);
        const sized = boxed(before);
        const moved = sized.filter((f, i) => {
          const now = boxed(after)[i];
          return now.name !== f.name || Math.abs(now.box.width - f.box.width) > 0.5 || Math.abs(now.box.height - f.box.height) > 0.5;
        });
        assert(!moved.length, `boxes changed size when the pictures arrived: ${JSON.stringify({ moved, after })}`);
        const drawn = after.filter((f) => f.name !== broken.name);
        assert(drawn.every((f) => f.natural && Math.abs(f.box.width / f.box.height / f.natural - 1) < 0.02), `a picture is drawn out of its shape: ${JSON.stringify(drawn)}`);
        assert(of(after, wide).every((f) => f.width === null && f.height === null), `the viewBox SVG reads as ${JSON.stringify(of(after, wide))}`);
        assert(of(after, broken).every((f) => !f.natural && f.width === null), `the SVG that is no XML reads as ${JSON.stringify(of(after, broken))}`);
        const row = await p.evaluate(({ photo, wide }) => {
          const cell = (name) => [...document.querySelectorAll("[data-assistant-scroll] table img")].find((n) => n.getAttribute("src").endsWith(`/${name}`));
          const table = cell(photo)?.closest("table");
          const box = (n) => n && Math.round(n.getBoundingClientRect().width);
          return { table: box(table), photo: box(cell(photo)), wide: box(cell(wide)) };
        }, { photo: photo.name, wide: wide.name });
        assert(row.table && row.photo >= row.table / 2 && row.wide < row.photo, `in the table the viewBox SVG squeezes the WebP beside it: ${JSON.stringify(row)}`);
        return `${sized.length} boxes kept (${sized.map((f) => `${Math.round(f.box.width)}x${Math.round(f.box.height)}`).slice(0, 2).join(", ")}), the viewBox and broken ones without a box, in the table the WebP ${row.photo} of ${row.table}px`;
      } finally {
        await ctx.close();
      }
    });
  }

  if (engine === L.engineList().slice(-1)[0]) {
    await run("the run deletes its assistant", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await postJSON(page, `/assistants/${fx.id}`, { form: "delete" });
    });
  }
});
