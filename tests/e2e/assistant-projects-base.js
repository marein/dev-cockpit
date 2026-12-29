const L = require("./lib");
const fs = require("fs");
const path = require("path");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-projects-changes.js runs these checks
// over its repository, chromium. The owner picks the base in the head of
// Changes (POST /projects/<name>/editor/git/base) in the editor's ref picker
// (@dc/ref-picker), a sheet over the aside with its field: the server's
// search over branches, remotes, tags and commits narrows as typed, the
// arrows walk the rows, Enter takes the marked one or a name as typed, a
// name git does not know refused with a toast and the sheet kept, Escape
// closing the sheet alone. A git signal swapping Changes under an open sheet
// leaves the pick working. Card, Changes with its counts, files, diffs and
// commits, and an editor's compare open on the working copy since the split
// on another device follow without a reload. The pick belongs to the branch:
// another branch checked out gets the suggestion, coming back brings the pick
// back. A pick git no longer resolves gives way to the suggestion with a
// note, the reset brings the suggestion back. On a phone the sheet stands at
// the bottom of the aside inside the width and works by touch. A guest sees
// the picked base and no control.

const shown = (p, sel) => p.evaluate((s) => {
  const el = document.querySelector(s);
  return !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden";
}, sel);

const SHEET = "[data-ref-sheet]";

// sheet reads the open picker as it stands: its title, its rows with the
// marked one, the box of its panel and whether a round is out.
const sheet = (p) => p.evaluate((sel) => {
  const frame = document.querySelector(sel);
  const seen = (el) => !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden";
  const panel = frame?.querySelector("[data-ref-sheet-panel]")?.getBoundingClientRect();
  const field = frame?.querySelector("[data-ref-sheet-body] input");
  return {
    open: seen(frame),
    title: frame?.querySelector("[data-ref-sheet-title]")?.textContent.trim() || "",
    loading: seen(frame?.querySelector("[data-picker-loading]")),
    focused: !!field && document.activeElement === field,
    disabled: !!field?.disabled,
    panel: panel ? { left: panel.left, right: panel.right, top: panel.top, bottom: panel.bottom } : null,
    rows: [...(frame?.querySelectorAll(".editor-sheet-row") || [])].map((row) => ({
      name: row.querySelector(".editor-sheet-name")?.textContent.trim() || "",
      sub: row.querySelector(".editor-sheet-dir")?.textContent.trim() || "",
      active: row.classList.contains("active"),
      right: row.getBoundingClientRect().right,
      height: row.getBoundingClientRect().height,
    })),
  };
}, SHEET);

