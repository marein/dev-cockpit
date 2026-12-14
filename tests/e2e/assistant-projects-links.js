const L = require("./lib");
const { execFileSync } = require("child_process");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-projects-changes.js runs these checks
// over its repository, chromium. A commit of Changes, the first ones and the
// older ones unfolded, opens the editor's compare of the commit with its
// parent (`?view=compare&from=<parent>&to=<commit>`), the pair the commit's
// Compare with its parent opens: stored on the device, the branch's base
// left as it was. A merge opens with its first parent, a root commit, merged
// in from an unrelated history, stands as text. A row is a link to the eye:
// a pointer, a surface on hover, a ring on keyboard focus. In an editor that
// holds the assistant as a tab the compare opens in place, without a reload;
// on a phone it stands in the editor's drawer. A guest's commit leads into
// the share only on the project the link grants, every other one is text.
// The branch of the merges is made with plumbing and HEAD moved by name
// alone, so the working copy, the index and what the checks before left
// stay as they are.

const rowsOf = (p, pane) => p.evaluate((pane) => [...document.querySelectorAll(`${pane} [data-assistant-changes-commit]`)]
  .filter((r) => r.getClientRects().length > 0)
  .map((r) => ({ short: r.dataset.assistantChangesCommit, tag: r.tagName, href: r.getAttribute("href") || "", cursor: getComputedStyle(r).cursor, fileLink: r.hasAttribute("data-file-link") })), pane);

const panel = (p, repo) => p.evaluate((key) => ({
  shown: !!document.querySelector("[data-editor-revdiff]")?.getClientRects().length,
  from: document.querySelector('[data-editor-revdiff-name="from"]')?.textContent.trim() || "",
  to: document.querySelector('[data-editor-revdiff-name="to"]')?.textContent.trim() || "",
  summary: document.querySelector("[data-editor-revdiff-summary]")?.textContent.trim() || "",
  rows: [...document.querySelectorAll("[data-editor-revdiff-list] .editor-commit-row[data-path]")].map((r) => r.dataset.path).filter((path) => !path.endsWith("/")),
  stored: JSON.parse(localStorage.getItem(key) || "null"),
  reset: !document.querySelector("[data-editor-revdiff-reset]")?.hidden,
}), `dc-editor-revdiff:${repo}`);

const untilPanel = async (p, repo, from, to) => {
  await p.waitForFunction(([f, t]) => document.querySelector('[data-editor-revdiff-name="from"]')?.textContent.trim() === f
    && document.querySelector('[data-editor-revdiff-name="to"]')?.textContent.trim() === t
    && /change/.test(document.querySelector("[data-editor-revdiff-summary]")?.textContent || ""), [from.slice(0, 7), to.slice(0, 7)], { timeout: 20000 }).catch(() => {});
  return panel(p, repo);
};

