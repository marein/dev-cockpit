const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { routeLive } = require("./routes");
const { assert, BASE, sleep } = L;

// Quotes of a file open in the Files tab, made with a mouse
// (internal/web/filequotes.go, @dc/quote-selection, dc-file-view), chromium. Needs
// the instance of assistant-files.js, takes about a minute.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const PLAN = "assistant-files/plan.md";
const PANE = "dc-file-view [data-file-markdown]";
const BOX = "[data-assistant-input]";
const TEXT = [
  "# Rollout plan", "", "Read this first. The rollout has three phases and one checklist.", "",
  "- Build the image", "- Push it to `registry.local`", "", "1. Stop the old service", "2. Start the new one", "",
  "```bash", "docker compose pull", "  docker compose up -d", "```", "",
  ...Array.from({ length: 12 }, (_, i) => `Item ${i} of the list of passages.\n`),
  ...Array.from({ length: 30 }, (_, i) => `Detail ${i} of the rollout, long enough to wrap in the narrow aside.\n`),
  "The very last line.",
].join("\n");

const act = (page, url, fields) => page.evaluate(async ([target, values]) => {
  const res = await fetch(target, { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: new URLSearchParams(values) });
  const text = await res.text();
  let body = {};
  try { body = JSON.parse(text); } catch { body = {}; }
  return { status: res.status, body, text };
}, [url, fields]);

const until = async (what, read, holds = Boolean, ms = 15000) => {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await read();
    if (holds(seen)) return seen;
    await sleep(100);
  } while (Date.now() < end);
  throw new Error(`waited in vain for ${what}: ${JSON.stringify(seen)}`);
};

const spot = (page, root, words, end) => page.evaluate(([sel, words, end]) => {
  for (const box of document.querySelectorAll(sel)) {
    const walk = document.createTreeWalker(box, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const at = node.data.indexOf(words);
      if (at < 0) continue;
      const range = document.createRange();
      range.setStart(node, end ? at + words.length - 1 : at);
      range.setEnd(node, range.startOffset + 1);
      const rect = range.getBoundingClientRect();
      if (rect.width) return { x: end ? rect.right - 1 : rect.left + 1, y: rect.top + rect.height / 2 };
    }
  }
  throw new Error(`no ${words}`);
}, [root, words, end]);

// drag selects with the mouse from the start of the first words to the end of the
// last ones. A press on selected text would drag the text, so it clears the
// selection first.
async function drag(page, from, to = from, { root = PANE, hold = false } = {}) {
  await page.evaluate(() => getSelection().removeAllRanges());
  const [a, b] = [await spot(page, root, from, false), await spot(page, root, to, true)];
  await page.mouse.move(a.x, a.y);
  await page.mouse.down();
  await page.mouse.move((a.x + b.x) / 2, (a.y + b.y) / 2, { steps: 4 });
  await page.mouse.move(b.x, b.y, { steps: 4 });
  if (!hold) await page.mouse.up();
  await sleep(150);
}

// toolbar reads the place of the aside's toolbar: whether it covers the selected
// text, is cut by the aside or is covered by something else.
const toolbar = (page) => page.evaluate(() => {
  const pop = document.querySelector("[data-assistant-aside] [data-assistant-quote-pop]");
  const box = pop.getBoundingClientRect();
  if (!box.width) return "hidden";
  const body = document.querySelector("[data-file-body]").getBoundingClientRect();
  const aside = document.querySelector("[data-assistant-aside]").getBoundingClientRect();
  const bad = [];
  const rects = getSelection().rangeCount ? [...getSelection().getRangeAt(0).getClientRects()].filter((r) => r.width) : [];
  if (rects.some((r) => r.left < box.right && r.right > box.left && Math.max(r.top, body.top) < box.bottom && Math.min(r.bottom, body.bottom) > box.top)) bad.push("over the selection");
  if (box.left < aside.left || box.right > aside.right || box.top < aside.top || box.bottom > aside.bottom) bad.push("cut by the aside");
  if (!pop.contains(document.elementFromPoint(box.left + 24, box.top + box.height / 2))) bad.push("covered");
  return bad.join() || "stands";
});
const stands = async (page, what) => { const got = await toolbar(page); assert(got === "stands", `${what}: the toolbar is ${got}`); };
const hidden = async (page, what) => { const got = await toolbar(page); assert(got === "hidden", `${what}: the toolbar ${got}`); };

const quote = async (page, from, to = from, root = PANE) => {
  await drag(page, from, to, { root });
  await page.locator("[data-assistant-aside] [data-assistant-quote]").click();
  await sleep(120);
};

