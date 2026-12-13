const L = require("./lib");
const { assert, BASE, sleep } = L;

// The picture editor of the composer's tray (`dc-image-editor`, `@dc/picture`,
// `watchTray` of `@dc/assistant-attach`), chromium: touches go through CDP.
// The run paints its own pictures in the page: a JPEG, a PNG and a 4032x3024
// JPEG whose Exif orientation 6 turns it upright. A finished picture's chip
// shows the picture small with a pencil on its corner, the badge whole inside
// the chip and the pencil's ink in the badge's middle, and names itself Edit,
// a text file's and an uploading picture's stay plain. The line of a chip's
// name holds the font's whole height and its box reaches past the name on
// both sides without moving it, so no glyph is cut at its foot or its side,
// and still ends a long name in an ellipsis. It opens the editor with the
// picture fitted, the plain ones do not, the cross only removes. The mouse draws in the picked
// color and size, a stroke through three far points is a curve. Undo and
// redo by button, Ctrl+Z, Shift+Ctrl+Z and the Cmd pair keep the order. Ctrl
// and the wheel zoom at the pointer and never the page, the wheel alone
// moves the picture. Save uploads the edit through `/user-upload`, the chip
// shows the name the server answered where the picture stood, the message
// carries it and not the original, through a reload too; a JPEG stays a
// JPEG, a PNG a PNG at its size. Save without an edit uploads nothing. Close
// and Escape discard and ask first once there is an edit. A refused save
// keeps the editor and the edit and says why. Every save is a new file
// (-edited, -edited-2), the original and the earlier save stay served. The large JPEG opens upright
// and saves under 8 megapixels. On a phone (390x844, touch, three device
// pixels a pixel) one finger draws, two fingers zoom and pan and leave no
// stroke, the stroke the first finger began is dropped, a stroke drawn
// zoomed lands where the pinch says in the saved picture, a tap right after
// a quick stroke reaches its tool, nothing behind moves, the chip shows its
// picture and pencil and the tools stand at the foot inside the safe areas
// in both themes.
// An editor tab's chip does the same in its own tray. The text, arrow,
// rectangle and crop tools are pinned by assistant-image-edit-tools.js, which
// runs in here. The run deletes its assistant and its project.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH for the fake
// claude, a scratch HOME).

const INPUT = "[data-assistant-input]";
const CHIPS = "[data-assistant-attachments] [data-assistant-attachment]";
const GRAY = [200, 200, 200];
const WHITE = [255, 255, 255];
const EDITED = (stem, ext) => new RegExp(`^${stem}(-\\d+)?-edited(-\\d+)?\\.${ext}$`);

const near = (px, rgb, tol) => px[3] === 255 && rgb.every((v, i) => Math.abs(px[i] - v) <= tol);

