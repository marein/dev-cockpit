const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;
const { guestPage } = require("./project-share-guest");

// What a steered coder changed, under the report of its job
// (dc-turn-changes over GET /assistants/:id/messages/:messageId/changes,
// internal/turndiff), chromium. Off by default: a job that changes files
// reports without a fold until the switch under Settings › Assistants › Jobs
// is on, which the runner then flips in the browser. A job is steered on a coder of a git project
// whose working copy is already dirty, the turn is faked: the runner edits,
// adds, deletes and renames files in the project, commits the rename the
// way a coder would, and rings the coder's Stop hook, so the check reports
// done. The report carries one fold, closed, its line counting the files and
// the lines added and removed. Opening it loads the tree: folders with their
// counts summed, a folder holding a folder alone standing as one row, each
// file with its status letter and counts, nothing of the file that was dirty
// before the job. A file opens its diff in place, added and removed lines
// tinted apart from the context by paint, a hostile line as text; it closes
// again, and so does the fold, read by real visibility. A reload brings the
// fold back closed. A second job on the same coder whose leg changes
// nothing and a job in a project without git report without a fold. On a
// phone the open fold and a long line of a diff stay inside the bubble, the
// diff scrolling sideways in its own box. A guest of a link to the assistant
// opens the fold and a file's diff under the link, every request staying
// under it, and the changes route of another assistant answers the plain
// 404. Switched off again the fold leaves the owner's and the guest's report
// and comes back with the switch. Show job reports expanded, off at first,
// opens the report of a DONE note past its preview for the owner and the
// guest, which still folds by hand, and switched off it stands folded again.
//
// Instance: like assistant-share.js's (tests/e2e/fakes first on PATH, a
// scratch HOME, --projects-dir and --state-dir of its own) with the claude
// notify inbox mounted (-v <state-dir>/notification-inbox/claude:/inbox
// -e NOTIFY_DIR=/inbox) and its --projects-dir mounted into the runner at
// the same path, where the runner's git edits the project. About a minute.

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const TAG = Date.now().toString(36).slice(-5);
const REPO = `turns${TAG}`;
const PLAIN = `turnsplain${TAG}`;
const ORIGIN = new URL(BASE).origin;

function git(dir, ...args) {
  return execFileSync("git", ["-c", "user.name=e2e", "-c", "user.email=e2e@localhost", "-c", "commit.gpgsign=false", "-C", dir, ...args], { encoding: "utf8" });
}

function write(dir, rel, content) {
  fs.mkdirSync(path.dirname(path.join(dir, rel)), { recursive: true });
  fs.writeFileSync(path.join(dir, rel), content);
}

function ring(session) {
  const file = path.join(NOTIFY_DIR, `${Date.now()}-${Math.floor(Math.random() * 1e6)}`);
  fs.writeFileSync(`${file}.tmp`, JSON.stringify({ session_id: session, hook_event_name: "Stop" }));
  fs.renameSync(`${file}.tmp`, `${file}.json`);
}

