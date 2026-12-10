const L = require("./lib");
const { assert, sleep } = L;

// Not a runner of its own: editor-git.js runs these over its scratch
// repository. compareHelpers is the toolkit of its revision comparison
// section, whose working copy checks live in editor-git-compare-worktree.js.
// commitChecks covers the two entries a commit's menu carries in the git
// sheet's history, in a file's history and in the blame gutter's line menu:
// "Compare with its parent" (dead on a root commit) and "Compare with the
// working copy" close the sheet and open the panel on that pair, the side
// buttons naming it, the device storing the parent pair and the working copy
// one picking the base of the branch, and a standing panel asking git/compare
// again for it; a link naming a commit and its parent opens the panel on that
// pair the same way, a half pair or a side shaped like an option opening it as
// without the link. resetChecks covers the way back: the reset button beside the
// select stands only off the suggested pair or on a picked base, its click
// brings the suggestion back with the working copy and the split question,
// and an unpicked left side asks for the suggestion on every load instead of
// storing the name it resolved to, so a new tag moves it, on the main branch
// an upstream too, until the upstream's branch is gone. Its second check is
// the base itself: the left side against the working copy since the split is
// the branch's for every device, a phone following a pick live and an old
// stored pick of a device giving way, the other pairs staying the device's,
// each branch with its own pick, a pick gone giving way with a note.
// remoteChecks picks a remote only branch as the left side: the pick names
// origin/<branch>, never the local name a checkout would create, and the row
// says remote with no checkout. remoteOnly is that fixture, an origin holding one branch the
// working copy does not, which editor-git-switch.js borrows. Gotchas:
//   - it runs after the blame checks and leaves their state as it found it:
//     the blamed file the active tab with its gutter on and the panel closed,
//     on the phone too, whose later checks expect the tree in the drawer.
//   - a standing panel loads again on the pick, so the wait for the answer
//     is the request carrying the new pair, armed before the click; the
//     summary alone could still be the old answer.
//   - a new tag moves no git event, HEAD and the status stay, so the check
//     waits for the server's suggestion to name it and reloads the page.
//   - the base is the project's, kept by the server: a check that picks it
//     takes it back with setBase before it ends.

