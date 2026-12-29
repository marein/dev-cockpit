const L = require("./lib");
const fs = require("fs");
const path = require("path");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-projects-changes.js runs these checks
// over its repository, chromium. Changes and the editor's compare while the
// project moves at the worst moment, each forced and none left to chance. The
// editor's first compare is held until a git signal started the next one, and
// Open in the editor still opens the file's diff and a deleted file as the
// base had it. A pull of the view is held until a file unfolds, so it lands in
// the middle of the unfold, slowed here, and the diff is drawn. A commit taken
// back, and a file gone again, between two rounds of the git poller (Settings ›
// Editor › Git, 5 seconds here): the page read them on the signal of a comment,
// and they leave Changes again.

module.exports.raceChecks = async function raceChecks({ run, page, mobilePage, PANE, REPO, repoDir, git, owner, post, openPage, openChanges, until, unfold, rowOf, split }) {
  const VIEW = (u) => u.pathname === "/assistants/projects/view";
  const COMPARE = (u) => u.pathname === `/projects/${REPO}/editor/git/compare`;
  const other = path.join(repoDir, "zz-other-work.txt");

  // heldCompare opens an editor page whose first compare answers only once a
  // second one is out, which the write of a file brings. The page may restore a
  // tab of the file before that.
  const heldCompare = async (p, file, opened) => {
    let asked = 0;
    let second;
    let answered;
    const next = new Promise((resolve) => { second = resolve; });
    const first = new Promise((resolve) => { answered = resolve; });
    await p.route(COMPARE, async (route) => {
      asked += 1;
      if (asked > 1) {
        second();
        await route.continue().catch(() => {});
        return;
      }
      const answer = await route.fetch();
      fs.writeFileSync(other, "a coder writes\n");
      await Promise.race([next, sleep(20000)]);
      await route.fulfill({ response: answer }).catch(() => {});
      answered();
    });
    try {
      await p.goto(`${BASE}/projects/${REPO}/editor?file=${encodeURIComponent(file)}&view=compare`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(p);
      await Promise.race([first, sleep(30000)]);
      assert(asked > 1, "no signal started a second compare");
      await p.waitForSelector(opened, { timeout: 15000 }).catch(() => {});
      assert(await p.$(opened), `${file} did not open as its row opens it: ${await p.evaluate(() => document.querySelector(".editor-tab.active")?.dataset.path)}`);
    } finally {
      await p.unroute(COMPARE);
      fs.rmSync(other, { force: true });
    }
  };

  await run("the editor opens a file's diff though the project moves while it compares, a deleted one as the base had it", async () => {
    await heldCompare(page, "src/big.txt", '.editor-tab.active[data-path="src/big.txt"]');
    await page.waitForSelector(".cm-mergeView .cm-content", { state: "visible", timeout: 15000 });
    await heldCompare(page, "src/drop.txt", `.editor-tab.active[data-path="//rev/${encodeURIComponent(split)}/${encodeURIComponent("src/drop.txt")}"]`);
  });

  const unfoldOver = async (p) => {
    let landed = null;
    let release;
    const gate = new Promise((resolve) => { release = resolve; });
    await p.route(VIEW, async (route) => {
      const answer = await route.fetch();
      await gate;
      await route.fulfill({ response: answer }).catch(() => {});
    });
    const slow = await p.addStyleTag({ content: `${PANE} .collapsing { transition-duration: 3s !important; }` });
    try {
      const pull = p.waitForRequest((r) => VIEW(new URL(r.url())), { timeout: 20000 });
      fs.writeFileSync(other, "a coder writes\n");
      await pull;
      landed = p.waitForResponse((r) => VIEW(new URL(r.url())), { timeout: 20000 });
      await unfold(p, "src/f7.txt");
      await p.waitForSelector(`${rowOf("src/f7.txt")} [data-assistant-fold].collapsing`, { state: "attached", timeout: 5000 });
      release();
      await landed;
      await p.waitForSelector(rowOf("zz-other-work.txt"), { state: "attached", timeout: 10000 });
      assert(await p.$(`${rowOf("src/f7.txt")} [data-assistant-fold].collapsing`), "the pull landed after the unfold");
      await p.waitForSelector(`${rowOf("src/f7.txt")} [data-assistant-diff-view] .cm-editor`, { state: "visible", timeout: 10000 })
        .catch(() => { throw new Error("the row unfolded without its diff"); });
      const kept = await p.evaluate((sel) => document.querySelectorAll(`${sel} .cm-changedLine`).length, rowOf("src/f7.txt"));
      assert(kept === 7, `the diff shows ${kept} added lines, not 7`);
    } finally {
      release();
      await p.unroute(VIEW);
      await slow.evaluate((el) => el.remove()).catch(() => {});
      fs.rmSync(other, { force: true });
    }
    await until(p, (v) => !v.files.some((f) => f.path === "zz-other-work.txt"), "the removed file stayed listed");
  };

  await run("a file unfolded while a pull lands keeps its diff, on a phone by a tap too", async () => {
    await page.setViewportSize({ width: 1360, height: 900 });
    await openPage(page, `${BASE}/assistants/${owner}`);
    await openChanges(page, REPO);
    await unfoldOver(page);
    const mp = await mobilePage();
    await openPage(mp, `${BASE}/assistants/${owner}`);
    await mp.tap("[data-assistant-watching-button]");
    await mp.waitForSelector(`#assistant-aside.show [data-assistant-project="${REPO}"] [data-assistant-project-changes]`, { state: "visible", timeout: 15000 });
    await openChanges(mp, REPO);
    await unfoldOver(mp);
  });

  // comment sends the page a signal that is not git's, so it reads the project
  // between two rounds of the poller.
  const comment = (body, at = "") => page.evaluate(async ({ url, body }) => {
    const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" }, body: JSON.stringify(body) });
    return r.ok ? r.json() : { failed: r.status };
  }, { url: `/projects/${REPO}/editor/comments${at}`, body });

  await run("a commit and a file taken back between two rounds of the git poller leave Changes again", async () => {
    await page.setViewportSize({ width: 1360, height: 900 });
    await openPage(page, `${BASE}/assistants/${owner}`);
    await page.evaluate(() => { window.__noReload = 1; });
    const start = await openChanges(page, REPO);
    const ids = [];
    // A round just published says the next one is a whole interval away.
    const afterRound = async () => {
      fs.writeFileSync(other, "phase\n");
      await until(page, (v) => v.files.some((f) => f.path === "zz-other-work.txt"), "the phase file did not show");
    };
    const signal = async (text) => {
      const made = await comment({ id: "", project: true, text });
      assert(!made.failed && made.comment?.id, `the comment answered ${JSON.stringify(made)}`);
      ids.push(made.comment.id);
    };
    try {
      const slowed = await post(page, "/settings/editor/git", { git_poll_seconds: "5" });
      assert(slowed.ok, `the poll interval answered ${slowed.status}`);
      await afterRound();
      git(repoDir, "add", "-A");
      git(repoDir, "commit", "-q", "-m", "Commit it all");
      try {
        await signal("Read the commit");
        await until(page, (v) => !v.uncommittedShown && v.commits[0]?.includes("Commit it all"), "the page did not read the commit");
      } finally {
        git(repoDir, "reset", "-q", "HEAD~1");
      }
      await until(page, (v) => v.uncommitted.length === start.uncommitted.length + 1 && !v.commits[0]?.includes("Commit it all"), "the commit taken back stayed in Changes", 15000);
      fs.rmSync(other, { force: true });
      await until(page, (v) => v.uncommitted.length === start.uncommitted.length, "the phase file stayed");
      fs.writeFileSync(other, "short\n");
      await signal("Read the file");
      const v = await until(page, (w) => w.uncommitted.some((f) => f.path === "zz-other-work.txt"), "the page did not read the file");
      fs.rmSync(other, { force: true });
      await until(page, (w) => w.uncommitted.length === start.uncommitted.length, `a file gone again stayed in Changes: ${v.uncommitted.length}`, 15000);
      assert(await page.evaluate(() => window.__noReload === 1), "the page reloaded");
    } finally {
      fs.rmSync(other, { force: true });
      await comment({ ids }, "/delete").catch(() => {});
      await post(page, "/settings/editor/git", { git_poll_seconds: "2" });
    }
  });
};
