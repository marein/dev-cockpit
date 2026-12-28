const L = require("./lib");
const { assert, BASE, sleep } = L;

// Code and preview side by side in the editor (@dc/editor-preview over
// @dc/editor-divider, @dc/editor-scroll for the code's place), chromium: where the
// code ends, the handle between the two, a group too narrow for both, and what
// comes back after a change of tabs, a reload and leaving the editor.
//
// Runs on any throwaway instance. The runner makes and deletes its project.
//
// Gotchas: the page of an HTML file sets window.born once per run, the same value
// means that it was not loaded again. Places in the code and in Markdown are compared
// by the row or the block at the top edge, never by scrollTop: the height of lines not
// drawn is an estimate. Until its pictures and diagrams stand, a Markdown preview goes
// back to its stored place and stores no other, a wheel ends that.

const TAG = Math.random().toString(36).slice(2, 7);
const PROJECT = `previewsplit${TAG}`;
const EDITOR = `/projects/${PROJECT}/editor`;
const HANDLE = "[data-editor-preview-handle]";
const LONG = "This line is long enough to wrap in every width the code can have beside its preview, and it says nothing else. ".repeat(3);
const lines = (tag) => Array.from({ length: 80 }, (_, i) => (tag ? `<p>row ${i} ${LONG}</p>` : `Row ${i} ${LONG}\n`)).join("\n");
// One long line of mixed words, its rows break at other words in every width.
const WORDS = "a of to in it is report measure library window reader handle preview column margin folder branch commit paper signal gutter layout screen number editor source little bright narrow change harbour kitchen lantern".split(" ");
let dice = 7;
const roll = () => { dice = (dice * 48271) % 2147483647; return dice; };
const paragraph = (i) => {
  let text = `Paragraph ${i}`;
  while (text.length < 1800) text += ` ${WORDS[roll() % WORDS.length]}`;
  return text;
};
const DIAGRAM = "```mermaid\ngraph TD\n  A --> B\n  B --> C\n```";
const FILES = {
  "page.html": `<!doctype html><script>window.born = Math.random()</script><h1>Page</h1>\n${lines(true)}`,
  "note.md": `# Note\n\n![one](pic.png?1)\n\n${DIAGRAM}\n\n![two](pic.png?2)\n\n${lines(false)}`,
  "other.md": `# Other\n\n${lines(false)}`,
  "pic.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 4000">\n<!-- ${LONG} -->\n<rect width="400" height="4000" fill="teal"/></svg>`,
  "para.md": Array.from({ length: 60 }, (_, i) => paragraph(i)).join("\n\n"),
  "code.go": Array.from({ length: 600 }, (_, i) => `// line ${i}`).join("\n"),
  "plain.txt": "plain\n",
};

const until = async (what, test, ms = 10000) => {
  const end = Date.now() + ms;
  for (;;) {
    const got = await test();
    if (got) return got;
    if (Date.now() > end) throw new Error(`waited in vain for ${what}`);
    await sleep(100);
  }
};

