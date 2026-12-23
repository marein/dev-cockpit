const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The Files tab of a guest whose link grants Write (POST
// /share/<token>/assistants/<id>/editor/file, /rename and /delete), chromium,
// the owner on a desktop, one link with Write on a phone and one on a desktop,
// one without on a phone.
// Instance of assistant-files.js.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const OWN = "assistant-files";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const DESKTOP = { viewport: { width: 1360, height: 900 } };
const DENIED = "The link does not let you write to this assistant.";
const ENDED = "This assistant is no longer shared. Nothing was changed.";
const RUNS = 'localStorage.setItem("ran","1")';

const post = (page, url, fields) => page.evaluate(async ({ url, fields }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(fields) });
  return { status: res.status, text: await res.text() };
}, { url, fields });

async function until(what, holds, ms = 9000) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await holds()) return;
    await sleep(80);
  }
  throw new Error(`waited in vain for ${what}`);
}

const row = (p, rel) => p.locator(`[data-assistant-listed-file="${rel}"]`);
const code = (p) => p.$eval("dc-file-view .cm-content", (el) => el.innerText);
const head = (p) => p.$$eval("[data-file-head] :is(button, a)", (all) => all.filter((el) => el.getClientRects().length).map((el) => el.title).join());
const popup = async (p) => { await p.waitForSelector(".swal2-popup", { state: "visible" }); await sleep(250); return p.innerText(".swal2-popup"); };
const answer = async (p, yes) => { await p.click(yes ? ".swal2-confirm" : ".swal2-cancel"); await p.waitForSelector(".swal2-popup", { state: "detached" }); };
const says = (p, words) => p.locator(".toast.show", { hasText: words }).first().waitFor();

async function openTab(p, url) {
  await p.goto(url, { waitUntil: "domcontentloaded" });
  await p.waitForSelector("dc-assistant[ready], dc-share-chat");
  await L.dismissUpdate(p);
  if (p.viewportSize().width < 1200) {
    await p.click("[data-assistant-watching-button]");
    await p.waitForSelector("#assistant-aside.show");
    await sleep(350);
  }
  await p.click("[data-assistant-files-tab]");
  await p.waitForSelector("[data-assistant-files-list] :is([data-assistant-listed-file], dc-file-view)");
}

async function open(p, rel) {
  if (await p.locator("[data-file-back]").isVisible()) await back(p);
  await row(p, rel).locator("[data-file-open]").click();
  await p.waitForSelector(`dc-file-view[data-file-path="${rel}"]`, { state: "visible" });
  await sleep(300);
}

const back = async (p) => { await p.click("[data-file-back]"); await p.waitForSelector("[data-files-head]", { state: "visible" }); };

async function type(p, words) {
  if (await p.locator("[data-file-edit]").isVisible()) await p.click("[data-file-edit]");
  await p.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
  await p.locator("dc-file-view .cm-line").first().click();
  await p.keyboard.type(words);
}

const save = async (p) => { await p.click("[data-file-save]"); await p.waitForSelector("[data-file-back]", { state: "visible" }); };

async function menuOf(p, rel) {
  if (rel) await L.longPress(p, row(p, rel));
  else await p.click("[data-file-menu]");
  await p.waitForSelector(".dc-context-menu .dropdown-item");
  return (await p.$$eval(".dc-context-menu .dropdown-item", (all) => all.map((el) => el.innerText.trim()))).join();
}

const pick = (p, label) => p.locator(".dc-context-menu .dropdown-item", { hasText: label }).click();

async function rename(p, name) {
  await pick(p, "Rename");
  await popup(p);
  await p.fill(".swal2-popup input", name);
  await p.keyboard.press("Enter");
  await p.waitForSelector(".swal2-popup", { state: "detached" });
}

