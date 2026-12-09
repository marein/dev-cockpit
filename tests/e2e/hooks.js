const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, confirmSwal, submitBtn } = L;

// The claude hooks, `/settings/coders/claude/hooks`: every hook a claude
// session runs, grouped by source. Yours, the command hooks of
// ~/.claude/settings.json, are created, edited and deleted from a hook's own
// page; each enabled plugin's hooks fold under one read only row; the
// cockpit's own turn hooks are one locked row that unfolds to its events. A
// hook of another type shows read only. A hook's page shows the files its
// command names in dc-code-view, the editor's read only view.
//
// Routes: GET /hooks, GET /hooks/new, POST /hooks, GET /hooks/:id (read only
// view), GET /hooks/:id/edit, POST /hooks/:id, POST /hooks/:id/delete. The id
// is derived from the hook's place and content, so a form of a hook that
// changed since finds nothing.
//
// It needs a throwaway instance whose HOME holds the fixture: a settings.json
// with a PreToolUse group of a command hook and a prompt hook, a Stop command
// hook, both running ~/.claude/hooks/lint-gate.sh, and the enabled plugin
// ralph-loop@claude-plugins-official whose hooks/hooks.json runs
// stop-hook.sh. SETTINGS names that settings.json as the runner sees it, the
// runner reads it to prove a save keeps every other key. SHOTS, if set, is a
// folder the list and the edit page are photographed into, desktop and phone.
//
// Gotchas:
// - pe.js posts a form and swaps the page in place, so a refusal's status is
//   read off the POST's own response, not off a navigation.
// - The timeout field carries min="1", so the browser refuses -5 before the
//   server sees it. The server's refusal is driven with the attribute removed.
// - dc-code-view loads CodeMirror from the CDN; the check waits for
//   .cm-content and reads contenteditable, never only that the element is
//   there.
// - The content of a closed <details> keeps a box in Chromium, hidden by
//   content-visibility, so a fold is read with checkVisibility().

const PAGE = `${BASE}/settings/coders/claude/hooks`;
const SETTINGS = process.env.SETTINGS;
const SHOTS = process.env.SHOTS;

const save = (page) => submitBtn(page, "#hook_command").click();
const readSettings = () => JSON.parse(fs.readFileSync(SETTINGS, "utf8"));
const rowOf = (page, text) => page.locator("a.list-group-item[data-hook]", { hasText: text });
const visible = (loc) => loc.evaluate((e) => { const r = e.getBoundingClientRect(); return e.checkVisibility({ visibilityProperty: true }) && r.width > 0 && r.height > 0; });
const shot = async (page, name) => { if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `hooks-tab-${name}.png`), fullPage: false }); };

