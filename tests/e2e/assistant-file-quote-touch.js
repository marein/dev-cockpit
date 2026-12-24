const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// Quotes of a file open in the Files tab, made by touch, and the bar at the foot of
// the file (@dc/file-quotes), chromium. Headless Chromium selects no text by touch,
// so the script sets the selection after a real tap. iOS drops a selection when the
// button is touched, the checks do the same by script. Needs the instance of
// assistant-files.js, takes about a minute.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Date.now().toString(36).slice(-5);
const PLAN = "assistant-files/plan.md";
const LONG = "assistant-files/deep/er/a-very-long-name-of-a-report-that-fits-on-no-phone-in-one-line.md";
const BODY = "dc-file-view [data-file-body]";
const TAKE = "[data-file-quotes-take]";
const ANSWER = "[data-file-quotes-answer]";
const EYE = "[data-assistant-watching-button]";
const MENU_PX = 72;
const TEXT = ["# Rollout plan", "", "Read this first.", "", "- Build the image", "- Push it", "", ...Array.from({ length: 40 }, (_, i) => `Passage ${i} of the rollout, long enough to wrap in the narrow aside.\n`), "The very last line."].join("\n");

const act = (page, url, fields) => page.evaluate(async ([target, values]) => {
  const res = await fetch(target, { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: new URLSearchParams(values) });
  return res.text();
}, [url, fields]);

const look = (page) => page.evaluate(([body, take]) => {
  const shown = (el) => Boolean(el?.checkVisibility({ visibilityProperty: true, opacityProperty: true }));
  const box = (el) => { const { left, top, right, bottom, width, height } = el.getBoundingClientRect(); return { left, top, right, bottom, width, height }; };
  const button = document.querySelector(take);
  const bar = document.querySelector("[data-file-quotes]");
  const file = document.querySelector(body);
  const input = document.querySelector("[data-assistant-input], [data-share-input]");
  return {
    quote: shown(button) ? box(button) : null,
    hit: shown(button) && button.contains(document.elementFromPoint(box(button).left + box(button).width / 2, box(button).top + box(button).height / 2)),
    face: `${button?.getAttribute("aria-label")} ${button?.querySelector("i").className}`,
    bar: shown(bar) ? bar.querySelector("[data-file-quotes-count]").textContent : "",
    said: shown(bar) ? bar.querySelector("[data-file-quotes-said]").textContent : "",
    cut: shown(bar) ? [...bar.children].filter((el) => el.scrollWidth > el.clientWidth + 1).length : 0,
    barBox: shown(bar) ? box(bar) : null,
    file: file && { ...box(file), at: file.scrollTop },
    tray: [...document.querySelectorAll("[data-quote-tray-body]")].map((el) => el.textContent),
    trayBox: shown(document.querySelector(".dc-quote-tray")) ? box(document.querySelector(".dc-quote-tray")) : null,
    sheet: Boolean(document.querySelector("[data-assistant-aside].show, [data-editor-sheet]:not([hidden])")),
    typing: document.activeElement === input,
    toast: [...document.querySelectorAll(".toast.show")].map((el) => el.innerText).join(),
  };
}, [BODY, TAKE]);

const until = async (page, what, holds) => {
  const end = Date.now() + 10000;
  let seen;
  do {
    seen = await look(page);
    if (holds(seen)) return seen;
    await sleep(80);
  } while (Date.now() < end);
  throw new Error(`waited in vain for ${what}: ${JSON.stringify(seen)}`);
};

// select taps the file and sets the selection by script.
async function select(page, from, to = from, { block = "center" } = {}) {
  await page.evaluate(([words, block, body]) => {
    const p = [...document.querySelectorAll(`${body} :is(h1, p, li)`)].find((el) => el.textContent.includes(words));
    p.scrollIntoView({ block });
  }, [from, block, BODY]);
  await sleep(60);
  const box = await page.locator(BODY).boundingBox();
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.evaluate(([from, to, body]) => {
    const find = (words) => {
      const walk = document.createTreeWalker(document.querySelector(body), NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode(); node; node = walk.nextNode()) if (node.data.includes(words)) return [node, node.data.indexOf(words)];
      throw new Error(`no ${words}`);
    };
    const [a, b] = [find(from), find(to)];
    getSelection().setBaseAndExtent(a[0], a[1], b[0], b[1] + to.length);
  }, [from, to, BODY]);
  await sleep(100);
}
const drop = (page) => page.evaluate(() => getSelection().removeAllRanges());

