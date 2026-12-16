const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: assistant-image-edit.js runs these on its
// assistant. The picture editor's other tools (`@dc/picture-marks`,
// `@dc/picture-crop`), chromium, touches through CDP. Pen, text, arrow,
// rectangle and crop are icons with names, the pick marked. An arrow runs
// from the drag's start to its end, shows while it is dragged, and its head
// grows with the size; a rectangle is an outline; a click and a drag beside
// the picture leave no shape. A click with the text tool
// sets a field with the focus where it went: the typed text wears the picked
// color and size, a pick changes it and leaves the focus in the field, the
// move button drags it, Ctrl+Z stays the field's own, the bin deletes it, and
// the check, a click beside it and Escape place it where the field showed it
// (the color's place in a screenshot before and after, within a pixel); an
// empty field moves to the next click; close asks while a written text is
// open, Save places it. The crop frame is drawn by a drag, pulled by an edge
// and a corner and moved from its inside, what it leaves out is dimmed,
// Escape takes it back, Apply cuts the picture to it and returns to the tool
// before; what was drawn before the crop stays at its place in the saved
// picture, which has the frame's size, and Save cuts to a frame still open.
// Undo and redo run through pen, arrow, rectangle, text and crop in order.
// Zoomed, every tool lands at its place in the picture's pixels. On a phone
// (390x844, touch, three device pixels a pixel) a finger draws an arrow and
// a rectangle and two fingers leave neither; a tap sets the text field, text
// typed without key events, the way an on-screen keyboard types, shows in it;
// under a played keyboard (the visual viewport made lower, then moved down,
// no real keyboard stands in headless Chromium) the dialog covers the visual
// viewport alone, the field and its buttons stand inside the stage, also
// with a second line and in a larger size, and the picture keeps its scale,
// and is back once the keyboard is gone; a pick by
// tap leaves the focus in the field; a finger drags the text by the move
// button and by the text itself, a tap on it keeps it; after a lift that
// never reaches the page, the way iOS drops one (the run swallows it on the
// window), the text still follows the next finger and its check places it,
// and a stroke whose lift never came is dropped while the next finger draws
// and a tool answers its tap; a finger pulls the
// crop frame's corner and Apply cuts; the tools, the text's buttons and Apply
// stand inside 390px and the safe areas in both themes.

const GRAY = [200, 200, 200];
const WHITE = [255, 255, 255];
const FIELD = "[data-image-text-field]";

const near = (px, rgb, tol) => px[3] === 255 && rgb.every((v, i) => Math.abs(px[i] - v) <= tol);

