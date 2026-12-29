const L = require("./lib");
const { assert, BASE, sleep } = L;

// The one tooltip (@dc/tooltip, installed by app.js): a mouse resting on a
// control shows its words after 300ms and the browser's own title tooltip
// never, content that comes under a resting pointer shows none, a click keeps
// it away until the pointer leaves, keyboard focus shows them at once, a held
// finger shows them on touch without the control's own click unless the control
// has a hold of its own (data-own-hold), and a shortcut stands beside the
// words. Reading the page's markup (withoutTip) sees nothing of a shown tip. The
// text is the aria-label of an icon only control, its title where that says more, and the title of anything else. The
// tip stands in the top layer and describes its control (aria-describedby)
// while it shows, unless it only repeats the name.
// Runs on /projects with a project of its own (the card's options button
// carries an aria-label and no title) and the list fold button (aria-label and
// title). The touch hold goes through Chromium's CDP, so WebKit skips that one
// check. Any instance.

const PROJECT = `dctip-${Date.now().toString(36)}`;
const OPTIONS = `[aria-label="Options for project ${PROJECT}"]`;
const FOLD = "[data-fold-list]";

const tipState = (page) => page.evaluate(() => {
  const tip = document.querySelector(".dc-tip");
  if (!tip) return { shown: false };
  const style = getComputedStyle(tip);
  const box = tip.getBoundingClientRect();
  return {
    shown: style.display !== "none" && box.width > 0 && box.height > 0,
    text: tip.querySelector(".dc-tip-main")?.textContent || "",
    more: tip.querySelector(".dc-tip-more")?.textContent || "",
    key: tip.querySelector("kbd")?.textContent || "",
    top: tip.matches(":popover-open"),
    inView: box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight,
  };
});

async function waitTip(page, shown, timeout = 2000) {
  const start = Date.now();
  for (;;) {
    const state = await tipState(page);
    if (state.shown === shown) return { ...state, after: Date.now() - start };
    if (Date.now() - start > timeout) throw new Error(`the tip is ${state.shown ? "still shown" : "not shown"} after ${timeout}ms: ${JSON.stringify(state)}`);
    await sleep(25);
  }
}

