const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: editor-layout.js runs these on its first project. The
// page's reads get no answer while the editor puts its tabs back. Every one of them
// stays, says that it could not be loaded and loads again in its place.

const PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==";
const READS = /\/editor\/(git\/)?file\?/;
const FILE = "The file could not be loaded.";
const PICTURE = "The picture could not be loaded.";
const COMPARISON = "The comparison could not be loaded.";
const DIFF = "The diff could not be loaded.";
const PAGE = `<!doctype html><title>Page</title><script>for (let i = 0; i < 90; i += 1) document.write(\`<p>row \${i}</p>\`)</script>`;

// book is a PDF of empty pages.
function book(count) {
  const kids = Array.from({ length: count }, (_, i) => `${i + 3} 0 R`);
  const objects = ["<< /Type /Catalog /Pages 2 0 R >>", `<< /Type /Pages /Kids [${kids.join(" ")}] /Count ${count} >>`,
    ...kids.map(() => "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] >>")];
  let out = "%PDF-1.4\n";
  const at = objects.map((body, i) => {
    const offset = String(out.length).padStart(10, "0");
    out += `${i + 1} 0 obj\n${body}\nendobj\n`;
    return `${offset} 00000 n \n`;
  });
  return `${out}xref\n0 ${at.length + 1}\n0000000000 65535 f \n${at.join("")}trailer\n<< /Size ${at.length + 1} /Root 1 0 R >>\nstartxref\n${out.length}\n%%EOF\n`;
}

