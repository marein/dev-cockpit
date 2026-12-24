const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The copy button of a fenced code block in an assistant's thread (codeCopy in
// internal/markdown, @dc/chat-code, chat-code.css), chromium. A tap, a click
// and the keyboard put exactly the code on the clipboard. A copy shows a check
// mark, a refused one a toast. The button stands in a column of its own beside
// the code, only the code scrolls and the box is as large as without it. A
// selection dragged into the column ends with its line. The button works in an
// answer still being written, a folded note, a message paged in, after a reload
// and for a guest of a read only link. A quote, a selection and a message's text
// hold nothing of it.
//
// The instance is one of the shape of assistant.js (tests/e2e/fakes ahead of
// the real CLIs on PATH, a scratch HOME) with its state directory mounted:
//
//   -v <state-dir>:/state -e STATE_DIR=/state
//
// Gotchas:
// - the runner writes the thread into the transcript the way the store does,
// - ECHO_ANSWER streams the prompt a line at a time, 0.4 s apart,
// - ECHO_SPLIT leaves what follows its ¦ unrendered for 3 s,
// - Playwright hides scrollbars, the scroller is read by its client box.

const TAG = Date.now().toString(36).slice(-5);
const GO = 'package main\n\nimport "fmt"\n\nfunc main() {\n\tif a < b && c != \'x\' {\n\t\tfmt.Println("Hallo &amp; Markdown")\n\t}\n\n\t// two spaces:  end\n}';
const WIDE = `docker run --rm -v "$PWD":/app -w /app golang:1.26 sh -c '${"go vet ./... && ".repeat(6)}true' # the end\nshort`;
const TALL = Array.from({ length: 40 }, (_, i) => `line ${i}`).join("\n");
const UNDER = "0123456789".repeat(4) + "ABCDEF";
const BLOCKS = [GO, "go test ./...", WIDE, "if true; then\n\techo hi\nfi", "quoted code", TALL, UNDER];
const [, ONE, , LISTED, QUOTED] = BLOCKS;
const indent = (text, by) => text.split("\n").map((line) => by + line).join("\n");
const fence = (code, language = "") => `\`\`\`${language}\n${code}\n\`\`\``;
const ANSWER = [
  "The program, `inline` too:", fence(GO, "go"), "One line:", fence(ONE, "sh"), "Wide:", fence(WIDE),
  `1. In a list:\n\n${indent(fence(LISTED), "   ")}`, indent(`In a quote:\n\n${fence(QUOTED)}`, "> "),
  "Tall:", fence(TALL), "Under the button:", fence(UNDER), "The end.",
].join("\n\n");
const PLACES = [
  fence("first in the message"), `- ${indent(fence("first in an item"), "  ").trim()}\n- Words\n\n${indent(fence(WIDE), "  ")}`,
  indent(`${fence("first in a quote")}\n\nWords\n\n- Item\n\n${indent(fence("in a list in a quote"), "  ")}`, "> "),
  `1. Item\n\n${indent(fence("in a quote in a list"), "   > ")}`, "Words", fence("last in the message"),
].join("\n\n");
// A fenced block of each kind, cut at its ¦, the code a copy holds then and, where
// it differs, the code once the answer is finished.
const SPLITS = [
  ["a quote", "> ```sh\n> one\n> tw¦o\n>\n> > a quote of its own\n>   and spaces\n> ```\n> Words", "one\ntwo\n\n> a quote of its own\n  and spaces"],
  ["a list", "1. Run:\n\n   ```sh\n   one\n   tw¦o\n\n   > a quote of its own\n     and spaces\n   ```\n\n   Words", "one\ntwo\n\n> a quote of its own\n  and spaces"],
  ["a quote in a list", "- Run:\n\n  > ```sh\n  > one\n  > tw¦o\n  > > a quote of its own\n  >   and spaces\n  > ```\n  > Words", "one\ntwo\n> a quote of its own\n  and spaces"],
  ["a longer fence", "````md\n```go\nx ¦:= 1\n```\n> a quote\n````\n\nWords", "```go\nx := 1\n```\n> a quote"],
  ["tildes around backticks", "~~~md\n```\nx¦\n```\n  end\n~~~\nWords", "```\nx\n```\n  end"],
  ["a quote that ends without a fence", "> ```\n> on¦e\n\nWords", "one"],
  ["a list, cut before an indent", "1. Run:\n\n   ```sh\n   one\n¦   two\n     three\n   ```\n\n   Words", "one\ntwo\n  three"],
  ["a list, cut in an indent", "1. Run:\n\n   ```sh\n   one\n ¦  two\n   ```\n\n   Words", "one\ntwo"],
  ["a quote, cut before its mark", "> ```sh\n> one\n¦> two\n> ```\n> Words", "one\ntwo"],
  ["a quote in a list, cut before its mark", "- Run:\n\n  > ```sh\n  > one\n  ¦> two\n  > ```\n  > Words", "one\ntwo"],
  ["a list in a quote, cut at a line start", "> - ```sh\n>   one\n¦>   two\n>   ```\n>\n> Words", "one\ntwo"],
  ["a list that ends at the cut", "- ```\n  one\n¦Words", "one"],
  ["half a fence", "```\none\ntwo\n`¦`", "one\ntwo", "one\ntwo\n``"],
  ["half a fence in a quote", "> ```\n> one\n>¦ ``", "one", "one\n``"],
];
const LONG = "The coder wrote every file it was about and the tests it left running came back green. ".repeat(3);
const NOTE_CODE = "make build\nmake test";
const OLD_CODE = "SELECT *\nFROM old;";
const SEEDED = 60;
const sid = (i) => `code-${String(i).padStart(3, "0")}`;
const [OLD, PLACED, NOTE, AUTO, SHOWN] = [2, SEEDED - 5, SEEDED - 4, SEEDED - 3, SEEDED - 1].map(sid);

