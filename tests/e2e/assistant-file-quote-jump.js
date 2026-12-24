const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { spotOf } = require("./quote-spot");
const { assert, BASE, sleep } = L;

// The jump from the card of a file quote to its passage (@dc/chat-files,
// @dc/file-passage, jumpToPassage of @dc/chat-quote-spot, dc-file-view), chromium.
// The script sets a selection and presses Q to quote it. Needs the instance of
// assistant-files.js, takes about two minutes.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const PLAN = "assistant-files/deep/plan.md";
const PANE = "dc-file-view [data-file-markdown]";
const TRAY = "[data-quote-tray-jump]";
const SENT = '[data-role="user"] [data-quote-card]';
const FAR = "far-to-the-right";
const filler = (name, n) => Array.from({ length: n }, (_, i) => `${name} ${i} of the rollout, long enough to wrap in the narrow aside.\n`);
const TEXT = [
  "# Rollout plan", "", "Read this **first**. The rollout has *three* `phases`.", "",
  "## Build", "", "Status: open", "", ...filler("Passage", 20),
  "- Build the image", "- Push it to `registry.local`", "  - nested one", "  - nested **two**", "", "1. Stop the old service", "2. Start the new one", "",
  "## Ship", "", "Status: open", "", "A closing word.", "", ...filler("Detail", 20),
  "```yaml", "services:", "  - name: web", "  - name: db", `run: docker run --rm --name web -p 8080:80 -v /srv/data:/data registry.local/team/web:latest --flag=${FAR}`, "```", "",
  "| Phase | Owner |", "|---|---|", "| Build | Bob |", "| Ship | **Ann** |", "",
  "<details open><summary>More</summary>", "", "Words in a fold.", "", "</details>", "", ...filler("Note", 20), "## End", "", "Status: open", "", "The very last line.",
].join("\n");
const DIAGRAMS = "assistant-files/diagrams.md";
const graph = (from, to) => ["```mermaid", "graph TD", `  A[${from}] --> B[${to}]`, "```", ""];
const DIAGRAM_TEXT = ["# Diagrams", "", "Status: open", "", ...graph("Alpha", "Beta"), "Status: open", "", ...filler("Between", 20), "A line before.", "", ...graph("Gamma", "Delta"), "A line after.", "", ...filler("Rest", 20)].join("\n");
const LONG = "assistant-files/long.md";
const LONG_TEXT = ["# Long", "", ...filler("Paragraph", 90)].join("\n");
const WIDE = "assistant-files/wide.md";
const COLUMNS = ["Component", "Responsible", "Dependencies", "Environment", "Milestone", "LastColumnOfTheTable"];
const WIDE_TEXT = [
  "# Wide", "", "The words in front of it, then the passage starts in the middle of a line and wraps onto the next ones.", "",
  "The list comes now:", "", "- Build the image", "- Push it to the registry", "", "```sh", `run ${"--flag=value ".repeat(12)}${FAR}`, "stop web", "```", "",
  ...filler("Room", 12), `| ${COLUMNS.join(" | ")} |`, "|---|---|---|---|---|---|", `| ${COLUMNS.map((name) => `${name}Cell`).join(" | ")} |`, "", ...filler("Foot", 12),
].join("\n");

const act = (page, url, fields) => page.evaluate(async ([target, values]) => {
  const res = await fetch(target, { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: new URLSearchParams(values) });
  const text = await res.text();
  let body = {};
  try { body = JSON.parse(text); } catch { body = {}; }
  return { status: res.status, body, text };
}, [url, fields]);

const until = async (what, read, holds = Boolean, ms = 10000) => {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await read();
    if (holds(seen)) return seen;
    await sleep(80);
  } while (Date.now() < end);
  throw new Error(`waited in vain for ${what}: ${JSON.stringify(seen)}`);
};

