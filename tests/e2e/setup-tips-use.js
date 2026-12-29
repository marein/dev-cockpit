const fs = require("fs");
const http = require("http");
const path = require("path");
const { spawnSync } = require("child_process");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { until, postTo } = require("./slack-page");

// What the tips of the Setup page say (setupTips of internal/web/setuptips.go),
// followed on a desktop and a 390x844 touch phone, chromium: the link of each
// leads to its place, and the control each tip but the install one names is
// used, so one that moved or changed fails here. Two are only looked at: the
// trigger's form for its options, no trigger is made or runs, and the status
// line's page for the values it offers. The quotes, of a message and of a Markdown
// file under Files, are made on the desktop alone, with Q, never with Quote. A
// guest of the link the share tip makes sees no tip. setup-tips.js covers the
// page itself.
//
// Needs an instance of the shape of setup-tips.js with its local API socket
// (APISOCK), its state directory (STATE_DIR) and its projects directory under
// AUX_DIR. SHOTS_DIR takes a picture of the split.

const APISOCK = process.env.APISOCK || "";
const STATE_DIR = process.env.STATE_DIR || "";
const PROJECTS = path.join(process.env.AUX_DIR || "", "projects");
const SHOTS = process.env.SHOTS_DIR || "";
const BOX = "[data-assistant-input]";
const PROJECT = "zztips";

const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, `tips-${name}.png`) }) : null);
const tip = (id) => `[data-setup-tip="${id}"]`;

