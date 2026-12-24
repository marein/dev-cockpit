const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { spotOf } = require("./quote-spot");
const { assert, BASE, sleep } = L;

// The cards of quotes in a thread and in the tray (@dc/quote-press), the mark of a
// jump (@dc/chat-quote-spot), the wait of a card for its file and the focus the
// Files tab moves (moveFocus of @dc/dom), chromium. Needs the instance of
// assistant-files.js, takes about a minute.

const INSTANCES = process.env.INSTANCES || "/instances";
const PLAN = "assistant-files/plan.md";
const PANE = "dc-file-view [data-file-markdown]";
const BODY = "[data-file-body]";
const MARK = ".dc-quote-mark";
const filler = (name, n) => Array.from({ length: n }, (_, i) => `${name} ${i} of the plan, long enough to wrap in the narrow aside.\n`);
const TEXT = [
  "# Plan", "", ...filler("Passage", 14),
  "Read this **first**, the rollout has *three* `phases` and this line wraps onto the next ones for sure.", "", "- Build the image", "- Push it", "",
  "```yaml", "services:", "  - name: web", "```", "", "| Phase | Owner |", "|---|---|", "| Build | Bob |", "| Ship | Ann |", "", ...filler("Note", 20),
].join("\n");
const WORDS = "this first, the rollout has three phases and this line wraps onto";
const OLD = "words that stand in the first message of this thread and wrap over the end of its line";
const PASSAGES = [WORDS, "- Build the image\n- Push it", "services:\n  - name: web", "Build\tBob\nShip\tAnn"];
const SENT = { name: "thread", card: '[data-role="user"] [data-quote-card]', head: "[data-quote-jump]", body: "[data-quote-body]" };
const TRAY = { name: "tray", card: "[data-quote-tray-card]", head: "[data-quote-tray-jump]", body: "[data-quote-tray-body]" };
const KINDS = [["file", 0], ["message", PASSAGES.length]];

const act = (page, url, fields) => page.evaluate(async ([target, values]) => {
  const res = await fetch(target, { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: new URLSearchParams(values) });
  return res.json().catch(() => ({}));
}, [url, fields]);

const until = async (what, read, holds = Boolean, ms = 10000) => {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await read();
    if (holds(seen)) return seen;
    await sleep(60);
  } while (Date.now() < end);
  throw new Error(`waited in vain for ${what}: ${JSON.stringify(seen)}`);
};

const spot = (page) => spotOf(page, PANE, BODY);
const marks = (page) => page.locator(MARK).count();
const rested = (page) => until("the end of the mark", () => page.locator("[data-quote-spot]").count(), (n) => n === 0);
const selected = (page) => page.evaluate(() => String(getSelection()));

// jumps answers how many jumps an act makes, by the marks that begin. held keeps the
// selection that stands.
async function jumps(page, act, held = false) {
  await page.evaluate((keep) => {
    if (!keep) getSelection().removeAllRanges();
    window.zzBegun = 0;
    window.zzMarks ||= new MutationObserver((records) => { window.zzBegun += records.filter((each) => each.oldValue === null).length; });
    window.zzMarks.observe(document.body, { subtree: true, attributes: true, attributeOldValue: true, attributeFilter: ["data-quote-spot"] });
  }, held);
  await act();
  await sleep(350);
  return page.evaluate(() => window.zzBegun);
}