async function act(page, url, fields) {
  const res = await page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams({ ...values, csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const answer = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { ok: answer.ok, status: answer.status, text: await answer.text() };
  }, [url, fields]);
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text;
}

function seed(id) {
  const file = path.join(process.env.STATE_DIR, "assistant", "instances", id, "transcript.json");
  const doc = JSON.parse(fs.readFileSync(file, "utf8"));
  const kinds = {
    [OLD]: { role: "assistant", content: `Old:\n\n${fence(OLD_CODE, "sql")}` },
    [PLACED]: { role: "assistant", content: PLACES },
    [NOTE]: { role: "cockpit", content: `${LONG}\n\n${fence(NOTE_CODE)}`, note: { source: "check", headline: "DONE: build", verdict: "done", terminal: "c0ffee00", name: "build", project: "demo" } },
    [AUTO]: { role: "assistant", content: `${LONG}\n\n${fence(NOTE_CODE)}`, auto: true, origin: { source: "event", headline: "Nightly run", verdict: "tick", trigger: "t1", task: "Report it.", count: 1 } },
    [SHOWN]: { role: "assistant", content: ANSWER },
  };
  doc.messages = Array.from({ length: SEEDED }, (_, i) => ({
    id: sid(i), createdAt: new Date(Date.UTC(2026, 10, 1, 8, i)).toISOString(), state: "complete",
    ...(kinds[sid(i)] || (i % 2 ? { role: "assistant", content: `Answer ${i}` } : { role: "user", content: `Question ${i}` })),
  }));
  doc.messageCount = doc.messages.length;
  fs.writeFileSync(`${file}.seed`, JSON.stringify(doc), { mode: 0o600 });
  fs.renameSync(`${file}.seed`, file);
}

async function openThread(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat [data-share-log]");
  await sleep(500);
}