async function toolChecks({ engine, browser, page, run, bag, helpers: h }) {
  const tool = async (p, name, { tap = false } = {}) => {
    const label = `label[for="dc-image-tool-${name}"]`;
    await (tap ? p.tap(label) : p.click(label));
    await h.frames(p);
  };
  const picked = (p) => p.$eval('input[name="dc-image-tool"]:checked', (i) => i.value);
  const visible = (p, selector) => p.$eval(selector, (n) => {
    const box = n.getBoundingClientRect();
    return box.width > 0 && box.height > 0 && getComputedStyle(n).visibility === "visible";
  });
  // The text field as it stands: its box, what it holds and how it looks.
  const field = (p) => p.evaluate((selector) => {
    const node = document.querySelector(selector);
    const box = node.getBoundingClientRect();
    const style = getComputedStyle(node);
    const ctx = document.createElement("canvas").getContext("2d");
    ctx.fillStyle = style.color;
    ctx.fillRect(0, 0, 1, 1);
    const bar = document.querySelector("[data-image-text-bar]").getBoundingClientRect();
    return {
      shown: box.width > 0 && box.height > 0 && style.visibility === "visible",
      focus: document.activeElement === node,
      value: node.value,
      left: box.left, top: box.top, right: box.right, bottom: box.bottom,
      size: parseFloat(style.fontSize),
      color: [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3),
      bar: { left: bar.left, top: bar.top, right: bar.right, bottom: bar.bottom },
    };
  }, FIELD);
  const middle = (p, selector) => p.$eval(selector, (n) => {
    const box = n.getBoundingClientRect();
    return [box.left + box.width / 2, box.top + box.height / 2];
  });
  // Where a color stands in the editor's canvas, in pixels of the stage.
  const bounds = async (p, rgb) => (await h.frames(p), p.evaluate((rgb) => {
    const canvas = document.querySelector("[data-image-canvas]");
    const ratio = canvas.width / canvas.getBoundingClientRect().width;
    const data = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height).data;
    let left = Infinity, top = Infinity, right = -1, bottom = -1;
    for (let y = 0; y < canvas.height; y += 1) {
      for (let x = 0; x < canvas.width; x += 1) {
        const i = (y * canvas.width + x) * 4;
        if (data[i + 3] !== 255 || Math.abs(data[i] - rgb[0]) > 30 || Math.abs(data[i + 1] - rgb[1]) > 30 || Math.abs(data[i + 2] - rgb[2]) > 30) continue;
        left = Math.min(left, x); top = Math.min(top, y); right = Math.max(right, x); bottom = Math.max(bottom, y);
      }
    }
    return right < 0 ? null : { left: left / ratio, top: top / ratio, right: (right + 1) / ratio, bottom: (bottom + 1) / ratio };
  }, rgb));
  // Where a color stands in a screenshot of a part of the page, and in a
  // served picture, each in its own pixels.
  const inkOf = (p, source, rgb) => p.evaluate(async ({ source, rgb }) => {
    const blob = await (await fetch(source)).blob();
    const bitmap = await createImageBitmap(blob);
    const canvas = document.createElement("canvas");
    canvas.width = bitmap.width;
    canvas.height = bitmap.height;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    ctx.drawImage(bitmap, 0, 0);
    const data = ctx.getImageData(0, 0, canvas.width, canvas.height).data;
    let left = Infinity, top = Infinity, right = -1, bottom = -1;
    for (let y = 0; y < canvas.height; y += 1) {
      for (let x = 0; x < canvas.width; x += 1) {
        const i = (y * canvas.width + x) * 4;
        if (Math.abs(data[i] - rgb[0]) > 40 || Math.abs(data[i + 1] - rgb[1]) > 40 || Math.abs(data[i + 2] - rgb[2]) > 40) continue;
        left = Math.min(left, x); top = Math.min(top, y); right = Math.max(right, x); bottom = Math.max(bottom, y);
      }
    }
    return right < 0 ? null : { left, top, right: right + 1, bottom: bottom + 1, width: canvas.width, height: canvas.height };
  }, { source, rgb });
  const shotInk = async (p, clip, rgb) => {
    const png = (await p.screenshot({ clip })).toString("base64");
    const ink = await inkOf(p, `data:image/png;base64,${png}`, rgb);
    if (!ink) return null;
    const ratio = ink.width / clip.width;
    return { left: clip.x + ink.left / ratio, top: clip.y + ink.top / ratio, right: clip.x + ink.right / ratio, bottom: clip.y + ink.bottom / ratio };
  };
  // The typed text's place on the screen without its caret, which wears the
  // text's color.
  const typedInk = async (p, stage, rgb) => {
    await p.$eval(FIELD, (f) => { f.style.caretColor = "transparent"; });
    const ink = await shotInk(p, { x: stage.x, y: stage.y, width: stage.w, height: stage.h }, rgb);
    await p.$eval(FIELD, (f) => { f.style.caretColor = ""; });
    return ink;
  };
  const same = (a, b, tol) => a && b && ["left", "top", "right", "bottom"].every((side) => Math.abs(a[side] - b[side]) <= tol);
  const read = (box) => (box ? ["left", "top", "right", "bottom"].map((side) => Math.round(box[side] * 10) / 10).join(" ") : "nothing");

  await run("desktop: the tools are pen, text, arrow, rectangle and crop, icons with names and the pick marked; an arrow runs from the drag's start to its end and shows while dragged, its head grows with the size; a rectangle is an outline; a click and a drag beside the picture leave no shape", async () => {
    await h.clearTray(page);
    const stage = await h.edit(page, await h.attachOne(page, h.photo));
    const tools = await page.evaluate(() => [...document.querySelectorAll('input[name="dc-image-tool"]')].map((input) => {
      const label = input.nextElementSibling;
      const box = label.getBoundingClientRect();
      const glyph = getComputedStyle(label.querySelector("i.ti"), "::before").content;
      return { value: input.value, name: input.getAttribute("aria-label"), title: label.title, glyph: glyph !== "none" && glyph !== "normal", box: Math.round(Math.min(box.width, box.height)), checked: input.checked, ground: getComputedStyle(label).backgroundColor };
    }));
    assert(JSON.stringify(tools.map((t) => [t.value, t.name])) === JSON.stringify([["pen", "Pen"], ["text", "Text"], ["arrow", "Arrow"], ["rect", "Rectangle"], ["crop", "Crop"]]), `the tools are ${JSON.stringify(tools.map((t) => [t.value, t.name]))}`);
    assert(tools.every((t) => t.glyph && t.box >= 32 && t.title === t.name), `a tool has no icon, no room or no title: ${JSON.stringify(tools)}`);
    assert(tools[0].checked && tools.slice(1).every((t) => !t.checked && t.ground !== tools[0].ground), `the pen is not the marked pick: ${JSON.stringify(tools)}`);
    assert(await page.$eval("[data-image-tools]", (n) => n.getAttribute("role") === "radiogroup" && n.getAttribute("aria-label") === "Tool"), "the tools are no named group");

    const red = await h.pick(page, "red", "medium");
    await tool(page, "arrow");
    await sleep(400);
    const marked = await page.evaluate(() => [...document.querySelectorAll('input[name="dc-image-tool"]')].filter((i) => getComputedStyle(i.nextElementSibling).backgroundColor !== getComputedStyle(document.querySelector('input[name="dc-image-tool"]:not(:checked)').nextElementSibling).backgroundColor).map((i) => i.value));
    assert(JSON.stringify(marked) === JSON.stringify(["arrow"]), `the marked tool is ${marked}`);
    await page.mouse.move(stage.x + 450, stage.y + 300);
    await page.mouse.down();
    await page.mouse.move(stage.x + 650, stage.y + 300);
    await page.mouse.move(stage.x + 850, stage.y + 300);
    assert(near((await h.seen(page, [[650, 300]]))[0], red, 6), "the arrow does not show while it is dragged");
    await page.mouse.up();
    const [mid, up, down, above, below, headUp, headDown, shaft, past, behind] = await h.seen(page, [[650, 300], [650, 298], [650, 302], [650, 295], [650, 305], [830, 293], [830, 307], [815, 307], [853, 300], [443, 300]]);
    assert(near(mid, red, 6) && near(up, red, 6) && near(down, red, 6) && near(above, GRAY, 12) && near(below, GRAY, 12), `the arrow's line reads ${mid} ${up} ${down}, beside it ${above} ${below}`);
    assert(near(headUp, red, 6) && near(headDown, red, 6) && near(shaft, GRAY, 12), `the arrow has no head at its end: ${headUp} ${headDown}, before it ${shaft}`);
    assert(near(past, GRAY, 12) && near(behind, GRAY, 12), `the arrow runs past its ends: ${past} ${behind}`);

    const blue = await h.pick(page, "blue", "large");
    await h.drag(page, stage, h.line([450, 400], [850, 400]));
    const [wide, wideUp, wideOut, bigHead] = await h.seen(page, [[650, 400], [650, 395], [650, 408], [815, 413]]);
    assert(near(wide, blue, 6) && near(wideUp, blue, 6) && near(wideOut, GRAY, 12), `the large arrow's line reads ${wide} ${wideUp} ${wideOut}`);
    assert(near(bigHead, blue, 6), `the head did not grow with the size: ${bigHead} where the medium arrow is line alone`);

    const green = await h.pick(page, "green", "medium");
    await h.drag(page, stage, h.line([850, 500], [450, 500]));
    const [atEnd, atStart, pastEnd] = await h.seen(page, [[470, 507], [830, 507], [447, 500]]);
    assert(near(atEnd, green, 6) && near(atStart, GRAY, 12) && near(pastEnd, GRAY, 12), `the head is not where the drag ended: ${atEnd} ${atStart} ${pastEnd}`);

    await page.mouse.click(stage.x + 300, stage.y + 600);
    await tool(page, "rect");
    const yellow = await h.pick(page, "yellow", "medium");
    await h.drag(page, stage, h.line([500, 560], [800, 700]));
    const [top, bottom, left, right, inside, edgeIn, edgeOut] = await h.seen(page, [[650, 560], [650, 700], [500, 630], [800, 630], [650, 630], [650, 566], [650, 553]]);
    assert([top, bottom, left, right].every((px) => near(px, yellow, 6)), `the rectangle's sides read ${top} ${bottom} ${left} ${right}`);
    assert(near(inside, GRAY, 12) && near(edgeIn, GRAY, 12) && near(edgeOut, GRAY, 12), `the rectangle is filled or too wide: ${inside} ${edgeIn} ${edgeOut}`);
    await page.mouse.click(stage.x + 300, stage.y + 600);
    await h.drag(page, stage, h.line([40, 300], [120, 500]));
    for (let i = 0; i < 4; i += 1) await page.click("[data-image-undo]");
    assert(await h.disabled(page, "[data-image-undo]"), "a click without a drag or a drag beside the picture left a shape");
    await page.keyboard.press("Escape");
    await h.gone(page);
  });

  await run("desktop: a click with the text tool sets a field with the focus, the typed text wears the picked color and size, a pick changes it and leaves the focus, the move button drags it, Ctrl+Z stays the field's own, the check places the text where the field showed it, undo and redo take and bring it", async () => {
    await h.clearTray(page);
    const stage = await h.edit(page, await h.attachOne(page, h.photo));
    await tool(page, "text");
    const red = await h.pick(page, "red", "medium");
    assert(!(await visible(page, FIELD)), "a text field stands before a click");
    await page.mouse.click(stage.x + 500, stage.y + 300);
    let box = await field(page);
    assert(box.shown && box.focus && box.value === "", `the click set no empty focused field: ${JSON.stringify(box)}`);
    assert(Math.abs(box.left - (stage.x + 500)) <= 1 && Math.abs((box.top + box.bottom) / 2 - (stage.y + 300)) <= 2, `the field does not stand at the click: ${read(box)}`);
    assert(!(await h.disabled(page, "[data-image-undo]")), "an open text leaves undo off");
    const names = await page.evaluate(() => ["move", "delete", "done"].map((part) => {
      const button = document.querySelector(`[data-image-text-${part}]`);
      const glyph = getComputedStyle(button.querySelector("i.ti"), "::before").content;
      return `${button.getAttribute("aria-label")}${glyph !== "none" && glyph !== "normal" ? "" : " without icon"}`;
    }));
    assert(JSON.stringify(names) === JSON.stringify(["Move the text", "Delete the text", "Place the text"]), `the text's buttons are ${names}`);
    assert(await page.$eval(FIELD, (f) => f.getAttribute("aria-label")) === "Text on the picture", "the field has no name");

    await page.keyboard.type("Hello");
    box = await field(page);
    assert(box.value === "Hello" && Math.abs(box.size - 24) < 0.1 && JSON.stringify(box.color) === JSON.stringify(red), `the typed text reads ${JSON.stringify(box)}, red is ${red}`);
    const narrow = box.right - box.left;
    const blue = await h.pick(page, "blue", "large");
    box = await field(page);
    assert(Math.abs(box.size - 36) < 0.1 && JSON.stringify(box.color) === JSON.stringify(blue) && box.right - box.left > narrow, `the picks did not change the text: ${JSON.stringify(box)}`);
    assert(box.focus && box.value === "Hello", `a pick took the focus or the text: ${JSON.stringify(box)}`);
    await page.keyboard.press("Enter");
    await page.keyboard.type("two");
    box = await field(page);
    assert(box.value === "Hello\ntwo" && Math.abs(box.bottom - box.top - 2 * 36 * 1.2) <= 1, `a second line did not grow the field: ${JSON.stringify(box)}`);

    const grip = await middle(page, "[data-image-text-move]");
    await page.mouse.move(grip[0], grip[1]);
    await page.mouse.down();
    await page.mouse.move(grip[0] + 60, grip[1] + 30);
    await page.mouse.move(grip[0] + 120, grip[1] + 60);
    await page.mouse.up();
    const moved = await field(page);
    assert(Math.abs(moved.left - box.left - 120) <= 1 && Math.abs(moved.top - box.top - 60) <= 1 && moved.focus, `the move button moved the text from ${read(box)} to ${read(moved)}`);
    await page.mouse.click((moved.left + moved.right) / 2, moved.top + 20);
    const clicked = await field(page);
    assert(clicked.shown && clicked.focus && same(clicked, moved, 0.5), `a click into the text moved or closed it: ${read(clicked)}`);
    await page.keyboard.press("Control+z");
    const kept = await field(page);
    assert(kept.shown && kept.focus && same(kept, moved, 60) && Math.abs(kept.top - moved.top) <= 0.5, `Ctrl+Z in the field reached the editor: ${JSON.stringify(kept)}`);
    await page.fill(FIELD, "Hello\ntwo");
    await page.$eval(FIELD, (f) => f.dispatchEvent(new Event("input", { bubbles: true })));

    const typed = await typedInk(page, stage, blue);
    assert(await h.inked(page, blue) === 0, "the open text is painted already");
    await page.click("[data-image-text-done]");
    assert(!(await visible(page, FIELD)), "the check left the field standing");
    const placed = await shotInk(page, { x: stage.x, y: stage.y, width: stage.w, height: stage.h }, blue);
    assert(same(typed, placed, 1), `the placed text stands at ${read(placed)}, the typed one stood at ${read(typed)}`);
    const onCanvas = await bounds(page, blue);
    assert(onCanvas && onCanvas.bottom - onCanvas.top > 36 * 1.2, `the second line is not painted: ${read(onCanvas)}`);

    await page.keyboard.press("Control+z");
    assert(await h.inked(page, blue) === 0 && await h.disabled(page, "[data-image-undo]"), "undo left the text");
    await page.keyboard.press("Control+Shift+z");
    const back = await bounds(page, blue);
    assert(same(back, onCanvas, 0.5), `redo brought the text to ${read(back)}`);
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Escape");
    await h.gone(page);
    return `typed at ${read(typed)}, placed at ${read(placed)}`;
  });

  await run("desktop: a click beside a written text places it, an empty field moves to the next click, the bin deletes, Escape places and keeps the editor, undo takes an open text and redo brings it, close asks while a written text is open, Save places it and the picture carries it", async () => {
    await h.clearTray(page);
    const mine = await h.attachOne(page, h.photo);
    const posts = h.uploads(page);
    const stage = await h.edit(page, mine);
    const at = h.fitted(stage, 1600, 1200);
    await tool(page, "text");
    const blue = await h.pick(page, "blue", "medium");
    await page.mouse.click(stage.x + 400, stage.y + 200);
    const first = await field(page);
    await page.mouse.click(stage.x + 700, stage.y + 450);
    const second = await field(page);
    assert(second.shown && second.focus && second.value === "" && Math.abs(second.left - (stage.x + 700)) <= 1 && Math.abs(second.top - first.top - 250) <= 1, `the empty field did not move to the next click: ${read(first)} then ${read(second)}`);
    await page.keyboard.type("One");
    await page.mouse.click(stage.x + 400, stage.y + 200);
    assert(!(await visible(page, FIELD)), "a click beside a written text opened another field");
    const one = await bounds(page, blue);
    Object.assign(one || {}, one && { left: one.left + stage.x, right: one.right + stage.x, top: one.top + stage.y, bottom: one.bottom + stage.y });
    assert(one && one.left >= second.left - 1 && one.right <= second.right + 1 && one.top >= second.top && one.bottom <= second.bottom, `the click placed the text at ${read(one)}, the field stood at ${read(second)}`);

    await page.mouse.click(stage.x + 400, stage.y + 200);
    await page.keyboard.type("Gone");
    await page.click("[data-image-text-delete]");
    assert(!(await visible(page, FIELD)) && same(await bounds(page, blue), { left: one.left - stage.x, right: one.right - stage.x, top: one.top - stage.y, bottom: one.bottom - stage.y }, 0.5), "the bin left the field or painted its text");
    await page.keyboard.press("Control+z");
    assert(await h.inked(page, blue) === 0 && await h.disabled(page, "[data-image-undo]"), "the deleted text became an edit");

    await page.mouse.click(stage.x + 400, stage.y + 200);
    await page.keyboard.type("Kept");
    await page.keyboard.press("Escape");
    await sleep(300);
    assert(await h.shown(page) && !(await visible(page, FIELD)) && await h.inked(page, blue) > 0, "Escape did not place the text and keep the editor");
    await page.mouse.click(stage.x + 400, stage.y + 500);
    await page.keyboard.type("Open");
    const before = await h.inked(page, blue);
    await page.click("[data-image-undo]");
    assert(!(await visible(page, FIELD)) && await h.inked(page, blue) === before, "undo did not take the open text alone");
    await page.click("[data-image-redo]");
    assert(await h.inked(page, blue) > before, "redo did not bring the text undo took");
    await page.keyboard.press("Control+z");
    await page.keyboard.press("Control+z");
    assert(await h.disabled(page, "[data-image-undo]"), "the texts left more than two edits");

    await page.mouse.click(stage.x + 400, stage.y + 200);
    await page.keyboard.type("Saved");
    const open = await field(page);
    await page.click("[data-image-close]");
    const asked = await h.question(page);
    assert(asked.includes("Discard your edits?"), `the question reads ${asked}`);
    await page.click(".swal2-cancel");
    await h.answered(page);
    assert((await field(page)).value === "Saved", "Cancel lost the open text");
    const file = await h.save(page);
    posts.stop();
    assert(posts.count() === 1, `the save uploaded ${posts.count()} times`);
    const ink = await inkOf(page, file.url, blue);
    const want = { left: (open.left - stage.x - at.x) / at.scale, top: (open.top - stage.y - at.y) / at.scale, right: (open.right - stage.x - at.x) / at.scale, bottom: (open.bottom - stage.y - at.y) / at.scale };
    assert(ink && ink.width === 1600 && ink.height === 1200, `the saved picture is ${JSON.stringify(ink)}`);
    assert(ink.left >= want.left - 2 && ink.right <= want.right + 2 && ink.top >= want.top && ink.bottom <= want.bottom && ink.right - ink.left > (want.right - want.left) * 0.8, `the saved text stands at ${read(ink)}, the field at ${read(want)}`);
    assert(Math.abs(ink.bottom - ink.top - 24 / at.scale * 0.75) < 24 / at.scale * 0.25, `the saved text is not as high as the picked size in the picture's pixels: ${ink.bottom - ink.top}`);
    return `${file.name}, text at ${read(ink)}`;
  });

  await run("desktop: a drag draws the crop frame and dims what it leaves out, an edge and a corner pull it, its inside moves it, a click keeps it, Escape takes it back, Apply cuts and returns to the tool before, what was drawn before stays at its place, undo brings the crop back, the saved picture has the frame's size", async () => {
    await h.clearTray(page);
    const map = await h.paint("map.png", { width: 1200, height: 900, rects: [["#ffffff", 0, 0, 1200, 900], ["#ff0000", 100, 100, 100, 100], ["#00a000", 1000, 100, 100, 100], ["#0000ff", 100, 700, 100, 100], ["#000000", 550, 400, 100, 100]] });
    const stage = await h.edit(page, await h.attachOne(page, map));
    const at = h.fitted(stage, 1200, 900);
    const on = ([x, y]) => [at.x + x * at.scale, at.y + y * at.scale];
    const blue = await h.pick(page, "blue", "medium");
    await h.drag(page, stage, h.line(on([300, 300]), on([600, 300])));
    await tool(page, "rect");
    await h.drag(page, stage, h.line(on([700, 500]), on([850, 600])));

    await tool(page, "crop");
    assert(!(await visible(page, "[data-image-picks]")) && await visible(page, "[data-image-crop-apply]") && await h.disabled(page, "[data-image-crop-apply]"), "the crop tool does not swap the picks for an Apply that waits for a frame");
    // What the frame leaves out is dimmed, read at white places.
    const dimmed = async (points) => (await h.seen(page, points.map(on))).map((px) => (px[0] < 180 ? "out" : "in")).join(" ");
    const places = [[30, 450], [250, 60], [250, 450], [750, 450], [950, 450], [250, 800]];
    assert(await dimmed(places) === "in in in in in in", `a whole frame dims ${await dimmed(places)}`);
    await h.drag(page, stage, h.line(on([50, 100]), on([700, 600])));
    assert(await dimmed(places) === "out out in out out out" && !(await h.disabled(page, "[data-image-crop-apply]")), `the drawn frame reads ${await dimmed(places)}`);
    await h.drag(page, stage, h.line(on([700, 350]), on([800, 380])));
    assert(await dimmed(places) === "out out in in out out", `the pulled edge reads ${await dimmed(places)}`);
    await h.drag(page, stage, h.line(on([50, 100]), on([20, 40])));
    assert(await dimmed(places) === "in in in in out out", `the pulled corner reads ${await dimmed(places)}`);
    await h.drag(page, stage, h.line(on([400, 300]), on([600, 550])));
    assert(await dimmed(places) === "out out in in in in", `the moved frame reads ${await dimmed(places)}`);
    await page.mouse.click(stage.x + on([500, 500])[0], stage.y + on([500, 500])[1]);
    assert(await dimmed(places) === "out out in in in in", `a click changed the frame: ${await dimmed(places)}`);
    await page.keyboard.press("Escape");
    await sleep(300);
    assert(await h.shown(page) && await dimmed(places) === "in in in in in in" && await h.disabled(page, "[data-image-crop-apply]"), `Escape did not take the frame back: ${await dimmed(places)}`);

    await h.drag(page, stage, h.line(on([80, 90]), on([900, 650])));
    await page.click("[data-image-crop-apply]");
    await h.frames(page);
    assert(await picked(page) === "rect" && await visible(page, "[data-image-picks]") && !(await visible(page, "[data-image-crop-apply]")), `after Apply the tool is ${await picked(page)}`);
    const cut = h.fitted(stage, 820, 560);
    const inCut = ([x, y]) => [cut.x + (x - 80) * cut.scale, cut.y + (y - 90) * cut.scale];
    const [square, stroke, frame, center, outside] = await h.seen(page, [inCut([150, 150]), inCut([450, 300]), inCut([775, 500]), inCut([600, 450]), [cut.x - 8, stage.h / 2]]);
    assert(near(square, [255, 0, 0], 6) && near(stroke, blue, 6) && near(frame, blue, 6) && near(center, [0, 0, 0], 6), `the cut picture reads ${square} ${stroke} ${frame} ${center}`);
    assert(outside[3] === 0, `the cut picture is not fitted: ${outside}`);
    const green = await h.pick(page, "green", "medium");
    await tool(page, "pen");
    await h.drag(page, stage, h.line(inCut([300, 600]), inCut([600, 600])));

    await page.keyboard.press("Control+z");
    await page.keyboard.press("Control+z");
    const [whole, far] = await h.seen(page, [on([1050, 150]), on([150, 750])]);
    assert(near(whole, [0, 160, 0], 6) && near(far, [0, 0, 255], 6) && await h.inked(page, green) === 0, `undo did not bring the crop back: ${whole} ${far}`);
    await page.keyboard.press("Control+Shift+z");
    await page.keyboard.press("Control+Shift+z");
    assert(near((await h.seen(page, [inCut([450, 600])]))[0], green, 6), "redo did not cut again and bring the stroke drawn after");

    const file = await h.save(page);
    const picture = await h.served(page, file.url, [[70, 60], [370, 210], [695, 410], [520, 360], [370, 510], [400, 100], [10, 10]]);
    assert(picture.type === "image/png" && Math.abs(picture.width - 820) <= 2 && Math.abs(picture.height - 560) <= 2, `the saved picture is ${picture.type} ${picture.width}x${picture.height}`);
    assert(near(picture.at[0], [255, 0, 0], 3) && near(picture.at[1], blue, 3) && near(picture.at[2], blue, 3) && near(picture.at[3], [0, 0, 0], 3) && near(picture.at[4], green, 3), `the saved picture reads ${picture.at.slice(0, 5).join(" ")}`);
    assert(near(picture.at[5], WHITE, 3) && near(picture.at[6], WHITE, 3), `the saved picture holds ink beside the marks: ${picture.at.slice(5).join(" ")}`);
    return `${file.name}, ${picture.width}x${picture.height}`;
  });

  await run("desktop: undo and redo run through pen, arrow, rectangle, text and crop in order, by button and by key, Save cuts to a frame still open", async () => {
    await h.clearTray(page);
    const stage = await h.edit(page, await h.attachOne(page, h.photo));
    const at = h.fitted(stage, 1600, 1200);
    const on = ([x, y]) => [at.x + x * at.scale, at.y + y * at.scale];
    const colors = {};
    colors.red = await h.pick(page, "red", "medium");
    await h.drag(page, stage, h.line(on([300, 300]), on([900, 300])));
    await tool(page, "arrow");
    colors.blue = await h.pick(page, "blue", "medium");
    await h.drag(page, stage, h.line(on([300, 450]), on([900, 450])));
    await tool(page, "rect");
    colors.green = await h.pick(page, "green", "medium");
    await h.drag(page, stage, h.line(on([300, 550]), on([900, 700])));
    await tool(page, "text");
    colors.yellow = await h.pick(page, "yellow", "medium");
    await page.mouse.click(stage.x + on([300, 850])[0], stage.y + on([300, 850])[1]);
    await page.keyboard.type("Text");
    await page.click("[data-image-text-done]");
    await tool(page, "crop");
    await h.drag(page, stage, h.line(on([200, 100]), on([1000, 1100])));
    await page.click("[data-image-crop-apply]");
    await h.frames(page);
    await tool(page, "pen");
    colors.black = await h.pick(page, "black", "medium");
    const cut = h.fitted(stage, 800, 1000);
    await h.drag(page, stage, h.line([cut.x + 100, 700], [cut.x + 500, 700]));

    // The uncut picture is wider than the cut one: a place beside the cut
    // one tells them apart.
    const look = async () => {
      const marks = [];
      for (const name of ["red", "blue", "green", "yellow", "black"]) if (await h.inked(page, colors[name]) > 0) marks.push(name);
      const [beside] = await h.seen(page, [[at.x + 20, stage.h / 2]]);
      return `${marks.join(" ")}${beside[3] === 0 ? " cut" : ""}`;
    };
    const steps = [
      ["[data-image-undo]", "red blue green yellow cut"], ["Control+z", "red blue green yellow"], ["[data-image-undo]", "red blue green"],
      ["Control+z", "red blue"], ["Meta+z", "red"], ["[data-image-undo]", ""],
      ["[data-image-redo]", "red"], ["Control+Shift+z", "red blue"], ["Meta+Shift+z", "red blue green"],
      ["[data-image-redo]", "red blue green yellow"], ["Control+Shift+z", "red blue green yellow cut"], ["[data-image-redo]", "red blue green yellow black cut"],
    ];
    assert(await look() === "red blue green yellow black cut", `six edits read ${await look()}`);
    for (const [step, want] of steps) {
      if (step.startsWith("[")) await page.click(step);
      else await page.keyboard.press(step);
      await h.frames(page);
      assert(await look() === want, `after ${step} the picture reads "${await look()}", expected "${want}"`);
      if (want === "") assert(await h.disabled(page, "[data-image-undo]"), "undo stays on after the last edit went");
    }
    assert(await h.disabled(page, "[data-image-redo]"), "redo stays on after the last edit came back");

    await tool(page, "crop");
    await h.drag(page, stage, h.line([cut.x + 100 * cut.scale, cut.y + 100 * cut.scale], [cut.x + 700 * cut.scale, cut.y + 900 * cut.scale]));
    const file = await h.save(page);
    assert(Math.abs(file.width - 600) <= 2 && Math.abs(file.height - 800) <= 2, `Save with a frame still open made ${file.width}x${file.height}`);
    const picture = await h.served(page, file.url, [[300, 100], [300, 250]]);
    assert(picture.type === "image/jpeg" && near(picture.at[0], colors.red, 40) && near(picture.at[1], colors.blue, 40), `the saved picture reads ${picture.type} ${picture.at.join(" ")}`);
    return `${file.name}, ${file.width}x${file.height}`;
  });

  await run("desktop: zoomed, an arrow, a rectangle, a text and a crop land at their places in the picture's pixels", async () => {
    await h.clearTray(page);
    const stage = await h.edit(page, await h.attachOne(page, h.shot));
    const at = h.fitted(stage, 780, 1688);
    const pointer = [680, 400];
    await page.mouse.move(stage.x + pointer[0], stage.y + pointer[1]);
    await page.keyboard.down("Control");
    for (let i = 0; i < 3; i += 1) { await page.mouse.wheel(0, -100); await sleep(80); }
    await page.keyboard.up("Control");
    // The picture point under the pointer stays under it, three wheel steps
    // of half a power of e each.
    const scale = at.scale * Math.exp(1.5);
    const under = [(pointer[0] - at.x) / at.scale, (pointer[1] - at.y) / at.scale];
    const toPicture = ([x, y]) => [under[0] + (x - pointer[0]) / scale, under[1] + (y - pointer[1]) / scale];
    await tool(page, "arrow");
    const red = await h.pick(page, "red", "medium");
    await h.drag(page, stage, h.line([500, 300], [860, 300]));
    await tool(page, "rect");
    const blue = await h.pick(page, "blue", "medium");
    await h.drag(page, stage, h.line([500, 450], [860, 600]));
    await tool(page, "text");
    const green = await h.pick(page, "green", "large");
    await page.mouse.click(stage.x + 520, stage.y + 200);
    await page.keyboard.type("Zoom");
    const open = await field(page);
    assert(Math.abs(open.size - 36 * Math.exp(1.5)) < 0.5, `the zoomed text's size on the screen is ${open.size}`);
    const typed = await typedInk(page, stage, green);
    await page.click("[data-image-text-done]");
    const placed = await shotInk(page, { x: stage.x, y: stage.y, width: stage.w, height: stage.h }, green);
    assert(same(typed, placed, 1), `the zoomed text was placed at ${read(placed)}, typed at ${read(typed)}`);
    await tool(page, "crop");
    await h.drag(page, stage, h.line([440, 120], [920, 680]));
    await page.click("[data-image-crop-apply]");
    await h.frames(page);

    const file = await h.save(page);
    const corner = toPicture([440, 120]);
    const inCut = (point) => { const [x, y] = toPicture(point); return [x - corner[0], y - corner[1]]; };
    const size = [480 / scale, 560 / scale];
    assert(Math.abs(file.width - size[0]) <= 2 && Math.abs(file.height - size[1]) <= 2, `the cut picture is ${file.width}x${file.height}, the frame spans ${size.map(Math.round)}`);
    const picture = await h.served(page, file.url, [inCut([680, 300]), inCut([680, 450]), inCut([680, 600]), inCut([500, 525]), inCut([860, 525]), inCut([680, 525]), inCut([680, 380])]);
    assert(near(picture.at[0], red, 3), `the arrow is not at ${inCut([680, 300]).map(Math.round)} in the saved picture: ${picture.at[0]}`);
    assert(picture.at.slice(1, 5).every((px) => near(px, blue, 3)), `the rectangle's sides are not at their places: ${picture.at.slice(1, 5).join(" ")}`);
    assert(near(picture.at[5], WHITE, 3) && near(picture.at[6], WHITE, 3), `the saved picture holds ink beside the marks: ${picture.at.slice(5).join(" ")}`);
    const ink = await inkOf(page, file.url, green);
    const want = [inCut([open.left - stage.x, open.top - stage.y]), inCut([open.right - stage.x, open.bottom - stage.y])];
    assert(ink && ink.left >= want[0][0] - 2 && ink.top >= want[0][1] && ink.right <= want[1][0] + 2 && ink.bottom <= want[1][1] && ink.right - ink.left > (want[1][0] - want[0][0]) * 0.8, `the text stands at ${read(ink)} in the saved picture, the field stood at ${want.map((p) => p.map(Math.round))}`);
    await h.clearTray(page);
    return `${file.width}x${file.height}, scale ${scale.toFixed(3)}`;
  });

  await run("phone: a finger draws an arrow and a rectangle, two fingers leave neither; a tap sets the text field, text typed without key events shows in it, under a played keyboard the dialog covers the visual viewport alone with the field inside the stage and the picture's scale kept, a pick leaves the focus, a finger drags the text by the move button and by the text, a tap beside places it; after a lift that never arrives the text follows the next finger, its check places it, a finger draws and a tool answers; a finger pulls the crop frame, Apply cuts; the tools stand inside 390px and the safe areas in both themes", async () => {
    assert(engine === "chromium", "touches go through CDP, run with ENGINE=chromium");
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 }, deviceScaleFactor: 3 });
    const mp = await ctx.newPage();
    L.wirePage(mp, bag);
    const cdp = await ctx.newCDPSession(mp);
    const touch = (type, points, ids = points.map((_, i) => i + 1)) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], i) => ({ x, y, id: ids[i] })) });
    const finger = async (points) => {
      await touch("touchStart", [points[0]]);
      for (const point of points.slice(1)) { await sleep(16); await touch("touchMove", [point]); }
      await sleep(16);
      await touch("touchEnd", []);
      await h.frames(mp);
    };
    const tapAt = async ([x, y]) => {
      await touch("touchStart", [[x, y]]);
      await sleep(40);
      await touch("touchEnd", []);
      await h.frames(mp);
    };
    // A keyboard as the page sees one: the visual viewport gets lower and
    // may move down, the layout viewport stays.
    const keyboard = (height, offsetTop = 0) => mp.evaluate(({ height, offsetTop }) => {
      const viewport = window.visualViewport;
      if (height === null) {
        delete viewport.height;
        delete viewport.offsetTop;
      } else {
        Object.defineProperty(viewport, "height", { get: () => height, configurable: true });
        Object.defineProperty(viewport, "offsetTop", { get: () => offsetTop, configurable: true });
      }
      viewport.dispatchEvent(new Event("resize"));
      return new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
    }, { height, offsetTop });
    const rects = () => mp.evaluate(() => {
      const box = (selector) => { const b = document.querySelector(selector).getBoundingClientRect(); return { left: b.left, top: b.top, right: b.right, bottom: b.bottom }; };
      return { dialog: box(".dc-image-editor"), stage: box("[data-image-stage]"), foot: box("[data-image-foot]") };
    });
    try {
      await L.login(mp);
      await h.open(mp, h.id);
      const stage = await h.edit(mp, await h.attachOne(mp, h.photo), { tap: true });
      await sleep(800);
      const at = h.fitted(stage, 1600, 1200);
      const abs = ([x, y]) => [stage.x + x, stage.y + y];
      const top = at.y;

      await tool(mp, "arrow", { tap: true });
      const red = await h.pick(mp, "red", "medium", { tap: true });
      await finger(h.line(abs([60, top + 60]), abs([300, top + 60])));
      const [line, head, beside] = await h.seen(mp, [[180, top + 60], [280, top + 67], [180, top + 67]]);
      assert(near(line, red, 6) && near(head, red, 6) && near(beside, GRAY, 12), `the finger's arrow reads ${line} ${head} ${beside}`);
      await tool(mp, "rect", { tap: true });
      const blue = await h.pick(mp, "blue", "medium", { tap: true });
      await finger(h.line(abs([60, top + 110]), abs([300, top + 200])));
      const [side, inside] = await h.seen(mp, [[180, top + 110], [180, top + 155]]);
      assert(near(side, blue, 6) && near(inside, GRAY, 12), `the finger's rectangle reads ${side} ${inside}`);
      for (const name of ["arrow", "rect"]) {
        await tool(mp, name, { tap: true });
        const mid = [195, top + 240];
        await touch("touchStart", [abs([mid[0] - 30, mid[1]])]);
        await sleep(16);
        await touch("touchMove", [abs([mid[0] - 30, mid[1] + 12])]);
        await touch("touchStart", [abs([mid[0] - 30, mid[1] + 12]), abs([mid[0] + 30, mid[1]])]);
        for (let i = 1; i <= 6; i += 1) { await sleep(16); await touch("touchMove", [abs([mid[0] - 30 - 5 * i, mid[1] + 12]), abs([mid[0] + 30 + 5 * i, mid[1]])]); }
        for (let i = 1; i <= 6; i += 1) { await sleep(16); await touch("touchMove", [abs([mid[0] - 60 + 5 * i, mid[1] + 12]), abs([mid[0] + 60 - 5 * i, mid[1]])]); }
        await sleep(16);
        await touch("touchEnd", []);
        await h.frames(mp);
      }
      await mp.tap("[data-image-undo]");
      await mp.tap("[data-image-undo]");
      assert(await h.disabled(mp, "[data-image-undo]"), "two fingers left a shape");
      await mp.tap("[data-image-redo]");
      await mp.tap("[data-image-redo]");

      await tool(mp, "text", { tap: true });
      const green = await h.pick(mp, "green", "medium", { tap: true });
      const low = abs([120, top + 280]);
      await tapAt(low);
      let box = await field(mp);
      assert(box.shown && box.focus && Math.abs(box.left - low[0]) <= 1, `the tap set no focused field at the finger: ${JSON.stringify(box)}`);
      await cdp.send("Input.insertText", { text: "Typed" });
      await h.frames(mp);
      box = await field(mp);
      assert(box.value === "Typed" && Math.abs(box.size - 24) < 0.1 && JSON.stringify(box.color) === JSON.stringify(green), `the typed text reads ${JSON.stringify(box)}`);

      const rest = await rects();
      assert(rest.dialog.top === 0 && rest.dialog.bottom === 844, `the dialog stands at ${JSON.stringify(rest.dialog)} without a keyboard`);
      await keyboard(400);
      await sleep(200);
      let up = await rects();
      box = await field(mp);
      assert(up.dialog.top === 0 && up.dialog.bottom === 400 && up.foot.bottom <= 400 && up.stage.bottom < rest.stage.bottom, `the dialog does not end at the keyboard: ${JSON.stringify(up)}`);
      assert(box.top >= up.stage.top && box.bottom <= up.stage.bottom && box.bar.top >= up.stage.top && box.bar.bottom <= up.stage.bottom, `the field or its buttons stand outside the stage over the keyboard: ${read(box)}, buttons ${read(box.bar)}, stage ${read(up.stage)}`);
      assert(Math.abs(box.size - 24) < 0.1 && box.focus, `the keyboard changed the picture's scale or took the focus: ${JSON.stringify(box)}`);
      await cdp.send("Input.insertText", { text: " more\nand a line" });
      await h.frames(mp);
      box = await field(mp);
      assert(box.value === "Typed more\nand a line" && box.bottom <= up.stage.bottom && box.bar.top >= up.stage.top, `a second line left the stage over the keyboard: ${read(box)}, buttons ${read(box.bar)}, stage ${read(up.stage)}`);
      await keyboard(400, 150);
      await sleep(200);
      up = await rects();
      box = await field(mp);
      assert(up.dialog.top === 150 && up.dialog.bottom === 550 && box.top >= up.stage.top && box.bottom <= up.stage.bottom, `the dialog did not follow the moved viewport: ${JSON.stringify(up)}, field ${read(box)}`);
      const large = await h.pick(mp, "green", "large", { tap: true });
      box = await field(mp);
      assert(box.focus && Math.abs(box.size - 36) < 0.1 && JSON.stringify(box.color) === JSON.stringify(large), `a pick by tap took the focus or did not reach the text: ${JSON.stringify(box)}`);
      assert(box.bottom <= up.stage.bottom && box.bar.top >= up.stage.top, `the grown text left the stage over the keyboard: ${read(box)}, buttons ${read(box.bar)}, stage ${read(up.stage)}`);
      await keyboard(null);
      await sleep(200);
      const down = await rects();
      assert(JSON.stringify(down) === JSON.stringify(rest), `the dialog is not back after the keyboard: ${JSON.stringify(down)}`);
      box = await field(mp);
      assert(Math.abs(box.left - low[0]) <= 1 && Math.abs(box.size - 36) < 0.1, `the picture is not back after the keyboard: ${JSON.stringify(box)}`);

      const grip = await middle(mp, "[data-image-text-move]");
      await finger(h.line(grip, [grip[0] + 40, grip[1] - 60], 6));
      let moved = await field(mp);
      assert(Math.abs(moved.left - box.left - 40) <= 1 && Math.abs(moved.top - box.top + 60) <= 1, `the move button moved the text from ${read(box)} to ${read(moved)}`);
      box = moved;
      const onText = [(box.left + box.right) / 2, (box.top + box.bottom) / 2];
      await finger(h.line(onText, [onText[0] - 30, onText[1] + 50], 6));
      moved = await field(mp);
      assert(Math.abs(moved.left - box.left + 30) <= 1 && Math.abs(moved.top - box.top - 50) <= 1, `a finger on the text moved it from ${read(box)} to ${read(moved)}`);
      await tapAt([(moved.left + moved.right) / 2, (moved.top + moved.bottom) / 2]);
      box = await field(mp);
      assert(box.shown && box.focus && same(box, moved, 0.5), `a tap on the text moved or closed it: ${read(box)}`);
      const typed = await typedInk(mp, stage, large);
      await tapAt(abs([330, top + 20]));
      assert(!(await visible(mp, FIELD)), "a tap beside the written text left its field");
      const placed = await shotInk(mp, { x: stage.x, y: stage.y, width: stage.w, height: stage.h }, large);
      assert(same(typed, placed, 1), `the placed text stands at ${read(placed)}, the typed one stood at ${read(typed)}`);

      // A finger whose lift never reaches the page: the window swallows
      // what ends it, the browser itself has the finger up.
      const lost = async (points) => {
        await touch("touchStart", [points[0]]);
        for (const point of points.slice(1)) { await sleep(16); await touch("touchMove", [point]); }
        await mp.evaluate(() => {
          const types = ["pointerup", "pointercancel", "lostpointercapture", "touchend", "touchcancel"];
          const swallow = (event) => {
            event.stopImmediatePropagation();
            if (event.type.startsWith("touch")) types.forEach((type) => window.removeEventListener(type, swallow, true));
          };
          types.forEach((type) => window.addEventListener(type, swallow, true));
        });
        await touch("touchEnd", []);
        await h.frames(mp);
      };
      const center = (b) => [(b.left + b.right) / 2, (b.top + b.bottom) / 2];
      await tapAt(abs([20, top + 225]));
      await cdp.send("Input.insertText", { text: "Lost" });
      await h.frames(mp);
      box = await field(mp);
      await lost(h.line(center(box), [center(box)[0] + 30, center(box)[1] + 20], 6));
      moved = await field(mp);
      assert(Math.abs(moved.left - box.left - 30) <= 1 && Math.abs(moved.top - box.top - 20) <= 1, `a finger on the text moved it from ${read(box)} to ${read(moved)}`);
      box = moved;
      await finger(h.line(center(box), [center(box)[0] - 20, center(box)[1] + 20], 6));
      moved = await field(mp);
      assert(Math.abs(moved.left - box.left + 20) <= 1 && Math.abs(moved.top - box.top - 20) <= 1, `after a lift that never came the text does not follow a finger: ${read(box)} to ${read(moved)}`);
      const held = await middle(mp, "[data-image-text-move]");
      await lost(h.line(held, [held[0] + 10, held[1] - 10], 4));
      await mp.tap("[data-image-text-done]");
      assert(!(await visible(mp, FIELD)), "after a lift on the move button that never came the check places no text");
      await tool(mp, "pen", { tap: true });
      await lost(h.line(abs([320, top + 20]), abs([370, top + 20]), 4));
      await finger(h.line(abs([320, top + 40]), abs([380, top + 40]), 6));
      const [dropped, drawn] = await h.seen(mp, [[345, top + 20], [350, top + 40]]);
      assert(near(dropped, GRAY, 12) && near(drawn, large, 6), `after a stroke whose lift never came the picture reads ${dropped} where it ran and ${drawn} under the next finger`);
      await tool(mp, "text", { tap: true });
      assert(await picked(mp) === "text", `after a lift that never came the tool is ${await picked(mp)}`);

      await tool(mp, "crop", { tap: true });
      assert(!(await visible(mp, "[data-image-picks]")) && await h.disabled(mp, "[data-image-crop-apply]"), "the crop tool shows the picks or an Apply without a frame");
      await finger(h.line(abs([at.x + 3, top + 3]), abs([at.x + 40, top + 30]), 6));
      await finger(h.line(abs([387, top + 150]), abs([350, top + 160]), 6));
      assert(!(await h.disabled(mp, "[data-image-crop-apply]")), "the pulled frame leaves Apply off");
      await mp.tap("[data-image-crop-apply]");
      await h.frames(mp);
      assert(await picked(mp) === "text" && await visible(mp, "[data-image-picks]"), `after Apply the tool is ${await picked(mp)}`);
      const file = await h.save(mp, { tap: true });
      const size = [(350 - at.x - 40) / at.scale, (1200 * at.scale - 30) / at.scale];
      assert(Math.abs(file.width - size[0]) <= 3 && Math.abs(file.height - size[1]) <= 3, `the cut picture is ${file.width}x${file.height}, the frame spans ${size.map(Math.round)}`);
      const picture = await h.served(mp, file.url, [[(180 - 40) / at.scale, (60 - 30) / at.scale], [(180 - 40) / at.scale, (110 - 30) / at.scale]]);
      assert(near(picture.at[0], red, 40) && near(picture.at[1], blue, 40), `the marks drawn before the crop are not at their places: ${picture.at.join(" ")}`);

      await sleep(800);
      const themes = [];
      for (const theme of ["light", "dark"]) {
        await mp.evaluate((theme) => localStorage.setItem("dc-theme", theme), theme);
        await h.open(mp, h.id);
        await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: { top: 47, bottom: 34, left: 0, right: 0 } });
        const stand = await h.edit(mp, file.name, { tap: true });
        const boxes = (selector) => mp.$$eval(selector, (nodes) => nodes.filter((n) => n.getBoundingClientRect().width > 0).map((n) => { const b = n.getBoundingClientRect(); return { left: b.left, top: b.top, right: b.right, bottom: b.bottom }; }));
        const inFoot = (list) => list.every((b) => b.left >= 0 && b.right <= 390 && b.top >= 844 * 0.6 && b.bottom <= 844 - 34);
        const wide = () => mp.evaluate(() => Math.max(document.documentElement.scrollWidth, document.querySelector("[data-image-editor]").scrollWidth) - window.innerWidth);
        const foot = await boxes("[data-image-tools] label, [data-image-colors] label, [data-image-sizes] label, [data-image-undo], [data-image-redo], [data-image-save]");
        const rows = new Set(foot.map((b) => Math.round((b.top + b.bottom) / 2)));
        assert(foot.length === 17 && inFoot(foot) && rows.size === 2, `the ${theme} tools stand in ${rows.size} rows or leave the foot: ${JSON.stringify(foot)}`);
        assert(await wide() <= 0, `the ${theme} editor is ${await wide()}px too wide`);
        await tool(mp, "text", { tap: true });
        await tapAt([stand.x + 300, stand.y + stand.h / 2]);
        await cdp.send("Input.insertText", { text: "A text as wide as the picture" });
        await h.frames(mp);
        const text = await field(mp);
        const bar = await boxes("[data-image-text-bar] button");
        assert(text.left >= 0 && text.right <= 390 && bar.length === 3 && bar.every((b) => b.left >= 0 && b.right <= 390 && b.top >= stand.y && b.bottom <= stand.y + stand.h && b.right - b.left >= 36), `the ${theme} text or its buttons leave the screen: ${read(text)}, ${JSON.stringify(bar)}`);
        assert(await wide() <= 0, `the ${theme} editor with a text is ${await wide()}px too wide`);
        await mp.tap("[data-image-text-delete]");
        await tool(mp, "crop", { tap: true });
        const apply = await boxes("[data-image-crop-apply], [data-image-tools] label, [data-image-undo], [data-image-redo], [data-image-save]");
        assert(apply.length === 9 && inFoot(apply) && await wide() <= 0, `the ${theme} crop tools leave the foot: ${JSON.stringify(apply)}`);
        const ground = await mp.evaluate(() => {
          const ctx = document.createElement("canvas").getContext("2d");
          ctx.fillStyle = getComputedStyle(document.querySelector(".dc-image-editor")).backgroundColor;
          ctx.fillRect(0, 0, 1, 1);
          const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
          return (r + g + b) / 3;
        });
        assert(theme === "dark" ? ground < 80 : ground > 200, `the ${theme} editor's ground is ${ground}`);
        themes.push(`${theme} ${Math.round(ground)}`);
        await mp.tap("[data-image-close]");
        await h.gone(mp);
      }
      await mp.evaluate(() => localStorage.removeItem("dc-theme"));
      await h.clearTray(mp);
      await sleep(600);
      return `${file.name}, ${file.width}x${file.height}, ${themes.join(", ")}`;
    } finally {
      await ctx.close();
    }
  });
}

module.exports = { toolChecks };
