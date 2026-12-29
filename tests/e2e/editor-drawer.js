const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: editor.js runs these on its phone page. The file
// tree of a phone is a drawer over the editor: when it opens and closes, the
// menu a long press on a row brings, and that a closed one leaves nothing on
// the screen.

async function drawerChecks({ browser, run, mobilePage, bag, tag, editorURL, noteFile, tabSel, menuItem }) {
  await run("mobile: tree is a drawer, auto-open without tabs, closes on open", async () => {
    const mp = await mobilePage();
    await mp.goto(editorURL, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector(".cm-editor", { state: "attached", timeout: 12000 });
    await mp.waitForSelector(".editor.editor-drawer-open", { timeout: 8000 });
    assert(await mp.isVisible("[data-editor-drawer-toggle]"), "drawer toggle not visible on mobile");
    await mp.evaluate(() => {
      const tree = document.querySelector("[data-editor-tree]");
      const rect = tree.getBoundingClientRect();
      tree.dispatchEvent(new PointerEvent("pointerdown", {
        bubbles: true, cancelable: true, pointerId: 13, pointerType: "touch",
        clientX: rect.left + rect.width / 2, clientY: rect.bottom - 16, buttons: 1,
      }));
    });
    await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
    await mp.evaluate(() => {
      const tree = document.querySelector("[data-editor-tree]");
      const rect = tree.getBoundingClientRect();
      tree.dispatchEvent(new PointerEvent("pointerup", {
        bubbles: true, cancelable: true, pointerId: 13, pointerType: "touch",
        clientX: rect.left + rect.width / 2, clientY: rect.bottom - 16,
      }));
    });
    await menuItem(mp, "New file").click();
    await mp.waitForSelector(".swal2-input", { state: "visible", timeout: 4000 });
    await mp.fill(".swal2-input", `mob_${tag}.txt`); await mp.click(".swal2-confirm");
    await mp.waitForSelector(tabSel(`mob_${tag}.txt`), { timeout: 8000 });
    assert(await mp.$(".editor.editor-drawer-open"), "creating a file closed the drawer");
    await mp.click(`.editor-file[data-path="${noteFile}"]`);
    await mp.waitForSelector(`${tabSel(noteFile)}.active`, { state: "attached", timeout: 8000 });
    await mp.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
    await mp.click("[data-editor-drawer-toggle]");
    await mp.waitForSelector(".editor.editor-drawer-open", { timeout: 6000 });
    // The drawer covers the middle of the backdrop once it has slid in.
    await mp.click("[data-editor-backdrop]", { position: { x: 370, y: 400 } });
    await mp.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
  });

  await run("mobile: long-pressing a tree row opens the file actions menu", async () => {
    const mp = await mobilePage();
    await mp.tap("[data-editor-drawer-toggle]");
    await mp.waitForSelector(".editor.editor-drawer-open", { timeout: 6000 });
    await mp.waitForSelector(`.editor-file[data-path="${noteFile}"]`, { timeout: 8000 });
    await mp.evaluate((sel) => {
      const el = document.querySelector(sel);
      const rect = el.getBoundingClientRect();
      el.dispatchEvent(new PointerEvent("pointerdown", {
        bubbles: true, cancelable: true, pointerId: 11, pointerType: "touch",
        clientX: rect.left + 20, clientY: rect.top + rect.height / 2, buttons: 1,
      }));
    }, `.editor-file[data-path="${noteFile}"]`);
    await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
    await mp.evaluate((sel) => {
      const el = document.querySelector(sel);
      const rect = el.getBoundingClientRect();
      el.dispatchEvent(new PointerEvent("pointerup", {
        bubbles: true, cancelable: true, pointerId: 11, pointerType: "touch",
        clientX: rect.left + 20, clientY: rect.top + rect.height / 2,
      }));
    }, `.editor-file[data-path="${noteFile}"]`);
    const labels = await mp.$$eval(".dc-context-menu .dropdown-item", (els) => els.map((e) => (e.querySelector(".dc-menu-label-head") || e).textContent.trim()));
    for (const want of ["New file", "Upload files", "Rename", "Delete"]) {
      assert(labels.includes(want), `tree long-press menu misses '${want}': ${labels.join(", ")}`);
    }
    await mp.keyboard.press("Escape");
    await mp.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
    await mp.evaluate(() => document.querySelector("[data-editor-backdrop]").click());
    await mp.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
  });

  await run("mobile: lifting the finger on the fresh menu picks nothing", async () => {
    const mp = await mobilePage();
    await mp.tap("[data-editor-drawer-toggle]");
    await mp.waitForSelector(".editor.editor-drawer-open", { timeout: 6000 });
    await mp.waitForSelector(`.editor-file[data-path="${noteFile}"]`, { timeout: 8000 });
    // WebKit constructs no Touch and takes none built by script into a
    // TouchEvent, so there the finger is a plain event carrying the same
    // touch lists, all the long press and the lift guard read.
    await mp.evaluate(() => {
      window.__finger = (type, target, x, y, id) => {
        const down = type === "touchstart";
        try {
          const touch = new Touch({ identifier: id, target, clientX: x, clientY: y });
          return target.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true, touches: down ? [touch] : [], targetTouches: down ? [touch] : [], changedTouches: [touch] }));
        } catch (error) {
          const event = new Event(type, { bubbles: true, cancelable: true });
          const touch = { identifier: id, target, clientX: x, clientY: y };
          for (const [key, list] of [["touches", down ? [touch] : []], ["targetTouches", down ? [touch] : []], ["changedTouches", [touch]]]) Object.defineProperty(event, key, { value: list });
          return target.dispatchEvent(event);
        }
      };
    });
    // The menu opens under the resting finger, so its lift lands on an entry.
    await mp.evaluate((sel) => {
      const el = document.querySelector(sel);
      const rect = el.getBoundingClientRect();
      window.__finger("touchstart", el, Math.round(rect.left + 30), Math.round(rect.top + rect.height / 2), 21);
    }, `.editor-file[data-path="${noteFile}"]`);
    await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
    const entry = await mp.evaluate(() => {
      const first = document.querySelector(".dc-context-menu .dropdown-item");
      const r = first.getBoundingClientRect();
      return { label: first.textContent.trim(), x: Math.round(r.x + r.width / 2), y: Math.round(r.y + r.height / 2) };
    });
    const lift = ([x, y, id]) => {
      const target = document.elementFromPoint(x, y) || document.body;
      window.__finger("touchend", target, x, y, id);
      target.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, clientX: x, clientY: y }));
    };
    await mp.evaluate(lift, [entry.x, entry.y, 21]);
    await sleep(500);
    assert(!(await mp.$(".swal2-container")), `the lift triggered '${entry.label}'`);
    assert(await mp.$(".dc-context-menu"), "the lift closed the menu");
    // The tap after it works as usual.
    await mp.evaluate(([x, y, id]) => {
      window.__finger("touchstart", document.elementFromPoint(x, y) || document.body, x, y, id);
    }, [entry.x, entry.y, 22]);
    await mp.evaluate(lift, [entry.x, entry.y, 22]);
    await mp.waitForSelector(".swal2-container", { timeout: 6000 });
    await mp.click(".swal2-cancel");
    await mp.waitForSelector(".swal2-container", { state: "detached", timeout: 4000 });
    await mp.evaluate(() => document.querySelector("[data-editor-backdrop]").click());
    await mp.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
  });

  await run("mobile landscape: the closed drawer stays fully offscreen", async () => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 1250, height: 390 } });
    const lp = await ctx.newPage();
    L.wirePage(lp, bag);
    try {
      await L.login(lp);
      await lp.goto(editorURL, { waitUntil: "domcontentloaded" });
      await lp.waitForSelector(".cm-editor", { state: "attached", timeout: 12000 });
      await lp.waitForSelector(".editor.editor-drawer-open", { timeout: 8000 }).catch(() => {});
      if (await lp.$(".editor.editor-drawer-open")) {
        await lp.evaluate(() => document.querySelector("[data-editor-backdrop]").click());
        await lp.waitForFunction(() => !document.querySelector(".editor.editor-drawer-open"), null, { timeout: 6000 });
      }
      await sleep(500);
      const right = await lp.$eval(".editor-tree-col", (el) => el.getBoundingClientRect().right);
      assert(right <= 0, `drawer leaks into the viewport, right edge at ${right}px`);
    } finally {
      await ctx.close();
    }
  });
}

module.exports = { drawerChecks };