const tray = (page) => page.$$eval("[data-quote-tray-card]", (cards) => cards.map((card) => ({
  file: card.dataset.quoteFile || "", tone: card.dataset.quoteTone, name: card.querySelector(".dc-quote-author").textContent, folder: card.querySelector(".dc-quote-headline")?.textContent || "",
  icon: card.querySelector(".dc-quote-icon").className, text: card.querySelector("[data-quote-tray-body]").textContent, reply: card.querySelector("textarea")?.value || "",
})));
const texts = async (page) => (await tray(page)).map((card) => card.text);
const clear = async (page) => { await page.evaluate(() => document.querySelector("dc-assistant").quotes.clear()); await sleep(300); };

const cards = (page) => page.evaluate(() => [...document.querySelectorAll('[data-role="user"]')].at(-1)?.querySelector("[data-quote-stack]")?.outerHTML.replace(/>\s+/g, ">").replace(/\s+</g, "<") || "");
const settled = (page) => until("the turn's end", () => page.$$eval("[data-assistant-message]", (all) => all.map((m) => `${m.dataset.role} ${m.dataset.state}`)), (all) => all.at(-1)?.startsWith("assistant") && !all.some((m) => /streaming|queued/.test(m)), 30000);

async function openTab(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat");
  await page.waitForFunction(() => customElements.get("dc-assistant-list") && !document.querySelector(".dc-aside-landing"));
}

async function open(page, rel, scope = "") {
  await page.click(`${scope} [data-assistant-files-tab]`);
  await until("the files", () => page.locator(`${scope} :is([data-files-head], dc-file-view)`).filter({ visible: true }).count());
  if (await page.isVisible(`${scope} [data-file-back]`)) await page.click(`${scope} [data-file-back]`);
  await page.fill(`${scope} [data-assistant-files-filter]`, rel);
  await page.locator(`${scope} [data-assistant-listed-file="${rel}"] [data-file-open]`).click();
  await page.waitForSelector(`${scope} dc-file-view[data-file-path="${rel}"] :is([data-file-markdown] *, .cm-content)`);
  await sleep(200);
}