function compareHelpers({ page, editorBase, project, tag, openGitSheet, sheetAction }) {
  const cmpClone = `/tmp/zzgit-revcmp-${tag}`;
  const revdiffKey = `dc-editor-revdiff:${project}`;
  const compareJSON = (from, to, mode) => page.evaluate(([b, f, t, m]) =>
    fetch(`${b}/git/compare?from=${encodeURIComponent(f)}&to=${encodeURIComponent(t)}&mode=${m}`, { headers: { Accept: "application/json" } })
      .then((r) => r.json().then((data) => ({ status: r.status, data }))), [editorBase, from, to, mode]);
  const waitCompare = async (from, to, mode, want) => {
    const deadline = Date.now() + 180000;
    let last = null;
    while (Date.now() < deadline) {
      last = await compareJSON(from, to, mode).catch(() => null);
      if (last && last.status === 200 && (last.data.files || []).length === want) return last.data;
      await sleep(1000);
    }
    throw new Error(`the comparison ${from}..${to} never answered ${want} files: ${JSON.stringify(last && { status: last.status, files: (last.data.files || []).length, error: last.data.error })}`);
  };
  const openRevdiff = async (target) => {
    await openGitSheet(target);
    await sheetAction(target, /^Compare/).first().click();
    await target.waitForSelector("[data-editor-revdiff]:not([hidden])", { timeout: 10000 });
  };
  const revdiffSettled = (target) => target.waitForFunction(() => {
    const el = document.querySelector("[data-editor-revdiff-summary]");
    const error = document.querySelector("[data-editor-revdiff-error]");
    const text = el ? el.textContent.trim() : "";
    return (text !== "" && !/^Comparing/.test(text)) || (error && !error.hidden);
  }, null, { timeout: 90000 });
  const revdiffSummary = (target) => target.evaluate(() => document.querySelector("[data-editor-revdiff-summary]").textContent.trim());
  const revdiffNames = (target) => target.evaluate(() => ({
    from: document.querySelector('[data-editor-revdiff-name="from"]').textContent.trim(),
    to: document.querySelector('[data-editor-revdiff-name="to"]').textContent.trim(),
  }));
  const revdiffOption = (target) => target.evaluate(() => {
    const el = document.querySelector("[data-editor-revdiff-mode]");
    return { value: el.value, text: el.options[el.selectedIndex].textContent };
  });
  const revdiffRows = (target) => target.evaluate(() => [...document.querySelectorAll("[data-editor-revdiff-list] .editor-commit-row[data-path]")]
    .map((row) => ({
      path: row.dataset.path,
      mark: row.querySelector(".editor-commit-line > span").textContent.trim(),
      sub: (row.querySelector(".editor-commit-path") || { textContent: "" }).textContent.trim(),
    })));
  const openSidePicker = async (target, side) => {
    await target.click(`[data-editor-revdiff-pick="${side}"]`);
    await target.waitForSelector("[data-editor-sheet-body] input", { timeout: 8000 });
  };
  const pickSide = async (target, side, name) => {
    await openSidePicker(target, side);
    await target.fill("[data-editor-sheet-body] input", name);
    await target.waitForSelector("[data-picker-loading]", { state: "hidden", timeout: 20000 });
    await target.click(`[data-editor-sheet] .editor-sheet-row:has(.editor-sheet-name:text-is("${name}")) .editor-sheet-open`);
    await target.waitForSelector("[data-editor-sheet]", { state: "hidden", timeout: 6000 });
    await revdiffSettled(target);
  };
  const typeSide = async (target, side, name) => {
    await openSidePicker(target, side);
    await target.fill("[data-editor-sheet-body] input", name);
    await target.keyboard.press("Enter");
    await target.waitForSelector("[data-editor-sheet]", { state: "hidden", timeout: 6000 });
    await revdiffSettled(target);
  };
  const mergeSides = (target) => target.evaluate(() => [...document.querySelectorAll(".cm-mergeView .cm-content")].map((content) => ({
    editable: content.getAttribute("contenteditable"),
    text: [...content.querySelectorAll(".cm-line")].map((line) => line.textContent).join("\n").trim(),
    changed: [...content.querySelectorAll(".cm-changedLine")].map((line) => line.textContent),
  })));
  const compareBar = (target) => target.evaluate(() => {
    const box = (el) => {
      const rect = el.getBoundingClientRect();
      return { display: getComputedStyle(el).display, width: rect.width };
    };
    return {
      left: document.querySelector('[data-editor-compare-name="left"]').textContent.trim(),
      right: document.querySelector('[data-editor-compare-name="right"]').textContent.trim(),
      saveLeft: box(document.querySelector('[data-editor-compare-save="left"]')),
      saveRight: box(document.querySelector('[data-editor-compare-save="right"]')),
    };
  });
  const setBase = (target, base) => target.evaluate(([b, v]) => fetch(`${b}/git/base`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
    body: JSON.stringify({ base: v }),
  }).then((r) => r.status), [editorBase, base]);
  const closeRevdiffTabs = async (target) => {
    while (await target.locator(".editor-tab[data-path^='//revdiff/']").count() > 0) {
      await target.locator(".editor-tab[data-path^='//revdiff/'] .editor-tab-state").first().click();
      await sleep(200);
    }
  };
  return { cmpClone, revdiffKey, compareJSON, waitCompare, openRevdiff, revdiffSettled, revdiffSummary, revdiffNames, revdiffOption, revdiffRows, openSidePicker, pickSide, typeSide, mergeSides, compareBar, setBase, closeRevdiffTabs };
}