L.runFeature("ASSISTANT-IMAGE-EDIT", async ({ engine, browser, page, run, bag }) => {
  const made = [];
  let project = "";

  const postJSON = (p, path, body) => p.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    const text = await res.text();
    if (!res.ok) throw new Error(`${path} answered ${res.status}: ${text.slice(0, 160)}`);
    return JSON.parse(text || "{}");
  }, { path, body });

  const open = async (p, id) => {
    await p.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    await p.waitForSelector(`dc-assistant[assistant-id="${id}"] ${INPUT}`, { state: "visible", timeout: 15000 });
    await p.waitForFunction(() => customElements.get("dc-assistant") && customElements.get("dc-image-editor"), null, { timeout: 15000 });
    await sleep(300);
  };

  // A picture painted in the page: rects are [color, x, y, width, height].
  // With an orientation it carries an Exif segment that says how to turn it.
  const paint = async (name, { width, height, rects, orientation }) => {
    const type = name.endsWith(".png") ? "image/png" : "image/jpeg";
    const base64 = await page.evaluate(async ({ width, height, rects, orientation, type }) => {
      const canvas = document.createElement("canvas");
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext("2d");
      for (const [color, x, y, w, h] of rects) {
        ctx.fillStyle = color;
        ctx.fillRect(x, y, w, h);
      }
      const blob = await new Promise((done) => canvas.toBlob(done, type, 0.9));
      let bytes = new Uint8Array(await blob.arrayBuffer());
      if (orientation) {
        const exif = [0xff, 0xe1, 0x00, 0x22, 0x45, 0x78, 0x69, 0x66, 0x00, 0x00, 0x4d, 0x4d, 0x00, 0x2a, 0x00, 0x00, 0x00, 0x08,
          0x00, 0x01, 0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, orientation, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00];
        const turned = new Uint8Array(bytes.length + exif.length);
        turned.set(bytes.subarray(0, 2));
        turned.set(exif, 2);
        turned.set(bytes.subarray(2), 2 + exif.length);
        bytes = turned;
      }
      let text = "";
      for (let i = 0; i < bytes.length; i += 0x8000) text += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      return btoa(text);
    }, { width, height, rects, orientation, type });
    return { name, mimeType: type, buffer: Buffer.from(base64, "base64") };
  };

  const chips = (p, host = "") => p.$$eval(`${host} ${CHIPS}`, (nodes) => nodes.map((n) => ({
    name: n.getAttribute("data-assistant-attachment"),
    edit: !!n.querySelector("[data-assistant-attachment-edit]"),
    done: !!n.querySelector("[data-assistant-attachment-remove]"),
  })));
  const names = async (p, host = "") => (await chips(p, host)).map((c) => c.name);
  const waitChips = async (p, count, host = "") => {
    await p.waitForFunction(({ sel, count }) => {
      const nodes = [...document.querySelectorAll(sel)];
      return nodes.length === count && nodes.every((n) => n.querySelector("[data-assistant-attachment-remove]"));
    }, { sel: `${host} ${CHIPS}`, count }, { timeout: 30000 });
    return chips(p, host);
  };
  const attach = async (p, files, host = "") => {
    const before = (await chips(p, host)).length;
    await p.setInputFiles(`${host} input[data-assistant-file]`, files);
    return waitChips(p, before + files.length, host);
  };
  // The server names an upload, a second photo.jpg is not photo.jpg.
  const attachOne = async (p, file, host = "") => (await attach(p, [file], host)).at(-1).name;
  const clearTray = async (p) => {
    for (const chip of await chips(p)) await p.click(`[data-assistant-attachment-remove="${chip.name}"]`);
    await waitChips(p, 0);
  };

  // How the chips look: a picture's thumbnail (its box and its middle
  // pixel once loaded), its pencil and what a screen reader hears.
  const looks = async (p, host = "") => {
    await p.waitForFunction((sel) => [...document.querySelectorAll(`${sel} img`)].every((i) => i.complete && i.naturalWidth > 0), `${host} ${CHIPS}`, { timeout: 20000 });
    return p.$$eval(`${host} ${CHIPS}`, (nodes) => nodes.map((chip) => {
      const size = (n) => { const b = n.getBoundingClientRect(); const cs = getComputedStyle(n); return cs.visibility === "visible" && Number(cs.opacity) === 1 ? Math.round(Math.min(b.width, b.height)) : 0; };
      // Whole means nothing cuts the badge: the middle of each of its sides
      // still answers as the badge, and it lies over the picture's corner.
      const whole = (badge, picture) => {
        const b = badge.getBoundingClientRect();
        const p = picture.getBoundingClientRect();
        const sides = [[b.left + b.width / 2, b.top + 0.5], [b.right - 0.5, b.top + b.height / 2], [b.left + b.width / 2, b.bottom - 0.5], [b.left + 0.5, b.top + b.height / 2]];
        return sides.every(([x, y]) => badge.contains(document.elementFromPoint(x, y))) && b.left < p.right && b.right > p.right && b.top < p.bottom && b.bottom > p.bottom;
      };
      const image = chip.querySelector("img");
      const pencil = chip.querySelector(".dc-attachment-pencil svg");
      // The pencil's ink is the box of its paths, the stroke lies even
      // around it: how far its middle stands from the badge's.
      let off = null;
      if (pencil) {
        const badge = pencil.parentElement.getBoundingClientRect();
        const box = pencil.getBoundingClientRect();
        const ink = pencil.getBBox();
        const view = pencil.viewBox.baseVal;
        const scale = box.width / view.width;
        off = [box.left + (ink.x + ink.width / 2 - view.x) * scale - (badge.left + badge.width / 2), box.top + (ink.y + ink.height / 2 - view.y) * scale - (badge.top + badge.height / 2)];
      }
      const name = chip.querySelector(".text-truncate");
      const style = getComputedStyle(name);
      const pen = document.createElement("canvas").getContext("2d");
      pen.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
      const font = pen.measureText(name.textContent);
      let middle = null;
      if (image) {
        const canvas = document.createElement("canvas");
        canvas.width = image.naturalWidth;
        canvas.height = image.naturalHeight;
        const ctx = canvas.getContext("2d");
        ctx.drawImage(image, 0, 0);
        middle = [...ctx.getImageData(canvas.width >> 1, canvas.height >> 1, 1, 1).data];
      }
      return {
        name: chip.getAttribute("data-assistant-attachment"),
        thumb: image ? size(image) : 0,
        middle,
        pencil: pencil ? size(pencil.parentElement) : 0,
        centered: Boolean(off) && Math.abs(off[0]) <= 0.5 && Math.abs(off[1]) <= 0.5,
        off,
        whole: Boolean(pencil && image) && whole(pencil.parentElement, image),
        tall: name.getBoundingClientRect().height >= font.fontBoundingBoxAscent + font.fontBoundingBoxDescent,
        cuts: style.overflow === "hidden" && style.textOverflow === "ellipsis" && style.whiteSpace === "nowrap",
        room: ["Left", "Right"].every((side) => parseFloat(style[`padding${side}`]) >= 2 && parseFloat(style[`margin${side}`]) === -parseFloat(style[`padding${side}`])),
        label: chip.querySelector("[data-assistant-attachment-edit]")?.getAttribute("aria-label") || "",
        icons: [...chip.querySelectorAll("i")].map((i) => i.className.replace("ti ", "")).join(" "),
        height: Math.round(chip.getBoundingClientRect().height),
      };
    }));
  };

  const shown = (p) => p.evaluate(() => {
    const modal = document.querySelector("[data-image-editor]");
    const box = modal.getBoundingClientRect();
    return modal.classList.contains("show") && getComputedStyle(modal).display !== "none" && box.width > 0 && box.height > 0;
  });
  const frames = (p) => p.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
  const ready = async (p) => {
    await p.waitForFunction(() => {
      const modal = document.querySelector("[data-image-editor]");
      const save = document.querySelector("[data-image-save]");
      return modal.classList.contains("show") && getComputedStyle(modal).display !== "none" && !save.disabled;
    }, null, { timeout: 30000 });
    await frames(p);
  };
  const gone = async (p) => {
    await p.waitForFunction(() => getComputedStyle(document.querySelector("[data-image-editor]")).display === "none", null, { timeout: 30000 });
  };
  const edit = async (p, name, { tap = false, host = "" } = {}) => {
    const chip = `${host} [data-assistant-attachment-edit="${name}"]`;
    if (tap) await p.tap(chip);
    else await p.click(chip);
    await ready(p);
    return p.$eval("[data-image-stage]", (n) => {
      const box = n.getBoundingClientRect();
      return { x: box.left, y: box.top, w: box.width, h: box.height };
    });
  };
  // Where a picture stands in the stage when it is fitted.
  const fitted = (stage, width, height) => {
    const scale = Math.min(1, stage.w / width, stage.h / height);
    return { scale, x: (stage.w - width * scale) / 2, y: (stage.h - height * scale) / 2 };
  };
  // What the editor shows at points of its stage.
  const seen = async (p, points) => {
    await frames(p);
    return p.evaluate((points) => {
      const canvas = document.querySelector("[data-image-canvas]");
      const ratio = canvas.width / canvas.getBoundingClientRect().width;
      const ctx = canvas.getContext("2d");
      return points.map(([x, y]) => [...ctx.getImageData(Math.round(x * ratio), Math.round(y * ratio), 1, 1).data]);
    }, points);
  };
  const inked = async (p, rgb) => (await frames(p), p.evaluate((rgb) => {
    const canvas = document.querySelector("[data-image-canvas]");
    const data = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height).data;
    let count = 0;
    for (let i = 0; i < data.length; i += 4) {
      if (data[i + 3] === 255 && Math.abs(data[i] - rgb[0]) < 30 && Math.abs(data[i + 1] - rgb[1]) < 30 && Math.abs(data[i + 2] - rgb[2]) < 30) count += 1;
    }
    return count;
  }, rgb));
  // A served picture, decoded: its type, its size and its pixels at points.
  const served = (p, url, points) => p.evaluate(async ({ url, points }) => {
    const blob = await (await fetch(url)).blob();
    const bitmap = await createImageBitmap(blob);
    const canvas = document.createElement("canvas");
    canvas.width = bitmap.width;
    canvas.height = bitmap.height;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    ctx.drawImage(bitmap, 0, 0);
    return { type: blob.type, width: bitmap.width, height: bitmap.height, at: points.map(([x, y]) => [...ctx.getImageData(Math.round(x), Math.round(y), 1, 1).data]) };
  }, { url, points });
  const pick = async (p, color, size, { tap = false } = {}) => {
    const targets = [`input[name="dc-image-color"][value="${color}"] + span`, `label[for="dc-image-size-${size}"]`];
    for (const target of targets) await (tap ? p.tap(target) : p.click(target));
    await sleep(400);
    return p.evaluate((color) => {
      const swatch = document.querySelector(`input[name="dc-image-color"][value="${color}"] + span`);
      const ctx = document.createElement("canvas").getContext("2d");
      ctx.fillStyle = getComputedStyle(swatch).backgroundColor;
      ctx.fillRect(0, 0, 1, 1);
      return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3);
    }, color);
  };
  const drag = async (p, stage, points) => {
    await p.mouse.move(stage.x + points[0][0], stage.y + points[0][1]);
    await p.mouse.down();
    for (const [x, y] of points.slice(1)) await p.mouse.move(stage.x + x, stage.y + y);
    await p.mouse.up();
    await frames(p);
  };
  const line = (from, to, steps = 10) => Array.from({ length: steps + 1 }, (_, i) => [from[0] + ((to[0] - from[0]) * i) / steps, from[1] + ((to[1] - from[1]) * i) / steps]);
  const disabled = (p, sel) => p.$eval(sel, (b) => b.disabled);
  const uploads = (p) => {
    const seenPosts = [];
    const count = (r) => { if (r.method() === "POST" && new URL(r.url()).pathname.endsWith("/user-upload")) seenPosts.push(r.url()); };
    p.on("request", count);
    return { count: () => seenPosts.length, stop: () => p.off("request", count) };
  };
  // Save, and what the server answered for the upload.
  const save = async (p, { tap = false } = {}) => {
    const [answer] = await Promise.all([
      p.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname.endsWith("/user-upload"), { timeout: 30000 }),
      tap ? p.tap("[data-image-save]") : p.click("[data-image-save]"),
    ]);
    const file = (await answer.json()).files[0];
    await gone(p);
    return file;
  };
  const toast = (p, text) => p.waitForFunction((t) => [...document.querySelectorAll("[data-dc-toasts] .toast")].some((n) => {
    const r = n.getBoundingClientRect();
    return n.textContent.includes(t) && r.width > 0 && r.height > 0 && getComputedStyle(n).visibility !== "hidden";
  }), text, { timeout: 8000 });
  const question = async (p) => {
    await p.waitForSelector(".swal2-popup", { state: "visible", timeout: 8000 });
    await sleep(300);
    return (await p.textContent(".swal2-popup")).replace(/\s+/g, " ");
  };
  const answered = (p) => p.waitForSelector(".swal2-container", { state: "detached", timeout: 8000 });

  const photo = await paint("photo.jpg", { width: 1600, height: 1200, rects: [["rgb(200,200,200)", 0, 0, 1600, 1200]] });
  const shot = await paint("shot.png", { width: 780, height: 1688, rects: [["#ffffff", 0, 0, 780, 1688]] });
  const notes = { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("a note\n") };
  const id = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
  made.push(id);

  try {
    await open(page, id);

    await run("desktop: a finished picture's chip shows the picture with a pencil in its badge's middle and opens the editor with the picture fitted, a text file's and an uploading picture's stay plain and do not, no chip cuts its name's glyphs, the cross only removes", async () => {
      const plain = (await attach(page, [notes]))[0];
      const plainHeight = (await looks(page))[0].height;
      await page.click(`[data-assistant-attachment-remove="${plain.name}"]`);
      await waitChips(page, 0);
      const tray = await attach(page, [photo, shot, notes]);
      assert(JSON.stringify(tray.map((c) => [c.name, c.edit])) === JSON.stringify([["photo.jpg", true], ["shot.png", true], ["notes-2.txt", false]]), `the tray reads ${JSON.stringify(tray)}`);
      const [onPhoto, onShot, onNotes] = await looks(page);
      assert(onPhoto.thumb >= 24 && near(onPhoto.middle, GRAY, 12) && onShot.thumb >= 24 && near(onShot.middle, WHITE, 6), `the thumbnails read ${JSON.stringify([onPhoto, onShot])}`);
      assert(onPhoto.pencil >= 12 && onShot.pencil >= 12 && onPhoto.centered && onShot.centered, `the pencils read ${JSON.stringify([onPhoto, onShot])}`);
      assert([onPhoto, onShot, onNotes].every((chip) => chip.tall && chip.room && chip.cuts), `a name's line is lower than its font, has no room beside the name or lost its ellipsis: ${JSON.stringify([onPhoto, onShot, onNotes])}`);
      assert(onPhoto.whole && onShot.whole, `a pencil is cut or stands off the picture's corner: ${JSON.stringify([onPhoto, onShot])}`);
      assert(onPhoto.label === "Edit photo.jpg" && onShot.label === "Edit shot.png", `the chips name themselves ${onPhoto.label}, ${onShot.label}`);
      assert(!onNotes.thumb && !onNotes.pencil && !onNotes.label && onNotes.icons === "ti-paperclip" && onNotes.height === plainHeight, `the text file's chip changed: ${JSON.stringify(onNotes)}, alone it is ${plainHeight}px high`);
      await page.click('[data-assistant-attachment="notes-2.txt"] .text-truncate');
      await sleep(400);
      assert(!(await shown(page)), "a text file opened the editor");

      let release;
      const held = new Promise((done) => { release = done; });
      await page.route("**/user-upload", async (route) => { await held; await route.continue(); });
      await page.setInputFiles("input[data-assistant-file]", [{ ...photo, name: "slow.jpg" }]);
      await page.waitForSelector('[data-assistant-attachment="slow.jpg"]', { state: "visible", timeout: 10000 });
      const slow = (await chips(page)).find((c) => c.name === "slow.jpg");
      assert(!slow.edit && !slow.done, `the uploading chip reads ${JSON.stringify(slow)}`);
      const onSlow = (await looks(page)).find((c) => c.name === "slow.jpg");
      assert(!onSlow.thumb && !onSlow.pencil && !onSlow.label && onSlow.icons === "ti-photo", `the uploading chip looks like ${JSON.stringify(onSlow)}`);
      await page.click('[data-assistant-attachment="slow.jpg"]');
      await sleep(400);
      assert(!(await shown(page)), "an uploading picture opened the editor");
      release();
      await waitChips(page, 4);
      await page.unroute("**/user-upload");
      await page.click('[data-assistant-attachment-remove="slow.jpg"]');
      await waitChips(page, 3);
      assert(!(await shown(page)), "the cross opened the editor");

      const stage = await edit(page, "photo.jpg");
      const at = fitted(stage, 1600, 1200);
      const right = at.x + 1600 * at.scale;
      const bottom = at.y + 1200 * at.scale;
      const [inTopLeft, inBottomRight, outLeft, outRight] = await seen(page, [[at.x + 4, at.y + 4], [right - 4, bottom - 4], [at.x - 6, stage.h / 2], [right + 6, stage.h / 2]]);
      assert(near(inTopLeft, GRAY, 6) && near(inBottomRight, GRAY, 6), `the picture does not fill its fitted box: ${inTopLeft} ${inBottomRight}`);
      assert(outLeft[3] === 0 && outRight[3] === 0, `the picture stands outside its fitted box: ${outLeft} ${outRight}`);
      const full = await page.evaluate(() => {
        const box = document.querySelector(".dc-image-editor").getBoundingClientRect();
        return box.left === 0 && box.top === 0 && box.width === window.innerWidth && box.height === window.innerHeight;
      });
      assert(full, "the editor does not fill the screen");
      await page.keyboard.press("Escape");
      await gone(page);
      return `fitted at ${at.scale.toFixed(3)} in a ${stage.w}x${stage.h} stage`;
    });

    await run("desktop: the mouse draws in the picked color and size, six colors and three sizes with the pick marked, a stroke through three far points is a curve", async () => {
      await clearTray(page);
      const stage = await edit(page, await attachOne(page, photo));
      const counts = await page.evaluate(() => ({
        colors: document.querySelectorAll('input[name="dc-image-color"]').length,
        sizes: document.querySelectorAll('input[name="dc-image-size"]').length,
      }));
      assert(counts.colors >= 6 && counts.sizes >= 3, `the picks are ${JSON.stringify(counts)}`);
      const marks = () => page.evaluate(() => ({
        color: [...document.querySelectorAll('input[name="dc-image-color"]')].filter((i) => getComputedStyle(i.nextElementSibling, "::before").opacity === "1").map((i) => i.value),
        size: [...document.querySelectorAll('input[name="dc-image-size"]')].filter((i) => getComputedStyle(i.nextElementSibling).backgroundColor !== getComputedStyle(document.querySelector('input[name="dc-image-size"]:not(:checked)').nextElementSibling).backgroundColor).map((i) => i.id),
      }));

      const cases = [["red", "medium", 1, 4, 250], ["blue", "large", 3, 10, 320], ["green", "small", 0, 4, 390]];
      for (const [color, size, inside, outside, y] of cases) {
        const rgb = await pick(page, color, size);
        const mark = await marks();
        assert(JSON.stringify(mark) === JSON.stringify({ color: [color], size: [`dc-image-size-${size}`] }), `the pick ${color} ${size} is marked as ${JSON.stringify(mark)}`);
        await drag(page, stage, line([450, y], [850, y]));
        const [mid, up, down, above, below] = await seen(page, [[650, y], [650, y - inside - 1], [650, y + inside], [650, y - outside - 1], [650, y + outside]]);
        assert(near(mid, rgb, 6) && near(up, rgb, 6) && near(down, rgb, 6), `the ${color} ${size} stroke reads ${mid} ${up} ${down}, the pick is ${rgb}`);
        assert(near(above, GRAY, 12) && near(below, GRAY, 12), `the ${color} ${size} stroke is too wide: ${above} ${below}`);
      }

      const yellow = await pick(page, "yellow", "small");
      await drag(page, stage, [[450, 560], [600, 460], [750, 560]]);
      const [corner, bend] = await seen(page, [[600, 460], [581, 497]]);
      assert(near(corner, GRAY, 6), `the stroke runs through its middle point like a polyline: ${corner}`);
      assert(near(bend, yellow, 60), `the stroke does not bend past its middle point: ${bend}`);
      for (let i = 0; i < 4; i += 1) await page.click("[data-image-undo]");
      await page.keyboard.press("Escape");
      await gone(page);
    });

    await run("desktop: undo and redo by button, by Ctrl+Z and Shift+Ctrl+Z and by the Cmd pair, in order, a new stroke ends redo", async () => {
      await clearTray(page);
      const stage = await edit(page, await attachOne(page, photo));
      assert(await disabled(page, "[data-image-undo]") && await disabled(page, "[data-image-redo]"), "a fresh picture offers undo or redo");
      const red = await pick(page, "red", "medium");
      await drag(page, stage, line([450, 300], [850, 300]));
      const blue = await pick(page, "blue", "medium");
      await drag(page, stage, line([650, 200], [650, 400]));
      const look = async () => {
        const [onRed, onBlue, cross] = await seen(page, [[500, 300], [650, 220], [650, 300]]);
        return `${near(onRed, red, 6) ? "red" : "-"} ${near(onBlue, blue, 6) ? "blue" : "-"} ${near(cross, blue, 6) ? "blue" : near(cross, red, 6) ? "red" : "-"}`;
      };
      assert(await look() === "red blue blue", `two strokes read ${await look()}`);
      assert(!(await disabled(page, "[data-image-undo]")) && await disabled(page, "[data-image-redo]"), "the buttons do not follow two strokes");

      const steps = [
        ["[data-image-undo]", "red - red"], ["[data-image-redo]", "red blue blue"],
        ["Control+z", "red - red"], ["Control+z", "- - -"], ["Control+Shift+z", "red - red"], ["Control+Shift+z", "red blue blue"],
        ["Meta+z", "red - red"], ["Meta+Shift+z", "red blue blue"],
      ];
      for (const [step, want] of steps) {
        if (step.startsWith("[")) await page.click(step);
        else await page.keyboard.press(step);
        assert(await look() === want, `after ${step} the picture reads ${await look()}, expected ${want}`);
      }
      await page.keyboard.press("Control+z");
      await page.keyboard.press("Control+z");
      assert(await disabled(page, "[data-image-undo]") && !(await disabled(page, "[data-image-redo]")), "the buttons do not follow two undos");
      await drag(page, stage, line([450, 450], [850, 450]));
      assert(await disabled(page, "[data-image-redo]"), "a new stroke left redo standing");
      await page.keyboard.press("Control+Shift+z");
      assert(await look() === "- - -", `redo after a new stroke brought back ${await look()}`);
      await page.keyboard.press("Control+z");
      await page.keyboard.press("Escape");
      await gone(page);
    });

    await run("desktop: Ctrl and the wheel zoom at the pointer and never the page, the wheel alone moves the picture, a save puts the edit where the picture stood and the message carries it alone", async () => {
      await clearTray(page);
      const [mine, note] = (await attach(page, [photo, notes])).map((c) => c.name);
      const posts = uploads(page);
      const stage = await edit(page, mine);
      const at = fitted(stage, 1600, 1200);
      const toPicture = ([x, y]) => [(x - at.x) / at.scale, (y - at.y) / at.scale];
      const red = await pick(page, "red", "medium");
      await drag(page, stage, line([450, 250], [850, 250]));

      const before = await page.evaluate(() => ({ ratio: window.devicePixelRatio, scale: window.visualViewport.scale, width: window.innerWidth }));
      const pointer = [600, 400];
      await page.mouse.move(stage.x + pointer[0], stage.y + pointer[1]);
      await page.keyboard.down("Control");
      for (let i = 0; i < 3; i += 1) { await page.mouse.wheel(0, -100); await sleep(80); }
      await page.keyboard.up("Control");
      const after = await page.evaluate(() => ({ ratio: window.devicePixelRatio, scale: window.visualViewport.scale, width: window.innerWidth }));
      assert(JSON.stringify(before) === JSON.stringify(after), `the page zoomed: ${JSON.stringify(after)}`);
      const blue = await pick(page, "blue", "medium");
      await drag(page, stage, line([pointer[0] - 30, pointer[1]], [pointer[0] + 30, pointer[1]]));
      const [under] = await seen(page, [pointer]);
      assert(near(under, blue, 6), `the zoomed stroke does not show under the pointer: ${under}`);
      await page.mouse.wheel(40, 30);
      await sleep(150);
      const [moved, left] = await seen(page, [[pointer[0] - 40, pointer[1] - 30], [pointer[0] + 20, pointer[1] + 30]]);
      assert(near(moved, blue, 6) && !near(left, blue, 6), `the wheel did not move the picture: ${moved} ${left}`);

      const file = await save(page);
      posts.stop();
      assert(posts.count() === 1, `the save uploaded ${posts.count()} times`);
      assert(EDITED("photo", "jpg").test(file.name) && file.media === "image", `the server answered ${JSON.stringify(file)}`);
      assert(JSON.stringify(await names(page)) === JSON.stringify([file.name, note]), `the tray reads ${await names(page)}`);
      const freed = await page.$eval("[data-image-canvas]", (c) => c.width === 0 && c.height === 0);
      assert(freed, "the editor kept its canvas after it closed");

      const fixed = toPicture(pointer);
      const stroke = toPicture([650, 250]);
      const picture = await served(page, file.url, [stroke, fixed, [fixed[0] + 20 / at.scale, fixed[1]], [fixed[0], fixed[1] + 60]]);
      assert(picture.type === "image/jpeg" && picture.width === 1600 && picture.height === 1200, `the saved picture is ${picture.type} ${picture.width}x${picture.height}`);
      assert(near(picture.at[0], red, 40), `the stroke is not in the saved picture at ${stroke.map(Math.round)}: ${picture.at[0]}`);
      assert(near(picture.at[1], blue, 40), `the zoomed stroke is not where the pointer stood, at ${fixed.map(Math.round)}: ${picture.at[1]}`);
      assert(near(picture.at[2], GRAY, 40) && near(picture.at[3], GRAY, 40), `the zoomed stroke is as long as an unzoomed one: ${picture.at[2]} ${picture.at[3]}`);

      await page.fill(INPUT, "MAGIC edited");
      await page.click("[data-assistant-send]");
      const carried = () => page.$$eval('[data-assistant-message][data-role="user"] [data-assistant-file]', (nodes) => nodes.map((n) => n.getAttribute("data-assistant-file")));
      await page.waitForFunction(() => document.querySelectorAll('[data-assistant-message][data-role="assistant"] [data-assistant-text]').length > 0, null, { timeout: 30000 });
      assert(JSON.stringify(await carried()) === JSON.stringify([file.name, note]), `the message carries ${await carried()}`);
      assert((await names(page)).length === 0, "the tray kept the sent files");
      await open(page, id);
      assert(JSON.stringify(await carried()) === JSON.stringify([file.name, note]), `after a reload the message carries ${await carried()}`);
      return `${file.name}, ${file.size} bytes`;
    });

    await run("desktop: save without an edit uploads nothing and leaves the chip", async () => {
      await clearTray(page);
      const [chip] = await attach(page, [photo]);
      const posts = uploads(page);
      await edit(page, chip.name);
      await page.click("[data-image-save]");
      await gone(page);
      await sleep(400);
      posts.stop();
      assert(posts.count() === 0, `a save without an edit uploaded ${posts.count()} times`);
      assert(JSON.stringify(await names(page)) === JSON.stringify([chip.name]), `the tray reads ${await names(page)}`);
    });

    await run("desktop: close and Escape discard, with an edit they ask first, Cancel and Escape keep it, Discard leaves the chip as it was", async () => {
      await clearTray(page);
      const [chip] = await attach(page, [photo]);
      const posts = uploads(page);
      let stage = await edit(page, chip.name);
      await page.click("[data-image-close]");
      await gone(page);
      stage = await edit(page, chip.name);
      const red = await pick(page, "red", "medium");
      await drag(page, stage, line([450, 300], [850, 300]));
      await page.click("[data-image-close]");
      const asked = await question(page);
      assert(asked.includes("Discard your edits?"), `the question reads ${asked}`);
      await page.click(".swal2-cancel");
      await answered(page);
      assert(await shown(page) && near((await seen(page, [[650, 300]]))[0], red, 6), "Cancel did not keep the editor with its stroke");
      await page.keyboard.press("Escape");
      await question(page);
      await page.keyboard.press("Escape");
      await answered(page);
      assert(await shown(page) && near((await seen(page, [[650, 300]]))[0], red, 6), "Escape in the question did not keep the editor with its stroke");
      await page.keyboard.press("Escape");
      await question(page);
      await page.click(".swal2-confirm");
      await gone(page);
      posts.stop();
      assert(posts.count() === 0 && JSON.stringify(await names(page)) === JSON.stringify([chip.name]), `discarding changed the tray: ${await names(page)}, ${posts.count()} uploads`);
      await edit(page, chip.name);
      assert(near((await seen(page, [[650, 300]]))[0], GRAY, 6) && await disabled(page, "[data-image-undo]"), "the discarded stroke came back");
      await page.keyboard.press("Escape");
      await gone(page);
    });

    await run("desktop: a refused save keeps the editor with the edit and says why, the chip stays, the next save goes through", async () => {
      await clearTray(page);
      const [chip] = await attach(page, [photo]);
      const stage = await edit(page, chip.name);
      const red = await pick(page, "red", "medium");
      await drag(page, stage, line([450, 300], [850, 300]));
      await page.route("**/user-upload", (route) => route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "The disk is full." }) }));
      await page.click("[data-image-save]");
      await toast(page, "The picture was not saved. The disk is full.");
      await page.unroute("**/user-upload");
      assert(await shown(page), "the editor closed on a refused save");
      assert(near((await seen(page, [[650, 300]]))[0], red, 6) && !(await disabled(page, "[data-image-undo]")), "the edit is gone after a refused save");
      assert(!(await disabled(page, "[data-image-save]")) && !(await page.$eval("[data-image-save]", (b) => b.classList.contains("btn-loading"))), "Save stays busy after a refused save");
      assert(JSON.stringify(await names(page)) === JSON.stringify([chip.name]), `the tray reads ${await names(page)}`);
      const file = await save(page);
      assert(JSON.stringify(await names(page)) === JSON.stringify([file.name]), `after the second save the tray reads ${await names(page)}`);

      const again = await edit(page, file.name);
      await drag(page, again, line([450, 400], [850, 400]));
      const next = await save(page);
      assert(next.name === file.name.replace("-edited.", "-edited-2."), `the save of ${file.name} is named ${next.name}`);
      assert(JSON.stringify(await names(page)) === JSON.stringify([next.name]), `after the save of a save the tray reads ${await names(page)}`);
      const kept = await page.evaluate(async (urls) => Promise.all(urls.map(async (url) => (await fetch(url)).status)), [chip.name, file.name].map((name) => next.url.replace(next.name, name)));
      assert(kept.every((status) => status === 200), `the original and the first save answer ${kept}`);
      return `${chip.name}, ${file.name}, ${next.name}`;
    });

    await run("desktop: a 4032x3024 JPEG with Exif orientation 6 opens upright and fitted and saves as a JPEG under 8 megapixels", async () => {
      await clearTray(page);
      const big = await paint("big.jpg", { width: 4032, height: 3024, orientation: 6, rects: [["rgb(200,200,200)", 0, 0, 4032, 3024], ["rgb(0,80,255)", 0, 0, 500, 3024], ["rgb(255,220,0)", 0, 2524, 500, 500]] });
      const stage = await edit(page, await attachOne(page, big));
      const at = fitted(stage, 3024, 4032);
      const width = 3024 * at.scale;
      const [corner, band, body, outside] = await seen(page, [[at.x + width * 0.05, at.y + 12], [at.x + width * 0.6, at.y + 12], [at.x + width * 0.5, stage.h * 0.6], [at.x - 8, stage.h * 0.5]]);
      assert(near(corner, [255, 220, 0], 40) && near(band, [0, 80, 255], 40) && near(body, GRAY, 20), `the picture is not upright: ${corner} ${band} ${body}`);
      assert(outside[3] === 0, `the picture is not fitted as a portrait: ${outside}`);
      await pick(page, "red", "medium");
      await drag(page, stage, line([at.x + width * 0.3, 400], [at.x + width * 0.7, 400]));
      const file = await save(page);
      const pixels = file.width * file.height;
      assert(EDITED("big", "jpg").test(file.name), `the server answered ${file.name}`);
      assert(pixels <= 8000000 && pixels > 7000000 && Math.abs(file.width / file.height - 0.75) < 0.002, `the saved picture is ${file.width}x${file.height}`);
      const picture = await served(page, file.url, [[file.width * 0.05, file.height * 0.05], [file.width * 0.6, file.height * 0.05], [file.width * 0.5, file.height * 0.8]]);
      assert(picture.type === "image/jpeg" && picture.width === file.width && picture.height === file.height, `the saved picture is ${picture.type} ${picture.width}x${picture.height}`);
      assert(near(picture.at[0], [255, 220, 0], 40) && near(picture.at[1], [0, 80, 255], 40) && near(picture.at[2], GRAY, 20), `the saved picture is not upright: ${picture.at.join(" ")}`);
      return `${file.width}x${file.height}, ${file.size} bytes`;
    });

    await run("desktop: a PNG saves as a PNG at its own size with the stroke at its place", async () => {
      await clearTray(page);
      const stage = await edit(page, await attachOne(page, shot));
      const at = fitted(stage, 780, 1688);
      const green = await pick(page, "green", "large");
      const y = 300;
      await drag(page, stage, line([at.x + 60, y], [at.x + 300, y]));
      const file = await save(page);
      assert(EDITED("shot", "png").test(file.name), `the server answered ${file.name}`);
      const on = [(180) / at.scale, (y - at.y) / at.scale];
      const picture = await served(page, file.url, [on, [on[0], on[1] + 60], [10, 10]]);
      assert(picture.type === "image/png" && picture.width === 780 && picture.height === 1688, `the saved picture is ${picture.type} ${picture.width}x${picture.height}`);
      assert(near(picture.at[0], green, 3) && near(picture.at[1], WHITE, 0) && near(picture.at[2], WHITE, 0), `the saved picture reads ${picture.at.join(" ")}`);
      await clearTray(page);
      return file.name;
    });

    await run("phone: one finger draws, a tap right after a stroke reaches its tool, two fingers zoom and pan and leave no stroke, a stroke drawn zoomed lands where the pinch says, nothing behind moves, the chip and the tools stand right in both themes inside the safe areas", async () => {
      assert(engine === "chromium", "touches go through CDP, run with ENGINE=chromium");
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 }, deviceScaleFactor: 3 });
      const mp = await ctx.newPage();
      L.wirePage(mp, bag);
      const cdp = await ctx.newCDPSession(mp);
      // A start or a move names every finger down, an end the fingers that
      // lift, none for all of them.
      const touch = (type, points, ids = points.map((_, i) => i + 1)) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], i) => ({ x, y, id: ids[i] })) });
      const finger = async (points) => {
        await touch("touchStart", [points[0]]);
        for (const point of points.slice(1)) { await sleep(16); await touch("touchMove", [point]); }
        await sleep(16);
        await touch("touchEnd", []);
        await frames(mp);
      };
      const behind = () => mp.evaluate(() => ({
        window: window.scrollY,
        thread: document.querySelector("[data-assistant-scroll]").scrollTop,
        zoom: window.visualViewport.scale,
        wide: document.documentElement.scrollWidth - window.innerWidth,
      }));
      try {
        await L.login(mp);
        await open(mp, id);
        const stage = await edit(mp, await attachOne(mp, photo), { tap: true });
        await sleep(800);
        const rest = await behind();
        const at = fitted(stage, 1600, 1200);
        const abs = ([x, y]) => [stage.x + x, stage.y + y];
        const red = await pick(mp, "red", "medium", { tap: true });

        await finger(line(abs([80, 300]), abs([310, 300])));
        assert(near((await seen(mp, [[195, 300]]))[0], red, 6) && !(await disabled(mp, "[data-image-undo]")), "one finger drew no stroke");
        await mp.tap("[data-image-undo]");
        assert(await inked(mp, red) === 0 && await disabled(mp, "[data-image-undo]"), "a tap on undo right after a quick stroke did not undo it");

        // Finger one begins a stroke, finger two lands: they spread to three
        // times their distance around the middle of the stage, move on
        // together, and the last finger keeps moving alone before it lifts.
        const mid = [195, stage.h / 2];
        const lead = line(abs([mid[0] - 30, mid[1] - 60]), abs([mid[0] - 30, mid[1]]), 5);
        await touch("touchStart", [lead[0]]);
        for (const point of lead.slice(1)) { await sleep(16); await touch("touchMove", [point]); }
        await frames(mp);
        assert(await inked(mp, red) > 0, "the first finger's stroke does not show while it draws");
        await touch("touchStart", [abs([mid[0] - 30, mid[1]]), abs([mid[0] + 30, mid[1]])]);
        for (let i = 1; i <= 10; i += 1) { await sleep(16); await touch("touchMove", [abs([mid[0] - 30 - 6 * i, mid[1]]), abs([mid[0] + 30 + 6 * i, mid[1]])]); }
        for (let i = 1; i <= 8; i += 1) { await sleep(16); await touch("touchMove", [abs([mid[0] - 90 + (30 * i) / 8, mid[1] + (40 * i) / 8]), abs([mid[0] + 90 + (30 * i) / 8, mid[1] + (40 * i) / 8])]); }
        await sleep(16);
        await touch("touchEnd", [abs([mid[0] + 120, mid[1] + 40])], [2]);
        for (let i = 1; i <= 4; i += 1) { await sleep(16); await touch("touchMove", [abs([mid[0] - 60 - 10 * i, mid[1] + 40])]); }
        await sleep(16);
        await touch("touchEnd", []);
        await frames(mp);
        assert(await inked(mp, red) === 0 && await disabled(mp, "[data-image-undo]"), "two fingers left a stroke");

        // The pinch as arithmetic: the picture point under the middle stays
        // under it at three times the scale, then moves with the fingers.
        const scale = at.scale * 3;
        const under = [(mid[0] - at.x) / at.scale, (mid[1] - at.y) / at.scale];
        const view = { x: mid[0] - under[0] * scale + 30, y: mid[1] - under[1] * scale + 40 };
        const toPicture = ([x, y]) => [(x - view.x) / scale, (y - view.y) / scale];
        const where = [195, stage.h / 2 + 100];
        await finger(line(abs([where[0] - 60, where[1]]), abs([where[0] + 60, where[1]])));
        assert(near((await seen(mp, [where]))[0], red, 6), "the zoomed stroke does not show under the finger");

        await finger(line([195, 30], [195, 300]));
        await finger(line([195, 800], [195, 500]));
        await mp.tap("[data-image-undo]");
        assert(await disabled(mp, "[data-image-undo]"), "a finger that landed beside the picture's stage drew a stroke");
        await mp.tap("[data-image-redo]");
        const moved = await behind();
        assert(JSON.stringify(moved) === JSON.stringify(rest) && moved.zoom === 1 && moved.wide <= 0, `something behind the editor moved: ${JSON.stringify(moved)}, before ${JSON.stringify(rest)}`);

        const file = await save(mp, { tap: true });
        const on = toPicture(where);
        const unzoomed = [(where[0] - at.x) / at.scale, (where[1] - at.y) / at.scale];
        const picture = await served(mp, file.url, [on, toPicture([where[0] - 50, where[1]]), toPicture([where[0] + 50, where[1]]), [on[0], on[1] - 40], toPicture([where[0] + 80, where[1]]), unzoomed, under]);
        assert(near(picture.at[0], red, 40) && near(picture.at[1], red, 40) && near(picture.at[2], red, 40), `the zoomed stroke is not at ${on.map(Math.round)} in the saved picture: ${picture.at.slice(0, 3).join(" ")}`);
        assert(picture.at.slice(3).every((px) => near(px, GRAY, 40)), `the saved picture holds ink beside the stroke: ${picture.at.slice(3).join(" ")}`);
        assert(JSON.stringify(await names(mp)) === JSON.stringify([file.name]), `the tray reads ${await names(mp)}`);

        // The draft takes the saved file after its pause, a reload before
        // that would bring the original back.
        await sleep(800);
        const themes = [];
        for (const theme of ["light", "dark"]) {
          await mp.evaluate((theme) => localStorage.setItem("dc-theme", theme), theme);
          await open(mp, id);
          await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { top: 47, bottom: 34, left: 0, right: 0 } });
          const [chip] = await looks(mp);
          assert(chip.thumb >= 24 && near(chip.middle, GRAY, 40) && chip.pencil >= 12 && chip.whole && chip.centered && chip.tall && chip.room && chip.cuts && chip.label === `Edit ${file.name}`, `the ${theme} chip looks like ${JSON.stringify(chip)}`);
          await edit(mp, file.name, { tap: true });
          const look = await mp.evaluate(() => {
            const box = (n) => { const b = n.getBoundingClientRect(); return { left: b.left, top: b.top, right: b.right, bottom: b.bottom }; };
            const content = document.querySelector(".dc-image-editor");
            const ctx = document.createElement("canvas").getContext("2d");
            ctx.fillStyle = getComputedStyle(content).backgroundColor;
            ctx.fillRect(0, 0, 1, 1);
            const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
            const tools = [...content.querySelectorAll("[data-image-tools] label, [data-image-colors] label, [data-image-sizes] label, [data-image-undo], [data-image-redo], [data-image-save]")].map(box);
            return {
              light: (r + g + b) / 3,
              head: [box(content.querySelector(".modal-header")), box(content.querySelector("[data-image-close]"))],
              tools,
              wide: Math.max(document.documentElement.scrollWidth, document.querySelector("[data-image-editor]").scrollWidth) - window.innerWidth,
              marked: getComputedStyle(document.querySelector('input[name="dc-image-color"]:checked').nextElementSibling, "::before").opacity,
            };
          });
          assert(theme === "dark" ? look.light < 80 : look.light > 200, `the ${theme} editor's ground is ${look.light}`);
          assert(look.wide <= 0, `the ${theme} editor is ${look.wide}px too wide`);
          assert(look.head.every((b) => b.top >= 47 && b.left >= 0 && b.right <= 390), `the ${theme} head stands under the top inset: ${JSON.stringify(look.head)}`);
          assert(look.tools.length >= 17 && look.tools.every((b) => b.left >= 0 && b.right <= 390 && b.top >= 844 * 0.6 && b.bottom <= 844 - 34), `the ${theme} tools leave the foot of the screen: ${JSON.stringify(look.tools)}`);
          assert(look.marked === "1", `the ${theme} pick is not marked`);
          themes.push(`${theme} ${Math.round(look.light)}`);
          await mp.tap("[data-image-close]");
          await gone(mp);
        }
        await mp.evaluate(() => localStorage.removeItem("dc-theme"));
        await clearTray(mp);
        await sleep(600);
        return `${file.name}, stroke at ${on.map(Math.round)}, ${themes.join(", ")}`;
      } finally {
        await ctx.close();
      }
    });

    await require("./assistant-image-edit-tools").toolChecks({ engine, browser, page, run, bag, helpers: { id, photo, shot, open, paint, attachOne, clearTray, shown, frames, gone, edit, fitted, seen, inked, served, pick, drag, line, disabled, uploads, save, question, answered } });

    await run("editor: an assistant tab's picture chip opens the editor, the save lands in the tab's own tray under the name the server answered", async () => {
      project = `zzimg-${engine}-${Date.now().toString(36)}`;
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/editor", { timeout: 10000 }).catch(() => null);
      await page.keyboard.press("Control+i");
      await read;
      await page.waitForSelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      const host = `.editor-assistant-box dc-assistant[tab][assistant-id="${id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      for (const name of await names(page, host)) await page.click(`${host} [data-assistant-attachment-remove="${name}"]`);
      const [mine, note] = (await attach(page, [shot, notes], host)).map((c) => c.name);
      const [onMine, onNote] = await looks(page, host);
      assert(onMine.centered && [onMine, onNote].every((chip) => chip.tall && chip.room && chip.cuts), `the tab's chips look like ${JSON.stringify([onMine, onNote])}`);
      const stage = await edit(page, mine, { host });
      const at = fitted(stage, 780, 1688);
      const red = await pick(page, "red", "medium");
      await drag(page, stage, line([at.x + 60, 300], [at.x + 300, 300]));
      await page.keyboard.press("Control+z");
      assert(await disabled(page, "[data-image-undo]"), "Ctrl+Z did not reach the editor over the editor page");
      await page.keyboard.press("Control+Shift+z");
      const file = await save(page);
      assert(EDITED("shot", "png").test(file.name), `the server answered ${file.name}`);
      assert(JSON.stringify(await names(page, host)) === JSON.stringify([file.name, note]), `the tab's tray reads ${await names(page, host)}`);
      const picture = await served(page, file.url, [[180 / at.scale, (300 - at.y) / at.scale]]);
      assert(near(picture.at[0], red, 3), `the tab's saved picture reads ${picture.at[0]}`);
      for (const name of await names(page, host)) await page.click(`${host} [data-assistant-attachment-remove="${name}"]`);
      await waitChips(page, 0, host);
      await sleep(500);
      return file.name;
    });
  } finally {
    for (const one of made) await postJSON(page, `/assistants/${one}`, { form: "delete" }).catch(() => {});
    if (project) await L.deleteProject(page, project).catch(() => {});
  }
});