L.runFeature("assistant-file-quote", async ({ browser, page, run, bag }) => {
  page.setDefaultTimeout(10000);
  await L.dismissUpdate(page);
  const id = (await act(page, "/assistants/new", { form: "new", coder: "claude" })).body.id;
  assert(id, "no assistant");
  const home = `${BASE}/assistants/${id}`;
  const at = (rel) => path.join(INSTANCES, id, "workspace", rel);
  const write = (rel, text) => { fs.mkdirSync(path.dirname(at(rel)), { recursive: true }); fs.writeFileSync(at(rel), text); };
  const project = `zzfq${TAG}`;
  const links = [];
  write(PLAN, TEXT);
  write("assistant-files/notes/plan.md", "Same name, other folder.");
  write("user-upload/sent.md", "What the user sent.");
  write("assistant-files/main.go", "package main\n\nfunc main() {}\n");
  try {
    await run("after the mouse lets go, Quote and Copy stand beside the selection, never on it and never cut", async () => {
      await openTab(page, home);
      await open(page, PLAN);
      await drag(page, "Read this", "three phases", { hold: true });
      await hidden(page, "while the mouse drags");
      await page.mouse.up();
      await sleep(150);
      await stands(page, "one line");
      await page.keyboard.press("Escape");
      await hidden(page, "after Esc");
      assert(await page.evaluate(() => getSelection().isCollapsed), "Esc keeps the selection");
      await page.evaluate((sel) => getSelection().selectAllChildren(document.querySelector(sel)), PANE);
      for (const top of [0, 500, 99999]) {
        await page.$eval("[data-file-body]", (el, to) => { el.scrollTop = to; }, top);
        await sleep(150);
        await stands(page, `the whole file at ${top}`);
      }
      await page.evaluate(() => document.documentElement.style.setProperty("--dc-aside-w", "200px"));
      await page.$eval("[data-file-body]", (el) => { el.scrollTop = 0; });
      await sleep(200);
      await stands(page, "the whole file in the narrowest aside");
      await drag(page, "one checklist", "checklist.");
      await stands(page, "words at the edge of the narrowest aside");
      await page.evaluate(() => document.documentElement.style.removeProperty("--dc-aside-w"));
      await page.$eval("[data-file-body]", (el) => { el.scrollTop = el.scrollHeight; });
      const last = await spot(page, PANE, "The very", false);
      await page.mouse.click(last.x, last.y, { clickCount: 3 });
      await sleep(150);
      await stands(page, "a triple click on the last line");
      await page.click(".dc-aside-tabs .nav-link >> nth=0");
      await sleep(200);
      await hidden(page, "in another tab");
    });

    await run("no Quote for a selection that leaves the file, in an edit and in a code file", async () => {
      await open(page, PLAN);
      const across = (from, to) => page.evaluate(([a, b]) => {
        const text = (sel) => document.createTreeWalker(document.querySelector(sel), NodeFilter.SHOW_TEXT).nextNode();
        getSelection().setBaseAndExtent(text(a), 0, text(b), 3);
      }, [from, to]).then(() => sleep(150));
      await across(".dc-file-name", `${PANE} p`);
      await hidden(page, "from the head into the file");
      await across("[data-assistant-title]", `${PANE} p`);
      await hidden(page, "from the thread into the file");
      await drag(page, "Build the image");
      await stands(page, "before the edit");
      await page.click("[data-file-edit]");
      await page.waitForSelector("[data-file-edit-box] .cm-content");
      await page.keyboard.press("Control+a");
      await sleep(150);
      await hidden(page, "in the edit");
      await page.click("[data-file-cancel]");
      await open(page, "assistant-files/main.go");
      await page.evaluate(() => getSelection().selectAllChildren(document.querySelector("dc-file-view .cm-content")));
      await sleep(150);
      await hidden(page, "in a code file");
      await page.keyboard.press("q");
      assert(!(await tray(page)).length, "Q quoted a code file");
    });

    await run("quotes of files and messages stack in one tray with their replies, on every device, through a reload", async () => {
      await page.fill(BOX, "ECHO_ANSWER\nThe answer holds a passage of its own.\n");
      await page.keyboard.press("Enter");
      await settled(page);
      await open(page, PLAN);
      await drag(page, "Build the image", "docker compose up -d");
      await page.evaluate(() => document.activeElement.blur());
      await page.keyboard.press("q");
      await sleep(100);
      assert(await page.evaluate((sel) => document.activeElement === document.querySelector(sel), BOX), "the message box has no focus");
      await page.keyboard.type("Which registry?");
      await drag(page, "a passage", "its own", { root: '[data-role="assistant"] [data-assistant-text]' });
      await page.locator(".dc-assistant-main [data-assistant-quote]").click();
      await open(page, "assistant-files/notes/plan.md");
      await quote(page, "Same name", "folder.");
      await open(page, "user-upload/sent.md");
      await quote(page, "What the", "sent.");
      const want = [
        [PLAN, "file", "plan.md", "", "- Build the image\n- Push it to registry.local\n1. Stop the old service\n2. Start the new one\ndocker compose pull\n  docker compose up -d", "Which registry?"],
        ["", "assistant", "Claude", "", "a passage of its own", ""],
        ["assistant-files/notes/plan.md", "file", "plan.md", "notes", "Same name, other folder.", ""],
        ["user-upload/sent.md", "file", "sent.md", "user-upload", "What the user sent.", ""],
      ];
      const same = (got) => JSON.stringify(got.map((c) => [c.file, c.tone, c.name, c.folder, c.text, c.reply])) === JSON.stringify(want);
      assert(same(await tray(page)), `the tray holds ${JSON.stringify(await tray(page))}`);
      assert((await tray(page))[0].icon.includes("ti-file-text"), "the card of a file has no icon of its own");
      const other = await (await browser.newContext({ ignoreHTTPSErrors: true, storageState: await page.context().storageState() })).newPage();
      L.wirePage(other, bag);
      await openTab(other, home);
      await until("the tray on another device", () => tray(other), same);
      await other.locator("[data-quote-tray-remove]").last().click();
      await until("the card removed there", () => tray(page), (got) => got.length === 3);
      await other.context().close();
      await page.reload({ waitUntil: "domcontentloaded" });
      want.pop();
      await until("the tray after a reload", () => tray(page), same);
      await openTab(page, home);
    });

    await run("quoting a passage twice marks its card, the eleventh quote is refused", async () => {
      await clear(page);
      await open(page, PLAN);
      for (let i = 0; i < 10; i += 1) {
        await page.evaluate(([sel, words]) => {
          const node = [...document.querySelectorAll(`${sel} p`)].find((p) => p.textContent.startsWith(words)).firstChild;
          getSelection().setBaseAndExtent(node, 0, node, 6);
        }, [PANE, `Item ${i} `]);
        await sleep(60);
        await page.evaluate(() => document.activeElement.blur());
        await page.keyboard.press("q");
      }
      assert((await tray(page)).length === 10, `the tray holds ${(await tray(page)).length}`);
      await quote(page, "Read this");
      assert((await tray(page)).length === 10 && (await page.innerText(".toast")).includes("At most 10 quotes per message."), "the eleventh quote is taken or says nothing");
      await drag(page, "Item 3");
      await page.locator("[data-assistant-aside] [data-assistant-quote]").click();
      assert(await page.locator(".dc-quote-pulse").count() === 1 && (await tray(page)).length === 10, "a passage quoted twice marks no card");
      await page.click("[data-quote-tray-clear]");
      assert(!(await tray(page)).length, "Clear all leaves cards");
    });

    await run("the prompt names the file, the bubble drawn at the send equals the server's, the box counts the bytes the server sends", async () => {
      await page.fill(BOX, "");
      await quote(page, "Stop the old service");
      await page.keyboard.type("When?");
      await quote(page, "Start the new one");
      await page.fill(BOX, "SHOW_PROMPT");
      const counted = await page.evaluate((sel) => document.querySelector("dc-assistant").quotes.framedBytes(document.querySelector(sel).value), BOX);
      let go;
      const held = new Promise((resolve) => { go = resolve; });
      await routeLive(page, home, async (route) => { if (route.request().method() === "POST") await held; await route.continue(); });
      await page.keyboard.press("Enter");
      const written = await until("the bubble", () => cards(page));
      go();
      await settled(page);
      await page.unroute(home);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]");
      await sleep(300);
      const served = await cards(page);
      assert(written === served && served.includes(`data-quote-file="${PLAN}"`), `written ${written}\nserved ${served}`);
      const prompt = fs.readFileSync(at("assistant-files/prompt.txt"), "utf8");
      const want = `Quoted from the file "${PLAN}" in your workspace:\n> Stop the old service\n\nWhen?\n\nQuoted from the file "${PLAN}" in your workspace:\n> Start the new one\n\nSHOW_PROMPT`;
      assert(prompt.trim() === want && counted === Buffer.byteLength(want), `counted ${counted}, the prompt is ${JSON.stringify(prompt)}`);
      await page.click('[data-role="user"] [data-quote-file] [data-quote-body]');
      assert(page.url() === home, "a card of a file leads away");
      const found = await page.evaluate(async (q) => (await (await fetch(`/assistants/search?q=${encodeURIComponent(q)}`)).text()).replace(/<[^>]+>/g, ""), PLAN);
      assert(found.includes("Stop the old service"), `the search finds ${found.slice(0, 300)}`);
    });

    await run("a selection survives a redraw of the file, a quote of a deleted file goes out in a waiting message behind a skill", async () => {
      await open(page, PLAN);
      await drag(page, "Build the image");
      write(PLAN, TEXT.replace("Rollout plan", "Second edition"));
      await until("the new text", () => page.innerText(`${PANE} h1`), (title) => title === "Second edition");
      await page.locator("[data-assistant-aside] [data-assistant-quote]").click();
      assert((await texts(page)).join() === "Build the image", `the tray holds ${await texts(page)}`);
      await hidden(page, "after the quote");
      await page.fill(BOX, "SLOW");
      await page.keyboard.press("Enter");
      await until("the running turn", () => page.locator('[data-state="streaming"]').count());
      await quote(page, "Start the new one");
      fs.unlinkSync(at(PLAN));
      await until("the notice", () => page.isVisible("[data-file-notice]"));
      await quote(page, "Read this first");
      await page.fill(BOX, "/review SHOW_PROMPT");
      await page.keyboard.press("Enter");
      await until("the waiting message", () => page.locator('[data-role="user"][data-state="queued"] [data-quote-file]').count(), (n) => n === 2);
      write(PLAN, TEXT);
      await act(page, `/assistants/${id}`, { form: "cancel" });
      await settled(page);
      const prompt = await until("the prompt", () => fs.readFileSync(at("assistant-files/prompt.txt"), "utf8"), (text) => text.includes("Read this first"));
      assert(prompt.startsWith(`/review SHOW_PROMPT\n\nQuoted from the file "${PLAN}" in your workspace:\n> Start the new one\n\nQuoted from the file`), `the prompt is ${prompt}`);
    });

    await run("every path the tab does not open gets the same refusal", async () => {
      const send = (file) => act(page, `/assistants/${id}`, { form: "message", message: "hi", quotes: JSON.stringify([{ file, text: "x" }]) });
      fs.symlinkSync("/etc/hosts", at("assistant-files/out.md"));
      const said = new Set();
      for (const file of ["assistant-files/nope.md", "assistant-files/notes", "assistant-files/out.md", "CLAUDE.md", "../transcript.json", "/etc/hosts"]) {
        const got = await send(file);
        assert(got.status === 400, `${file} = ${got.status}`);
        said.add(got.body.error);
      }
      assert(said.size === 1, `the refusals read ${[...said]}`);
    });

    await run("in the sheet Esc ends the selection before the sheet, and a quote leaves the file and the focus where they are", async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1000, height: 800 }, storageState: await page.context().storageState() });
      const small = await ctx.newPage();
      L.wirePage(small, bag);
      await openTab(small, home);
      await small.click("[data-assistant-watching-button]");
      await small.waitForSelector("[data-assistant-aside].show");
      await sleep(400);
      await open(small, PLAN);
      await drag(small, "Read this", "three phases");
      await stands(small, "in the sheet");
      await small.keyboard.press("Escape");
      await sleep(500);
      await hidden(small, "after Esc");
      assert(await small.locator("[data-assistant-aside].show").count() === 1, "Esc closed the sheet with the selection");
      await quote(small, "Build the image");
      assert((await texts(small)).join() === "Build the image", "no quote from the sheet");
      assert(await small.evaluate(() => document.querySelector("[data-assistant-aside].show").contains(document.activeElement)), "the focus left the sheet");
      await small.keyboard.press("Escape");
      await small.waitForSelector("[data-assistant-aside].show", { state: "detached" });
      await clear(small);
      await ctx.close();
    });

    await run("an editor tab of an assistant quotes from its sheet, the large editor shows no Quote", async () => {
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-tree]");
      await sleep(500);
      await page.keyboard.press("Control+i");
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      await page.waitForSelector(".editor-assistant-box dc-assistant[ready]");
      await sleep(300);
      await page.click(".editor-assistant-box [data-assistant-watching-button]");
      await sleep(400);
      await open(page, PLAN, "[data-editor-sheet]");
      await drag(page, "Read this", "three phases");
      await stands(page, "in the editor's sheet");
      await page.keyboard.press("Escape");
      await hidden(page, "after Esc");
      assert(await page.isVisible("[data-editor-sheet]"), "Esc closed the sheet with the selection");
      await quote(page, "Build the image");
      assert((await texts(page)).join() === "Build the image", `the tab's tray holds ${await texts(page)}`);
      await clear(page);
      await page.goto(`${home}/editor?file=${encodeURIComponent(PLAN)}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`.editor-tab[data-path="${PLAN}"]`);
      assert(await page.locator("[data-assistant-quote]").count() === 0, "the large editor offers Quote");
    });

    await run("a guest with Write quotes from the tab, a guest who only reads sees the cards", async () => {
      const link = async (name, may) => {
        const made = await act(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["assistant", id], ...(may ? [["grant:write", id]] : [])]);
        const url = new URL(made.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)[0]);
        links.push(`${name} ${TAG}`);
        const guest = await (await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } })).newPage();
        L.wirePage(guest, bag);
        await openTab(guest, `${BASE}${url.pathname}/assistants/${id}`);
        await open(guest, PLAN);
        return guest;
      };
      const anna = await link("Anna", true);
      await drag(anna, "Read this", "three phases");
      await stands(anna, "for a guest");
      await anna.keyboard.press("q");
      await anna.keyboard.type("Why three?");
      await quote(anna, "Stop the old service");
      await anna.reload({ waitUntil: "domcontentloaded" });
      const kept = await until("the guest's tray", () => tray(anna), (got) => got.length === 2);
      assert(kept[0].file === PLAN && kept[0].reply === "Why three?" && kept[1].name === "plan.md", `the guest's tray holds ${JSON.stringify(kept)}`);
      await until("the send button", () => anna.isEnabled("[data-share-send]"));
      await anna.click("[data-share-send]");
      await until("the sent cards", () => cards(anna), (html) => html.includes("three phases") && html.includes("Stop the old service"));
      assert(!(await tray(anna)).length, "the sent quotes stay in the tray");
      await anna.context().close();
      const rita = await link("Rita", false);
      await drag(rita, "Read this", "three phases");
      await rita.keyboard.press("q");
      assert(await rita.locator("[data-assistant-quote], [data-file-quote], [data-quote-tray-card]").count() === 0, "a reader is offered a quote");
      assert((await cards(rita)).includes(`data-quote-file="${PLAN}"`), "a reader misses the card");
      await rita.context().close();
    });
  } finally {
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).catch(() => {});
    const rows = await page.$$eval("[data-share-row]", (all) => all.map((row) => [row.dataset.shareRow, row.textContent])).catch(() => []);
    for (const [link] of rows.filter(([, text]) => links.some((name) => text.includes(name)))) await act(page, `/settings/sharing/${link}`, { form: "revoke" }).catch(() => {});
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
