const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The eye after a file's link in a message (markdown.FileOpen, @dc/chat-files),
// chromium. Instance of assistant-files.js.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const OWN = "assistant-files";
const GONE = "This file was moved or deleted.";
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const LONG = "a-very-long-name-of-a-report-that-wraps-on-a-phone-2026-final.md";
const ANSWER = [
  `The files are [report.md](${OWN}/report.md), [prices.csv](${OWN}/prices.csv) and [settings.json](${OWN}/conf/settings.json), all new.`,
  "",
  `- [a long label for a long name of a report](${OWN}/${LONG})`,
  `- [pack.zip](${OWN}/pack.zip) and [paper.pdf](${OWN}/paper.pdf)`,
  `- [an old draft](${OWN}/old.md)`,
  "",
  "| File |",
  "| - |",
  `| [prices.csv](${OWN}/prices.csv) |`,
  "",
  `Also \`${OWN}/main.go\`.`,
  "",
  "```",
  `cat ${OWN}/main.go`,
  "```",
  "",
  `![shot](${OWN}/shot.png) ![clip](${OWN}/clip.webm) ![tone](${OWN}/tone.wav)`,
].join("\n");
const OPENS = ["report.md", "prices.csv", "conf/settings.json", LONG, "paper.pdf", "prices.csv", "main.go", "main.go"].map((rel) => `${OWN}/${rel}`);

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

const until = async (what, test, ms = 15000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await test()) return;
    await sleep(80);
  }
  throw new Error(`waited in vain for ${what}`);
};

const ANSWERED = `[data-role="assistant"]:has([data-chat-file-open="${OWN}/${LONG}"])`;
const eye = (page, rel, scope = ANSWERED) => page.locator(`${scope} [data-chat-file-open="${rel}"]`).first();
const sheetShut = async (page) => {
  await page.tap("#assistant-aside .btn-close");
  await until("the closed sheet", () => page.evaluate(() => !document.querySelector("#assistant-aside").checkVisibility({ visibilityProperty: true })));
  await sleep(150);
};
const opened = async (page, rel) => {
  await page.waitForSelector(`dc-file-view[data-file-path="${rel}"]`, { state: "visible" });
  assert(await page.locator("[data-assistant-files-tab].active").count() === 1, "the Files tab is not the open one");
};
const NOTE = "[data-file-wait] > div";
const named = (page, name) => page.locator(NOTE, { hasText: `Loading ${name}` }).waitFor({ state: "visible" });
const slowly = (page, ms) => page.route("**/files/view?*", async (route) => { await sleep(ms); await route.continue().catch(() => {}); });
const atOnce = (page) => page.unroute("**/files/view?*");
const turns = (link) => until("the link's spinner", () => link.evaluate((el) => {
  const ring = getComputedStyle(el, el.hasAttribute("data-chat-file-open") ? "::before" : "::after");
  return el.hasAttribute("aria-busy") && parseFloat(ring.width) > 8 && parseFloat(ring.borderTopWidth) > 1;
}), 2000);
const said = async (page) => {
  await page.waitForSelector(".dc-toast", { state: "visible" });
  const text = (await page.innerText(".dc-toast")).trim();
  await page.click(".dc-toast .btn-close");
  await page.waitForSelector(".dc-toast", { state: "detached" });
  return text;
};
const openThread = async (page, url) => {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat [data-share-log]");
  await sleep(500);
};

