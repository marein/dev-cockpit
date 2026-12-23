const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { NOTE, named, namedFarDown, smallAndLoading } = require("./assistant-files-tab-loading");

// The Files tab of an assistant's aside (GET /assistants/:id/files,
// @dc/assistant-files, dc-file-view), chromium. Instance of assistant-files.js.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const OWN = "assistant-files";

async function act(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams({ ...values, csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    const text = await res.text();
    let json = {};
    try { json = JSON.parse(text); } catch { json = {}; }
    return { status: res.status, body: json, text };
  }, [url, fields]);
}

const until = async (what, test, ms = 9000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await test()) return;
    await sleep(100);
  }
  throw new Error(`waited in vain for ${what}`);
};

const row = (page, rel) => page.locator(`[data-assistant-listed-file="${rel}"]`);
const paths = (page) => page.$$eval("[data-assistant-listed-file]", (rows) => rows.map((each) => each.dataset.assistantListedFile));
// tree is the list as it reads: folders with their count, files by name.
const tree = (page) => page.$$eval("[data-files-list] [data-editor-commit-block] > *", (rows) => rows.map((each) => (each.dataset.dir ? `${each.querySelector(".text-truncate").textContent}/ ${each.querySelector(".ms-auto").textContent}` : each.dataset.assistantListedFile.split("/").pop())));
const folder = (page, dir) => page.locator(`[data-files-list] [data-dir="${dir}"] button`);
const FILTER = "[data-assistant-files-filter]";
const CLEAR = "[data-assistant-files-filter-clear]";
const FLIP = "[data-assistant-files-group]";
const code = (page) => page.$eval("dc-file-view .cm-content", (el) => el.innerText);
const scroll = (page) => page.$eval("#assistant-aside .offcanvas-body", (el) => Math.round(el.scrollTop));
const scrollTo = (page, top) => page.$eval("#assistant-aside .offcanvas-body", (el, at) => { el.scrollTop = at; }, top).then(() => sleep(250));

async function openAside(page) {
  await page.waitForSelector("[data-assistant-watching-button]");
  if (!(await page.locator("#assistant-aside.show").count())) await page.tap("[data-assistant-watching-button]");
  await page.waitForSelector("#assistant-aside.show");
  await sleep(350);
}

async function openTab(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat");
  await openAside(page);
  await page.tap("[data-assistant-files-tab]");
  await page.waitForSelector("[data-assistant-files-list] :is([data-assistant-listed-file], [data-files-empty], dc-file-view)", { state: "attached" });
}

async function open(page, rel) {
  await row(page, rel).locator("[data-file-open]").tap();
  await page.waitForSelector(`dc-file-view[data-file-path="${rel}"]`, { state: "visible" });
  await sleep(300);
}

const back = async (page) => { await page.tap("[data-file-back]"); await page.waitForSelector("[data-files-head]", { state: "visible" }); };

async function pick(page, rel, label) {
  await L.longPress(page, row(page, rel));
  await page.locator(".dc-context-menu .dropdown-item", { hasText: new RegExp(`^\\s*${label}\\s*$`) }).tap();
}

const popup = async (page) => { await page.waitForSelector(".swal2-popup", { state: "visible" }); await sleep(250); return page.innerText(".swal2-popup"); };
const answer = async (page, yes) => { await page.tap(yes ? ".swal2-confirm" : ".swal2-cancel"); await page.waitForSelector(".swal2-popup", { state: "detached" }); };

const picture = (page) => page.evaluate(() => {
  const canvas = Object.assign(document.createElement("canvas"), { width: 900, height: 700 });
  canvas.getContext("2d").fillRect(100, 100, 300, 300);
  return canvas.toDataURL("image/png").split(",")[1];
});

