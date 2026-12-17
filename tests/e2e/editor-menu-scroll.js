const { chromium } = require("playwright-core");
const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: editor.js runs these checks of the editor's three dot
// menu on short desktop and landscape phone viewports, verifying that the menu
// scrolls inside itself instead of scrolling the work body or document.

const MENU = "[data-editor-menu-list]";
const LAST = '[data-editor-menu-list] [data-bs-target="#editor-shortcuts-modal"]';

async function closeDrawer(p) {
  await p.waitForSelector(".editor.editor-drawer-open", { timeout: 3000 }).catch(() => {});
  if (await p.$(".editor.editor-drawer-open")) {
    await p.evaluate(() => document.querySelector("[data-editor-backdrop]").click());
    await p.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
  }
}

async function readState(p) {
  return p.evaluate(([menuSel, lastSel]) => {
    const body = document.querySelector(".dc-work-body");
    const menu = document.querySelector(menuSel);
    const last = document.querySelector(lastSel);
    const cs = getComputedStyle(menu);
    const br = body.getBoundingClientRect();
    const mr = menu.getBoundingClientRect();
    const lr = last.getBoundingClientRect();
    const borderX = parseFloat(cs.borderLeftWidth) + parseFloat(cs.borderRightWidth);
    const borderY = parseFloat(cs.borderTopWidth) + parseFloat(cs.borderBottomWidth);
    const vbarPx = Math.round(menu.offsetWidth - menu.clientWidth - borderX);
    const hbarPx = Math.round(menu.offsetHeight - menu.clientHeight - borderY);
    const clippedItems = [...menu.querySelectorAll(".dropdown-item")]
      .filter((el) => el.offsetParent && el.scrollWidth > el.clientWidth + 1)
      .length;
    return {
      vh: innerHeight,
      bodyTop: br.top,
      bodyBottom: br.bottom,
      bodyScrollTop: body.scrollTop,
      bodyOverflows: body.scrollHeight > body.clientHeight + 1,
      docScrollTop: document.scrollingElement.scrollTop,
      menuTop: mr.top,
      menuBottom: mr.bottom,
      menuScrollTop: menu.scrollTop,
      menuScrolls: menu.scrollHeight > menu.clientHeight + 1,
      menuClientWidth: menu.clientWidth,
      menuScrollWidth: menu.scrollWidth,
      vbarPx,
      hbarPx,
      clippedItems,
      overflowX: cs.overflowX,
      overflowY: cs.overflowY,
      lastVisible: lr.top >= mr.top - 1 && lr.bottom <= mr.bottom + 1,
    };
  }, [MENU, LAST]);
}

async function touchSwipeUp(p, x, yStart, yEnd) {
  const cdp = await p.context().newCDPSession(p);
  try {
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y: yStart, id: 1 }] });
    for (let i = 1; i <= 12; i += 1) {
      const y = Math.round(yStart + ((yEnd - yStart) * i) / 12);
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y, id: 1 }] });
      await sleep(16);
    }
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  } finally {
    await cdp.detach();
  }
}

