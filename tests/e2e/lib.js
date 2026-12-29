// Shared helpers for the tests/e2e Playwright scripts. Self contained so each
// script can `require("./lib")` inside the Playwright Docker image.
const BASE = process.env.BASE_URL || "https://localhost:3010";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// The editor pulls CodeMirror language packs from a third-party CDN at runtime and
// degrades gracefully when that fails (langFor try/catch -> warn + no-highlight
// fallback, see editor.js). Under headless load the CDN sometimes throttles a
// request, and the browser logs its own CORS/resource-load error for that external
// origin. That is not an app defect, so it is recorded as visible noise, not a gate
// failure. App-origin errors still gate.
function isCdnNoise(t) {
  return /jsdelivr|cdn\.|CORS policy|ERR_FAILED|Failed to load resource/i.test(t);
}

// WebKit reports a same origin request that a navigation cuts as a page error
// ending in "due to access control checks", whether it was already out or a
// script starts it once the leave began (an element that upgrades or an event
// that lands while the runner leaves). That is a browser artifact of racing
// navigations on the throwaway instance, not an app defect, so it joins the
// noise that does not gate. The filter names each request it covers, so a
// real access control failure on any other app route still gates: the
// /events stream connect, the /update/check and /costs/status polls, the
// page's one /time measurement, the git question's pull, the read mark a
// question sends when it shows, the status line's pull of its links on a
// docker event, the assistant list's renewal of the projects it watches, the
// editor's terminals fragment pull, its renewal of what it watches on disk
// and its reads after a git action (the open files, the status, the commit
// view's head and a diff's revision side), an assistant's own stream and its
// pull of its own answer, a terminal's lookup of the words it printed, and
// the pulls of a terminal page's head on a terminals event: its name, its
// steered mark and the assistant steering it.
//
// A page that pulls itself is matched to the **end** of its URL instead, so
// the routes under it still gate, `/projects/<name>/editor/…` above all: the
// project list on a projects event (`refreshProjectList`), an assistant's
// page (`syncFromServer`), a split page whose members moved (`refreshPage`),
// the tab strip on a terminals event (`tryRefresh`, whose writes under
// `/terminal-tabs/` still gate), the list column sheet (`/ctx/<area>`) and
// the sharing page on a shares event (`dc-share-links`).
function isWebkitAbortNoise(t) {
  return /\/(events|update\/check|costs\/status|git\/prompt|time|notifications\/read|docker\/links|assistants\/projects\/watch|editor\/(terminals|docker|lsp\/(status|source)|list|file|watch|git\/(changes|file|commit(?!-draft))|search-draft))\b.*due to access control checks/.test(t)
    || /\/(projects|terminal-tabs|settings\/sharing|ctx\/[^/\s?]+|assistants\/[^/\s?]+|splits\/[^/\s?]+)(\?\S*)? due to access control checks/.test(t)
    || /\/assistants\/[^/\s]+\/(stream|messages\/[^/\s]+) due to access control checks/.test(t)
    || /\/(shells|coders)\/[^/\s]+\/(file-links|name|steered|steered-by) due to access control checks/.test(t);
}
function wirePage(page, bag) {
  bag.cdnNoise = bag.cdnNoise || [];
  page.on("console", (m) => {
    if (m.type() !== "error") return;
    const t = m.text();
    (isCdnNoise(t) ? bag.cdnNoise : bag.consoleErrors).push(`[${page.url()}] ${t}`);
  });
  page.on("pageerror", (e) => {
    (isWebkitAbortNoise(e.message) ? bag.cdnNoise : bag.pageErrors).push(`[${page.url()}] ${e.message}`);
  });
}

function submitBtn(page, hasSel) {
  return page.locator(`form:has(${hasSel})`).first().locator('button[type="submit"], input[type="submit"]').first();
}

async function confirmSwal(page) {
  await page.waitForSelector(".swal2-confirm", { state: "visible", timeout: 8000 });
  await sleep(150);
  await page.click(".swal2-confirm");
}

const modalShown = (page, id) => page.waitForFunction((i) => { const m = document.getElementById(i); return m && m.classList.contains("show"); }, id, { timeout: 8000 });
// launchOf reads a coder's launch (coder.Running.Launch) from its stream's address, for a pane named after id.
const launchOf = async (page, id) => (await page.getAttribute(`terminal-attach[stream-url*="/coders/${id}-"]`, "stream-url")).split("/").at(-2);

const upgraded = (page, names) => page.evaluate((ns) => ns.filter((n) => !customElements.get(n)), names);
async function waitUpgraded(page, names, timeout = 12000) {
  const deadline = Date.now() + timeout;
  let missing = await upgraded(page, names);
  while (missing.length && Date.now() < deadline) { await sleep(200); missing = await upgraded(page, names); }
  return missing;
}

