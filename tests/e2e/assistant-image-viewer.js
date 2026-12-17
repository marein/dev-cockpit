const fs = require("fs");
const L = require("./lib");
const { assert, BASE, sleep } = L;

const TAG = Date.now().toString(36).slice(-5);
const VIEWER = "[data-image-viewer]";
const THREAD = "dc-assistant [data-assistant-log] img.dc-assistant-media";

const formatSize = (bytes) => {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
};

async function postJSON(page, path, body) {
  const res = await page.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { path, body });
  assert(res.ok, `POST ${path} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text.trim().startsWith("{") ? JSON.parse(res.text) : res.text;
}

async function paint(page, name, width, height, color) {
  const base64 = await page.evaluate(async ({ width, height, color }) => {
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const g = canvas.getContext("2d");
    g.fillStyle = color;
    g.fillRect(0, 0, width, height);
    g.fillStyle = "#fff";
    for (let x = 0; x < width; x += 100) g.fillRect(x, 0, 4, height);
    for (let y = 0; y < height; y += 100) g.fillRect(0, y, width, 4);
    const blob = await new Promise((done) => canvas.toBlob(done, "image/png"));
    const bytes = new Uint8Array(await blob.arrayBuffer());
    let text = "";
    for (let i = 0; i < bytes.length; i += 0x8000) text += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(text);
  }, { width, height, color });
  return { name, mimeType: "image/png", buffer: Buffer.from(base64, "base64") };
}

async function openThread(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await page.waitForFunction((sel) => [...document.querySelectorAll(sel)].every((i) => i.complete && i.naturalWidth > 0), THREAD, { timeout: 20000 });
}

async function turn(page, text, files) {
  await page.setInputFiles("input[data-assistant-file]", files);
  await page.waitForFunction((count) => document.querySelectorAll("[data-assistant-attachment-remove]").length === count, files.length, { timeout: 20000 });
  const answered = await page.locator('[data-role="assistant"][data-state="complete"]').count();
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
  await page.waitForFunction((n) => document.querySelectorAll('[data-role="assistant"][data-state="complete"]').length > n, answered, { timeout: 30000 });
}

const state = (page) => page.evaluate((sel) => {
  const dialog = document.querySelector(sel);
  const shown = (node) => {
    const style = getComputedStyle(node);
    const box = node.getBoundingClientRect();
    return style.display !== "none" && style.visibility !== "hidden" && box.width > 0 && box.height > 0;
  };
  const picture = dialog.querySelector("[data-viewer-picture]");
  const stage = dialog.querySelector("[data-viewer-stage]").getBoundingClientRect();
  const rect = picture.getBoundingClientRect();
  const button = (name) => {
    const node = dialog.querySelector(`[data-viewer-${name}]`);
    return { shown: shown(node), disabled: Boolean(node.disabled) };
  };
  return {
    open: dialog.open && shown(dialog),
    box: dialog.getBoundingClientRect().toJSON(),
    zoom: Number(dialog.dataset.zoom || 0),
    name: dialog.querySelector("[data-viewer-name]").textContent,
    size: shown(dialog.querySelector("[data-viewer-size]")) ? dialog.querySelector("[data-viewer-size]").textContent : "",
    count: shown(dialog.querySelector("[data-viewer-count]")) ? dialog.querySelector("[data-viewer-count]").textContent : "",
    prev: button("prev"),
    next: button("next"),
    zoomOut: button("zoom-out"),
    fit: button("fit"),
    download: dialog.querySelector("[data-viewer-download]").getAttribute("href"),
    picture: { left: rect.left, top: rect.top, width: rect.width, height: rect.height, src: picture.getAttribute("src") },
    stage: { left: stage.left, top: stage.top, width: stage.width, height: stage.height },
    focusInside: dialog.contains(document.activeElement),
    background: getComputedStyle(dialog).backgroundColor,
  };
}, VIEWER);

const waitFor = (page, check, arg, what) => page.waitForFunction(check, arg, { timeout: 10000 }).catch(() => { throw new Error(`timed out waiting: ${what}`); });
const waitZoom = (page, [low, high], what) => waitFor(page, ({ sel, low, high }) => {
  const zoom = Number(document.querySelector(sel).dataset.zoom || 0);
  return zoom >= low && zoom <= high;
}, { sel: VIEWER, low, high }, what);
const waitCount = (page, count) => waitFor(page, ({ sel, count }) => document.querySelector(`${sel} [data-viewer-count]`).textContent === count && Number(document.querySelector(sel).dataset.zoom) > 0, { sel: VIEWER, count }, `count ${count}`);
const waitClosed = (page) => waitFor(page, (sel) => !document.querySelector(sel).open && getComputedStyle(document.querySelector(sel)).display === "none", VIEWER, "the viewer closes");
const settle = () => sleep(300);

function covers(s) {
  const p = s.picture;
  const st = s.stage;
  const wide = p.width > st.width + 1;
  const tall = p.height > st.height + 1;
  const xOk = wide ? p.left <= st.left + 1 && p.left + p.width >= st.left + st.width - 1 : Math.abs(p.left + p.width / 2 - (st.left + st.width / 2)) < 2;
  const yOk = tall ? p.top <= st.top + 1 && p.top + p.height >= st.top + st.height - 1 : Math.abs(p.top + p.height / 2 - (st.top + st.height / 2)) < 2;
  return xOk && yOk;
}

const luminance = (color) => {
  const [r, g, b] = (color.match(/[\d.]+/g) || []).map(Number);
  const unit = color.startsWith("color(") ? 1 : 255;
  return (0.2126 * r + 0.7152 * g + 0.0722 * b) / unit;
};

const fx = {};

L.runFeature("assistant-image-viewer", async ({ engine, browser, page, run, bag }) => {
  try {
    await run("the owner builds a thread of three pictures, two attached and one the answer shows", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      fx.wide = await paint(page, `wide-${TAG}.png`, 1600, 1000, "#2a6");
      fx.tall = await paint(page, `tall-${TAG}.png`, 800, 1200, "#26a");
      fx.id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      assert(fx.id, "no assistant was made");
      await openThread(page, fx.id);
      await turn(page, `ECHO_ANSWER\nhere ![the tall one](user-upload/${fx.tall.name})`, [fx.wide, fx.tall]);
      await openThread(page, fx.id);
      const pictures = await page.$$eval(THREAD, (nodes) => nodes.map((n) => ({ src: n.getAttribute("src").split("/").pop(), linked: n.parentElement.tagName === "A", size: n.parentElement.dataset.size || "" })));
      assert(pictures.length === 3, `the thread shows ${pictures.length} pictures: ${JSON.stringify(pictures)}`);
      assert(pictures.every((p) => p.linked), `a picture stands in no link: ${JSON.stringify(pictures)}`);
      assert(pictures[0].size === String(fx.wide.buffer.length) && !pictures[2].size, `the server sizes are ${JSON.stringify(pictures)}`);
      fx.single = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      await openThread(page, fx.single);
      await turn(page, "ECHO_ANSWER\nseen", [{ ...fx.wide, name: `single-${TAG}.png` }]);
      return pictures.map((p) => p.src).join(", ");
    });
    if (!fx.id) return;

    await run("the module's math: fit, clamp, zoom at a point, swipe outcome, download address and file name", async () => {
      await openThread(page, fx.id);
      const out = await page.evaluate(async () => {
        const m = await import("@dc/image-viewer");
        const picture = { width: 2000, height: 1000 };
        const box = { width: 1000, height: 800 };
        const fit = m.fitView(picture, box);
        const zoomed = m.zoomAt(fit, 2, { x: 300, y: 400 }, picture, box);
        const under = (view, point) => ({ x: (point.x - view.x) / view.scale, y: (point.y - view.y) / view.scale });
        const far = m.clampView({ scale: 2, x: 99999, y: -99999 }, picture, box);
        return {
          fit,
          small: m.fitScale({ width: 100, height: 50 }, box),
          before: under(fit, { x: 300, y: 400 }),
          after: under(zoomed, { x: 300, y: 400 }),
          zoomedScale: zoomed.scale,
          tooFar: m.zoomAt(fit, 1000, { x: 0, y: 0 }, picture, box).scale,
          tooNear: m.zoomAt(fit, 0.01, { x: 0, y: 0 }, picture, box).scale,
          far,
          swipes: [m.swipeOutcome(-80, 10), m.swipeOutcome(80, -10), m.swipeOutcome(5, 120), m.swipeOutcome(30, 30), m.swipeOutcome(-20, -200)],
          download: m.downloadURL("/assistants/a/media/user-upload/a%20b.png"),
          name: m.fileName("/assistants/a/media/user-upload/a%20b.png"),
          zoomedFit: m.isZoomed(fit, picture, box),
          zoomedTwice: m.isZoomed(zoomed, picture, box),
        };
      });
      assert(out.fit.scale === 0.5 && out.fit.x === 0 && out.fit.y === 150, `the fit is ${JSON.stringify(out.fit)}`);
      assert(out.small === 1, `a small picture is blown up to ${out.small}`);
      assert(Math.abs(out.before.x - out.after.x) < 1e-6 && Math.abs(out.before.y - out.after.y) < 1e-6, `the point under the pointer moved: ${JSON.stringify(out)}`);
      assert(out.zoomedScale === 2 && out.tooFar === 4 && out.tooNear === 0.5, `the bounds are ${out.zoomedScale} ${out.tooFar} ${out.tooNear}`);
      assert(out.far.x === 0 && out.far.y === 800 - 2000, `a far pan is clamped to ${JSON.stringify(out.far)}`);
      assert(JSON.stringify(out.swipes) === JSON.stringify(["next", "prev", "close", "", ""]), `the swipes read ${out.swipes}`);
      assert(out.download === "/assistants/a/media/user-upload/a%20b.png?download=1" && out.name === "a b.png", `download ${out.download}, name ${out.name}`);
      assert(!out.zoomedFit && out.zoomedTwice, "isZoomed is wrong");
    });

    await run("desktop: a click opens the first picture full screen with its name, the size the server gave and its place, focus inside", async () => {
      await openThread(page, fx.id);
      await page.locator(THREAD).first().click();
      await waitCount(page, "1 / 3");
      const s = await state(page);
      const view = page.viewportSize();
      assert(s.open && Math.round(s.box.width) === view.width && Math.round(s.box.height) === view.height, `the viewer stands at ${JSON.stringify(s.box)}`);
      assert(s.name === fx.wide.name && s.size === formatSize(fx.wide.buffer.length), `it names ${s.name} ${s.size}`);
      assert(s.prev.shown && s.prev.disabled && s.next.shown && !s.next.disabled, `the steps are ${JSON.stringify([s.prev, s.next])}`);
      assert(s.zoom === 1 && s.zoomOut.disabled && s.fit.disabled, `it opens zoomed ${s.zoom}`);
      assert(covers(s), `the fitted picture is off center: ${JSON.stringify(s.picture)} in ${JSON.stringify(s.stage)}`);
      assert(s.focusInside && await page.evaluate(() => document.activeElement.matches("[data-viewer-close]")), "the close button has no focus");
      for (let i = 0; i < 9; i += 1) {
        await page.keyboard.press(i % 3 ? "Tab" : "Shift+Tab");
        assert(await page.evaluate((sel) => document.querySelector(sel).contains(document.activeElement), VIEWER), `Tab ${i + 1} left the viewer`);
      }
      return `${s.name} ${s.size}`;
    });

    await run("desktop: the wheel zooms towards the pointer, the buttons zoom in, out and fit, a double click toggles, a drag pans and stays clamped", async () => {
      const s0 = await state(page);
      const at = { x: s0.picture.left + s0.picture.width * 0.25, y: s0.picture.top + s0.picture.height * 0.3 };
      const under = (s) => ({ x: (at.x - s.picture.left) / s.picture.width, y: (at.y - s.picture.top) / s.picture.height });
      await page.mouse.move(at.x, at.y);
      await page.mouse.wheel(0, -300);
      await waitZoom(page, [1.3, 1000], "the wheel zooms in");
      await settle();
      const s1 = await state(page);
      const [a, b] = [under(s0), under(s1)];
      assert(Math.abs(a.x - b.x) < 0.01 && Math.abs(a.y - b.y) < 0.01, `the point under the pointer moved from ${JSON.stringify(a)} to ${JSON.stringify(b)}`);
      assert(await page.evaluate(() => window.scrollY === 0 && window.visualViewport.scale === 1), "the wheel moved the page");
      await page.click("[data-viewer-fit]");
      await waitZoom(page, [0.99, 1.01], "fit");
      await page.click("[data-viewer-zoom-in]");
      await waitZoom(page, [1.49, 1.51], "zoom in");
      await page.click("[data-viewer-zoom-in]");
      await waitZoom(page, [2.24, 2.26], "zoom in twice");
      await page.click("[data-viewer-zoom-out]");
      await waitZoom(page, [1.49, 1.51], "zoom out");
      await page.keyboard.press("0");
      await waitZoom(page, [0.99, 1.01], "0 fits");
      await page.keyboard.press("+");
      await waitZoom(page, [1.49, 1.51], "+ zooms in");
      await page.keyboard.press("-");
      await waitZoom(page, [0.99, 1.01], "- zooms out");
      const p = (await state(page)).picture;
      await page.mouse.dblclick(p.left + p.width / 2, p.top + p.height / 2);
      await waitZoom(page, [2, 1000], "a double click zooms in");
      await settle();
      const before = await state(page);
      const mid = { x: before.stage.left + before.stage.width / 2, y: before.stage.top + before.stage.height / 2 };
      await page.mouse.move(mid.x, mid.y);
      await page.mouse.down();
      await page.mouse.move(mid.x + 60, mid.y + 40, { steps: 6 });
      const moved = await state(page);
      assert(Math.abs(moved.picture.left - before.picture.left - 60) < 2 && Math.abs(moved.picture.top - before.picture.top - 40) < 2, `a drag moved the picture by ${moved.picture.left - before.picture.left},${moved.picture.top - before.picture.top}`);
      await page.mouse.move(mid.x + 5000, mid.y + 5000, { steps: 6 });
      await page.mouse.up();
      const far = await state(page);
      assert(far.open && covers(far), `a far drag lost the picture: ${JSON.stringify(far.picture)} in ${JSON.stringify(far.stage)}`);
      await page.mouse.dblclick(mid.x, mid.y);
      await waitZoom(page, [0.99, 1.01], "a double click zooms back");
      return `wheel to ${s1.zoom}`;
    });

    await run("desktop: the arrow keys and buttons step through the thread, the answer's picture takes its size from a HEAD request", async () => {
      const heads = [];
      const listen = (request) => { if (request.method() === "HEAD") heads.push(request.url()); };
      page.on("request", listen);
      try {
        await page.keyboard.press("ArrowRight");
        await waitCount(page, "2 / 3");
        assert((await state(page)).name === fx.tall.name, "ArrowRight did not show the second picture");
        await page.click("[data-viewer-next]");
        await waitCount(page, "3 / 3");
        await waitFor(page, (sel) => document.querySelector(`${sel} [data-viewer-size]`).textContent !== "", VIEWER, "the size of the answer's picture");
        const s = await state(page);
        assert(s.name === fx.tall.name && s.size === formatSize(fx.tall.buffer.length), `the third reads ${s.name} ${s.size}`);
        assert(s.next.disabled && !s.prev.disabled, "the steps at the end are wrong");
        assert(heads.some((url) => url.endsWith(`/media/user-upload/${fx.tall.name}`)), `no HEAD request asked for the size: ${heads}`);
        await page.keyboard.press("ArrowRight");
        await waitCount(page, "3 / 3");
        await page.click("[data-viewer-prev]");
        await waitCount(page, "2 / 3");
        await page.keyboard.press("ArrowRight");
        await waitCount(page, "3 / 3");
        return heads.length + " HEAD";
      } finally {
        page.off("request", listen);
      }
    });

    await run("desktop: the download button saves the original file", async () => {
      const s = await state(page);
      assert(s.download.endsWith(`/media/user-upload/${fx.tall.name}?download=1`), `the download points at ${s.download}`);
      const [download] = await Promise.all([page.waitForEvent("download", { timeout: 10000 }), page.click("[data-viewer-download]")]);
      const path = await download.path();
      const bytes = fs.readFileSync(path);
      assert(download.suggestedFilename() === fx.tall.name, `the download is named ${download.suggestedFilename()}`);
      assert(bytes.equals(fx.tall.buffer), `the download holds ${bytes.length} bytes, want ${fx.tall.buffer.length}`);
      assert((await state(page)).open, "the download closed the viewer");
      return `${bytes.length} bytes`;
    });

    await run("desktop: Esc, the close button and a click beside the picture close it and give the focus back, Enter on a picture opens it, Ctrl plus click opens a tab", async () => {
      await page.keyboard.press("Escape");
      await waitClosed(page);
      assert(await page.evaluate(() => document.activeElement?.matches("a") && document.activeElement.querySelector("img.dc-assistant-media")), "Esc did not give the focus back to the picture's link");
      await page.keyboard.press("Enter");
      await waitCount(page, "1 / 3");
      await page.click("[data-viewer-close]");
      await waitClosed(page);
      await page.locator(THREAD).nth(1).click();
      await waitCount(page, "2 / 3");
      await settle();
      const s = await state(page);
      assert(s.picture.left - s.stage.left > 20, `the picture leaves no room beside it: ${JSON.stringify(s.picture)}`);
      await page.mouse.click(s.stage.left + 8, s.stage.top + 8);
      await waitClosed(page);
      const [tab] = await Promise.all([page.context().waitForEvent("page", { timeout: 10000 }), page.locator(THREAD).first().click({ modifiers: ["Control"] })]);
      await tab.close();
      assert(!(await page.evaluate((sel) => document.querySelector(sel).open, VIEWER)), "Ctrl plus click opened the viewer");
    });

    await run("desktop: the viewer follows the light and the dark theme", async () => {
      const backgrounds = {};
      for (const theme of ["light", "dark"]) {
        await page.evaluate((theme) => document.documentElement.setAttribute("data-bs-theme", theme), theme);
        await page.locator(THREAD).first().click();
        await waitCount(page, "1 / 3");
        backgrounds[theme] = (await state(page)).background;
        await page.keyboard.press("Escape");
        await waitClosed(page);
      }
      assert(luminance(backgrounds.light) > 0.8 && luminance(backgrounds.dark) < 0.25, `the backgrounds are ${JSON.stringify(backgrounds)}`);
      await page.evaluate(() => document.documentElement.removeAttribute("data-bs-theme"));
      return JSON.stringify(backgrounds);
    });

    await run("desktop: a thread of one picture shows no steps and no count", async () => {
      await openThread(page, fx.single);
      await page.locator(THREAD).first().click();
      await waitFor(page, (sel) => Number(document.querySelector(sel).dataset.zoom) > 0, VIEWER, "the single picture");
      const s = await state(page);
      assert(s.open && !s.prev.shown && !s.next.shown && !s.count, `one picture shows ${JSON.stringify([s.prev, s.next, s.count])}`);
      await page.keyboard.press("ArrowRight");
      await settle();
      assert((await state(page)).name === `single-${TAG}.png`, "an arrow left the only picture");
      await page.keyboard.press("Escape");
      await waitClosed(page);
    });

    await run("guest: a shared conversation opens its pictures in the viewer, sizes and downloads under the link", async () => {
      await openThread(page, fx.id);
      const made = await page.evaluate(async (fields) => {
        const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
        const res = await fetch("/settings/sharing/new", { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(fields) });
        return { ok: res.ok, status: res.status, text: await res.text() };
      }, [["amount", "1"], ["unit", "hours"], ["name", `viewer-${TAG}`], ["assistant", fx.id]]);
      const link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(made.ok && link, `making a link answered ${made.status}`);
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
      try {
        const gp = await ctx.newPage();
        L.wirePage(gp, bag);
        const pictures = "dc-share-chat [data-share-log] img.dc-assistant-media";
        await gp.goto(new URL(new URL(link).pathname, BASE).href, { waitUntil: "domcontentloaded" });
        await gp.waitForFunction((sel) => {
          const nodes = [...document.querySelectorAll(sel)];
          return nodes.length === 3 && nodes.every((n) => n.complete && n.naturalWidth > 0);
        }, pictures, { timeout: 20000 });
        await gp.locator(pictures).last().click();
        await waitCount(gp, "3 / 3");
        await waitFor(gp, (sel) => document.querySelector(`${sel} [data-viewer-size]`).textContent !== "", VIEWER, "the guest's size");
        const s = await state(gp);
        assert(s.name === fx.tall.name && s.size === formatSize(fx.tall.buffer.length), `the guest reads ${s.name} ${s.size}`);
        assert(s.download.startsWith("/share/") && s.download.endsWith("?download=1"), `the guest's download points at ${s.download}`);
        const [download] = await Promise.all([gp.waitForEvent("download", { timeout: 10000 }), gp.click("[data-viewer-download]")]);
        assert(fs.readFileSync(await download.path()).equals(fx.tall.buffer), "the guest's download is not the original");
        await gp.keyboard.press("ArrowLeft");
        await waitCount(gp, "2 / 3");
        await gp.keyboard.press("Escape");
        await waitClosed(gp);
        return `${s.name} ${s.size}`;
      } finally {
        await ctx.close();
      }
    });

    if (engine === "chromium") await run("phone: a tap opens, two fingers zoom, one finger pans clamped, a double tap fits, swipes step, a swipe down closes", async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
      try {
        const mp = await ctx.newPage();
        L.wirePage(mp, bag);
        await L.login(mp);
        const cdp = await ctx.newCDPSession(mp);
        const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], i) => ({ x, y, id: i + 1 })) });
        const gesture = async (paths) => {
          await touch("touchStart", paths.map((path) => path[0]));
          for (let i = 1; i < paths[0].length; i += 1) {
            await sleep(16);
            await touch("touchMove", paths.map((path) => path[i]));
          }
          await sleep(16);
          await touch("touchEnd", []);
          await sleep(50);
        };
        const line = ([x0, y0], [x1, y1], n = 10) => Array.from({ length: n + 1 }, (_, i) => [x0 + ((x1 - x0) * i) / n, y0 + ((y1 - y0) * i) / n]);
        await openThread(mp, fx.id);
        await mp.locator(THREAD).first().scrollIntoViewIfNeeded();
        await mp.locator(THREAD).first().tap();
        await waitCount(mp, "1 / 3");
        await settle();
        const s = await state(mp);
        assert(s.open && Math.round(s.box.width) === 390, `the viewer stands at ${JSON.stringify(s.box)}`);
        const c = { x: s.stage.left + s.stage.width / 2, y: s.stage.top + s.stage.height / 2 };
        await gesture([line([c.x - 30, c.y], [c.x - 130, c.y]), line([c.x + 30, c.y], [c.x + 130, c.y])]);
        await waitZoom(mp, [2, 1000], "a pinch zooms in");
        assert(await mp.evaluate(() => window.visualViewport.scale === 1), "the pinch zoomed the page");
        const zoomed = await state(mp);
        await gesture([line([c.x, c.y], [c.x - 50, c.y + 30])]);
        const panned = await state(mp);
        assert(Math.abs(panned.picture.left - zoomed.picture.left + 50) < 3, `a finger moved the zoomed picture by ${panned.picture.left - zoomed.picture.left}`);
        assert((await state(mp)).count === "1 / 3", "a pan while zoomed stepped to another picture");
        await gesture([line([c.x, c.y], [c.x + 3000, c.y + 3000], 20)]);
        const far = await state(mp);
        assert(far.open && covers(far) && far.count === "1 / 3", `a far pan lost the picture or stepped: ${JSON.stringify(far.picture)}`);
        await touch("touchStart", [[c.x, c.y]]);
        await touch("touchEnd", []);
        await sleep(80);
        await touch("touchStart", [[c.x, c.y]]);
        await touch("touchEnd", []);
        await waitZoom(mp, [0.99, 1.01], "a double tap fits");
        await gesture([line([c.x + 100, c.y], [c.x - 100, c.y])]);
        await waitCount(mp, "2 / 3");
        await gesture([line([c.x + 100, c.y], [c.x - 100, c.y])]);
        await waitCount(mp, "3 / 3");
        await gesture([line([c.x - 100, c.y], [c.x + 100, c.y])]);
        await waitCount(mp, "2 / 3");
        await gesture([line([c.x - 20, c.y], [c.x + 20, c.y])]);
        await settle();
        assert((await state(mp)).count === "2 / 3", "a short swipe stepped");
        await gesture([line([c.x, c.y - 100], [c.x, c.y + 120])]);
        await waitClosed(mp);
        return `pinch to ${zoomed.zoom}`;
      } finally {
        await ctx.close();
      }
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const id of [fx.id, fx.single]) if (id) await postJSON(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
  }
});