L.runFeature("assistant-share-edit", async ({ browser, page, run, bag }) => {
  const made = [];
  const links = [];
  const make = async (title) => {
    const id = JSON.parse((await post(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
    made.push(id);
    await post(page, `/assistants/${id}`, { form: "rename", title });
    return id;
  };
  const id = await make(`Files ${TAG}`);
  const other = await make(`Other ${TAG}`);
  const ws = path.join(INSTANCES, id, "workspace");
  const read = (rel) => { try { return fs.readFileSync(path.join(ws, rel), "utf8"); } catch { return null; } };
  const write = (rel, text) => { fs.mkdirSync(path.dirname(path.join(ws, rel)), { recursive: true }); fs.writeFileSync(path.join(ws, rel), text); };
  const rows = () => page.evaluate(async () => {
    const doc = new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html");
    return [...doc.querySelectorAll("[data-share-row]")].map((el) => el.dataset.shareRow);
  });
  const link = async (name, writes) => {
    const before = await rows();
    const res = await post(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["assistant", id], ["assistant", other], ...(writes ? [["grant:write", id]] : [])]);
    const at = res.text.match(/\/share\/[\w-]+/)?.[0];
    assert(at, `making ${name} answered ${res.status}`);
    const it = { id: (await rows()).find((one) => !before.includes(one)), base: `${at}/assistants/${id}`, at };
    links.push(it);
    return it;
  };
  const guest = async (it, shape = PHONE) => {
    const p = await (await browser.newContext({ ignoreHTTPSErrors: true, ...shape })).newPage();
    p.setDefaultTimeout(10000);
    L.wirePage(p, bag);
    await openTab(p, `${BASE}${it.base}`);
    return p;
  };

  try {
    write(`${OWN}/plan.txt`, "one\ntwo\n");
    write(`${OWN}/keep.txt`, "keep\n");
    write("user-upload/owners.txt", "the owner's\n");
    for (const name of ["note.md", "pic.svg", "page.html"]) write(`${OWN}/${name}`, "x\n");
    const anna = await link("Anna", true);
    const bert = await link("Bert", true);
    const carl = await link("Carl", false);
    const a = await guest(anna);
    const b = await guest(bert, DESKTOP);
    const c = await guest(carl);
    await openTab(page, `${BASE}/assistants/${id}`);

    await run("the controls follow the grant, the editor stays the owner's", async () => {
      assert(await menuOf(a, `${OWN}/plan.txt`) === "Open,Download,Rename,Delete", "the row menu with Write");
      await a.keyboard.press("Escape");
      assert(await menuOf(c, `${OWN}/plan.txt`) === "Open,Download", "the row menu without Write");
      await c.keyboard.press("Escape");
      for (const p of [a, b, c, page]) await open(p, `${OWN}/plan.txt`);
      assert(await head(a) === "Back to the files,Edit,More actions" && await head(b) === await head(a), `with Write: ${await head(a)}`);
      assert(await head(c) === "Back to the files,Download", `without Write: ${await head(c)}`);
      assert(await a.locator("[data-files-editor], [data-file-editor]").count() === 0, "a way into the editor");
      assert(await menuOf(a) === "Download,Rename,Delete", "the menu of the open file");
      await a.keyboard.press("Escape");
    });

    await run("a save shows for the owner and every guest without a reload, and the other way round", async () => {
      await type(a, " ANNA");
      await save(a);
      assert(read(`${OWN}/plan.txt`) === "one ANNA\ntwo\n", read(`${OWN}/plan.txt`));
      for (const p of [page, b, c]) await until("Anna's text", async () => (await code(p)).includes("ANNA"));
      await type(page, " OWNER");
      await save(page);
      for (const p of [a, b, c]) await until("the owner's text", async () => (await code(p)).includes("OWNER"));
      await open(a, "user-upload/owners.txt");
      await type(a, " ANNA");
      await save(a);
      assert(read("user-upload/owners.txt") === "the owner's ANNA\n", "the owner's upload took no edit");
    });

    await run("a save never lands on what the owner or another guest wrote meanwhile", async () => {
      for (const p of [a, b]) await open(p, `${OWN}/plan.txt`);
      await type(a, " MINE");
      await type(page, " NEWER");
      await save(page);
      await a.waitForSelector("[data-file-notice]", { state: "visible" });
      await a.click("[data-file-save]");
      assert((await popup(a)).includes("by the assistant, a coder, the owner or another guest"), "the question names the wrong writers");
      await answer(a, false);
      assert((await code(a)).includes("MINE") && !read(`${OWN}/plan.txt`).includes("MINE"), "Cancel changed something");
      await a.click("[data-file-save]");
      await popup(a);
      await answer(a, true);
      await until("the text on disk", async () => (await code(a)).includes("NEWER") && !(await code(a)).includes("MINE"));
      await type(a, " ONE");
      await type(b, " TWO");
      await Promise.all([a.click("[data-file-save]"), b.click("[data-file-save]")]);
      await until("one question", async () => (await a.locator(".swal2-popup").count()) + (await b.locator(".swal2-popup").count()) === 1);
      const text = read(`${OWN}/plan.txt`);
      assert(text.includes("ONE") !== text.includes("TWO"), `both saves landed: ${text}`);
      const late = await a.locator(".swal2-popup").count() ? a : b;
      await sleep(250);
      await answer(late, true);
      await until("the other's text", async () => (await code(late)).trim() === text.trim());
      await late.click("[data-file-cancel]");
    });

    await run("a deleted file stays deleted, the guest reads where the text can go and keeps it", async () => {
      await open(a, `${OWN}/plan.txt`);
      await type(a, " LATE");
      fs.unlinkSync(path.join(ws, OWN, "plan.txt"));
      await a.locator("[data-file-notice]", { hasText: "moved or deleted" }).waitFor();
      for (let i = 0; i < 2; i += 1) {
        await a.click("[data-file-save]");
        const words = await popup(a);
        assert(words.includes("no longer exists") && words.includes("send it with a message") && !words.includes("Create again"), words);
        assert(!(await a.locator(".swal2-cancel").isVisible()), "a question where nothing can be picked");
        await answer(a, true);
        assert(read(`${OWN}/plan.txt`) === null && (await code(a)).includes("LATE") && await a.isEnabled("[data-file-save]"), "the file is back or the text is gone");
      }
      write(`${OWN}/plan.txt`, "anew\n");
      await a.click("[data-file-save]");
      assert((await popup(a)).includes("changed on disk"), "no question about the new file");
      await answer(a, true);
      await until("the new text", async () => (await code(a)).trim() === "anew");
      await a.click("[data-file-cancel]");
      await a.waitForSelector("[data-file-back]", { state: "visible" });
    });

    await run("the owner still makes a deleted file again", async () => {
      write(`${OWN}/again.txt`, "again\n");
      await row(page, `${OWN}/again.txt`).waitFor({ state: "attached" });
      await open(page, `${OWN}/again.txt`);
      await type(page, " OWNER");
      fs.unlinkSync(path.join(ws, OWN, "again.txt"));
      await page.locator("[data-file-notice]", { hasText: "moved or deleted" }).waitFor();
      await page.click("[data-file-save]");
      assert((await popup(page)).includes("Create again"), "the owner lost the offer");
      await answer(page, true);
      await until("the file", () => (read(`${OWN}/again.txt`) || "").includes("OWNER"));
      await page.waitForSelector("[data-file-back]", { state: "visible" });
    });

    await run("rename and delete reach everybody, the cockpit's and the coders' names stay out", async () => {
      await open(page, `${OWN}/plan.txt`);
      await menuOf(a);
      await rename(a, "plan-2.txt");
      for (const p of [a, page]) await p.waitForSelector(`dc-file-view[data-file-path="${OWN}/plan-2.txt"]`);
      await back(a);
      write("loose.txt", "loose\n");
      await row(a, "loose.txt").waitFor();
      await menuOf(a, "loose.txt");
      await rename(a, "claude.md");
      await says(a, "The cockpit writes CLAUDE.md");
      assert(read("loose.txt") === "loose\n", "the file took a name of the cockpit");
      for (const name of ["CLAUDE.local.md", ".mcp.json"]) {
        await menuOf(a, "loose.txt");
        await rename(a, name);
        await says(a, "You cannot use this name.");
        assert(read("loose.txt") === "loose\n" && read(name) === null, `the file took the name ${name}`);
        await a.locator(".toast.show").first().waitFor({ state: "detached" });
      }
      await menuOf(a, `${OWN}/plan-2.txt`);
      await pick(a, "Delete");
      await popup(a);
      await answer(a, true);
      await until("the delete", () => read(`${OWN}/plan-2.txt`) === null);
      await page.locator("[data-file-notice]", { hasText: "moved or deleted" }).waitFor();
      await back(page);
      for (const p of [a, page]) await until("the row to go", async () => !(await row(p, `${OWN}/plan-2.txt`).count()));
    });

    await run("a request built by hand reaches no other file and no other route", async () => {
      const kept = ["CLAUDE.md", "AGENTS.md", "cockpit"];
      for (const name of kept) write(name, "memory\n");
      fs.symlinkSync(ws, path.join(ws, OWN, "up"));
      for (const rel of [...kept, "claude.md", `${OWN}/../CLAUDE.md`, `${OWN}/up/CLAUDE.md`, "../transcript.json", OWN, `${OWN}/up`, ""]) {
        for (const [route, more] of [["file", { content: "x" }], ["rename", { newName: "mine.txt" }], ["delete", {}]]) {
          const res = await post(a, `${anna.base}/editor/${route}`, { path: rel, ...more });
          assert([400, 403, 409].includes(res.status), `${route} of ${rel || "nothing"} = ${res.status} ${res.text}`);
        }
      }
      fs.unlinkSync(path.join(ws, OWN, "up"));
      for (const rel of [`${OWN}/new.txt`, "CLAUDE.local.md", ".mcp.json", "opencode.json"]) {
        const made = await post(a, `${anna.base}/editor/file`, { path: rel, content: "x" });
        assert(made.status === 400 && made.text.includes("Send a new file with a message."), `making ${rel} = ${made.status} ${made.text}`);
        const late = await post(a, `${anna.base}/editor/file`, { path: rel, content: "x", version: "1" });
        assert(late.status === 409 && read(rel) === null, `making ${rel} with a version = ${late.status} ${late.text}`);
      }
      for (const name of ["CLAUDE.local.md", "CLAUDE.md.", ".mcp.json", "opencode.json", "AGENTS.md"]) {
        const res = await post(a, `${anna.base}/editor/rename`, { path: `${OWN}/keep.txt`, newName: name });
        assert(res.status === 403 && read(`${OWN}/${name}`) === null, `renaming to ${name} = ${res.status} ${res.text}`);
      }
      for (const name of kept) assert(read(name) === "memory\n", `${name} changed`);
      for (const route of ["create", "mkdir", "move", "copy", "upload", "replace", "extract"]) {
        assert((await post(a, `${anna.base}/editor/${route}`, { path: `${OWN}/keep.txt`, dir: "" })).status === 404, `${route} opens`);
      }
      for (const [p, base] of [[a, `${anna.at}/assistants/${other}`], [c, carl.base]]) {
        for (const route of ["file", "rename", "delete"]) {
          const res = await post(p, `${base}/editor/${route}`, { path: `${OWN}/keep.txt`, newName: "x", content: "x" });
          assert(res.status === 403 && res.text.includes(DENIED), `${route} without Write = ${res.status} ${res.text}`);
        }
      }
      assert(read(`${OWN}/keep.txt`) === "keep\n", "a refused request wrote");
      await openTab(b, `${BASE}${bert.base}`);
    });

    await run("what a guest writes runs no script for the owner", async () => {
      const texts = {
        "note.md": `# Note\n\n<script>${RUNS}</script><img src=x onerror='${RUNS}'>\n`,
        "pic.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="90" height="40" onload='${RUNS}'><script>${RUNS}</script></svg>`,
        "page.html": `<!doctype html><script>${RUNS}</script>`,
      };
      for (const [name, text] of Object.entries(texts)) {
        await open(b, `${OWN}/${name}`);
        await b.click("[data-file-edit]");
        await b.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
        await b.keyboard.press("Control+a");
        await b.keyboard.insertText(text);
        await b.keyboard.press("Control+s");
        await until(`the save of ${name}`, () => read(`${OWN}/${name}`) === text);
        await b.click("[data-file-cancel]");
        await open(page, `${OWN}/${name}`);
      }
      await back(page);
      const tab = await page.context().newPage();
      for (const name of ["pic.svg", "page.html"]) {
        for (const at of ["files/raw", "media"]) {
          const res = await tab.goto(`${BASE}/assistants/${id}/${at}/${OWN}/${name}`);
          assert(res.headers()["content-security-policy"] === "sandbox", `${at}/${name} is not sandboxed`);
        }
      }
      await tab.goto(`${BASE}/assistants/${id}/editor?file=${OWN}/note.md`);
      await tab.locator(`.editor-tab[data-path="${OWN}/note.md"]`).first().click({ button: "right" });
      await tab.locator(".dc-context-menu .dropdown-item", { hasText: "Show preview" }).click();
      await tab.locator("[data-editor-preview-pane] h1").waitFor();
      await sleep(300);
      assert(await tab.evaluate(() => localStorage.getItem("ran")) === null, "a script ran");
      await tab.close();
    });

    await run("Write taken away and a revoked link refuse the next write, the text stays", async () => {
      const refused = async (p, words) => {
        await p.click("[data-file-save]");
        await says(p, words);
        assert((await code(p)).includes("TYPED") && await p.isEnabled("[data-file-save]") && read(`${OWN}/keep.txt`) === "keep\n", "the text is gone or was written");
      };
      for (const p of [a, b]) {
        await open(p, `${OWN}/keep.txt`);
        await type(p, " TYPED");
      }
      const edit = `/settings/sharing/${anna.id}?modal=1`;
      const both = [["form", "save"], ["resource", `assistant:${id}`], ["resource", `assistant:${other}`]];
      await post(page, edit, both);
      await refused(a, DENIED);
      await post(page, edit, [...both, ["drop", `assistant:${id}`]]);
      await refused(a, ENDED);
      await post(page, `/settings/sharing/${bert.id}`, { form: "revoke" });
      await refused(b, ENDED);
    });
  } finally {
    for (const it of links) await post(page, `/settings/sharing/${it.id}`, { form: "revoke" }).catch(() => {});
    for (const one of made) await post(page, `/assistants/${one}`, { form: "delete" }).catch(() => {});
  }
});