async function take(page) {
  await page.locator(TAKE).tap();
  await sleep(120);
}

const clear = async (page) => {
  await page.evaluate(() => document.querySelector("dc-assistant").quotes.clear());
  await sleep(450);
};

async function openPage(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat");
  await page.waitForFunction(() => customElements.get("dc-assistant-list") && !document.querySelector(".dc-aside-landing"));
}

async function openSheet(page) {
  await page.locator(EYE).filter({ visible: true }).tap();
  await page.waitForFunction(() => document.querySelector("[data-assistant-aside].show:not(.showing), [data-editor-sheet]:not([hidden]) [data-assistant-aside]"));
}

async function openFile(page, rel) {
  await page.locator("[data-assistant-files-tab]").tap();
  await page.waitForFunction(() => [...document.querySelectorAll("[data-files-head], dc-file-view")].some((el) => el.checkVisibility()));
  if (await page.isVisible("[data-file-back]")) await page.locator("[data-file-back]").tap();
  await page.fill("[data-assistant-files-filter]", rel);
  await page.locator(`[data-assistant-listed-file="${rel}"] [data-file-open]`).tap();
  await page.waitForSelector(`dc-file-view[data-file-path="${rel}"] :is([data-file-markdown] *, .cm-content)`);
  await sleep(200);
}

// free tells whether the button is out of reach of a menu above or below the
// visible part of the selection.
const free = (got, sel) => got.quote.top >= Math.min(sel.bottom, got.file.bottom) + MENU_PX || got.quote.bottom <= Math.max(sel.top, got.file.top) - MENU_PX;
const selected = (page) => page.evaluate(() => { const { top, bottom } = getSelection().getRangeAt(0).getBoundingClientRect(); return { top, bottom }; });