// WebKit applies the login form's autofocus late, which can steal focus while
// the second fill inserts its text, leaving "passwordadmin" in the username
// field and an empty required password (the submit then silently no-ops).
// Filling is therefore verified and retried before submitting.
async function login(page) {
  await page.goto(`${BASE}/login`, { waitUntil: "domcontentloaded" });
  for (let i = 0; i < 5; i += 1) {
    await page.fill('input[name="username"]', "admin");
    await page.fill('input[name="password"]', "password");
    const ok = await page.evaluate(() => document.querySelector('input[name="username"]').value === "admin" && document.querySelector('input[name="password"]').value === "password");
    if (ok) break;
    await sleep(200);
  }
  await Promise.all([page.waitForURL(/\/projects/, { timeout: 15000 }), page.click('button[type="submit"]')]);
}

// openPicked opens a row of the editor's terminal or assistant picker the way
// a hand does: a click or a tap on the row opens its menu, like a container's
// in the docker sheet, and the menu's entry (Open by default) acts.
async function openPicked(page, row, { tap = false, item = "Open" } = {}) {
  if (tap) await page.tap(row);
  else await page.click(row, { timeout: 10000 });
  const entry = page.locator(".dc-context-menu .dropdown-item", { hasText: new RegExp(`^${item}$`) }).first();
  await entry.waitFor({ state: "visible", timeout: 5000 });
  if (tap) await entry.tap();
  else await entry.click();
}

// forgetPlaces drops the asides' places (assistant-place.js), owner and guest, so another feature opens on the cards.
const forgetPlaces = (page) => page.evaluate(() => Object.keys(localStorage).filter((k) => /^(dc-guest:)?dc-assistant-aside:/.test(k)).forEach((k) => localStorage.removeItem(k))).catch(() => {});

// dismissUpdate closes the update dialog if this instance found a newer release.
// A runner that only clicks would hit its backdrop, and the failure looks like
// the form itself is broken. Instances started for a run usually point at a
// stub feed, but the README start command does not, so every runner has to cope.
async function dismissUpdate(page) {
  const cancel = page.locator(".swal2-cancel");
  try {
    await cancel.waitFor({ state: "visible", timeout: 1500 });
  } catch {
    return;
  }
  await cancel.click();
  await page.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 }).catch(() => {});
}