const clip = (page) => page.evaluate(() => navigator.clipboard.readText());
const clear = (page) => page.evaluate(() => navigator.clipboard.writeText("nothing yet"));
const buttons = (page, id) => page.locator(`[data-message-id="${id}"] [data-code-copy]`);
const same = (got, want, where) => assert(got === want, `${where}: the clipboard holds ${JSON.stringify(got)}, not ${JSON.stringify(want)}`);
const copied = (button) => button.and(button.page().locator('[data-copied][aria-label="Copied"]')).locator(".ti-check").waitFor({ state: "visible" });

async function copies(page, button, want, where, { tap = true } = {}) {
  await clear(page);
  await button.scrollIntoViewIfNeeded();
  if (tap) await button.tap();
  else await button.click();
  await copied(button);
  same(await clip(page), want, where);
}

async function send(page, text) {
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
}

const LIVE = '[data-role="assistant"][data-state="streaming"]';
const lastDone = (page) => page.waitForFunction(() => [...document.querySelectorAll('[data-role="assistant"]')].pop()?.dataset.state === "complete", null, { timeout: 30000 });

L.runFeature("assistant-code", async ({ browser, page, run, mobilePage, bag }) => {
  assert(process.env.STATE_DIR && fs.existsSync(path.join(process.env.STATE_DIR, "assistant")), "the instance's state directory is not mounted at STATE_DIR, see the header");
  const phone = await mobilePage();
  for (const p of [page, phone]) p.setDefaultTimeout(10000);
  await phone.context().grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE });
  await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
  const id = JSON.parse(await act(page, "/assistants/new", { form: "new", coder: "claude" })).id;
  const home = `${BASE}/assistants/${id}`;
  let link = "";
  seed(id);

  try {
    await run("one tap on a phone copies each block exactly as written, with a check mark, and inline code has no button", async () => {
      await openThread(phone, home);
      assert(await buttons(phone, SHOWN).count() === BLOCKS.length, "not one button per block");
      for (let i = 0; i < BLOCKS.length; i++) await copies(phone, buttons(phone, SHOWN).nth(i), BLOCKS[i], `block ${i}`);
      await sleep(1700);
      assert(await phone.locator("[data-copied]").count() === 0, "a check mark stays");
      assert(await buttons(phone, SHOWN).first().getAttribute("aria-label") === "Copy code", "the button lost its name");
    });

    await run("a tap keeps the message box focused and what was copied pastes into it as it was", async () => {
      await phone.tap("[data-assistant-input]");
      await copies(phone, buttons(phone, SHOWN).first(), GO, "beside the box");
      assert(await phone.evaluate(() => document.activeElement.matches("[data-assistant-input]")), "the box lost the focus");
      await phone.keyboard.press("Control+V");
      assert(await phone.inputValue("[data-assistant-input]") === GO, "the box holds something else");
      await phone.fill("[data-assistant-input]", "");
      await sleep(400);
    });

    await run("the button stands in a column of its own beside the code, only the code scrolls and the box looks as without it, wherever it stands, in light and dark", async () => {
      for (const p of [phone, page]) {
        await openThread(p, home);
        for (const theme of ["light", "dark"]) {
          const read = await p.evaluate(([ids, look]) => {
            document.documentElement.setAttribute("data-bs-theme", look);
            const at = (el) => { const r = el.getBoundingClientRect(); return [r.left, r.top, r.width, r.height].map((n) => Math.round(n * 10) / 10); };
            return ids.flatMap((id) => [...document.querySelectorAll(`[data-message-id="${id}"] .dc-code`)]).map((box) => {
              box.scrollIntoView({ block: "center" });
              const [button, code, message] = [box.querySelector("button"), box.querySelector("code"), box.closest("[data-assistant-message]")];
              const edge = box.getBoundingClientRect();
              const end = () => code.getBoundingClientRect().left + code.clientLeft + code.clientWidth;
              const column = edge.right - end();
              const seen = [[0, 0], [0.5, 0], [1, 0], [1, 1], [0, 0.5]].map(([x, y]) => {
                code.scrollTo(x * code.scrollWidth, y * code.scrollHeight);
                const [b, c] = [button.getBoundingClientRect(), box.getBoundingClientRect()];
                return `${Math.round(b.top - c.top)},${Math.round(c.right - b.right)},${b.left < end()}`;
              });
              const words = document.createRange();
              words.selectNodeContents(code);
              code.scrollTo(code.scrollWidth, 0);
              const gap = end() - Math.max(...[...words.getClientRects()].map((r) => r.right));
              code.scrollTo(0, 0);
              const looks = () => {
                const style = getComputedStyle(box);
                return JSON.stringify([at(box), at(message), at(box.parentElement), style.backgroundColor, style.borderRadius, style.margin, style.color]);
              };
              const top = box.scrollTop + box.scrollLeft;
              const has = looks();
              box.classList.remove("dc-code");
              button.style.display = "none";
              const plain = looks();
              button.style.display = "";
              box.classList.add("dc-code");
              return { text: code.textContent.slice(0, 20), seen, gap, column, top, has, plain, sideways: code.scrollWidth - code.clientWidth, down: code.scrollHeight - code.clientHeight, clips: getComputedStyle(code).overflow };
            });
          }, [[PLACED, SHOWN], theme]);
          assert(read.length === BLOCKS.length + 7, `${read.length} boxes`);
          for (const box of read) {
            const where = `${theme}, "${box.text}"`;
            assert(box.seen.every((at) => at === "8,4,false"), `${where}: the button moved or code stands in its column, ${box.seen.join(" ")}`);
            assert(box.clips === "auto" && box.gap > -1 && box.top === 0, `${where}: the code is not cut at the column, ${box.clips} ${box.gap} ${box.top}`);
            assert(box.column <= 44, `${where}: the column is ${box.column}px wide`);
            assert(box.has === box.plain, `${where}: ${box.has} with the button, ${box.plain} without`);
          }
          const of = (text) => read.filter((box) => text.startsWith(box.text));
          assert(of(WIDE).length === 2 && of(WIDE).every((box) => box.sideways > 100) && of(TALL)[0].down > 100, "a wide or the tall block does not scroll");
        }
      }
    });

    await run("the mouse and the keyboard copy, a click keeps the selection and its toolbar", async () => {
      await openThread(page, home);
      await copies(page, buttons(page, SHOWN).nth(0), GO, "a click", { tap: false });
      await buttons(page, SHOWN).nth(0).focus();
      await page.keyboard.press("Tab");
      assert(await page.evaluate(() => document.activeElement.matches("[data-code-copy]")), "Tab does not reach the next button");
      await clear(page);
      await page.keyboard.press("Enter");
      await copied(buttons(page, SHOWN).nth(1));
      same(await clip(page), ONE, "Enter");
      await clear(page);
      await page.keyboard.press("Space");
      await sleep(150);
      same(await clip(page), ONE, "Space");
      const words = page.locator(`[data-message-id="${SHOWN}"] [data-assistant-text] > p`).nth(1);
      await words.scrollIntoViewIfNeeded();
      const box = await words.boundingBox();
      await page.mouse.move(box.x + 1, box.y + box.height / 2);
      await page.mouse.down();
      await page.mouse.move(box.x + 60, box.y + box.height / 2, { steps: 4 });
      await page.mouse.up();
      const pop = page.locator("[data-assistant-quote-pop]:not([data-assistant-aside] *)");
      await pop.waitFor({ state: "visible" });
      const chosen = await page.evaluate(() => String(getSelection()));
      await copies(page, buttons(page, SHOWN).nth(1), ONE, "beside a selection", { tap: false });
      await sleep(150);
      assert(await pop.isVisible() && await page.evaluate(() => String(getSelection())) === chosen && chosen, "the selection or its toolbar went");
      await page.evaluate(() => { navigator.clipboard.writeText = () => Promise.reject(new Error("no")); });
      await buttons(page, SHOWN).nth(0).click();
      await copied(buttons(page, SHOWN).nth(0));
      await sleep(150);
      same(await clip(page), GO, "without the clipboard API");
      assert(await pop.isVisible() && await page.evaluate(() => String(getSelection())) === chosen, "the copy without the clipboard API dropped the selection");
      await page.keyboard.press("Escape");
    });

    await run("a selection dragged into the column of the button, onto it or past the box ends with its line, on both widths", async () => {
      const wide = page.viewportSize();
      try {
        for (const size of [wide, { width: 390, height: 844 }]) {
          await page.setViewportSize(size);
          await openThread(page, home);
          for (const [code, line] of [[GO, "package main"], [GO, 'import "fmt"'], [GO, "func main() {"], [LISTED, "if true; then"]]) {
            const at = await page.evaluate(([mid, i, text]) => {
              const box = document.querySelectorAll(`[data-message-id="${mid}"] .dc-code`)[i];
              box.scrollIntoView({ block: "center" });
              const node = box.querySelector("code").firstChild;
              const words = document.createRange();
              words.setStart(node, node.data.indexOf(text));
              words.setEnd(node, node.data.indexOf(text) + text.length);
              const rect = words.getBoundingClientRect();
              return { left: rect.left + 0.5, y: rect.top + rect.height / 2, right: box.getBoundingClientRect().right };
            }, [SHOWN, BLOCKS.indexOf(code), line]);
            for (const dx of [-36, -20, -6, -1, 1, 6]) {
              await page.evaluate(() => {
                getSelection().removeAllRanges();
                document.querySelectorAll(".dc-code > code").forEach((el) => { el.scrollLeft = 0; });
              });
              await page.mouse.move(at.left, at.y);
              await page.mouse.down();
              await page.mouse.move(at.right + dx, at.y, { steps: 4 });
              await page.mouse.up();
              const got = await page.evaluate(() => String(getSelection()));
              assert(got.replace(/\n$/, "") === line, `${size.width}px, ${dx}px from the edge: "${line}" selects ${JSON.stringify(got)}`);
            }
          }
        }
      } finally {
        await page.setViewportSize(wide);
      }
    });

    await run("a refused copy says so and shows no check mark", async () => {
      await openThread(phone, home);
      await phone.evaluate(() => {
        navigator.clipboard.writeText = () => Promise.reject(new Error("no"));
        document.execCommand = () => false;
      });
      await buttons(phone, SHOWN).nth(1).tap();
      await phone.locator(".dc-toast", { hasText: "Clipboard is not available." }).waitFor({ state: "visible" });
      assert(await phone.locator("[data-copied]").count() === 0, "a check mark without a copy");
    });

    await run("no trace of the button and its column in a quote of the message, a selection over it or its text", async () => {
      await openThread(page, home);
      const without = await page.evaluate(async (mid) => {
        const { readMessageQuote } = await import("@dc/chat-quote");
        const bubble = document.querySelector(`[data-message-id="${mid}"]`);
        const body = bubble.querySelector("[data-assistant-text]");
        const read = () => { getSelection().selectAllChildren(body); return [readMessageQuote(bubble), String(getSelection()), body.textContent]; };
        const has = read();
        const gone = [...body.querySelectorAll("[data-code-copy]")].map((b) => [b, b.parentNode]);
        gone.forEach(([b, box]) => { b.remove(); box.classList.remove("dc-code"); });
        const bare = read();
        gone.forEach(([b, box]) => { box.append(b); box.classList.add("dc-code"); });
        getSelection().selectAllChildren(body);
        return has.map((text, i) => text === bare[i] && text.length > 100);
      }, SHOWN);
      assert(without.every(Boolean), `the words differ with the button: quote, selection, text ${without}`);
      await page.keyboard.press("Control+C");
      const html = await page.evaluate(async () => {
        const [item] = await navigator.clipboard.read();
        return item.types.includes("text/html") ? (await item.getType("text/html")).text() : "";
      });
      assert(html.includes("<pre") && !/<button|ti-copy|Copy code/.test(html), "the button is on the clipboard of a selection");
    });

    await run("folded notes once open, a message paged in and a reload have it", async () => {
      await openThread(phone, home);
      for (const mid of [NOTE, AUTO]) {
        const fold = phone.locator(`[data-message-id="${mid}"] [data-assistant-note-fold]`);
        await fold.scrollIntoViewIfNeeded();
        assert(!(await buttons(phone, mid).isVisible()), "the note stands open");
        await fold.tap();
        await buttons(phone, mid).waitFor({ state: "visible" });
        await sleep(400);
        await copies(phone, buttons(phone, mid), NOTE_CODE, mid);
      }
      const end = Date.now() + 15000;
      while (!(await buttons(phone, OLD).count())) {
        assert(Date.now() < end, "the old message never came");
        await phone.evaluate(() => { document.querySelector("[data-assistant-scroll]").scrollTop = 0; });
        await sleep(200);
      }
      await copies(phone, buttons(phone, OLD), OLD_CODE, "paged in");
      await phone.reload({ waitUntil: "domcontentloaded" });
      await phone.waitForSelector("dc-assistant[ready]");
      await sleep(500);
      await copies(phone, buttons(phone, SHOWN).nth(1), ONE, "after a reload");
    });

    await run("in an answer still being written the button stands still, a click copies the code so far and a press held until the answer ends copies too", async () => {
      await openThread(page, home);
      const lines = Array.from({ length: 12 }, (_, i) => (i ? `step ${i}` : `step 0 ${"and on ".repeat(40)}end`));
      await send(page, `ECHO_ANSWER\nFirst:\n\n${fence(lines.join("\n"))}\n\nThen words.\n\nMore words.\n\nMore words.\n\nThe last ones.`);
      const button = page.locator(`${LIVE} [data-code-copy]`);
      await button.waitFor({ state: "visible" });
      await page.evaluate((at) => {
        const node = document.querySelector(at);
        const top = () => Math.round(node.getBoundingClientRect().top - node.closest("[data-assistant-message]").getBoundingClientRect().top);
        const seen = { first: top(), frames: 0, moved: 0, gone: 0 };
        window.__seen = seen;
        const read = () => {
          if (!document.querySelector(at)) return;
          seen.frames += 1;
          if (!node.isConnected) seen.gone += 1;
          else if (top() !== seen.first) seen.moved += 1;
          requestAnimationFrame(read);
        };
        read();
      }, `${LIVE} [data-code-copy]`);
      const code = page.locator(`${LIVE} .dc-code > code`);
      await page.waitForFunction((at) => document.querySelector(at)?.textContent.includes("end"), `${LIVE} .dc-code > code`);
      await code.evaluate((node) => { node.scrollLeft = 120; });
      await sleep(900);
      await clear(page);
      await button.click();
      await copied(button);
      const part = await clip(page);
      assert(part.startsWith("step 0") && lines.join("\n").startsWith(part) && !part.endsWith("\n"), `the copy of a growing block holds ${JSON.stringify(part)}`);
      await sleep(800);
      assert(await button.getAttribute("data-copied") !== null, "the next text took the check mark away");
      await page.waitForFunction((at) => document.querySelector(at)?.textContent.includes("Then words"), `${LIVE} [data-assistant-text]`);
      assert(await code.evaluate((node) => node.scrollLeft) === 120, "the next text scrolled the code back");
      await clear(page);
      // Scroll up first, at its end the thread follows the answer and moves the button.
      await page.mouse.wheel(0, -120);
      await sleep(300);
      const box = await button.boundingBox();
      await page.mouse.move(box.x + 16, box.y + 16);
      await page.mouse.down();
      await lastDone(page);
      await sleep(200);
      await page.mouse.up();
      await sleep(200);
      same(await clip(page), lines.join("\n"), "a press held until the answer ends");
      const seen = await page.evaluate(() => window.__seen);
      assert(seen.frames > 50 && !seen.gone && !seen.moved, `the button did not stand still: ${JSON.stringify(seen)}`);
    });

    await run("a guest of a read only link copies on a phone, also from an answer being written", async () => {
      const made = await act(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `code-${TAG}`, assistant: id });
      link = (made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(link, "no link was made");
      const ctx = await L.newMobile(browser);
      await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE });
      const guest = await ctx.newPage();
      L.wirePage(guest, bag);
      guest.setDefaultTimeout(10000);
      try {
        await openThread(guest, `${BASE}${new URL(link, BASE).pathname}/assistants/${id}`);
        assert(await guest.locator("[data-share-composer]").count() === 0, "the link is not read only");
        await copies(guest, buttons(guest, SHOWN).nth(0), GO, "a guest's tap");
        await copies(guest, buttons(guest, SHOWN).nth(2), WIDE, "a guest's wide block");
        await send(page, `ECHO_ANSWER\nFirst:\n\n${fence(ONE)}\n\nThen.\n\nMore.\n\nMore.\n\nEnd.`);
        const button = guest.locator(`${LIVE} [data-code-copy]`);
        await button.waitFor({ state: "visible" });
        await guest.waitForFunction((at) => document.querySelector(at)?.textContent.includes("Then."), `${LIVE} [data-assistant-text]`);
        await copies(guest, button, ONE, "a guest's tap while it is written");
        await lastDone(guest);
        const [name, source, want] = SPLITS.find(([kind]) => kind === "a list, cut before an indent");
        await send(page, `ECHO_SPLIT\n${source}`);
        await guest.waitForFunction(([at, text]) => document.querySelector(at)?.textContent === text, [`${LIVE} pre [data-assistant-tail]`, source.split("¦")[1]]);
        await copies(guest, button, want, `a guest, ${name}`);
        await lastDone(guest);
      } finally {
        await ctx.close();
      }
    });

    await run("a copy of a block whose last text is not rendered yet holds only its code, in a quote, in a list and with every kind of fence", async () => {
      await openThread(page, home);
      for (const [name, source, want, end = want] of SPLITS) {
        await send(page, `ECHO_SPLIT\n${source}`);
        const button = page.locator(`${LIVE} [data-code-copy]`);
        await button.waitFor({ state: "visible" });
        const raw = source.split("¦")[1];
        await page.waitForFunction(([at, text]) => document.querySelector(at)?.textContent === text, [`${LIVE} pre [data-assistant-tail]`, raw]);
        await copies(page, button, want, name, { tap: false });
        assert(await page.locator(`${LIVE} pre [data-assistant-tail]`).textContent() === raw, `${name}: the text was rendered before the copy`);
        await lastDone(page);
        await copies(page, page.locator('[data-role="assistant"]').last().locator("[data-code-copy]"), end, `${name}, finished`, { tap: false });
      }
    });

    await run("a redraw under a selection keeps the check mark", async () => {
      const kept = await page.evaluate(async () => {
        const { writeLive } = await import("@dc/chat-stream");
        const body = document.createElement("div");
        body.setAttribute("data-assistant-text", "");
        document.querySelector("[data-assistant-log]").append(body);
        const html = (code) => `<p>Words</p><pre class="dc-code"><code>${code}\u2060\n</code><button type="button" class="dc-code-copy" data-code-copy><i class="ti ti-copy"></i></button></pre>`;
        writeLive(body, html("a"), "");
        body.querySelector("[data-code-copy]").click();
        await new Promise((done) => { setTimeout(done, 60); });
        getSelection().selectAllChildren(body);
        writeLive(body, html("a\nb"), "");
        const has = body.querySelector("[data-code-copy]").hasAttribute("data-copied");
        body.remove();
        return has;
      });
      assert(kept, "the redraw took the check mark away");
    });
  } finally {
    if (link) {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).catch(() => {});
      const row = await page.locator("[data-share-row]", { has: page.locator(`[data-share-assistant="${id}"]`) }).getAttribute("data-share-row").catch(() => "");
      if (row) await act(page, `/settings/sharing/${row}`, { form: "revoke" }).catch(() => {});
    }
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
  }
});