async function openPage(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat");
  await page.waitForFunction(() => customElements.get("dc-assistant-list") && !document.querySelector(".dc-aside-landing"));
}

// quote selects from the nth copy of the first words to the next copy of the last
// words and presses Q.
async function quote(page, from, to = from, nth = 0) {
  await page.evaluate(([sel, a, b, skip]) => {
    const walk = document.createTreeWalker(document.querySelector(sel), NodeFilter.SHOW_TEXT);
    let start = null;
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      let at = node.data.indexOf(a);
      if (!start && at >= 0 && skip-- <= 0) start = [node, at];
      if (!start) continue;
      at = node.data.indexOf(b, node === start[0] ? start[1] : 0);
      if (at < 0) continue;
      getSelection().setBaseAndExtent(...start, node, at + b.length);
      return;
    }
    throw new Error(`no ${a} to ${b}`);
  }, [PANE, from, to, nth]);
  await sleep(60);
  const cards = page.locator("[data-quote-tray-card]");
  const had = await cards.count();
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press("q");
  await until("the card", () => cards.count(), (n) => n === had + 1);
}

const spot = (page) => spotOf(page, PANE, "[data-file-body]");
const unmark = (page) => page.evaluate(() => { for (const mark of document.querySelectorAll(".dc-quote-mark")) mark.remove(); });

async function lead(page, card, words, nth = 0, { how = (each) => each.click() } = {}) {
  await unmark(page);
  await how(card);
  const got = await until(`the mark on ${words}`, () => spot(page), (at) => at?.seen);
  assert((words instanceof RegExp ? words.test(got.words) : got.words === words) && got.nth === nth, `the card leads to ${JSON.stringify(got)}, not to ${words} number ${nth}`);
}

const toasts = (page) => page.$$eval(".toast.show", (all) => all.map((each) => each.innerText.trim()));
const says = (page, words) => until(words, () => toasts(page), (all) => all.includes(words));
const inSheet = (page) => page.locator("[data-assistant-aside].show").count();
const scrollOf = (page, sel) => page.$eval(sel, (el) => Math.round(el.scrollTop));
async function closeSheet(page) {
  await page.locator('[data-assistant-aside] [data-bs-dismiss="offcanvas"]').tap();
  await page.waitForSelector("[data-assistant-aside].show", { state: "detached" });
  await sleep(100);
}
const viewOf = (page, rel) => page.waitForSelector(`dc-file-view[data-file-path="${rel}"] [data-file-markdown] *`);
async function openFile(page, rel, scope = "") {
  await page.click(`${scope} [data-assistant-files-tab]`);
  await until("the files", () => page.locator(`${scope} :is([data-files-head], dc-file-view)`).filter({ visible: true }).count());
  if (await page.isVisible(`${scope} [data-file-back]`)) await page.click(`${scope} [data-file-back]`);
  await page.fill(`${scope} [data-assistant-files-filter]`, rel);
  await page.locator(`${scope} [data-assistant-listed-file="${rel}"] [data-file-open]`).click();
  await viewOf(page, rel);
}
const asks = (page) => page.waitForSelector(".swal2-container .swal2-confirm");
const answer = async (page, name) => {
  await page.click(`.swal2-container .swal2-${name}`);
  await page.waitForSelector(".swal2-container", { state: "detached" });
};