L.runFeature("assistant-quote-cards", async ({ browser, page, run, bag }) => {
  page.setDefaultTimeout(10000);
  await L.dismissUpdate(page);
  const { id } = await act(page, "/assistants/new", { form: "new", coder: "claude" });
  assert(id, "no assistant");
  const home = `${BASE}/assistants/${id}`;
  const file = path.join(INSTANCES, id, "workspace", PLAN);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, TEXT);
  const open = async (each) => {
    await each.goto(home, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(each);
    await each.waitForSelector("dc-assistant[ready]");
    await each.waitForFunction(() => customElements.get("dc-assistant-list") && !document.querySelector(".dc-aside-landing"));
  };
  const device = async (options) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, storageState: await page.context().storageState(), ...options });
    const made = await ctx.newPage();
    made.setDefaultTimeout(10000);
    L.wirePage(made, bag);
    await open(made);
    return made;
  };
  const send = async (words) => {
    await page.fill("[data-assistant-input]", words);
    await page.keyboard.press("Enter");
    await until("the turn's end", () => page.$$eval("[data-assistant-message]", (all) => all.map((m) => `${m.dataset.role} ${m.dataset.state}`)), (all) => all.at(-1)?.startsWith("assistant") && !all.some((m) => /streaming|queued/.test(m)), 30000);
    await until("the empty box", () => page.inputValue("[data-assistant-input]"), (text) => text === "");
  };
  const card = (each, where, i) => each.locator(where.card).nth(i);
  const boxOf = async (locator) => {
    await locator.scrollIntoViewIfNeeded();
    return locator.boundingBox();
  };
  const drag = async (each, locator, from, by) => {
    const { x, y } = await boxOf(locator);
    await each.mouse.move(x + from, y + 8);
    await each.mouse.down();
    await each.mouse.move(x + from + by / 2, y + 9, { steps: 2 });
    await each.mouse.move(x + from + by, y + 9, { steps: 2 });
    await each.mouse.up();
  };

  try {
    await run("a thread and a tray with quotes of a file and of a message", async () => {
      await open(page);
      await send(`Here are the ${OLD}, and then some.`);
      const first = await page.locator('[data-role="user"]').first().getAttribute("data-message-id");
      await send(Array.from({ length: 30 }, (_, i) => `line ${i}`).join("\n"));
      const quotes = [...PASSAGES.map((text) => ({ file: PLAN, text })), { messageId: first, role: "user", text: OLD }];
      const fill = async () => {
        await act(page, `/assistants/${id}`, { form: "draft", message: "", quotes: JSON.stringify(quotes) });
        await until("the tray", () => page.locator(TRAY.card).count(), (n) => n === quotes.length);
      };
      await fill();
      await send("Answer these.");
      await until("the empty tray", () => page.locator(TRAY.card).count(), (n) => n === 0);
      await fill();
      assert(await page.locator(SENT.card).count() === quotes.length, "the message does not show every card");
    });

    await run("the mark covers the passage in text, a list, code and a table, holds, fades and leaves no element", async () => {
      const wants = [WORDS, "Build the image Push it", "services: - name: web", "Build Bob Ship Ann"];
      for (const [i, want] of wants.entries()) {
        await card(page, SENT, i).locator(SENT.body).click();
        const got = await until("the mark", () => spot(page), (at) => at?.seen);
        assert(got.words === want, `the mark covers ${got.words}, not ${want}`);
        assert(await page.$eval(MARK, (el) => getComputedStyle(el).mixBlendMode) === (i === 2 ? "screen" : "multiply"), `passage ${i} hides its letters`);
        await rested(page);
      }
      await page.evaluate(() => {
        const start = performance.now();
        window.zzFade = [];
        const read = () => {
          const mark = document.querySelector(".dc-quote-mark");
          window.zzFade.push([performance.now() - start, mark ? Number(getComputedStyle(mark).opacity) : -1]);
          if (performance.now() - start < 3600) requestAnimationFrame(read);
        };
        read();
      });
      await card(page, SENT, 0).locator(SENT.body).click();
      await sleep(3700);
      const seen = await page.evaluate(() => window.zzFade);
      const from = seen.find(([, on]) => on >= 0)[0];
      const at = (ms) => seen.find(([t]) => t - from >= ms)[1];
      assert(Math.abs(at(100) - 0.34) < 0.01 && Math.abs(at(800) - 0.34) < 0.01, `the hold reads ${at(100)}, ${at(800)}`);
      assert(at(1300) < 0.25 && at(1300) > 0.1 && at(1900) < 0.06 && at(2550) === -1, `the fade reads ${at(1300)}, ${at(1900)}, ${at(2550)}`);
      assert(await marks(page) === 0 && !(await page.locator("[data-quote-spot]").count()), "something of the mark is left");
    });

    await run("dark mode and reduced motion: the mark keeps its strength and goes at the same time", async () => {
      const dark = await device({ viewport: { width: 1360, height: 900 }, colorScheme: "dark", reducedMotion: "reduce" });
      await card(dark, SENT, 0).locator(SENT.body).click();
      await until("the mark", () => marks(dark));
      await sleep(1700);
      const [opacity, mixBlendMode] = await dark.$eval(MARK, (el) => [getComputedStyle(el).opacity, getComputedStyle(el).mixBlendMode]);
      assert(opacity === "0.28" && mixBlendMode === "screen", `the mark reads ${opacity} ${mixBlendMode}`);
      await until("the end of the mark", () => marks(dark), (n) => n === 0, 1500);
      await dark.context().close();
    });

    await run("the mark leaves text, selection and scroll alone, follows a scroll, ends with a new jump and with its text", async () => {
      await card(page, SENT, 0).locator(SENT.body).click();
      await until("the mark", () => spot(page), (at) => at?.seen);
      await page.evaluate((sel) => { window.zzTexts = []; const walk = document.createTreeWalker(document.querySelector(sel), NodeFilter.SHOW_TEXT); while (walk.nextNode()) window.zzTexts.push(walk.currentNode); }, PANE);
      await rested(page);
      await page.evaluate((sel) => getSelection().selectAllChildren(document.querySelector(`${sel} p`)), PANE);
      const held = await selected(page);
      await card(page, SENT, 0).locator(SENT.head).evaluate((el) => el.click());
      const before = await until("the mark", () => spot(page), (at) => at?.seen);
      assert(held && await selected(page) === held, "the selection left");
      await page.$eval(BODY, (el) => { el.scrollTop += 60; });
      await sleep(50);
      const after = await spot(page);
      assert(after.words === WORDS && Math.abs(before.top - after.top - 60) < 2, `after a scroll the mark covers ${JSON.stringify(after)}`);
      const top = await page.$eval(BODY, (el) => el.scrollTop);
      await card(page, SENT, PASSAGES.length).locator(SENT.head).evaluate((el) => el.click());
      await until("the mark in the thread", () => page.locator(`[data-assistant-message] > ${MARK}`).count());
      assert(await marks(page) === 1 && await page.locator(`${BODY} ${MARK}`).count() === 0, "two marks at a time");
      await rested(page);
      const kept = await page.evaluate((sel) => { const walk = document.createTreeWalker(document.querySelector(sel), NodeFilter.SHOW_TEXT); return window.zzTexts.every((node) => walk.nextNode() === node) && !walk.nextNode(); }, PANE);
      assert(kept && await page.$eval(BODY, (el) => el.scrollTop) === top, "the text was rebuilt or the file scrolled");
      await card(page, SENT, 0).locator(SENT.head).click();
      await until("the mark", () => marks(page));
      fs.writeFileSync(file, TEXT.replace("# Plan", "# Second plan"));
      await until("the new text", () => page.innerText(`${PANE} h1`), (text) => text === "Second plan");
      await sleep(60);
      assert(await marks(page) === 0, "the mark outlived its text");
    });

    for (const where of [SENT, TRAY]) {
      await run(`${where.name}: a card jumps from its edges and gaps, for a fast second click and a hand that moves, for a file and a message`, async () => {
        for (const [kind, i] of KINDS) {
          const each = card(page, where, i);
          const spots = async () => {
            const [box, body] = [await boxOf(each), await each.locator(where.body).boundingBox()];
            return { top: [box.x + 60, box.y + 3], left: [box.x + 6, box.y + box.height / 2], right: [box.x + box.width - 4, box.y + box.height / 2], bottom: [box.x + 60, box.y + box.height - 4], gap: [box.x + 60, body.y - 2], body: [body.x + 40, body.y + 8] };
          };
          for (const name of ["top", "left", "right", "bottom", "gap", "body"]) {
            const n = await jumps(page, async () => page.mouse.click(...(await spots())[name]));
            assert(n === 1, `${kind}: a click at the ${name} jumps ${n} times`);
          }
          let n = await jumps(page, () => drag(page, each.locator(where.body), 40, 4));
          assert(n === 1 && await selected(page) === "", `${kind}: a hand that moves on the text jumps ${n} times`);
          n = await jumps(page, () => drag(page, each.locator(where.head), 24, 5));
          assert(n === 1, `${kind}: a hand that moves on the head jumps ${n} times`);
          n = await jumps(page, () => drag(page, each.locator(where.body), 20, 90));
          assert(n === 0 && (await selected(page)).length > 4, `${kind}: a drag over the text jumps ${n} times and selects "${await selected(page)}"`);
          for (const [from, by] of [[60, 180], [100, -60], [70, 12]]) {
            await jumps(page, () => drag(page, each.locator(where.body), 20, 120));
            const before = await selected(page);
            n = await jumps(page, () => drag(page, each.locator(where.body), from, by), true);
            const now = await selected(page);
            assert(before.length > 4 && n === 0 && now && now !== before, `${kind}: a drag by ${by} from inside "${before}" jumps ${n} times and selects "${now}"`);
          }
          await jumps(page, () => drag(page, each.locator(where.body), 20, 120));
          n = await jumps(page, () => drag(page, each.locator(where.body), 60, 0), true);
          assert(n === 1 && await selected(page) === "", `${kind}: a click on selected text jumps ${n} times and leaves "${await selected(page)}"`);
        }
        const n = await jumps(page, async () => {
          const { x, y } = await boxOf(card(page, where, 0).locator(where.body));
          await page.mouse.dblclick(x + 40, y + 8);
        });
        assert(n >= 1 && await selected(page) === "", `a fast pair jumps ${n} times and selects "${await selected(page)}"`);
      });
    }

    await run("the controls of a card keep their clicks, Ctrl and the middle button open the file in a new tab", async () => {
      const each = card(page, TRAY, 1);
      const none = async (what, act) => { const n = await jumps(page, act); assert(n === 0, `${what} jumps`); };
      await none("Add reply", () => each.locator("[data-quote-tray-comment]").click());
      await none("the field", async () => { await each.locator("textarea").click(); await page.keyboard.type("my words"); });
      await none("a selection drawn out of the field", async () => {
        const { x, y } = await each.locator("textarea").boundingBox();
        await page.mouse.move(x + 60, y + 14);
        await page.mouse.down();
        await page.mouse.move(x + 20, y - 10, { steps: 5 });
        await page.mouse.up();
      });
      assert(await each.locator("textarea").inputValue() === "my words", "the reply is lost");
      await each.locator("textarea").fill("");
      const n = await jumps(page, async () => {
        const next = card(page, TRAY, 2).locator(TRAY.body);
        await each.locator("textarea").focus();
        const { x, y } = await boxOf(next);
        await page.mouse.click(x + 40, y + 8, { delay: 60 });
      });
      assert(n === 1 && !(await page.locator(`${TRAY.card} textarea`).count()), `with an empty reply open a click on the next card jumps ${n} times`);
      const head = card(page, SENT, 0).locator(SENT.head);
      for (const how of [{ modifiers: ["Control"] }, { button: "middle" }]) {
        const [tab] = await Promise.all([page.context().waitForEvent("page"), head.click(how)]);
        await until("the editor", () => tab.url(), (url) => url.startsWith(`${home}/editor?file=`));
        await tab.close();
      }
      await none("Ctrl and a click on the text", () => card(page, SENT, 0).locator(SENT.body).click({ modifiers: ["Control"] }));
    });

    await run("the hand and the hover stand on the whole card, not over its controls", async () => {
      for (const where of [SENT, TRAY]) for (const [kind, i] of KINDS) {
        const each = card(page, where, i);
        const look = () => each.evaluate((el) => getComputedStyle(el).borderTopColor);
        await page.mouse.move(2, 2);
        await sleep(250);
        const rest = await look();
        const box = await boxOf(each);
        for (const [x, y] of [[3, 3], [box.width - 3, box.height / 2], [60, box.height - 3]]) {
          await page.mouse.move(box.x + x, box.y + y);
          const hand = await page.evaluate(([a, b]) => getComputedStyle(document.elementFromPoint(a, b)).cursor, [box.x + x, box.y + y]);
          assert(hand === "pointer", `${where.name} ${kind}: at ${x},${y} the pointer is ${hand}`);
          await until(`the hover at ${x},${y} of the ${where.name}'s ${kind}`, look, (now) => now !== rest, 2000);
        }
        if (where !== TRAY) continue;
        await each.locator("[data-quote-tray-remove]").hover();
        await until(`the end of the hover over Remove, ${kind}`, look, (now) => now === rest, 2000);
      }
    });

    await run("a card waits for its file without moving its head, the spinner stands in the place of its icon after 300ms", async () => {
      let slow = 700;
      await page.route("**/files/view?*", async (route) => { await sleep(slow); await route.continue().catch(() => {}); });
      for (const where of [SENT, TRAY]) {
        const head = card(page, where, 0).locator(where.head);
        await boxOf(head);
        const read = () => head.evaluate((el) => {
          const ring = getComputedStyle(el.querySelector(".dc-quote-icon"), "::after");
          return { places: [...el.children].map((child) => child.getBoundingClientRect()).map(({ left, width }) => `${left} ${width}`).join(), ring: el.hasAttribute("aria-busy") && ring.content !== "none" && parseFloat(ring.width) > 8 && parseFloat(ring.borderTopWidth) >= 1 };
        });
        const rest = await read();
        await head.click();
        await sleep(80);
        const early = await read();
        await sleep(400);
        const late = await read();
        assert(early.places === rest.places && late.places === rest.places, `${where.name}: the head moves: ${JSON.stringify([rest, early, late])}`);
        assert(!early.ring && late.ring, `${where.name}: the spinner reads ${early.ring}, ${late.ring}`);
        await until("the file", () => head.getAttribute("aria-busy"), (busy) => busy === null);
        assert(!(await read()).ring, `${where.name}: the spinner stays`);
        await until("the mark", () => marks(page));
      }
      slow = 0;
      await page.unroute("**/files/view?*");
      await rested(page);
    });

    await run("after a mouse the focus on Back, the row and the pencil shows nothing, by keyboard it does", async () => {
      const focus = () => page.evaluate(() => {
        const el = document.activeElement;
        const { backgroundColor, boxShadow, outlineStyle } = getComputedStyle(el);
        const name = ["back", "open", "edit"].find((each) => el.hasAttribute(`data-file-${each}`));
        return { name, plain: /, 0\)$|transparent/.test(backgroundColor) && boxShadow === "none" && outlineStyle === "none" };
      });
      const on = async (name, plain) => {
        await page.mouse.move(2, 2);
        await until(`the focus on ${name}`, focus, (at) => at.name === name);
        await sleep(300);
        const seen = await focus();
        assert(seen.plain === plain, `the focus on ${name} ${plain ? "shows after a mouse" : "does not show by keyboard"}`);
      };
      await page.click("[data-assistant-input]");
      await page.keyboard.type("some words");
      await card(page, TRAY, 0).locator(TRAY.head).click();
      await on("back", true);
      await page.click("[data-file-edit]");
      await page.waitForSelector("[data-file-edit-box] .cm-content[contenteditable=true]");
      await page.keyboard.press("ArrowDown");
      await page.click("[data-file-cancel]");
      await on("edit", true);
      await page.click("[data-file-back]");
      await on("open", true);
      await page.keyboard.press("Enter");
      await on("back", false);
      await page.keyboard.press("Enter");
      await on("open", false);
      await page.locator(`[data-assistant-listed-file="${PLAN}"] [data-file-open]`).click();
      await on("back", true);
      await page.keyboard.press("Shift");
      await on("back", true);
      await page.keyboard.press("Tab");
      await page.keyboard.press("Shift+Tab");
      await on("back", false);
    });

    await run("phone: a tap on the edge of a card jumps, also with text selected elsewhere, Back shows no focus", async () => {
      const phone = await device({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
      const close = async () => {
        await phone.locator('[data-assistant-aside] [data-bs-dismiss="offcanvas"]').tap();
        await phone.waitForSelector("[data-assistant-aside].show", { state: "detached" });
        await sleep(100);
      };
      for (const where of [SENT, TRAY]) for (const [kind, i] of KINDS) {
        const each = card(phone, where, i);
        for (const elsewhere of [false, true]) {
          const n = await jumps(phone, async () => {
            const box = await boxOf(each);
            await sleep(500);
            if (elsewhere) await phone.evaluate(() => getSelection().selectAllChildren(document.querySelector("[data-assistant-message] [data-assistant-text]")));
            await phone.touchscreen.tap(box.x + box.width / 2, box.y + (await each.boundingBox()).height - 3);
            await sleep(500);
          });
          assert(n === 1, `${where.name} ${kind}: a tap on the edge jumps ${n} times${elsewhere ? " with text selected" : ""}`);
          if (kind !== "file") continue;
          const back = await phone.evaluate(() => [document.activeElement.hasAttribute("data-file-back"), getComputedStyle(document.activeElement).backgroundColor]);
          assert(back[0] && /, 0\)$|transparent/.test(back[1]), `Back has the focus: ${back}`);
          await close();
        }
      }
      await phone.context().close();
    });
  } finally {
    await act(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
  }
});