async function act(page, url, fields) {
  const status = await page.evaluate(async ([target, values]) => {
    const headers = { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" };
    return (await fetch(target, { method: "POST", headers, body: new URLSearchParams(values) })).status;
  }, [url, fields]);
  assert(status === 200, `${url} answered ${status}`);
}

// The boxes in the group whose active tab is file, in pixels of the window.
const group = (page, file) => page.evaluate((name) => {
  const el = [...document.querySelectorAll(".editor-group")].find((g) => g.querySelector(".editor-tab.active")?.dataset.path === name);
  const surface = el.querySelector("[data-editor-surface]");
  const box = (node) => {
    const r = node.getBoundingClientRect();
    return r.width ? { left: r.left, right: r.right, width: r.width } : null;
  };
  const scroller = surface.querySelector(":scope > .cm-editor .cm-scroller");
  return {
    surface: box(surface),
    code: box(surface.querySelector(":scope > .cm-editor")),
    text: box(scroller.querySelector(".cm-content")),
    over: scroller.scrollWidth - scroller.clientWidth,
    handle: box(surface.querySelector("[data-editor-preview-handle]")),
    pane: box(surface.querySelector("[data-editor-preview-pane]")),
  };
}, file);
const shareOf = (g) => (g.handle.left - g.surface.left) / (g.surface.width - 1);

function sideBySide(g, what) {
  assert(g.handle && g.pane, `${what}: no handle or no preview: ${JSON.stringify(g)}`);
  assert(Math.abs(g.code.right - g.handle.left) <= 1 && Math.abs(g.handle.right - g.pane.left) <= 1 && Math.abs(g.pane.right - g.surface.right) <= 1, `${what}: the sides do not meet at the handle: ${JSON.stringify(g)}`);
  assert(g.text.right <= g.code.right + 0.5 && g.over <= 0, `${what}: the code runs under the preview: ${JSON.stringify(g)}`);
}
function covers(g, what) {
  assert(!g.handle && g.pane && Math.abs(g.pane.width - g.surface.width) <= 1, `${what}: the preview does not cover its group alone: ${JSON.stringify(g)}`);
}

// The first visible line of the code: its text and its distance from the top edge.
const codeRow = (page, file) => page.evaluate((name) => {
  const el = [...document.querySelectorAll(".editor-group")].find((g) => g.querySelector(".editor-tab.active")?.dataset.path === name);
  const top = el.querySelector(".cm-scroller").getBoundingClientRect().top;
  const line = [...el.querySelectorAll(".cm-line")].find((l) => l.getBoundingClientRect().bottom > top + 1);
  return { text: line.textContent.slice(0, 12), at: Math.round(line.getBoundingClientRect().top - top) };
}, file);
// topChar is the first character of the top row, offsetOf its distance from the top
// edge now.
const topChar = (page) => page.evaluate(() => {
  const scroller = document.querySelector(".cm-scroller");
  const { top } = scroller.getBoundingClientRect();
  const spot = document.caretPositionFromPoint(scroller.querySelector(".cm-content").getBoundingClientRect().left + 7, top + 3);
  const line = (spot.offsetNode.closest ? spot.offsetNode : spot.offsetNode.parentElement).closest(".cm-line");
  const before = document.createRange();
  before.setStart(line, 0);
  before.setEnd(spot.offsetNode, spot.offset);
  return { text: line.textContent, column: before.toString().length };
});
const offsetOf = (page, { text, column }) => page.evaluate(([want, at]) => {
  const scroller = document.querySelector(".cm-scroller");
  const { top } = scroller.getBoundingClientRect();
  const line = [...scroller.querySelectorAll(".cm-line")].find((l) => l.textContent === want);
  if (!line) return null;
  const walk = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
  let left = at;
  for (let node = walk.nextNode(); node; node = walk.nextNode()) {
    if (left < node.length) {
      const one = document.createRange();
      one.setStart(node, left);
      one.setEnd(node, left + 1);
      return one.getBoundingClientRect().top - top;
    }
    left -= node.length;
  }
  return line.getBoundingClientRect().top - top;
}, [text, column]);
async function mark(page) {
  const char = await topChar(page);
  return { ...char, offset: await offsetOf(page, char) };
}
const isBack = async (page, was) => {
  const offset = await offsetOf(page, was);
  return offset !== null && Math.abs(offset - was.offset) <= 1.5;
};
const block = (page) => page.evaluate(() => {
  const pane = document.querySelector("[data-editor-preview-pane]");
  const top = pane.getBoundingClientRect().top;
  const node = [...pane.children].find((n) => n.getBoundingClientRect().bottom > top + 1);
  return node && { text: node.textContent.trim().slice(0, 12), at: Math.round(node.getBoundingClientRect().top - top) };
});
const same = (a, b) => !!a && !!b && a.text === b.text && Math.abs(a.at - b.at) <= 2;
const stands = (what, read, want) => until(`${what} at ${JSON.stringify(want)}`, async () => same(await read(), want))
  .catch(async (e) => { throw new Error(`${e.message}, it stands at ${JSON.stringify(await read())}`); });

const frames = (page) => page.frames().filter((f) => f.url().includes("/html-preview/"));
const born = (page) => until("the page to run", async () => {
  const all = frames(page);
  return all.length === 1 && await all[0].evaluate(() => document.readyState === "complete" && document.querySelectorAll("p").length === 80 && window.born).catch(() => 0);
});
const pageTop = (page) => frames(page)[0].evaluate(() => Math.round(scrollY));

async function toMiddle(page, file, side) {
  const g = await group(page, file);
  const box = side === "code" ? g.code : g.pane;
  await page.mouse.move(box.left + box.width / 2, 450);
}
async function wheel(page, file, side, delta) {
  await toMiddle(page, file, side);
  await page.mouse.wheel(0, delta);
  await sleep(500);
}
async function drag(page, from, to) {
  await page.mouse.move(from, 500);
  await page.mouse.down();
  await page.mouse.move(to, 520, { steps: 12 });
  await page.mouse.up();
  await sleep(200);
}
const dragHandle = async (page, file, to) => drag(page, (await group(page, file)).handle.left + 0.5, to);
const dragGroups = async (page, to) => drag(page, (await page.locator(".editor-split-handle").first().boundingBox()).x + 0.5, to);

async function ready(page) {
  await page.waitForSelector(".editor-file", { timeout: 20000 });
  await L.dismissUpdate(page);
}
async function show(page, file) {
  await page.click(`.editor-file[data-path="${file}"]`);
  await page.waitForSelector(`.editor-tab.active[data-path="${file}"]`);
  await page.waitForFunction(() => document.activeElement?.closest(".cm-editor") || !matchMedia("(pointer: fine)").matches);
}
async function preview(page, file) {
  await show(page, file);
  await page.keyboard.press("Control+Alt+KeyP");
  await until(`the preview of ${file}`, async () => (await group(page, file)).pane);
}
async function toTab(page, file) {
  await page.click(`.editor-tab[data-path="${file}"]`);
  await page.waitForSelector(`.editor-tab.active[data-path="${file}"]`);
}
async function menu(page, file, label) {
  await page.click(`.editor-tab[data-path="${file}"]`, { button: "right" });
  await page.locator(".dc-context-menu .dropdown-item:visible", { hasText: label }).first().click();
  await sleep(500);
}
const close = (page, file) => page.click(`.editor-tab[data-path="${file}"]`, { button: "middle" });

// A clean editor: no tabs, lines wrap.
async function fresh(page) {
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  await page.evaluate((key) => {
    localStorage.removeItem(key);
    localStorage.setItem("dc-editor-settings", JSON.stringify({ line_wrap: true }));
  }, `dc-editor-tabs:${PROJECT}`);
  await page.goto(`${BASE}${EDITOR}`, { waitUntil: "domcontentloaded" });
  await ready(page);
}

L.runFeature("editor preview split", async ({ browser, page, run, mobilePage, bag }) => {
  await L.createProject(page, PROJECT);
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  for (const [path, content] of Object.entries(FILES)) await act(page, `${EDITOR}/file`, { path, content });
  await act(page, `${EDITOR}/trust`, {});
  await page.evaluate(async (url) => {
    const canvas = Object.assign(document.createElement("canvas"), { width: 300, height: 500 });
    canvas.getContext("2d").fillRect(0, 0, 300, 500);
    const form = new FormData();
    form.append("dir", "");
    form.append("files", await new Promise((done) => canvas.toBlob(done)), "pic.png");
    await fetch(url, { method: "POST", headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" }, body: form });
  }, `${EDITOR}/upload`);
  await page.setViewportSize({ width: 1360, height: 900 });
  let slow = 0;
  await page.route(/\/editor\/raw\?path=pic\.png/, async (route) => {
    await sleep(slow);
    await route.continue().catch(() => {});
  });

  try {
    await run("the code ends at the preview of Markdown, SVG and HTML, and every line wraps there", async () => {
      await fresh(page);
      for (const file of ["other.md", "pic.svg", "page.html"]) {
        await preview(page, file);
        const g = await group(page, file);
        sideBySide(g, file);
        assert(Math.abs(shareOf(g) - 0.5) < 0.002, `${file} does not start even: ${shareOf(g)}`);
      }
    });

    await run("the handle drags over an HTML page and back, the page never loads again and scrolls by wheel afterwards, a double click makes both sides equal", async () => {
      await fresh(page);
      await preview(page, "page.html");
      const first = await born(page);
      const { surface } = await group(page, "page.html");
      await dragHandle(page, "page.html", surface.right - 300);
      let g = await group(page, "page.html");
      sideBySide(g, "dragged right");
      assert(Math.abs(g.pane.width - 300) <= 3, `the handle did not follow the pointer over the page: ${JSON.stringify(g)}`);
      await dragHandle(page, "page.html", surface.right + 40);
      g = await group(page, "page.html");
      assert(Math.abs(g.pane.width - 120) <= 2, `the preview is ${g.pane.width}px at the end of the drag`);
      await dragHandle(page, "page.html", surface.left - 200);
      g = await group(page, "page.html");
      assert(Math.abs(g.code.width - 120) <= 2, `the code is ${g.code.width}px at the end of the drag`);
      const before = await pageTop(page);
      await wheel(page, "page.html", "preview", 600);
      await until("the page to take the wheel after a drag", async () => await pageTop(page) > before + 300);
      await page.dblclick(HANDLE);
      g = await group(page, "page.html");
      sideBySide(g, "double click");
      assert(Math.abs(shareOf(g) - 0.5) < 0.002, `a double click leaves ${shareOf(g)}`);
      assert(await born(page) === first, "the page was loaded again");
    });

    const comesBack = async (file, readPlace, place, code, share, late) => {
      const all = async (what) => {
        await until(`${what}: the handle`, async () => (await group(page, file).catch(() => null))?.handle);
        await stands(`${what}: the preview`, readPlace, place);
        await stands(`${what}: the code`, () => codeRow(page, file), code);
        const g = await group(page, file);
        sideBySide(g, what);
        assert(Math.abs(shareOf(g) - share) < 0.002, `${what}: the handle stands at ${shareOf(g)}, not at ${share}`);
      };
      slow = late;
      await toTab(page, "plain.txt");
      await toTab(page, file);
      await all("tabs");
      await sleep(400);
      await page.reload({ waitUntil: "domcontentloaded" });
      await ready(page);
      await all("reload");
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.goto(`${BASE}${EDITOR}`, { waitUntil: "domcontentloaded" });
      await ready(page);
      await all("left and back");
      slow = 0;
    };

    await run("an HTML file comes back as it was left: the handle, the top row of the code and the place of the page, after a change of tabs, a reload and leaving the editor", async () => {
      await fresh(page);
      await show(page, "plain.txt");
      await preview(page, "page.html");
      await born(page);
      const { surface } = await group(page, "page.html");
      await dragHandle(page, "page.html", surface.left + 280);
      await wheel(page, "page.html", "code", 6000);
      await wheel(page, "page.html", "preview", 900);
      const top = await pageTop(page);
      assert(top > 500, `the page is scrolled to ${top}`);
      const place = { text: "page", at: top };
      const read = async () => { await born(page); return { text: "page", at: await pageTop(page) }; };
      await comesBack("page.html", read, place, await codeRow(page, "page.html"), shareOf(await group(page, "page.html")), 0);
    });

    // Many places, because a wrong row shows only at some of them.
    const JUMPS = [2100, 3700, -1500, 5200, 900, -4100, 6900, -2300, 1700, 4300, -800, 2900];

    await run("the code comes back at its top row from many places after a change of tabs, with 250px for the code", async () => {
      await fresh(page);
      await show(page, "code.go");
      await preview(page, "para.md");
      await dragHandle(page, "para.md", (await group(page, "para.md")).surface.left + 250);
      const lost = [];
      for (const jump of JUMPS) {
        await wheel(page, "para.md", "code", jump);
        const was = await mark(page);
        await toTab(page, "code.go");
        await toTab(page, "para.md");
        await sleep(400);
        if (!await isBack(page, was)) lost.push(`${was.text.slice(0, 12)} ${was.column}`);
      }
      assert(!lost.length, `${lost.length} of ${JUMPS.length} places are lost: ${lost.join(", ")}`);
    });

    await run("the code comes back at its top row from many places after a reload and keeps it when the gutter grows", async () => {
      const lost = [];
      for (const [file, width] of [["page.html", 0], ["para.md", 333]]) {
        await fresh(page);
        await preview(page, file);
        if (width) await dragHandle(page, file, (await group(page, file)).surface.left + width);
        for (const jump of JUMPS.slice(0, 5)) {
          await wheel(page, file, "code", jump);
          const was = await mark(page);
          await sleep(400);
          await page.reload({ waitUntil: "domcontentloaded" });
          await ready(page);
          await until("the preview", async () => (await group(page, file).catch(() => null))?.handle);
          await sleep(500);
          if (!await isBack(page, was)) lost.push(`${file} ${was.text.slice(0, 12)} ${was.column}`);
          await page.addStyleTag({ content: ".cm-lineNumbers { padding-right: 7px }" });
          await sleep(300);
          if (!await isBack(page, was)) lost.push(`${file} ${was.text.slice(0, 12)} ${was.column} with a wider gutter`);
        }
      }
      assert(!lost.length, `${lost.length} places are lost: ${lost.join(", ")}`);
    });

    await run("the row at the top stays there when the preview opens and closes, the handle moves and the window changes its size", async () => {
      await fresh(page);
      await show(page, "para.md");
      const lost = [];
      for (const jump of JUMPS.slice(0, 5)) {
        await wheel(page, "para.md", "code", jump);
        const was = await mark(page);
        const stays = async (what) => {
          await sleep(300);
          if (!await isBack(page, was)) lost.push(`${was.text.slice(0, 12)} ${was.column} ${what}`);
        };
        await page.keyboard.press("Control+Alt+KeyP");
        await until("the preview", async () => (await group(page, "para.md")).handle);
        await stays("with the preview");
        const { surface } = await group(page, "para.md");
        await dragHandle(page, "para.md", surface.left + 300);
        await stays("at 300px");
        await dragHandle(page, "para.md", surface.right - 300);
        await stays("beside 300px");
        await page.dblclick(HANDLE);
        await stays("after the double click");
        await page.setViewportSize({ width: 1100, height: 900 });
        await stays("in a smaller window");
        await page.setViewportSize({ width: 1360, height: 900 });
        await page.keyboard.press("Control+Alt+KeyP");
        await until("the code alone", async () => !(await group(page, "para.md")).pane);
        await stays("without the preview");
      }
      assert(!lost.length, `${lost.length} times the row left: ${lost.join(", ")}`);
    });

    await run("a reader who scrolls right after a reload keeps the new row, also when the gutter grows", async () => {
      await sleep(400);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector(".cm-scroller")?.scrollTop > 100);
      await page.mouse.move(700, 450);
      await page.mouse.wheel(0, -900);
      await sleep(200);
      const was = await mark(page);
      await ready(page);
      await page.addStyleTag({ content: ".cm-lineNumbers { padding-right: 7px }" });
      await sleep(500);
      assert(await isBack(page, was), `the row ${was.text.slice(0, 12)} ${was.column} went from ${was.offset} to ${await offsetOf(page, was)}`);
    });

    const settled = () => until("the pictures and the diagram", () => page.evaluate(() => {
      const pane = document.querySelector("[data-editor-preview-pane]");
      const pics = [...pane.querySelectorAll("img")];
      return pics.length === 2 && pics.every((p) => p.complete && p.naturalHeight === 500) && !!pane.querySelector(".dc-mermaid svg");
    }), 40000);

    await run("a Markdown file comes back the same way, also when its pictures and its diagram load late", async () => {
      await fresh(page);
      await show(page, "plain.txt");
      await preview(page, "note.md");
      await settled();
      const { surface } = await group(page, "note.md");
      await dragHandle(page, "note.md", surface.right - 400);
      await wheel(page, "note.md", "code", 2500);
      await wheel(page, "note.md", "preview", 2600);
      const place = await block(page);
      assert(/^Row \d/.test(place.text), `the preview is not below its pictures: ${JSON.stringify(place)}`);
      await comesBack("note.md", () => block(page), place, await codeRow(page, "note.md"), shareOf(await group(page, "note.md")), 1200);
      await settled();
      await stands("the preview once all stands", () => block(page), place);
    });

    await run("a reader who scrolls before the pictures load keeps the new place", async () => {
      slow = 2500;
      await page.reload({ waitUntil: "domcontentloaded" });
      await ready(page);
      await until("the text of the preview", () => block(page));
      await until("the preview to be scrolled", () => page.$eval("[data-editor-preview-pane]", (p) => p.scrollTop > 1500));
      await wheel(page, "note.md", "preview", 1500);
      const place = await block(page);
      assert(await page.$$eval("[data-editor-preview-pane] img", (all) => all.some((i) => !i.complete)), "the pictures came before the reader scrolled");
      slow = 0;
      await settled();
      await sleep(300);
      await stands("the reader's place", () => block(page), place);
    });

    await run("typing in the source keeps the place of the preview", async () => {
      const place = await block(page);
      const code = (await group(page, "note.md")).code;
      await page.mouse.click(code.left + 120, 450);
      await page.keyboard.type("typed");
      await until("the typed text", () => page.$eval("[data-editor-preview-pane]", (p) => p.textContent.includes("typed")));
      await settled();
      await stands("the preview after typing", () => block(page), place);
    });

    await run("a group too narrow for both shows the preview alone and brings the handle back once it is wide again through the handle between the groups, the window or a closed group, the page never loads again", async () => {
      await fresh(page);
      await page.setViewportSize({ width: 1700, height: 900 });
      await show(page, "plain.txt");
      await preview(page, "page.html");
      await born(page);
      await menu(page, "page.html", "Split right");
      const first = await born(page);
      let g = await group(page, "page.html");
      sideBySide(g, "half the window");
      await dragHandle(page, "page.html", g.surface.left + 200);
      const share = shareOf(await group(page, "page.html"));
      const back = async (what) => {
        g = await group(page, "page.html");
        sideBySide(g, what);
        const min = 120 / (g.surface.width - 1);
        assert(Math.abs(shareOf(g) - Math.max(share, min)) < 0.003, `${what}: the handle stands at ${shareOf(g)}, not at ${share}`);
      };
      const { surface } = g;
      await dragGroups(page, surface.right - 590);
      covers(await group(page, "page.html"), "590px");
      await dragGroups(page, surface.right - 610);
      await back("610px");
      await page.setViewportSize({ width: 1360, height: 900 });
      await sleep(300);
      covers(await group(page, "page.html"), "a small window");
      await page.setViewportSize({ width: 1700, height: 900 });
      await sleep(300);
      await back("a large window");
      await dragGroups(page, surface.right - 450);
      covers(await group(page, "page.html"), "450px");
      await close(page, "plain.txt");
      await page.waitForFunction(() => document.querySelectorAll(".editor-group").length === 1);
      await sleep(300);
      await back("the other group closed");
      assert(await born(page) === first, "the page was loaded again");
      await page.setViewportSize({ width: 991, height: 900 });
      await sleep(300);
      covers(await group(page, "page.html"), "a window of 991px");
      assert(await born(page) === first, "the small window loaded the page again");
      await page.setViewportSize({ width: 1360, height: 900 });
    });

    await run("two groups each have a preview and a handle of their own, also after a reload", async () => {
      await fresh(page);
      await page.setViewportSize({ width: 1900, height: 900 });
      await preview(page, "page.html");
      await preview(page, "other.md");
      await menu(page, "other.md", "Split right");
      await born(page);
      const html = (await group(page, "page.html")).surface;
      const md = (await group(page, "other.md")).surface;
      await dragHandle(page, "page.html", html.left + 250);
      await dragHandle(page, "other.md", md.right - 200);
      const shares = async () => [shareOf(await group(page, "page.html")), shareOf(await group(page, "other.md"))];
      const [a, b] = await shares();
      assert(a < 0.4 && b > 0.6, `the handles follow each other: ${a} and ${b}`);
      await sleep(500);
      await page.reload({ waitUntil: "domcontentloaded" });
      await ready(page);
      await until("both previews", async () => (await group(page, "other.md").catch(() => null))?.handle && (await group(page, "page.html").catch(() => null))?.handle);
      const again = await shares();
      assert(Math.abs(again[0] - a) < 0.002 && Math.abs(again[1] - b) < 0.002, `the handles came back at ${again}, not at ${[a, b]}`);
      sideBySide(await group(page, "page.html"), "HTML");
      sideBySide(await group(page, "other.md"), "Markdown");
      await page.setViewportSize({ width: 1360, height: 900 });
    });

    await run("a finger drags the handle over an HTML page", async () => {
      const context = await browser.newContext({ viewport: { width: 1180, height: 820 }, hasTouch: true, isMobile: true, ignoreHTTPSErrors: true });
      const tablet = await context.newPage();
      L.wirePage(tablet, bag);
      await L.login(tablet);
      await fresh(tablet);
      await preview(tablet, "page.html");
      const first = await born(tablet);
      const g = await group(tablet, "page.html");
      sideBySide(g, "tablet");
      const cdp = await context.newCDPSession(tablet);
      const touch = (type, x) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: x === null ? [] : [{ x, y: 400 }] });
      const from = g.handle.left + 7;
      await touch("touchStart", from);
      for (let i = 1; i <= 10; i += 1) {
        await touch("touchMove", from + i * 15);
        await sleep(16);
      }
      await touch("touchEnd", null);
      await sleep(200);
      const moved = await group(tablet, "page.html");
      sideBySide(moved, "after the finger");
      assert(Math.abs(moved.handle.left - g.handle.left - 157) <= 4, `the handle went from ${g.handle.left} to ${moved.handle.left}`);
      assert(await born(tablet) === first, "the page was loaded again");
      await context.close();
    });

    await run("phone: the preview covers the code, also with a stored place of the handle", async () => {
      const phone = await mobilePage();
      await fresh(phone);
      await phone.evaluate((key) => localStorage.setItem(key, JSON.stringify({ open: [{ type: "file", path: "page.html", preview: true, previewShare: 0.3 }], active: "page.html" })), `dc-editor-tabs:${PROJECT}`);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await born(phone);
      covers(await group(phone, "page.html"), "phone");
    });
  } finally {
    await page.unrouteAll({ behavior: "ignoreErrors" });
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.deleteProject(page, PROJECT);
  }
});