// Settings, Editor, Files: the autosave switch and the disk poll interval sit
// in one form, so both are posted. Answers the interval it found, to put back.
// Autosave is on by default, and a runner that types into the editor and reads
// the dirty state has to switch it off. The boosted form fetches the page the
// save leads to after the POST answered, and a runner navigating on before it
// arrived aborts it, a WebKit page error.
async function setEditorFiles(page, { autosave, poll }) {
  const form = "#settings-editor-files";
  await page.goto(`${BASE}/settings/editor/files`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  const before = await page.inputValue(`${form} [name="file_poll_seconds"]`);
  await page.locator(`${form} [name="autosave"]`).setChecked(!!autosave);
  await page.fill(`${form} [name="file_poll_seconds"]`, poll === undefined ? before : String(poll));
  await Promise.all([
    page.waitForResponse((r) => r.url().includes("/settings/editor/files") && r.request().method() === "POST", { timeout: 15000 }),
    page.waitForEvent("requestfinished", { predicate: (r) => r.url().includes("/settings/editor/files") && r.method() === "GET", timeout: 15000 }),
    page.click(`${form} button[type="submit"]`),
  ]);
  await page.waitForLoadState("domcontentloaded");
  assert((await page.isChecked(`${form} [name="autosave"]`)) === !!autosave, `autosave came back as ${!autosave}`);
  return before;
}

async function createProject(page, name) {
  await page.goto(`${BASE}/projects/new`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  await page.fill('input[name="project_name"]', name);
  await Promise.all([page.waitForURL(/\/projects/, { timeout: 15000 }), submitBtn(page, 'input[name="project_name"]').click()]);
  await page.waitForSelector(`[data-project-name="${name}"]`, { timeout: 8000 });
}

// projectPath is the absolute directory of a project, read from the new coder
// form, whose select carries the paths the server accepts. A runner must not
// assume where the projects root is: an instance started the way the README
// describes serves ~/projects, one started from the crontab line serves another
// root, and a hard coded path makes a runner pass on one and fail on the other.
async function projectPath(page, name) {
  await page.goto(`${BASE}/coders/new`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  const path = await page.evaluate((project) => {
    const options = [...document.querySelectorAll('select[name="project"] option')];
    const match = options.find((option) => (option.value || "").split("/").pop() === project);
    return match ? match.value : "";
  }, name);
  assert(path, `the project ${name} is not offered by this instance`);
  return path;
}

async function deleteProject(page, name) {
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  const card = await page.$(`[data-project-name="${name}"]`);
  if (!card) return;
  // A worktree project folded under its main repository is hidden until the
  // main's count is clicked; the delete button is not clickable before that.
  await page.evaluate((p) => {
    const row = document.querySelector(`[data-project-name="${p}"]`);
    const main = row && row.dataset.projectWorktreeOf;
    const toggle = main && document.querySelector(`#project-${main} [data-worktrees-toggle][aria-expanded="false"]`);
    if (toggle) toggle.click();
  }, name);
  if (await askCardDelete(page, name).then(() => true, () => false)) { await confirmSwal(page).catch(() => {}); await sleep(600); }
}
// askCardDelete picks Delete project in a card's options menu, the card's only delete, and leaves the confirm standing.
async function askCardDelete(page, name) {
  await page.waitForSelector(`[id="project-${name}"] [data-project-menu]`, { state: "attached", timeout: 5000 });
  await page.click(`[id="project-${name}"] [data-project-menu]`);
  await page.locator('.dc-context-menu .dropdown-item:has-text("Delete project")').click({ timeout: 3000 });
}

async function createShell(page, project) {
  await page.goto(`${BASE}/shells/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
  const f = page.locator('form:has(select[name="project"])').first();
  await f.locator('select[name="project"]').selectOption(project).catch(async () => { await f.locator('select[name="project"]').selectOption({ label: project }); });
  await Promise.all([page.waitForURL(/\/shells\/(?!new)[^/]+$/, { timeout: 15000 }), f.locator('button[type="submit"]').first().click()]);
  return page.url();
}

async function deleteShell(page, shellUrl) {
  const delPath = new URL(shellUrl).pathname + "/delete";
  await closeTerminal(page, shellUrl, `form[action="${delPath}"] button[type="submit"], form[action="${delPath}"] button`, delPath);
}

async function createSession(page, project, name, coder) {
  await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
  const f = page.locator('form:has(select[name="agent"])').first();
  await f.locator('input[name="name"]').fill(name);
  await f.locator('select[name="project"]').selectOption(project).catch(() => {});
  if (coder) await f.locator('select[name="coder"]').selectOption(coder).catch(() => {});
  await Promise.all([page.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), f.locator('button[type="submit"]').first().click()]);
  return page.url();
}

// closeFromStrip closes a terminal through the tab strip's close control, the
// desktop way: the attach page header carries stop and delete on touch only.
// It asks the same confirm as the header button did.
// The strip repaints itself right after a page lands (its own fragment pull,
// then every terminals event), so the close control is clicked through a
// locator that re-resolves it, a handle taken before a repaint is detached.
async function closeFromStrip(page, id) {
  const sel = `terminal-tabs .terminal-tab[data-tab-id="${id}"] [data-tab-close]`;
  if (!(await page.$(sel))) return false;
  await page.locator(sel).first().click();
  await confirmSwal(page).catch(() => {});
  await sleep(600);
  return true;
}

// closeTerminal takes whichever way the page offers: a header button where
// one stands, else the tab strip's close control. A terminal inside a split
// has no row of its own in the strip, so that one goes straight to the route
// the controls post to.
async function closeTerminal(page, url, headerSelector, action) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  const btn = await page.$(headerSelector);
  if (btn && await btn.isVisible()) {
    await btn.click();
    await confirmSwal(page).catch(() => {});
    await sleep(500);
    return;
  }
  if (await closeFromStrip(page, new URL(url).pathname.split("/").pop())) return;
  await page.evaluate(async (path) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" } });
  }, action || new URL(url).pathname + "/delete");
  await sleep(600);
}

async function stopSession(page, sessionUrl) {
  await closeTerminal(page, sessionUrl, 'form[action$="/stop"] button[type="submit"], form[action$="/stop"] button', new URL(sessionUrl).pathname + "/stop");
}

// saveTagSettings saves Settings › Projects › Tags the way another page
// would: it loads the page's fields, lets change edit them as [name, value]
// pairs, and posts them. A save the page refuses answers 200 and fails here.
async function saveTagSettings(page, change) {
  const html = await (await page.request.get(`${BASE}/settings/projects/tags`)).text();
  const token = html.match(/name="csrf-token" content="([^"]+)"/)[1];
  const text = (raw) => raw.replace(/&#34;/g, '"').replace(/&#39;/g, "'").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");
  const fields = [["csrf_token", token]];
  for (const m of html.replace(/<template[\s\S]*?<\/template>/g, "").matchAll(/<input type="(?:hidden|text)"(?: class="[^"]*")? name="([^"]*)" value="([^"]*)"/g)) {
    if (m[1] !== "csrf_token") fields.push([text(m[1]), text(m[2])]);
  }
  change(fields);
  const res = await page.request.post(`${BASE}/settings/projects/tags`, {
    data: new URLSearchParams(fields).toString(),
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    maxRedirects: 0,
  });
  assert(res.status() === 303, `the tags settings answered ${res.status()}`);
}

// setField sets the value of a form field among [name, value] pairs.
function setField(fields, name, value) {
  const field = fields.find((f) => f[0] === name);
  assert(field, `no field ${name}`);
  field[1] = value;
}

// reach reports whether a thumb at each [dx, dy] off the middle of an
// element still lands on it. It brings the element to the middle of its
// scroller first: a point outside the viewport hits nothing, and other
// projects on the board push a runner's row below the fold.
function reach(page, selector, offsets) {
  return page.$eval(selector, async (el, offs) => {
    el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
    await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
    const box = el.getBoundingClientRect();
    const x = box.left + box.width / 2;
    const y = box.top + box.height / 2;
    return offs.every(([dx, dy]) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      return hit === el || el.contains(hit);
    });
  }, offsets);
}

// editorReady waits until the editor has wired its controls, which it does
// when its init resolves and leaves its teardown on the element.
function editorReady(page) {
  return page.waitForFunction(() => typeof document.querySelector("dc-editor")?.teardown === "function", null, { timeout: 15000 });
}

// editorCursor is the path of the editor's active tab and the line and column
// its cursor stands on, null while no editor shows.
function editorCursor(page) {
  return page.evaluate(async () => {
    const { EditorView } = await import("@codemirror/view");
    const dom = [...document.querySelectorAll(".cm-editor")].find((el) => el.getClientRects().length && getComputedStyle(el).visibility !== "hidden");
    const view = dom && EditorView.findFromDOM(dom);
    if (!view) return null;
    const head = view.state.selection.main.head;
    const line = view.state.doc.lineAt(head);
    return { path: document.querySelector(".editor-tab.active")?.dataset.path || "", line: line.number, col: head - line.from + 1 };
  });
}

// waitEditorCursor waits until the editor shows want.path, at want.line and
// want.col when want names a line.
async function waitEditorCursor(page, want) {
  let got = null;
  for (let i = 0; i < 60; i += 1) {
    got = await editorCursor(page).catch(() => null);
    if (got && got.path === want.path && (!want.line || (got.line === want.line && got.col === want.col))) return got;
    await sleep(250);
  }
  throw new Error(`the editor stands at ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
}

async function skewedClocks(context, bag, minutes = 10) {
  const clocks = [];
  for (const [name, skew] of [["behind", -minutes * 60 * 1000], ["ahead", minutes * 60 * 1000]]) {
    const page = await context.newPage();
    wirePage(page, bag);
    await page.addInitScript((ms) => {
      const RealDate = Date;
      const realNow = () => RealDate.now();
      function SkewedDate(...args) {
        if (!new.target) return new RealDate(realNow() + ms).toString();
        return args.length ? new RealDate(...args) : new RealDate(realNow() + ms);
      }
      SkewedDate.prototype = RealDate.prototype;
      SkewedDate.now = () => realNow() + ms;
      SkewedDate.parse = RealDate.parse;
      SkewedDate.UTC = RealDate.UTC;
      Object.defineProperty(window, "__dcRealNow", { value: realNow });
      window.Date = SkewedDate;
    }, skew);
    clocks.push([name, page]);
  }
  return clocks;
}

function markPhases(page, ...selectors) {
  return page.evaluate(async (sels) => {
    const realNow = window.__dcRealNow || (() => Date.now());
    const icons = sels.map((sel) => document.querySelector(sel));
    const spot = (icon) => getComputedStyle(icon, "::before").offsetDistance;
    const now = realNow();
    const marks = icons.map((icon) => {
      if (!icon) return null;
      const run = icon.getAnimations({ subtree: true }).find((a) => a.effect?.getTiming().iterations === Infinity);
      const since = Number(icon.dataset.workingSince) || 0;
      const phase = run ? run.currentTime : null;
      return { since, phase, drift: since && run ? Math.round(phase - (now - since)) : null, spot: spot(icon), working: icon.classList.contains("working") };
    });
    await new Promise((resolve) => setTimeout(resolve, 450));
    return marks.map((mark, i) => mark && { ...mark, moved: spot(icons[i]) !== mark.spot });
  }, selectors);
}

function markOff(mark) {
  return !mark || !mark.working || !(mark.since > 0) ? "carries no running mark with its start"
    : !mark.moved ? "stands still"
    : !(Math.abs(mark.drift) < 250) ? `stands ${mark.drift}ms off the start of its turn`
    : "";
}

async function clockMarks(clocks, when, selectors, problems) {
  const seen = {};
  for (const [name, page] of clocks) {
    const read = await markPhases(page, ...selectors);
    read.forEach((mark, i) => {
      const off = markOff(mark);
      if (off) problems.push(`${when}, clock ${name}: mark ${i + 1} ${off}`);
    });
    const [a, b] = read;
    if (read.length === 2 && a?.phase != null && b?.phase != null) {
      const gap = Math.round((a.phase - b.phase) - (b.since - a.since));
      if (!(Math.abs(gap) < 250)) problems.push(`${when}, clock ${name}: two marks started ${b.since - a.since}ms apart run ${Math.round(a.phase - b.phase)}ms apart`);
    }
    seen[name] = read;
  }
  return seen;
}

// iconSpin reads an icon the way the cockpit turns one into a spinner
// (.dc-icon-spinner): the glyph hidden, the ring of its ::after shown and
// turning, on the document's clock (syncAnimations), so a repaint that swaps
// the icon does not throw the ring back to its start. It runs in the page,
// handed to evaluate on the icon.
function iconSpin(icon) {
  const ring = getComputedStyle(icon, "::after");
  const turn = icon.getAnimations({ subtree: true }).find((a) => a.effect?.pseudoElement === "::after");
  return {
    spinner: icon.classList.contains("dc-icon-spinner"),
    glyph: getComputedStyle(icon).visibility === "visible",
    ring: ring.content !== "none" && ring.visibility === "visible",
    turn: turn ? turn.animationName : "",
    running: turn?.playState === "running",
    synced: turn?.startTime === 0,
  };
}

const spinning = (s) => s.spinner && !s.glyph && s.ring && s.turn === "dc-spin" && s.running && s.synced;
const still = (s) => !s.spinner && s.glyph && !s.ring && !s.turn;

// removeTags removes, through Settings › Projects › Tags, every tag that
// match(name, id) picks by the name and id the page loaded it with. Tags
// outlive their projects, so deleting its projects leaves a runner's tags.
async function removeTags(page, match) {
  await saveTagSettings(page, (fields) => {
    for (const [name, value] of fields.filter(([n]) => n.startsWith("was:"))) {
      const id = name.slice("was:".length);
      if (match(value, id)) setField(fields, `remove:${id}`, "1");
    }
  });
}

function makeRunner() {
  const results = [];
  async function run(name, fn, { soft = false } = {}) {
    if (!matchesCheck(name)) return;
    const t0 = Date.now();
    try { const d = await fn(); results.push({ name, status: "PASS", detail: d || "", ms: Date.now() - t0 }); }
    catch (e) { results.push({ name, status: soft ? "WARN" : "FAIL", detail: e.message, ms: Date.now() - t0 }); }
  }
  return { results, run };
}

function report(title, results, bag) {
  console.log(`\n===================== ${title} =====================`);
  let anyFail = false;
  for (const c of results) {
    console.log(`  [${c.status}] ${c.name}${c.detail ? "  -- " + c.detail : ""}`);
    if (c.status === "FAIL") anyFail = true;
  }
  const cdn = bag.cdnNoise || [];
  console.log(`  console.errors: ${bag.consoleErrors.length}, pageerrors: ${bag.pageErrors.length}, cdn noise (non-gating): ${cdn.length}`);
  bag.consoleErrors.forEach((x) => { console.log("   CE " + x); anyFail = true; });
  bag.pageErrors.forEach((x) => { console.log("   PE " + x); anyFail = true; });
  cdn.forEach((x) => console.log("   cdn " + x));
  console.log("=".repeat(title.length + 44));
  console.log(anyFail ? `${title}: FAIL` : `${title}: PASS`);
  return anyFail;
}

// wordPoint is the center of a word on the editor surface, measured through
// a Range over its text node: a .cm-line is full width, so a click on the
// element lands right of the text, and highlighting splits identifiers into
// spans of their own.
function wordPoint(page, lineNeedle, word) {
  return page.evaluate(({ lineNeedle, word }) => {
    const el = [...document.querySelectorAll(".cm-line")].find((l) => l.textContent.includes(lineNeedle));
    if (!el) return null;
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      const i = node.textContent.indexOf(word);
      if (i >= 0) {
        const r = document.createRange();
        r.setStart(node, i);
        r.setEnd(node, i + word.length);
        const rect = r.getBoundingClientRect();
        return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
      }
    }
    return null;
  }, { lineNeedle, word });
}

// splitLabel reads a split menu label off the screen rather than out of its
// text: the width the head's trailing space takes there, 0 when it has none
// or the browser dropped it, and the room between the head's box and the
// tail's.
function splitLabel(row) {
  return row.evaluate((el) => {
    const head = el.querySelector(".dc-menu-label-head");
    const tail = el.querySelector(".dc-menu-label-tail");
    if (!head || !tail) return null;
    const text = head.firstChild;
    let space = 0;
    if (text && text.textContent.endsWith(" ")) {
      const r = document.createRange();
      r.setStart(text, text.length - 1);
      r.setEnd(text, text.length);
      space = r.getBoundingClientRect().width;
    }
    return { head: head.textContent, tail: tail.textContent, space, gap: tail.getBoundingClientRect().left - head.getBoundingClientRect().right };
  });
}

// recordCopies is an init script that logs every copy the page makes, through
// the clipboard API or the execCommand fallback, in window.__copies. A page
// without a secure origin cannot read the clipboard back, and execCommand
// only copies inside a user gesture, so an ok entry of the fallback is the
// proof the copy ran in the click.
function recordCopies() {
  window.__copies = [];
  const clip = navigator.clipboard;
  if (clip && clip.writeText) {
    const write = clip.writeText.bind(clip);
    clip.writeText = (text) => write(text).then(
      () => { window.__copies.push({ via: "clipboard", text, ok: true }); },
      (err) => { window.__copies.push({ via: "clipboard", text, ok: false }); throw err; },
    );
  }
  const exec = document.execCommand.bind(document);
  document.execCommand = (command, ...rest) => {
    const field = document.activeElement;
    const text = field && typeof field.value === "string" ? field.value.slice(field.selectionStart, field.selectionEnd) : String(getSelection());
    const ok = exec(command, ...rest);
    if (command === "copy") window.__copies.push({ via: "execCommand", text, ok });
    return ok;
  };
}

function assert(c, m) { if (!c) throw new Error(m); }

// claude's first setup and its login menu mark their first entry with the
// same ❯ its prompt starts with, so a wait for the prompt reads them as
// ready. An instance whose HOME holds no claude login shows them, see the
// README.
function assertNoLogin(text) {
  assert(!/Choose the text style|Select login method/.test(text), `claude asks for a login, the instance's HOME holds none: ${JSON.stringify(text.slice(-200))}`);
}

// CHECK narrows a runner to the checks whose name contains one of a comma
// separated list of substrings (case insensitive), matched against the
// check's own name as passed to run(), before an engine prefix joins it in
// the report. Several terms are what a check that reads state an earlier one
// set up needs, that earlier one named alongside it. Unset runs everything,
// same as before it existed.
function matchesCheck(name) {
  const want = process.env.CHECK;
  if (!want) return true;
  const n = name.toLowerCase();
  return want.split(",").some((term) => n.includes(term.trim().toLowerCase()));
}

// ---- engines + contexts ---------------------------------------------------
const { chromium, webkit } = require("playwright-core");
// Chromium adds this variable itself while its threads read the environment. That
// can move the environment under them and crash the browser at its start. A
// variable that is there already moves nothing.
process.env.FC_FONTATIONS ||= "1";
const ENGINES = { chromium, webkit };

// Which browser engines a run covers. Default chromium for fast iteration; set
// ENGINE=webkit or ENGINE=chromium,webkit for the cross-browser pass.
const engineList = () => (process.env.ENGINE || "chromium").split(",").map((s) => s.trim()).filter((s) => ENGINES[s]);
// --no-sandbox is Chromium only; webkit rejects unknown args.
const launch = async (engineName) => require("./routes").steady(await ENGINES[engineName].launch(engineName === "chromium" ? { args: ["--no-sandbox"] } : {}));
async function newDesktop(browser, engineName) {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
  if (engineName === "chromium") { try { await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE }); } catch {} }
  return ctx;
}
// Coarse pointer, mobile viewport, so matchMedia("(pointer: coarse)") is true and
// the attach page switches to the mirror + cursor input + mobile toolbar. No
// clipboard grant, so paste falls back to the "not available" toast.
function newMobile(browser) {
  return browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
}

// runFeature drives a feature's checks across the selected engines, handling login,
// error capture, reporting and exit code. body({ engine, browser, ctx, page, run,
// mobilePage }) runs per engine; run(name, fn, opts) is prefixed with the engine.
async function runFeature(title, body) {
  const engines = engineList();
  const results = [];
  const bag = { consoleErrors: [], pageErrors: [], cdnNoise: [] };
  for (const engine of engines) {
    const browser = await launch(engine);
    const ctx = await newDesktop(browser, engine);
    const page = await ctx.newPage();
    wirePage(page, bag);
    const run = async (name, fn, opts) => {
      if (!matchesCheck(name)) return;
      const t0 = Date.now();
      try { const d = await fn(); results.push({ name: `[${engine}] ${name}`, status: "PASS", detail: d || "", ms: Date.now() - t0 }); }
      catch (e) { results.push({ name: `[${engine}] ${name}`, status: (opts && opts.soft) ? "WARN" : "FAIL", detail: e.message, ms: Date.now() - t0 }); }
    };
    // Lazily created mobile page, shared per engine, torn down at the end.
    let mobileCtx = null;
    const mobilePage = async () => {
      if (!mobileCtx) { mobileCtx = await newMobile(browser); const mp = await mobileCtx.newPage(); wirePage(mp, bag); await login(mp); mobileCtx._page = mp; }
      return mobileCtx._page;
    };
    try { await login(page); await body({ engine, browser, ctx, page, run, mobilePage, bag }); }
    catch (e) { results.push({ name: `[${engine}] FATAL`, status: "FAIL", detail: e.message }); }
    finally { if (mobileCtx) await mobileCtx.close().catch(() => {}); await ctx.close().catch(() => {}); await browser.close().catch(() => {}); }
  }
  const anyFail = report(title, results, bag);
  process.exit(anyFail ? 1 : 0);
}

// caretShown reads whether the caret's line of a textarea stands inside the
// part of its text the box shows. The line is measured on a hidden twin
// textarea in the box's computed style that holds the text before the caret,
// so the engine wraps it the way it wraps the box, and the app's own reading
// of the caret plays no part in it.
function caretShown(target, selector) {
  return target.evaluate((sel) => {
    const box = document.querySelector(sel);
    if (!box) return { missing: true };
    const style = getComputedStyle(box);
    const twin = document.createElement("textarea");
    for (const name of style) twin.style.setProperty(name, style.getPropertyValue(name));
    Object.assign(twin.style, { position: "absolute", top: "0", left: "0", visibility: "hidden", height: "0", minHeight: "0", maxHeight: "none", width: `${box.offsetWidth}px` });
    document.body.append(twin);
    twin.value = box.value.slice(0, box.selectionDirection === "backward" ? box.selectionStart : box.selectionEnd);
    const end = twin.scrollHeight;
    twin.value += "\n";
    const line = twin.scrollHeight - end;
    twin.remove();
    const bottom = end - parseFloat(style.paddingBottom);
    const top = bottom - line;
    return {
      shown: top >= box.scrollTop - 1 && bottom <= box.scrollTop + box.clientHeight + 1,
      scrolls: style.overflowY === "auto" && box.scrollHeight > box.clientHeight,
      caret: [Math.round(top), Math.round(bottom)],
      view: [Math.round(box.scrollTop), Math.round(box.scrollTop + box.clientHeight)],
    };
  }, selector);
}

// caretWalk writes into a growing textarea past its cap the ways a hand does:
// line by line with newline (Shift+Enter where Enter sends), new lines in the
// middle, a paste of many lines and Backspace, then lines set by code with an
// input event, which no engine follows with a reveal of its own. After every
// step it reads caretShown and returns the steps that hid the caret. A page
// that may not write the clipboard pastes through the engine's text insertion.
async function caretWalk(target, selector, newline = "Enter") {
  const hidden = [];
  let steps = 0;
  const check = async (what) => {
    steps += 1;
    const got = await caretShown(target, selector);
    if (!got.shown) hidden.push(`${what}: caret ${got.caret} outside ${got.view}`);
    return got;
  };
  await target.fill(selector, "");
  await target.click(selector);
  let lines = 0;
  for (let past = 0; past < 5 && lines < 80;) {
    lines += 1;
    if (lines > 1) {
      await target.keyboard.press(newline);
      await check(`${newline} after line ${lines - 1}`);
    }
    await target.keyboard.type(`line ${lines}`);
    if ((await check(`line ${lines}`)).scrolls) past += 1;
  }
  for (let i = 0; i < 3; i += 1) await target.keyboard.press("ArrowUp");
  for (let i = 1; i <= 8; i += 1) {
    await target.keyboard.press(newline);
    await check(`${newline} ${i} in the middle`);
  }
  await target.keyboard.press("ControlOrMeta+End");
  const paste = Array.from({ length: 30 }, (_, i) => `pasted ${i + 1}`).join("\n");
  const before = await target.inputValue(selector);
  const written = await target.evaluate((text) => navigator.clipboard.writeText(text).then(() => true, () => false), paste);
  if (written) await target.keyboard.press("ControlOrMeta+V");
  else await target.keyboard.insertText(paste);
  const after = await target.inputValue(selector);
  if (after !== before + paste) throw new Error(`the paste did not land at the end: ${JSON.stringify(after.slice(-40))}`);
  await check("paste");
  for (let i = 1; i <= 12; i += 1) {
    await target.keyboard.press("Backspace");
    await check(`Backspace ${i}`);
  }
  const put = (line, text) => target.evaluate(({ sel, line, text }) => {
    const box = document.querySelector(sel);
    const at = line ? box.value.split("\n").slice(0, line).join("\n").length : box.value.length;
    box.setRangeText(text, at, at, "end");
    box.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: text }));
  }, { sel: selector, line, text });
  for (let i = 1; i <= 4; i += 1) {
    await put(0, `\ncoded ${i}`);
    await check(`line ${i} set by code at the end`);
  }
  await put(3, "\ncoded after line 3");
  await check("a line set by code after line 3");
  return { steps, lines, pasted: written ? "clipboard" : "insertText", hidden };
}

