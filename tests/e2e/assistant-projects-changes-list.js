const L = require("./lib");
const fs = require("fs");
const path = require("path");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-projects-changes.js runs these checks,
// chromium, on a project of its own with three thousand untracked files under
// bulk/, a chain of single folders and a tracked edit. Both file lists of
// Changes are the editor's change list (@dc/assistant-changes over
// @dc/editor-changes): the tree by default, folders first and files after
// them on every level, a chain of single folders merged into one row, every
// folder row counting its files and folding; the first 500 files with
// `Show 500 more` for the next ones. The filter is the editor's token match
// over the path with `N of M` and its clear button, in both views, opening
// the folders that hold a hit. The toggle switches to the flat list with the
// largest change first, remembered per device under
// dc-assistant-changes-grouped and apart from the editor's
// dc-editor-commit-grouped. A pull keeps the scroll, the unfolded diff with
// its drawn editor, the filter, the folded folders, the grown batch and the
// view, and a pull that changed no file builds no row. With the whole list
// shown a pull keeps every row and what stands above the list, a new file
// builds its own row and the folder rows over it alone, a reload builds the
// list back in steps and lands at the scroll, on a phone too while the rest
// grows below. It shows the rows left from its first frame on, never those of
// the list below while the first one still grows. No task of the first unfold
// of a row's diff restyles the list more than five times or works longer than
// one restyle beside that, nor does the unfold hold the page for six restyles
// on the clock. A reload brings each list
// back with its filter, folded folders and batch from the aside's place
// (dc-assistant-aside:<id>, no key of the list's own), at the aside's scroll,
// and Back drops them with the project. On the desktop the
// arrows walk the rows from the filter and Enter unfolds a diff; on a phone a
// tap types the filter, toggles the view and unfolds a diff inside the width.
// A guest filters and toggles the same lists, and nothing else.

const GROUPED = "dc-assistant-changes-grouped";
const LIST = "uncommitted";