module.exports.baseChecks = async function baseChecks({ run, page, mobilePage, guest, guestBase, PANE, REPO, TAG, repoDir, git, owner, openPage, openChanges, until, view, counted, unfold, untilDiff }) {
  const pick = `${PANE} [data-assistant-changes-pick]`;
  const reset = `${PANE} [data-assistant-changes-reset]`;
  const gone = `${PANE} [data-assistant-changes-gone]`;
  const field = `${SHEET} [data-ref-sheet-body] input`;
  const settled = async (p, what) => {
    await p.waitForFunction((sel) => {
      const el = document.querySelector(`${sel} [data-picker-loading]`);
      return !!el && el.hidden;
    }, SHEET, { timeout: 15000 }).catch(() => {});
    const s = await sheet(p);
    assert(s.open && !s.loading, `${what}: the sheet reads ${JSON.stringify(s)}`);
    return s;
  };
  const openSheet = async (p, tap) => {
    if (tap) await p.tap(pick);
    else await p.click(pick);
    await p.waitForSelector(SHEET, { state: "visible", timeout: 10000 });
    return settled(p, "the picker did not open");
  };
  const search = async (p, text, tap) => {
    if (tap) {
      await p.tap(field);
      await p.fill(field, "");
      await p.keyboard.type(text);
    } else {
      await p.fill(field, text);
    }
    await p.waitForFunction((sel) => !document.querySelector(`${sel} [data-picker-loading]`)?.hidden, SHEET, { timeout: 3000 }).catch(() => {});
    return settled(p, `the search for ${text} did not settle`);
  };
  const row = (p, name) => p.locator(`${SHEET} .editor-sheet-row:has(.editor-sheet-name:text-is("${name}")) .editor-sheet-open`).first();
  const closed = async (p, what) => {
    await p.waitForSelector(SHEET, { state: "hidden", timeout: 10000 }).catch(() => {});
    assert(!(await sheet(p)).open, what);
  };
  const backToCards = async (p) => {
    await p.click(`${PANE} [data-assistant-project-back]`);
    await until(p, (w) => !w.open && w.cards, "Back did not return to the cards");
  };

  await run("the owner picks the base in Changes in the ref picker, searched, walked by the keys or typed, card, Changes and an open compare elsewhere follow, each branch keeps its own, a pick gone gives way with a note, the reset brings the suggestion back", async () => {
    const tag = `base${TAG}`;
    const elsewhere = `pb${TAG}`;
    git(repoDir, "tag", tag, "HEAD~6");
    const into = counted("origin/develop");
    const tagged = counted(tag);
    assert(into.commits === 4 && tagged.commits === 6, `git counts ${JSON.stringify({ into, tagged })}`);
    const mp = await mobilePage();
    await mp.goto(`${BASE}/projects/${REPO}/editor?view=compare&pair=suggested`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await mp.waitForFunction(() => document.querySelector('[data-editor-revdiff-name="from"]')?.textContent.trim() === "main", null, { timeout: 15000 });
    await mp.evaluate(() => { window.__noReload = 1; });

    await page.setViewportSize({ width: 1360, height: 900 });
    await openPage(page, `${BASE}/assistants/${owner}`);
    await page.evaluate(() => { window.__noReload = 1; });
    let v = await openChanges(page, REPO);
    assert(v.base.startsWith("from main to Working copy since the split at ") && !(await shown(page, reset)) && !(await shown(page, gone)), `the suggestion reads ${v.base}`);
    let s = await openSheet(page);
    const aside = await page.evaluate(() => {
      const r = document.querySelector("[data-assistant-aside]").getBoundingClientRect();
      return { left: r.left, right: r.right, bottom: r.bottom };
    });
    const names = s.rows.map((r) => r.name);
    assert(s.title === "Compare from" && s.focused && names.includes("origin/develop") && names.includes("develop")
      && s.rows.find((r) => r.name === "feature")?.sub === "current branch" && s.rows[0].active,
    `the picker opens as ${JSON.stringify(s)}`);
    assert(s.panel.right <= aside.right + 1 && s.panel.left >= aside.left - 1 && Math.abs(s.panel.bottom - aside.bottom) <= 2,
      `the sheet stands at ${JSON.stringify(s.panel)} in the aside at ${JSON.stringify(aside)}`);
    s = await search(page, "develop");
    assert(s.rows.length >= 2 && s.rows.every((r) => /develop/.test(r.name)) && !s.rows.some((r) => r.name === "feature"),
      `typing develop lists ${JSON.stringify(s.rows.map((r) => r.name))}`);
    const at = s.rows.findIndex((r) => r.name === "origin/develop");
    await page.keyboard.press("ArrowUp");
    s = await sheet(page);
    assert(s.rows.at(-1).active && s.focused, `ArrowUp from the top did not wrap: ${JSON.stringify(s.rows)}`);
    await page.keyboard.press("ArrowDown");
    for (let i = 0; i < at; i += 1) await page.keyboard.press("ArrowDown");
    s = await sheet(page);
    assert(s.rows[at].active, `the arrows did not reach origin/develop: ${JSON.stringify(s.rows)}`);
    await page.keyboard.press("Enter");
    await closed(page, "the pick left the sheet standing");
    v = await until(page, (w) => w.base.startsWith("from origin/develop picked to Working copy"), "Changes did not follow the pick");
    assert(v.counts.startsWith(`${into.commits} commits, ${into.files} files, `) && v.commits.length === into.commits && await shown(page, reset),
      `the pick reads ${v.counts} with ${v.commits.length} commits`);
    const file = v.files.find((f) => f.mark !== "D").path;
    await unfold(page, file);
    const d = await untilDiff(page, file, (x) => x.drawn || x.note, `the diff of ${file} against the pick was not drawn`);
    assert(d.drawn, `${file} shows ${JSON.stringify(d.note)} against the pick`);
    await mp.waitForFunction(() => document.querySelector('[data-editor-revdiff-name="from"]')?.textContent.trim() === "origin/develop", null, { timeout: 15000 })
      .catch(() => { throw new Error("the phone's open compare did not follow the pick"); });
    await mp.waitForFunction(() => /^\d+ changes/.test(document.querySelector("[data-editor-revdiff-summary]")?.textContent.trim() || ""), null, { timeout: 15000 })
      .catch(() => { throw new Error("the phone's compare answered nothing"); });
    assert(await mp.evaluate(() => window.__noReload === 1), "the phone's compare reloaded");
    await backToCards(page);
    const title = await page.getAttribute(`${PANE} [data-assistant-project="${REPO}"] [data-assistant-project-changes]`, "title");
    assert(title === "Working copy since origin/develop, the picked base", `the card's title reads ${title}`);

    await openChanges(page, REPO);
    await openSheet(page);
    s = await search(page, `nope${TAG}`);
    assert(s.rows.length === 0, `an unknown name lists ${JSON.stringify(s.rows)}`);
    await page.keyboard.press("Enter");
    await page.waitForFunction((t) => document.body.innerText.includes(`"${t}" is not known to this repository.`), `nope${TAG}`, { timeout: 10000 });
    await page.waitForFunction((sel) => document.querySelector(sel)?.disabled === false, field, { timeout: 5000 });
    s = await sheet(page);
    assert(s.open && !s.disabled && (await page.inputValue(field)) === `nope${TAG}`, `the refusal took the sheet: ${JSON.stringify(s)}`);
    assert((await view(page)).base.startsWith("from origin/develop picked"), "a name git does not know moved the base");
    await page.keyboard.press("Escape");
    await closed(page, "Escape left the sheet standing");
    assert((await view(page)).open, "Escape closed more than the sheet");

    await openSheet(page);
    const swap = `swap${TAG}.txt`;
    fs.writeFileSync(path.join(repoDir, swap), "swap\n");
    await until(page, (w) => w.counts.startsWith(`${into.commits} commits, ${into.files + 1} files, `), "Changes did not take the new file under the open sheet");
    assert((await sheet(page)).open, "a swap of Changes took the sheet");
    s = await search(page, tag);
    assert(s.rows[0]?.name === tag, `typing the tag lists ${JSON.stringify(s.rows.map((r) => r.name))}`);
    await page.keyboard.press("Enter");
    await closed(page, "the typed tag left the sheet standing");
    fs.rmSync(path.join(repoDir, swap));
    v = await until(page, (w) => w.base.startsWith(`from ${tag} picked to Working copy`) && w.counts.startsWith(`${tagged.commits} commits, ${tagged.files} files, `), "a typed tag did not become the base");
    assert(v.counts.startsWith(`${tagged.commits} commits, ${tagged.files} files, `), `the typed tag reads ${v.counts}`);

    await openSheet(page);
    await page.click(`${SHEET} [data-ref-sheet-close]`);
    await closed(page, "the close button left the sheet standing");
    await openSheet(page);
    await page.mouse.click(aside.left + 8, 140);
    await closed(page, "a click beside the panel left the sheet standing");

    git(repoDir, "switch", "-q", "-c", elsewhere);
    v = await until(page, (w) => w.base.startsWith("from ") && !w.base.includes("picked"), "another branch kept the pick");
    assert(!(await shown(page, reset)), "another branch offers a reset");
    git(repoDir, "switch", "-q", "feature");
    await until(page, (w) => w.base.startsWith(`from ${tag} picked`), "coming back did not bring the pick back");

    git(repoDir, "tag", "-d", tag);
    await backToCards(page);
    v = await openChanges(page, REPO);
    v = await until(page, (w) => w.base.startsWith("from main to Working copy since the split at "), "a pick git no longer resolves stays the base");
    const note = await page.evaluate((s) => document.querySelector(s)?.textContent.replace(/\s+/g, " ").trim() || "", gone);
    assert(note === `The picked base ${tag} is gone, the suggested base stands.` && await shown(page, reset), `the note reads ${JSON.stringify(note)}`);
    await page.click(reset);
    await until(page, (w) => w.base.startsWith("from main to Working copy since the split at "), "the reset left the base");
    await page.waitForFunction(([r, g]) => !document.querySelector(r) && !document.querySelector(g), [reset, gone], { timeout: 10000 });
    assert(await page.evaluate(() => window.__noReload === 1), "the page reloaded");
    await backToCards(page);
    git(repoDir, "branch", "-q", "-D", elsewhere);
  });

  await run("on a phone the picker stands at the bottom of the aside's sheet inside the width, searched and picked by touch, reset by touch", async () => {
    const mp = await mobilePage();
    const local = counted("develop");
    await openPage(mp, `${BASE}/assistants/${owner}`);
    await mp.tap("[data-assistant-watching-button]");
    await mp.waitForSelector(`#assistant-aside.show [data-assistant-project="${REPO}"] [data-assistant-project-changes]`, { state: "visible", timeout: 10000 });
    await mp.tap(`${PANE} [data-assistant-project="${REPO}"] [data-assistant-project-changes]`);
    await until(mp, (w) => w.open && w.changes, "the phone's sheet did not open Changes");
    const box = await mp.evaluate((s) => {
      const r = document.querySelector(s).getBoundingClientRect();
      return { right: r.right, height: r.height, width: window.innerWidth, viewport: window.innerHeight };
    }, pick);
    assert(box.right <= box.width && box.height >= 28, `the picker stands at ${JSON.stringify(box)}`);
    let s = await openSheet(mp, true);
    assert(!s.focused && s.panel.left >= 0 && s.panel.right <= box.width && Math.abs(s.panel.bottom - box.viewport) <= 2 && s.panel.top > 0
      && s.rows.length > 2 && s.rows.every((r) => r.right <= box.width && r.height >= 28),
    `the phone's picker reads ${JSON.stringify({ ...s, rows: s.rows.length })}`);
    assert(await mp.evaluate((sel) => document.querySelector("#assistant-aside.show")?.contains(document.querySelector(sel)), SHEET), "the picker does not stand in the aside's sheet");
    s = await search(mp, "devel", true);
    assert(s.rows.some((r) => r.name === "develop") && s.rows.every((r) => /devel/.test(r.name)), `typing on the phone lists ${JSON.stringify(s.rows.map((r) => r.name))}`);
    await sleep(400);
    await row(mp, "develop").tap();
    await closed(mp, "the phone's pick left the sheet standing");
    const v = await until(mp, (w) => w.base.startsWith("from develop picked to Working copy"), "the phone's tap did not pick develop");
    assert(v.counts.startsWith(`${local.commits} commits, ${local.files} files, `), `the phone's pick reads ${v.counts}`);
    assert(await shown(mp, "#assistant-aside.show"), "the pick closed the aside's sheet");
    await openSheet(mp, true);
    await mp.tap(`${SHEET} [data-ref-sheet-close]`);
    await closed(mp, "the phone's close button left the picker standing");
    await mp.tap(reset);
    await until(mp, (w) => w.base.startsWith("from main to Working copy since the split at "), "the phone's reset left the base");
    await mp.tap(`${PANE} [data-assistant-project-back]`);
    await until(mp, (w) => !w.open && w.cards, "Back did not return to the phone's cards");
  });

  await run("a guest sees the picked base in Changes and nothing to change it", async () => {
    const posted = await page.evaluate(async (repo) => (await fetch(`/projects/${repo}/editor/git/base`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
      body: JSON.stringify({ branch: "feature", base: "origin/develop" }),
    })).status, REPO);
    assert(posted === 200, `the owner's pick answered ${posted}`);
    const gp = guest.page;
    await openPage(gp, `${BASE}${guestBase}/assistants/${owner}`);
    const v = await openChanges(gp, REPO);
    assert(v.base.startsWith("from origin/develop picked to Working copy") && v.controls === 0 && !(await shown(gp, pick)) && !(await shown(gp, reset)),
      `the guest's Changes read ${v.base} with ${v.controls} controls`);
    const tried = await gp.evaluate(async (url) => (await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ base: "main" }) })).status,
      `${guestBase}/projects/${REPO}/editor/git/base`);
    assert(tried === 404 || tried === 403, `a guest's pick answered ${tried}`);
    await gp.click(`${PANE} [data-assistant-project-back]`);
    const cleared = await page.evaluate(async (repo) => (await fetch(`/projects/${repo}/editor/git/base`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
      body: JSON.stringify({ base: "" }),
    })).status, REPO);
    assert(cleared === 200, `the owner's reset answered ${cleared}`);
  });
};