async function postAs(page, target, body) {
  return page.evaluate(async ({ target, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(target, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: res.ok, status: res.status, text: await res.text() };
  }, { target, body });
}

async function postJSON(page, target, body) {
  const res = await postAs(page, target, body);
  assert(res.ok, `POST ${target} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return JSON.parse(res.text || "{}");
}

async function newCoder(page, dir, name) {
  const made = await postJSON(page, "/coders/new", { name, project: dir, coder: "claude", automatic_approval: "on", prompt: `job-${name}` });
  assert(made.id, `no coder made: ${JSON.stringify(made)}`);
  return made.id;
}

const steer = (page, owner, terminal) => postJSON(page, "/assistants/jobs", { form: "steer", assistant: owner, terminal, task: "Change the files", done_when: "WAKE_DONE: the files are changed" });

async function jobState(page, owner, terminal) {
  const html = await page.evaluate(async (p) => (await fetch(p)).text(), `/assistants/jobs?assistant=${owner}`);
  return (html.match(new RegExp(`data-assistant-job="${terminal}"[\\s\\S]*?data-assistant-job-state="([a-z]+)"`)) || [])[1] || "";
}

async function waitDone(page, owner, terminal) {
  const until = Date.now() + 45000;
  while (Date.now() < until) {
    if (await jobState(page, owner, terminal) === "done") return;
    await sleep(400);
  }
  throw new Error(`the job on ${terminal} never reported done`);
}

// reports are the job reports of the thread on the page, oldest first.
const reports = (p) => p.locator('[data-assistant-message]:has([data-assistant-wake="done"])');

const shown = (p, selector) => p.evaluate((s) => {
  const el = document.querySelector(s);
  return !!el && el.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && el.getBoundingClientRect().height > 0;
}, selector);

// treeOf reads the open tree of a fold: every row with its kind, name, path,
// status and counts.
const treeOf = (p, scope) => p.evaluate((s) => [...document.querySelectorAll(`${s} [data-turn-tree] details`)].map((d) => ({
  folder: d.hasAttribute("data-turn-folder"),
  path: d.dataset.turnFolder || d.dataset.turnFile,
  status: d.dataset.turnStatus || "",
  name: d.querySelector(":scope > summary [data-turn-name]").textContent.trim(),
  counts: d.querySelector(":scope > summary [data-turn-counts]").dataset.turnCounts,
  letter: d.querySelector(":scope > summary .dc-turn-status")?.textContent.trim() || "",
  open: d.open,
})), scope);

async function bringUp(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
}

// switchJobs flips a switch under Settings › Assistants › Jobs the way a user
// does and reads it back from a fresh load.
async function switchJobs(page, id, on) {
  await bringUp(page, `${BASE}/settings/assistant/jobs`);
  const box = page.locator(`#${id}`);
  await box.waitFor({ state: "visible", timeout: 10000 });
  await box.setChecked(on);
  await Promise.all([
    page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/settings/assistant/jobs", { timeout: 10000 }),
    page.click('#settings-assistant-jobs button[type="submit"]'),
  ]);
  await bringUp(page, `${BASE}/settings/assistant/jobs`);
  await box.waitFor({ state: "visible", timeout: 10000 });
  assert((await box.isChecked()) === on, `the switch ${id} reads ${!on} after it was saved ${on}`);
}

const switchTurnChanges = (page, on) => switchJobs(page, "assistant-turn-changes", on);

// noteFold reads a note's fold: what its button says and whether its report
// is on the screen.
const noteFold = (p, scope) => p.evaluate((s) => {
  const rest = document.querySelector(`${s} [data-assistant-note-rest]`);
  return {
    expanded: document.querySelector(`${s} [data-assistant-note-fold]`)?.getAttribute("aria-expanded") || "",
    shown: !!rest && rest.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && rest.getBoundingClientRect().height > 0,
  };
}, scope);

async function openThread(page, owner) {
  await bringUp(page, `${BASE}/assistants/${owner}`);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

L.runFeature("assistant-turn-changes", async ({ browser, page, run, mobilePage, bag }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox, "
    + "without the notify inbox no check reports and this runner would check nothing");
  const fx = { coders: [] };
  const report = () => `#message-${fx.report}`;
  try {
    await run("with the switch off by default a job's report carries no fold", async () => {
      await bringUp(page, `${BASE}/projects`);
      for (const name of [REPO, PLAIN]) await L.createProject(page, name);
      fx.dir = await L.projectPath(page, REPO);
      fx.plain = await L.projectPath(page, PLAIN);
      assert(fs.existsSync(fx.dir), `the projects dir is not mounted at ${fx.dir}`);
      git(fx.dir, "init", "-q");
      write(fx.dir, "README.md", "# Turns\n");
      write(fx.dir, "src/app.js", "const a = 1;\nconst b = 2;\nconst c = 3;\n");
      write(fx.dir, "old.txt", "remove me\nand me\n");
      write(fx.dir, "docs/guide.md", "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\n");
      write(fx.dir, "dirty.txt", "clean\n");
      git(fx.dir, "add", "-A");
      git(fx.dir, "commit", "-qm", "base");
      write(fx.dir, "dirty.txt", "dirty before the job\n");

      await bringUp(page, `${BASE}/projects`);
      fx.a = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      fx.b = (await postJSON(page, "/assistants/new", { form: "new", coder: "claude" })).id;
      assert(fx.a && fx.b, "no assistant made");
      fx.coder = await newCoder(page, fx.dir, `turn-${TAG}`);
      fx.coders.push(fx.coder);

      await bringUp(page, `${BASE}/settings/assistant/jobs`);
      const box = page.locator("#assistant-turn-changes");
      await box.waitFor({ state: "visible", timeout: 10000 });
      assert(!(await box.isChecked()), "the switch stands on without anybody switching it");
      await steer(page, fx.a, fx.coder);
      write(fx.dir, "while-off.txt", "written while the switch is off\n");
      ring(fx.coder);
      await waitDone(page, fx.a, fx.coder);
      await openThread(page, fx.a);
      await reports(page).first().waitFor({ state: "attached", timeout: 15000 });
      assert(await reports(page).count() === 1, `the thread holds ${await reports(page).count()} reports`);
      assert(await page.locator("[data-turn-changes]").count() === 0, "switched off a report carries a fold");
      fx.offReport = await reports(page).first().getAttribute("data-message-id");
    });

    await run("a job's report carries one closed fold counting what its coder changed once switched on", async () => {
      await switchTurnChanges(page, true);
      await steer(page, fx.a, fx.coder);

      write(fx.dir, "src/app.js", "const a = 1;\nconst b = 20;\nconst c = 3;\nconst d = 4;\n");
      write(fx.dir, "src/lib/deep/util.js", "export const one = 1;\nexport const two = 2;\nexport const three = 3;\n");
      write(fx.dir, "src/lib/deep/page.html", `<script>window.__turnInjected = true;</script><img src=x onerror="window.__turnInjected=true">\n${"x".repeat(400)}\n`);
      fs.rmSync(path.join(fx.dir, "old.txt"));
      git(fx.dir, "mv", "docs/guide.md", "docs/manual.md");
      git(fx.dir, "commit", "-qm", "rename the guide", "--", "docs");
      ring(fx.coder);
      await waitDone(page, fx.a, fx.coder);

      await openThread(page, fx.a);
      await page.waitForFunction(() => document.querySelectorAll('[data-assistant-message] [data-assistant-wake="done"]').length >= 2, null, { timeout: 15000 });
      fx.report = await reports(page).last().getAttribute("data-message-id");
      assert(fx.report !== fx.offReport, "the new report did not land");
      assert(await page.locator(`#message-${fx.offReport} [data-turn-changes]`).count() === 0, "the report that landed while off carries a fold once on");
      assert(await page.locator(`${report()} [data-turn-changes]`).count() === 1, "the report carries no fold, or more than one");
      assert(await shown(page, `${report()} [data-turn-changes-summary]`), "the fold's line is not on the screen");
      const line = (await page.locator(`${report()} [data-turn-changes-line]`).textContent()).trim();
      const counts = await page.locator(`${report()} [data-turn-changes-summary] [data-turn-counts]`).getAttribute("data-turn-counts");
      assert(line === "5 files changed", `the fold reads ${line}`);
      assert(counts === "+7 -3", `the fold counts ${counts}`);
      assert(!(await page.locator(`${report()} [data-turn-changes-fold]`).evaluate((d) => d.open)), "the fold stands open");
      assert(!(await shown(page, `${report()} [data-turn-changes-body]`)), "the closed fold shows its body");
      return `${line} ${counts}`;
    });

    await run("the fold opens into the tree of folders and files with their statuses and counts", async () => {
      await page.click(`${report()} [data-turn-changes-summary]`);
      await page.waitForSelector(`${report()} [data-turn-tree]`, { timeout: 10000 });
      assert(await shown(page, `${report()} [data-turn-tree]`), "the tree is not on the screen");
      const rows = await treeOf(page, report());
      const read = rows.map((r) => `${r.folder ? "dir" : r.letter} ${r.name} ${r.counts}`);
      const want = [
        "dir docs +0 -0", "R manual.md +0 -0",
        "dir src +7 -1", "dir lib/deep +5 -0", "A page.html +2 -0", "A util.js +3 -0", "M app.js +2 -1",
        "D old.txt +0 -2",
      ];
      assert(read.join("|") === want.join("|"), `the tree reads ${read.join(" | ")}`);
      assert(rows.filter((r) => r.folder).every((r) => r.open), "a folder stands closed");
      assert(rows.filter((r) => !r.folder).every((r) => !r.open), "a file stands open");
      assert(!rows.some((r) => /dirty/.test(r.path)), "what was dirty before the job counts");
      const hidden = await page.evaluate((s) => ({ marks: document.querySelectorAll(`${s} [data-turn-hidden]`).length, text: document.querySelector(`${s} [data-turn-tree]`).innerText }), report());
      assert(hidden.marks === 0 && !/counted but not listed/.test(hidden.text), `a tree that lists every file reads ${JSON.stringify(hidden)}`);
      const statuses = Object.fromEntries(rows.filter((r) => !r.folder).map((r) => [r.path, r.status]));
      assert(statuses["docs/manual.md"] === "renamed" && statuses["old.txt"] === "deleted" && statuses["src/app.js"] === "modified" && statuses["src/lib/deep/util.js"] === "added",
        `the statuses read ${JSON.stringify(statuses)}`);
    });

    await run("a file opens its diff in place, its lines tinted by their mark, and closes again", async () => {
      const file = `${report()} [data-turn-file="src/app.js"]`;
      assert(!(await shown(page, `${file} [data-turn-diff]`)), "a closed file shows its diff");
      await page.click(`${file} > summary`);
      await page.waitForFunction((s) => document.querySelector(`${s} [data-turn-diff]`)?.checkVisibility(), file, { timeout: 5000 });
      const lines = await page.$$eval(`${file} [data-turn-line]`, (els) => els.map((el) => ({ kind: el.dataset.turnLine, text: el.textContent, bg: getComputedStyle(el).backgroundColor })));
      const text = lines.map((l) => `${l.kind}:${l.text}`);
      assert(text.includes("del:-const b = 2;") && text.includes("add:+const b = 20;") && text.includes("add:+const d = 4;") && text.includes("ctx: const a = 1;") && lines[0].kind === "hunk",
        `the diff reads ${text.join(" | ")}`);
      const bg = (kind) => lines.find((l) => l.kind === kind).bg;
      assert(bg("add") !== bg("del") && bg("add") !== bg("ctx") && bg("del") !== bg("ctx"), `the tints read add ${bg("add")}, del ${bg("del")}, ctx ${bg("ctx")}`);

      const html = `${report()} [data-turn-file="src/lib/deep/page.html"]`;
      await page.click(`${html} > summary`);
      await page.waitForFunction((s) => document.querySelector(`${s} [data-turn-diff]`)?.checkVisibility(), html, { timeout: 5000 });
      const injected = await page.evaluate((s) => ({ flag: window.__turnInjected === true, tags: document.querySelectorAll(`${s} script, ${s} img`).length, text: document.querySelector(`${s} [data-turn-line="add"]`).textContent }), html);
      assert(!injected.flag && injected.tags === 0 && injected.text.startsWith("+<script>window.__turnInjected"), `the hostile line reads ${JSON.stringify(injected)}`);
      const renamed = await page.locator(`${report()} [data-turn-file="docs/manual.md"]`);
      await renamed.locator(":scope > summary").click();
      const note = (await renamed.locator("[data-turn-diff]").innerText()).trim();
      assert(note.includes("docs/guide.md → docs/manual.md") && note.includes("Renamed, the content did not change."), `the rename reads ${note}`);
      const deleted = await page.locator(`${report()} [data-turn-file="old.txt"]`);
      await deleted.locator(":scope > summary").click();
      const gone = await deleted.locator('[data-turn-line="del"]').allTextContents();
      assert(gone.join("|") === "-remove me|-and me", `the deletion reads ${gone}`);

      await page.click(`${file} > summary`);
      await page.waitForFunction((s) => !document.querySelector(`${s} [data-turn-diff]`).checkVisibility(), file, { timeout: 5000 });
      assert(!(await shown(page, `${file} [data-turn-diff]`)), "the closed file still shows its diff");
    });

    await run("the fold closes again and a reload brings it back closed", async () => {
      await page.click(`${report()} [data-turn-changes-summary]`);
      await page.waitForFunction((s) => !document.querySelector(`${s} [data-turn-tree]`).checkVisibility(), report(), { timeout: 5000 });
      assert(!(await shown(page, `${report()} [data-turn-tree]`)), "the closed fold still shows its tree");
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      await page.locator(`${report()} [data-turn-changes]`).waitFor({ state: "visible", timeout: 10000 });
      assert(!(await shown(page, `${report()} [data-turn-changes-body]`)), "the fold opened by itself after the reload");
      assert(await page.locator(`${report()} [data-turn-tree]`).count() === 0, "the closed fold loaded its tree");
    });

    await run("a leg without changes and a project without git report without a fold", async () => {
      await steer(page, fx.a, fx.coder);
      ring(fx.coder);
      await waitDone(page, fx.a, fx.coder);
      fx.plainCoder = await newCoder(page, fx.plain, `plain-${TAG}`);
      fx.coders.push(fx.plainCoder);
      await steer(page, fx.a, fx.plainCoder);
      write(fx.plain, "notes.txt", "written in a folder without git\n");
      ring(fx.plainCoder);
      await waitDone(page, fx.a, fx.plainCoder);
      await bringUp(page, `${BASE}/assistants/${fx.a}`);
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      await page.waitForFunction(() => document.querySelectorAll('[data-assistant-message] [data-assistant-wake="done"]').length >= 4, null, { timeout: 15000 });
      const folds = await reports(page).evaluateAll((rows) => rows.map((row) => row.querySelectorAll("[data-turn-changes]").length));
      assert(folds.join(",") === "0,1,0,0", `the reports carry ${folds.join(",")} folds`);
    });

    await run("on a phone the open fold and a long diff line stay inside the bubble", async () => {
      const phone = await mobilePage();
      fx.phone = phone;
      await bringUp(phone, `${BASE}/assistants/${fx.a}`);
      await phone.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      await phone.locator(`${report()} [data-turn-changes-summary]`).click();
      await phone.waitForSelector(`${report()} [data-turn-tree]`, { timeout: 10000 });
      const file = `${report()} [data-turn-file="src/lib/deep/page.html"]`;
      await phone.locator(`${file} > summary`).click();
      await phone.waitForFunction((s) => document.querySelector(`${s} [data-turn-diff]`)?.checkVisibility(), file, { timeout: 5000 });
      const box = await phone.evaluate(([r, f]) => {
        const bubble = document.querySelector(r).getBoundingClientRect();
        const diff = document.querySelector(`${f} [data-turn-diff]`);
        const d = diff.getBoundingClientRect();
        const row = document.querySelector(`${f} > summary`).getBoundingClientRect();
        return { bubbleLeft: bubble.left, bubbleRight: bubble.right, diffLeft: d.left, diffRight: d.right, scrolls: diff.scrollWidth > diff.clientWidth, page: document.documentElement.scrollWidth, width: window.innerWidth, row: row.height };
      }, [report(), file]);
      assert(box.diffLeft >= box.bubbleLeft - 1 && box.diffRight <= box.bubbleRight + 1, `the diff stands outside the bubble: ${JSON.stringify(box)}`);
      assert(box.scrolls && box.page <= box.width, `the long line widens the page: ${JSON.stringify(box)}`);
      assert(box.row >= 28, `a file row is ${box.row}px tall, too small to tap`);
    });

    await run("a guest of a link opens the fold and a diff read only, under the link", async () => {
      const res = await postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", `turns-${TAG}`], ["assistant", fx.a]]);
      fx.link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(res.ok && fx.link, `making the link answered ${res.status}`);
      await bringUp(page, `${BASE}/settings/sharing`);
      fx.linkId = await page.locator(`[data-share-row]:has-text("turns-${TAG}")`).first().getAttribute("data-share-row");
      const gfx = { requests: [] };
      const guest = await guestPage(browser, bag, gfx, ORIGIN);
      fx.guest = guest;
      const base = new URL(fx.link).pathname;
      await guest.page.goto(`${fx.link}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      const fold = guest.page.locator(`${report()} [data-turn-changes]`);
      await fold.waitFor({ state: "visible", timeout: 15000 });
      assert((await fold.getAttribute("src")) === `${base}/assistants/${fx.a}/messages/${fx.report}/changes`, `the guest's fold loads ${await fold.getAttribute("src")}`);
      await guest.page.click(`${report()} [data-turn-changes-summary]`);
      await guest.page.waitForSelector(`${report()} [data-turn-tree]`, { timeout: 10000 });
      const rows = await treeOf(guest.page, report());
      assert(rows.filter((r) => !r.folder).length === 5, `the guest's tree reads ${JSON.stringify(rows)}`);
      assert(await guest.page.locator(`${report()} [data-turn-hidden]`).count() === 0, "the guest's tree that lists every file says some are not listed");
      await guest.page.click(`${report()} [data-turn-file="src/app.js"] > summary`);
      await guest.page.waitForFunction((s) => document.querySelector(`${s} [data-turn-file="src/app.js"] [data-turn-diff]`)?.checkVisibility(), report(), { timeout: 5000 });
      const outside = gfx.requests.filter((r) => { const p = r.split(" ")[1]; return !p.startsWith(`${base}/`) && p !== base && !/^\/(js|css)\//.test(p) && !/^\/[\w.-]+\.(svg|png|json)$/.test(p); });
      assert(outside.length === 0, `the guest's page asked outside the link: ${outside.join(", ")}`);
      const other = await guest.page.evaluate(async (u) => (await fetch(u)).status, `${base}/assistants/${fx.b}/messages/${fx.report}/changes`);
      assert(other === 404, `another assistant's changes answered ${other}`);
    });

    await run("switched off again the fold leaves the owner's and the guest's report, and comes back once on", async () => {
      await switchTurnChanges(page, false);
      await openThread(page, fx.a);
      await page.locator(report()).waitFor({ state: "visible", timeout: 15000 });
      assert(await page.locator("[data-turn-changes]").count() === 0, "switched off the owner's report keeps its fold");
      const base = new URL(fx.link).pathname;
      await fx.guest.page.goto(`${fx.link}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await fx.guest.page.locator(report()).waitFor({ state: "visible", timeout: 15000 });
      assert(await fx.guest.page.locator("[data-turn-changes]").count() === 0, "switched off the guest's report keeps its fold");
      const tree = await fx.guest.page.evaluate(async (u) => (await fetch(u)).status, `${base}/assistants/${fx.a}/messages/${fx.report}/changes`);
      assert(tree === 404, `switched off the guest's tree answered ${tree}`);

      await switchTurnChanges(page, true);
      await openThread(page, fx.a);
      await page.locator(`${report()} [data-turn-changes]`).waitFor({ state: "visible", timeout: 15000 });
      const line = (await page.locator(`${report()} [data-turn-changes-line]`).textContent()).trim();
      assert(line === "5 files changed", `switched on again the fold reads ${line}`);
      await fx.guest.page.reload({ waitUntil: "domcontentloaded" });
      await fx.guest.page.locator(`${report()} [data-turn-changes]`).waitFor({ state: "visible", timeout: 15000 });
    });

    await run("Show job reports expanded opens a DONE note's report for the owner and the guest, folded by hand, and off folds it again", async () => {
      fx.longCoder = await newCoder(page, fx.plain, `long-${TAG}`);
      fx.coders.push(fx.longCoder);
      await postJSON(page, "/assistants/jobs", { form: "steer", assistant: fx.a, terminal: fx.longCoder, task: "Write the notes", done_when: "WAKE_LONG: the notes are written" });
      ring(fx.longCoder);
      await waitDone(page, fx.a, fx.longCoder);
      await openThread(page, fx.a);
      await page.waitForFunction(() => document.querySelectorAll('[data-assistant-message] [data-assistant-wake="done"]').length >= 5, null, { timeout: 15000 });
      fx.long = await reports(page).last().getAttribute("data-message-id");
      const note = `#message-${fx.long}`;
      await page.locator(`${note} [data-assistant-note-fold]`).waitFor({ state: "visible", timeout: 10000 });
      let fold = await noteFold(page, note);
      assert(fold.expanded === "false" && !fold.shown, `by default the DONE note reads ${JSON.stringify(fold)}`);

      await bringUp(page, `${BASE}/settings/assistant/jobs`);
      assert(!(await page.locator("#assistant-reports-open").isChecked()), "the reports switch stands on without anybody switching it");
      await switchJobs(page, "assistant-reports-open", true);
      await openThread(page, fx.a);
      await page.locator(`${note} [data-assistant-note-rest]`).waitFor({ state: "visible", timeout: 10000 });
      fold = await noteFold(page, note);
      assert(fold.expanded === "true" && fold.shown, `switched on the DONE note reads ${JSON.stringify(fold)}`);
      const text = (await page.locator(`${note} [data-assistant-note-rest] [data-assistant-text]`).innerText()).trim();
      assert(/came back green/.test(text), `the open report reads ${text}`);
      await page.click(`${note} [data-assistant-note-fold]`);
      await page.locator(`${note} [data-assistant-note-rest]`).waitFor({ state: "hidden", timeout: 8000 });
      fold = await noteFold(page, note);
      assert(fold.expanded === "false" && !fold.shown, `folded by hand the DONE note reads ${JSON.stringify(fold)}`);

      await fx.guest.page.goto(`${fx.link}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await fx.guest.page.locator(`${note} [data-assistant-note-rest]`).waitFor({ state: "visible", timeout: 15000 });
      fold = await noteFold(fx.guest.page, note);
      assert(fold.expanded === "true" && fold.shown, `switched on the guest's DONE note reads ${JSON.stringify(fold)}`);

      await switchJobs(page, "assistant-reports-open", false);
      await openThread(page, fx.a);
      await page.locator(`${note} [data-assistant-note-fold]`).waitFor({ state: "visible", timeout: 10000 });
      fold = await noteFold(page, note);
      assert(fold.expanded === "false" && !fold.shown, `switched off the DONE note reads ${JSON.stringify(fold)}`);
      await fx.guest.page.reload({ waitUntil: "domcontentloaded" });
      await fx.guest.page.locator(`${note} [data-assistant-note-fold]`).waitFor({ state: "visible", timeout: 15000 });
      fold = await noteFold(fx.guest.page, note);
      assert(fold.expanded === "false" && !fold.shown, `switched off the guest's DONE note reads ${JSON.stringify(fold)}`);
    });
  } finally {
    if (fx.guest) await fx.guest.ctx.close().catch(() => {});
    if (fx.phone) await fx.phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const id of fx.coders) await postAs(page, `/coders/${id}/delete`, {}).catch(() => {});
    for (const id of [fx.a, fx.b].filter(Boolean)) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    if (fx.linkId) await postAs(page, `/settings/sharing/${fx.linkId}`, { form: "revoke" }).catch(() => {});
    for (const name of [REPO, PLAIN]) await L.deleteProject(page, name).catch(() => {});
  }
});
