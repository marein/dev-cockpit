const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, sleep } = L;

// The size of the controls of the Files tab, its filter at the narrowest aside, the
// scroll a row's menu leaves alone and the note that names a file while it loads,
// for assistant-files-tab.js.

const OWN = "assistant-files";
const NOTE = "[data-file-wait] > div";
const named = (page, name) => page.locator(NOTE, { hasText: `Loading ${name}` }).waitFor({ state: "visible" });
const slowly = (page, ms) => page.route("**/files/view?*", async (route) => { await sleep(ms); await route.continue().catch(() => {}); });
const atOnce = (page) => page.unroute("**/files/view?*");
// inView is the part of the note that no box around it and no edge of the screen cuts off.
const inView = (page) => page.$eval(NOTE, (el) => new Promise((resolve) => {
  const seen = new IntersectionObserver(([entry]) => { seen.disconnect(); resolve(entry.intersectionRatio); });
  seen.observe(el);
}));

// namedFarDown opens the last row, far below the top of the list.
async function namedFarDown(page) {
  const last = page.locator("[data-assistant-listed-file]").last();
  const rel = await last.getAttribute("data-assistant-listed-file");
  await last.scrollIntoViewIfNeeded();
  await sleep(250);
  const top = () => last.evaluate((el) => Math.round(el.getBoundingClientRect().top));
  const was = await top();
  assert(await page.$eval("[data-files-head]", (el) => el.getBoundingClientRect().bottom) < -500, "the list is not scrolled");
  await slowly(page, 1500);
  await last.locator("[data-file-open]").tap();
  await named(page, path.basename(rel));
  const part = await inView(page);
  assert(part > 0.99, `${Math.round(part * 100)}% of the note is in view`);
  await page.waitForSelector(`dc-file-view[data-file-path="${rel}"]`, { state: "visible" });
  await atOnce(page);
  await page.tap("[data-file-back]");
  await page.waitForSelector("[data-files-head]", { state: "attached" });
  await sleep(250);
  assert(Math.abs(await top() - was) <= 1, `Back moves the row from ${was} to ${await top()}`);
}

// sizes returns every control of the Files tab on the screen that is not as high,
// or as an icon as wide, as want. The way into the editor is as high as the filter.
const sizes = (page, want) => page.evaluate((want) => {
  const list = document.querySelector("[data-assistant-files-list]");
  const high = (sel) => list.querySelector(sel).getBoundingClientRect().height;
  if (high("[data-files-editor]") !== high("[data-files-head] .border")) return ["the way into the editor"];
  return [...list.querySelectorAll(".btn:not([data-files-editor])")].filter((each) => each.checkVisibility()).map((each) => {
    const { width, height } = each.getBoundingClientRect();
    return Math.abs(height - want) > 0.5 || (each.matches(".btn-icon") && Math.abs(width - want) > 0.5) ? `${each.title || each.textContent.trim()} ${width}x${height}` : "";
  }).filter(Boolean);
}, want);