L.runFeature("HOOKS", async ({ page, run, mobilePage }) => {
  assert(SETTINGS && fs.existsSync(SETTINGS), "SETTINGS names no readable settings.json");
  const before = readSettings();
  const command = `echo hooks-e2e-${Date.now().toString(36)}`;

  await run("the Hooks tab stands after Skills and lists yours, the plugins' and the cockpit's hooks apart", async () => {
    await page.goto(PAGE, { waitUntil: "domcontentloaded" });
    const tabs = await page.$$eval("[data-coder-sections] .nav-link", (as) => as.map((a) => [a.textContent.trim(), a.classList.contains("active")]));
    const names = tabs.map((t) => t[0]);
    assert(names.indexOf("Hooks") === names.indexOf("Skills") + 1, `tabs: ${names}`);
    assert(tabs.find((t) => t[0] === "Hooks")[1], "the Hooks tab is not active");
    const sections = await page.$$eval("[data-hook-section]", (hs) => hs.map((h) => h.textContent.trim()));
    assert(sections.join("|") === "Yours · 3|From plugins · 1|Cockpit", `sections: ${sections}`);
    assert(await rowOf(page, "lint-gate.sh").count() === 2, "the two lint-gate hooks are not listed");
    assert(await rowOf(page, "Prompt hook").count() === 1, "the prompt hook is not listed");
    assert(await page.locator('form[action$="/delete"], a[href$="/edit"]').count() === 0, "the list offers edit or delete");
    assert(!(await page.textContent("[data-page-content]")).includes("bash "), "the list shows a full command");
    const gate = rowOf(page, "lint-gate.sh").filter({ hasText: "15 min" });
    assert(await gate.locator("[data-hook-event]").textContent() === "Stop", "the Stop gate's event chip is missing");
    await shot(page, "list-desktop");
  });

  await run("the cockpit's hooks are one locked row that unfolds to its events", async () => {
    await page.goto(PAGE, { waitUntil: "domcontentloaded" });
    const row = page.locator("[data-hook-cockpit]");
    assert(await row.count() === 1, "no cockpit row");
    const lock = await row.locator(".ti-lock").getAttribute("title");
    assert(/managed by the cockpit/.test(lock), `lock title: ${lock}`);
    const events = row.locator("[data-hook]");
    const count = await events.count();
    assert(count >= 10 && (await row.locator("summary").textContent()).includes(`On ${count} events`), `cockpit events: ${count}`);
    assert(!(await visible(events.first())), "the cockpit's events show folded");
    await row.locator("summary").click();
    assert(await visible(events.first()), "the cockpit's events do not unfold");
    const id = await events.first().getAttribute("data-hook");
    await Promise.all([page.waitForURL(`${PAGE}/${id}`), events.first().click()]);
    assert((await page.textContent("[data-hook-note]")).includes("managed by the cockpit"), "the managed hook's page has no note");
    assert((await page.textContent(".dc-hook-command-block")).includes("notification-inbox"), "the managed hook's page shows no command");
    assert(await page.locator('form[action$="/delete"], a[href$="/edit"]').count() === 0, "a managed hook's page offers edit or delete");
    await page.goto(`${PAGE}/${id}/edit`, { waitUntil: "domcontentloaded" });
    assert(page.url() === PAGE, `edit of a managed hook landed on ${page.url()}`);
    assert((await page.textContent("body")).includes("This hook is managed by the cockpit"), "no managed flash");
  });

  await run("a plugin's hooks fold under its row, read only, the script in the read only editor view", async () => {
    await page.goto(PAGE, { waitUntil: "domcontentloaded" });
    const plugin = page.locator('[data-hook-plugin="ralph-loop"]');
    const summary = await plugin.locator("summary").textContent();
    assert(summary.includes("1 hook") && summary.includes("Stop") && summary.includes("claude-plugins-official") && summary.includes("Read only"), `plugin row: ${summary}`);
    const row = rowOf(plugin, "stop-hook.sh");
    assert(!(await visible(row)), "the plugin's hook shows folded");
    await plugin.locator("summary").click();
    assert(await visible(row), "the plugin's hook does not unfold");
    await Promise.all([page.waitForURL(/\/hooks\/[0-9a-f]+$/), row.click()]);
    assert((await page.textContent("[data-hook-note]")).includes("comes from a plugin"), "no plugin note");
    assert(await page.locator('form[action$="/delete"]').count() === 0, "a plugin hook offers delete");
    await page.waitForSelector("dc-code-view .cm-content", { timeout: 15000 });
    assert(await page.getAttribute("dc-code-view .cm-content", "contenteditable") === "false", "the script view is editable");
    assert((await page.textContent("dc-code-view .cm-content")).includes('echo "plugin stop hook"'), "the plugin script is not shown");
  });

  await run("a refused timeout renders the form again with the error at its field", async () => {
    await page.goto(`${PAGE}/new`, { waitUntil: "domcontentloaded" });
    await page.selectOption("#hook_event", "Stop");
    await page.fill("#hook_command", command);
    await page.evaluate(() => document.getElementById("hook_timeout").removeAttribute("min"));
    await page.fill("#hook_timeout", "-5");
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.request().method() === "POST" && r.url() === PAGE),
      save(page),
    ]);
    assert(response.status() === 422, `answered ${response.status()}`);
    await page.waitForSelector("#hook_timeout-error", { state: "visible", timeout: 8000 });
    assert(await page.inputValue("#hook_command") === command, "the command was not kept");
    assert(JSON.stringify(readSettings()) === JSON.stringify(before), "a refused hook changed the file");
  });

  await run("a hook is added, edited from its page with its script shown read only, and deleted there, every other key kept", async () => {
    await page.goto(PAGE, { waitUntil: "domcontentloaded" });
    await Promise.all([page.waitForURL(`${PAGE}/new`), page.locator("[data-page-content] a", { hasText: "Add hook" }).first().click()]);
    await page.selectOption("#hook_event", "PostToolUse");
    await page.fill("#hook_matcher", "Edit");
    await page.fill("#hook_command", command);
    await page.fill("#hook_timeout", "15");
    await Promise.all([page.waitForURL(PAGE), save(page)]);
    assert((await page.textContent("body")).includes("Hook created."), "no created flash");
    const created = readSettings().hooks.PostToolUse.find((g) => g.matcher === "Edit").hooks[0];
    assert(created.command === command && created.timeout === 15 && created.type === "command", `written: ${JSON.stringify(created)}`);
    assert(await rowOf(page, command).filter({ hasText: "15s" }).count() === 1, "the added hook is not titled by its command");

    const gate = rowOf(page, "lint-gate.sh").filter({ hasText: "40s" });
    await Promise.all([page.waitForURL(/\/hooks\/[0-9a-f]+$/), gate.click()]);
    await Promise.all([page.waitForURL(/\/edit$/), page.locator("a", { hasText: "Edit hook" }).click()]);
    await page.waitForSelector("dc-code-view .cm-content", { timeout: 15000 });
    assert((await page.textContent("dc-code-view .cm-content")).includes("task lint"), "the gate script is not shown");
    assert(await page.locator("dc-code-view .cm-lineNumbers .cm-gutterElement", { hasText: /^3$/ }).count() === 1, "no line numbers");
    await page.click("dc-code-view .cm-content");
    await page.keyboard.type("typed");
    assert(!(await page.textContent("dc-code-view .cm-content")).includes("typed"), "the script view took keys");
    await shot(page, "edit-desktop");
    await page.fill("#hook_status_message", "Gate edited");
    await Promise.all([page.waitForURL(PAGE), save(page)]);
    assert(await rowOf(page, "Gate edited").count() === 1, "the edited hook is not titled by its status message");
    const pre = readSettings().hooks.PreToolUse[0].hooks;
    assert(pre[0].statusMessage === "Gate edited" && pre[0].timeout === 40, `edited: ${JSON.stringify(pre[0])}`);
    assert(pre[1].type === "prompt" && pre[1].prompt === "Is this command safe?", "the prompt hook changed");

    await Promise.all([page.waitForURL(/\/hooks\/[0-9a-f]+$/), rowOf(page, command).click()]);
    await page.locator("button", { hasText: "Delete hook" }).click();
    await confirmSwal(page);
    await page.waitForURL(PAGE, { timeout: 8000 });
    await page.waitForFunction((c) => ![...document.querySelectorAll("[data-hook]")].some((r) => r.textContent.includes(c)), command, { timeout: 8000 });
    const after = readSettings();
    assert(!after.hooks.PostToolUse, "the emptied PostToolUse event stays");
    for (const key of ["env", "permissions", "enabledPlugins", "theme"]) {
      assert(JSON.stringify(after[key]) === JSON.stringify(before[key]), `${key} changed`);
    }
  });

  await run("the list and the edit page fit a phone", async () => {
    const mp = await mobilePage();
    await mp.goto(PAGE, { waitUntil: "domcontentloaded" });
    await mp.locator("[data-hook-cockpit] summary").click();
    await mp.locator('[data-hook-plugin="ralph-loop"] summary').click();
    assert(!(await mp.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1)), "the list scrolls sideways");
    await shot(mp, "list-phone");
    const gate = rowOf(mp, "lint-gate.sh").filter({ hasText: "15 min" });
    await Promise.all([mp.waitForURL(/\/hooks\/[0-9a-f]+$/), gate.click()]);
    await Promise.all([mp.waitForURL(/\/edit$/), mp.locator("a", { hasText: "Edit hook" }).click()]);
    await mp.waitForSelector("dc-code-view .cm-content", { timeout: 15000 });
    assert(!(await mp.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1)), "the edit page scrolls sideways");
    await shot(mp, "edit-phone");
  });
});