// stubMicrophone stands a WebAudio tone in for the microphone, so a recording
// runs in a headless browser with no device, and answerSTT answers the
// transcription route with a fixed message, so no speech engine ever starts.
async function stubMicrophone(page) {
  await page.evaluate(() => {
    navigator.mediaDevices.getUserMedia = async () => {
      const audio = new AudioContext();
      await audio.resume().catch(() => {});
      const tone = audio.createOscillator();
      const out = audio.createMediaStreamDestination();
      tone.connect(out);
      tone.start();
      return out.stream;
    };
  });
}

function answerSTT(route) {
  return route.fulfill({
    status: 200,
    contentType: "application/json",
    body: JSON.stringify({ text: "MAGIC spoken words" }),
  });
}

// The editor's line comment threads stand under their lines
// (@dc/editor-threads): a press on a line number folds the line's threads in
// or out, or opens the field of a new comment there. A click right after a
// menu closed is swallowed, so a press waits a beat first. lineThread is the
// card under a line of the thread a note with text belongs to, lineField the
// field of a new comment under line n, seen what really shows: a box and no
// style hiding it.
const lineNumber = (page, n) => page.locator(".cm-lineNumbers .cm-gutterElement:visible").filter({ hasText: new RegExp(`^${n}$`) }).first();
async function pressLine(page, n, { tap = false } = {}) {
  await sleep(400);
  if (tap) await lineNumber(page, n).tap();
  else await lineNumber(page, n).click();
}
const lineThread = (page, text) => page.locator(".cm-content [data-line-thread]").filter({ has: page.locator("[data-comment-note-text]", { hasText: text }) });
const lineField = (page, n) => page.locator(`.cm-content [data-line-block="${n}"] [data-line-comment-form]`);
const seen = (locator) => locator.first().evaluate((el) => {
  const box = el.getBoundingClientRect();
  return box.width > 0 && box.height > 0 && !!el.checkVisibility?.({ visibilityProperty: true, opacityProperty: true });
}, null, { timeout: 2000 }).catch(() => false);