async function smallAndLoading({ page, check, ws, write, row, open, back, scroll, until }) {
  await check("the controls are as small as New trigger", async () => {
    await page.tap("[data-assistant-triggers-tab]");
    const small = (await page.locator("[data-assistant-trigger-new]").boundingBox()).height;
    assert(small === 28, `New trigger is ${small}px high`);
    await page.tap("[data-assistant-files-tab]");
    const bad = await sizes(page, small);
    await open(page, `${OWN}/pack.zip`);
    bad.push(...await sizes(page, small));
    await back(page);
    await open(page, `${OWN}/doc.md`);
    bad.push(...await sizes(page, small));
    const high = () => page.$eval("[data-file-head]", (el) => el.getBoundingClientRect().height);
    const was = await high();
    await page.tap("[data-file-edit]");
    await page.waitForSelector("[data-file-cancel]", { state: "visible" });
    bad.push(...await sizes(page, small));
    assert(await high() === was, `the head goes from ${was}px to ${await high()}px`);
    assert(bad.length === 0, bad.join(", "));
    await page.tap("[data-file-cancel]");
    await back(page);
  });

  await check("Rename and Delete from a row's menu leave the list where it stands", async () => {
    const rel = `${OWN}/bulk/log-060-goes.txt`;
    write(rel, "x");
    await row(page, rel).waitFor({ state: "attached" });
    await page.tap("[data-assistant-files-tab]");
    await row(page, rel).evaluate((el) => el.scrollIntoView({ block: "center" }));
    await sleep(300);
    const top = await scroll(page);
    assert(top > 300, `the list is scrolled by ${top}px only`);
    for (const [label, button] of [["Rename", "cancel"], ["Delete", "cancel"], ["Delete", "confirm"]]) {
      await L.longPress(page, row(page, rel));
      await page.locator(".dc-context-menu .dropdown-item", { hasText: label }).tap();
      await page.waitForSelector(".swal2-popup", { state: "visible" });
      await sleep(250);
      await page.tap(`.swal2-${button}`);
      await page.waitForSelector(".swal2-popup", { state: "detached" });
      await sleep(300);
      assert(Math.abs(await scroll(page) - top) < 2, `${label}, ${button}: ${top} -> ${await scroll(page)}`);
    }
    await until("the delete", async () => (await row(page, rel).count()) === 0);
  });

  await check("the filter shows what is typed at the narrowest aside", async () => {
    const desk = await page.context().browser().newContext({ ignoreHTTPSErrors: true, viewport: { width: 1440, height: 900 }, storageState: await page.context().storageState() });
    try {
      const dp = await desk.newPage();
      await dp.goto(page.url(), { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(dp);
      await dp.click("[data-assistant-files-tab]");
      await row(dp, `${OWN}/doc.md`).waitFor();
      for (const width of [300, 280, 240, 200]) {
        await dp.evaluate((px) => document.querySelector(".dc-app").style.setProperty("--dc-aside-w", `${px}px`), width);
        await sleep(80);
        await dp.fill("[data-assistant-files-filter]", "");
        await dp.click("[data-assistant-files-filter]");
        await dp.keyboard.type("log-11");
        const bad = await dp.evaluate(() => {
          const at = (part) => document.querySelector(`[data-assistant-files-filter${part}]`).getBoundingClientRect();
          const input = document.querySelector("[data-assistant-files-filter]");
          const style = getComputedStyle(input);
          const pen = document.createElement("canvas").getContext("2d");
          pen.font = style.font;
          const needs = pen.measureText(input.value).width;
          const end = at("").right - parseFloat(style.paddingRight);
          const over = (box) => box.left < end && box.top < at("").bottom && box.bottom > at("").top;
          return [
            input.value !== "log-11" && `the field holds "${input.value}"`,
            end - at("").left < needs && `${Math.round(end - at("").left)}px for ${Math.round(needs)}px of text`,
            !/^\d+ of \d+$/.test(document.querySelector("[data-assistant-files-filter-count]").textContent) && "no count",
            (over(at("-count")) || over(at("-clear"))) && "the count or the clear button lies on the text",
            document.querySelector("[data-files-editor]").offsetHeight !== document.querySelector("[data-files-head] .border").offsetHeight && "the way into the editor has another height",
          ].filter(Boolean);
        });
        assert(bad.length === 0, `at ${width}px ${bad.join(", ")}`);
        await dp.click("[data-assistant-files-filter-clear]");
      }
    } finally {
      await desk.close();
    }
  });

  await check("a file that loads slowly is named and heard, a fast one is not, the last tap wins", async () => {
    await page.evaluate((note) => {
      window.notes = [];
      new MutationObserver(() => { const box = document.querySelector(note); if (!box.hidden) window.notes.push(box.textContent.trim()); }).observe(document.querySelector(note).parentElement, { subtree: true, childList: true, attributes: true });
    }, NOTE);
    await open(page, `${OWN}/docs/plan.md`);
    await sleep(400);
    await back(page);
    assert((await page.evaluate(() => window.notes)).length === 0, "a fast file flickers");
    await slowly(page, 1500);
    await row(page, `${OWN}/doc.md`).locator("[data-file-open]").tap();
    assert(await page.isHidden(NOTE), "it shows at once");
    await named(page, "doc.md");
    assert(await page.locator('[data-file-wait][role="status"]').count() === 1, "no status");
    await row(page, `${OWN}/docs/plan.md`).locator("[data-file-open]").tap();
    await named(page, "plan.md");
    await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/docs/plan.md"]`, { state: "visible" });
    assert(await page.isHidden(NOTE), "it still loads");
    const notes = (await page.evaluate(() => window.notes)).filter((text, i, all) => text && text !== all[i - 1]);
    assert(notes.join() === "Loading doc.md,Loading plan.md", `it named ${notes}`);
    await sleep(1700);
    assert(await page.getAttribute("dc-file-view", "data-file-path") === `${OWN}/docs/plan.md`, "the first tap won");
    await back(page);
    await atOnce(page);
  });

  await check("the note stands in view over a scrolled list", () => namedFarDown(page));

  await check("a slow link in an open file and a slow file that is gone leave what stood there", async () => {
    write(`${OWN}/links.md`, "[plan](docs/plan.md) [nowhere](nowhere.md)\n");
    write(`${OWN}/leaves.txt`, "x");
    await row(page, `${OWN}/leaves.txt`).waitFor();
    await open(page, `${OWN}/links.md`);
    const link = (text) => page.locator("[data-file-markdown] a", { hasText: text });
    const gone = async () => {
      await page.waitForSelector(".dc-toast", { state: "visible" });
      assert((await page.innerText(".dc-toast")).trim() === "This file was moved or deleted." && await page.isHidden(NOTE), "it still loads, or another sentence");
      await page.click(".dc-toast .btn-close");
      await page.waitForSelector(".dc-toast", { state: "detached" });
    };
    await slowly(page, 1200);
    await link("nowhere").tap();
    await named(page, "nowhere.md");
    await gone();
    assert(await link("nowhere").isVisible(), "the open file left");
    await link("plan").tap();
    await named(page, "plan.md");
    assert(await link("plan").isVisible(), "the open file left before the next one came");
    await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/docs/plan.md"]`);
    await back(page);
    // The same toast twice within 4s shows once (@dc/toast).
    await sleep(3000);
    const leaves = row(page, `${OWN}/leaves.txt`).locator("[data-file-open]");
    await leaves.scrollIntoViewIfNeeded();
    const top = await scroll(page);
    await page.route("**/files/view?*leaves*", async (route) => { await sleep(1200); await route.fulfill({ status: 404, body: "" }); });
    await leaves.tap();
    await named(page, "leaves.txt");
    await gone();
    assert(await page.isVisible("[data-files-head]") && await scroll(page) === top, "the list moved");
    await page.unroute("**/files/view?*leaves*");
    await atOnce(page);
    for (const name of ["links.md", "leaves.txt"]) fs.unlinkSync(path.join(ws, OWN, name));
    await until("the deletes", async () => (await row(page, `${OWN}/leaves.txt`).count()) === 0);
  });
}

module.exports = { NOTE, named, namedFarDown, smallAndLoading };