async function editorMenuScrollChecks({ engine, browser, page, run, bag, editorURL }) {
  await run("editor menu: short desktop window scrolls inside menu and keyboard walks all items", async () => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 400 } });
    const sp = await ctx.newPage();
    L.wirePage(sp, bag);
    try {
      await L.login(sp);
      await sp.goto(editorURL, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(sp);
      await sp.waitForSelector(".cm-editor", { state: "attached", timeout: 15000 });
      await closeDrawer(sp);
      await sleep(300);

      await sp.click("[data-editor-menu]");
      await sp.waitForSelector(`${MENU}.show`, { state: "visible", timeout: 4000 });
      await sleep(200);

      const open = await readState(sp);
      assert(open.menuTop >= open.bodyTop && open.menuBottom <= Math.min(open.bodyBottom, open.vh),
        `menu runs past work body or viewport ${JSON.stringify(open)}`);
      assert(open.overflowY === "auto" && open.overflowX === "hidden" && open.menuScrolls,
        `menu does not scroll cleanly inside ${JSON.stringify(open)}`);
      assert(open.hbarPx === 0 && open.menuScrollWidth <= open.menuClientWidth + 1 && open.clippedItems === 0,
        `menu shows horizontal overflow or clipped items ${JSON.stringify(open)}`);
      assert(!open.bodyOverflows && open.bodyScrollTop === 0 && open.docScrollTop === 0,
        `page scrolled or overflowed on open ${JSON.stringify(open)}`);

      const box = await sp.locator(MENU).boundingBox();
      await sp.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      await sp.mouse.wheel(0, 2000);
      await sp.waitForFunction(([m, l]) => {
        const mr = document.querySelector(m).getBoundingClientRect();
        const lr = document.querySelector(l).getBoundingClientRect();
        return lr.top >= mr.top - 1 && lr.bottom <= mr.bottom + 1;
      }, [MENU, LAST], { timeout: 5000 });

      const scrolled = await readState(sp);
      assert(scrolled.menuScrollTop > 0, `menu did not scroll ${JSON.stringify(scrolled)}`);
      assert(scrolled.bodyScrollTop === 0 && scrolled.docScrollTop === 0,
        `page moved while scrolling menu ${JSON.stringify(scrolled)}`);

      await sp.locator(LAST).click();
      await L.modalShown(sp, "editor-shortcuts-modal");
      await sleep(500);
      await sp.click('#editor-shortcuts-modal [data-bs-dismiss="modal"]');
      await sp.waitForFunction(() => !document.getElementById("editor-shortcuts-modal").classList.contains("show"), null, { timeout: 5000 });
      await sleep(400);

      await sp.locator("[data-editor-menu]").focus();
      await sp.keyboard.press("ArrowDown");
      await sp.waitForSelector(`${MENU}.show`, { state: "visible", timeout: 4000 });
      const count = await sp.evaluate((sel) => [...document.querySelectorAll(`${sel} .dropdown-item`)]
        .filter((el) => !el.disabled && el.offsetParent).length, MENU);
      for (let i = 0; i < count + 2; i += 1) {
        const atLast = await sp.evaluate((sel) => document.activeElement === document.querySelector(sel), LAST);
        if (atLast) break;
        await sp.keyboard.press("ArrowDown");
      }
      const kb = await readState(sp);
      const focusedLast = await sp.evaluate((sel) => document.activeElement === document.querySelector(sel), LAST);
      assert(focusedLast && kb.lastVisible && kb.menuScrollTop > 0,
        `arrow keys did not reach and reveal last item ${JSON.stringify({ focusedLast, ...kb })}`);
      assert(kb.bodyScrollTop === 0 && kb.docScrollTop === 0,
        `arrow navigation scrolled the page ${JSON.stringify(kb)}`);

      await sp.keyboard.press("Escape");
      await sp.waitForSelector(`${MENU}.show`, { state: "detached", timeout: 4000 });

      let classicDetail = "";
      if (engine === "chromium") {
        const sb = await chromium.launch({ args: ["--no-sandbox"], ignoreDefaultArgs: ["--hide-scrollbars"] });
        try {
          const sctx = await sb.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 400 } });
          const cp = await sctx.newPage();
          L.wirePage(cp, bag);
          await L.login(cp);
          await cp.goto(editorURL, { waitUntil: "domcontentloaded" });
          await L.dismissUpdate(cp);
          await cp.waitForSelector(".cm-editor", { state: "attached", timeout: 15000 });
          await closeDrawer(cp);
          await sleep(300);
          await cp.click("[data-editor-menu]");
          await cp.waitForSelector(`${MENU}.show`, { state: "visible", timeout: 4000 });
          await sleep(200);
          const classic = await readState(cp);
          assert(classic.vbarPx > 0 && classic.hbarPx === 0,
            `classic scrollbars produced horizontal bar ${JSON.stringify(classic)}`);
          assert(classic.menuScrollWidth <= classic.menuClientWidth + 1 && classic.clippedItems === 0,
            `classic scrollbars clipped menu items ${JSON.stringify(classic)}`);
          classicDetail = `, classic vbar ${classic.vbarPx}px hbar ${classic.hbarPx}px`;
          await sctx.close();
        } finally {
          await sb.close();
        }
      }
      return `${count} enabled items, menu scrolled ${Math.round(scrolled.menuScrollTop)}px${classicDetail}`;
    } finally {
      await ctx.close();
    }
  });

  await run("editor menu: phone landscape scrolls by touch and tall window has no scrollbar", async () => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 844, height: 390 } });
    const lp = await ctx.newPage();
    L.wirePage(lp, bag);
    try {
      await L.login(lp);
      await lp.goto(editorURL, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(lp);
      await lp.waitForSelector(".cm-editor", { state: "attached", timeout: 15000 });
      await closeDrawer(lp);
      await sleep(300);

      await lp.locator("[data-editor-menu]").tap();
      await lp.waitForSelector(`${MENU}.show`, { state: "visible", timeout: 4000 });
      await sleep(200);

      const open = await readState(lp);
      assert(open.menuTop >= open.bodyTop && open.menuBottom <= Math.min(open.bodyBottom, open.vh),
        `phone menu runs past work body or viewport ${JSON.stringify(open)}`);
      assert(open.menuScrolls && !open.bodyOverflows && open.docScrollTop === 0,
        `phone menu does not contain scroll ${JSON.stringify(open)}`);

      const box = await lp.locator(MENU).boundingBox();
      if (engine === "chromium") {
        for (let pass = 0; pass < 3; pass += 1) {
          await touchSwipeUp(lp, Math.round(box.x + box.width / 2), Math.round(box.y + box.height - 20), Math.round(box.y + 20));
          await sleep(250);
          const s = await readState(lp);
          if (s.lastVisible) break;
        }
      } else {
        await lp.evaluate((sel) => { const m = document.querySelector(sel); m.scrollTop = m.scrollHeight; }, MENU);
      }

      const scrolled = await readState(lp);
      assert(scrolled.menuScrollTop > 0 && scrolled.lastVisible,
        `touch swipe did not reveal last item ${JSON.stringify(scrolled)}`);
      assert(scrolled.bodyScrollTop === 0 && scrolled.docScrollTop === 0,
        `touch swipe scrolled the page ${JSON.stringify(scrolled)}`);

      await lp.locator(LAST).tap();
      await L.modalShown(lp, "editor-shortcuts-modal");
    } finally {
      await ctx.close();
    }

    await page.setViewportSize({ width: 1360, height: 900 });
    await page.goto(editorURL, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.waitForSelector(".cm-editor", { state: "attached", timeout: 15000 });
    await sleep(300);
    await page.click("[data-editor-menu]");
    await page.waitForSelector(`${MENU}.show`, { state: "visible", timeout: 4000 });
    const tall = await readState(page);
    await page.keyboard.press("Escape");
    await page.waitForSelector(`${MENU}.show`, { state: "detached", timeout: 4000 });
    assert(!tall.menuScrolls && !tall.bodyOverflows, `tall window shows needless scrollbar ${JSON.stringify(tall)}`);
    return "phone touch scroll + tall window clean";
  });
}

module.exports = { editorMenuScrollChecks };