async function commitChecks({ page, run, mobile, editorBase, blamed, openEditor, diffReady, openGitSheet, openLineMenu, h }) {
  const logOf = (path) => page.evaluate(([b, p]) =>
    fetch(`${b}/git/log${p ? `?path=${encodeURIComponent(p)}` : ""}`, { headers: { Accept: "application/json" } }).then((r) => r.json()), [editorBase, path]);
  const compareEntries = (target) => target.$$eval(".dc-context-menu .dropdown-item", (els) => Object.fromEntries(els
    .map((el) => [el.textContent.trim().replace(/\s+/g, " "), el.disabled])
    .filter(([text]) => text.startsWith("Compare with "))));
  const openCellMenu = async (target, sha) => {
    const cell = target.locator(`[data-editor-sheet-body] [data-git-commit="${sha}"]`);
    await cell.waitFor({ timeout: 15000 });
    await cell.click();
    await target.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
    return compareEntries(target);
  };
  const comparedOn = async (target, label, from, to) => {
    const worktree = to === "";
    const want = { from: from.slice(0, 7), to: worktree ? "Working copy" : to.slice(0, 7) };
    const asked = worktree
      ? target.waitForResponse((r) => r.url().endsWith("/git/base") && r.request().method() === "POST" && JSON.parse(r.request().postData() || "{}").base === from, { timeout: 10000 })
      : target.waitForRequest((r) => {
        const q = new URL(r.url()).searchParams;
        return r.url().includes("/git/compare?") && q.get("from") === from && q.get("to") === to;
      }, { timeout: 10000 });
    await target.locator(".dc-context-menu .dropdown-item", { hasText: label }).first().click();
    const answer = await asked;
    assert(!worktree || answer.status() === 200, `${label} picked the base with ${answer.status && answer.status()}`);
    await target.waitForSelector("[data-editor-revdiff]", { state: "visible", timeout: 10000 });
    await target.waitForFunction((name) => document.querySelector('[data-editor-revdiff-name="from"]').textContent.trim() === name, want.from, { timeout: 15000 });
    await h.revdiffSettled(target);
    const names = await h.revdiffNames(target);
    assert(names.from === want.from && names.to === want.to, `${label} names ${JSON.stringify(names)}, not ${JSON.stringify(want)}`);
    assert(!(await target.locator("[data-editor-sheet]").isVisible()), `${label} left the sheet standing`);
    const stored = await target.evaluate((key) => JSON.parse(localStorage.getItem(key) || "null"), h.revdiffKey);
    assert(stored && stored.from === (worktree ? "" : from) && stored.to === to && stored.worktree === worktree, `${label} stored ${JSON.stringify(stored)}`);
  };
  const closePanel = async (target) => {
    await target.click("[data-editor-revdiff-close]");
    await target.waitForSelector("[data-editor-revdiff]", { state: "hidden", timeout: 8000 });
  };

  await run("compare: a commit in a file's history and in the git sheet's history compares with its parent or the working copy, the parent dead on a root commit", async () => {
    const file = (await logOf("root.txt")).commits;
    const root = file[file.length - 1];
    const head = (await logOf("")).commits[0];
    assert(root && !root.parent && head.parent, `root.txt's history ${JSON.stringify(file.map((c) => [c.short, c.parent]))}, the newest commit's parent ${head.parent}`);
    await page.click('.editor-item[data-path="root.txt"]');
    await page.click('.editor-tab[data-path="root.txt"]', { button: "right" });
    await page.locator(".dc-context-menu .dropdown-item", { hasText: "File history" }).first().click();
    let entries = await openCellMenu(page, root.sha);
    assert(entries["Compare with its parent"] === true && entries["Compare with the working copy"] === false, `a root commit offers ${JSON.stringify(entries)}`);
    await comparedOn(page, "Compare with the working copy", root.sha, "");

    await openGitSheet(page);
    entries = await openCellMenu(page, head.sha);
    assert(entries["Compare with its parent"] === false && entries["Compare with the working copy"] === false, `the history offers ${JSON.stringify(entries)}`);
    await comparedOn(page, "Compare with its parent", head.parent, head.sha);
    await openGitSheet(page);
    await openCellMenu(page, head.sha);
    await comparedOn(page, "Compare with the working copy", head.sha, "");
    await closePanel(page);

    const mp = await mobile();
    await openEditor(mp);
    await diffReady(mp);
    await mp.keyboard.press("Escape");
    await mp.waitForSelector("[data-editor-backdrop]", { state: "hidden", timeout: 5000 });
    await openGitSheet(mp);
    await openCellMenu(mp, head.sha);
    await comparedOn(mp, "Compare with the working copy", head.sha, "");
    assert(await mp.locator(".editor-drawer-open [data-editor-revdiff]").isVisible(), "the phone's panel does not stand in the drawer");
    await closePanel(mp);
    assert(await h.setBase(page, "") === 200, "the base picked with the working copy stays");
    return "file history and git sheet history, root commit dead, a standing panel asking again, the working copy picking the base, the phone's drawer";
  });

  await run("compare: a line's commit in the blame gutter compares with its parent or the working copy", async () => {
    const blame = await page.evaluate(([b, f]) =>
      fetch(`${b}/git/blame?path=${f}`, { headers: { Accept: "application/json" } }).then((r) => r.json()), [editorBase, blamed]);
    const al = blame.commits.find((c) => c.author === "Al");
    assert(al && al.parent, `Al's commit carries no parent: ${JSON.stringify(al)}`);
    await page.click(`.editor-tab[data-path="${blamed}"]`);
    await page.waitForSelector(".cm-blame", { timeout: 20000 });
    const labels = await openLineMenu(1);
    const live = labels.filter((l) => /^Compare with /.test(l.text) && !l.disabled).map((l) => l.text);
    assert(live.length === 2 && !labels.some((l) => l.text === "Compare"), `the line menu offers ${JSON.stringify(labels.map((l) => l.text))}`);
    await comparedOn(page, "Compare with its parent", al.parent, al.sha);
    const changed = (await h.compareJSON(al.parent, al.sha, "direct")).data.files.map((f) => f.path).sort();
    const rows = (await h.revdiffRows(page)).map((r) => r.path).sort();
    assert(changed.includes(blamed) && JSON.stringify(rows) === JSON.stringify(changed), `the panel lists ${JSON.stringify(rows)}, the commit changed ${JSON.stringify(changed)}`);
    await openLineMenu(1);
    await comparedOn(page, "Compare with the working copy", al.sha, "");
    await closePanel(page);
    assert(await h.setBase(page, "") === 200, "the base picked with the working copy stays");
    return `${al.short}^ against ${al.short} listing ${rows.length} ${rows.length === 1 ? "file" : "files"}, then ${al.short} against the working copy`;
  });

  await run("compare: a link naming a commit and its parent opens the panel on them as Compare with its parent does, the base staying, a half or option shaped pair ignored", async () => {
    const head = (await logOf("")).commits[0];
    const key = h.revdiffKey;
    const kept = await page.evaluate((k) => localStorage.getItem(k), key);
    const base = () => page.evaluate((b) => fetch(`${b}/git/compare?worktree=1`, { headers: { Accept: "application/json" } })
      .then((r) => r.json()).then((d) => ({ from: d.from && d.from.name, picked: !!d.picked })), editorBase);
    const before = await base();
    const tab = await page.context().newPage();
    const open = async (query) => {
      await page.evaluate((k) => localStorage.removeItem(k), key);
      await tab.goto(`${L.BASE}${editorBase}?view=compare&${query}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(tab);
      await tab.waitForSelector("[data-editor-revdiff]", { state: "visible", timeout: 15000 });
      await h.revdiffSettled(tab);
      return { ...(await h.revdiffNames(tab)), stored: await tab.evaluate((k) => JSON.parse(localStorage.getItem(k) || "null"), key) };
    };
    let changed = [];
    try {
      const pair = await open(`from=${head.parent}&to=${head.sha}`);
      changed = (await h.compareJSON(head.parent, head.sha, "direct")).data.files.map((f) => f.path).sort();
      const rows = (await h.revdiffRows(tab)).map((r) => r.path).sort();
      assert(pair.from === head.parent.slice(0, 7) && pair.to === head.sha.slice(0, 7) && JSON.stringify(rows) === JSON.stringify(changed), `the link opened ${JSON.stringify(pair)} listing ${JSON.stringify(rows)}, the commit changed ${JSON.stringify(changed)}`);
      assert(pair.stored && pair.stored.from === head.parent && pair.stored.to === head.sha && pair.stored.worktree === false, `the link stored ${JSON.stringify(pair.stored)}`);
      assert(JSON.stringify(await base()) === JSON.stringify(before), `the link moved the base from ${JSON.stringify(before)}`);
      for (const query of [`from=${head.parent}`, `from=${encodeURIComponent("--output=x")}&to=${head.sha}`]) {
        const plain = await open(query);
        assert(plain.to === "Working copy" && !plain.stored, `${query} opened ${JSON.stringify(plain)}`);
      }
    } finally {
      await tab.close();
      await page.evaluate(([k, v]) => (v === null ? localStorage.removeItem(k) : localStorage.setItem(k, v)), [key, kept]);
    }
    return `${head.short}^ against ${head.short} listing ${changed.length} ${changed.length === 1 ? "file" : "files"}`;
  });
}

async function resetChecks({ page, run, mobile, runInShell, openEditor, diffReady, h }) {
  const resetShown = (target = page) => target.evaluate(() => {
    const el = document.querySelector("[data-editor-revdiff-reset]");
    const rect = el.getBoundingClientRect();
    return getComputedStyle(el).display !== "none" && rect.width > 0 && rect.height > 0;
  });
  const stored = (target = page) => target.evaluate((key) => JSON.parse(localStorage.getItem(key) || "null"), h.revdiffKey);
  const suggestion = async () => (await h.compareJSON("", "", "since")).data.from.name;
  const suggests = async (want) => {
    const deadline = Date.now() + 20000;
    let got = "";
    while (Date.now() < deadline) {
      got = await suggestion();
      if (got === want) return;
      await sleep(300);
    }
    throw new Error(`the repository suggests ${got}, not ${want}`);
  };
  const reads = async (from, why) => {
    const names = await h.revdiffNames(page);
    const option = await h.revdiffOption(page);
    assert(names.from === from && names.to === "Working copy" && option.value === "since" && option.text === `${from}...working copy`,
      `${why} reads ${JSON.stringify({ names, option })}, not ${from} to the working copy`);
  };
  const auto = "revcmp-auto";

  await run("compare: the reset stands only off the suggested pair and brings it back, and an unpicked left side follows a new suggestion", async () => {
    assert(await h.setBase(page, "") === 200, "the base of an earlier check stays");
    await page.evaluate((key) => localStorage.removeItem(key), h.revdiffKey);
    await openEditor(page);
    await diffReady(page);
    await h.openRevdiff(page);
    await h.revdiffSettled(page);
    const suggested = await suggestion();
    await reads(suggested, "the suggested pair");
    assert(!(await resetShown()), "the reset stands on the suggested pair");
    assert(await stored() === null, `opening stored ${JSON.stringify(await stored())}, which nobody picked`);

    await page.selectOption("[data-editor-revdiff-mode]", "direct");
    await h.revdiffSettled(page);
    let pair = await stored();
    assert(await resetShown() && pair && pair.from === "" && pair.mode === "direct", `the other question shows the reset ${await resetShown()} and stores ${JSON.stringify(pair)}`);
    await page.selectOption("[data-editor-revdiff-mode]", "since");
    await h.revdiffSettled(page);
    assert(!(await resetShown()), "the reset stands after the question went back");

    await h.typeSide(page, "from", "HEAD~2");
    pair = await stored();
    const picked = (await h.compareJSON("", "", "since")).data;
    assert(await resetShown() && (!pair || pair.from === "") && picked.from.name === "HEAD~2" && picked.picked,
      `a pick shows the reset ${await resetShown()}, stores ${JSON.stringify(pair)} on the device and leaves the base ${picked.from.name}`);
    const asked = page.waitForRequest((r) => {
      const q = new URL(r.url()).searchParams;
      return r.url().includes("/git/compare?") && !q.has("from") && !q.has("to") && q.get("worktree") === "1" && q.get("mode") === "since";
    }, { timeout: 10000 });
    await page.click("[data-editor-revdiff-reset]");
    await asked;
    await h.revdiffSettled(page);
    await reads(suggested, "the reset");
    assert(await suggestion() === suggested, "the reset left the base picked");
    assert(!(await resetShown()), "the reset stands after its click");
    assert(await stored() === null, `the reset left ${JSON.stringify(await stored())} stored`);

    assert(await runInShell(`git tag ${auto} HEAD~1\r`) === 200, "the shell refused the tag");
    await suggests(auto);
    await openEditor(page);
    await diffReady(page);
    await h.openRevdiff(page);
    await h.revdiffSettled(page);
    await reads(auto, "after a new tag the unpicked pair");
    assert(!(await resetShown()) && await stored() === null, `following the suggestion shows the reset ${await resetShown()} and stores ${JSON.stringify(await stored())}`);

    assert(await runInShell(`git tag -d ${auto} > /dev/null\r`) === 200, "the shell refused the cleanup");
    await suggests(suggested);

    const branch = (await h.compareJSON("", "", "since")).data.to.name;
    const upstream = `${h.cmpClone}-up.git`;
    const tracking = `revcmp-up/${branch}`;
    assert(branch && branch !== "HEAD", `the scratch repository stands on ${branch}, not on a branch`);
    try {
      assert(await runInShell(`git init -q --bare --initial-branch=revcmp-none ${upstream} && git remote add revcmp-up ${upstream} && git push -q revcmp-up HEAD~1:refs/heads/${branch} && git fetch -q revcmp-up && git branch -q --set-upstream-to=${tracking}\r`) === 200, "the shell refused the upstream");
      await suggests(tracking);
      await openEditor(page);
      await diffReady(page);
      await h.openRevdiff(page);
      await h.revdiffSettled(page);
      await reads(tracking, "after an upstream of the main branch the unpicked pair");
      assert(await runInShell(`git push -q revcmp-up --delete ${branch} && git fetch -q --prune revcmp-up\r`) === 200, "the shell refused to drop the upstream's branch");
      await suggests(suggested);
    } finally {
      assert(await runInShell(`git remote remove revcmp-up && rm -rf ${upstream}\r`) === 200, "the shell refused the cleanup");
    }
    await page.click("[data-editor-revdiff-close]");
    await page.waitForSelector("[data-editor-revdiff]", { state: "hidden", timeout: 8000 });
    return `${suggested} to the working copy without a reset, the reset after the other question and after HEAD~2 picked as the base, its click back on ${suggested}, then ${auto} after a reload without a pick, ${tracking} once ${branch} follows it, ${suggested} again once its branch is gone`;
  });

  await run("compare: the left side against the working copy since the split is the branch's base on every device, each branch with its own, a pick gone giving way, other pairs the device's", async () => {
    const base = "revcmp-base";
    const elsewhere = "revcmp-elsewhere";
    const from = (target) => target.evaluate(() => document.querySelector('[data-editor-revdiff-name="from"]').textContent.trim());
    const shows = (target, name, why) => target.waitForFunction((want) => document.querySelector('[data-editor-revdiff-name="from"]').textContent.trim() === want, name, { timeout: 15000 })
      .catch(async () => { throw new Error(`${why}: the left side reads ${await from(target)}, not ${name}`); });
    const suggested = await suggestion();
    assert(await runInShell(`git branch ${base} HEAD~2\r`) === 200, "the shell refused the branch");
    await h.waitCompare(base, "HEAD~2", "direct", 0);
    assert(await suggestion() === suggested && suggested !== base, `the suggestion moved to ${await suggestion()}`);
    await page.evaluate((key) => localStorage.removeItem(key), h.revdiffKey);
    await openEditor(page);
    await diffReady(page);
    await h.openRevdiff(page);
    await h.revdiffSettled(page);

    const mp = await mobile();
    await mp.evaluate((key) => localStorage.setItem(key, JSON.stringify({ from: "HEAD~1", to: "", mode: "since", worktree: true })), h.revdiffKey);
    await openEditor(mp);
    await diffReady(mp);
    await mp.keyboard.press("Escape");
    await mp.waitForSelector("[data-editor-backdrop]", { state: "hidden", timeout: 5000 });
    await h.openRevdiff(mp);
    await h.revdiffSettled(mp);
    await shows(mp, suggested, "an old pick a phone stored against the working copy");
    assert(!(await resetShown(mp)), "the phone offers a reset on the suggestion");

    const posted = page.waitForResponse((r) => r.url().endsWith("/git/base") && r.request().method() === "POST", { timeout: 10000 });
    await h.typeSide(page, "from", base);
    assert((await posted).status() === 200, "the pick did not land");
    await shows(page, base, "the pick on the desktop");
    assert(await resetShown(), "a picked base offers no reset");
    const title = await page.getAttribute('[data-editor-revdiff-pick="from"]', "title");
    assert(title.endsWith(", the picked base"), `the left side's title reads ${JSON.stringify(title)}`);
    await shows(mp, base, "the phone open beside it, without a reload");
    await mp.waitForFunction(() => !document.querySelector("[data-editor-revdiff-reset]").hidden, null, { timeout: 10000 });
    assert(await suggestion() === base, "the server does not measure against the pick");

    await page.selectOption("[data-editor-revdiff-mode]", "direct");
    await h.revdiffSettled(page);
    await shows(page, base, "the direct question");
    await h.typeSide(page, "from", "HEAD~1");
    assert((await stored()).from === "HEAD~1" && await suggestion() === base, `the direct question's pick stored ${JSON.stringify(await stored())} and moved the base to ${await suggestion()}`);
    await page.selectOption("[data-editor-revdiff-mode]", "since");
    await h.revdiffSettled(page);
    await shows(page, base, "back on the split question");
    assert((await stored()).from === "", `back on the split question the device keeps ${JSON.stringify(await stored())}`);
    await h.typeSide(page, "to", "revcmp-b");
    assert((await h.revdiffNames(page)).to === "revcmp-b" && await suggestion() === base, "a revision on the right moved the base");
    await h.openSidePicker(page, "to");
    await page.waitForSelector("[data-picker-loading]", { state: "hidden", timeout: 20000 });
    await page.click('[data-editor-sheet] .editor-sheet-row:has(.editor-sheet-name:text-is("Working copy")) .editor-sheet-open');
    await page.waitForSelector("[data-editor-sheet]", { state: "hidden", timeout: 6000 });
    await shows(page, base, "the working copy picked again");

    assert(await runInShell(`git switch -q -c ${elsewhere}\r`) === 200, "the shell refused the branch");
    const deadline = Date.now() + 20000;
    let away = (await h.compareJSON("", "", "since")).data;
    while ((away.picked || away.to.name !== elsewhere) && Date.now() < deadline) {
      await sleep(300);
      away = (await h.compareJSON("", "", "since")).data;
    }
    assert(!away.picked && away.from.name !== base, `${elsewhere} is measured against ${away.from.name}`);
    await shows(page, away.from.name, "another branch");
    await page.waitForFunction(() => document.querySelector("[data-editor-revdiff-reset]").hidden, null, { timeout: 10000 });
    assert(await runInShell("git switch -q -\r") === 200, "the shell refused the way back");
    await shows(page, base, "the branch picked for again");

    assert(await runInShell(`git branch -q -D ${base}\r`) === 200, "the shell refused the cleanup");
    await suggests(suggested);
    await openEditor(page);
    await diffReady(page);
    await h.openRevdiff(page);
    await h.revdiffSettled(page);
    await shows(page, suggested, "a pick git no longer resolves");
    const note = await h.revdiffSummary(page);
    assert(note.endsWith(`· the picked base ${base} is gone, the suggested base stands`) && await resetShown(), `the summary reads "${note}", the reset ${await resetShown()}`);
    const cleared = page.waitForResponse((r) => r.url().endsWith("/git/base") && r.request().method() === "POST", { timeout: 10000 });
    await page.click("[data-editor-revdiff-reset]");
    assert((await cleared).status() === 200, "the reset did not land");
    await h.revdiffSettled(page);
    await page.waitForFunction(() => document.querySelector("[data-editor-revdiff-reset]").hidden, null, { timeout: 10000 });
    assert(!(await h.revdiffSummary(page)).includes("is gone"), "the note outlived the reset");
    assert(await runInShell(`git branch -q -D ${elsewhere}\r`) === 200, "the shell refused the branch's cleanup");
    for (const target of [page, mp]) {
      await target.click("[data-editor-revdiff-close]");
      await target.waitForSelector("[data-editor-revdiff]", { state: "hidden", timeout: 8000 });
    }
    return `${base} picked on the desktop, the phone following live over its old stored pick, direct and a revision on the right per device, ${elsewhere} on the suggestion, ${base} back, gone with a note, the reset`;
  });
}

async function remoteOnly({ runInShell, h }, branch) {
  const upstream = `${h.cmpClone}-upstream.git`;
  const name = `origin/${branch}`;
  assert(await runInShell(
    `git init -q --bare ${upstream} && git push -q ${upstream} HEAD:refs/heads/${branch} && git remote add origin ${upstream} && git fetch -q origin\r`,
  ) === 200, "the shell refused the remote");
  const deadline = Date.now() + 20000;
  let remote = await h.compareJSON(name, "HEAD", "direct");
  while (remote.status !== 200 && Date.now() < deadline) {
    await sleep(300);
    remote = await h.compareJSON(name, "HEAD", "direct");
  }
  assert(remote.status === 200, `${name} never resolved: ${JSON.stringify(remote.data)}`);
  const local = await h.compareJSON(branch, "HEAD", "direct");
  assert(local.status === 400 && local.data.side === "from", `the local name ${branch} answers ${local.status}, so it is not remote only`);
  return { name, drop: async () => assert(await runInShell(`git remote remove origin && rm -rf ${upstream}\r`) === 200, "the shell refused the cleanup") };
}

async function remoteChecks({ page, run, runInShell, openEditor, diffReady, h }) {
  await run("compare: a remote only branch picked as the left side reaches the comparison under its full name, its row naming no checkout", async () => {
    const { name, drop } = await remoteOnly({ runInShell, h }, "revcmp-remote-only");
    await openEditor(page);
    await diffReady(page);
    await h.openRevdiff(page);
    await h.revdiffSettled(page);
    await h.openSidePicker(page, "from");
    await page.fill("[data-editor-sheet-body] input", name);
    await page.waitForSelector("[data-picker-loading]", { state: "hidden", timeout: 20000 });
    const row = page.locator(`[data-editor-sheet] .editor-sheet-row:has(.editor-sheet-name:text-is("${name}"))`);
    const sub = (await row.locator(".editor-sheet-dir").textContent()).trim();
    assert(sub === "remote", `the row reads "${sub}", a comparison checks nothing out`);
    const asked = page.waitForResponse((r) => r.url().endsWith("/git/base") && JSON.parse(r.request().postData() || "{}").base === name, { timeout: 10000 });
    await row.locator(".editor-sheet-open").click();
    assert((await asked).status() === 200, `${name} was not picked as the base`);
    await page.waitForSelector("[data-editor-sheet]", { state: "hidden", timeout: 6000 });
    await h.revdiffSettled(page);
    const error = await page.evaluate(() => {
      const el = document.querySelector("[data-editor-revdiff-error]");
      return el.hidden ? "" : el.textContent.trim();
    });
    assert(error === "", `the comparison refused ${name}: ${error}`);
    const names = await h.revdiffNames(page);
    const answer = (await h.compareJSON("", "", "since")).data;
    assert(names.from === name && answer.from.name === name && answer.picked, `the side reads ${JSON.stringify(names)} and the server measures against ${answer.from.name}`);
    const summary = await h.revdiffSummary(page);

    await page.click("[data-editor-revdiff-reset]");
    await h.revdiffSettled(page);
    await page.waitForFunction(() => document.querySelector("[data-editor-revdiff-reset]").hidden, null, { timeout: 10000 });
    await page.click("[data-editor-revdiff-close]");
    await page.waitForSelector("[data-editor-revdiff]", { state: "hidden", timeout: 8000 });
    await drop();
    return `${name} picked from the list compares as ${name}, "${summary}", the row reading remote`;
  });
}

module.exports = { compareHelpers, commitChecks, resetChecks, remoteOnly, remoteChecks };