L.runFeature("assistant-file-quote-touch", async ({ browser, page, run, mobilePage, bag }) => {
  page.setDefaultTimeout(10000);
  await L.dismissUpdate(page);
  const id = JSON.parse(await act(page, "/assistants/new", { form: "new", coder: "claude" })).id;
  assert(id, "no assistant");
  const home = `${BASE}/assistants/${id}`;
  const write = (rel, text) => { const at = path.join(INSTANCES, id, "workspace", rel); fs.mkdirSync(path.dirname(at), { recursive: true }); fs.writeFileSync(at, text); };
  const project = `zzfqt${TAG}`;
  write(PLAN, TEXT);
  write(LONG, "# Report\n\nOne short passage.\n");
  write("assistant-files/main.go", "package main\n");
  await act(page, `/assistants/${id}`, { form: "message", message: `ECHO_ANSWER\nRead ${PLAN} please.\n` });
  const phone = await mobilePage();
  phone.setDefaultTimeout(10000);
  const cdp = await phone.context().newCDPSession(phone);
  const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points });
  try {
    await run("phone: a selection shows Quote, one tap quotes and nothing moves, the bar counts the quote and confirms it", async () => {
      await openPage(phone, home);
      await openSheet(phone);
      await openFile(phone, PLAN);
      let got = await look(phone);
      assert(!got.quote && !got.bar, `at rest ${JSON.stringify(got)}`);
      const full = got.file.bottom;
      await select(phone, "Passage 5 of");
      const before = await look(phone);
      assert(before.quote && before.hit && before.face === "Quote ti ti-quote" && !before.bar && before.file.bottom === full, `selected ${JSON.stringify(before)}`);
      assert(before.quote.height === (await phone.locator("[data-file-menu]").boundingBox()).height, "Quote has not the size of its neighbours");
      await take(phone);
      got = await look(phone);
      assert(got.tray.join() === "Passage 5 of" && got.bar === "Answer 1 quote" && got.said === "Quoted", `quoted ${JSON.stringify(got)}`);
      assert(got.sheet && !got.typing && got.file.at === before.file.at, "the sheet, the scroll or the focus moved");
      await until(phone, "Quote gone and the words over", (seen) => !seen.quote && !seen.said && seen.bar);
      await select(phone, "Passage 5 of");
      await take(phone);
      got = await look(phone);
      assert(got.said === "Already quoted" && got.tray.length === 1 && !(await phone.locator(".dc-quote-pulse").count()), `twice ${JSON.stringify(got)}`);
    });

    await run("phone: a tap quotes a selection iOS drops before or during it, a second tap and a tap after Esc do not", async () => {
      await clear(phone);
      const middle = async () => { const { left, top, width, height } = (await look(phone)).quote; return { x: left + width / 2, y: top + height / 2 }; };
      await select(phone, "Passage 1 of");
      const at = await middle();
      await drop(phone);
      await sleep(60);
      await phone.touchscreen.tap(at.x, at.y);
      await sleep(80);
      await phone.touchscreen.tap(at.x, at.y);
      await sleep(400);
      assert((await look(phone)).tray.join() === "Passage 1 of", `dropped before: ${(await look(phone)).tray}`);
      await select(phone, "Passage 2 of");
      await touch("touchStart", [at]);
      await drop(phone);
      await sleep(500);
      assert((await look(phone)).quote, "Quote left under the finger");
      await touch("touchEnd", []);
      await sleep(150);
      assert((await look(phone)).tray.length === 2, "dropped under the finger, no quote");
      await sleep(400);
      await select(phone, "Passage 3 of");
      await phone.keyboard.press("Escape");
      await sleep(450);
      const got = await look(phone);
      assert(!got.quote && got.sheet && got.tray.length === 2, `after Esc ${JSON.stringify(got)}`);
    });

    await run("phone: for every place of the selection, Quote is out of reach of the selection menu and can be tapped", async () => {
      await clear(phone);
      const places = new Set();
      const check = async (what) => {
        const [got, sel] = [await look(phone), await selected(phone)];
        assert(got.quote && got.hit && free(got, sel), `${what}: ${JSON.stringify([got.quote, got.file, sel, got.hit])}`);
        places.add(got.quote.top > got.file.top ? "foot" : "head");
      };
      for (const bar of [false, true]) {
        if (bar) { await select(phone, "Read this"); await take(phone); }
        for (const [from, to, block] of [["Read this", "first", "start"], ["Passage 9 of", "Passage 9 of", "end"], ["Passage 9 of", "Passage 9 of", "center"], ["Passage 9 of", "Passage 9 of", "start"], ["Passage 3 of", "Passage 20 of", "start"], ["Rollout plan", "last line.", "start"], ["The very", "last line.", "end"]]) {
          await select(phone, from, to, { block });
          await check(`${from} at ${block}`);
        }
        await select(phone, "Passage 6 of", "Passage 12 of", { block: "start" });
        for (const by of [-500, -200, 100, 400]) {
          await phone.evaluate(([body, by]) => { document.querySelector(body).scrollTop += by; }, [BODY, by]);
          await sleep(80);
          await check(`scrolled by ${by}`);
        }
      }
      assert(places.size === 2, `Quote stood at ${[...places]} alone`);
    });

    await run("phone: Answer focuses the message box with the tray in view, also after the closed sheet returned the focus", async () => {
      const link = '[data-role="assistant"] [data-chat-file-open]';
      for (const next of [EYE, link, ""]) {
        await phone.locator(ANSWER).tap();
        assert((await look(phone)).typing, "the box has no focus inside the tap");
        const got = await until(phone, "the closed sheet", (seen) => !seen.sheet);
        await sleep(100);
        assert((await look(phone)).typing && got.trayBox && got.trayBox.bottom <= 844, `before ${next}: ${JSON.stringify(await look(phone))}`);
        if (!next) break;
        await phone.locator(next).filter({ visible: true }).tap();
        await phone.waitForSelector("[data-assistant-aside].show:not(.showing) dc-file-view");
        await sleep(300);
      }
      await openSheet(phone);
      await phone.locator("[data-assistant-aside] .btn-close").tap();
      await until(phone, "the closed sheet", (seen) => !seen.sheet);
      await sleep(100);
      assert(!(await look(phone)).typing, "closing the sheet itself opens the keyboard");
      await openSheet(phone);
    });

    await run("phone: the bar counts quotes of messages, follows other devices and refuses the eleventh quote", async () => {
      await clear(phone);
      await openPage(page, home);
      await page.evaluate(() => document.querySelector('[data-role="assistant"] [data-assistant-quote-msg]').click());
      await until(phone, "the quote of a message", (seen) => seen.bar === "Answer 1 quote");
      for (let i = 0; i < 9; i += 1) {
        await select(phone, `Passage ${i} of`);
        await take(phone);
      }
      await select(phone, "Passage 30 of");
      await take(phone);
      const got = await look(phone);
      assert(got.bar === "Answer 10 quotes" && got.said === "At most 10 quotes" && !got.cut && got.tray.length === 10 && !got.toast, `the eleventh ${JSON.stringify(got)}`);
      await page.waitForFunction(() => document.querySelectorAll("[data-quote-tray-card]").length === 10);
      await page.locator("[data-quote-tray-clear]").click();
      await until(phone, "the tray cleared elsewhere", (seen) => !seen.bar && !seen.barBox);
    });

    await run("phone: closing the sheet, changing the tab and opening another file keep the quotes, unsaved text asks first", async () => {
      await select(phone, "Passage 4 of");
      await take(phone);
      await phone.locator("[data-assistant-coders-tab]").tap();
      assert(!(await look(phone)).bar, "the bar shows in another tab");
      await phone.locator("[data-assistant-files-tab]").tap();
      await phone.locator("[data-file-back]").tap();
      assert(!(await look(phone)).bar, "the bar shows under the list");
      await openFile(phone, "assistant-files/main.go");
      assert((await look(phone)).bar === "Answer 1 quote", "a code file has no bar");
      await openFile(phone, LONG);
      await select(phone, "One short");
      await take(phone);
      const got = await look(phone);
      assert(got.bar === "Answer 2 quotes" && !got.cut && got.barBox.right <= 390, `a long name ${JSON.stringify(got)}`);
      await phone.locator("[data-file-edit]").tap();
      await phone.locator("[data-file-edit-box] .cm-content").tap();
      await phone.keyboard.type("unsaved");
      await phone.evaluate(() => getSelection().selectAllChildren(document.querySelector(".cm-content")));
      await sleep(100);
      assert(!(await look(phone)).quote, "Quote shows in the edit");
      await phone.locator(ANSWER).tap();
      await until(phone, "the closed sheet", (seen) => !seen.sheet && seen.typing);
      await openSheet(phone);
      assert(await phone.evaluate(() => document.querySelector("dc-file-view").dirty), "the edit is gone");
      await phone.locator("[data-file-cancel]").tap();
      await phone.locator(".swal2-confirm").tap();
      await phone.waitForSelector("dc-file-view:not([data-file-editing])");
      assert((await look(phone)).tray.length === 2, "the discard took quotes");
    });

    await run("in landscape the bar and Quote stand inside the safe area, a wide touch screen quotes without the bar", async () => {
      const inset = { top: 0, bottom: 34, left: 47, right: 47 };
      await phone.setViewportSize({ width: 844, height: 390 });
      await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: inset });
      await select(phone, "One short");
      let got = await look(phone);
      assert(got.quote.right <= 844 - inset.right && got.quote.bottom <= 390 - inset.bottom && got.hit && got.barBox.right <= 844 - inset.right, `landscape ${JSON.stringify(got)}`);
      await cdp.send("Emulation.setSafeAreaInsetsOverride", { insets: {} });
      await drop(phone);
      await phone.setViewportSize({ width: 1366, height: 1024 });
      await openPage(phone, home);
      await clear(phone);
      await openFile(phone, PLAN);
      for (const width of ["", "200px"]) {
        await phone.evaluate((to) => (to ? document.documentElement.style.setProperty("--dc-aside-w", to) : 0), width);
        await sleep(200);
        await select(phone, "Passage 2 of");
        got = await look(phone);
        assert(got.quote && got.hit && free(got, await selected(phone)), `wide ${width} ${JSON.stringify(got)}`);
        await select(phone, "Passage 2 of", "Passage 35 of", { block: "start" });
        got = await look(phone);
        assert(got.quote && got.hit && free(got, await selected(phone)), `wide, a long selection ${width} ${JSON.stringify(got)}`);
      }
      await take(phone);
      got = await look(phone);
      assert(got.tray.length === 1 && !got.bar && got.trayBox && !got.typing, `wide, quoted ${JSON.stringify(got)}`);
      await clear(phone);
      await phone.setViewportSize({ width: 390, height: 844 });
    });

    await run("phone: an editor tab of an assistant quotes from its sheet and answers in its tab", async () => {
      await L.createProject(page, project);
      await phone.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(phone);
      await phone.waitForSelector("[data-editor-tree]", { state: "attached" });
      await sleep(500);
      await phone.keyboard.press("Control+i");
      await L.openPicked(phone, `[data-asst-pick="${id}"]`);
      await phone.waitForSelector(".editor-assistant-box dc-assistant[ready]");
      await sleep(300);
      await openSheet(phone);
      await openFile(phone, PLAN);
      await select(phone, "Passage 2 of", "Passage 35 of", { block: "start" });
      let got = await look(phone);
      assert(got.quote && got.hit && free(got, await selected(phone)), `a long selection ${JSON.stringify(got)}`);
      await take(phone);
      got = await look(phone);
      assert(got.bar === "Answer 1 quote" && got.said === "Quoted" && got.sheet && !got.typing, `quoted ${JSON.stringify(got)}`);
      await phone.locator(ANSWER).tap();
      await sleep(150);
      got = await look(phone);
      assert(!got.sheet && got.typing && got.trayBox, `answered ${JSON.stringify(got)}`);
      await clear(phone);
    });

    await run("a guest with Write has Quote and the bar, a guest who only reads has neither", async () => {
      const links = [];
      const guest = async (name, may) => {
        const made = await act(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["assistant", id], ...(may ? [["grant:write", id]] : [])]);
        const url = new URL(made.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)[0]);
        links.push(`${name} ${TAG}`);
        const visitor = await (await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })).newPage();
        L.wirePage(visitor, bag);
        await openPage(visitor, `${BASE}${url.pathname}/assistants/${id}`);
        await openSheet(visitor);
        await openFile(visitor, PLAN);
        await select(visitor, "Passage 2 of");
        return visitor;
      };
      try {
        const anna = await guest("Anna", true);
        await take(anna);
        assert((await look(anna)).bar === "Answer 1 quote", `Anna ${JSON.stringify(await look(anna))}`);
        await anna.locator(ANSWER).tap();
        await until(anna, "the guest's message box", (seen) => !seen.sheet && seen.typing && seen.trayBox);
        await anna.context().close();
        const rita = await guest("Rita", false);
        assert(await rita.locator(`${TAKE}, [data-file-quotes]`).count() === 0, "a reader is offered a quote");
        await rita.context().close();
      } finally {
        await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
        const rows = await page.$$eval("[data-share-row]", (all) => all.map((row) => [row.dataset.shareRow, row.textContent]));
        for (const [link] of rows.filter(([, text]) => links.some((name) => text.includes(name)))) await act(page, `/settings/sharing/${link}`, { form: "revoke" });
      }
    });
  } finally {
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