module.exports.listChecks = async function listChecks({ run, page, mobilePage, guestOf, PANE, TAG, git, owner, newCoder, postJSON, coders, openChanges }) {
  const NAME = `apchglong${TAG}`;
  const box = `${PANE} [data-assistant-changes-list="${LIST}"]`;
  let dir = "";

  // open lands on the assistant with the device's view picked as given, the
  // tree where it is not.
  const open = async (p, flat = null) => {
    await L.forgetPlaces(p);
    await p.evaluate(({ key, flat }) => ["", "dc-guest:"].forEach((head) => (flat === null ? localStorage.removeItem(head + key) : localStorage.setItem(head + key, flat ? "0" : "1"))), { key: GROUPED, flat }).catch(() => {});
  };

  // list reads one list as it stands on the screen: its rows, folders as
  // `D <label> <count>` and files as `F <path>`, the filter, its count and
  // clear button, the view, the more row and the aside's scroll.
  const list = (p, name = LIST) => p.evaluate(({ pane, name }) => {
    const shown = (el) => !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden";
    const root = document.querySelector(`${pane} [data-assistant-changes-list="${name}"]`);
    const rows = root ? [...root.querySelector("[data-assistant-changed-files]").children].flatMap((c) => (c.hasAttribute("data-editor-commit-block") ? [...c.children] : [c])).filter(shown) : [];
    let scroller = null;
    for (let n = root?.parentElement; n && !scroller; n = n.parentElement) if (/auto|scroll/.test(getComputedStyle(n).overflowY)) scroller = n;
    return {
      rows: rows.map((r) => (r.dataset.dir !== undefined
        ? `D ${r.querySelector(".editor-commit-line > .text-truncate").textContent} ${r.querySelector(".editor-commit-line > .ms-auto").textContent}`
        : r.dataset.assistantChangedFile !== undefined ? `F ${r.dataset.assistantChangedFile}` : `- ${r.textContent.trim()}`)),
      files: rows.filter((r) => r.dataset.assistantChangedFile !== undefined).length,
      filter: root?.querySelector("[data-assistant-changes-filter]")?.value ?? null,
      count: root?.querySelector("[data-assistant-changes-filter-count]")?.textContent || "",
      clear: shown(root?.querySelector("[data-assistant-changes-filter-clear]")),
      tree: root?.querySelector("[data-assistant-changes-group]")?.getAttribute("aria-pressed") === "true",
      more: root?.querySelector("[data-editor-commit-show-more]")?.textContent || "",
      top: scroller ? Math.round(scroller.scrollTop) : -1,
      width: window.innerWidth,
      right: Math.max(0, ...rows.map((r) => r.getBoundingClientRect().right)),
    };
  }, { pane: PANE, name });

  const untilList = async (p, want, what, timeout = 30000) => {
    const end = Date.now() + timeout;
    let last = null;
    while (Date.now() < end) {
      last = await list(p);
      if (want(last)) return last;
      await sleep(200);
    }
    throw new Error(`${what}: ${JSON.stringify({ ...last, rows: last?.rows.slice(0, 12) })}`);
  };

  // unfoldCost takes the unfold of a row apart into the tasks that held the
  // page: how often one restyled the whole list, and what else it did in
  // restyles of the list. The trace reads the page's own thread clock, which
  // stands while a busy host runs other processes.
  const unfoldCost = async (own) => {
    const browser = page.context().browser();
    await browser.startTracing(page, { categories: ["-*", "toplevel", "devtools.timeline", "blink.user_timing"] });
    let trace = [];
    try {
      for (const size of ["13.01px", "", "13.01px", ""]) {
        await page.evaluate(({ selector, size }) => {
          const el = document.querySelector(selector);
          performance.mark("dc-restyle");
          el.style.fontSize = size;
          el.getBoundingClientRect();
        }, { selector: `${box} [data-assistant-changed-files]`, size });
      }
      await page.evaluate(() => performance.mark("dc-unfold"));
      await page.click(`${own} > [data-assistant-changed-toggle]`);
      await page.waitForSelector(`${own} > [data-assistant-fold].show .cm-editor`, { state: "attached", timeout: 15000 });
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(() => done(performance.mark("dc-unfolded") && null))))));
    } finally {
      trace = JSON.parse((await browser.stopTracing()).toString()).traceEvents.sort((a, b) => a.ts - b.ts);
    }
    const start = trace.find((e) => e.name === "dc-unfold");
    const end = trace.find((e) => e.name === "dc-unfolded");
    const thread = trace.filter((e) => e.ph === "X" && e.pid === start.pid && e.tid === start.tid);
    const styles = thread.filter((e) => e.name === "UpdateLayoutTree");
    const one = trace.filter((e) => e.name === "dc-restyle").map((mark) => styles.find((e) => e.ts >= mark.ts)).sort((a, b) => a.tdur - b.tdur)[1];
    const whole = styles.filter((e) => e.args.elementCount > one.args.elementCount / 2);
    const tasks = thread.filter((e) => e.name === "ThreadControllerImpl::RunTask" && e.ts >= start.ts && e.ts < end.ts).map((task) => {
      const mine = whole.filter((e) => e.ts >= task.ts && e.ts < task.ts + task.dur);
      return { restyles: mine.length, rest: ((task.tdur ?? task.dur) - mine.reduce((sum, e) => sum + e.tdur, 0)) / one.tdur };
    });
    assert(tasks.some((t) => t.restyles) && one.args.elementCount > 20000, `the trace shows no unfold of the list: ${tasks.length} tasks, ${one.args.elementCount} elements`);
    return { restyles: Math.max(...tasks.map((t) => t.restyles)), rest: Math.max(...tasks.map((t) => t.rest)), one: Math.round(one.tdur / 1000) };
  };

  const fold = async (own) => {
    await page.click(`${own} > [data-assistant-changed-toggle]`);
    await page.waitForSelector(`${own} > [data-assistant-fold]:not(.show):not(.collapsing)`, { state: "attached", timeout: 15000 });
  };

  // unfoldHold is the longest task of a row's first unfold on the clock, in
  // restyles of the list. It sees a page that waits without working, a
  // synchronous request for one, which costs no CPU time. A busy host stretches
  // it too, but not on every row, so the best of a few rows counts.
  const unfoldHold = async (own) => {
    const one = await page.evaluate((selector) => {
      const el = document.querySelector(selector);
      const took = ["13.01px", "", "13.01px"].map((size) => {
        const start = performance.now();
        el.style.fontSize = size;
        el.getBoundingClientRect();
        return performance.now() - start;
      }).sort((a, b) => a - b);
      el.style.fontSize = "";
      el.getBoundingClientRect();
      return took[1];
    }, `${box} [data-assistant-changed-files]`);
    await sleep(300);
    await page.evaluate(() => {
      window.dcHeld = [];
      window.dcTasks ||= new PerformanceObserver((l) => window.dcHeld.push(...l.getEntries().map((e) => Math.round(e.duration))));
      window.dcTasks.observe({ type: "longtask" });
    });
    await page.click(`${own} > [data-assistant-changed-toggle]`);
    await page.waitForSelector(`${own} > [data-assistant-fold].show .cm-editor`, { state: "attached", timeout: 15000 });
    const held = Math.max(0, ...(await page.evaluate(() => window.dcHeld))) / one;
    await fold(own);
    return held;
  };

  const folder = (label) => `${box} [data-assistant-changed-files] > [data-editor-commit-block] > [data-dir="${label}"] [data-editor-commit-fold]`;
  const row = (file) => `${box} [data-assistant-changed-file="${file}"]`;

  await run("a list of three thousand files opens as the editor's tree, counted, chains merged, 500 files at a time", async () => {
    await page.setViewportSize({ width: 1360, height: 900 });
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.createProject(page, NAME);
    dir = await L.projectPath(page, NAME);
    git(dir, "init", "-q", "-b", "main");
    fs.mkdirSync(path.join(dir, "app"));
    fs.writeFileSync(path.join(dir, "app/main.js"), Array.from({ length: 40 }, (_, i) => `line ${i}\n`).join(""));
    fs.writeFileSync(path.join(dir, "README.md"), "long\n");
    git(dir, "add", "-A");
    git(dir, "commit", "-q", "-m", "first");
    fs.appendFileSync(path.join(dir, "README.md"), "list\n");
    git(dir, "commit", "-q", "-am", "second");
    fs.writeFileSync(path.join(dir, "app/main.js"), Array.from({ length: 40 }, (_, i) => (i % 8 ? `line ${i}\n` : `changed ${i}\n`)).join(""));
    for (let a = 0; a < 10; a++) {
      for (let m = 0; m < 10; m++) {
        const at = path.join(dir, `bulk/area${a}/mod${m}`);
        fs.mkdirSync(at, { recursive: true });
        for (let f = 0; f < 30; f++) fs.writeFileSync(path.join(at, `file${f}.txt`), "x\n".repeat(1 + (f % 3)));
      }
    }
    fs.mkdirSync(path.join(dir, "deep/one/two/three"), { recursive: true });
    fs.writeFileSync(path.join(dir, "deep/one/two/three/leaf.txt"), "leaf\n");
    fs.writeFileSync(path.join(dir, "big.txt"), "big\n".repeat(50));
    const coder = await newCoder(page, dir, `apcl-${TAG}`);
    coders.push(coder);
    await postJSON(page, "/assistants/jobs", { form: "steer", assistant: owner, terminal: coder, task: "Long list check", done_when: "" });
    await open(page);
    await page.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.waitForSelector(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 30000 });
    const t0 = Date.now();
    await page.click(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
    const v = await untilList(page, (w) => w.files > 0, "the long list did not stand");
    const took = Date.now() - t0;
    assert(v.tree && v.rows.slice(0, 6).join() === "D app 1,F app/main.js,D bulk 3000,D area0 300,D mod0 30,F bulk/area0/mod0/file0.txt", `the tree reads ${JSON.stringify(v.rows.slice(0, 6))}`);
    assert(v.files === 500 && v.more === "Show 500 more" && v.rows.at(-1).includes("2503 more changes are not listed here."), `the first batch reads ${v.files} files, ${v.more}, ${v.rows.at(-1)}`);
    await page.click(`${box} [data-editor-commit-show-more]`);
    const grown = await untilList(page, (w) => w.files === 1000, "Show 500 more did not build the next batch");
    assert(grown.rows.filter((r) => r.startsWith("D area")).length === 4, `the batch's folders read ${JSON.stringify(grown.rows.filter((r) => r.startsWith("D ")))}`);
    for (let i = 0; i < 5; i++) await page.click(`${box} [data-editor-commit-show-more]`);
    const all = await untilList(page, (w) => !w.more, "the batches did not reach the end");
    const top = all.rows.filter((r) => !r.startsWith("F bulk/"));
    assert(JSON.stringify(top.slice(-3)) === JSON.stringify(["D deep/one/two/three 1", "F deep/one/two/three/leaf.txt", "F big.txt"]), `the end of the tree reads ${JSON.stringify(top.slice(-3))}`);
    await page.click(folder("bulk/area0"));
    const folded = await untilList(page, (w) => !w.rows.some((r) => r.startsWith("F bulk/area0/")), "the folder did not fold");
    assert(folded.rows.includes("D area0 300"), `the folded folder's row reads ${JSON.stringify(folded.rows.slice(0, 4))}`);
    await page.click(folder("bulk/area0"));
    await untilList(page, (w) => w.rows.includes("F bulk/area0/mod0/file0.txt"), "the folder did not unfold");
    return `opened in ${took}ms, ${all.files} files built`;
  });

  await run("the filter is the editor's: token match, count, clear, hits' folders open, in both views", async () => {
    await page.click(folder("bulk/area0"));
    await untilList(page, (w) => !w.rows.some((r) => r.startsWith("F bulk/area0/")), "area0 did not fold");
    await page.fill(`${box} [data-assistant-changes-filter]`, "area0 file7.");
    let v = await untilList(page, (w) => w.count === "10 of 3003", "the filter did not count its hits");
    assert(v.clear && v.files === 10 && v.rows.slice(0, 3).join() === "D bulk/area0 10,D mod0 1,F bulk/area0/mod0/file7.txt", `the filtered tree reads ${JSON.stringify(v.rows.slice(0, 4))}`);
    await page.click(`${box} [data-assistant-changes-group]`);
    v = await untilList(page, (w) => !w.tree && w.rows.every((r) => r.startsWith("F ")), "the filtered list did not go flat");
    assert(v.count === "10 of 3003" && v.files === 10, `the flat filtered list reads ${JSON.stringify(v)}`);
    await page.click(`${box} [data-assistant-changes-group]`);
    await page.fill(`${box} [data-assistant-changes-filter]`, "nothing-here");
    v = await untilList(page, (w) => w.count === "0 of 3003", "the filter did not count no hit");
    assert(v.rows.join() === '- No file matches "nothing-here".', `no hit reads ${JSON.stringify(v.rows)}`);
    await page.click(`${box} [data-assistant-changes-filter-clear]`);
    v = await untilList(page, (w) => w.count === "" && !w.clear && w.filter === "", "the clear button did not clear");
    assert(!v.rows.some((r) => r.startsWith("F bulk/area0/")) && v.rows.includes("D area0 300"), "clearing the filter did not bring back the fold made without it");
    await page.click(folder("bulk/area0"));
  });

  await run("the toggle shows the flat list largest first, remembered on the device apart from the editor's", async () => {
    await page.click(`${box} [data-assistant-changes-group]`);
    const flat = await untilList(page, (w) => !w.tree, "the toggle did not go flat");
    assert(flat.rows[0] === "F big.txt" && flat.rows[1] === "F app/main.js" && flat.files === 500, `the flat list reads ${JSON.stringify(flat.rows.slice(0, 3))}`);
    const keys = await page.evaluate(() => ({ mine: localStorage.getItem("dc-assistant-changes-grouped"), editor: localStorage.getItem("dc-editor-commit-grouped") }));
    assert(keys.mine === "0" && keys.editor === null, `the stored views read ${JSON.stringify(keys)}`);
    const other = await list(page, "files");
    assert(!other.tree && other.rows[0] === "F big.txt", `the pair's list did not follow: ${JSON.stringify(other.rows.slice(0, 2))}`);
    await L.forgetPlaces(page);
    await page.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.waitForSelector(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 30000 });
    await page.click(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
    await untilList(page, (w) => w.files > 0 && !w.tree && w.rows[0] === "F big.txt", "the flat list was not remembered");
    await page.click(`${box} [data-assistant-changes-group]`);
    await untilList(page, (w) => w.tree && w.rows[0] === "D app 1", "the toggle did not go back to the tree");
    assert(await page.evaluate(() => localStorage.getItem("dc-assistant-changes-grouped")) === "1", "the tree was not remembered");
  });

  await run("a pull keeps the scroll, the drawn diff, the filter, the folds, the batch and the view, and builds nothing when no file changed", async () => {
    await page.click(`${box} [data-editor-commit-show-more]`);
    await untilList(page, (w) => w.files === 1000, "the batch did not grow");
    await page.click(folder("bulk/area1"));
    await page.click(`${row("app/main.js")} [data-assistant-changed-toggle]`);
    await page.waitForSelector(`${row("app/main.js")} [data-assistant-diff-view] .cm-editor`, { state: "visible", timeout: 30000 });
    await page.evaluate((sel) => {
      document.querySelector(`${sel} .cm-editor`).dcKept = 1;
      document.querySelector('#assistant-projects [data-assistant-changed-file="bulk/area2/mod5/file3.txt"]').dcKept = 1;
    }, row("app/main.js"));
    await page.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), row("bulk/area2/mod5/file3.txt"));
    await sleep(500);
    const before = await list(page);
    const pulls = [];
    const seen = (r) => { if (r.url().includes("/assistants/projects/view")) pulls.push(r); };
    page.on("response", seen);
    try {
      const made = await page.evaluate(async (url) => {
        const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
        const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": token, Accept: "application/json" }, body: JSON.stringify({ id: "", path: "README.md", line: 1, lineText: "long", text: "A pull with no file changed" }) });
        return r.status;
      }, `/projects/${NAME}/editor/comments`);
      assert(made === 200, `the line comment answered ${made}`);
      const end = Date.now() + 20000;
      while (!pulls.length && Date.now() < end) await sleep(200);
      assert(pulls.length && pulls[0].url().includes("have="), `no pull with the held versions came: ${pulls.map((r) => r.url())}`);
      const body = await pulls[0].text();
      assert(!body.includes("data-assistant-changes-data"), "a pull that changed no file brought the files again");
      await sleep(800);
      assert(await page.evaluate(() => document.querySelector('#assistant-projects [data-assistant-changed-file="bulk/area2/mod5/file3.txt"]')?.dcKept === 1), "a pull that changed no file built the rows again");
      fs.writeFileSync(path.join(dir, "bulk/area9/mod9/zz-new.txt"), "new\n");
      const after = await untilList(page, (w) => w.files === 1000 && w.rows.includes("D bulk 3001"), "the new file did not reach the list", 45000);
      assert(Math.abs(after.top - before.top) <= 2, `the scroll moved from ${before.top} to ${after.top}`);
      assert(after.tree && !after.rows.some((r) => r.startsWith("F bulk/area1/")) && after.rows.includes("D area1 300"), "the pull lost the view or the folded folder");
      assert(await page.evaluate((sel) => document.querySelector(`${sel} .cm-editor`)?.dcKept === 1 && document.querySelector(`${sel} [data-assistant-changed-toggle]`).getAttribute("aria-expanded") === "true", row("app/main.js")), "the pull drew the diff anew or folded it");
      await page.fill(`${box} [data-assistant-changes-filter]`, "zz-new");
      await untilList(page, (w) => w.count === "1 of 3004", "the filter did not find the new file");
      fs.writeFileSync(path.join(dir, "bulk/area9/mod9/zz-new2.txt"), "new\n");
      const filtered = await untilList(page, (w) => w.count === "2 of 3005", "the second new file did not reach the filtered list", 45000);
      assert(filtered.filter === "zz-new" && filtered.files === 2 && filtered.clear, `the filter after a pull reads ${JSON.stringify(filtered)}`);
      assert(await page.evaluate(() => document.activeElement?.matches("[data-assistant-changes-filter]") && document.activeElement.selectionStart === 6), "the pull took the focus or the caret from the filter");
      await page.click(`${box} [data-assistant-changes-filter-clear]`);
    } finally {
      page.off("response", seen);
      for (const f of ["zz-new.txt", "zz-new2.txt"]) fs.rmSync(path.join(dir, "bulk/area9/mod9", f), { force: true });
    }
  });

  await run("with the whole list shown a pull keeps every row and what stands above the list, a new file builds its row and its folders alone, a reload lands at the scroll, a diff unfolds without holding the page", async () => {
    for (let i = 0; i < 10 && (await list(page)).more; i++) await page.click(`${box} [data-editor-commit-show-more]`);
    const all = await untilList(page, (w) => !w.more && w.files > 2600 && w.rows.includes("D bulk 3000"), "the whole list did not stand");
    await page.evaluate((pane) => {
      const root = document.querySelector(`${pane} [data-assistant-changes-list="uncommitted"]`);
      const wrap = root.closest("[data-assistant-uncommitted]");
      for (const el of [root, wrap, wrap.querySelector("h4"), root.closest("section"), ...root.querySelectorAll("[data-assistant-changed-file], [data-dir]")]) el.dcStood = 1;
    }, PANE);
    const built = () => page.evaluate((pane) => {
      const root = document.querySelector(`${pane} [data-assistant-changes-list="uncommitted"]`);
      const wrap = root?.closest("[data-assistant-uncommitted]");
      return {
        rows: [...root.querySelectorAll("[data-assistant-changed-file], [data-dir]")].filter((r) => r.dcStood !== 1).map((r) => r.dataset.assistantChangedFile ?? `D ${r.dataset.dir}`).sort(),
        around: Object.entries({ list: root, uncommitted: wrap, heading: wrap?.querySelector("h4"), section: root.closest("section") }).filter(([, el]) => el?.dcStood !== 1).map(([what]) => what).join() || "kept",
        count: Number(wrap?.querySelector("[data-assistant-uncommitted-count]")?.textContent || 0),
      };
    }, PANE);
    const before = await built();
    const pulled = page.waitForResponse((r) => r.url().includes("/assistants/projects/view"), { timeout: 20000 });
    const made = await page.evaluate(async (url) => {
      const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
      const r = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": token, Accept: "application/json" }, body: JSON.stringify({ id: "", path: "README.md", line: 1, lineText: "long", text: "A pull over the whole list" }) });
      return r.status;
    }, `/projects/${NAME}/editor/comments`);
    assert(made === 200, `the line comment answered ${made}`);
    await pulled;
    await sleep(800);
    let v = await built();
    assert(!v.rows.length && v.around === "kept", `a pull that changed no file built ${JSON.stringify(v.rows.slice(0, 5))}, renewed above the list: ${v.around}`);
    const mid = "bulk/area4/mod4/zz-mid.txt";
    let held = "";
    try {
      fs.writeFileSync(path.join(dir, mid), "mid\n");
      await page.waitForSelector(row(mid), { state: "attached", timeout: 45000 });
      await sleep(300);
      v = await built();
      assert(JSON.stringify(v.rows) === JSON.stringify(["D bulk", "D bulk/area4", "D bulk/area4/mod4", mid]) && v.around === "kept" && v.count === before.count + 1,
        `a new file built ${JSON.stringify(v.rows.slice(0, 8))}, renewed above the list: ${v.around}, counts ${before.count} then ${v.count}`);
      await page.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), row("bulk/area7/mod5/file3.txt"));
      await sleep(800);
      const left = await list(page);
      await page.reload({ waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      const back = await untilList(page, (w) => !w.more && w.files === left.files, `the reload did not bring the ${left.files} files back`, 45000);
      await sleep(500);
      const landed = await list(page);
      assert(Math.abs(landed.top - left.top) <= 2 && left.top > 20000 && back.rows.includes("D area1 300"), `the reload landed at ${landed.top}, left at ${left.top}`);
      const own = row("bulk/area7/mod5/file3.txt");
      const cost = await unfoldCost(own);
      held = `${cost.restyles} restyles of ${cost.one} ms and ${cost.rest.toFixed(2)} beside`;
      assert(cost.restyles <= 5 && cost.rest < 1, `a task of the first unfold of a diff held the page for ${held}`);
      const holds = [];
      for (const file of ["file4.txt", "file5.txt", "file6.txt"]) holds.push(await unfoldHold(row(`bulk/area7/mod5/${file}`)));
      assert(Math.min(...holds) < 6, `the unfold of a diff held the page for ${holds.map((h) => h.toFixed(1)).join(", ")} restyles of the list on the clock`);
      held += `, ${Math.min(...holds).toFixed(1)} on the clock`;
      await fold(own);
    } finally {
      fs.rmSync(path.join(dir, mid), { force: true });
    }
    await untilList(page, (w) => !w.rows.includes(`F ${mid}`), "the removed file stayed", 45000);
    await page.fill(`${box} [data-assistant-changes-filter]`, "x");
    await page.click(`${box} [data-assistant-changes-filter-clear]`);
    await untilList(page, (w) => w.files === 500 && w.filter === "", "the batch did not fold back");
    return `${all.files} files, the unfold held ${held}`;
  });

  await run("a reload brings each list back from the aside's place with its filter, folded folders and batch, at its scroll", async () => {
    const files = `${PANE} [data-assistant-changes-list="files"]`;
    await page.click(`${box} [data-editor-commit-show-more]`);
    await untilList(page, (w) => w.files === 1000, "the batch did not grow");
    await page.fill(`${files} [data-assistant-changes-filter]`, "mod3");
    await page.waitForFunction((sel) => /^300 of \d+$/.test(document.querySelector(`${sel} [data-assistant-changes-filter-count]`)?.textContent || ""), files, { timeout: 15000 });
    await page.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), row("bulk/area3/mod5/file3.txt"));
    await sleep(800);
    const before = await list(page);
    const kept = await page.evaluate((owner) => ({ place: JSON.parse(localStorage.getItem(`dc-assistant-aside:${owner}`) || "null"), own: Object.keys(localStorage).filter((k) => k.includes("changes-list")) }), owner);
    const lists = kept.place?.project?.lists || {};
    assert(kept.place?.project?.name === NAME && lists.uncommitted?.folded.includes("bulk/area1") && lists.uncommitted.shown === 1000 && lists.uncommitted.filter === "" && lists.files?.filter === "mod3" && !kept.own.length,
      `the place keeps ${JSON.stringify({ project: kept.place?.project, own: kept.own })}`);
    await page.reload({ waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    const back = await untilList(page, (w) => w.files === 1000 && w.rows.includes("D area1 300"), "the reload did not bring the list back");
    assert(!back.rows.some((r) => r.startsWith("F bulk/area1/")) && back.filter === "" && back.tree, `the list came back as ${JSON.stringify({ ...back, rows: back.rows.slice(0, 6) })}`);
    const other = await list(page, "files");
    assert(other.filter === "mod3" && /^300 of \d+$/.test(other.count), `the other list came back as ${JSON.stringify({ filter: other.filter, count: other.count })}`);
    await sleep(500);
    const landed = await list(page);
    assert(Math.abs(landed.top - before.top) <= 2 && before.top > 2000, `the scroll came back at ${landed.top}, left at ${before.top}`);
    await page.click(`${PANE} [data-assistant-project-back]`);
    await sleep(500);
    assert(await page.evaluate((owner) => JSON.parse(localStorage.getItem(`dc-assistant-aside:${owner}`) || "null")?.project, owner) === null, "Back left the lists in the place");
    await page.click(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
    const fresh = await untilList(page, (w) => w.files === 500, "the project did not open again");
    assert(fresh.filter === "" && fresh.rows.some((r) => r.startsWith("F bulk/area0/")) && (await list(page, "files")).filter === "", "the lists opened again with what Back left");
  });

  // inSteps builds each batch put back in a task and frames of its own until
  // the reader's row, sel, stands, so an aside that shows too early is seen,
  // and the rest in one task. dcFrames keeps what the aside shows in its middle
  // on every frame.
  const inSteps = (sel) => {
    const growing = () => !!document.querySelector(".dc-changes-growing");
    const early = () => !document.querySelector(sel);
    const later = window.setTimeout;
    const now = performance.now.bind(performance);
    let ahead = 0;
    let still = 0;
    window.setTimeout = (fn, ms, ...rest) => later(fn, ms || (growing() ? 50 : 0), ...rest);
    performance.now = () => {
      if (!growing()) return now() + ahead;
      if (!early()) return (still ||= now() + ahead);
      ahead += 13;
      return now() + ahead;
    };
    window.dcFrames = [];
    const look = () => {
      const body = document.querySelector(".dc-assistant-aside-body");
      if (body && getComputedStyle(body).opacity !== "0" && body.scrollTop > 0) {
        const at = body.getBoundingClientRect();
        const hit = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2)?.closest("[data-assistant-changed-file]");
        const shows = `${Math.round(body.scrollTop)} ${hit ? `${hit.closest("[data-assistant-changes-list]").dataset.assistantChangesList} ${hit.dataset.assistantChangedFile}` : "no row"}`;
        if (window.dcFrames.at(-1) !== shows) window.dcFrames.push(shows);
      }
      requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  };

  await run("a reload into the later rows of the first list shows them from its first frame on, never the second list's, and stays there", async () => {
    const own = await page.context().newPage();
    const at = "bulk/area7/mod5/file3.txt";
    try {
      await own.goto(`${BASE}/health`, { waitUntil: "domcontentloaded" });
      await open(own);
      await own.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(own);
      await own.waitForSelector(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 30000 });
      await own.click(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
      await untilList(own, (w) => w.files === 500, "the list did not stand");
      for (let i = 0; i < 10 && (await list(own)).more; i++) await own.click(`${box} [data-editor-commit-show-more]`);
      const all = await untilList(own, (w) => !w.more, "the list did not grow whole");
      await own.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), row(at));
      await sleep(800);
      const left = await list(own);
      await own.addInitScript(inSteps, row(at));
      await own.reload({ waitUntil: "domcontentloaded" });
      await L.dismissUpdate(own);
      await untilList(own, (w) => !w.more && w.files === all.files, "the reload did not bring the whole list back", 45000);
      await sleep(500);
      const seen = await own.evaluate(() => window.dcFrames);
      const landed = await list(own);
      assert(seen.length === 1 && seen[0] === `${left.top} uncommitted ${at}` && Math.abs(landed.top - left.top) <= 2, `left at ${left.top} on ${at}, the reload showed ${JSON.stringify(seen.slice(0, 5))} and landed at ${landed.top}`);
    } finally {
      await own.close();
    }
  });

  await run("on the desktop the arrows walk the rows from the filter and Enter unfolds a diff", async () => {
    await page.click(`${row("app/main.js")} [data-assistant-changed-toggle]`);
    await page.click(`${box} [data-assistant-changes-filter]`);
    await page.keyboard.type("leaf");
    await untilList(page, (w) => w.count === "1 of 3003", "the filter did not narrow to the leaf", 45000);
    await page.keyboard.press("ArrowDown");
    let active = await page.evaluate(() => document.activeElement?.dataset.dir || document.activeElement?.dataset.assistantChangedFile || "");
    assert(active === "deep/one/two/three", `ArrowDown focused ${active}`);
    await page.keyboard.press("ArrowDown");
    active = await page.evaluate(() => document.activeElement?.dataset.assistantChangedFile || "");
    assert(active === "deep/one/two/three/leaf.txt", `the second ArrowDown focused ${active}`);
    await page.keyboard.press("Enter");
    await page.waitForSelector(`${row("deep/one/two/three/leaf.txt")} [data-assistant-diff-view] .cm-editor`, { state: "visible", timeout: 30000 });
    await page.keyboard.press("Escape");
    assert(await page.evaluate(() => document.activeElement?.matches("[data-assistant-changes-filter]")), "Escape did not step back into the filter");
    await page.keyboard.press("Escape");
    await untilList(page, (w) => w.count === "", "Escape did not clear the filter");
    await page.click(`${PANE} [data-assistant-project-back]`);
  });

  await run("on a phone a tap types the filter, toggles the view and unfolds a diff inside the width", async () => {
    const mp = await mobilePage();
    await open(mp);
    await mp.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await mp.tap("[data-assistant-watching-button]");
    await mp.waitForSelector(`#assistant-aside.show [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 15000 });
    await mp.tap(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
    let v = await untilList(mp, (w) => w.files === 500 && w.tree, "the phone's list did not stand");
    assert(v.right <= v.width, `a row sticks out of the phone: ${v.right} at ${v.width}`);
    await mp.tap(`${box} [data-assistant-changes-filter]`);
    await mp.keyboard.type("main");
    v = await untilList(mp, (w) => w.count === "1 of 3003", "the phone's filter did not narrow");
    await mp.tap(`${row("app/main.js")} [data-assistant-changed-toggle]`);
    await mp.waitForSelector(`${row("app/main.js")} [data-assistant-diff-view] .cm-editor`, { state: "visible", timeout: 30000 });
    const right = await mp.evaluate((sel) => document.querySelector(`${sel} [data-assistant-fold]`).getBoundingClientRect().right, row("app/main.js"));
    assert(right <= v.width, `the phone's diff sticks out: ${right} at ${v.width}`);
    await mp.tap(`${box} [data-assistant-changes-group]`);
    v = await untilList(mp, (w) => !w.tree && w.rows[0] === "F app/main.js", "the phone's toggle did not go flat");
    assert(await mp.evaluate((sel) => !!document.querySelector(`${sel} .cm-editor`), row("app/main.js")), "the toggle folded the phone's diff");
    await mp.tap(`${box} [data-assistant-changes-group]`);
    await mp.tap(`${box} [data-assistant-changes-filter-clear]`);
    await untilList(mp, (w) => w.count === "" && w.tree, "the phone's list did not come back");
    await mp.tap(`${PANE} [data-assistant-project-back]`);
  });

  await run("on a phone a reload brings the whole list back at its scroll while the rest grows below", async () => {
    const mp = await mobilePage();
    await open(mp);
    await mp.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await mp.tap("[data-assistant-watching-button]");
    await mp.waitForSelector(`#assistant-aside.show [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 15000 });
    await mp.tap(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`);
    await untilList(mp, (w) => w.files === 500, "the phone's list did not stand");
    for (let i = 0; i < 10 && (await list(mp)).more; i++) {
      const n = (await list(mp)).files;
      await mp.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), `${box} [data-editor-commit-show-more]`);
      await mp.tap(`${box} [data-editor-commit-show-more]`);
      await untilList(mp, (w) => w.files > n, "Show 500 more did not grow the phone's list");
    }
    const all = await untilList(mp, (w) => !w.more, "the phone's list did not grow whole");
    await mp.evaluate((sel) => document.querySelector(sel).scrollIntoView({ block: "center" }), row("bulk/area2/mod2/file3.txt"));
    await sleep(800);
    const left = await list(mp);
    await mp.reload({ waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    if (!(await mp.evaluate(() => document.querySelector("#assistant-aside")?.classList.contains("show")))) await mp.tap("[data-assistant-watching-button]");
    await untilList(mp, (w) => !w.more && w.files === all.files, "the reload did not bring the phone's whole list back", 45000);
    await sleep(500);
    const landed = await list(mp);
    assert(Math.abs(landed.top - left.top) <= 2 && left.top > 10000, `the phone's reload landed at ${landed.top}, left at ${left.top}`);
    await mp.tap(`${PANE} [data-assistant-project-back]`);
    return `${all.files} files, ${left.top}px`;
  });

  await run("a guest filters and toggles the lists and changes nothing", async () => {
    const g = guestOf();
    assert(g, "no guest page");
    const gp = g.page;
    await open(gp);
    await gp.goto(`${BASE}${g.base}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await gp.waitForSelector(`${PANE} [data-assistant-project="${NAME}"] [data-assistant-project-changes]`, { state: "visible", timeout: 15000 });
    const view = await openChanges(gp, NAME);
    assert(view.controls === 0, `the guest's view offers ${view.controls} controls`);
    await untilList(gp, (w) => w.tree && w.files === 500, "the guest's tree did not stand");
    await gp.fill(`${box} [data-assistant-changes-filter]`, "leaf");
    await untilList(gp, (w) => w.count === "1 of 3003", "the guest's filter did not narrow");
    await gp.click(`${box} [data-assistant-changes-group]`);
    await untilList(gp, (w) => !w.tree && w.rows.join() === "F deep/one/two/three/leaf.txt", "the guest's toggle did not go flat");
    const keys = await gp.evaluate(() => ({ guest: localStorage.getItem("dc-guest:dc-assistant-changes-grouped"), owner: localStorage.getItem("dc-assistant-changes-grouped") }));
    assert(keys.guest === "0" && keys.owner === null, `the guest's view is stored as ${JSON.stringify(keys)}`);
    await gp.click(`${row("deep/one/two/three/leaf.txt")} [data-assistant-changed-toggle]`);
    await gp.waitForSelector(`${row("deep/one/two/three/leaf.txt")} [data-assistant-diff-view] .cm-editor`, { state: "visible", timeout: 30000 });
    assert(!(await gp.$(`${row("deep/one/two/three/leaf.txt")} [data-assistant-changed-open]`)), "the guest's file off the link leads into the editor");
    await gp.click(`${PANE} [data-assistant-project-back]`);
  });

  return async () => {
    if (dir) await L.deleteProject(page, NAME).catch(() => {});
  };
};