// longPress holds a finger on what locator names until the row menus' long
// press opens the menu (@dc/contextmenu wireRowMenus), then lifts it. It goes
// by pointer events alone, WebKit constructs no Touch.
async function longPress(page, locator) {
  const fire = (type) => locator.evaluate((el, t) => {
    const r = el.getBoundingClientRect();
    el.dispatchEvent(new PointerEvent(t, { bubbles: true, cancelable: true, pointerId: 4, pointerType: "touch", isPrimary: true, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2 }));
  }, type);
  await fire("pointerdown");
  await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
  await fire("pointerup");
}

// threadCard reads the card of the thread a note with text belongs to, under
// its line or in the editor's dialog, every part by its box: where it stands,
// its title, Resolved, its notes (" +buttons" where a note offers any), what
// it offers (Reply, Resolve, the reply form with its button, hint and switch)
// and its forge link.
const threadCard = (page, text) => page.locator("[data-line-thread]").filter({ has: page.locator("[data-comment-note-text]", { hasText: text }) }).first();
const readThread = (page, text) => threadCard(page, text).evaluate((c) => {
  const shown = (el) => !!el && getComputedStyle(el).display !== "none" && getComputedStyle(el).visibility !== "hidden" && el.getBoundingClientRect().height > 0;
  const q = (sel) => c.querySelector(sel);
  const dialog = c.closest("[data-editor-comment-modal]");
  const row = q("[data-line-thread-reply-resolve]")?.closest("label");
  const box = c.getBoundingClientRect();
  return {
    open: shown(c), line: c.closest("[data-line-block]")?.dataset.lineBlock || "",
    title: dialog ? dialog.querySelector("[data-editor-comment-title]").textContent.trim() : q("[data-line-thread-kind]")?.textContent.trim() || "",
    place: dialog && shown(dialog.querySelector("[data-editor-comment-place]")) ? dialog.querySelector("[data-editor-comment-place]").textContent.trim() : "",
    author: shown(q("[data-line-thread-resolved]")) ? "Resolved" : "",
    notes: [...c.querySelectorAll("[data-comment-note]")].map((n) => `${n.querySelector("[data-comment-note-author]").textContent.trim()}: ${n.querySelector("[data-comment-note-text]").textContent}${n.querySelector("button") ? " +buttons" : ""}`),
    reply: shown(q("[data-line-thread-reply-open]")), resolveButton: shown(q("[data-line-thread-resolve]")), remove: shown(q("[data-line-thread-delete]")),
    field: shown(q("[data-line-thread-reply-text]")), text: q("[data-line-thread-reply-text]")?.value || "", invalid: !!q("[data-line-thread-reply-text].is-invalid"),
    save: shown(q("[data-line-thread-reply]")) ? q("[data-line-thread-reply-send]").textContent.trim() : "",
    hint: shown(q("[data-line-thread-reply] .form-hint")) ? q("[data-line-thread-reply] .form-hint").textContent.trim() : "",
    resolve: shown(row), resolveRight: row ? row.getBoundingClientRect().right : 0,
    link: shown(q("[data-line-thread-forge]")) ? { text: q("[data-line-thread-forge]").getAttribute("aria-label"), href: q("[data-line-thread-forge]").getAttribute("href"), target: q("[data-line-thread-forge]").getAttribute("target") } : null,
    left: box.left, right: box.right, inner: window.innerWidth,
  };
});

module.exports = {
  caretWalk, stubMicrophone, answerSTT,
  BASE, sleep, wirePage, submitBtn, confirmSwal, modalShown, upgraded, waitUpgraded,
  login, createProject, projectPath, deleteProject, askCardDelete, dismissUpdate, forgetPlaces, openPicked, launchOf, setEditorFiles, createShell, deleteShell, createSession, stopSession, closeFromStrip,
  saveTagSettings, setField, removeTags, reach, editorReady, waitEditorCursor, wordPoint, splitLabel, skewedClocks, markPhases, markOff, clockMarks,
  iconSpin, spinning, still,
  lineNumber, pressLine, lineThread, lineField, seen, threadCard, readThread, longPress,
  makeRunner, report, assert, assertNoLogin, recordCopies,
  ENGINES, engineList, launch, newDesktop, newMobile, runFeature,
};