L.runFeature("TOOLTIP", async ({ engine, page, run, mobilePage }) => {
  await L.createProject(page, PROJECT);
  try {
    await run("a resting mouse shows the aria-label after a short delay, leaving hides it", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.mouse.move(5, 400);
      await waitTip(page, false);
      await page.hover(OPTIONS);
      await sleep(120);
      assert(!(await tipState(page)).shown, "the tip came before the delay");
      const state = await waitTip(page, true, 600);
      assert(state.text === `Options for project ${PROJECT}`, `the tip reads "${state.text}"`);
      assert(state.inView, "the tip runs past the window");
      assert(state.top, "the tip is not in the top layer");
      assert(await page.locator(OPTIONS).getAttribute("aria-describedby") === null, "a tip that repeats the name describes the control too");
      await page.mouse.move(5, 400);
      await waitTip(page, false, 600);
    });

    await run("a title is the tip's, the browser shows none while the tip shows, and it comes back after", async () => {
      const markup = () => page.locator(FOLD).evaluate((el) => el.outerHTML);
      const before = await markup();
      await page.hover(FOLD);
      const state = await waitTip(page, true, 600);
      assert(await page.locator(FOLD).getAttribute("title") === "", "the title stays while the tip shows");
      const read = await page.evaluate(async (sel) => (await import("@dc/tooltip")).withoutTip(() => document.querySelector(sel).outerHTML), FOLD);
      assert(read === before, `a refresh reads ${read} instead of ${before}`);
      assert((await tipState(page)).shown && await page.locator(FOLD).getAttribute("title") === "", "reading the markup ended the tip");
      assert(state.text === "Hide the list" && state.more === "", `the tip reads ${JSON.stringify(state)}`);
      await page.mouse.move(5, 400);
      await waitTip(page, false, 600);
      assert(await markup() === before, `the tip left ${await markup()} instead of ${before}`);
    });

    await run("content that comes under a resting pointer shows no tip, the next move does", async () => {
      await page.hover(FOLD);
      await waitTip(page, true, 600);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.locator(FOLD).waitFor({ state: "visible" });
      await sleep(700);
      assert(!(await tipState(page)).shown, "a reload under the resting pointer showed the tip");
      assert(await page.locator(FOLD).getAttribute("title") === "Hide the list", "the title is gone under a resting pointer");
      const box = await page.locator(FOLD).boundingBox();
      await page.mouse.move(box.x + box.width / 2 + 2, box.y + box.height / 2);
      await waitTip(page, true, 600);
      await page.mouse.move(5, 400);
      await waitTip(page, false, 600);
    });

    await run("keyboard focus shows the tip at once, a click keeps it away while the pointer stays", async () => {
      await page.mouse.move(5, 400);
      await page.keyboard.press("Shift");
      await page.locator(OPTIONS).focus();
      const state = await waitTip(page, true, 150);
      assert(state.text === `Options for project ${PROJECT}`, `the focused tip reads "${state.text}"`);
      await page.keyboard.press("Escape");
      await waitTip(page, false, 300);
      await page.locator(FOLD).focus();
      await waitTip(page, true, 150);
      await page.keyboard.press("Enter");
      await waitTip(page, false, 300);
      await page.keyboard.press("Enter");
      await page.locator(OPTIONS).click();
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 3000 });
      await page.keyboard.press("Escape");
      await sleep(500);
      assert(!(await tipState(page)).shown, "the tip came back under the pointer that clicked");
      await page.mouse.move(5, 400);
    });

    await run("the shortcut stands beside the words, from aria-keyshortcuts or the title's end", async () => {
      await page.evaluate(() => {
        const head = document.querySelector(".dc-work-head");
        head.insertAdjacentHTML("beforeend", '<button type="button" class="btn btn-icon" id="tip-key-a" aria-label="Find" aria-keyshortcuts="Control+K Meta+K"><i class="ti ti-search"></i></button><button type="button" class="btn btn-icon" id="tip-key-b" aria-describedby="tip-key-note" aria-label="Terminals" title="Terminals (Ctrl+J)"><i class="ti ti-terminal"></i></button>');
      });
      await page.hover("#tip-key-a");
      let state = await waitTip(page, true, 600);
      assert(state.text.startsWith("Find") && /^(Ctrl|Cmd)\+K$/.test(state.key), `the tip reads ${JSON.stringify(state)}`);
      await page.hover("#tip-key-b");
      await sleep(80);
      state = await tipState(page);
      assert(state.shown && state.text === "TerminalsCtrl+J" && state.key === "Ctrl+J" && state.more === "", `the next tip reads ${JSON.stringify(state)}`);
      const describedBy = () => page.locator("#tip-key-b").getAttribute("aria-describedby");
      assert(await describedBy() === "tip-key-note dc-tip", `the control is described by ${await describedBy()}`);
      await page.mouse.move(5, 400);
      await waitTip(page, false, 600);
      assert(await describedBy() === "tip-key-note", `after the tip the control is described by ${await describedBy()}`);
      await page.evaluate(() => document.querySelectorAll("#tip-key-a, #tip-key-b").forEach((b) => b.remove()));
    });

    await run("a held finger shows the tip on touch and the control does not act, a tap acts without a tip", async () => {
      if (engine !== "chromium") return "skipped, the hold goes through CDP";
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      const button = mp.locator(OPTIONS);
      await button.scrollIntoViewIfNeeded();
      const box = await button.boundingBox();
      const point = { x: Math.round(box.x + box.width / 2), y: Math.round(box.y + box.height / 2) };
      const cdp = await mp.context().newCDPSession(mp);
      const touch = (type, at) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: at ? [at] : [] });
      await touch("touchStart", point);
      await sleep(250);
      assert(!(await tipState(mp)).shown, "the tip came before the hold");
      const state = await waitTip(mp, true, 1200);
      assert(state.text === `Options for project ${PROJECT}`, `the held tip reads "${state.text}"`);
      await touch("touchEnd");
      await sleep(300);
      assert(await mp.locator(".dc-context-menu").count() === 0, "the hold opened the menu as well");
      await waitTip(mp, false, 2500);
      await touch("touchStart", point);
      await waitTip(mp, true, 1200);
      await touch("touchMove", { x: point.x - 40, y: point.y });
      await waitTip(mp, false, 300);
      await touch("touchEnd");
      await button.evaluate((el) => { el.dataset.ownHold = ""; });
      await touch("touchStart", point);
      await sleep(800);
      assert(!(await tipState(mp)).shown, "a control with a hold of its own shows a tip");
      await touch("touchEnd");
      await button.evaluate((el) => { delete el.dataset.ownHold; });
      await mp.keyboard.press("Escape");
      await touch("touchStart", point);
      await waitTip(mp, true, 1200);
      await touch("touchEnd");
      await button.tap();
      await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 3000 });
      assert(!(await tipState(mp)).shown, "a tap showed a tip");
      await cdp.detach();
    });
  } finally {
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