async function open(page, where, ...elements) {
  await page.goto(`${BASE}${where}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  const missing = await L.waitUpgraded(page, ["dc-notifications", ...elements]);
  assert(!missing.length, `not upgraded: ${missing}`);
  await sleep(400);
}

function overSocket(method, target, body = "") {
  return new Promise((resolve, reject) => {
    const req = http.request({ socketPath: APISOCK, path: target, method, headers: { Accept: "application/json", "Content-Type": "application/x-www-form-urlencoded" } }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, text: raw }));
    });
    req.on("error", reject);
    req.end(body);
  });
}

// spot is where a text stands in the terminal, read off its mirror.
const spot = (page, needle) => until(`"${needle}" in the terminal`, () => page.evaluate((text) => {
  const node = document.querySelector("#terminal .attach-selection")?.firstChild;
  const at = node ? node.data.lastIndexOf(text) : -1;
  if (at < 0) return null;
  const range = document.createRange();
  range.setStart(node, at + 1);
  range.setEnd(node, at + 2);
  const box = range.getBoundingClientRect();
  return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
}, needle), 10000);

const tab = (id) => `terminal-tabs .terminal-tab[data-tab-id="${id}"]`;
const idOf = (url) => new URL(url).pathname.split("/").pop();
const centre = async (page, sel) => { const b = await page.locator(sel).first().boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2 }; };

L.runFeature("setup-tips-use", async ({ browser, page, run, mobilePage }) => {
  assert(APISOCK && STATE_DIR && fs.existsSync(PROJECTS), "APISOCK, STATE_DIR or AUX_DIR is not set, see the head of this file");
  const phone = await mobilePage();
  for (const one of [page, phone]) one.setDefaultTimeout(10000);
  await L.createProject(page, PROJECT);
  fs.writeFileSync(path.join(PROJECTS, PROJECT, "main.go"), "package main\n\nfunc main() {\n\tprintln(1)\n}\n");
  let assistant = "";
  const shells = [];

  await run("every link of a tip leads to its place", async () => {
    await open(phone, "/setup", "dc-setup");
    const links = await phone.$$eval("[data-setup-tip] a", (all) => all.map((a) => [a.closest("[data-setup-tip]").dataset.setupTip, a.getAttribute("href")]));
    assert(links.length === 8, `${links.length} tips carry a link`);
    for (const [id, href] of links) {
      await open(phone, "/setup", "dc-setup");
      await phone.locator(`${tip(id)} summary`).tap();
      await phone.locator(`${tip(id)} a`).tap();
      if (id === "share") {
        await phone.locator('.modal.show form[action^="/settings/sharing/new"]').waitFor();
        continue;
      }
      await phone.waitForURL((url) => url.pathname !== "/setup", { waitUntil: "domcontentloaded" });
      const hash = href.split("#")[1];
      if (hash) assert(await phone.locator(`#${hash}`).isVisible(), `${id} leads to no ${hash}`);
      assert(await phone.locator(".dc-work-head").first().isVisible(), `${id} leads to no page`);
    }
  });
  await run("switcher: Ctrl twice opens the list, a few letters and Enter open a project's editor", async () => {
    for (let i = 0; i < 2; i += 1) shells.push(await L.createShell(page, PROJECT));
    await page.waitForSelector("terminal-attach");
    await sleep(600);
    await page.keyboard.press("Control");
    await page.keyboard.press("Control");
    await page.waitForSelector(".terminal-switcher-panel");
    await page.keyboard.type(`${PROJECT} editor`);
    await sleep(400);
    await page.keyboard.press("Enter");
    await page.waitForURL(`**/projects/${PROJECT}/editor**`);
  });

  await run("file-links: a click on the desktop and a tap on the phone open the file at its line", async () => {
    await page.goto(shells[0], { waitUntil: "domcontentloaded" });
    await page.waitForSelector("terminal-attach .xterm-screen");
    await sleep(800);
    await page.click("#terminal .xterm-screen");
    // On the phone a long prompt wraps and tmux scrolls the top rows away.
    await page.keyboard.type("clear; seq 12; echo see main.go:3 now");
    await page.keyboard.press("Enter");
    await sleep(1200);
    const at = await spot(page, "main.go:3");
    await until("the link", async () => {
      await page.mouse.move(at.x, at.y + 200);
      await page.mouse.move(at.x, at.y);
      await sleep(300);
      return page.locator("#terminal .xterm-screen.xterm-cursor-pointer").count();
    }, 8000);
    await page.mouse.click(at.x, at.y);
    await page.waitForURL(/\/editor\?/);
    await L.waitEditorCursor(page, { path: "main.go", line: 3, col: 1 });
    await phone.goto(shells[0], { waitUntil: "domcontentloaded" });
    await phone.waitForSelector("terminal-attach .xterm-screen");
    await sleep(1200);
    const finger = await spot(phone, "main.go:3");
    await phone.touchscreen.tap(finger.x, finger.y);
    await phone.waitForURL(/\/editor\?/);
  });

  await run("swipe: a stroke across the middle leads the phone to the next terminal", async () => {
    await phone.goto(shells[0], { waitUntil: "domcontentloaded" });
    await phone.waitForSelector("terminal-attach .xterm-screen");
    await sleep(1000);
    const cdp = await phone.context().newCDPSession(phone);
    const at = await centre(phone, "#terminal .xterm-screen");
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: at.x + 80, y: at.y }] });
    for (let i = 1; i <= 10; i += 1) {
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: at.x + 80 - 18 * i, y: at.y }] });
      await sleep(16);
    }
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await phone.waitForURL(shells[1]);
  });

  await run("split: a tab dropped on the middle of another shares one view", async () => {
    await page.goto(shells[0], { waitUntil: "domcontentloaded" });
    await page.waitForSelector(tab(idOf(shells[1])));
    await sleep(1000);
    const from = await centre(page, tab(idOf(shells[1])));
    const to = await centre(page, tab(idOf(shells[0])));
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    for (let i = 1; i <= 8; i += 1) {
      await page.mouse.move(from.x, from.y + (to.y - from.y) * (i / 8), { steps: 2 });
      await sleep(20);
    }
    await page.waitForSelector(".terminal-tab-group-target", { timeout: 3000 });
    await sleep(400);
    await page.mouse.up();
    await page.waitForURL(/\/splits\//);
    await until("two terminals", async () => await page.locator("terminal-attach .xterm-screen:visible").count() === 2, 8000);
    await shot(page, "split");
  });

  await run("quote: a selected passage and Q, then the reply goes out with it", async () => {
    assistant = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
    await page.goto(`${BASE}/assistants/${assistant}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]");
    await page.fill(BOX, "ECHO_ANSWER\nThe login works and the tests pass.");
    await page.keyboard.press("Enter");
    const answer = '[data-assistant-message][data-state="complete"], [data-message-id][data-state="complete"]';
    await until("the answer", async () => (await page.locator(answer).last().innerText().catch(() => "")).includes("the tests pass"), 20000);
    await sleep(800);
    await page.locator(answer).last().getByText("the tests pass").click({ clickCount: 3 });
    await page.keyboard.press("q");
    await page.waitForSelector("dc-assistant [data-quote-tray-card]");
    await page.keyboard.type("Which tests?");
    await page.keyboard.press("Enter");
    await until("the quote sent", async () => !(await page.locator("dc-assistant [data-quote-tray-card]").count()), 8000);
  });

  await run("quote: a passage of a Markdown file under Files and Q, then it goes out too", async () => {
    const dir = path.join(STATE_DIR, "assistant/instances", assistant, "workspace/assistant-files");
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, "plan.md"), "# Plan\n\nStop the old service first.\n");
    await page.click("[data-assistant-files-tab]");
    await page.click('[data-assistant-listed-file="assistant-files/plan.md"] [data-file-open]');
    await page.locator("dc-file-view [data-file-markdown]").getByText("Stop the old service first.").click({ clickCount: 3 });
    await page.keyboard.press("q");
    await page.waitForSelector('dc-assistant [data-quote-tray-card][data-quote-file="assistant-files/plan.md"]');
    await page.fill(BOX, "Why first?");
    await page.press(BOX, "Enter");
    await until("the quote sent", async () => !(await page.locator("dc-assistant [data-quote-tray-card]").count()), 8000);
  });

  await run("mention: @ lists the projects and puts a file's full path into the message", async () => {
    await page.goto(`${BASE}/assistants/${assistant}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]");
    await L.waitUpgraded(page, ["dc-file-mention", "dc-skill-mention"]);
    await page.click(BOX);
    await page.keyboard.type(`@${PROJECT}`);
    await page.locator('[data-mention-list] [role="option"]', { hasText: PROJECT }).first().click();
    await page.locator('[data-mention-list] [role="option"]', { hasText: "main.go" }).first().click();
    const value = await page.inputValue(BOX);
    assert(value.trim() === path.join(PROJECTS, PROJECT, "main.go"), `the box holds ${value}`);
    await page.fill(BOX, "");
  });

  await run("skill: / at the start lists the coder's skills and picks one", async () => {
    await page.click(BOX);
    await page.keyboard.type("/");
    await page.locator('[data-skill-list] [role="option"]').first().click();
    assert(/^\/\S+ $/.test(await page.inputValue(BOX)), `the box holds ${await page.inputValue(BOX)}`);
    await page.fill(BOX, "");
  });

  await run("line-comments: a click on a line number writes one, which an assistant reads", async () => {
    await page.goto(`${BASE}/projects/${PROJECT}/editor?file=main.go`, { waitUntil: "domcontentloaded" });
    await L.editorReady(page);
    const number = page.locator(".cm-lineNumbers .cm-gutterElement:visible").filter({ hasText: /^3$/ }).first();
    await number.waitFor();
    await number.click();
    await page.waitForFunction(() => document.activeElement?.matches("[data-line-comment-text]"));
    await page.keyboard.type("Print a greeting instead.");
    await page.keyboard.press("Control+Enter");
    await until("the comment", async () => (await overSocket("GET", `/projects/${PROJECT}/editor/comments?as=${assistant}`)).text.includes("Print a greeting instead."), 8000);
  });

  await run("trigger: its form offers a schedule and a failed pipeline", async () => {
    await page.goto(`${BASE}/triggers`, { waitUntil: "domcontentloaded" });
    await page.locator("[data-global-trigger-new]").first().click();
    const form = page.locator('form:has(option:text-is("Pipeline failed"))');
    await form.first().waitFor({ state: "attached" });
    assert(await form.locator('option:text-is("Schedule")').count() > 0, "the form offers no schedule");
  });

  await run("share: a new link opens a project without a login and shows no tip", async () => {
    const made = await postTo(page, "/settings/sharing/new", { name: "Tips e2e", project: PROJECT, amount: "1", unit: "hours" });
    const link = made.text.match(/\/share\/[A-Za-z0-9_-]+/)?.[0];
    assert(link, "no link was made");
    const guest = await L.newMobile(browser);
    const seen = await guest.newPage();
    await seen.goto(`${BASE}${link}`, { waitUntil: "domcontentloaded" });
    assert((await seen.content()).includes(PROJECT) && await seen.locator("[data-setup-tip], dc-setup-ring").count() === 0, "the guest sees no project, or a tip");
    assert((await seen.request.post(`${BASE}${link}/setup`, { form: { form: "read", id: "share" } })).status() === 404, "a guest reaches the setup");
    await guest.close();
  });

  await run("worktree-script: a new worktree gets the .env file named in .worktreeinclude, then the script runs in it", async () => {
    const dir = path.join(PROJECTS, PROJECT);
    fs.writeFileSync(path.join(dir, ".gitignore"), ".env\n");
    fs.writeFileSync(path.join(dir, ".env"), "KEY=1\n");
    fs.writeFileSync(path.join(dir, ".worktreeinclude"), ".env\n");
    for (const args of [["init", "-q", "-b", "main"], ["add", "."], ["-c", "user.name=E2E", "-c", "user.email=e2e@example.test", "commit", "-qm", "one"]]) assert(spawnSync("git", ["-c", "safe.directory=*", "-C", dir, ...args]).status === 0, `git ${args[0]} failed`);
    await open(page, "/settings/projects/worktrees");
    await page.fill("#post-script", '#!/bin/sh\ncp .env seen-by-the-script\n');
    await page.click("#settings-projects-worktrees button[type=submit]");
    await page.waitForLoadState("domcontentloaded");
    const made = await page.evaluate(async (main) => {
      const body = new URLSearchParams({ csrf_token: document.querySelector('meta[name="csrf-token"]').content, create: `worktree:${main}`, branch_mode: "new", new_branch: "tips", start: "main", project_name: `${main}-tree` });
      const res = await fetch("/projects?modal=1", { method: "POST", body, headers: { Accept: "application/json" } });
      return `${res.status} ${await res.text()}`;
    }, PROJECT);
    await until(`the copied file (${made.slice(0, 200)})`, () => fs.existsSync(path.join(PROJECTS, `${PROJECT}-tree`, "seen-by-the-script")), 15000);
  });

  await run("status-line: its page offers the context, the cost and the limits", async () => {
    await open(page, "/settings/coders/claude/statusline", "dc-claude-statusline");
    const offered = await page.evaluate(() => document.querySelector("dc-claude-statusline").getAttribute("values"));
    for (const value of ["Context used", "Cost", "Weekly limit"]) assert(offered.includes(value), `the page offers no ${value}`);
  });
});