async function feature({ browser, run: check, bag }) {
  const ctx = await L.newMobile(browser);
  const page = await ctx.newPage();
  page.setDefaultTimeout(10000);
  L.wirePage(page, bag);
  await L.login(page);
  await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
  const res = await act(page, "/assistants/new", { form: "new", coder: "claude" });
  const { id } = res.body;
  assert(id, `no assistant: ${res.text.slice(0, 200)}`);
  const dir = path.join(INSTANCES, id);
  const ws = path.join(dir, "workspace");
  const home = `${BASE}/assistants/${id}`;
  const write = (rel, content) => {
    fs.mkdirSync(path.dirname(path.join(ws, rel)), { recursive: true });
    fs.writeFileSync(path.join(ws, rel), content);
  };
  const project = `acf-${TAG}`;
  const say = async (on, text) => {
    await on.fill("[data-assistant-input]", text);
    await on.tap("[data-assistant-send]");
  };

  try {
    write(`${OWN}/report.md`, `# Report\n\n${Array.from({ length: 40 }, (_, i) => `## Part ${i}\n\nWords.`).join("\n\n")}\n`);
    write(`${OWN}/prices.csv`, "item,price\nrose,3\n");
    write(`${OWN}/conf/settings.json`, '{"mode": "fast"}\n');
    write(`${OWN}/${LONG}`, "# Long\n");
    write(`${OWN}/main.go`, "package main\n");
    write(`${OWN}/pack.zip`, Buffer.from("PK\u0003\u0004\0\0"));
    write(`${OWN}/paper.pdf`, "%PDF-1.4\n");
    write(`${OWN}/shot.png`, PNG);
    write(`${OWN}/clip.webm`, "clip");
    write(`${OWN}/tone.wav`, "tone");

    await check("an answer gets its controls once it is complete, one after every file that can be viewed", async () => {
      await openThread(page, home);
      await say(page, `ECHO_ANSWER\n${ANSWER}`);
      let streamed = 0;
      await until("the finished answer", () => page.evaluate(() => {
        const last = [...document.querySelectorAll('[data-role="assistant"]')].pop();
        return { state: last?.dataset.state, eyes: last?.querySelectorAll("[data-chat-file-open]").length || 0, text: last?.querySelector("[data-assistant-text]")?.textContent.length };
      }).then((now) => {
        if (now.state === "streaming" && now.text) {
          streamed += 1;
          assert(now.eyes === 0, "a control while the answer streams");
        }
        return now.state === "complete" && now.eyes > 0;
      }));
      assert(streamed > 0, "the answer was never seen streaming");
      const answer = page.locator(ANSWERED);
      const eyes = await answer.locator("[data-chat-file-open]").evaluateAll((all) => all.map((each) => {
        const box = each.getBoundingClientRect();
        const lines = each.previousElementSibling.getClientRects();
        const last = lines[lines.length - 1];
        return { whole: each.getClientRects().length === 1, rel: each.dataset.chatFileOpen, beside: last.right <= box.left + 1 && Math.abs(last.top + last.bottom - box.top - box.bottom) < 12, right: box.right, text: each.textContent, after: each.previousElementSibling.hasAttribute("download") };
      }));
      assert(eyes.map((each) => each.rel).join() === OPENS.join(), `controls for ${eyes.map((each) => each.rel)}`);
      assert(eyes.every((each) => each.whole && each.beside && each.after && each.right <= 390 && each.text === ""), `a control stands apart: ${JSON.stringify(eyes)}`);
      assert(await answer.locator("img.dc-assistant-media, video.dc-assistant-media, audio").count() === 3, "a player is missing");
      return `${eyes.length} controls`;
    });

    await check("names with spaces, umlauts and parentheses link while the page only shows what names a file", async () => {
      const names = ["Bild von iOS.png", "Größe  für Öl (2).md", "plain.md"].map((name) => `${OWN}/${name}`);
      write(names[0], PNG);
      write(names[1], "# Spaces\n");
      write(names[2], "# Plain\n");
      const lines = [
        `![Bild von iOS](${names[0]})`, "", `[bare](${names[1]}), [titled](${names[1]} "a title"), [brackets](<${names[1]}>), [encoded](${names[1].replaceAll(" ", "%20")}) and [plain](${names[2]} "t").`, "",
        `\`[code](${names[1]})\` and [none](${OWN}/not there.md)`, "", "```", `[block](${names[1]})`, "```", "", "The end.",
      ];
      await page.evaluate(() => {
        window.dcSeen = [];
        const log = document.querySelector("[data-assistant-scroll]");
        const note = () => { for (const img of log.querySelectorAll("img")) window.dcSeen.push(img.getAttribute("src")); };
        window.dcWatch = new MutationObserver(note);
        window.dcWatch.observe(log, { subtree: true, childList: true, attributes: true });
      });
      await say(page, `ECHO_ANSWER\n${lines.join("\n")}`);
      const spaced = `[data-role="assistant"][data-state="complete"]:has([data-chat-file-open="${names[1]}"])`;
      await page.locator(spaced).waitFor({ timeout: 30000 });
      const seen = await page.evaluate(() => { window.dcWatch.disconnect(); return window.dcSeen; });
      assert(seen.every((src) => src.includes("/media/")), `a broken picture while it streamed: ${seen}`);
      for (const round of ["live", "reloaded"]) {
        const got = await page.locator(spaced).evaluate(async (bubble) => {
          const img = bubble.querySelector("img.dc-assistant-media");
          img.scrollIntoView();
          await img.decode();
          return { width: img.naturalWidth, alt: img.alt, links: [...bubble.querySelectorAll("a[download]")].map((a) => a.textContent), text: bubble.querySelector("[data-assistant-text]").textContent };
        });
        assert(got.width === 1 && got.alt === "Bild von iOS" && !got.text.includes("![") && got.links.join() === "bare,titled,brackets,encoded,plain", `${round}: ${JSON.stringify(got)}`);
        for (const kept of [`[code](${names[1]}) and [none](${OWN}/not there.md)`, `[block](${names[1]})`]) assert(got.text.includes(kept), `${round}, not as written: ${kept} in ${got.text}`);
        if (round === "live") {
          await page.reload({ waitUntil: "domcontentloaded" });
          await page.waitForSelector("dc-assistant[ready]");
        }
      }
      await eye(page, names[1], spaced).tap();
      await opened(page, names[1]);
      await sheetShut(page);
    });

    await check("the link itself downloads as before", async () => {
      const got = page.waitForEvent("download");
      await page.locator(`${ANSWERED} a[download]:text-is("report.md")`).tap();
      assert((await got).suggestedFilename() === "report.md", "another file");
      assert(await page.locator("#assistant-aside.show").count() === 0, "the sheet opened");
    });

    await check("a tap opens the file in the sheet, the thread stands where it was", async () => {
      const at = eye(page, `${OWN}/report.md`);
      await at.scrollIntoViewIfNeeded();
      await sleep(300);
      const top = (await at.boundingBox()).y;
      await at.tap();
      await opened(page, `${OWN}/report.md`);
      assert(await page.isVisible("[data-file-markdown] h1"), "not rendered");
      await until("the focus on Back", () => page.evaluate(() => document.activeElement.hasAttribute("data-file-back")));
      await sheetShut(page);
      assert(Math.abs((await at.boundingBox()).y - top) < 2, "the thread moved");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]");
      await eye(page, `${OWN}/prices.csv`).tap();
      await opened(page, `${OWN}/prices.csv`);
      await sleep(800);
      await opened(page, `${OWN}/prices.csv`);
      await page.tap("[data-file-back]");
      await page.waitForSelector("[data-assistant-listed-file]", { state: "visible" });
      await sheetShut(page);
    });

    await check("an edit stays for its own file and is asked about for another", async () => {
      await eye(page, `${OWN}/report.md`).tap();
      await opened(page, `${OWN}/report.md`);
      await page.tap("[data-file-edit]");
      await page.waitForSelector("[data-file-cancel]", { state: "visible" });
      await until("the caret", () => page.evaluate(() => !!document.activeElement.closest(".cm-content")));
      await page.keyboard.type("DRAFT ");
      await sheetShut(page);
      await eye(page, `${OWN}/report.md`).tap();
      await opened(page, `${OWN}/report.md`);
      assert((await page.innerText("dc-file-view .cm-content")).startsWith("DRAFT"), "the edit is gone");
      await sheetShut(page);
      await eye(page, `${OWN}/prices.csv`).tap();
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      assert((await page.innerText(".swal2-popup")).includes('Discard changes in "report.md"?'), "another question");
      await sleep(250);
      await page.tap(".swal2-cancel");
      await page.waitForSelector(".swal2-popup", { state: "detached" });
      await opened(page, `${OWN}/report.md`);
      await sheetShut(page);
      await eye(page, `${OWN}/prices.csv`).tap();
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      await sleep(250);
      await page.tap(".swal2-confirm");
      await opened(page, `${OWN}/prices.csv`);
      assert(!fs.readFileSync(path.join(ws, OWN, "report.md"), "utf8").includes("DRAFT"), "the discarded text was written");
      await sheetShut(page);
    });

    await check("a file that is gone says so, before the page and since", async () => {
      const link = page.locator(`${ANSWERED} [data-chat-file-gone]`);
      assert(await link.innerText() === "an old draft" && await link.count() === 1, "the link lost its words");
      await link.tap();
      assert(await said(page) === GONE, "another sentence");
      assert(page.url() === home, `it leads to ${page.url()}`);
      assert(await page.evaluate(() => !document.querySelector("#assistant-aside").checkVisibility({ visibilityProperty: true })), "the sheet opened for nothing");
      write(`${OWN}/old.md`, "# Back\n");
      await link.tap();
      await opened(page, `${OWN}/old.md`);
      await sheetShut(page);
      fs.unlinkSync(path.join(ws, OWN, "old.md"));
      // The same toast twice within 4s shows once (@dc/toast).
      await sleep(4000);
      fs.renameSync(path.join(ws, OWN, "conf/settings.json"), path.join(ws, OWN, "conf/other.json"));
      await eye(page, `${OWN}/conf/settings.json`).tap();
      assert(await said(page) === GONE, "another sentence");
      await sheetShut(page);
      fs.renameSync(path.join(ws, OWN, "conf/other.json"), path.join(ws, OWN, "conf/settings.json"));
    });

    await check("a slow file shows that it loads, from the tap on its eye, not while a question stands", async () => {
      await page.route("**/chat-files*.js", async (route) => { await sleep(1200); await route.continue(); });
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]");
      await slowly(page, 1500);
      const report = eye(page, `${OWN}/report.md`);
      await report.tap();
      await turns(report);
      await named(page, "report.md");
      assert(await report.getAttribute("aria-busy") === null, "the eye still turns");
      await opened(page, `${OWN}/report.md`);
      assert(await page.isHidden(NOTE), "it still loads");
      await page.unroute("**/chat-files*.js");
      await page.tap("[data-file-edit]");
      await until("the caret", () => page.evaluate(() => !!document.activeElement.closest(".cm-content")));
      await page.keyboard.type("DRAFT ");
      await sheetShut(page);
      await eye(page, `${OWN}/prices.csv`).tap();
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      await sleep(600);
      assert(await page.isHidden(NOTE) && await page.locator("a[aria-busy]").count() === 0, "it loads while the question stands");
      await page.tap(".swal2-confirm");
      await named(page, "prices.csv");
      await opened(page, `${OWN}/prices.csv`);
      await page.tap("[data-file-back]");
      await sheetShut(page);
    });

    await check("the look for a missing file shows on its link, a later tap ends it", async () => {
      const link = page.locator(`${ANSWERED} [data-chat-file-gone]`);
      const heard = () => page.locator('body > [role="status"].visually-hidden', { hasText: "Loading old.md" }).count();
      await link.tap();
      await turns(link);
      assert(await heard() === 1, "nothing to hear");
      assert(await said(page) === GONE, "another sentence");
      assert(await link.getAttribute("aria-busy") === null && await heard() === 0, "it still loads");
      await sleep(4000);
      await link.tap();
      await turns(link);
      await eye(page, `${OWN}/prices.csv`).tap();
      await until("the link at rest", async () => (await link.getAttribute("aria-busy")) === null, 1000);
      await opened(page, `${OWN}/prices.csv`);
      await sleep(1200);
      assert(await page.locator(".dc-toast").count() === 0, "the first tap still spoke");
      await atOnce(page);
      await page.tap("[data-file-back]");
      await sheetShut(page);
    });

    await check("no character of a control reaches a quote, a selection or the clipboard", async () => {
      const [quote, selection] = await page.evaluate(async (scope) => {
        const { readMessageQuote } = await import("@dc/chat-quote");
        const bubble = document.querySelector(scope);
        const range = document.createRange();
        range.selectNodeContents(bubble.querySelector("[data-assistant-text] > p"));
        getSelection().removeAllRanges();
        getSelection().addRange(range);
        return [readMessageQuote(bubble), getSelection().toString()];
      }, ANSWERED);
      const words = "The files are report.md, prices.csv and settings.json, all new.";
      assert(quote.startsWith(`${words}\n\n- a long label for a long name of a report\n- pack.zip and paper.pdf`), `the quote reads ${quote}`);
      assert(selection === words, `the selection reads ${selection}`);
      assert(!/[\ue000-\uf8ff]|Open/.test(quote), "a glyph in the quote");
      await page.evaluate(() => getSelection().removeAllRanges());
      // A tap on the button within LATE_TAP_MS after a selection still quotes it.
      await sleep(400);
    });

    await check("the user's message: a path in its words and an attached file", async () => {
      await page.setInputFiles("input[data-assistant-file]", [{ name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("my notes\n") }, { name: "raw.bin", mimeType: "application/octet-stream", buffer: Buffer.from([0, 1]) }]);
      await until("the uploads", async () => await page.locator("[data-assistant-attachment-remove]").count() === 2);
      await say(page, `Look at ${OWN}/main.go`);
      const mine = '[data-role="user"]:has([data-assistant-file="notes.txt"])';
      await eye(page, "user-upload/notes.txt", mine).waitFor();
      assert(await page.locator(`${mine} [data-chat-file-open]`).count() === 2, "the wrong controls");
      await eye(page, "user-upload/notes.txt", mine).tap();
      await opened(page, "user-upload/notes.txt");
      await sheetShut(page);
      await until("the turn's end", () => page.evaluate(() => !document.querySelector('[data-state="streaming"]')));
    });

    await check("a message paged in and a job's report open their files", async () => {
      const file = path.join(dir, "transcript.json");
      const doc = JSON.parse(fs.readFileSync(file, "utf8"));
      const stamp = (i) => new Date(Date.UTC(2026, 10, 1) + i * 60000).toISOString();
      const old = Array.from({ length: 120 }, (_, i) => ({ id: `old-${i}`, createdAt: stamp(i), state: "complete", ...(i % 2 ? { role: "assistant", runId: `r${i}`, content: `Answer ${i}: [main.go](${OWN}/main.go).` } : { role: "user", content: `Question ${i}` }) }));
      old.push({ id: "report-1", createdAt: stamp(121), state: "complete", role: "cockpit", content: `Done, see [report.md](${OWN}/report.md). ${"More words. ".repeat(30)}`, note: { source: "check", headline: "DONE: build", verdict: "done", terminal: "c0ffee00", name: "build", project: "demo" } });
      doc.messages = [...old, ...doc.messages];
      doc.messageCount = doc.messages.length;
      fs.writeFileSync(`${file}.seed`, JSON.stringify(doc), { mode: 0o600 });
      fs.renameSync(`${file}.seed`, file);
      await openThread(page, home);
      assert(await page.locator("#message-old-31").count() === 0, "the old message is there from the start");
      await until("the old message", async () => {
        await page.evaluate(() => { document.querySelector("[data-assistant-scroll]").scrollTop = 0; });
        return page.locator("#message-old-31 [data-chat-file-open]").count();
      });
      await eye(page, `${OWN}/main.go`, "#message-old-31").tap();
      await opened(page, `${OWN}/main.go`);
      await sheetShut(page);
      const fold = page.locator("#message-report-1 [data-assistant-note-fold]");
      if (await fold.getAttribute("aria-expanded") === "false") await fold.tap();
      await eye(page, `${OWN}/report.md`, "#message-report-1").tap();
      await opened(page, `${OWN}/report.md`);
      await sheetShut(page);
    });

    await check("on the desktop it opens beside the thread, unfolds the aside and takes the keyboard", async () => {
      const desk = await L.newDesktop(browser, "chromium");
      const dp = await desk.newPage();
      dp.setDefaultTimeout(10000);
      L.wirePage(dp, bag);
      await L.login(dp);
      await openThread(dp, home);
      await eye(dp, `${OWN}/report.md`).click();
      await opened(dp, `${OWN}/report.md`);
      await dp.click("[data-fold-aside]");
      assert(!(await dp.isVisible("#assistant-aside")), "the aside did not fold");
      await eye(dp, `${OWN}/prices.csv`).focus();
      await dp.keyboard.press("Enter");
      await opened(dp, `${OWN}/prices.csv`);
      const popup = desk.waitForEvent("page");
      await eye(dp, `${OWN}/report.md`).click({ modifiers: ["Control"] });
      const tab = await popup;
      await tab.waitForURL(/\/editor\?/);
      assert(tab.url() === `${home}/editor?file=${encodeURIComponent(`${OWN}/report.md`)}`, `Ctrl opens ${tab.url()}`);
      await tab.close();
      await opened(dp, `${OWN}/prices.csv`);
      await dp.evaluate((scope) => {
        const range = document.createRange();
        range.selectNodeContents(document.querySelector(`${scope} [data-assistant-text] > p`));
        getSelection().removeAllRanges();
        getSelection().addRange(range);
      }, ANSWERED);
      await dp.keyboard.press("Control+c");
      const copied = await dp.evaluate(async () => {
        const [item] = await navigator.clipboard.read();
        return [await navigator.clipboard.readText(), await (await item.getType("text/html")).text()];
      });
      assert(copied[0] === "The files are report.md, prices.csv and settings.json, all new." && !copied[1].includes("chat-file"), `copied ${JSON.stringify(copied)}`);
      await dp.setViewportSize({ width: 1000, height: 800 });
      await eye(dp, `${OWN}/report.md`).click();
      await opened(dp, `${OWN}/report.md`);
      await until("the focus on Back", () => dp.evaluate(() => document.activeElement.hasAttribute("data-file-back")));
      await dp.keyboard.press("Escape");
      await until("the focus back on the control", () => dp.evaluate(() => document.activeElement.hasAttribute("data-chat-file-open")));

      await dp.keyboard.press("Enter");
      await opened(dp, `${OWN}/report.md`);
      await until("the sheet's focus", () => dp.evaluate(() => document.activeElement.hasAttribute("data-file-back")));
      await dp.click("[data-file-edit]");
      await until("the caret", () => dp.evaluate(() => !!document.activeElement.closest(".cm-content")));
      await dp.keyboard.type("DRAFT ");
      await dp.click("#assistant-aside .btn-close");
      await until("the closed sheet", () => dp.evaluate(() => !document.querySelector("#assistant-aside").checkVisibility({ visibilityProperty: true })));
      const ask = async () => {
        await eye(dp, `${OWN}/prices.csv`).focus();
        await dp.keyboard.press("Enter");
        await dp.waitForSelector("#assistant-aside.show");
        await until("the focus on Discard", () => dp.evaluate(() => document.activeElement.matches(".swal2-confirm")));
      };
      await ask();
      await dp.keyboard.press("Tab");
      assert(await dp.evaluate(() => document.activeElement.matches(".swal2-cancel")), "Tab left the question");
      await dp.keyboard.press("Escape");
      await dp.waitForSelector(".swal2-popup", { state: "detached" });
      await opened(dp, `${OWN}/report.md`);
      assert((await dp.innerText("dc-file-view .cm-content")).startsWith("DRAFT"), "the edit is gone");
      await dp.click("#assistant-aside .btn-close");
      await until("the closed sheet", () => dp.evaluate(() => !document.querySelector("#assistant-aside").checkVisibility({ visibilityProperty: true })));
      await ask();
      await sleep(250);
      await dp.keyboard.press("Enter");
      await opened(dp, `${OWN}/prices.csv`);
      await desk.close();
    });

    await check("in an editor tab it opens in the editor's sheet", async () => {
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("[data-editor-tree]", { state: "attached" });
      await sleep(800);
      await page.keyboard.press("Control+i");
      await page.locator("[data-editor-sheet] .dropdown-item", { hasText: "The files are" }).first().tap();
      const item = page.locator(".dropdown-item:visible", { hasText: /^\s*Open\s*$/ }).first();
      await item.waitFor({ timeout: 2000 }).then(() => item.tap()).catch(() => {});
      const box = `.editor-assistant-box ${ANSWERED}`;
      await slowly(page, 900);
      for (const rel of [`${OWN}/report.md`, `${OWN}/prices.csv`]) {
        await eye(page, rel, box).tap();
        await named(page, path.basename(rel));
        await opened(page, rel);
        assert(await page.locator("[data-editor-sheet] dc-file-view").count() === 1, "not in the sheet");
        await page.tap("[data-editor-sheet-close]");
      }
      await atOnce(page);
      await page.locator(`${box} [data-chat-file-gone]`).tap();
      assert(await said(page) === GONE, "another sentence");
    });

    await check("a guest opens a live answer's file in the guest's Files tab, inside the link", async () => {
      const made = await act(page, "/settings/sharing/new", { name: `chat-files-${TAG}`, assistant: id, amount: "1", unit: "hours" });
      const link = (made.text.match(/value="[^"]*(\/share\/[^"]+)"/) || [])[1];
      assert(link, `no link: ${made.status}`);
      const guestCtx = await L.newMobile(browser);
      const guest = await guestCtx.newPage();
      guest.setDefaultTimeout(10000);
      L.wirePage(guest, bag);
      const base = `${link}/assistants/${id}`;
      await openThread(guest, BASE + base);
      await openThread(page, home);
      await say(page, `ECHO_ANSWER\nFresh: [settings](${OWN}/conf/settings.json) and [gone](${OWN}/never.md).\nEnd.`);
      const fresh = '[data-role="assistant"]:has-text("Fresh:")';
      await slowly(guest, 900);
      await eye(guest, `${OWN}/conf/settings.json`, fresh).tap();
      await named(guest, "settings.json");
      await opened(guest, `${OWN}/conf/settings.json`);
      assert(await guest.locator("[data-file-edit], [data-file-save], [data-file-editor]").count() === 0, "a control that writes");
      await sheetShut(guest);
      await atOnce(guest);
      await guest.locator(`${fresh} [data-chat-file-gone]`).tap();
      assert(await said(guest) === GONE, "another sentence");
      write(`${OWN}/never.md`, "# Now\n");
      await guest.locator(`${fresh} [data-chat-file-gone]`).tap();
      await opened(guest, `${OWN}/never.md`);
      await sheetShut(guest);
      const hrefs = await guest.locator("[data-chat-file-open], [data-chat-file-gone]").evaluateAll((all) => all.map((each) => each.getAttribute("href")));
      assert(hrefs.every((href) => href.startsWith(`${base}/`)), `out of the link: ${hrefs}`);
      const raw = await guest.request.get(BASE + hrefs[0]);
      assert(raw.status() === 200 && raw.headers()["content-security-policy"] === "sandbox", `the address answers ${raw.status()}`);
      await guestCtx.close();
    });
  } finally {
    page.on("dialog", (dialog) => void dialog.accept().catch(() => {}));
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await ctx.close();
  }
}

L.runFeature("assistant-chat-files", feature);
