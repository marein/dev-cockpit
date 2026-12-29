const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: editor-layout.js runs these on its first project. The
// tabs of the editor are left, opened, saved or loaded again while the page still
// reads them. A route holds the one answer that hurts, nothing may be lost for it.

async function layoutReadChecks({ page, run, project, editorPath, post, inApp, near, tabSel, longFile, noteFile, twinFile, oneChange, waitMerge, mergeScroll, setMergeScroll, blocksB, expandFirst, setDiffSettings }) {
  // gate holds the requests of a route until open is called, "abort" cuts them.
  const gate = async (glob) => {
    let open;
    const opened = new Promise((r) => { open = r; });
    const hold = async (route) => {
      await (await opened === "abort" ? route.abort() : route.continue()).catch(() => {});
    };
    const asked = page.waitForRequest((r) => new RegExp(glob).test(r.url()), { timeout: 20000 });
    asked.catch(() => {});
    await page.route(new RegExp(glob), hold);
    return { asked, open };
  };
  // arrived comes back once the page has a module and ran what waited for it.
  const arrived = (name) => page.evaluate((n) => import(n).then(() => new Promise((r) => { setTimeout(r); })), name);
  const compareKey = (left, right) => `//compare/${encodeURIComponent(left)}/${encodeURIComponent(right)}`;
  const storedTabs = () => page.evaluate((p) => JSON.parse(localStorage.getItem(`dc-editor-tabs:${p}`)).open, project);
  const plainEntry = { anchor: { line: 1, column: 0 }, head: { line: 1, column: 0 }, scrollTop: 0, scrollLeft: 0 };
  const openTabs = async (open, active) => {
    await page.evaluate(([p, tabs]) => localStorage.setItem(`dc-editor-tabs:${p}`, JSON.stringify(tabs)), [project, { open, active }]);
    const here = new URL(page.url()).pathname === editorPath;
    await (here ? page.reload({ waitUntil: "domcontentloaded" }) : page.goto(BASE + editorPath, { waitUntil: "domcontentloaded" }));
  };
  const paneText = (text) => page.waitForFunction((t) => ["a", "b"].every((s) => document.querySelector(`.cm-merge-${s} .cm-content`)?.textContent.includes(t)), text, { timeout: 20000 });
  const diffOfLong = { type: "file", path: longFile, diff: "HEAD", view: { ...plainEntry, scrollTop: 600, expanded: [9] } };
  const plainNote = { type: "file", path: noteFile, view: plainEntry };
  const facts = (open) => JSON.stringify(open.map((e) => [e.path || `${e.left} ${e.right}`, e.diff || "", (e.view || e).expanded || []]));
  const front = (path) => page.waitForSelector(`${tabSel(path)}.active`, { state: "attached", timeout: 15000 });
  const openedPair = { type: "compare", left: longFile, right: twinFile, scroll: { top: 400, left: 150 }, expanded: [9] };

  await run("a comparison that still loads is not saved with the text of the one before it", async () => {
    const slow = ["one.py", "two.py"];
    const text = (i) => `# own text ${i}\n`;
    for (const [i, path] of slow.entries()) assert(await post(`${editorPath}/file`, { path, content: text(i) }) === 200, `${path} could not be written`);
    const onDisk = () => page.evaluate(([u, paths]) => Promise.all(paths.map(async (p) => (await (await fetch(`${u}/file?path=${p}`, { headers: { Accept: "application/json" } })).json()).content)), [editorPath, slow]);
    const python = await gate("/@codemirror/lang-python");
    await openTabs([openedPair, { type: "compare", left: slow[0], right: slow[1] }], compareKey(longFile, twinFile));
    await waitMerge();
    const pair = tabSel(compareKey(...slow));
    await page.click(pair);
    await python.asked;
    assert(!await page.$(`${pair}.dirty`), "the comparison counts as changed before it stands");
    await page.keyboard.press("Control+s");
    await page.click(tabSel(compareKey(longFile, twinFile)));
    await waitMerge();
    python.open();
    await arrived("@codemirror/lang-python");
    await page.click(pair);
    await paneText("# own text");
    const written = await onDisk();
    assert(written.every((t, i) => t === text(i)), `the files hold ${JSON.stringify(written.map((t) => t.slice(0, 20)))}`);
    assert(!await page.$(`${pair}.dirty`), "the comparison counts as changed once it stands");
    await sleep(800);
    const entry = (await storedTabs()).find((e) => e.left === slow[0]);
    assert(!entry.expanded && !entry.scroll?.top, `it took the opened block and the place of the one before: ${JSON.stringify(entry)}`);
    return "saved and left while its language loads, both files as they were";
  });

  await run("what is opened while git is still busy is there after a reload", async () => {
    const git = await gate("/editor/git/changes");
    await openTabs([{ type: "compare", left: longFile, right: twinFile }], compareKey(longFile, twinFile));
    await waitMerge();
    await expandFirst();
    await setMergeScroll(400, 150);
    await sleep(800);
    await git.asked;
    const [entry] = await storedTabs();
    assert(JSON.stringify(entry.expanded) === "[9]" && entry.scroll.top === 400, `the opened block and the place are not on the entry: ${JSON.stringify(entry)}`);
    git.open();
    await page.reload({ waitUntil: "domcontentloaded" });
    await waitMerge();
    const again = await mergeScroll();
    assert(near(again.top, 400, 8) && again.left.join() === "150,150" && (await blocksB()).every((t) => !/^238 unchanged/.test(t)), `after the reload: ${JSON.stringify(again)}, ${JSON.stringify(await blocksB())}`);
    return "a block and a place, stored before git answered";
  });

  await run("a reload or another tab while the page still reads costs no tab, no diff and no opened block", async () => {
    const want = [openedPair, diffOfLong, plainNote];
    assert(await post(`${editorPath}/file`, { path: longFile, content: oneChange }) === 200, "the change could not be written");
    const cut = [];
    for (const [what, glob] of [["the files", "/editor/file\\?"], ["git's status", "/editor/git/changes"], ["the diff's revision", "/editor/git/file\\?"]]) {
      const reads = await gate(glob);
      await openTabs(want, longFile);
      await reads.asked;
      if (what !== "the files") await front(longFile);
      await sleep(500);
      page.once("framenavigated", reads.open);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector(".cm-mergeView", { timeout: 20000 }).catch(() => {});
      await sleep(900);
      const now = facts(await storedTabs());
      if (now !== facts(want)) cut.push(`${what}: ${now}`);
    }
    assert(!cut.length, `a reload lost tabs while the page read ${cut.join(", ")}`);

    const revision = await gate("/editor/git/file\\?");
    await openTabs(want, noteFile);
    await front(noteFile);
    await sleep(900);
    const load = page.waitForRequest((r) => r.url().includes("/editor/git/file?") && r.url().includes(longFile), { timeout: 15000 });
    await page.click(tabSel(longFile));
    await load;
    await page.click(tabSel(noteFile));
    revision.open();
    await sleep(800);
    assert(facts(await storedTabs()) === facts(want), `a tab left while its diff loads: ${facts(await storedTabs())}`);
    await page.click(tabSel(longFile));
    await waitMerge();
    assert((await blocksB()).length === 0, `the diff came back folded: ${JSON.stringify(await blocksB())}`);
    return "cut at the files, git's status and the diff's revision, and left for another tab";
  });

  await run("a link out of the editor costs no diff and no place, whatever the page still reads", async () => {
    const want = [openedPair, diffOfLong, plainNote];
    const lost = [];
    const kept = async (what, top) => {
      await sleep(800);
      const open = await storedTabs();
      const at = open.find((e) => e.path === longFile).view.scrollTop;
      if (facts(open) !== facts(want) || !near(at, top, 10)) lost.push(`${what}: ${facts(open)} at ${at}, not ${top}`);
    };
    for (const [what, glob] of [["the files", "/editor/file\\?"], ["git's status", "/editor/git/changes"], ["the diff's revision", "/editor/git/file\\?"]]) {
      const reads = await gate(glob);
      await openTabs(want, longFile);
      await reads.asked;
      if (what !== "the files") await front(longFile);
      await inApp("/projects");
      reads.open();
      await kept(what, 600);
    }
    await openTabs(want, longFile);
    await waitMerge();
    await page.evaluate(() => {
      const el = document.querySelector(".cm-mergeView");
      const timer = setInterval(() => {
        if (!el.isConnected) return clearInterval(timer);
        el.scrollTop += 10;
        window.__scrolledTo = Math.round(el.scrollTop);
      }, 50);
    });
    const next = await gate("/projects$");
    const out = inApp("/projects");
    await next.asked;
    await page.waitForFunction(() => window.__scrolledTo > 650, null, { timeout: 10000 });
    next.open();
    await out;
    await kept("scrolled up to the last moment", await page.evaluate(() => window.__scrolledTo));
    assert(!lost.length, `the way out lost something: ${lost.join(", ")}`);
    await inApp(editorPath);
    await waitMerge();
    assert((await blocksB()).length === 0 && (await mergeScroll()).top > 600, `back in the editor: ${JSON.stringify(await mergeScroll())}`);
    return "left during the files, git's status, the diff's revision and a scroll";
  });

  await run("a file opened while the tabs are still being read costs none of them", async () => {
    const want = [openedPair, diffOfLong, plainNote];
    const other = "f00.txt";
    const inTree = (path) => page.click(`.editor-file[data-path="${path}"]`);
    const files = await gate(`/editor/file\\?path=(?!${other})`);
    await openTabs(want, noteFile);
    await files.asked;
    await inTree(other);
    await front(other);
    page.once("framenavigated", files.open);
    await page.reload({ waitUntil: "domcontentloaded" });
    await front(noteFile);
    await sleep(800);
    assert(facts(await storedTabs()) === facts(want), `another file opened, then a reload: ${facts(await storedTabs())}`);

    const rest = await gate(`/editor/file\\?path=(?!${longFile})`);
    await openTabs(want, noteFile);
    await rest.asked;
    await inTree(longFile);
    await front(longFile);
    rest.open();
    await front(noteFile);
    await sleep(800);
    assert(facts(await storedTabs()) === facts(want), `one of their own files opened: ${facts(await storedTabs())}`);
    await page.click(tabSel(longFile));
    await waitMerge();
    return "another file with a reload, and one with a diff of its own";
  });

  await run("a diff left while its package loads or fails comes back", async () => {
    const want = [diffOfLong, plainNote];
    const revisionOfLong = "/editor/git/file\\?path=long\\.txt";
    const toTheDiff = async () => {
      await openTabs(want, noteFile);
      await front(noteFile);
      await page.waitForSelector('dc-editor[data-git-repo="1"]', { state: "attached", timeout: 15000 });
      const read = page.waitForResponse((r) => new RegExp(revisionOfLong).test(r.url()), { timeout: 15000 });
      await page.click(tabSel(longFile));
      await (await read).finished();
    };
    const slow = await gate("/@codemirror/merge");
    await toTheDiff();
    await slow.asked;
    await page.click(tabSel(noteFile));
    const revision = await gate(revisionOfLong);
    await page.click(tabSel(longFile));
    await revision.asked;
    slow.open();
    await arrived("@codemirror/merge");
    await page.click(tabSel(noteFile));
    assert(facts(await storedTabs()) === facts(want), `left again before the second one stands: ${facts(await storedTabs())}`);
    revision.open();
    await page.click(tabSel(longFile));
    await waitMerge();

    const cut = await gate("/@codemirror/merge");
    await toTheDiff();
    await cut.asked;
    await page.click(tabSel(noteFile));
    let tries = 0;
    const failed = page.waitForEvent("requestfailed", { predicate: (r) => r.url().includes("/@codemirror/merge") && ++tries === 2, timeout: 15000 });
    cut.open("abort");
    await failed;
    await sleep(300);
    assert(facts(await storedTabs()) === facts(want), `the package failed while another tab is in front: ${facts(await storedTabs())}`);
    await page.unroute(new RegExp("/@codemirror/merge"));
    await page.click(tabSel(longFile));
    await waitMerge();
    return "away, back and away again, and a package that does not come";
  });

  // The plain file in the place of the diff lacks the 40 lines that only HEAD has.
  await run("an inline diff keeps its place while it still loads", async () => {
    const change = (content) => post(`${editorPath}/file`, { path: longFile, content });
    assert(await change(`${Array.from({ length: 260 }, (_, i) => `line ${i + 41}`).join("\n")}\n`) === 200, "the change could not be written");
    await setDiffSettings({ diff_view: "inline", diff_collapse: false });
    const stands = async () => {
      await page.waitForFunction((h) => document.querySelector("[data-editor-surface] .cm-scroller")?.scrollHeight > h, plainHeight + 400, { timeout: 20000 });
      await sleep(900);
    };
    const topRow = () => page.evaluate(() => {
      const box = document.querySelector("[data-editor-surface] .cm-scroller");
      const edge = box.getBoundingClientRect().top + 1;
      return [...box.querySelectorAll(".cm-line")].find((line) => line.getBoundingClientRect().bottom > edge)?.textContent || "";
    });
    const moved = [];
    let plainHeight = 0;
    const status = "/editor/git/changes";
    const revision = "/editor/git/file\\?";
    try {
      await openTabs([{ type: "file", path: longFile, view: plainEntry }, plainNote], longFile);
      await page.waitForFunction(() => document.querySelector("[data-editor-surface] .cm-line")?.textContent === "line 41", null, { timeout: 20000 });
      plainHeight = await page.evaluate(() => document.querySelector("[data-editor-surface] .cm-scroller").scrollHeight);
      await openTabs([{ type: "file", path: longFile, diff: "HEAD", view: plainEntry }, plainNote], longFile);
      await page.waitForSelector(".cm-deletedChunk", { state: "attached", timeout: 20000 });
      await page.evaluate(() => { document.querySelector("[data-editor-surface] .cm-scroller").scrollTop = 2600; });
      await stands();
      const row = await topRow();
      assert(/^line \d+$/.test(row) && Number(row.slice(5)) > 60, `the diff did not scroll: ${row}`);
      const check = async (what) => {
        await stands();
        const now = await topRow();
        if (now !== row) moved.push(`${what}: ${now}, not ${row}`);
      };
      for (const [what, glob] of [["git's status", status], ["the diff's revision", revision]]) {
        const reads = await gate(glob);
        await page.reload({ waitUntil: "domcontentloaded" });
        await reads.asked;
        await front(longFile);
        await sleep(900);
        page.once("framenavigated", reads.open);
        await page.reload({ waitUntil: "domcontentloaded" });
        await check(`loaded twice, ${what}`);
        await page.unroute(new RegExp(glob));
      }
      const late = await gate(revision);
      await page.reload({ waitUntil: "domcontentloaded" });
      await late.asked;
      await sleep(900);
      await page.click(tabSel(noteFile));
      late.open();
      await sleep(300);
      await page.click(tabSel(longFile));
      await check("left for another tab");
      assert(!moved.length, `the diff moved: ${moved.join("; ")}`);
      return `${row} at the top, loaded twice and left while it loads`;
    } finally {
      await page.unrouteAll({ behavior: "ignoreErrors" });
      await setDiffSettings({ diff_view: "auto", diff_collapse: true });
      await change(oneChange);
    }
  });
}

module.exports = { layoutReadChecks };
