const L = require("./lib");
const { assert, BASE, sleep } = L;

// A picture of an assistant's thread opens in the viewer over the page
// (dc-lightbox, the thread's scroller, over PhotoSwipe) instead of a new tab:
// big, in the file's own size, the gallery every picture the thread shows in
// reading order, attachments, answers, a list, a table and a link to a
// picture alike, a picture just streamed in too. On the desktop the wheel and
// a click zoom, a drag pans, the arrow keys walk, Escape, the close button
// and a click beside the picture close, the top bar names the file and its
// download control serves the original. A picture in a link elsewhere and a
// click with Ctrl keep their links. An SVG without a size fills the screen.
// After a close the focus is back on the picture's link and the thread has
// not moved, or still follows its end. Back closes the viewer on its own
// history entry without loading the page, a second back leaves the page, a
// close by Escape leaves no entry behind and forward onto it changes nothing.
// The viewer wears the page's colors in both themes. On a phone a tap opens,
// a double tap and two fingers zoom, one finger pans, a sideways swipe walks,
// a swipe down, a tap or back closes, the page never zooms and the thread
// never scrolls, and it fits in landscape. The editor's assistant tab and a
// guest of a shared link open a picture the same way.
//
// The pictures are drawn in Chromium at the start. The phone's gestures go
// through CDP (Input.dispatchTouchEvent), so the run is Chromium's.
//
// Instance: like assistant-media.js's (tests/e2e/fakes first on PATH for the
// fake claude, a scratch HOME). The run makes one assistant, one project and
// one link and deletes them.