async function layoutUnreadChecks({ page, run, mobilePage, project, editorPath, post, near, tabSel, longFile, noteFile, oneChange }) {
  const picture = "dot.png";
  const twinFile = "twin.txt";
  const at = (line) => ({ anchor: { line, column: 0 }, head: { line, column: 0 } });
  const compareKey = `//compare/${longFile}/${twinFile}`;
  const revisionKey = `//rev/older/${longFile}`;
  const revdiffKey = `//revdiff/older/HEAD/${longFile}`;
  const diffOfLong = { type: "file", path: longFile, diff: "HEAD", view: { ...at(1), scrollTop: 600, scrollLeft: 0, expanded: [9] } };
  const note = { type: "file", path: noteFile, view: { ...at(5), scrollTop: 0, scrollLeft: 0, row: { line: 1, column: 0, offset: 5 } } };
  const pair = { type: "compare", left: longFile, right: twinFile, scroll: { top: 400, left: 0 }, expanded: [9] };
  const revision = { type: "revision", path: longFile, rev: "older", label: "older", view: { ...at(1), scrollTop: 900, scrollLeft: 0 } };
  const revdiff = { type: "revdiff", left: longFile, right: longFile, leftRev: "older", rightRev: "HEAD", leftLabel: "older", rightLabel: "HEAD", scroll: { top: 500, left: 0 }, expanded: [9] };
  const all = {
    open: [diffOfLong, note, picture, pair, revision, revdiff],
    active: longFile,
    groups: [{ tabs: [0, 1, 2], active: 0 }, { tabs: [3, 4, 5], active: 3 }],
    layout: { split: "row", sizes: [0.5, 0.5], children: [0, 1] },
    focus: 0,
  };
  const names = (tabs) => tabs.map((t) => t.path || t).join();
  // Text that stands stores its top row too, a tab that was not read keeps what it had.
  const withoutRows = (open) => JSON.stringify(open, (key, value) => (key === "row" ? undefined : value));

  // on drives one page: the desktop's or the phone's.
  const on = (p) => {
    const stored = () => p.evaluate((n) => JSON.parse(localStorage.getItem(`dc-editor-tabs:${n}`)), project);
    const open = async (tabs) => {
      if (new URL(p.url()).pathname !== editorPath) await p.goto(BASE + editorPath, { waitUntil: "domcontentloaded" });
      await p.evaluate(([n, t]) => localStorage.setItem(`dc-editor-tabs:${n}`, JSON.stringify(t)), [project, tabs]);
      await p.reload({ waitUntil: "domcontentloaded" });
    };
    const strips = () => p.evaluate(() => [...document.querySelectorAll(".editor-group")].map((g) => [...g.querySelectorAll(".editor-tab")].map((t) => t.dataset.path).join()));
    // body reads what the group that holds the tab shows.
    const body = (path) => p.evaluate((s) => {
      const group = document.querySelector(s)?.closest(".editor-group");
      if (!group) return { gone: true };
      const seen = (el) => !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility === "visible";
      const line = group.querySelector("[data-editor-unread]");
      const again = group.querySelector("[data-editor-load-again]");
      const merge = group.querySelector(".cm-mergeView");
      const img = group.querySelector("img.editor-viewer-image");
      const text = [...group.querySelectorAll(".cm-content")].filter(seen).map((el) => el.textContent);
      return {
        left: group.querySelector(".cm-merge-a .cm-content")?.textContent || "",
        preview: seen(group.querySelector("[data-editor-preview-pane]")),
        line: seen(line) ? line.textContent : "",
        again: seen(again) && !again.disabled && !again.classList.contains("btn-loading"),
        focused: document.activeElement === again,
        lost: seen(group.querySelector("[data-editor-diff-lost]")),
        reading: !!group.querySelector("[data-editor-diff-again].btn-loading"),
        text,
        merge: seen(merge) ? { top: Math.round(merge.scrollTop), folded: [...merge.querySelectorAll(".cm-merge-b .cm-collapsedLines")].map((el) => el.textContent.trim()) } : null,
        scroll: Math.round(group.querySelector(".cm-scroller")?.scrollTop ?? -1),
        img: seen(img) ? img.naturalWidth : 0,
      };
    }, tabSel(path));
    const until = async (path, what, ok) => {
      let now;
      for (let i = 0; i < 75; i += 1) {
        now = await body(path);
        if (ok(now)) return now;
        await sleep(200);
      }
      throw new Error(`${what}: ${JSON.stringify(now).slice(0, 400)}`);
    };
    const says = (path, words) => until(path, `${path} does not say "${words}"`, (b) => b.line === words && b.again);
    const toast = (words) => p.waitForFunction((w) => [...document.querySelectorAll(".toast.show")].some((t) => t.textContent.includes(w)), words, { timeout: 8000 });
    const cut = (reads = READS) => p.route(reads, (route) => (route.request().method() === "GET" ? route.abort() : route.continue()));
    return { stored, open, strips, body, until, says, toast, cut, back: (reads = READS) => p.unroute(reads) };
  };
  const loaded = {
    [longFile]: (b) => b.merge && near(b.merge.top, 600, 8) && !b.merge.folded.length,
    [noteFile]: (b) => !b.merge && b.text.some((t) => t.startsWith("note 1")),
    [picture]: (b) => b.img === 1,
    [compareKey]: (b) => b.merge && near(b.merge.top, 400, 8) && b.merge.folded.every((t) => !/^238 unchanged/.test(t)),
    [revisionKey]: (b) => !b.merge && b.text.length === 1 && near(b.scroll, 900, 8),
    [revdiffKey]: (b) => b.merge && near(b.merge.top, 500, 8) && !b.merge.folded.length,
  };
  const words = { [longFile]: FILE, [noteFile]: FILE, [picture]: PICTURE, [compareKey]: COMPARISON, [revisionKey]: FILE, [revdiffKey]: COMPARISON };
  const inGroups = [[longFile, noteFile, picture].join(), [compareKey, revisionKey, revdiffKey].join()];

  const twin = Array.from({ length: 300 }, (_, i) => `line ${i + 1}`).join("\n").replace("line 250", "changed 250");
  for (const [path, content] of [[longFile, oneChange], [twinFile, `${twin}\n`]]) assert(await post(`${editorPath}/file`, { path, content }) === 200, `${path} could not be written`);
  const upload = async (name, data) => {
    const sent = await page.evaluate(async ([u, n, base64]) => {
      const form = new FormData();
      form.append("overwrite", "1");
      form.append("files", new File([Uint8Array.from(atob(base64), (ch) => ch.charCodeAt(0))], n));
      return (await fetch(`${u}/upload`, { method: "POST", headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: form })).status;
    }, [editorPath, name, data]);
    assert(sent === 200, `${name} could not be written: ${sent}`);
  };
  await upload(picture, PNG);

  // A cut that a check leaves behind would fail the next one.
  const check = (name, fn) => run(name, () => fn().finally(() => page.unrouteAll({ behavior: "ignoreErrors" })));

  await check("a tab whose read gets no answer stays in its group and loads again in its place", async () => {
    const d = on(page);
    const writes = [];
    const wrote = (r) => { if (r.method() === "POST" && /\/editor\/file/.test(r.url())) writes.push(r.postData()); };
    page.on("request", wrote);
    const kept = async (when, text = JSON.stringify) => {
      await sleep(600);
      const now = await d.stored();
      assert(text(now.open) === text(all.open) && JSON.stringify(now.groups.map((g) => g.tabs)) === "[[0,1,2],[3,4,5]]", `${when}: ${JSON.stringify(now)}`);
      const strips = await d.strips();
      assert(JSON.stringify(strips) === JSON.stringify(inGroups), `${when}, the strips: ${JSON.stringify(strips)}`);
    };
    try {
      await d.cut();
      await d.open(all);
      await d.says(longFile, FILE);
      await d.says(compareKey, COMPARISON);
      await kept("no read got an answer");
      assert((await d.body(longFile)).focused, "the button of the tab in front does not have the focus");

      for (const path of [noteFile, picture, longFile, revisionKey, revdiffKey, compareKey]) {
        await page.click(tabSel(path));
        await d.says(path, words[path]);
        await page.keyboard.press("Control+s");
        await page.keyboard.type("x");
      }
      await sleep(1800);
      assert(!writes.length && !await page.$(".editor-tab.dirty"), `a tab that did not load was written: ${JSON.stringify(writes)}`);

      await page.click(tabSel(longFile));
      await d.says(longFile, FILE);
      await page.keyboard.press("Enter");
      await d.toast(FILE);
      await d.says(longFile, FILE);
      assert((await d.body(longFile)).focused, "the button lost the focus while the connection is cut");
      await page.reload({ waitUntil: "domcontentloaded" });
      await d.says(longFile, FILE);
      await kept("loaded again and a reload, still without an answer");

      await d.back();
      await page.keyboard.press("Enter");
      await d.until(longFile, "Enter did not bring the file back with its diff, its place and its opened block", loaded[longFile]);
      for (const path of [picture, noteFile, revisionKey, revdiffKey, compareKey]) {
        await page.click(tabSel(path));
        await d.says(path, words[path]);
        if (path === noteFile) await page.click(`.editor-file[data-path="${noteFile}"] .editor-item-name`);
        else await page.locator(".editor-group", { has: page.locator(tabSel(path)) }).locator("[data-editor-load-again]").click();
        await d.until(path, `${path} did not come back as it was stored`, loaded[path]);
      }
      const pos = () => page.textContent("[data-editor-pos]");
      await page.click(tabSel(noteFile));
      await page.waitForFunction(() => document.activeElement?.closest(".cm-editor"), null, { timeout: 5000 });
      assert((await pos()).trim() === "5:1", `the note's cursor stands at ${await pos()}`);
      await page.click(tabSel(longFile));
      await d.until(longFile, "the diff did not come back after a switch", loaded[longFile]);
      await page.click(tabSel(compareKey));
      await kept("every tab loaded again", withoutRows);
      assert(!writes.length, `loading wrote a file: ${JSON.stringify(writes)}`);
    } finally {
      page.off("request", wrote);
    }
    return "six tabs in two groups, cut, pressed, reloaded, and back by Enter, a click and the tree";
  });

  await check("a file the server says is gone goes, the one beside it without an answer stays", async () => {
    const d = on(page);
    await d.cut(/\/editor\/file\?path=note/);
    await d.open({ open: [{ type: "file", path: "gone.txt" }, note], active: noteFile });
    await d.says(noteFile, FILE);
    assert(names((await d.stored()).open) === noteFile, `stored: ${names((await d.stored()).open)}`);
    await d.back(/\/editor\/file\?path=note/);
    await page.route(/\/editor\/file\?path=note/, (route) => route.fulfill({ status: 400, contentType: "application/json", body: '{"error":"The file is gone."}' }));
    await page.click("[data-editor-load-again]");
    await d.toast("The file is gone.");
    await page.waitForSelector(tabSel(noteFile), { state: "detached", timeout: 8000 });
    assert(!(await d.stored()).open.length, `stored: ${names((await d.stored()).open)}`);
    return "one dropped at the restore, one by the button";
  });

  await check("a diff whose revision gets no answer stays on over its file and loads again", async () => {
    const d = on(page);
    const revisions = /\/editor\/git\/file\?/;
    const want = [diffOfLong, note];
    const kept = async (when) => {
      await sleep(600);
      const { open } = await d.stored();
      assert(withoutRows(open) === withoutRows(want), `${when}: ${JSON.stringify(open)}`);
    };
    const lost = () => d.until(longFile, "the file does not stand under the line", (b) => b.lost && !b.reading && !b.merge && b.text.some((t) => t.includes("line 1")));
    await d.cut(revisions);
    await d.open({ open: want, active: longFile });
    await lost();
    assert((await page.textContent("[data-editor-diff-lost] span")) === DIFF, "the line says something else");
    await kept("no answer");
    await page.click(tabSel(noteFile));
    await d.until(noteFile, "the line stands over another file", (b) => !b.lost && b.text.length === 1);
    await page.click(tabSel(longFile));
    await lost();
    await kept("another tab and back");
    await page.click("[data-editor-diff-again]");
    await d.toast(DIFF);
    await lost();
    await d.back(revisions);
    await page.focus("[data-editor-diff-again]");
    await page.keyboard.press("Enter");
    await d.until(longFile, "the diff did not come back with its place and its opened block", (b) => !b.lost && loaded[longFile](b));
    await kept("loaded again");
    return "left, pressed while cut, and back at its place";
  });

  await check("a picture whose bytes do not come says so and loads again", async () => {
    const d = on(page);
    await d.cut(/\/editor\/raw\?/);
    await d.open({ open: [picture, noteFile], active: picture });
    await d.says(picture, PICTURE);
    await page.click("[data-editor-load-again]");
    await d.toast(PICTURE);
    await d.says(picture, PICTURE);
    await d.back(/\/editor\/raw\?/);
    await page.click("[data-editor-load-again]");
    await d.until(picture, "the picture did not come back", (b) => loaded[picture](b) && !b.line);
    return "its bytes cut, then back";
  });

  await check("a diff turned on in a file opened while the tabs are still read stays on", async () => {
    const d = on(page);
    for (const answer of ["continue", "abort"]) {
      let first = true;
      let release;
      const held = new Promise((r) => { release = r; });
      const hold = async (route) => {
        const own = first;
        first = false;
        if (own) await held;
        await (own ? route[answer]() : route.continue()).catch(() => {});
      };
      const reads = new RegExp(`/editor/file\\?path=${longFile}`);
      await page.route(reads, hold);
      await d.open({ open: [{ ...diffOfLong, diff: undefined, diffShare: 0.35 }, note], active: longFile });
      await page.waitForSelector('dc-editor[data-git-repo="1"]', { state: "attached", timeout: 15000 });
      await page.click(`.editor-file[data-path="${longFile}"] .editor-item-name`);
      await d.until(longFile, "the file did not open", (b) => b.text?.length === 1);
      await page.keyboard.press("Control+Alt+d");
      await d.until(longFile, "the diff did not come", (b) => b.merge);
      release();
      await page.waitForSelector(tabSel(noteFile), { state: "attached", timeout: 15000 });
      await sleep(800);
      const { open } = await d.stored();
      assert(names(open) === `${longFile},${noteFile}` && open[0].diff === "HEAD" && open[0].diffShare === 0.35, `${answer}, stored: ${JSON.stringify(open)}`);
      await d.until(longFile, `${answer}, the diff went off`, (b) => b.merge && !b.line);
      await page.unroute(reads);
    }
    return "over a stored tab that was read, and one that was not";
  });

  await check("another revision that does not come leaves the diff that stood", async () => {
    const d = on(page);
    const revisions = /\/editor\/git\/file\?.*rev=HEAD/;
    const stood = { type: "file", path: longFile, diff: "older", view: { ...at(1), scrollTop: 0, scrollLeft: 0 } };
    const stands = (b) => b.merge && /older 5/.test(b.left);
    const answers = {
      "a cut connection": [(route) => route.abort(), "Failed to fetch"],
      "a refusal": [(route) => route.fulfill({ status: 400, contentType: "application/json", body: '{"error":"There is no such revision."}' }), "There is no such revision."],
      "a binary revision": [(route) => route.fulfill({ contentType: "application/json", body: '{"exists":true,"binary":true}' }), "That revision holds binary content"],
    };
    for (const [what, [answer, said]] of Object.entries(answers)) {
      await d.open({ open: [stood, note], active: longFile });
      await d.until(longFile, "the first diff does not stand", stands);
      await page.route(revisions, answer);
      await page.click(tabSel(longFile), { button: "right" });
      await page.locator(".dc-context-menu .dropdown-item", { hasText: "Diff against revision" }).click();
      const asked = page.waitForRequest(revisions, { timeout: 15000 });
      await page.waitForFunction(() => document.activeElement?.matches("input"), null, { timeout: 8000 });
      await page.keyboard.type("HEAD");
      await sleep(300);
      await page.keyboard.press("Enter");
      await asked;
      await d.toast(said);
      await sleep(600);
      const { open } = await d.stored();
      assert(open[0].diff === "older", `${what}, stored: ${JSON.stringify(open[0])}`);
      await d.until(longFile, `${what}, the first diff went`, stands);
      await page.click(tabSel(longFile), { button: "right" });
      const offers = await page.locator(".dc-context-menu .dropdown-item", { hasText: "git diff" }).textContent();
      assert(/Hide git diff/.test(offers), `${what}, the menu offers ${offers}`);
      await page.keyboard.press("Escape");
      await page.unroute(revisions);
      await page.reload({ waitUntil: "domcontentloaded" });
      await d.until(longFile, `${what}, a reload lost the first diff`, stands);
    }
    return Object.keys(answers).join(", ");
  });

  await check("the first press on Hide git diff or Show preview counts, whatever still loads", async () => {
    const d = on(page);
    const guide = "guide.md";
    assert(await post(`${editorPath}/file`, { path: guide, content: "# Guide\n" }) === 200, "the guide could not be written");
    const off = { [longFile]: ["git diff", (b, e) => !b.merge && !b.preview && !e.diff], [guide]: ["preview", (b, e) => !b.merge && b.preview && !e.diff && e.preview] };
    for (const [path, [label, done]] of Object.entries(off)) {
      for (const state of ["a tab that was not loaded", "a diff that still loads"]) {
        let release;
        const held = new Promise((r) => { release = r; });
        const revisions = async (route) => { await held; await route.continue().catch(() => {}); };
        if (state === "a diff that still loads") await page.route(/\/editor\/git\/file\?/, revisions);
        else await d.cut(/\/editor\/file\?/);
        await d.open({ open: [{ type: "file", path, diff: "HEAD", view: { ...at(1), scrollTop: 0, scrollLeft: 0 } }, note], active: path });
        await page.waitForSelector('dc-editor[data-git-repo="1"]', { state: "attached", timeout: 15000 });
        if (state === "a diff that still loads") await d.until(path, "the file does not stand", (b) => b.text?.length === 1);
        else {
          await d.says(path, FILE);
          await d.back(/\/editor\/file\?/);
        }
        await page.click(`.editor-file[data-path="${path}"] .editor-item-name`, { button: "right" });
        const row = page.locator(".dc-context-menu .dropdown-item", { hasText: label }).first();
        const says = await row.textContent();
        assert(/Hide git diff|Show preview/.test(says), `${state}, the menu offers ${says}`);
        await row.click();
        await d.until(path, `${path}, ${state}: the file is not there`, (b) => b.text?.length > 0 || b.preview);
        release();
        await sleep(1200);
        const now = await d.body(path);
        const entry = (await d.stored()).open[0];
        assert(done(now, entry), `${path}, ${state}: ${JSON.stringify({ merge: now.merge, preview: now.preview, entry })}`);
        await page.unrouteAll({ behavior: "ignoreErrors" });
      }
    }
    return "a diff taken off and a preview shown, each before the file and before its revision came";
  });

  await check("an HTML page and a PDF whose reads get no answer keep their place", async () => {
    const d = on(page);
    const [html, pdf] = ["page.html", "book.pdf"];
    assert(await post(`${editorPath}/file`, { path: html, content: PAGE }) === 200 && await post(`${editorPath}/trust`, {}) === 200, "the page could not be written");
    await upload(pdf, Buffer.from(book(30)).toString("base64"));
    const want = {
      open: [{ type: "file", path: html, preview: true, previewShare: 0.6, previewPlace: { at: '[["",[0,900]]]' } }, { type: "file", path: pdf, place: { page: 12, left: 0, top: 842, scale: 0.75 } }],
      active: html, groups: [{ tabs: [0], active: 0 }, { tabs: [1], active: 1 }], layout: { split: "row", sizes: [0.5, 0.5], children: [0, 1] }, focus: 0,
    };
    const facts = ({ open }) => JSON.stringify(open.map((e) => [e.path, !!e.preview, e.previewShare || 0, e.previewPlace?.at || "", e.place?.page || 0, e.place?.scale || 0]));
    const kept = async (when) => {
      await sleep(700);
      const now = await d.stored();
      assert(facts(now) === facts(want), `${when}: ${facts(now)}`);
    };
    const reads = /\/editor\/((file|raw)\?|html-preview)/;
    const writes = [];
    const wrote = (r) => { if (r.method() === "POST" && /\/editor\/file/.test(r.url())) writes.push(r.postData()); };
    page.on("request", wrote);
    try {
      await d.cut(reads);
      await d.open(want);
      for (const path of [pdf, html]) {
        await page.click(tabSel(path));
        await d.says(path, FILE);
        await page.keyboard.press("Control+s");
        await page.keyboard.type("x");
      }
      await kept("no read got an answer");
      await page.reload({ waitUntil: "domcontentloaded" });
      await d.says(html, FILE);
      await kept("a reload, still without an answer");
      await d.back(reads);
      for (const path of [pdf, html]) await page.locator(".editor-group", { has: page.locator(tabSel(path)) }).locator("[data-editor-load-again]").click();
      const scrolled = async () => (await page.frames().find((f) => f.url().includes("/html-preview/"))?.evaluate(() => Math.round(scrollY)).catch(() => -1)) ?? -1;
      const pageOfBook = () => page.evaluate(() => document.querySelector(".dc-pdf-page")?.value || "");
      let now;
      for (let i = 0; i < 75; i += 1) {
        now = [await scrolled(), await pageOfBook()];
        if (near(now[0], 900, 4) && now[1] === "12") break;
        await sleep(200);
      }
      assert(near(now[0], 900, 4) && now[1] === "12", `loaded again at ${now.join(" and page ")}`);
      await kept("loaded again");
      assert(!writes.length, `a tab that did not load was written: ${JSON.stringify(writes)}`);
    } finally {
      page.off("request", wrote);
    }
    return "in two groups, cut, reloaded, and back at 900 px and page 12";
  });

  await check("a phone loads its tabs again by touch", async () => {
    const p = await mobilePage();
    const d = on(p);
    await d.cut();
    await d.open(all);
    await L.dismissUpdate(p);
    await d.says(longFile, FILE);
    const again = ".editor-group-focused [data-editor-load-again]";
    const box = await p.locator(again).boundingBox();
    assert(box.height >= 36 && box.x >= 0 && box.x + box.width <= 390, `the button is no target for a finger: ${JSON.stringify(box)}`);
    await p.tap(again);
    await d.toast(FILE);
    await d.says(longFile, FILE);
    await d.back();
    await p.tap(again);
    await d.until(longFile, "the file did not come back", (b) => !b.line && b.text.some((t) => t.includes("line 1")) && !b.lost);
    await p.locator(tabSel(revisionKey)).tap();
    await d.says(revisionKey, FILE);
    await p.tap(again);
    await d.until(revisionKey, "the file of the other group did not come back", (b) => !b.line && b.text.length === 1);
    await sleep(600);
    const now = await d.stored();
    assert(names(now.open.slice(0, 2)) === `${longFile},${noteFile}` && now.open.length === 6 && now.groups.length === 2, `stored: ${JSON.stringify(now)}`);
    await p.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    return "tapped while cut and with the connection back, in two groups";
  });
}

module.exports = { layoutUnreadChecks };