L.runFeature("assistant-file-quote-jump", async ({ browser, page, run, bag }) => {
  page.setDefaultTimeout(10000);
  await L.dismissUpdate(page);
  const id = (await act(page, "/assistants/new", { form: "new", coder: "claude" })).body.id;
  assert(id, "no assistant");
  const home = `${BASE}/assistants/${id}`;
  const at = (rel) => path.join(INSTANCES, id, "workspace", rel);
  const write = (rel, text) => { fs.mkdirSync(path.dirname(at(rel)), { recursive: true }); fs.writeFileSync(at(rel), text); };
  const project = `zzfqj${TAG}`;
  const links = [];
  const send = async (words) => {
    await page.fill("[data-assistant-input]", words);
    await page.keyboard.press("Enter");
    await until("the turn's end", () => page.$$eval("[data-assistant-message]", (all) => all.map((m) => `${m.dataset.role} ${m.dataset.state}`)), (all) => all.at(-1)?.startsWith("assistant") && !all.some((m) => /streaming|queued/.test(m)), 30000);
  };
  const device = async (options, state = true) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options, ...(state ? { storageState: await page.context().storageState() } : {}) });
    const made = await ctx.newPage();
    made.setDefaultTimeout(10000);
    L.wirePage(made, bag);
    return made;
  };
  const PHONE = { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 };
  const tap = { how: (each) => each.tap() };
  const DESKTOP = { viewport: { width: 1360, height: 900 } };
  const setTray = async (on, quotes) => {
    await act(page, `/assistants/${id}`, { form: "draft", message: "", quotes: quotes.length ? JSON.stringify(quotes) : "" });
    for (const each of on) await until("the tray", () => each.locator(TRAY).count(), (n) => n === quotes.length);
  };
  let phone;
  write(PLAN, TEXT);
  write("assistant-files/other.md", ["# Other", "", ...filler("Other", 40)].join("\n"));
  const QUOTED = [
    ["Status: open", "Status: open", 1, "Status: open"],
    ["this", "three", 0, "this first. The rollout has three"],
    ["Passage 19", "two", 0, "Passage 19 of the rollout, long enough to wrap in the narrow aside. Build the image Push it to registry.local nested one nested two"],
    ["the new one", "A closing", 0, "the new one Ship Status: open A closing"],
    ["services:", "- name: db", 0, "services: - name: web - name: db"],
    [FAR, FAR, 0, FAR],
    ["Owner", "Ann", 0, "Owner Build Bob Ship Ann"],
    ["Words in a fold.", "Words in a fold.", 0, "Words in a fold."],
  ];
  try {
    await run("desktop: a card in the tray jumps to its passage: formatted text, lists, code and a table", async () => {
      await openPage(page, home);
      await openFile(page, PLAN);
      for (const [from, to, nth] of QUOTED) await quote(page, from, to, nth);
      await openFile(page, "assistant-files/other.md");
      for (const [i, [, , nth, words]] of QUOTED.entries()) await lead(page, page.locator(TRAY).nth(i), words, i ? 0 : nth);
      await lead(page, page.locator("[data-quote-tray-body]").first(), "Status: open", 1);
      assert(page.url() === home, `a card leads the page to ${page.url()}`);
      await until("the mark's end", () => page.locator(".dc-quote-mark").count(), (n) => n === 0);
    });

    await run("a sent card jumps too, also with the aside folded, by Enter and on another device, Ctrl opens the editor", async () => {
      await send("Answer these.");
      const card = page.locator(SENT);
      assert(await card.count() === QUOTED.length, `the message shows ${await card.count()} cards`);
      await lead(page, card.nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      await page.click("[data-fold-aside]");
      await until("the folded aside", () => page.isVisible("[data-assistant-aside]"), (on) => !on);
      await lead(page, card.nth(7).locator("[data-quote-body]"), "Words in a fold.");
      await card.nth(5).locator("[data-quote-jump]").focus();
      const thread = await scrollOf(page, "[data-assistant-scroll]");
      await lead(page, card.nth(5).locator("[data-quote-jump]"), FAR, 0, { how: () => page.keyboard.press("Enter") });
      assert(Math.abs(await scrollOf(page, "[data-assistant-scroll]") - thread) < 2, "the thread moved");
      const [tab] = await Promise.all([page.context().waitForEvent("page"), card.nth(1).locator("[data-quote-jump]").click({ modifiers: ["Control"] })]);
      await until("the editor", () => tab.url(), (url) => url.startsWith(`${home}/editor?file=`));
      await tab.close();
      const other = await device(DESKTOP);
      await openPage(other, home);
      await lead(other, other.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      await other.context().close();
    });

    await run("phone: the sheet opens on Files at the passage, closing it returns the focus to the card", async () => {
      phone = await device(PHONE);
      await openPage(phone, home);
      const cards = phone.locator(SENT);
      for (const [i, part] of [[0, "[data-quote-jump]"], [5, "[data-quote-body]"], [6, "[data-quote-jump]"]]) {
        await cards.nth(i).scrollIntoViewIfNeeded();
        const thread = await scrollOf(phone, "[data-assistant-scroll]");
        await lead(phone, cards.nth(i).locator(part), QUOTED[i][3], QUOTED[i][2], tap);
        assert(await inSheet(phone) && await phone.locator("[data-assistant-files-tab].active").count(), "no sheet on Files");
        await closeSheet(phone);
        const back = await phone.evaluate(([sel, n]) => document.querySelectorAll(sel)[n].contains(document.activeElement), [SENT, i]);
        assert(back && Math.abs(await scrollOf(phone, "[data-assistant-scroll]") - thread) < 2, "closing the sheet does not lead back to the card");
      }
    });

    await run("a repeated passage is found by the words before it, a quote without them jumps to the first copy", async () => {
      write(PLAN, TEXT.replace("# Rollout plan", "# Rollout plan\n\nStatus: open\n\nStatus: open").replace("1. Stop the old", "1. Look first\n1. Stop the old"));
      await lead(phone, phone.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 3, tap);
      await closeSheet(phone);
      await setTray([phone], [{ file: PLAN, text: "Status: open" }, { file: PLAN, text: "1. Stop the old service\n2. Start the new one" }]);
      await lead(phone, phone.locator(TRAY).nth(0), "Status: open", 0, tap);
      await closeSheet(phone);
      await lead(phone, phone.locator(TRAY).nth(1), "Stop the old service Start the new one", 0, tap);
      await closeSheet(phone);
      await setTray([phone], []);
    });

    await run("after a jump to the last column of a wide table the next passages show whole: mid line, over a list, in code", async () => {
      write(WIDE, WIDE_TEXT);
      const far = `${COLUMNS.at(-1)}Cell`;
      const texts = [
        ["the passage starts in the middle of a line and wraps onto the next ones."],
        ["comes now:\n- Build the image\n- Push it", "comes now: Build the image Push it"],
        ["stop web"],
        [`onto the next ones.\n\nThe list comes now:\n- Build the image\n- Push it to the registry\nrun --flag=value`, "onto the next ones. The list comes now: Build the image Push it to the registry run --flag=value"],
      ];
      const quotes = [far, FAR, ...texts.map(([text]) => text)].map((text) => ({ file: WIDE, text }));
      await setTray([page, phone], quotes);
      for (const [each, how] of [[phone, tap], [page, {}]]) {
        const go = async (n, words) => {
          await lead(each, each.locator(TRAY).nth(n), words, 0, how);
          if (each === phone) await closeSheet(phone);
        };
        for (const [i, [text, words = text]] of texts.entries()) {
          await go(1, FAR);
          await go(0, far);
          assert(await each.$eval("[data-file-body]", (el) => el.scrollLeft) > 20, "the table does not scroll the file sideways");
          await go(i + 2, words);
        }
      }
      await setTray([page, phone], []);
    });

    await run("before the diagrams are drawn, a jump finds a passage across a diagram and the right copy after one", async () => {
      write(DIAGRAMS, DIAGRAM_TEXT);
      await openFile(page, DIAGRAMS);
      await until("the diagrams", () => page.locator(`${PANE} .dc-mermaid svg`).count(), (n) => n === 2, 30000);
      await quote(page, "Status: open", "Status: open", 1);
      await quote(page, "A line before.", "A line after.");
      await sleep(800);
      for (const [options, how] of [[PHONE, tap], [DESKTOP, {}]]) {
        for (const [i, words, nth] of [[0, "Status: open", 1], [1, /^A line before\..*Gamma.*Delta.*A line after\.$/, 0]]) {
          const fresh = await device(options);
          await fresh.route(/\/mermaid@/, async (route) => { await sleep(500); await route.continue(); });
          await openPage(fresh, home);
          await until("the tray", () => fresh.locator(TRAY).count(), (n) => n === 2);
          await lead(fresh, fresh.locator(TRAY).nth(i), words, nth, how);
          assert(!(await toasts(fresh)).length, `the file says ${await toasts(fresh)}`);
          await fresh.context().close();
        }
      }
      await setTray([page], []);
    });

    await run("a quote the server cut at its limit jumps to its passage, from the tray and once sent", async () => {
      write(LONG, LONG_TEXT);
      await openFile(page, LONG);
      await quote(page, "Paragraph 0", "Paragraph 85");
      await sleep(800);
      const words = /^Paragraph 0 of the rollout.*Paragraph 5\d/;
      await openPage(phone, home);
      await until("the tray", () => phone.locator(TRAY).count(), (n) => n === 1);
      const text = await phone.locator("[data-quote-tray-body]").first().textContent();
      assert(text.endsWith("…") && [...text].length <= 4000, `the quote was not cut: ${[...text].length}`);
      await lead(phone, phone.locator(TRAY).first(), words, 0, tap);
      await closeSheet(phone);
      const had = await phone.locator(SENT).count();
      await phone.fill("[data-assistant-input]", "Answer this.");
      await phone.locator("[data-assistant-send]").filter({ visible: true }).tap();
      await until("the sent card", () => phone.locator(SENT).count(), (n) => n === had + 1, 30000);
      await lead(phone, phone.locator(SENT).last().locator("[data-quote-jump]"), words, 0, tap);
      await closeSheet(phone);
      await until("the empty tray", () => page.locator(TRAY).count(), (n) => n === 0);
      await until("the turn's end", () => page.$$eval("[data-assistant-message]", (all) => all.map((m) => `${m.dataset.role} ${m.dataset.state}`)), (all) => all.at(-1)?.startsWith("assistant") && !all.some((m) => /streaming|queued/.test(m)), 30000);
    });

    await run("a jump unfolds the part that holds the passage, a message says when the passage changed", async () => {
      write(PLAN, TEXT.replace("<details open>", "<details>").replace("Owner |", "Lead |"));
      await lead(phone, phone.locator(SENT).nth(7).locator("[data-quote-jump]"), "Words in a fold.", 0, tap);
      await closeSheet(phone);
      await unmark(phone);
      await phone.locator(SENT).nth(6).locator("[data-quote-jump]").tap();
      await says(phone, "The quoted passage is no longer in this file.");
      assert(await inSheet(phone) && await phone.isVisible(`dc-file-view[data-file-path="${PLAN}"]`) && !(await spot(phone)), "the file is not open or marks something");
    });

    await run("unsaved text asks first, also in another file, Cancel keeps it, an edit without changes ends", async () => {
      const card = phone.locator(SENT).nth(1).locator("[data-quote-jump]");
      const words = QUOTED[1][3];
      const edit = async (typed) => {
        await phone.click("[data-file-edit]");
        await phone.waitForSelector("[data-file-edit-box] .cm-content[contenteditable=true]");
        await sleep(200);
        if (typed) await phone.keyboard.type(typed);
        await closeSheet(phone);
      };
      await edit("mine ");
      await card.tap();
      await asks(phone);
      await answer(phone, "cancel");
      await sleep(200);
      assert(await phone.locator("dc-file-view[data-file-editing]").count() && (await phone.innerText("dc-file-view .cm-content")).includes("mine ") && !(await spot(phone)), "Cancel ended the edit");
      await closeSheet(phone);
      await card.tap();
      await asks(phone);
      await lead(phone, phone.locator(".swal2-container .swal2-confirm"), words, 0, tap);
      await edit("");
      await lead(phone, card, words, 0, tap);
      await openFile(phone, "assistant-files/other.md");
      await edit("mine ");
      await card.tap();
      await asks(phone);
      await answer(phone, "cancel");
      assert(await phone.locator('dc-file-view[data-file-path="assistant-files/other.md"][data-file-editing]').count(), "Cancel left the other file");
      await closeSheet(phone);
      await card.tap();
      await asks(phone);
      await lead(phone, phone.locator(".swal2-container .swal2-confirm"), words, 0, tap);
      await closeSheet(phone);
    });

    await run("a message says when the file is gone, nothing else changes", async () => {
      fs.renameSync(at(PLAN), at("assistant-files/away.md"));
      await openFile(page, "assistant-files/other.md");
      const before = await scrollOf(phone, "[data-assistant-scroll]");
      await phone.locator(SENT).nth(0).locator("[data-quote-jump]").tap();
      await says(phone, "This file was moved or deleted.");
      await page.locator(SENT).nth(0).locator("[data-quote-jump]").click();
      await says(page, "This file was moved or deleted.");
      assert(!(await inSheet(phone)) && await scrollOf(phone, "[data-assistant-scroll]") === before, "the phone's page changed");
      assert(await page.isVisible('dc-file-view[data-file-path="assistant-files/other.md"]'), "the open file left");
      fs.renameSync(at("assistant-files/away.md"), at(PLAN));
    });

    await run("a jump during the restore of the aside stays at the passage, a reload restores the passage", async () => {
      write(PLAN, TEXT);
      await openFile(page, PLAN);
      await page.$eval("[data-file-body]", (el) => { el.scrollTop = el.scrollHeight; });
      await sleep(400);
      let slow = 600;
      await page.route("**/files/view?*", async (route) => { await sleep(slow); await route.continue(); });
      await page.goto(home, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]");
      await lead(page, page.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      await sleep(900);
      assert((await spot(page))?.seen, "the restore moved the file away from the passage");
      slow = 0;
      const place = await scrollOf(page, "[data-file-body]");
      await page.unroute("**/files/view?*");
      await openPage(page, home);
      await viewOf(page, PLAN);
      await until("the place", () => scrollOf(page, "[data-file-body]"), (top) => Math.abs(top - place) < 3);
    });

    await run("a picture that loads late does not move the passage unless the reader scrolled, a rewrite of the file ends the mark", async () => {
      const png = await page.evaluate(() => {
        const canvas = Object.assign(document.createElement("canvas"), { width: 300, height: 900 });
        canvas.getContext("2d").fillRect(0, 0, 300, 900);
        return canvas.toDataURL("image/png").split(",")[1];
      });
      fs.writeFileSync(at("assistant-files/deep/tall.png"), Buffer.from(png, "base64"));
      write(PLAN, TEXT.replace("## Build", "![tall](tall.png)\n\n## Build"));
      // WebKit has no scroll anchoring, so the check turns it off.
      await page.addStyleTag({ content: "[data-file-body] { overflow-anchor: none; }" });
      let come;
      const hold = () => { const held = new Promise((resolve) => { come = resolve; }); return page.route("**/tall.png*", async (route) => { await held; await route.continue(); }); };
      const loaded = () => until("the picture", () => page.$eval(`${PANE} img`, (img) => img.complete && img.naturalHeight), (h) => h === 900);
      await openFile(page, "assistant-files/other.md");
      await hold();
      await lead(page, page.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      const top = (await spot(page)).top;
      come();
      await loaded();
      await sleep(150);
      const now = await spot(page);
      assert(now?.seen, `the picture moved the passage from ${top} to ${JSON.stringify(now)}`);
      await page.unroute("**/tall.png*");
      await openFile(page, "assistant-files/other.md");
      await hold();
      await lead(page, page.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      await page.hover("[data-file-body]");
      await page.mouse.wheel(0, 700);
      await sleep(300);
      const left = await scrollOf(page, "[data-file-body]");
      come();
      await loaded();
      await sleep(150);
      assert(await scrollOf(page, "[data-file-body]") === left, "the picture took the reader's scroll away");
      await page.unroute("**/tall.png*");
      write(PLAN, TEXT.replace("# Rollout plan", "# Second edition"));
      await until("the new text", () => page.innerText(`${PANE} h1`), (title) => title === "Second edition");
      assert(!(await spot(page))?.words, "the mark stands on a text that left");
    });

    await run("an editor tab of an assistant jumps in the editor's sheet", async () => {
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-tree]");
      await sleep(500);
      await page.keyboard.press("Control+i");
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      await page.waitForSelector(".editor-assistant-box dc-assistant[ready]");
      await lead(page, page.locator(`.editor-assistant-box ${SENT}`).nth(0).locator("[data-quote-jump]"), "Status: open", 1);
      assert(await page.isVisible("[data-editor-sheet] dc-file-view") && page.url().includes(`/projects/${project}/editor`), "the passage is not in the editor's sheet");
      await page.keyboard.press("Escape");
      await until("the closed sheet", () => page.isVisible("[data-editor-sheet]"), (on) => !on);
    });

    await run("a jump works for a guest who reads and one who writes, every address stays under the link", async () => {
      const link = async (name, may) => {
        const made = await act(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["assistant", id], ...(may ? [["grant:write", id]] : [])]);
        links.push(`${name} ${TAG}`);
        const base = new URL(made.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)[0]).pathname;
        const guest = await device(may ? DESKTOP : PHONE, false);
        const asked = [];
        guest.on("request", (req) => { const url = new URL(req.url()); if (url.origin === BASE && /assistants/.test(url.pathname)) asked.push(url.pathname); });
        await openPage(guest, `${BASE}${base}/assistants/${id}`);
        await lead(guest, guest.locator(SENT).nth(0).locator("[data-quote-jump]"), "Status: open", 1, may ? {} : tap);
        const hrefs = await guest.locator(`${SENT} [data-quote-jump]`).evaluateAll((all) => all.map((each) => each.getAttribute("href")));
        const files = [...QUOTED.map(() => PLAN), LONG].map((file) => `${base}/assistants/${id}/files/raw/${file}`);
        assert(hrefs.join() === files.join(), `the cards link ${hrefs}`);
        return { guest, base, asked };
      };
      const rita = await link("Rita", false);
      await closeSheet(rita.guest);
      const anna = await link("Anna", true);
      await quote(anna.guest, "Status: open", "Status: open", 2);
      await openFile(anna.guest, "assistant-files/other.md");
      await lead(anna.guest, anna.guest.locator(TRAY).first(), "Status: open", 2);
      await anna.guest.reload({ waitUntil: "domcontentloaded" });
      await until("the guest's tray", () => anna.guest.locator(TRAY).count(), (n) => n === 1);
      await lead(anna.guest, anna.guest.locator(TRAY).first(), "Status: open", 2);
      for (const { base, asked, guest } of [rita, anna]) {
        assert(asked.length && asked.every((each) => each.startsWith(`${base}/`)), `a guest asked for ${asked.filter((each) => !each.startsWith(`${base}/`))}`);
        await guest.context().close();
      }
    });
  } finally {
    await phone?.context().close().catch(() => {});
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).catch(() => {});
    const rows = await page.$$eval("[data-share-row]", (all) => all.map((row) => [row.dataset.shareRow, row.textContent])).catch(() => []);
    for (const [link] of rows.filter(([, text]) => links.some((name) => text.includes(name)))) await act(page, `/settings/sharing/${link}`, { form: "revoke" }).catch(() => {});
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
