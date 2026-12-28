const L = require("./lib");
const { assert, BASE } = L;

// The words a newcomer reads on the controls: New project over the list and in
// the head of Projects on a phone, New coder, New shell and Editor on a card
// without a delete button, Start assistant on the empty Assistants page, New
// assistant first in the list of assistants with Ctrl+T in its tip, the Start
// coder form's help for Agent and Automatic approval with the approval still
// on, the empty editor's shortcuts for a mouse alone, and on a phone Terminals
// in an open terminal's head, which opens the list of every terminal as a
// sheet. Needs an instance without an assistant, with tests/e2e/fakes first on
// PATH.

const PROJECT = `dclab-${Date.now().toString(36)}`;

const shown = (page, selector) => page.evaluate((sel) => {
  const el = document.querySelector(sel);
  if (!el) return false;
  const style = getComputedStyle(el);
  const box = el.getBoundingClientRect();
  return style.display !== "none" && style.visibility !== "hidden" && box.width > 0 && box.height > 0;
}, selector);

L.runFeature("LABELS", async ({ page, run, mobilePage }) => {
  const shells = [];
  await L.createProject(page, PROJECT);
  try {
    await run("the empty Assistants page offers Start assistant in words", async () => {
      await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
      const button = page.locator("[data-assistant-none] .btn-primary").first();
      assert(await button.isVisible(), "the empty state has no start button");
      assert((await button.textContent()).trim() === "Start assistant", `the start button reads "${(await button.textContent()).trim()}"`);
    });

    await run("the list of assistants starts with New assistant in words, its tip names Ctrl+T", async () => {
      const NEW = ".dc-app > .dc-ctx [data-assistant-new-primary] .btn-primary";
      assert(await shown(page, NEW), "the list has no visible New assistant");
      const button = page.locator(NEW);
      assert((await button.textContent()).trim() === "New assistant", `the button reads "${(await button.textContent()).trim()}"`);
      const order = await page.evaluate((sel) => {
        const col = document.querySelector(".dc-app > .dc-ctx");
        const first = [...col.querySelectorAll("button, a[href], input")].find((el) => !el.closest(".dc-ctx-head") && el.offsetParent);
        return { first: first === document.querySelector(sel), headNew: col.querySelectorAll(".dc-ctx-head [data-assistant-new-label]").length };
      }, NEW);
      assert(order.first && order.headNew === 0, `New assistant is not the list's first control: ${JSON.stringify(order)}`);
      await button.hover();
      await page.waitForFunction(() => document.querySelector(".dc-tip:not([hidden]) kbd")?.textContent === "Ctrl+T", null, { timeout: 2000 });
      await page.mouse.move(5, 400);
      const mp = await mobilePage();
      await mp.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await mp.locator('.dc-tabbar [data-ctx-area="assistants"]').tap();
      await mp.waitForSelector("dc-ctx-sheet:not([hidden]) [data-assistant-new-primary] .btn-primary", { state: "visible", timeout: 8000 });
    });

    await run("a card names New coder and New shell and has no delete button, the list's head New project", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const card = page.locator(`[id="project-${PROJECT}"]`);
      for (const word of ["New coder", "New shell", "Editor"]) {
        assert(await card.getByText(word, { exact: true }).isVisible(), `the card shows no "${word}"`);
      }
      assert(await card.locator('form[action="/projects/delete"], .ti-trash.icon').count() === 0, "the card still carries a delete button");
      assert(await shown(page, '.dc-ctx .dc-ctx-tools a[href="/projects/new"]'), "the list's head has no visible New project");
      assert((await page.locator('.dc-ctx .dc-ctx-tools a[href="/projects/new"]').textContent()).trim() === "New project", "New project carries no word");
    });

    await run("a phone has New project in the head of Projects, a wide window in its list alone", async () => {
      const HEAD = ".dc-work-head [data-project-new]";
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      assert(await shown(mp, HEAD), "the phone's head has no New project");
      const wide = await mp.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      assert(wide <= 0, `the page is ${wide}px too wide`);
      await L.waitUpgraded(mp, ["dc-form-modal"]);
      await mp.locator(HEAD).tap();
      await mp.waitForSelector('.modal.show [name="project_name"]', { state: "visible", timeout: 8000 });
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert(!(await shown(page, HEAD)), "a wide window shows New project twice");
    });

    await run("the empty editor lists its shortcuts for a mouse and not on a phone", async () => {
      const KEYS = "[data-editor-placeholder] .editor-placeholder-keys";
      const url = `${BASE}/projects/${encodeURIComponent(PROJECT)}/editor`;
      const mp = await mobilePage();
      await mp.goto(url, { waitUntil: "domcontentloaded" });
      await page.goto(url, { waitUntil: "domcontentloaded" });
      assert(await shown(page, KEYS), "a wide window lists no shortcuts");
      assert(!(await shown(mp, KEYS)), "a phone lists keyboard shortcuts");
    });

    await run("Start coder explains Agent and Automatic approval and keeps the approval on", async () => {
      await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(PROJECT)}`, { waitUntil: "domcontentloaded" });
      const hint = page.locator("#automatic-approval-hint");
      assert(await hint.isVisible(), "Automatic approval has no visible help");
      assert(/without asking you/.test(await hint.textContent()), `the approval help reads "${await hint.textContent()}"`);
      assert(await page.locator('input[name="automatic_approval"]').isChecked(), "Automatic approval is no longer on by default");
      const agent = page.locator("[data-coder-agents]:not([hidden]) [data-agent-hint]");
      assert(await agent.count() === 0 || await agent.isVisible(), "the agent help of the picked coder is hidden");
      assert(await page.locator("[data-agent-hint]").count() > 0, "no coder explains its agents");
    });

    await run("an open terminal on a phone shows Terminals, which opens the list of terminals", async () => {
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await Promise.all([
        mp.waitForURL(/\/shells\/(?!new)[^/]+$/, { timeout: 15000 }),
        mp.locator(`[id="project-${PROJECT}"]`).getByText("New shell", { exact: true }).tap(),
      ]);
      shells.push(mp.url());
      const back = mp.locator("[data-terminals-back]");
      assert(await shown(mp, "[data-terminals-back]"), "the phone's terminal head has no way back");
      assert((await back.textContent()).trim() === "Terminals", `the way back reads "${(await back.textContent()).trim()}"`);
      await back.tap();
      await mp.waitForSelector("dc-ctx-sheet:not([hidden]) .dc-ctx-title:has-text('Terminals')", { timeout: 8000 });
      const plus = mp.locator("dc-ctx-sheet [data-tabs-new-menu]");
      assert((await plus.textContent()).trim() === "New", `the plus menu reads "${(await plus.textContent()).trim()}"`);
      const id = new URL(shells[0]).pathname.split("/").pop();
      assert(await mp.locator(`dc-ctx-sheet [href$="/shells/${id}"]`).count() > 0, "the sheet does not list the open shell");
      await page.goto(shells[0], { waitUntil: "domcontentloaded" });
      assert(!(await shown(page, "[data-terminals-back]")), "a wide window shows the phone's way back");
      const words = (await page.locator(".attach-desktop button:visible").allInnerTexts()).map((text) => text.trim());
      assert(words.join() === "Copy,Refresh,Shortcuts", `the footer's buttons read ${JSON.stringify(words)}`);
    });
  } finally {
    for (const url of shells) await L.deleteShell(page, url).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