const TAG = Date.now().toString(36).slice(-5);
const PHONE = { ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const PICTURES = "dc-lightbox img.dc-assistant-media";
const PROJECT = `zzlb-${TAG}`;
const name = (kind, ext = "png") => `${kind}-${TAG}.${ext}`;

async function makePictures() {
  const browser = await L.launch("chromium");
  try {
    const page = await browser.newPage();
    const draw = (width, height) => page.evaluate(async ({ width, height }) => {
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const g = canvas.getContext("2d");
      g.fillStyle = "#f4f1e8";
      g.fillRect(0, 0, width, height);
      g.strokeStyle = "#7a7";
      for (let x = 0.5; x < width; x += 20) g.strokeRect(x, 0, 0, height);
      for (let y = 0.5; y < height; y += 20) g.strokeRect(0, y, width, 0);
      g.fillStyle = "#c33";
      g.fillRect(width / 4, height / 4, width / 2, height / 2);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
      let s = "";
      for (const b of new Uint8Array(await blob.arrayBuffer())) s += String.fromCharCode(b);
      return btoa(s);
    }, { width, height });
    const png = async (kind, width, height) => ({ name: name(kind), mimeType: "image/png", buffer: Buffer.from(await draw(width, height), "base64") });
    return {
      board: await png("board", 2400, 1600),
      tall: await png("tall", 900, 1950),
      icon: await png("icon", 32, 32),
      wide: { name: name("wide", "svg"), mimeType: "image/svg+xml", buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 150"><rect width="300" height="150" fill="#36c"/><circle cx="150" cy="75" r="50" fill="#fc3"/></svg>') },
    };
  } finally {
    await browser.close();
  }
}

async function postAs(page, path, body) {
  const res = await page.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { path, body });
  assert(res.ok, `POST ${path} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text;
}

const answers = (p) => p.locator('[data-role="assistant"][data-state="complete"]').count();

async function answered(p, before) {
  await p.waitForFunction((n) => document.querySelectorAll('[data-role="assistant"][data-state="complete"]').length > n, before, { timeout: 30000 });
}

// turn sends one message with files through the box and waits for the fake
// claude's answer, which is the lines after the first.
async function turn(page, text, files) {
  if (files.length) {
    await page.setInputFiles("input[data-assistant-file]", files);
    await page.waitForFunction((count) => document.querySelectorAll("[data-assistant-attachment-remove]").length === count, files.length, { timeout: 20000 });
  }
  const before = await answers(page);
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
  await answered(page, before);
}

async function openThread(page, url = `${BASE}/assistants/${fx.id}`) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForFunction(() => customElements.get("dc-lightbox") && document.querySelector("dc-lightbox img.dc-assistant-media"), null, { timeout: 15000 });
  await sleep(600);
}

const viewer = (p) => p.evaluate(() => {
  const root = document.querySelector(".pswp");
  const holder = root && [...root.querySelectorAll(".pswp__item")].find((h) => h.getAttribute("aria-hidden") === "false");
  const img = holder?.querySelector("img.pswp__img:not(.pswp__img--placeholder)");
  const box = img?.getBoundingClientRect();
  const focus = document.activeElement;
  return {
    open: !!root?.classList.contains("pswp--open"),
    counter: root?.querySelector(".pswp__counter")?.textContent || "",
    name: root?.querySelector(".pswp__name")?.textContent || "",
    download: root?.querySelector(".pswp__button--download")?.href || "",
    natural: img?.naturalWidth || 0,
    box: box ? { x: Math.round(box.left), y: Math.round(box.top), width: Math.round(box.width), height: Math.round(box.height) } : null,
    scale: window.visualViewport.scale,
    focus: focus?.closest?.("a")?.getAttribute("href") || focus?.tagName || "",
  };
});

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

// picture is the nth picture of the thread whose file is named, scrolled
// into the middle of the thread.
async function picture(p, file, nth = 0, host = "") {
  const img = p.locator(`${host} ${PICTURES}[src$="/${file}"]`).nth(nth);
  await img.evaluate((el) => el.scrollIntoView({ block: "center" }));
  await sleep(500);
  return img;
}

async function walk(p) {
  const names = [];
  for (let i = 0; i < 40; i += 1) {
    const v = await viewer(p);
    names.push(v.name);
    const [at, of] = v.counter.split(" / ").map(Number);
    if (at === of) break;
    await p.keyboard.press("ArrowRight");
    await sleep(450);
  }
  return names;
}

const fx = {};

L.runFeature("assistant-lightbox", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  await run("the owner builds a thread of pictures", async () => {
    fx.pictures = await makePictures();
    const { board, tall, icon, wide } = fx.pictures;
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = JSON.parse(await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    await postAs(page, `/assistants/${fx.id}`, { form: "rename", title: `lightbox-${TAG}` });
    await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const answer = [
      "ECHO_ANSWER",
      "Pictures in a list:",
      "",
      `- ![tall](user-upload/${tall.name})`,
      `- the icon ![icon](user-upload/${icon.name}) in a line`,
      "",
      "| svg | link |",
      "| --- | --- |",
      `| ![wide](user-upload/${wide.name}) | [the board](user-upload/${board.name}) |`,
      "",
      `[![elsewhere](user-upload/${icon.name})](https://example.test/)`,
    ].join("\n");
    await turn(page, answer, [board, tall, icon, wide]);
    const words = "a long line that wraps across the thread and pushes the pictures up ".repeat(40);
    await turn(page, `ECHO_ANSWER\n${Array.from({ length: 6 }, (_, k) => `${k} ${words}`).join("\n\n")}\n`, []);
    fx.order = [board, tall, icon, wide, tall, icon, wide, board].map((f) => f.name);
  });
  if (!fx.id) return;

  try {
    await run("desktop: a click opens the picture big over the page in its own size, the gallery is the thread's pictures in reading order", async () => {
      await openThread(page);
      const img = await picture(page, fx.pictures.board.name);
      const thumb = await img.boundingBox();
      await img.click();
      const v = await opened(page);
      assert(v.open && v.name === fx.pictures.board.name && v.counter === `1 / ${fx.order.length}`, `the viewer reads ${JSON.stringify(v)}`);
      assert(v.natural === 2400 && v.box.width > thumb.width * 1.5, `the picture is not shown big in its own size: ${JSON.stringify(v)} against ${JSON.stringify(thumb)}`);
      const names = await walk(page);
      assert(JSON.stringify(names) === JSON.stringify(fx.order), `the gallery walks ${names.join(", ")}`);
      await page.keyboard.press("Escape");
      await closed(page);
      return `${names.length} pictures`;
    });

    await run("desktop: the wheel and a click zoom, a drag pans, the arrow keys walk, the close button and a click beside the picture close", async () => {
      const img = await picture(page, fx.pictures.board.name);
      await img.click();
      const fit = await opened(page);
      await page.mouse.move(700, 450);
      await page.mouse.wheel(0, -600);
      await sleep(500);
      const wheeled = await viewer(page);
      assert(wheeled.box.width > fit.box.width * 1.3, `the wheel did not zoom: ${fit.box.width} to ${wheeled.box.width}`);
      await page.mouse.down();
      await page.mouse.move(500, 300, { steps: 8 });
      await page.mouse.up();
      await sleep(500);
      const dragged = await viewer(page);
      assert(dragged.box.x < wheeled.box.x - 50 && dragged.box.width === wheeled.box.width, `the drag did not pan: ${JSON.stringify([wheeled.box, dragged.box])}`);
      await page.mouse.click(700, 450);
      await sleep(600);
      const back = await viewer(page);
      await page.mouse.click(700, 450);
      await sleep(600);
      const clicked = await viewer(page);
      assert(back.box.width === fit.box.width && clicked.box.width > fit.box.width * 1.5, `a click did not zoom: ${JSON.stringify([fit.box, back.box, clicked.box])}`);
      await page.keyboard.press("ArrowRight");
      await sleep(500);
      const next = (await viewer(page)).name;
      await page.keyboard.press("ArrowLeft");
      await sleep(500);
      assert(next === fx.order[1] && (await viewer(page)).name === fx.order[0], `the arrows walk to ${next} and back to ${(await viewer(page)).name}`);
      await page.click(".pswp__button--close");
      await closed(page);
      await (await picture(page, fx.pictures.icon.name)).click();
      const icon = await opened(page);
      assert(icon.box.width === 32, `the icon opens at ${icon.box.width}px, not its own 32`);
      await page.mouse.click(icon.box.x + 16, icon.box.y + 16);
      await sleep(600);
      assert((await viewer(page)).box.width > 400, "a click on the icon did not show it as large as the screen");
      await page.mouse.click(250, 200);
      const after = await closed(page);
      assert(!after.open, "a click beside the picture did not close the viewer");
    });

    await run("desktop: after Escape the focus is back on the picture's link and the thread has not moved", async () => {
      const img = await picture(page, fx.pictures.tall.name, 1);
      await img.click();
      await opened(page);
      const top = await scrollTop(page);
      await page.keyboard.press("ArrowRight");
      await sleep(400);
      await page.keyboard.press("ArrowLeft");
      await sleep(400);
      await page.keyboard.press("Escape");
      const v = await closed(page);
      const href = await img.evaluate((el) => el.closest("a").getAttribute("href"));
      assert(v.focus === href, `the focus is on ${v.focus}, not ${href}`);
      assert(await scrollTop(page) === top, `the thread moved from ${top} to ${await scrollTop(page)}`);
    });

    await run("desktop: the top bar names the file and its download control serves the original as a file", async () => {
      await (await picture(page, fx.pictures.board.name)).click();
      const v = await opened(page);
      const got = await page.evaluate(async (url) => {
        const r = await fetch(url);
        return { status: r.status, disposition: r.headers.get("content-disposition") || "", size: (await r.arrayBuffer()).byteLength };
      }, v.download);
      assert(v.name === fx.pictures.board.name && new URL(v.download).pathname.endsWith(`/user-upload/${fx.pictures.board.name}`), `the bar reads ${v.name} and ${v.download}`);
      assert(got.status === 200 && got.disposition.startsWith("attachment") && got.size === fx.pictures.board.buffer.length, `the download answered ${JSON.stringify(got)}`);
      await page.keyboard.press("Escape");
      await closed(page);
    });

    await run("desktop: an SVG without a size fills the screen, a picture in a link elsewhere and a click with Ctrl keep their links", async () => {
      await (await picture(page, fx.pictures.wide.name)).click();
      const v = await opened(page);
      const view = page.viewportSize();
      assert(Math.abs(v.box.width / v.box.height - 2) < 0.02 && v.box.width >= view.width * 0.95, `the SVG stands at ${JSON.stringify(v.box)}`);
      await page.keyboard.press("Escape");
      await closed(page);
      for (const [img, modifiers] of [[page.locator('a[href="https://example.test/"] img.dc-assistant-media'), []], [await picture(page, fx.pictures.board.name), ["Control"]]]) {
        await img.scrollIntoViewIfNeeded();
        const popup = page.context().waitForEvent("page", { timeout: 5000 });
        await img.click({ modifiers });
        await (await popup).close();
        await sleep(400);
        assert(!(await viewer(page)).open, `the viewer opened for ${modifiers.length ? "a click with Ctrl" : "a picture in a link elsewhere"}`);
      }
    });

    await run("desktop: a picture of an answer that arrives by the stream opens without a reload, and the end stays followed", async () => {
      const before = await answers(page);
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: `ECHO_ANSWER\nOnce more ![again](user-upload/${fx.pictures.board.name})` });
      await answered(page, before);
      const last = page.locator(PICTURES).last();
      await last.waitFor({ state: "visible", timeout: 10000 });
      await page.$eval("dc-lightbox", (s) => { s.scrollTop = s.scrollHeight; });
      await sleep(800);
      await last.click();
      const v = await opened(page);
      const total = fx.order.length + 1;
      assert(v.counter === `${total} / ${total}` && v.name === fx.pictures.board.name, `the streamed picture opens as ${v.counter} ${v.name}`);
      const grown = await answers(page);
      const lines = Array.from({ length: 30 }, (_, k) => `line ${k} of an answer that lands while the viewer is open`).join("\n\n");
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: `ECHO_ANSWER\n${lines}` });
      await answered(page, grown);
      await sleep(600);
      await page.keyboard.press("Escape");
      await closed(page);
      await sleep(600);
      const rest = await page.$eval("dc-lightbox", (s) => s.scrollHeight - s.scrollTop - s.clientHeight);
      assert(rest < 4, `the thread no longer follows its end, ${rest}px below`);
    });

    await run("desktop: the viewer wears the page's colors in both themes", async () => {
      const seen = [];
      for (const scheme of ["dark", "light"]) {
        await page.emulateMedia({ colorScheme: scheme });
        await sleep(300);
        await (await picture(page, fx.pictures.tall.name)).click();
        await opened(page);
        const colors = await page.evaluate(() => ({ bg: getComputedStyle(document.querySelector(".pswp__bg")).backgroundColor, body: getComputedStyle(document.body).backgroundColor, name: getComputedStyle(document.querySelector(".pswp__name")).color, text: getComputedStyle(document.body).color }));
        assert(colors.bg === colors.body && colors.name === colors.text, `${scheme}: ${JSON.stringify(colors)}`);
        seen.push(colors.bg);
        await page.keyboard.press("Escape");
        await closed(page);
      }
      assert(seen[0] !== seen[1], `both themes show ${seen[0]}`);
      await page.emulateMedia({ colorScheme: null });
    });

    await run("desktop: back closes the viewer without a load, the thread stays, the focus is back on the picture, a second back leaves the page", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await openThread(page);
      const img = await picture(page, fx.pictures.tall.name, 1);
      const href = await img.evaluate((el) => el.closest("a").getAttribute("href"));
      const where = async () => Math.round((await img.boundingBox()).y);
      const url = page.url();
      await page.evaluate(() => { window.__host = document.querySelector("dc-assistant"); });
      const stays = () => page.evaluate(() => window.__host === document.querySelector("dc-assistant"));
      await img.click();
      await opened(page);
      const top = await where();
      await page.goBack();
      const back = await closed(page);
      assert(page.url() === url && await stays() && back.focus === href && await where() === top, `back left ${page.url()}, the page loaded again or the focus is on ${back.focus}, the picture at ${await where()} of ${top}`);
      await img.click();
      await opened(page);
      await page.keyboard.press("Escape");
      await closed(page);
      await sleep(400);
      await page.goForward();
      await sleep(800);
      assert(page.url() === url && await stays() && !(await viewer(page)).open && await where() === top, `forward onto the closed viewer's entry changed the page: ${page.url()}, the picture at ${await where()} of ${top}`);
      await page.goBack({ waitUntil: "domcontentloaded" });
      assert(new URL(page.url()).pathname === "/projects", `the second back stayed at ${page.url()}`);
    });

    const ctx = await browser.newContext(PHONE);
    const phone = await ctx.newPage();
    L.wirePage(phone, bag);
    const cdp = await ctx.newCDPSession(phone);
    const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], i) => ({ x, y, id: i + 1 })) });
    const tap = async (x, y) => { await touch("touchStart", [[x, y]]); await sleep(30); await touch("touchEnd", []); };
    const doubleTap = async (x, y) => { await tap(x, y); await sleep(80); await tap(x, y); await sleep(700); };
    const drag = async (from, to, steps = 12) => {
      await touch("touchStart", [from]);
      for (let i = 1; i <= steps; i += 1) {
        await touch("touchMove", [[from[0] + ((to[0] - from[0]) * i) / steps, from[1] + ((to[1] - from[1]) * i) / steps]]);
        await sleep(16);
      }
      await touch("touchEnd", []);
      await sleep(700);
    };
    const pinch = async (x, y, from, to, steps = 12) => {
      await touch("touchStart", [[x - from, y], [x + from, y]]);
      for (let i = 1; i <= steps; i += 1) {
        const d = from + ((to - from) * i) / steps;
        await touch("touchMove", [[x - d, y], [x + d, y]]);
        await sleep(16);
      }
      await touch("touchEnd", []);
      await sleep(700);
    };
    const tapPicture = async (file, nth = 0) => {
      const box = await (await picture(phone, file, nth)).boundingBox();
      await tap(box.x + box.width / 2, box.y + box.height / 2);
      return opened(phone);
    };

    try {
      await run("phone: a tap opens, a double tap and two fingers zoom, one finger pans, the page never zooms and the thread never scrolls", async () => {
        await L.login(phone);
        await openThread(phone);
        const fit = await tapPicture(fx.pictures.board.name);
        assert(fit.open && fit.box.width === 390, `a tap opened ${JSON.stringify(fit)}`);
        const at = await scrollTop(phone);
        await doubleTap(195, 422);
        const doubled = await viewer(phone);
        await pinch(195, 422, 40, 150);
        const pinched = await viewer(phone);
        await drag([200, 500], [100, 300]);
        const panned = await viewer(phone);
        await doubleTap(195, 422);
        const back = await viewer(phone);
        assert(doubled.box.width > fit.box.width * 2 && pinched.box.width > doubled.box.width, `zoom read ${fit.box.width}, ${doubled.box.width}, ${pinched.box.width}`);
        assert(panned.box.x < pinched.box.x - 50 && panned.box.y < pinched.box.y - 50, `the pan read ${JSON.stringify([pinched.box, panned.box])}`);
        assert(back.box.width === fit.box.width, `a double tap did not zoom back out: ${back.box.width}`);
        assert([fit, doubled, pinched, panned, back].every((v) => v.scale === 1) && await scrollTop(phone) === at, `the page zoomed or the thread scrolled: ${at} to ${await scrollTop(phone)}`);
      });

      await run("phone: a sideways swipe walks, a swipe down and a tap close, the focus is back on the picture", async () => {
        const top = await scrollTop(phone);
        await drag([340, 422], [40, 422], 10);
        const next = await viewer(phone);
        await drag([50, 422], [350, 422], 10);
        const prev = await viewer(phone);
        assert(next.name === fx.order[1] && prev.name === fx.order[0], `the swipes walk to ${next.name} and back to ${prev.name}`);
        await drag([195, 400], [195, 760]);
        const down = await closed(phone);
        await tapPicture(fx.pictures.board.name);
        await tap(195, 422);
        const tapped = await closed(phone);
        const href = await phone.locator(`${PICTURES}[src$="/${fx.pictures.board.name}"]`).first().evaluate((el) => el.closest("a").getAttribute("href"));
        assert(down.focus === href && tapped.focus === href, `the focus is on ${down.focus} and ${tapped.focus}`);
        assert(await scrollTop(phone) === top, `the thread moved from ${top} to ${await scrollTop(phone)}`);
      });

      await run("phone: turned to landscape the picture fits the screen", async () => {
        await tapPicture(fx.pictures.tall.name);
        await phone.setViewportSize({ width: 844, height: 390 });
        await sleep(800);
        const v = await viewer(phone);
        await phone.setViewportSize({ width: 390, height: 844 });
        await sleep(600);
        await tap(195, 422);
        await closed(phone);
        assert(v.box.height <= 390 && v.box.y >= 0 && v.box.x > 0 && v.box.x + v.box.width < 844, `the picture stands at ${JSON.stringify(v.box)}`);
      });

      await run("phone: back closes the viewer without a load, the thread stays, the focus is back on the picture, a second back leaves the page", async () => {
        const url = phone.url();
        await phone.evaluate(() => { window.__host = document.querySelector("dc-assistant"); });
        await tapPicture(fx.pictures.tall.name);
        const img = phone.locator(`${PICTURES}[src$="/${fx.pictures.tall.name}"]`).first();
        const where = async () => Math.round((await img.boundingBox()).y);
        const top = await where();
        const href = await img.evaluate((el) => el.closest("a").getAttribute("href"));
        await phone.goBack();
        const v = await closed(phone);
        const same = await phone.evaluate(() => window.__host === document.querySelector("dc-assistant"));
        assert(phone.url() === url && same && v.focus === href && await where() === top, `back left ${phone.url()}, the page loaded again or the focus is on ${v.focus}, the picture at ${await where()} of ${top}`);
        await phone.goBack({ waitUntil: "domcontentloaded" });
        assert(new URL(phone.url()).pathname === "/projects", `the second back stayed at ${phone.url()}`);
      });
    } finally {
      await ctx.close();
    }

    await run("editor tab: a picture of the assistant's tab opens in the viewer, Escape gives the focus back and back closes it in place", async () => {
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
      const img = await picture(page, fx.pictures.board.name, 0, host);
      await img.click();
      const v = await opened(page);
      assert(v.name === fx.pictures.board.name && v.natural === 2400, `the tab's viewer reads ${JSON.stringify(v)}`);
      await page.keyboard.press("Escape");
      const after = await closed(page);
      const href = await img.evaluate((el) => el.closest("a").getAttribute("href"));
      const front = await page.evaluate(() => [...document.querySelectorAll(".editor-tab.active")].map((t) => t.dataset.path));
      assert(after.focus === href && front.includes(`//assistant/${fx.id}`), `focus ${after.focus}, front tabs ${front}`);
      const url = page.url();
      await page.evaluate((h) => { window.__host = document.querySelector(h); }, host);
      await img.click();
      await opened(page);
      await page.goBack();
      const back = await closed(page);
      const same = await page.evaluate((h) => window.__host === document.querySelector(h), host);
      assert(page.url() === url && same && back.focus === href, `back in the tab left ${page.url()} or loaded the tab again, the focus on ${back.focus}`);
    });

    await run("guest: a guest of a shared link opens a picture, its download stays inside the link, a tap and back close it", async () => {
      const made = await postAs(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `lightbox-${TAG}`, assistant: fx.id });
      const link = new URL((made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]);
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      fx.link = await page.locator("[data-share-row]", { has: page.locator(`[data-share-assistant="${fx.id}"]`) }).first().getAttribute("data-share-row");
      const guestCtx = await browser.newContext(PHONE);
      try {
        const guest = await guestCtx.newPage();
        L.wirePage(guest, bag);
        await openThread(guest, `${BASE}${link.pathname}/assistants/${fx.id}`);
        const box = await (await picture(guest, fx.pictures.board.name)).boundingBox();
        await guest.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
        const v = await opened(guest);
        assert(v.name === fx.pictures.board.name && v.natural === 2400, `the guest's viewer reads ${JSON.stringify(v)}`);
        assert(new URL(v.download).pathname.startsWith(`${link.pathname}/assistants/${fx.id}/media/`), `the guest's download leaves the link: ${v.download}`);
        await guest.touchscreen.tap(195, 422);
        assert(!(await closed(guest)).open, "a tap did not close the guest's viewer");
        const url = guest.url();
        await guest.evaluate(() => { window.__host = document.querySelector("dc-share-chat"); });
        await guest.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
        await opened(guest);
        await guest.goBack();
        await closed(guest);
        const same = await guest.evaluate(() => window.__host === document.querySelector("dc-share-chat"));
        assert(guest.url() === url && same, `back left the guest at ${guest.url()} or loaded the page again`);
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