const clip = (page) => page.evaluate(async () => {
  const canvas = Object.assign(document.createElement("canvas"), { width: 160, height: 90 });
  const ctx = canvas.getContext("2d");
  const recorder = new MediaRecorder(canvas.captureStream(20), { mimeType: "video/webm;codecs=vp8" });
  const parts = [];
  recorder.ondataavailable = (event) => parts.push(event.data);
  const done = new Promise((resolve) => { recorder.onstop = resolve; });
  recorder.start();
  for (let i = 0; i < 20; i += 1) {
    ctx.fillStyle = `hsl(${i * 18} 90% 50%)`;
    ctx.fillRect(0, 0, 160, 90);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  recorder.stop();
  await done;
  return Array.from(new Uint8Array(await new Blob(parts).arrayBuffer()));
});

function wav() {
  const out = Buffer.alloc(44 + 8000);
  out.write("RIFF", 0); out.writeUInt32LE(36 + 8000, 4); out.write("WAVEfmt ", 8); out.writeUInt32LE(16, 16); out.writeUInt16LE(1, 20); out.writeUInt16LE(1, 22);
  out.writeUInt32LE(8000, 24); out.writeUInt32LE(8000, 28); out.writeUInt16LE(1, 32); out.writeUInt16LE(8, 34); out.write("data", 36); out.writeUInt32LE(8000, 40);
  return out.fill(128, 44);
}

const strip = (page) => page.evaluate(() => {
  const nav = document.querySelector(".dc-aside-tabs .nav");
  const tabs = [...nav.children].map((tab) => {
    const label = tab.querySelector("[data-assistant-tab-label]");
    const range = document.createRange();
    range.selectNodeContents(label.firstChild);
    return { word: range.getBoundingClientRect(), lines: range.getClientRects().length, box: tab.getBoundingClientRect(), count: label.querySelector(".dc-steer-badge")?.getBoundingClientRect() };
  });
  const bad = [];
  if (nav.scrollWidth > nav.clientWidth) bad.push("the strip scrolls");
  tabs.forEach((tab, i) => {
    if (tab.lines !== 1) bad.push(`tab ${i} wraps`);
    if (tab.word.left < tab.box.left - 0.5 || tab.word.right > tab.box.right + 0.5) bad.push(`tab ${i} is cut`);
    if (tab.count && tabs[i + 1] && tab.count.right > tabs[i + 1].word.left) bad.push(`the count of tab ${i} covers the next word`);
    if (Math.abs(tab.box.width - tabs[0].box.width) > 1) bad.push(`tab ${i} has its own width`);
  });
  return bad;
});

// fits returns what overlaps, is cut off or has no name in the rows and in the
// head of an open file. The age of a row leaves before its name is cut.
const fits = (page) => page.evaluate(() => {
  const bad = [];
  const seen = (el) => el.checkVisibility() && el.getClientRects().length;
  for (const row of [...document.querySelectorAll("[data-assistant-listed-file]")].filter(seen)) {
    const what = row.dataset.assistantListedFile;
    const name = row.querySelector("[data-assistant-listed-name]");
    const line = row.querySelector(".dc-file-line").getBoundingClientRect();
    const age = row.querySelector("dc-time").getBoundingClientRect();
    if (age.top < line.bottom - 1 && name.scrollWidth > name.clientWidth) bad.push(`${what}: the name is cut beside its age`);
    if (Math.max(name.getBoundingClientRect().right, age.right) > row.getBoundingClientRect().right + 0.5) bad.push(`${what} runs out`);
    if (Math.abs(row.offsetHeight - 26) > 1) bad.push(`${what} is ${row.offsetHeight}px high`);
  }
  const box = document.querySelector("[data-file-head]");
  if (!box || !seen(box)) return bad;
  const { right } = box.getBoundingClientRect();
  const controls = [...box.querySelectorAll("button, a")].filter(seen).map((each) => each.getBoundingClientRect());
  const name = box.querySelector(".dc-file-name");
  if (name.getBoundingClientRect().width < 40) bad.push(`the name in the head is ${Math.round(name.getBoundingClientRect().width)}px wide`);
  const before = controls.filter((control) => control.right <= name.getBoundingClientRect().left + 0.5 && control.bottom > name.getBoundingClientRect().top + 0.5);
  if (before.length > 1) bad.push(`the name in the head stands after ${before.length} controls`);
  for (const part of [...name.children, ...box.querySelector(".dc-file-facts").children]) {
    const at = part.getBoundingClientRect();
    if (at.right > right + 0.5) bad.push(`"${part.textContent}" runs out`);
    if (controls.some((control) => at.right > control.left + 0.5 && at.left < control.right - 0.5 && at.bottom > control.top + 0.5 && at.top < control.bottom - 0.5)) bad.push(`"${part.textContent}" lies over a control`);
  }
  return bad;
});

async function feature({ browser, run: check, bag }) {
  const ctx = await L.newMobile(browser);
  const page = await ctx.newPage();
  page.setDefaultTimeout(10000);
  L.wirePage(page, bag);
  await L.login(page);
  await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
  const made = [];
  const make = async () => {
    const res = await act(page, "/assistants/new", { form: "new", coder: "claude" });
    assert(res.body.id, `no assistant: ${res.text.slice(0, 200)}`);
    made.push(res.body.id);
    return res.body.id;
  };
  const id = await make();
  const other = await make();
  const ws = path.join(INSTANCES, id, "workspace");
  const home = `${BASE}/assistants/${id}`;
  const write = (rel, content, hoursAgo = 0) => {
    const full = path.join(ws, rel);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, content);
    if (hoursAgo) fs.utimesSync(full, new Date(Date.now() - hoursAgo * 3600000), new Date(Date.now() - hoursAgo * 3600000));
  };
  const read = (rel) => (fs.existsSync(path.join(ws, rel)) ? fs.readFileSync(path.join(ws, rel), "utf8") : null);
  const LONG = `${OWN}/a-file-name-of-an-assistant-that-likes-to-be-precise-2026-final-v2.md`;

  try {
    await check("an empty tab says what shows here", async () => {
      await openTab(page, home);
      assert((await page.textContent("[data-files-empty]")).trim() === "Files the assistant writes and files sent to it show here.", "the sentence is another");
      assert(fs.readdirSync(ws).join() === OWN && fs.readdirSync(path.join(ws, OWN)).length === 0, `the visit made ${fs.readdirSync(ws)}`);
    });

    await act(page, `/assistants/${id}`, { form: "message", message: "hello" });
    await until("the first turn", () => fs.existsSync(path.join(ws, "cockpit")));
    for (let i = 0; i < 120; i += 1) write(`${OWN}/bulk/${i % 2 ? "log" : "note"}-${String(i).padStart(3, "0")}.txt`, `text ${i}\n`, 20 + i);
    write("user-upload/sent.txt", "sent\n".repeat(24000), 23);
    write(LONG, "# Long", 5);
    write(`${OWN}/shot.png`, Buffer.from(await picture(page), "base64"), 4);
    write(`${OWN}/clip.webm`, Buffer.from(await clip(page)), 3.5);
    write(`${OWN}/tone.wav`, wav(), 3.4);
    write(`${OWN}/pack.zip`, Buffer.from("PK\u0003\u0004\0\0"), 3.3);
    write(`${OWN}/index.html`, '<title>calm</title><script>document.title = "ran"; window.top.pwned = 1;</script>', 3.2);
    write(`${OWN}/pic.svg`, '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"><rect width="80" height="40" fill="red"/><script>window.top.pwned=1</script></svg>', 3.1);
    write(`${OWN}/main.go`, `package main\n\n${Array.from({ length: 200 }, (_, i) => `var v${i} = ${i}`).join("\n")}\n`, 3);
    write(`${OWN}/docs/plan.md`, "# The plan\n", 2);
    write(`${OWN}/doc.md`, `# Doc\n\n[plan](docs/plan.md)\n\n![pic](pic.svg)\n\n<script>window.pwned=1</script><img src="pic.svg" onload="window.pwned=2">\n\n${Array.from({ length: 40 }, (_, i) => `## Part ${i}\n\nWords.`).join("\n\n")}\n`, 1);

    await check("the list is a tree like Changes, without the cockpit's files", async () => {
      await openTab(page, home);
      await row(page, `${OWN}/doc.md`).waitFor();
      const shown = await tree(page);
      const files = ["a-file-name-of-an-assistant-that-likes-to-be-precise-2026-final-v2.md", "clip.webm", "doc.md", "index.html", "main.go", "pack.zip", "pic.svg", "shot.png", "tone.wav"];
      assert(shown.slice(0, 2).join() === `${OWN}/ 130,bulk/ 120` && shown.slice(122).join() === ["docs/ 1", "plan.md", ...files, "user-upload/ 1", "sent.txt"].join(), `it reads ${shown.slice(0, 3)} … ${shown.slice(120)}`);
      const line = await row(page, `${OWN}/main.go`).evaluate((el) => ({ icon: el.querySelector("[data-file-icon]").className, age: el.querySelector("dc-time").textContent, more: el.querySelector("[data-assistant-listed-dir], img, [data-file-menu]") }));
      assert(line.icon.includes("ti-brand-golang") && line.age === "3h ago" && !line.more, `a row holds ${JSON.stringify(line)}`);
      const loose = await fits(page);
      assert(loose.length === 0, loose.join(", "));
      await folder(page, `${OWN}/bulk`).tap();
      await until("the fold", async () => (await tree(page)).slice(1, 3).join() === "bulk/ 120,docs/ 1");
      write(`${OWN}/bulk/note-new.txt`, "x");
      await until("the count", async () => (await tree(page))[1] === "bulk/ 121");
      assert(await row(page, `${OWN}/bulk/note-new.txt`).count() === 0, "a new file opened its folder");
      await page.reload({ waitUntil: "domcontentloaded" });
      await openAside(page);
      await until("the fold after a reload", async () => (await tree(page)).slice(1, 3).join() === "bulk/ 121,docs/ 1");
      await folder(page, `${OWN}/bulk`).tap();
      await row(page, `${OWN}/bulk/note-new.txt`).waitFor();
      fs.unlinkSync(path.join(ws, `${OWN}/bulk/note-new.txt`));
      await until("the delete", async () => (await tree(page))[1] === "bulk/ 120");
    });

    await check("the switch shows the newest first with their folder, the device keeps it apart from Changes", async () => {
      await page.tap(FLIP);
      assert((await paths(page)).slice(0, 3).join() === [`${OWN}/doc.md`, `${OWN}/docs/plan.md`, `${OWN}/main.go`].join(), `it starts with ${(await paths(page)).slice(0, 3)}`);
      assert(await row(page, `${OWN}/docs/plan.md`).locator("[data-assistant-listed-dir]").textContent() === `${OWN}/docs` && await row(page, "user-upload/sent.txt").locator("[data-assistant-listed-dir]").textContent() === "user-upload", "no folder under the name");
      assert(await page.evaluate(() => localStorage.getItem("dc-assistant-changes-grouped")) === null, "Changes switched too");
      await page.reload({ waitUntil: "domcontentloaded" });
      await openAside(page);
      await until("the flat list", async () => (await paths(page))[0] === `${OWN}/doc.md` && (await page.getAttribute(FLIP, "aria-pressed")) === "false");
      write(`${OWN}/bulk/note-000.txt`, "newest");
      await until("the rewritten file on top", async () => (await paths(page))[0] === `${OWN}/bulk/note-000.txt`);
      await page.tap(FLIP);
      await until("the tree", async () => (await tree(page))[1] === "bulk/ 120");
    });

    await check("the filter counts its hits and clears", async () => {
      await page.tap(FILTER);
      await page.keyboard.type("bulk 119");
      await until("the hit", async () => (await tree(page)).join() === `${OWN}/bulk/ 1,log-119.txt`);
      assert(await page.textContent("[data-assistant-files-filter-count]") === "1 of 131", await page.textContent("[data-assistant-files-filter-count]"));
      await page.fill(FILTER, "zzz");
      await until("no hit", async () => (await page.textContent("[data-assistant-listed-files]")) === 'No file matches "zzz".');
      await page.tap(CLEAR);
      await until("the whole list", async () => (await paths(page)).length === 131);
    });

    await check("a list of 620 files stands 500 at a time and comes back whole at its scroll", async () => {
      const full = await make();
      const own = path.join(INSTANCES, full, "workspace", OWN);
      fs.mkdirSync(own, { recursive: true });
      for (let i = 0; i < 620; i += 1) fs.writeFileSync(path.join(own, `f${String(i).padStart(3, "0")}.txt`), "x");
      await openTab(page, `${BASE}/assistants/${full}`);
      assert((await paths(page)).length === 500 && (await page.innerText("[data-editor-commit-rest]")).includes("120 more files are not listed here."), await page.innerText("[data-editor-commit-rest]"));
      await page.tap("[data-editor-commit-show-more]");
      await until("the rest", async () => (await paths(page)).length === 620);
      await scrollTo(page, 14500);
      await sleep(300);
      await page.reload({ waitUntil: "domcontentloaded" });
      await openAside(page);
      await until("the rest after a reload", async () => (await paths(page)).length === 620);
      await until("the scroll", async () => Math.abs(await scroll(page) - 14500) < 2);
      await openTab(page, home);
    });

    await check("a file arrives live and the reader's row stands still", async () => {
      await scrollTo(page, 900);
      const place = () => page.evaluate(() => {
        const top = document.querySelector("#assistant-aside .offcanvas-body").getBoundingClientRect().top;
        const first = [...document.querySelectorAll("[data-assistant-listed-file]")].find((each) => each.getBoundingClientRect().bottom > top);
        return [first.dataset.assistantListedFile, first.getBoundingClientRect().top];
      });
      const [rel, top] = await place();
      write(`${OWN}/bulk/a-first.txt`, "a");
      write(`${OWN}/fresh-b.txt`, "b");
      await row(page, `${OWN}/fresh-b.txt`).waitFor({ state: "attached" });
      await sleep(300);
      for (let i = 0; i < 6; i += 1) {
        write(`${OWN}/bulk/a${i}/live.txt`, "x");
        await row(page, `${OWN}/bulk/a${i}/live.txt`).waitFor({ state: "attached" });
      }
      await sleep(300);
      const now = await place();
      assert(now[0] === rel && Math.abs(now[1] - top) <= 1, `it moved from ${rel} ${top} to ${now}`);
    });

    await check("Back finds the list with its scroll and its filter", async () => {
      await page.fill(FILTER, "bulk note");
      await until("the filter", async () => (await paths(page)).every((rel) => rel.includes("note")));
      await scrollTo(page, 420);
      await row(page, (await paths(page))[24]).locator("[data-file-open]").tap();
      await page.waitForSelector("dc-file-view .cm-content");
      await back(page);
      assert(await page.inputValue(FILTER) === "bulk note" && Math.abs(await scroll(page) - 420) < 2, `it stands at ${await scroll(page)}`);
      await page.tap(CLEAR);
      await until("the whole list", async () => (await paths(page)).length === 139);
    });

    await smallAndLoading({ page, check, ws, write, row, open, back, scroll, until });

    await check("every kind of file opens in place, no script runs", async () => {
      await open(page, `${OWN}/doc.md`);
      await page.waitForSelector("[data-file-markdown] h1");
      assert(await page.$eval("[data-file-markdown] img", (img) => new URL(img.src).pathname.endsWith("/files/raw/assistant-files/pic.svg")), "the picture points elsewhere");
      await page.locator("[data-file-markdown] a", { hasText: "plan" }).tap();
      await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/docs/plan.md"]`);
      await back(page);
      await open(page, `${OWN}/main.go`);
      await page.waitForSelector("dc-file-view .cm-content span");
      const head = await page.$eval("[data-file-head]", (el) => el.getBoundingClientRect().top);
      await page.$eval("dc-file-view .cm-scroller", (el) => { el.scrollTop = 1200; });
      await sleep(200);
      assert(await page.$eval("[data-file-head]", (el) => el.getBoundingClientRect().top) === head, "the head scrolls away");
      await back(page);
      await open(page, `${OWN}/shot.png`);
      await until("the picture", () => page.$eval("dc-file-view img", (img) => img.naturalWidth === 900));
      await page.tap("dc-file-view img");
      await page.waitForSelector(".pswp--open");
      await sleep(500);
      await page.keyboard.press("Escape");
      await page.waitForSelector(".pswp", { state: "detached" });
      assert(await page.isVisible("dc-file-view"), "Escape closed the sheet too");
      await back(page);
      await open(page, `${OWN}/clip.webm`);
      assert(await page.isVisible("dc-file-view video[controls]") && await page.isVisible("dc-file-view [data-lightbox-clip]"), "no player");
      await back(page);
      await open(page, `${OWN}/tone.wav`);
      assert(await page.isVisible("dc-file-view audio[controls]"), "no sound");
      await back(page);
      await open(page, `${OWN}/pack.zip`);
      assert(await page.isVisible("[data-file-facts] [data-file-download-main]") && await page.locator("[data-file-edit]").count() === 0, "no facts");
      await back(page);
      await open(page, `${OWN}/pic.svg`);
      await back(page);
      assert(await page.evaluate(() => window.pwned) === undefined, "a script ran");
      const probe = await ctx.newPage();
      for (const name of ["index.html", "pic.svg"]) {
        await probe.goto(`${home}/files/raw/${OWN}/${name}`);
        assert(await probe.title() !== "ran" && await probe.evaluate(() => window.pwned) === undefined, `${name} ran`);
      }
      await probe.close();
    });

    await check("an edit saves with Ctrl+S and with Save, and keeps its line ends", async () => {
      write(`${OWN}/edit.txt`, "one\r\ntwo\r\n");
      await row(page, `${OWN}/edit.txt`).waitFor();
      await open(page, `${OWN}/edit.txt`);
      await page.tap("[data-file-edit]");
      await page.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
      assert(await page.isDisabled("[data-file-save]") && (await page.getAttribute("[data-file-cancel]", "aria-label")) === "Done", "an untouched text offers Save");
      await page.locator("dc-file-view .cm-line").first().tap();
      await page.keyboard.press("End");
      await page.keyboard.type(" more");
      await page.keyboard.press("Enter");
      await page.keyboard.press("Control+s");
      await until("the save", () => read(`${OWN}/edit.txt`) === "one more\r\n\r\ntwo\r\n");
      await until("Done", async () => (await page.getAttribute("[data-file-cancel]", "aria-label")) === "Done");
      await page.keyboard.type("x");
      await page.tap("[data-file-save]");
      await page.waitForSelector("[data-file-back]", { state: "visible" });
      assert(read(`${OWN}/edit.txt`) === "one more\r\nx\r\ntwo\r\n", JSON.stringify(read(`${OWN}/edit.txt`)));
    });

    await check("an empty file and an SVG take an edit and show it", async () => {
      write(`${OWN}/blank.txt`, "");
      write(`${OWN}/draw.svg`, '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"/>');
      await back(page);
      await row(page, `${OWN}/draw.svg`).waitFor();
      await open(page, `${OWN}/blank.txt`);
      await until("the note", async () => (await code(page)).includes("This file is empty."));
      await page.tap("[data-file-edit]");
      await page.keyboard.type("filled");
      await page.tap("[data-file-save]");
      await page.waitForSelector("[data-file-back]", { state: "visible" });
      assert(read(`${OWN}/blank.txt`) === "filled" && (await code(page)).trim() === "filled", await code(page));
      await back(page);
      await open(page, `${OWN}/draw.svg`);
      await page.tap("[data-file-edit]");
      await page.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
      await page.keyboard.press("Control+a");
      await page.keyboard.type('<svg xmlns="http://www.w3.org/2000/svg" width="90" height="40"/>');
      await page.tap("[data-file-save]");
      await page.waitForSelector("[data-file-back]", { state: "visible" });
      await until("the new picture", () => page.$eval("dc-file-view img", (img) => img.naturalWidth === 90));
      await back(page);
      await open(page, `${OWN}/edit.txt`);
    });

    await check("unsaved text stands through a tab change, the closed sheet and a list pull", async () => {
      await page.tap("[data-file-edit]");
      await page.locator("dc-file-view .cm-line").first().tap();
      await page.keyboard.type("MINE ");
      await page.keyboard.press("Escape");
      await page.tap("[data-assistant-coders-tab]");
      await page.tap("[data-assistant-files-tab]");
      await page.tap("#assistant-aside .btn-close");
      await sleep(500);
      write(`${OWN}/beside.txt`, "x");
      await openAside(page);
      await row(page, `${OWN}/beside.txt`).waitFor({ state: "attached" });
      assert((await code(page)).includes("MINE") && await page.isEnabled("[data-file-save]"), "the text is gone");
    });

    await check("a write of the assistant never loses text, on the page or on the disk", async () => {
      write(`${OWN}/edit.txt`, "theirs\n");
      await page.waitForSelector("[data-file-notice]", { state: "visible" });
      assert((await code(page)).includes("MINE"), "the text is gone");
      await page.tap("[data-file-save]");
      assert((await popup(page)).includes("the assistant, a coder or a guest"), "the question names the wrong writers");
      await answer(page, false);
      assert((await code(page)).includes("MINE") && read(`${OWN}/edit.txt`) === "theirs\n", "Cancel changed something");
      await page.tap("[data-file-cancel]");
      assert((await popup(page)).includes("Discard changes"), "Cancel asks nothing");
      await answer(page, false);
      await page.tap("[data-file-reload]");
      await popup(page);
      await answer(page, true);
      await until("the disk's text", async () => (await code(page)).startsWith("theirs"));
      await page.locator("dc-file-view .cm-line").first().tap();
      await page.keyboard.type("AGAIN ");
      fs.unlinkSync(path.join(ws, OWN, "edit.txt"));
      await until("the notice", async () => (await page.textContent("[data-file-notice-text]")).includes("moved or deleted"));
      await page.tap("[data-file-save]");
      assert((await popup(page)).includes("no longer exists"), "no question about the deleted file");
      await answer(page, true);
      await until("the new file", () => (read(`${OWN}/edit.txt`) || "").includes("AGAIN"));
      await back(page);
    });

    await check("unsaved Markdown, SVG and plain text outlive a rename, a rewrite and a slow answer after Ctrl+S", async () => {
      const svg = '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"/>';
      const typed = () => page.$$eval("dc-file-view .cm-content[contenteditable=true] .cm-line", (lines) => lines.map((line) => line.textContent).join("\n"));
      for (const [name, next, text] of [["held.md", "kept.md", "# One\n"], ["held.svg", "kept.svg", svg], ["held.txt", "kept.md", "one\n"]]) {
        write(`${OWN}/${name}`, text);
        await row(page, `${OWN}/${name}`).waitFor();
        await open(page, `${OWN}/${name}`);
        await page.tap("[data-file-edit]");
        await page.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
        await page.keyboard.type("MINE ");
        const stamp = await page.getAttribute("dc-file-view", "data-file-stamp");
        write(`${OWN}/${name}`, text);
        await until("the rewrite", async () => (await page.getAttribute("dc-file-view", "data-file-stamp")) !== stamp);
        assert((await typed()).startsWith("MINE ") && await page.isEnabled("[data-file-save]"), `a rewrite of ${name} took the text`);
        const res = await act(page, `/assistants/${id}/editor/rename`, { path: `${OWN}/${name}`, newName: next });
        assert(res.status === 200, res.text);
        await page.waitForSelector(`dc-file-view[data-file-name="${next}"]`);
        await sleep(300);
        assert((await typed()).startsWith("MINE ") && await page.isEnabled("[data-file-save]"), `the rename of ${name} took the text`);
        await page.tap("[data-file-save]");
        await page.waitForSelector("[data-file-back]", { state: "visible" });
        assert(read(`${OWN}/${next}`) === `MINE ${text}`, `${next} holds ${read(`${OWN}/${next}`)}`);
        if (next.endsWith(".md")) await until("the rendered text", async () => (await page.textContent("[data-file-markdown]")).includes("MINE"));
        await back(page);
        fs.unlinkSync(path.join(ws, OWN, next));
        await until("the delete", async () => (await row(page, `${OWN}/${next}`).count()) === 0);
      }
      write(`${OWN}/slow.md`, "\n");
      await row(page, `${OWN}/slow.md`).waitFor();
      await open(page, `${OWN}/slow.md`);
      await page.tap("[data-file-edit]");
      await page.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
      await page.route("**/files/view?*", async (route) => { await sleep(400); await route.continue(); });
      await page.keyboard.type("abc ");
      await page.keyboard.press("Control+s");
      await page.keyboard.type("defghijklmnopqrst", { delay: 60 });
      await sleep(900);
      await page.unroute("**/files/view?*");
      assert((await typed()).startsWith("abc defghijklmnopqrst"), `it holds ${await typed()}`);
      await page.route("**/editor/file", async (route) => { const res = await route.fetch(); await sleep(5000); await route.fulfill({ response: res }); });
      await page.tap("[data-file-save]");
      await page.waitForSelector("[data-file-back]", { state: "visible" });
      await page.unroute("**/editor/file");
      assert((await page.textContent("[data-file-markdown]")).includes("defghijklmnopqrst"), "the saved text is not rendered");
      assert(read(`${OWN}/slow.md`) === "abc defghijklmnopqrst\n", read(`${OWN}/slow.md`));
      await back(page);
    });

    await check("a file written while the editor loads opens with the new text, discarded text gives way to the disk", async () => {
      for (const [name, tapped] of [["late.md", true], ["late.txt", true], ["late.md", false], ["late.txt", false]]) {
        write(`${OWN}/${name}`, "v2\n");
        const slow = await ctx.newPage();
        slow.setDefaultTimeout(15000);
        L.wirePage(slow, bag);
        await slow.route(/codemirror/, async (route) => { await sleep(5000); await route.continue(); });
        await openTab(slow, home);
        if (await slow.locator("[data-file-back]").isVisible()) await back(slow);
        await row(slow, `${OWN}/${name}`).waitFor();
        await row(slow, `${OWN}/${name}`).locator("[data-file-open]").tap();
        await slow.waitForSelector("dc-file-view", { state: "visible" });
        if (tapped) await slow.tap("[data-file-edit]");
        const version = await slow.getAttribute("dc-file-view", "data-file-version");
        write(`${OWN}/${name}`, "v3 of the assistant\n");
        await until("the new version", async () => (await slow.getAttribute("dc-file-view", "data-file-version")) !== version);
        assert(await slow.locator("dc-file-view .cm-content").count() === 0, "the editor was there before the write");
        if (tapped || name === "late.txt") await named(slow, name);
        if (!tapped) await slow.tap("[data-file-edit]");
        await slow.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
        assert(await slow.isHidden(NOTE), "it still loads");
        assert((await code(slow)).startsWith("v3 of the assistant") && await slow.locator("dc-file-view .cm-editor").count() === 1, `it opens with ${await code(slow)}`);
        await slow.keyboard.type("MINE ");
        assert(await slow.isEnabled("[data-file-save]") && (await slow.getAttribute("[data-file-cancel]", "aria-label")) === "Cancel", `${name}: the typed text is not seen`);
        write(`${OWN}/${name}`, "v4\n");
        await slow.waitForSelector("[data-file-notice]", { state: "visible" });
        await slow.tap("[data-file-cancel]");
        await popup(slow);
        await answer(slow, true);
        await until("the disk's text", async () => (await slow.textContent("[data-file-body]")).includes("v4"));
        assert(read(`${OWN}/${name}`) === "v4\n", `the disk holds ${read(`${OWN}/${name}`)}`);
        await back(slow);
        await slow.close();
        fs.unlinkSync(path.join(ws, OWN, name));
        await until("the delete", async () => (await row(page, `${OWN}/${name}`).count()) === 0);
      }
    });

    await check("what came while the sheet was closed or another tab stood shows at once", async () => {
      const away = {
        "the closed sheet": [async () => { await page.tap("#assistant-aside .btn-close"); await page.waitForSelector("#assistant-aside", { state: "hidden" }); }, () => openAside(page)],
        "the Coders tab": [() => page.tap("[data-assistant-coders-tab]"), () => page.tap("[data-assistant-files-tab]")],
      };
      let n = 0;
      for (const [what, [leave, enter]] of Object.entries(away)) {
        n += 1;
        write(`${OWN}/seen-${n}.txt`, "old\n");
        await row(page, `${OWN}/seen-${n}.txt`).waitFor();
        await sleep(500);
        await leave();
        write(`${OWN}/unseen-${n}.txt`, "x");
        await sleep(4500);
        await enter();
        await row(page, `${OWN}/unseen-${n}.txt`).waitFor({ timeout: 2000 }).catch(() => { throw new Error(`the list is old after ${what}`); });
        await open(page, `${OWN}/seen-${n}.txt`);
        await page.waitForSelector("dc-file-view .cm-content");
        await leave();
        write(`${OWN}/seen-${n}.txt`, "new\n");
        await sleep(4500);
        await enter();
        await until(`the file after ${what}`, async () => (await code(page)).startsWith("new"), 2000);
        await back(page);
      }
    });

    await check("the menu renames, downloads and deletes, the open file follows a rename elsewhere", async () => {
      await pick(page, `${OWN}/beside.txt`, "Rename");
      await popup(page);
      await page.tap(".swal2-input");
      await page.keyboard.press("Control+a");
      await page.keyboard.type("named.txt");
      assert(await page.inputValue(".swal2-input") === "named.txt", "the field takes no typing over the sheet");
      await page.tap(".swal2-confirm");
      await row(page, `${OWN}/named.txt`).waitFor();
      assert(read(`${OWN}/named.txt`) === "x" && read(`${OWN}/beside.txt`) === null, "the file is not renamed");
      const got = page.waitForEvent("download");
      await pick(page, `${OWN}/index.html`, "Download");
      assert((await got).suggestedFilename() === "index.html", "the wrong download");
      await open(page, `${OWN}/named.txt`);
      const tab = await ctx.newPage();
      await tab.goto(`${BASE}/docs`);
      const res = await act(tab, `/assistants/${id}/editor/rename`, { path: `${OWN}/named.txt`, newName: "moved.txt" });
      assert(res.status === 200, res.text);
      await tab.close();
      await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/moved.txt"]`);
      await back(page);
      await pick(page, `${OWN}/moved.txt`, "Delete");
      assert((await popup(page)).includes('Delete "moved.txt"?') && read(`${OWN}/moved.txt`) !== null, "Delete asks nothing");
      await answer(page, true);
      await until("the delete", async () => read(`${OWN}/moved.txt`) === null && (await row(page, `${OWN}/moved.txt`).count()) === 0);
    });

    await check("a reload brings the open file back at its scroll, each assistant has a place of its own", async () => {
      await open(page, `${OWN}/main.go`);
      await page.waitForSelector("dc-file-view .cm-content");
      const topLine = () => page.evaluate(() => {
        const { top } = document.querySelector("dc-file-view .cm-scroller").getBoundingClientRect();
        return [...document.querySelectorAll("dc-file-view .cm-line")].find((line) => line.getBoundingClientRect().bottom > top + 2)?.textContent;
      });
      await page.$eval("dc-file-view .cm-scroller", (el) => { el.scrollTop = 1500; });
      await sleep(500);
      const was = await topLine();
      for (let i = 0; i < 2; i += 1) {
        await page.reload({ waitUntil: "domcontentloaded" });
        await openAside(page);
        await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/main.go"] .cm-content`, { state: "visible" });
        await until(`the line ${was}`, async () => (await topLine()) === was);
        await sleep(400);
      }
      await page.goto(`${BASE}/assistants/${other}`, { waitUntil: "domcontentloaded" });
      await openAside(page);
      assert(await page.locator("[data-assistant-projects-tab].active").count() === 1, "the other assistant opens on Files");
      await openTab(page, home);
      await back(page);
    });

    await check("the tab and a file lead into the editor", async () => {
      await open(page, `${OWN}/docs/plan.md`);
      await page.tap("[data-file-head] [data-file-editor]");
      await page.waitForSelector(`.editor-tab.active[data-path="${OWN}/docs/plan.md"]`);
      await openTab(page, home);
      await back(page);
      await page.tap("[data-files-editor]");
      await page.waitForURL(`${home}/editor`);
    });

    await check("the strip holds four tabs with counts at every width, the desktop walks by keys and asks before a link", async () => {
      const desk = await L.newDesktop(browser);
      const dp = await desk.newPage();
      L.wirePage(dp, bag);
      await L.login(dp);
      await dp.setViewportSize({ width: 1440, height: 900 });
      await dp.goto(home, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(dp);
      await dp.click("[data-assistant-files-tab]");
      await row(dp, `${OWN}/doc.md`).waitFor();
      await dp.$$eval(".dc-aside-tabs .dc-steer-badge", (all) => all.forEach((badge) => { badge.classList.remove("d-none"); badge.textContent = "12"; }));
      for (const width of [500, 420, 380, 340, 300, 260, 220, 200]) {
        await dp.evaluate((px) => document.querySelector(".dc-app").style.setProperty("--dc-aside-w", `${px}px`), width);
        await sleep(80);
        const bad = await strip(dp);
        assert(bad.length === 0, `at ${width}px ${bad.join(", ")}`);
        const loose = await fits(dp);
        assert(loose.length === 0, `at ${width}px ${loose.join(", ")}`);
      }
      await dp.evaluate(() => document.querySelector(".dc-app").style.removeProperty("--dc-aside-w"));
      for (const name of ["sent", "main"]) {
        await dp.fill(FILTER, "");
        await dp.click(FILTER);
        await dp.keyboard.type(name);
        await until("the hit", async () => /^[^,]+$/.test(await paths(dp)) && String(await paths(dp)).includes(`/${name}.`));
        await dp.keyboard.press("ArrowDown");
        await dp.keyboard.press("ArrowLeft");
        await until("the fold", async () => (await paths(dp)).length === 0);
        await dp.keyboard.press("ArrowRight");
        await dp.keyboard.press("ArrowDown");
        await dp.keyboard.press("Enter");
        await dp.waitForSelector("dc-file-view .cm-content");
        for (const editing of [false, true]) {
          if (editing) {
            await dp.click("[data-file-edit]");
            await dp.waitForSelector("[data-file-cancel]", { state: "visible" });
          }
          for (const width of [420, 380, 362, 346, 330, 314, 297, 277, 257, 217, 200]) {
            await dp.evaluate((px) => document.querySelector(".dc-app").style.setProperty("--dc-aside-w", `${px}px`), width);
            await sleep(80);
            const loose = await fits(dp);
            assert(loose.length === 0, `${name}${editing ? " edited" : ""} at ${width}px: ${loose.join(", ")}`);
          }
        }
        await dp.evaluate(() => document.querySelector(".dc-app").style.removeProperty("--dc-aside-w"));
        if (name === "sent") {
          await dp.click("[data-file-cancel]");
          await dp.click("[data-file-back]");
          await dp.waitForSelector("[data-files-head]", { state: "visible" });
        }
      }
      await dp.click("[data-file-cancel]");
      await dp.click("[data-file-back]");
      await dp.waitForSelector("[data-files-head]", { state: "visible" });
      await dp.keyboard.press("Enter");
      await dp.waitForSelector("dc-file-view .cm-content");
      assert(await dp.evaluate(() => document.activeElement.hasAttribute("data-file-back")), "the focus is not on Back");
      await dp.keyboard.press("Enter");
      await dp.waitForSelector("[data-files-head]", { state: "visible" });
      for (const show of [() => dp.keyboard.press("ContextMenu"), () => row(dp, `${OWN}/main.go`).click({ button: "right" })]) {
        await show();
        await dp.waitForSelector(".dc-context-menu");
        const items = await dp.$$eval(".dc-context-menu .dropdown-item", (all) => all.map((each) => each.innerText.trim()));
        assert(items.join() === "Open,Open in the editor,Download,Rename,Delete", `the menu holds ${items}`);
        await dp.keyboard.press("Escape");
        await dp.waitForSelector(".dc-context-menu", { state: "detached" });
      }
      await row(dp, `${OWN}/main.go`).click();
      await dp.waitForSelector("dc-file-view .cm-content");
      await dp.click("[data-file-edit]");
      await dp.keyboard.type("UNSAVED");
      const asked = [];
      dp.on("dialog", (dialog) => { asked.push(dialog.message()); void dialog.dismiss().catch(() => {}); });
      await dp.click('.dc-rail a[href="/projects"]');
      await sleep(500);
      assert(asked.length === 1 && dp.url() === home, `asked ${asked.length} times at ${dp.url()}`);
      await dp.click("[data-file-cancel]");
      await popup(dp);
      await dp.click(".swal2-confirm");
      await dp.waitForSelector("[data-file-back]", { state: "visible" });
      assert(!read(`${OWN}/main.go`).includes("UNSAVED"), "the discarded text was written");
      await desk.close();
    });

    await check("in an editor tab the sheet holds the tab, names a slow file, and closing asks for unsaved text", async () => {
      const name = `aft-${TAG}`;
      await L.createProject(page, name);
      try {
        await page.goto(`${BASE}/projects/${name}/editor`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector("dc-editor[ready], [data-editor-tree]", { state: "attached" });
        await sleep(800);
        await page.evaluate(([assistant, dir]) => localStorage.setItem(`dc-assistant-aside:${assistant}`, JSON.stringify({ tab: "files", files: { list: { folded: [dir] } } })), [id, `${OWN}/bulk`]);
        await page.keyboard.press("Control+i");
        await page.locator(`[data-editor-sheet] [data-assistant-instance="${id}"], [data-editor-sheet] .dropdown-item:has-text("hello")`).first().tap();
        const item = page.locator(".dropdown-item:visible", { hasText: /^\s*Open\s*$/ }).first();
        await item.waitFor({ timeout: 3000 }).then(() => item.tap()).catch(() => {});
        await page.tap(".editor-assistant-box [data-assistant-watching-button]");
        await page.tap("[data-editor-sheet] [data-assistant-files-tab]");
        await row(page, `${OWN}/main.go`).waitFor();
        assert(!(await paths(page)).some((rel) => rel.includes("/bulk/")), "the kept fold is gone");
        await folder(page, `${OWN}/bulk`).tap();
        await namedFarDown(page);
        await open(page, `${OWN}/main.go`);
        await page.waitForSelector("dc-file-view .cm-content");
        assert(await page.evaluate(() => {
          const sheet = document.querySelector("[data-editor-sheet-body]");
          const text = document.querySelector("dc-file-view .cm-scroller");
          return sheet.scrollHeight <= sheet.clientHeight + 1 && text.scrollHeight > text.clientHeight;
        }), "the sheet scrolls instead of the text");
        await page.tap("[data-file-edit]");
        await page.keyboard.type("SHEET ");
        await page.keyboard.press("Escape");
        await page.tap("[data-editor-sheet-close]");
        await page.tap(".editor-assistant-box [data-assistant-watching-button]");
        await until("the text", async () => (await code(page)).includes("SHEET"));
        await page.tap("[data-editor-sheet-close]");
        await page.locator(".editor-tab.active :is([data-editor-tab-close], .editor-tab-close)").first().tap();
        assert((await popup(page)).includes('Discard changes in "main.go"?'), "closing the tab asks nothing");
        await answer(page, true);
        await until("the closed tab", async () => (await page.locator(".editor-assistant-box dc-assistant").count()) === 0);
      } finally {
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
        await L.deleteProject(page, name);
      }
    });

    await check("a guest reads, filters and downloads live, and writes nothing", async () => {
      const res = await act(page, "/settings/sharing/new", { name: `files-${TAG}`, assistant: id, amount: "1", unit: "hours" });
      const link = (res.text.match(/value="[^"]*(\/share\/[^"]+)"/) || [])[1];
      assert(link, `no link: ${res.status}`);
      const guestCtx = await L.newMobile(browser);
      const guest = await guestCtx.newPage();
      guest.setDefaultTimeout(10000);
      L.wirePage(guest, bag);
      const base = `${BASE}${link}/assistants/${id}`;
      await openTab(guest, base);
      await row(guest, `${OWN}/shot.png`).waitFor();
      assert((await tree(guest))[0].startsWith(`${OWN}/ `) && !(await paths(guest)).some((rel) => /^(CLAUDE\.md|AGENTS\.md|cockpit)$/.test(rel)), "a file of the cockpit shows");
      await folder(guest, `${OWN}/bulk`).tap();
      await until("the fold", async () => !(await paths(guest)).some((rel) => rel.includes("/bulk/")));
      await folder(guest, `${OWN}/bulk`).tap();
      assert(await guest.locator("[data-files-editor]").count() === 0, "a way into the editor");
      await L.longPress(guest, row(guest, `${OWN}/main.go`));
      const items = await guest.$$eval(".dc-context-menu .dropdown-item", (all) => all.map((each) => each.innerText.trim()));
      assert(items.join() === "Open,Download", `the menu holds ${items}`);
      await guest.keyboard.press("Escape");
      await open(guest, `${OWN}/doc.md`);
      assert(await guest.locator("[data-file-edit], [data-file-save], [data-file-editor], dc-file-view [data-file-menu]").count() === 0, "a control that writes");
      fs.appendFileSync(path.join(ws, OWN, "doc.md"), "\nLIVEWORD\n");
      await until("the live text", async () => (await guest.textContent("[data-file-markdown]")).includes("LIVEWORD"));
      const got = guest.waitForEvent("download");
      await guest.tap("[data-file-download]");
      assert((await got).suggestedFilename() === "doc.md", "the wrong download");
      await back(guest);
      await namedFarDown(guest);
      await guest.fill(FILTER, "main");
      await until("the filter", async () => (await paths(guest)).length === 1);
      const ask = async (method, url) => (await guest.request.fetch(url, { method, maxRedirects: 0, headers: { "X-CSRF-Token": await guest.getAttribute('meta[name="csrf-token"]', "content") }, ...(method === "POST" ? { form: { path: `${OWN}/main.go`, content: "x", newName: "x" } } : {}) })).status();
      fs.writeFileSync(path.join(ws, "CLAUDE.md.4242.tmp"), "memory");
      for (const rel of ["CLAUDE.md", "AGENTS.md", "cockpit", "claude.md", "CLAUDE.md.4242.tmp", `${OWN}/../CLAUDE.md`]) {
        for (const route of ["files/view?path=", "files/raw/", "media/"]) {
          assert(await ask("GET", `${base}/${route}${encodeURIComponent(rel)}`) === 404, `${route}${rel} opens`);
        }
      }
      for (const [method, url] of [["GET", `${base}/editor`], ["GET", `${base}/editor/list`], ["POST", `${base}/editor/create`], ["POST", `${base}/editor/upload`], ["GET", `${BASE}${link}/assistants/${other}/files`]]) {
        assert(await ask(method, url) === 404, `${method} ${url.replace(BASE + link, "")} opens`);
      }
      for (const route of ["user-upload", "editor/file", "editor/rename", "editor/delete"]) assert(await ask("POST", `${base}/${route}`) === 403, `${route} without Write goes in`);
      assert(!read(`${OWN}/main.go`).startsWith("x"), "a guest wrote");
      await guestCtx.close();
    });
  } finally {
    page.on("dialog", (dialog) => void dialog.accept().catch(() => {}));
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const one of made) await act(page, `/assistants/${one}`, { form: "delete" }).catch(() => {});
    await ctx.close();
  }
}

L.runFeature("assistant-files-tab", feature);
