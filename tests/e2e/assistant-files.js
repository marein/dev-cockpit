const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The files of an assistant and of a global trigger in the editor
// (GET /assistants/:id/editor and /triggers/:id/editor, editorRoot,
// @dc/editor-root), chromium.
//
// Instance of assistant.js (tests/e2e/fakes first on PATH, a scratch HOME) with
// its state directory mounted, the runner writes there as the assistant would:
//
//   -v <state-dir>/assistant/instances:/instances -e INSTANCES=/instances
//   -v <state-dir>/assistant/triggers:/triggers -e TRIGGERS=/triggers

const INSTANCES = process.env.INSTANCES || "/instances";
const TRIGGERS = process.env.TRIGGERS || "/triggers";
const PROJECT_WORDS = /\/(git\/(?!prompt)|forge|comments|terminals|docker(?!\/links)|lsp)\b/;

async function act(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams({ ...values, csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

const row = (page, rel) => page.locator(`.editor-item[data-path="${rel}"]`);
const text = (page) => page.$$eval(".cm-line", (lines) => lines.map((line) => line.textContent).join("\n"));
const shownItems = (page) => page.$$eval(".dropdown-item", (items) => items.filter((item) => item.offsetParent).map((item) => item.innerText.trim().split("\n")[0]));
const tabs = (page) => page.$$eval(".editor-tab", (all) => all.map((tab) => tab.dataset.path));

async function openFiles(page, id, query = "", area = "assistants") {
  await page.goto(`${BASE}/${area}/${id}/editor${query}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("[data-editor-tree] :is(.editor-item, [data-editor-bare-note])", { state: "attached", timeout: 15000 });
}

async function drawer(page) {
  if (await page.evaluate(() => document.querySelector("dc-editor").classList.contains("editor-drawer-open"))) return;
  await page.tap("[data-editor-drawer-toggle]");
  await sleep(250);
}

// Every file action rebuilds the tree, a row held across it is detached.
async function menuOf(page, rel) {
  await drawer(page);
  for (let i = 0; ; i += 1) {
    try {
      await row(page, rel).evaluate((el) => el.scrollIntoView({ block: "center" }), null, { timeout: 3000 });
      await L.longPress(page, row(page, rel));
      return;
    } catch (err) {
      if (i > 2) throw err;
      await sleep(400);
    }
  }
}

async function pick(page, label) {
  const item = page.locator(".dropdown-item:visible", { hasText: new RegExp(`^\\s*${label}`) }).last();
  await item.tap();
  await sleep(300);
  if (await item.isVisible().catch(() => false)) await item.tap().catch(() => {});
}

async function answer(page, value) {
  await page.waitForSelector(".swal2-input:focus", { state: "visible", timeout: 5000 });
  await page.fill(".swal2-input", value);
  await page.tap(".swal2-confirm");
}

const until = async (what, test) => {
  for (let i = 0; i < 60; i += 1) {
    if (await test()) return;
    await sleep(150);
  }
  throw new Error(`waited in vain for ${what}`);
};

async function feature({ browser, run: check, bag }) {
  const ctx = await L.newMobile(browser);
  const page = await ctx.newPage();
  page.setDefaultTimeout(10000);
  L.wirePage(page, bag);
  const project = [];
  page.on("request", (req) => {
    const at = req.url().replace(BASE, "");
    if (/^\/(projects|assistants|triggers)\/[^/]+\//.test(at) && PROJECT_WORDS.test(at)) project.push(at);
  });
  await L.login(page);
  await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
  const made = [];
  const triggers = [];
  const make = async () => {
    const res = await act(page, "/assistants/new", { form: "new", coder: "claude" });
    assert(res.status === 200 && res.body.id, `no assistant: ${JSON.stringify(res)}`);
    made.push(res.body.id);
    return res.body.id;
  };
  const id = await make();
  const other = await make();
  const ws = path.join(INSTANCES, id, "workspace");
  const own = path.join(ws, "assistant-files");
  const write = (rel, content) => {
    fs.mkdirSync(path.dirname(path.join(own, rel)), { recursive: true });
    fs.writeFileSync(path.join(own, rel), content);
  };
  const read = (rel) => (fs.existsSync(path.join(own, rel)) ? fs.readFileSync(path.join(own, rel), "utf8") : null);
  const generated = () => ["CLAUDE.md", "AGENTS.md", "cockpit"].map((name) => fs.readFileSync(path.join(ws, name), "utf8")).join("\0");

  try {
    await check("the folder in the head opens the files, empty until the first one", async () => {
      await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.tap("[data-assistant-files]");
      await page.waitForSelector("[data-editor-tree] [data-editor-bare-note]", { state: "visible", timeout: 15000 });
      assert(page.url().endsWith(`/assistants/${id}/editor`), page.url());
      assert(await page.isVisible('.dc-tabbar-btn.active[data-ctx-area="assistants"]'), "the Assistants tab is not active");
      assert((await page.textContent("[data-editor-workspace-name]")).trim() === "New assistant", "the head does not name it");
      write("live.txt", "one\n");
      await row(page, "assistant-files/live.txt").waitFor({ state: "visible", timeout: 12000 });
      await until("the empty note to go", async () => (await page.locator("[data-editor-bare-note]").count()) === 0);
    });

    // The first turn writes the three generated files.
    await act(page, `/assistants/${id}`, { form: "message", message: "hello" });
    await until("the first turn", () => fs.existsSync(path.join(ws, "cockpit")));

    await check("the arrow leads back and the sheet marks the assistant", async () => {
      await row(page, "assistant-files/live.txt").tap();
      await page.waitForSelector(".editor-tab.active");
      await page.tap('.dc-tabbar [data-ctx-area="assistants"]');
      await page.waitForSelector(`[data-assistant-instance="${id}"].active`, { state: "visible", timeout: 8000 });
      await page.locator(`[data-assistant-instance="${id}"] [data-assistant-menu]`).last().tap();
      await page.waitForSelector(".dropdown-item:visible");
      assert((await shownItems(page)).includes("Files"), `the row's menu: ${await shownItems(page)}`);
      await openFiles(page, id);
      await page.tap("[data-editor-back]");
      await page.waitForURL(`${BASE}/assistants/${id}`);
      await page.waitForSelector("dc-assistant[ready]");
    });

    await check("a clean tab follows the assistant, unsaved text stays beside the disk", async () => {
      await openFiles(page, id, "?file=assistant-files/live.txt");
      await page.waitForSelector(".cm-content", { state: "visible" });
      write("live.txt", "one\ntwo by the assistant\n");
      await until("the tab to follow", async () => (await text(page)).includes("two by the assistant"));
      await page.locator(".cm-line").first().tap();
      await page.keyboard.press("End");
      await page.keyboard.type(" MINE");
      write("live.txt", "theirs\n");
      await page.waitForSelector('.editor-tab.active[data-disk-state="stale"]', { timeout: 12000 });
      assert((await text(page)).includes("MINE"), "the buffer lost its text");
      assert(read("live.txt") === "theirs\n", `the disk holds ${read("live.txt")}`);
      await page.tap("[data-editor-save]");
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      assert((await page.textContent(".swal2-popup")).includes("the assistant, a coder or a guest"), "the question names the wrong writers");
      await L.confirmSwal(page);
      await until("the disk's text", async () => (await text(page)).startsWith("theirs"));
    });

    await check("the tree's menu makes, renames, copies, extracts, uploads, downloads and deletes", async () => {
      write("pack/a.txt", "a");
      await menuOf(page, "assistant-files");
      await pick(page, "New folder");
      await answer(page, "box");
      await until("the folder", () => fs.existsSync(path.join(own, "box")));
      await row(page, "assistant-files/box").waitFor({ state: "attached" });
      await menuOf(page, "assistant-files/box");
      await pick(page, "New file");
      await answer(page, "list.md");
      await until("the file", () => read("box/list.md") === "");
      await page.waitForSelector('.editor-tab.active[data-path="assistant-files/box/list.md"]');
      await page.locator("[data-editor-backdrop]").tap({ position: { x: 370, y: 400 } });
      await page.locator(".cm-content").tap();
      await page.keyboard.type("# List");
      await until("the autosave", () => read("box/list.md") === "# List");
      await drawer(page);
      await sleep(400);
      await row(page, "assistant-files/box").tap();
      await menuOf(page, "assistant-files/box/list.md");
      await pick(page, "Rename");
      await answer(page, "todo.md");
      await until("the new name", () => read("box/todo.md") === "# List" && read("box/list.md") === null);
      await menuOf(page, "assistant-files/live.txt");
      await pick(page, "Copy file");
      await menuOf(page, "assistant-files/box");
      await pick(page, "Paste");
      await until("the copy", () => read("box/live.txt") === "theirs\n");
      await row(page, "assistant-files/box/live.txt").waitFor({ state: "attached" });
      await menuOf(page, "assistant-files/box");
      const chooser = page.waitForEvent("filechooser");
      await pick(page, "Upload files");
      await (await chooser).setFiles({ name: "sent.txt", mimeType: "text/plain", buffer: Buffer.from("sent") });
      await L.confirmSwal(page);
      await until("the upload", () => read("box/sent.txt") === "sent");
      await row(page, "assistant-files/box/sent.txt").waitFor({ state: "attached" });
      await menuOf(page, "assistant-files/box");
      const archive = page.waitForEvent("download");
      await pick(page, "Download as tar.gz");
      const packed = await archive;
      assert(packed.suggestedFilename() === "box.tar.gz", packed.suggestedFilename());
      fs.copyFileSync(await packed.path(), path.join(own, "again.tar.gz"));
      await row(page, "assistant-files/again.tar.gz").waitFor({ state: "attached", timeout: 12000 });
      await menuOf(page, "assistant-files/again.tar.gz");
      await pick(page, "Extract here");
      await until("the unpacked folder", () => read("again/box/sent.txt") === "sent");
      await row(page, "assistant-files/again").waitFor({ state: "attached" });
      await menuOf(page, "assistant-files/again");
      await pick(page, "Delete");
      await L.confirmSwal(page);
      await until("the delete", () => !fs.existsSync(path.join(own, "again")));
    });

    await check("the files the cockpit writes open read only and say why", async () => {
      const before = generated();
      await drawer(page);
      for (const name of ["CLAUDE.md", "AGENTS.md", "cockpit"]) {
        await row(page, name).locator("[data-editor-generated-mark]").waitFor({ state: "visible", timeout: 10000 });
        await menuOf(page, name);
        const items = await shownItems(page);
        assert(!items.includes("Rename") && !items.includes("Delete"), `${name} offers ${items}`);
        await page.keyboard.press("Escape");
        await sleep(200);
      }
      await row(page, "CLAUDE.md").tap();
      await page.waitForSelector("[data-editor-generated-bar]", { state: "visible" });
      assert((await page.textContent("[data-editor-generated-bar]")).includes("cannot be changed here"), "no sentence");
      await page.locator(".cm-content").tap({ position: { x: 60, y: 30 } });
      await page.keyboard.type("XX");
      await sleep(300);
      assert(!(await page.isVisible("[data-editor-save]")), "the typed text can be saved");
      const refused = await act(page, `/assistants/${id}/editor/file`, { path: "CLAUDE.md", content: "mine" });
      assert(refused.status === 403 && refused.body.error.includes("cannot be changed here"), JSON.stringify(refused));
      assert(generated() === before, "a generated file changed");
    });

    await check("Enter in a list of the cockpit's files changes nothing and holds back no other tab", async () => {
      const before = generated();
      for (const name of ["CLAUDE.md", "AGENTS.md"]) {
        const line = fs.readFileSync(path.join(ws, name), "utf8").split("\n").indexOf("- PostgreSQL") + 1;
        assert(line > 0, `${name} holds no list to press Enter in`);
        await openFiles(page, id, `?file=${name}&line=${line}`);
        await page.waitForFunction((at) => document.querySelector("[data-editor-pos]").textContent === at, `${line}:1`);
        await page.locator(".cm-content").focus();
        await page.keyboard.press("End");
        const shown = await text(page);
        for (const key of ["Enter", "Backspace", "Enter"]) await page.keyboard.press(key);
        await sleep(300);
        assert(await text(page) === shown, `${name} took a key`);
        assert(await page.locator(".editor-tab.dirty").count() === 0, `${name} counts as unsaved`);
      }
      write("beside.txt", "beside\n");
      await openFiles(page, id, "?file=assistant-files/beside.txt");
      await page.waitForSelector('.editor-tab.active[data-path="assistant-files/beside.txt"]');
      assert((await tabs(page)).includes("CLAUDE.md") && (await tabs(page)).includes("AGENTS.md"), "the tabs are gone");
      await page.locator(".cm-content").tap({ position: { x: 60, y: 10 } });
      await page.keyboard.type("typed");
      await until("the autosave beside them", () => (read("beside.txt") || "").includes("typed"));
      assert(generated() === before, "a generated file changed");
    });

    const compareFiles = async (left, right) => {
      await menuOf(page, left);
      await pick(page, "Select for compare");
      await menuOf(page, right);
      await pick(page, "Compare with");
    };
    const compared = async () => {
      await page.waitForSelector("[data-editor-compare]", { state: "visible" });
      await page.waitForFunction(() => document.querySelectorAll("[data-editor-merge] .cm-content").length === 2);
    };

    await check("a comparison keeps the cockpit's side read only and saves the other", async () => {
      const before = generated();
      const compare = async (left, right) => {
        await compareFiles(left, right);
        await compared();
      };
      const side = (name) => page.locator("[data-editor-merge] .cm-content").nth(name === "left" ? 0 : 1);
      const type = async (name, value) => {
        await side(name).tap({ position: { x: 30, y: 12 } });
        await page.keyboard.type(value);
        await page.keyboard.press("Enter");
        await sleep(200);
      };
      const locked = (name) => page.locator(`[data-editor-compare-icon="${name}"].ti-lock`).count();
      await compare("CLAUDE.md", "AGENTS.md");
      assert((await page.textContent("[data-editor-generated-bar]")).includes("cannot be changed here") && await page.isVisible("[data-editor-generated-bar]"), "no sentence over the comparison");
      assert(await locked("left") === 1 && await locked("right") === 1, "a side carries no lock");
      await type("left", "ZQZQ");
      await type("right", "ZQZQ");
      for (const name of ["left", "right"]) assert(!(await side(name).innerText()).includes("ZQZQ"), `${name} took the typing`);
      assert(await page.locator('.editor-tab.active.dirty').count() === 0, "the comparison counts as unsaved");
      assert(await page.locator("[data-editor-compare-save]:visible").count() === 0, "a generated side offers Save");

      write("mine.txt", "mine\n");
      await row(page, "assistant-files/mine.txt").waitFor({ state: "attached", timeout: 12000 });
      await compare("CLAUDE.md", "assistant-files/mine.txt");
      assert(await page.isVisible("[data-editor-generated-bar]"), "no sentence over the mixed comparison");
      assert(await locked("left") === 1 && await locked("right") === 0, "the lock stands on the wrong side");
      await type("left", "ZQZQ");
      await side("left").locator(".cm-line", { hasText: /^- PostgreSQL$/ }).tap();
      await page.keyboard.press("End");
      const shown = await side("left").innerText();
      await page.keyboard.press("Enter");
      await sleep(200);
      assert(await side("left").innerText() === shown, "CLAUDE.md took Enter");
      await type("right", "typed");
      assert(!(await side("left").innerText()).includes("ZQZQ"), "CLAUDE.md took the typing");
      await page.keyboard.press("Control+s");
      await until("the ordinary side on the disk", () => (read("mine.txt") || "").includes("typed"));
      await page.waitForSelector('[data-editor-compare-save="right"][disabled]', { state: "attached" });
      assert(await page.locator(".toast.show").count() === 0, "saving the comparison was refused");
      assert(generated() === before, "a generated file changed");
      await openFiles(page, id, "?file=assistant-files/mine.txt");
      await page.waitForSelector('.editor-tab.active[data-path="assistant-files/mine.txt"]');
      assert(!(await page.isVisible("[data-editor-generated-bar]")), "the sentence stands over an ordinary file");
    });

    await check("a comparison opens though the CDN closed a connection, without a reload", async () => {
      const merge = /@codemirror\/merge/;
      let left = 1;
      let asked = 0;
      await page.route(merge, async (route) => {
        asked += 1;
        left -= 1;
        await (left < 0 ? route.continue() : route.abort("connectionclosed")).catch(() => {});
      });
      try {
        await openFiles(page, id, "?file=assistant-files/beside.txt");
        await compareFiles("assistant-files/beside.txt", "assistant-files/live.txt");
        await compared();
        assert(asked === 2 && await page.locator(".toast.show").count() === 0, `asked ${asked} times, and says ${await page.locator(".toast.show").allInnerTexts()}`);

        left = Infinity;
        await openFiles(page, id, "?file=assistant-files/beside.txt");
        await compareFiles("assistant-files/live.txt", "assistant-files/mine.txt");
        await page.waitForSelector(".toast.show", { state: "visible" });
        assert(await page.locator("[data-editor-merge] .cm-content").count() === 0, "a comparison stands without its module");
        left = 0;
        await page.locator('.editor-tab[data-path="assistant-files/beside.txt"]').tap();
        await page.locator('.editor-tab[data-path$="live.txt/assistant-files%2Fmine.txt"]').tap();
        await compared();
      } finally {
        await page.unroute(merge);
      }
    });

    await check("an upload leaves the cockpit's files out and says so", async () => {
      const before = generated();
      const file = (name) => ({ name, mimeType: "text/plain", buffer: Buffer.from(`up ${name}`) });
      const upload = async (files) => {
        await menuOf(page, "CLAUDE.md");
        const chooser = page.waitForEvent("filechooser");
        await pick(page, "Upload files");
        await (await chooser).setFiles(files);
        await page.waitForSelector(".swal2-popup", { state: "visible" });
      };
      await upload([file("CLAUDE.md")]);
      const alone = await page.innerText(".swal2-popup");
      assert(alone.includes("CLAUDE.md cannot be uploaded here") && alone.includes("The cockpit writes") && !alone.includes("replaced"), alone);
      assert(await page.locator(".swal2-popup .btn-danger:visible").count() === 0, "a red button");
      await L.confirmSwal(page);
      await page.waitForSelector(".swal2-popup", { state: "detached" });
      await upload([file("CLAUDE.md"), file("top.txt")]);
      const both = await page.innerText(".swal2-popup");
      assert(both.includes("Upload 1 file") && both.includes("CLAUDE.md will not be uploaded.") && await page.locator("[data-upload-item]").count() === 1, both);
      await L.confirmSwal(page);
      await until("the other file", () => fs.existsSync(path.join(ws, "top.txt")));
      await page.waitForSelector(".swal2-popup", { state: "detached" });
      assert(generated() === before, "an upload reached a generated file");
      await page.locator("[data-editor-backdrop]").tap({ position: { x: 370, y: 400 } });
    });

    await check("search finds a line, a replacement leaves the cockpit's files out", async () => {
      write("a.txt", "assistant needle one\n");
      write("deep/b.txt", "assistant needle two\n");
      const before = generated();
      await page.tap("[data-editor-menu]");
      await page.tap("[data-editor-search-project-item]");
      await page.fill("[data-editor-quickopen-input]", "needle two");
      await page.waitForFunction(() => document.querySelector("[data-editor-quickopen-foot-left]").textContent.startsWith("1 match"));
      await page.locator("[data-editor-quickopen-list] > *").first().tap();
      await page.waitForSelector('.editor-tab.active[data-path="assistant-files/deep/b.txt"]');
      await page.tap("[data-editor-menu]");
      await page.tap("[data-editor-replace-project-item]");
      await page.fill("[data-editor-quickopen-input]", "assistant");
      await page.fill("[data-editor-quickopen-replace]", "helper");
      await page.waitForFunction(() => /2 matches in 2 files/.test(document.querySelector("[data-editor-quickopen-replace-all]").textContent));
      await page.tap("[data-editor-quickopen-replace-all]");
      await sleep(300);
      if (await page.isVisible(".swal2-confirm")) await L.confirmSwal(page);
      await until("the replacement", () => read("a.txt") === "helper needle one\n" && read("deep/b.txt") === "helper needle two\n");
      assert(generated() === before, "the replacement reached a generated file");
      await page.keyboard.press("Escape");
    });

    await check("previews show, no script of a file runs", async () => {
      write("page.html", '<script>window.top.pwned="html"</script>');
      write("pic.svg", '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"><rect width="80" height="40"/><script>window.top.pwned="svg"</script></svg>');
      write("doc.md", '# Doc\n\n![pic](pic.svg)\n\n<script>window.pwned="md"</script><img src="pic.svg" onerror="window.pwned=1" onload="window.pwned=2">\n');
      for (const [rel, sel] of [["doc.md", "h1"], ["pic.svg", "img"]]) {
        await openFiles(page, id, `?file=assistant-files/${rel}`);
        await page.waitForSelector(`.editor-tab.active[data-path="assistant-files/${rel}"]`);
        await page.locator(".editor-tab.active").tap();
        await page.waitForSelector(".dropdown-item:visible");
        await pick(page, "Show preview");
        await page.waitForSelector(`[data-editor-preview-pane] ${sel}`, { state: "visible" });
        await page.waitForFunction(() => [...document.querySelectorAll("[data-editor-preview-pane] img")].every((img) => img.naturalWidth > 0));
        await sleep(300);
        assert((await page.evaluate(() => window.pwned)) === undefined, `a script of ${rel} ran`);
      }
      const probe = await ctx.newPage();
      const got = probe.waitForEvent("download");
      await probe.goto(`${BASE}/assistants/${id}/editor/raw?path=assistant-files/page.html`).catch(() => {});
      assert((await got).suggestedFilename() === "page.html", "the HTML file did not download");
      await probe.close();
    });

    await check("a link opens a file at its line, tabs stay per assistant", async () => {
      write("long.txt", Array.from({ length: 300 }, (_, i) => `row ${i + 1}`).join("\n"));
      await openFiles(page, id, "?file=assistant-files/long.txt&line=200");
      await page.waitForFunction(() => document.querySelector("[data-editor-pos]").textContent === "200:1");
      await openFiles(page, id);
      await until("the tabs", async () => (await tabs(page)).includes("assistant-files/long.txt"));
      await openFiles(page, other);
      await sleep(800);
      assert((await tabs(page)).length === 0, `the other assistant shows ${await tabs(page)}`);
    });

    await check("the desktop splits, and nothing of a project shows or is asked", async () => {
      const desk = await L.newDesktop(browser);
      const dp = await desk.newPage();
      L.wirePage(dp, bag);
      dp.on("request", (req) => {
        const at = req.url().replace(BASE, "");
        if (/^\/(projects|assistants)\/[^/]+\//.test(at) && PROJECT_WORDS.test(at)) project.push(at);
      });
      await L.login(dp);
      await openFiles(dp, id, "?file=assistant-files/a.txt");
      await dp.waitForSelector(".editor-tab.active");
      await row(dp, "assistant-files/live.txt").click();
      await dp.waitForSelector('.editor-tab.active[data-path="assistant-files/live.txt"]');
      await dp.locator(".editor-tab.active").click({ button: "right" });
      await dp.locator(".dropdown-item:visible", { hasText: "Split right" }).click();
      await dp.waitForFunction(() => document.querySelectorAll("[data-editor-group]").length === 2);
      await dp.click("[data-editor-menu]");
      const menu = await shownItems(dp);
      const wanted = ["Open files", "Go to file", "Find in file", "Find in files", "Replace in files", "Go to line", "Editor settings", "Save all", "Keyboard shortcuts"];
      assert(JSON.stringify(menu) === JSON.stringify(wanted), `the menu holds ${menu}`);
      await dp.keyboard.press("Escape");
      for (const key of ["Control+j", "Control+i", "Control+k", "Control+Shift+P", "Control+Shift+G", "Control+Shift+E", "Control+Shift+C", "Control+Shift+D"]) {
        await dp.keyboard.press(key);
        await sleep(80);
        assert(!(await dp.isVisible("[data-editor-sheet]")) && !(await dp.isVisible("[data-editor-commit]")), `${key} opened something`);
      }
      await dp.keyboard.press("Control+o");
      assert((await dp.getAttribute("[data-editor-quickopen-input]", "placeholder")) === "Go to file…", "Ctrl+O does not list files");
      assert(!(await dp.isVisible("[data-editor-quickopen-kinds]")), "the palette offers types");
      await dp.keyboard.press("Escape");
      assert(!(await dp.isVisible("[data-editor-back]")), "the arrow stands beside the tree's");
      await dp.click("[data-editor-drawer-toggle]");
      assert(await dp.isVisible("[data-editor-back]"), "no way back with the tree folded");
      await desk.close();
      assert(project.length === 0, `asked for ${project}`);
    });

    await check("a new name shows, a delete says so and nothing comes back", async () => {
      await openFiles(page, id, "?file=assistant-files/live.txt");
      await page.waitForSelector(".cm-content", { state: "visible" });
      await act(page, `/assistants/${id}`, { form: "rename", name: "Trip planner", title: "Trip planner" });
      await until("the new name", async () => (await page.textContent("[data-editor-workspace-name]")).trim() === "Trip planner");
      const gone = await act(page, `/assistants/${id}`, { form: "delete" });
      assert(gone.status === 200, JSON.stringify(gone));
      await page.waitForSelector("[data-editor-gone]", { state: "visible", timeout: 8000 });
      await page.locator(".cm-line").first().tap();
      await page.keyboard.type("LAST ");
      await page.tap("[data-editor-save]");
      await page.waitForSelector(".toast.show");
      assert((await page.textContent(".toast.show")).includes("There is no such assistant."), await page.textContent(".toast.show"));
      assert((await text(page)).includes("LAST"), "the text is gone");
      await sleep(1500);
      assert(!fs.existsSync(path.join(INSTANCES, id)), "the directory is back");
      const probe = await ctx.newPage();
      const res = await probe.goto(`${BASE}/assistants/${id}/editor`);
      assert(res.status() === 404, `the address answers ${res.status()}`);
      await probe.close();
    });

    await check("a global trigger's files open the same way before its first run, and only as its own", async () => {
      const trigger = async (name) => {
        const res = await act(page, "/triggers", { form: "new", name, event: "cron", spec: "0 5 * * *", timezone: "UTC", task: "Say hello", coder: "claude", model: "cli" });
        assert(res.status === 200 && res.body.id, `no trigger: ${JSON.stringify(res)}`);
        triggers.push(res.body.id);
        return res.body.id;
      };
      const stored = () => page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith("dc-editor-tabs:")).map((key) => key.slice(15)));
      const [first, second] = [await trigger("Nightly"), await trigger("Weekly")];
      const at = (rel) => path.join(TRIGGERS, first, "workspace", rel);
      const holds = (rel) => fs.existsSync(at(rel)) && fs.readFileSync(at(rel), "utf8");

      fs.mkdirSync(path.join(INSTANCES, other, "workspace"), { recursive: true });
      fs.writeFileSync(path.join(INSTANCES, other, "workspace", "own.txt"), "own");
      await openFiles(page, other, "?file=own.txt");
      await until("the assistant's layout", async () => (await stored()).includes(`assistant/${other}`));
      await page.goto(`${BASE}/triggers/${first}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.tap("[data-trigger-back]");
      await page.locator(`[data-global-trigger-row="${first}"]:visible [data-trigger-menu]`).tap();
      await page.waitForSelector(".dropdown-item:visible");
      assert(JSON.stringify(await shownItems(page)) === JSON.stringify(["Open", "Files", "Change", "Pause", "Delete"]), `the row's menu: ${await shownItems(page)}`);
      await page.keyboard.press("Escape");
      await page.goto(`${BASE}/triggers/${first}`, { waitUntil: "domcontentloaded" });
      await page.tap("[data-trigger-files]");
      await page.waitForSelector("[data-editor-tree] [data-editor-bare-note]", { state: "visible", timeout: 15000 });
      assert(page.url().endsWith(`/triggers/${first}/editor`), page.url());
      assert((await page.textContent("[data-editor-bare-note]")).includes("Files the global trigger writes"), "the empty note names somebody else");
      assert((await page.textContent("[data-editor-workspace-name]")).trim() === "Nightly", "the head does not name it");

      await menuOf(page, "trigger-files");
      const chooser = page.waitForEvent("filechooser");
      await pick(page, "Upload files");
      await (await chooser).setFiles({ name: "input.txt", mimeType: "text/plain", buffer: Buffer.from("one\n") });
      await L.confirmSwal(page);
      await until("the upload", () => holds("trigger-files/input.txt") === "one\n");
      await row(page, "trigger-files/input.txt").tap();
      await page.waitForSelector(".cm-content", { state: "visible" });
      fs.writeFileSync(at("trigger-files/input.txt"), "one\nby the trigger\n");
      await until("the tab to follow", async () => (await text(page)).includes("by the trigger"));
      await page.locator(".cm-line").first().tap();
      await page.keyboard.press("End");
      await page.keyboard.type(" MINE");
      fs.writeFileSync(at("trigger-files/input.txt"), "theirs\n");
      await page.waitForSelector('.editor-tab.active[data-disk-state="stale"]', { timeout: 12000 });
      await page.tap("[data-editor-save]");
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      assert((await page.textContent(".swal2-popup")).includes("by the global trigger, an assistant or a coder"), "the question names the wrong writers");
      assert(holds("trigger-files/input.txt") === "theirs\n", "the save went over the trigger's text");
      await L.confirmSwal(page);
      await until("the disk's text", async () => (await text(page)).startsWith("theirs"));

      fs.writeFileSync(path.join(TRIGGERS, second, "workspace/trigger-files/own.txt"), "own");
      await openFiles(page, second, "?file=trigger-files/own.txt", "triggers");
      await until("the other's layout", async () => (await stored()).includes(`trigger/${second}`));
      assert((await tabs(page)).join() === "trigger-files/own.txt", `the other trigger shows ${await tabs(page)}`);
      for (const wrong of [`/triggers/${other}`, `/assistants/${first}`, `/projects/${first}`]) {
        const status = await page.evaluate(async (url) => (await fetch(url)).status, `${wrong}/editor/list`);
        assert(status === 404, `${wrong} answers ${status}`);
      }

      await openFiles(page, first, "", "triggers");
      await page.waitForSelector('.editor-tab.active[data-path="trigger-files/input.txt"]');
      await act(page, "/triggers", { form: "edit", id: first, name: "Every night" });
      await until("the new name", async () => (await page.textContent("[data-editor-workspace-name]")).trim() === "Every night" && (await page.title()).includes("Every night"));
      await page.tap("[data-editor-back]");
      await page.waitForURL(`${BASE}/triggers/${first}`);
      await openFiles(page, first, "", "triggers");
      await page.waitForSelector(".cm-content", { state: "visible" });
      await act(page, "/triggers", { form: "remove", id: first });
      await page.waitForSelector("[data-editor-gone]", { state: "visible", timeout: 8000 });
      assert((await page.textContent("[data-editor-gone]")).includes("This global trigger and its files were deleted."), "the notice names somebody else");
      await page.locator(".cm-line").first().tap();
      await page.keyboard.type("LAST ");
      await page.tap("[data-editor-save]");
      await page.waitForSelector(".toast.show", { hasText: "There is no such global trigger." });
      assert((await text(page)).includes("LAST") && !fs.existsSync(path.join(TRIGGERS, first)), "the text is gone or the directory is back");

      const leave = (dialog) => void dialog.accept().catch(() => {});
      page.on("dialog", leave);
      await page.goto(`${BASE}/triggers/${second}`, { waitUntil: "domcontentloaded" });
      page.off("dialog", leave);
      await until("the deleted trigger's layout to go", async () => !(await stored()).includes(`trigger/${first}`));
      assert((await stored()).includes(`trigger/${second}`) && (await stored()).includes(`assistant/${other}`), `kept ${await stored()}`);
      await page.goto(`${BASE}/assistants/${other}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]");
      await until("the deleted assistant's layout to go", async () => !(await stored()).includes(`assistant/${id}`));
      assert((await stored()).includes(`trigger/${second}`), "the assistants' list took the trigger's layout");

      const third = await trigger("Monthly");
      await openFiles(page, third, "", "triggers");
      await page.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
      await page.locator('dc-ctx-sheet button[data-ctx-area="triggers"]').tap();
      await page.waitForSelector(`[data-global-trigger-row="${third}"].active`, { state: "visible", timeout: 8000 });
      assert((await page.locator("[data-global-trigger-row].active:visible").count()) === 1, "the sheet marks another trigger too");
      await page.locator(`[data-global-trigger-row="${third}"]:visible [data-trigger-menu]`).tap();
      await pick(page, "Delete");
      await L.confirmSwal(page);
      await page.waitForURL(`${BASE}/triggers/${second}`, { timeout: 8000 });
      await page.waitForSelector("dc-ctx-sheet", { state: "hidden" });
      assert((await page.locator("[data-editor-tree]").count()) === 0, "the editor of the deleted trigger stands");
      assert(project.length === 0, `asked for ${project}`);
    });
  } finally {
    page.on("dialog", (dialog) => void dialog.accept().catch(() => {}));
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const one of triggers) await act(page, "/triggers", { form: "remove", id: one }).catch(() => {});
    for (const one of made) await act(page, `/assistants/${one}`, { form: "delete" }).catch(() => {});
    await ctx.close();
  }
}

L.runFeature("assistant-files", feature);