module.exports.linkChecks = async function linkChecks({ run, page, mobilePage, guest, guestBase, PANE, REPO, PLAIN, TAG, repoDir, git, owner, openPage, openChanges }) {
  const branch = `links${TAG}`;
  const href = (base, from, to) => `${base}/projects/${REPO}/editor?from=${from}&to=${to}&view=compare`;
  const since = () => git(repoDir, "merge-base", "main", "HEAD").trim();
  const log = () => git(repoDir, "log", "--format=%H %P", `${since()}..HEAD`).trim().split("\n").map((line) => line.split(" "));
  const shared = () => page.evaluate((repo) => fetch(`/projects/${repo}/editor/git/compare?worktree=1`, { headers: { Accept: "application/json" } }).then((r) => r.json()).then((d) => ({ from: d.from?.name, picked: !!d.picked })), REPO);
  const unfoldOlder = async (p) => {
    const older = `${PANE} [data-assistant-changes-older]`;
    if (await p.$(older) && await p.getAttribute(older, "aria-expanded") !== "true") {
      await p.click(older);
      await p.waitForFunction((sel) => !!document.querySelector(`${sel} [data-assistant-rest="commits"] [data-assistant-changes-commit]`), PANE, { timeout: 15000 });
    }
  };
  const plumb = (args, { input, index } = {}) => execFileSync("git", ["-c", "user.name=e2e", "-c", "user.email=e2e@localhost", "-C", repoDir, ...args],
    { encoding: "utf8", input, env: index ? { ...process.env, GIT_INDEX_FILE: index } : process.env }).trim();
  const treeWith = (commit, file, text) => {
    const index = `/tmp/links-index-${TAG}`;
    plumb(["read-tree", commit], { index });
    plumb(["update-index", "--add", "--cacheinfo", `100644,${plumb(["hash-object", "-w", "--stdin"], { input: text })},${file}`], { index });
    const tree = plumb(["write-tree"], { index });
    execFileSync("rm", ["-f", index]);
    return tree;
  };

  await run("a commit of Changes opens the editor's compare with its parent, an older one too, the pair the device's and the base the branch's as before", async () => {
    await page.setViewportSize({ width: 1360, height: 900 });
    await openPage(page, `${BASE}/assistants/${owner}`);
    await openChanges(page, REPO);
    await unfoldOlder(page);
    const want = new Map(log().map(([sha, parent]) => [sha.slice(0, 7), href("", parent, sha)]));
    const rows = await rowsOf(page, PANE);
    assert(rows.length === want.size && rows.every((r) => r.tag === "A" && r.fileLink && r.cursor === "pointer" && r.href === want.get(r.short)), `the commits read ${JSON.stringify(rows)}, git logs ${JSON.stringify([...want])}`);
    const first = `${PANE} [data-assistant-changes-commit="${rows[0].short}"]`;
    const surface = () => page.evaluate((sel) => getComputedStyle(document.querySelector(sel)).backgroundColor, first);
    await page.mouse.move(1, 1);
    const rest = await surface();
    await page.hover(first);
    await sleep(200);
    const hovered = await surface();
    await page.mouse.move(1, 1);
    await page.focus(first);
    await page.keyboard.press("Tab");
    const ring = await page.evaluate(() => {
      const el = document.activeElement;
      const s = getComputedStyle(el);
      return { row: el.dataset.assistantChangesCommit || "", visible: el.matches(":focus-visible"), ring: s.boxShadow !== "none" || (s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0) };
    });
    assert(rest !== hovered && ring.row === rows[1].short && ring.visible && ring.ring, `the row reads ${rest} at rest, ${hovered} hovered, focused ${JSON.stringify(ring)}`);
    const before = await shared();
    const [newest, parent] = log()[0];
    await page.click(first);
    await page.waitForURL((u) => u.pathname === `/projects/${REPO}/editor` && u.searchParams.get("to") === newest, { timeout: 15000 });
    let got = await untilPanel(page, REPO, parent, newest);
    const changed = git(repoDir, "diff", "--name-only", parent, newest).trim().split("\n").sort();
    assert(got.shown && got.reset && JSON.stringify(got.rows.sort()) === JSON.stringify(changed), `the compare reads ${JSON.stringify(got)}, the commit changed ${JSON.stringify(changed)}`);
    assert(got.stored && got.stored.from === parent && got.stored.to === newest && got.stored.worktree === false, `the device stored ${JSON.stringify(got.stored)}`);
    const after = await shared();
    assert(JSON.stringify(after) === JSON.stringify(before), `the branch's base moved from ${JSON.stringify(before)} to ${JSON.stringify(after)}`);
    const [oldest, root] = log().at(-1);
    await openPage(page, `${BASE}/assistants/${owner}`);
    await openChanges(page, REPO);
    await unfoldOlder(page);
    await page.click(`${PANE} [data-assistant-changes-commit="${oldest.slice(0, 7)}"]`);
    await page.waitForURL((u) => u.searchParams.get("to") === oldest, { timeout: 15000 });
    got = await untilPanel(page, REPO, root, oldest);
    assert(got.shown && got.rows.length > 0 && got.stored?.to === oldest, `the oldest commit's compare reads ${JSON.stringify(got)}`);
    await page.evaluate((key) => localStorage.removeItem(key), `dc-editor-revdiff:${REPO}`);
    return `${rows.length} commits, ${rows[0].short} listing ${got.rows.length} files`;
  });

  await run("a merge opens with its first parent, a root commit merged from an unrelated history stands as text", async () => {
    const head = git(repoDir, "rev-parse", "HEAD").trim();
    const side = plumb(["commit-tree", treeWith(head, `src/side${TAG}.txt`, "side\n"), "-p", head, "-m", "Side work"]);
    const merged = treeWith(head, `src/side${TAG}.txt`, "side\n");
    const merge = plumb(["commit-tree", merged, "-p", head, "-p", side, "-m", "Merge side"]);
    const index = `/tmp/links-root-${TAG}`;
    plumb(["update-index", "--add", "--cacheinfo", `100644,${plumb(["hash-object", "-w", "--stdin"], { input: "vendor\n" })},vendor${TAG}.txt`], { index });
    const root = plumb(["commit-tree", plumb(["write-tree"], { index }), "-m", "Vendor root"]);
    execFileSync("rm", ["-f", index]);
    const vendored = plumb(["commit-tree", treeWith(merge, `vendor${TAG}.txt`, "vendor\n"), "-p", merge, "-p", root, "-m", "Merge vendor"]);
    git(repoDir, "update-ref", `refs/heads/${branch}`, vendored);
    git(repoDir, "symbolic-ref", "HEAD", `refs/heads/${branch}`);
    try {
      await openPage(page, `${BASE}/assistants/${owner}`);
      await openChanges(page, REPO);
      await page.waitForSelector(`${PANE} [data-assistant-changes-commit="${vendored.slice(0, 7)}"], ${PANE} [data-assistant-changes-older]`, { timeout: 20000 });
      await unfoldOlder(page);
      await page.waitForSelector(`${PANE} [data-assistant-changes-commit="${root.slice(0, 7)}"]`, { state: "visible", timeout: 20000 });
      const rows = new Map((await rowsOf(page, PANE)).map((r) => [r.short, r]));
      const row = (sha) => rows.get(sha.slice(0, 7)) || {};
      assert(row(merge).href === href("", head, merge) && row(vendored).href === href("", merge, vendored) && row(side).href === href("", head, side),
        `the merges read ${JSON.stringify([row(merge), row(vendored), row(side)])}`);
      assert(row(root).tag === "DIV" && !row(root).href && row(root).cursor !== "pointer", `the root commit reads ${JSON.stringify(row(root))}`);
      await page.click(`${PANE} [data-assistant-changes-commit="${merge.slice(0, 7)}"]`);
      await page.waitForURL((u) => u.searchParams.get("to") === merge, { timeout: 15000 });
      const got = await untilPanel(page, REPO, head, merge);
      assert(JSON.stringify(got.rows) === JSON.stringify([`src/side${TAG}.txt`]), `the merge's compare reads ${JSON.stringify(got)}`);
      await page.evaluate((key) => localStorage.removeItem(key), `dc-editor-revdiff:${REPO}`);
      return `${merge.slice(0, 7)} against ${head.slice(0, 7)}, ${root.slice(0, 7)} text`;
    } finally {
      git(repoDir, "symbolic-ref", "HEAD", "refs/heads/feature");
      git(repoDir, "branch", "-q", "-D", branch);
    }
  });

  await run("in an editor holding the assistant as a tab a commit opens the compare in place", async () => {
    const [newest, parent] = log()[0];
    await L.forgetPlaces(page);
    await page.goto(`${BASE}/projects/${REPO}/editor`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-editor", { state: "attached", timeout: 15000 });
    await sleep(1000);
    await page.evaluate(() => { window.__noReload = 1; });
    await page.keyboard.press("Control+i");
    await page.waitForFunction(() => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector("[data-editor-sheet-body] [data-asst-pick]"), null, { timeout: 10000 });
    await sleep(150);
    await L.openPicked(page, `[data-asst-pick="${owner}"]`);
    const host = `.editor-assistant-box dc-assistant[assistant-id="${owner}"]`;
    await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
    await sleep(300);
    await page.click(`${host} [data-assistant-watching-button]`);
    const sheet = "[data-editor-sheet-body]";
    await page.waitForSelector(`${sheet} [data-assistant-project="${REPO}"] [data-assistant-project-changes]`, { state: "visible", timeout: 15000 });
    await page.click(`${sheet} [data-assistant-project="${REPO}"] [data-assistant-project-changes]`);
    await page.waitForSelector(`${sheet} [data-assistant-changes-commit="${newest.slice(0, 7)}"]`, { state: "visible", timeout: 15000 });
    await page.click(`${sheet} [data-assistant-changes-commit="${newest.slice(0, 7)}"]`);
    const got = await untilPanel(page, REPO, parent, newest);
    const stays = await page.evaluate(() => ({ reload: window.__noReload !== 1, path: location.pathname, search: location.search, sheet: !document.querySelector("[data-editor-sheet]").hidden, tab: !!document.querySelector(".editor-tab[data-path^='//assistant/']") }));
    assert(got.shown && got.stored?.to === newest && !stays.reload && stays.path === `/projects/${REPO}/editor` && !stays.search && !stays.sheet && stays.tab, `in place the compare reads ${JSON.stringify(got)}, the page ${JSON.stringify(stays)}`);
    await page.evaluate((key) => localStorage.removeItem(key), `dc-editor-revdiff:${REPO}`);
  });

  await run("on a phone a commit opens the editor's compare in its drawer", async () => {
    const [newest, parent] = log()[0];
    const mp = await mobilePage();
    await openPage(mp, `${BASE}/assistants/${owner}`);
    await mp.tap("[data-assistant-watching-button]");
    await mp.waitForSelector(`#assistant-aside.show [data-assistant-project="${REPO}"] [data-assistant-project-changes]`, { state: "visible", timeout: 10000 });
    await mp.tap(`${PANE} [data-assistant-project="${REPO}"] [data-assistant-project-changes]`);
    const row = `${PANE} [data-assistant-changes-commit="${newest.slice(0, 7)}"]`;
    await mp.waitForSelector(row, { state: "visible", timeout: 15000 });
    const box = await mp.evaluate((sel) => { const r = document.querySelector(sel).getBoundingClientRect(); return { right: r.right, h: r.height, w: innerWidth }; }, row);
    assert(box.right <= box.w && box.h >= 28, `the phone's commit row reads ${JSON.stringify(box)}`);
    await mp.locator(row).scrollIntoViewIfNeeded();
    await mp.tap(row);
    await mp.waitForURL((u) => u.pathname === `/projects/${REPO}/editor` && u.searchParams.get("to") === newest, { timeout: 15000 });
    const got = await untilPanel(mp, REPO, parent, newest);
    assert(got.shown && await mp.locator(".editor-drawer-open [data-editor-revdiff]").isVisible(), `the phone's compare reads ${JSON.stringify(got)}`);
    await mp.evaluate((key) => localStorage.removeItem(key), `dc-editor-revdiff:${REPO}`);
  });

  await run("a guest's commit leads into the share's compare only on the project the link grants", async () => {
    const gp = guest.page;
    const [newest, parent] = log()[0];
    await openPage(gp, `${BASE}${guestBase}/assistants/${owner}`);
    const editors = await gp.evaluate((pane) => [...document.querySelectorAll(`${pane} [data-assistant-project]`)].map((c) => [c.dataset.assistantProject, c.querySelector("[data-assistant-project-editor]")?.getAttribute("href") || ""]), PANE);
    assert(editors.some(([name]) => name === PLAIN) && editors.every(([name, to]) => (name === REPO ? to === `${guestBase}/projects/${REPO}/editor` : !to)), `the guest's editor links read ${JSON.stringify(editors)}`);
    await openChanges(gp, PLAIN);
    const off = await rowsOf(gp, PANE);
    assert(off.length > 0 && off.every((r) => r.tag === "DIV" && !r.href), `the guest's commits off the link read ${JSON.stringify(off)}`);
    await gp.click(`${PANE} [data-assistant-project-back]`);
    await openChanges(gp, REPO);
    const on = await rowsOf(gp, PANE);
    assert(on.length > 0 && on.every((r) => r.tag === "A" && r.href.startsWith(`${guestBase}/projects/${REPO}/editor?from=`)) && on[0].href === href(guestBase, parent, newest), `the guest's commits read ${JSON.stringify(on)}`);
    await gp.click(`${PANE} [data-assistant-changes-commit="${newest.slice(0, 7)}"]`);
    await gp.waitForURL((u) => u.pathname === `${guestBase}/projects/${REPO}/editor` && u.searchParams.get("to") === newest, { timeout: 15000 });
    const got = await untilPanel(gp, REPO, parent, newest);
    assert(got.shown && got.from === parent.slice(0, 7) && got.to === newest.slice(0, 7), `the guest's compare reads ${JSON.stringify(got)}`);
  });
};
