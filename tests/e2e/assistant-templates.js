const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: assistant.js runs these. The message templates,
// texts the user sends again and again, kept once for every assistant and read
// by none (GET and POST /assistants/templates, one file per template under
// <state-dir>/assistant/templates). The template icon beside the memory's
// brain in the list column's head, the composer's own, opens their sheet, the
// same kind of sheet as the memory's (#assistant-templates, a
// dc-assistant-list with edits="template"), and so does the one in the head
// of an assistant's editor tab. Checked: an empty sheet saying what templates
// are for under its add form, open as the memory's (only where the instance
// holds no template yet), a text that comes back byte for byte, the list
// sorted by title with the start of each text in an add form without a hint
// under the title and a text box of a fixed height with a grip, as the
// memory's, the bounds refused by the server at their field with what was
// typed kept, the same title twice as two templates, the edit in place and
// its Escape, Ctrl+Enter and Cmd+Enter saving the add form and an edit from
// any field here as in the memory's sheet, a second press before the list is
// back saving nothing twice, a delete that asks first with the
// memory's bare question and an Escape on that question that keeps the sheet,
// a row that looks like a memory's in reading and in its edit on both widths, the
// JSON read for the composer's picker in its order, no template in the
// instruction files (the fake claude's INSTRUCTIONS:<word>), the phone's
// sheet from the list sheet's icon with a tap and the keyboard's room, a
// change from another device on the sheet's next opening, and the editor
// tab's icon. The picker itself is in assistant-template-picker.js and its
// placeholders in assistant-template-placeholders.js, which run at the end.
// The guest's side is in assistant-share.js, the backup's in backup.js.
//
// Gotchas: the templates are shared by the whole instance, so the run makes
// and removes only titles that start with TAG and reads the empty state only
// on an instance that holds none; the sheet pulls its list on every opening,
// a check waits for that pull, never for the sheet alone.

const TAG = "zztpl";
const SHEET = "#assistant-templates";
const LOADED = `${SHEET} #templates-new, ${SHEET} [data-template-entry], ${SHEET} [data-templates-full]`;
const TEXT = `Own worktree, **until releasable**.\n\n\`\`\`sh\ngo test ./...\n\`\`\`\nGrüße 🚀 and a last line\n`;

async function read(page) {
  return page.evaluate(async () => (await fetch("/assistants/templates", { headers: { Accept: "application/json" } })).json());
}

async function post(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: body.toString(),
    });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

const mine = (list) => list.filter((t) => t.title.startsWith(TAG));

async function dropMine(page) {
  for (const t of mine(await read(page))) await post(page, "/assistants/templates", { form: "delete", slug: t.slug });
}

// shown reads real visibility: a box and a style that paints it.
function shown(page, selector) {
  return page.evaluate((sel) => {
    const node = document.querySelector(sel);
    if (!node || !node.getClientRects().length) return false;
    const style = getComputedStyle(node);
    return style.visibility !== "hidden" && style.display !== "none" && Number(style.opacity) > 0;
  }, selector);
}

async function openSheet(page, opener, { tap = false } = {}) {
  const pulled = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/templates" && r.request().method() === "GET", { timeout: 10000 });
  if (tap) await page.tap(opener);
  else await page.click(opener);
  await page.waitForSelector(`${SHEET}.show`, { timeout: 8000 });
  await pulled;
  await page.waitForSelector(LOADED, { state: "attached", timeout: 10000 });
  await sleep(300);
}

async function closeSheet(page) {
  if (!(await page.locator(`${SHEET}.show`).count())) return;
  await page.click(`${SHEET} .btn-close`);
  await page.waitForSelector(`${SHEET}.show`, { state: "detached", timeout: 8000 }).catch(() => {});
  await page.waitForFunction((sel) => !document.querySelector(sel)?.classList.contains("showing") && !document.querySelector(sel)?.classList.contains("show"), SHEET, { timeout: 8000 });
}

const OPENER = ".dc-app > .dc-ctx [data-assistant-templates-button]";

// withMemory holds a memory of the run while work compares the templates
// sheet with the memory's, and removes it after.
async function withMemory(page, work) {
  const title = `${TAG} memory ${Date.now().toString(36)}`;
  await post(page, "/assistants/memory", { form: "save", title, body: "One fact, in one or two sentences." });
  try {
    return await work(title);
  } finally {
    const slug = await page.evaluate(async (t) => {
      const doc = new DOMParser().parseFromString(await (await fetch("/assistants/memory")).text(), "text/html");
      return [...doc.querySelectorAll("[data-memory-entry]")].find((el) => el.querySelector(".fw-medium")?.textContent === t)?.getAttribute("data-memory-entry");
    }, title);
    if (slug) await post(page, "/assistants/memory", { form: "delete", slug });
  }
}

// look reads the row of a sheet titled title the way the eye does, reading
// and in its edit: box, glyph and colour of each control, the gaps between
// them and their distance to the row's end, the row's padding, the type of
// its lines and fields, the height and grip of its text box, and the height
// of the sheet's add button.
async function look(page, kind, title, { tap = false } = {}) {
  const sheet = kind === "memory" ? "#assistant-memory" : SHEET;
  const attr = `data-${kind}-entry`;
  const slug = await page.evaluate(([sel, attr, t]) => [...document.querySelectorAll(sel)].find((el) => el.querySelector(".fw-medium")?.textContent === t)?.getAttribute(attr), [`${sheet} [${attr}]`, attr, title]);
  assert(slug, `the ${kind} sheet lists no ${JSON.stringify(title)}`);
  const row = `${sheet} [${attr}="${slug}"]`;
  const read = (part) => page.evaluate(([sheet, row, kind, part]) => {
    const entry = document.querySelector(row);
    // A button read inside a transition shows a colour between two looks.
    for (const button of entry.querySelectorAll(".btn")) for (const move of button.getAnimations()) move.finish();
    const size = (el) => { const r = el.getBoundingClientRect(); return `${Math.round(r.width)}x${Math.round(r.height)}`; };
    const type = (el) => { const s = getComputedStyle(el); return `${s.fontSize}/${s.lineHeight} ${s.fontWeight} ${s.fontFamily.split(",")[0]} ${s.color}`; };
    const controls = (within) => {
      const buttons = [...within.querySelectorAll(".btn")];
      const edges = buttons.map((b) => b.getBoundingClientRect());
      return {
        buttons: buttons.map((b) => `${size(b)} ${b.querySelector(".ti")?.className.replace("ti ", "")} ${getComputedStyle(b).color}`),
        gaps: edges.slice(1).map((r, i) => Math.round(r.left - edges[i].right)),
        end: Math.round(entry.getBoundingClientRect().right - edges[edges.length - 1].right),
      };
    };
    if (part === "edit") {
      const form = entry.querySelector(`[data-${kind}-edit]`);
      const field = form.querySelector('input[name="title"]');
      const text = form.querySelector("textarea");
      return { ...controls(form), title: `${size(field).split("x")[1]} ${type(field)}`, text: `${size(text).split("x")[1]} ${getComputedStyle(text).resize} ${type(text)}` };
    }
    const view = entry.querySelector(`[data-${kind}-view]`);
    const lines = view.querySelector(".flex-fill").children;
    return {
      ...controls(view),
      padding: getComputedStyle(entry).padding,
      title: type(lines[0]),
      text: type(lines[1]),
      add: size(document.querySelector(`${sheet} [data-${kind}-add]`)).split("x")[1],
    };
  }, [sheet, row, kind, part]);
  const press = (sel) => (tap ? page.tap(sel) : page.click(sel));
  const view = await read("view");
  await press(`${row} [data-${kind}-edit-open]`);
  await page.waitForSelector(`${row} [data-${kind}-edit]:not([hidden])`, { timeout: 5000 });
  // The check comes up under the resting mouse, which marks it a frame later or
  // not yet, so the mouse goes there itself.
  if (!tap) await page.hover(`${row} [data-${kind}-edit] .btn`);
  const edit = await read("edit");
  await press(`${row} [data-${kind}-edit-cancel]`);
  await page.waitForSelector(`${row} [data-${kind}-edit]`, { state: "hidden", timeout: 5000 });
  return { view, edit };
}

// sameLook asserts a template's row looks like a memory's and returns what
// both read.
function sameLook(memory, template) {
  const want = JSON.stringify(memory);
  const got = JSON.stringify(template);
  assert(got === want, `a template's row reads ${got}, a memory's ${want}`);
  return `${memory.view.buttons.map((b) => b.split(" ").slice(0, 2).join(" ")).join(", ")}; edit ${memory.edit.buttons.map((b) => b.split(" ").slice(0, 2).join(" ")).join(", ")}`;
}

async function openMemory(page, opener, title, { tap = false } = {}) {
  if (tap) await page.tap(opener);
  else await page.click(opener);
  await page.waitForSelector("#assistant-memory.show", { timeout: 8000 });
  await page.waitForFunction((t) => [...document.querySelectorAll("#assistant-memory [data-memory-entry]")].some((el) => el.querySelector(".fw-medium")?.textContent === t), title, { timeout: 10000 });
  await sleep(300);
}

async function closeMemory(page, { tap = false } = {}) {
  if (tap) await page.tap("#assistant-memory .btn-close");
  else await page.click("#assistant-memory .btn-close");
  await page.waitForFunction(() => { const el = document.querySelector("#assistant-memory"); return !el.classList.contains("show") && !el.classList.contains("showing"); }, null, { timeout: 8000 });
}

// field reads a form field of the sheet: its value, whether it is marked and
// what its feedback says, if that shows.
function field(page, selector) {
  return page.evaluate((sel) => {
    const node = document.querySelector(sel);
    const feedback = node?.parentElement?.querySelector(":scope > .invalid-feedback");
    return node && {
      value: node.value,
      invalid: node.classList.contains("is-invalid"),
      said: feedback && getComputedStyle(feedback).display !== "none" ? feedback.textContent.trim() : "",
    };
  }, selector);
}

const SHEETS = {
  memory: { sheet: "#assistant-memory", opener: ".dc-app > .dc-ctx [data-assistant-memory-button]", url: "/assistants/memory", form: "#memory-new", title: "#memory-title", text: "#memory-body" },
  template: { sheet: SHEET, opener: OPENER, url: "/assistants/templates", form: "#templates-new", title: "#templates-title", text: "#templates-text" },
};

// saved reads a row of a sheet as the server renders it now, its title and
// its text, by the title it carries.
function saved(page, kind, title) {
  return page.evaluate(async ([url, kind, title]) => {
    const doc = new DOMParser().parseFromString(await (await fetch(url)).text(), "text/html");
    const entry = [...doc.querySelectorAll(`[data-${kind}-entry]`)].find((el) => el.querySelector(".fw-medium")?.textContent === title);
    return entry ? { slug: entry.getAttribute(`data-${kind}-entry`), text: entry.querySelector("textarea").value } : null;
  }, [SHEETS[kind].url, kind, title]);
}

// keyed adds and edits a row of the memory's or the templates' sheet with
// Ctrl or Cmd plus Enter alone, never a button, and counts what it posted.
async function keyed(page, kind) {
  const s = SHEETS[kind];
  const title = `${TAG} keyed ${kind}`;
  const posts = [];
  const count = (request) => { if (request.method() === "POST" && new URL(request.url()).pathname === s.url) posts.push(request); };
  page.on("request", count);
  try {
    const pulled = page.waitForResponse((r) => new URL(r.url()).pathname === s.url && r.request().method() === "GET", { timeout: 10000 });
    await page.click(s.opener);
    await page.waitForSelector(`${s.sheet}.show`, { timeout: 8000 });
    await pulled;
    await page.waitForSelector(`${s.sheet} ${s.form}`, { state: "attached", timeout: 10000 });
    await sleep(300);
    if (!(await shown(page, `${s.sheet} ${s.title}`))) {
      await page.click(`${s.sheet} [data-${kind}-add]`);
      await page.waitForSelector(`${s.sheet} ${s.form}.show`, { timeout: 8000 });
    }
    await page.click(`${s.sheet} ${s.text}`);
    await page.keyboard.type("line one");
    await page.keyboard.press("Enter");
    await page.keyboard.type("line two");
    await page.keyboard.press("Control+Enter");
    await sleep(500);
    const stopped = await page.evaluate(([t, x]) => ({ title: document.querySelector(t).validity.valueMissing, text: document.querySelector(x).value }), [`${s.sheet} ${s.title}`, `${s.sheet} ${s.text}`]);
    assert(!posts.length && stopped.title && stopped.text === "line one\nline two", `Enter and Ctrl+Enter with an empty title read ${JSON.stringify({ posts: posts.length, ...stopped })}`);
    await page.fill(`${s.sheet} ${s.title}`, title);
    await page.focus(`${s.sheet} ${s.text}`);
    await page.keyboard.press("Control+Enter");
    await page.keyboard.press("Control+Enter");
    await page.waitForFunction(([sel, t]) => [...document.querySelectorAll(sel)].some((el) => el.querySelector(".fw-medium")?.textContent === t), [`${s.sheet} [data-${kind}-entry]`, title], { timeout: 10000 });
    await sleep(500);
    const added = await saved(page, kind, title);
    assert(posts.length === 1 && added?.text === "line one\nline two", `Ctrl+Enter twice in the add form posted ${posts.length} and saved ${JSON.stringify(added)}`);
    const row = `${s.sheet} [data-${kind}-entry="${added.slug}"]`;
    const edit = `${row} [data-${kind}-edit]`;
    await page.click(`${row} [data-${kind}-edit-open]`);
    await page.waitForSelector(`${edit}:not([hidden])`, { timeout: 5000 });
    await page.fill(`${edit} textarea`, "edited with Cmd+Enter");
    await page.focus(`${edit} input[name="title"]`);
    await page.keyboard.press("Meta+Enter");
    await page.waitForFunction((sel) => document.querySelector(sel)?.textContent.includes("edited with Cmd+Enter"), `${row} [data-${kind}-view]`, { timeout: 10000 });
    const edited = await saved(page, kind, title);
    assert(posts.length === 2 && edited?.text === "edited with Cmd+Enter", `Cmd+Enter in the edit's title posted ${posts.length} and saved ${JSON.stringify(edited)}`);
    let refused = "";
    if (kind === "template") {
      await page.click(`${row} [data-${kind}-edit-open]`);
      await page.waitForSelector(`${edit}:not([hidden])`, { timeout: 5000 });
      const long = `${TAG} ${"x".repeat(60)}`;
      await page.$eval(`${edit} input[name="title"]`, (el, v) => { el.value = v; }, long);
      await page.focus(`${edit} textarea`);
      await page.keyboard.press("Control+Enter");
      await page.waitForFunction((sel) => document.querySelector(sel)?.classList.contains("is-invalid"), `${edit} input[name="title"]`, { timeout: 8000 });
      const seen = await field(page, `${edit} input[name="title"]`);
      const text = await page.$eval(`${edit} textarea`, (el) => el.value);
      assert(seen.value === long && seen.said === "Keep the title to 60 characters." && text === "edited with Cmd+Enter" && await shown(page, edit), `a refused Ctrl+Enter reads ${JSON.stringify({ ...seen, text })}`);
      await page.keyboard.press("Escape");
      await page.waitForSelector(edit, { state: "hidden", timeout: 5000 });
      refused = ", a refusal at its field with what was typed";
    }
    return `${kind}: Enter a new line, an empty title stopped, two presses one add, Cmd+Enter from the edit's title${refused}`;
  } finally {
    page.off("request", count);
    const left = await saved(page, kind, title).catch(() => null);
    if (left) await post(page, s.url, { form: "delete", slug: left.slug });
    if (await page.locator(`${s.sheet}.show`).count()) {
      await page.click(`${s.sheet} .btn-close`);
      await page.waitForFunction((sel) => { const el = document.querySelector(sel); return !el.classList.contains("show") && !el.classList.contains("showing"); }, s.sheet, { timeout: 8000 });
    }
  }
}

// pressedAgain saves an entry in the add form of the memory's or the
// templates' sheet and presses again once the save answered, while the list
// that brings it is held back.
async function pressedAgain(page, kind, how, press) {
  const s = SHEETS[kind];
  const title = `${TAG} again ${kind} ${how}`;
  const at = (u) => u.pathname === s.url;
  let posts = 0;
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const pull = (r, method) => new URL(r.url()).pathname === s.url && r.request().method() === method;
  const count = () => page.evaluate(async ([url, kind, title]) => [...new DOMParser().parseFromString(await (await fetch(url)).text(), "text/html").querySelectorAll(`[data-${kind}-entry]`)].filter((el) => el.querySelector(".fw-medium")?.textContent === title).length, [s.url, kind, title]);
  const pulled = page.waitForResponse((r) => pull(r, "GET"), { timeout: 10000 });
  await page.click(s.opener);
  await page.waitForSelector(`${s.sheet}.show`, { timeout: 8000 });
  await pulled;
  await page.waitForSelector(`${s.sheet} ${s.form}`, { state: "attached", timeout: 10000 });
  await sleep(300);
  if (!(await shown(page, `${s.sheet} ${s.title}`))) {
    await page.click(`${s.sheet} [data-${kind}-add]`);
    await page.waitForSelector(`${s.sheet} ${s.form}.show`, { timeout: 8000 });
  }
  await page.fill(`${s.sheet} ${s.title}`, title);
  await page.fill(`${s.sheet} ${s.text}`, "once");
  const hold = async (route) => {
    if (route.request().method() === "POST") posts += 1;
    else await gate;
    await route.continue().catch(() => {});
  };
  await page.route(at, hold);
  try {
    const answered = page.waitForResponse((r) => pull(r, "POST"), { timeout: 10000 });
    await press(s);
    await answered;
    await sleep(200);
    await press(s);
    await sleep(300);
    release();
    await page.waitForFunction(([sel, t]) => [...document.querySelectorAll(sel)].some((el) => el.querySelector(".fw-medium")?.textContent === t), [`${s.sheet} [data-${kind}-entry]`, title], { timeout: 10000 });
    await sleep(300);
    const kept = await count();
    assert(posts === 1 && kept === 1, `${how} twice in the ${kind}'s add form posted ${posts} and saved ${kept}`);
    const ready = await page.$eval(`${s.sheet} ${s.form} button[type=submit]`, (el) => !el.disabled);
    assert(ready, `the ${kind}'s Save stays disabled`);
  } finally {
    release();
    await page.unroute(at, hold);
    for (let left = await saved(page, kind, title).catch(() => null); left; left = await saved(page, kind, title)) await post(page, s.url, { form: "delete", slug: left.slug });
    await page.click(`${s.sheet} .btn-close`);
    await page.waitForFunction((sel) => { const el = document.querySelector(sel); return !el.classList.contains("show") && !el.classList.contains("showing"); }, s.sheet, { timeout: 8000 });
  }
}

async function templateChecks({ page, run, mobilePage, helpers: { openAssistant } }) {
  let id = "";
  let first = "";

  await run("the template icon beside the brain opens the Templates sheet, an empty one says what templates are for under its add form, open as the memory's", async () => {
    id = await openAssistant(page);
    await dropMine(page);
    const order = await page.$$eval(".dc-app > .dc-ctx .dc-ctx-tools > button", (buttons) => buttons.map((b) => b.getAttribute("aria-label")));
    assert(order[0] === "Memory" && order[1] === "Templates", `the column head reads ${JSON.stringify(order)}`);
    const glyphs = await page.$$eval(`${OPENER} > i, [data-template-open] > i`, (icons) => icons.map((i) => i.className));
    assert(glyphs.length === 2 && glyphs.every((g) => g === "ti ti-template"), `the head and the composer wear ${JSON.stringify(glyphs)}`);
    await openSheet(page, OPENER);
    assert(await page.textContent(`${SHEET} .dc-ctx-title`) === "Templates", "the sheet is not headed Templates");
    assert(await shown(page, "[data-template-add]"), "the sheet offers no add button");
    const others = (await read(page)).length;
    if (others) return `the instance holds ${others} templates, the empty state is not read`;
    assert(await shown(page, "[data-templates-empty]"), "the empty sheet does not say what templates are for");
    assert((await page.textContent("[data-templates-empty]")).includes("messages you send again and again"), "the empty sheet says something else");
    assert(await page.$eval("[data-templates-empty] > .card-body > div > i", (i) => i.className) === "ti ti-template icon-lg", "the empty sheet wears another icon");
    assert(await shown(page, "#templates-title") && await shown(page, "#templates-text"), "the empty sheet does not show its add form");
    const above = await page.evaluate(() => document.querySelector("#templates-new").getBoundingClientRect().bottom <= document.querySelector("[data-templates-empty]").getBoundingClientRect().top);
    assert(above, "the add form does not stand above the empty card like the memory's");
    return "empty, explained under the open form";
  });

  await run("a typed template keeps its line breaks, Markdown, code fence, umlauts and emoji in a box that keeps its height and grip, and is listed by title with the start of its text", async () => {
    if (!(await shown(page, "#templates-title"))) {
      await page.click("[data-template-add]");
      await page.waitForSelector("#templates-new.show", { timeout: 8000 });
    }
    const hint = await page.textContent("#templates-new");
    assert(!hint.includes("characters.") && hint.includes("Max 32 KB. Placeholders like {{name}} or {{name:default}} are filled in by you on insert."), `the form names other bounds than the text's: ${hint}`);
    assert(await page.$eval("#templates-title", (el) => !el.parentElement.querySelector(".form-hint")), "the title carries a hint the memory's does not");
    await page.fill("#templates-title", `${TAG} beta release`);
    const rest = await page.$eval("#templates-text", (el) => el.offsetHeight);
    await page.click("#templates-text");
    const lines = TEXT.split("\n");
    for (let i = 0; i < lines.length; i += 1) {
      await page.keyboard.type(lines[i]);
      if (i < lines.length - 1) await page.keyboard.press("Enter");
    }
    const box = await page.$eval("#templates-text", (el) => ({ height: el.offsetHeight, scrolls: el.scrollHeight > el.clientHeight, resize: getComputedStyle(el).resize }));
    assert(box.height === rest && box.scrolls && box.resize === "vertical", `the text box does not keep its height and grip like the memory's: ${JSON.stringify({ rest, ...box })}`);
    await page.click("#templates-new button[type=submit]");
    await page.waitForSelector(`${SHEET} [data-template-entry]`, { timeout: 10000 });
    await post(page, "/assistants/templates", { form: "save", title: `${TAG} Alpha`, text: "first in line" });
    const stored = mine(await read(page));
    const beta = stored.find((t) => t.title === `${TAG} beta release`);
    assert(beta && beta.text === TEXT, `the text came back as ${JSON.stringify(beta?.text)}`);
    first = beta.slug;
    await closeSheet(page);
    await openSheet(page, OPENER);
    const rows = await page.$$eval(`${SHEET} [data-template-entry]`, (els) => els.map((el) => ({
      title: el.querySelector("[data-template-title]").textContent,
      start: el.querySelector("[data-template-start]").textContent,
    })));
    const titles = rows.map((r) => r.title).filter((t) => t.startsWith(TAG));
    assert(JSON.stringify(titles) === JSON.stringify([`${TAG} Alpha`, `${TAG} beta release`]), `the sheet lists ${JSON.stringify(titles)}`);
    const start = rows.find((r) => r.title === `${TAG} beta release`).start;
    assert(start === "Own worktree, **until releasable**.\n```sh\ngo test ./...…", `the row starts with ${JSON.stringify(start)}`);
    return "byte for byte, sorted, started";
  });

  await run("the server refuses a title or a text outside the bounds at its field and the sheet keeps what was typed", async () => {
    const row = `${SHEET} [data-template-entry="${first}"]`;
    await page.click(`${row} [data-template-edit-open]`);
    await page.waitForSelector(`${row} [data-template-edit]:not([hidden])`, { timeout: 5000 });
    const long = `${TAG} ${"x".repeat(60)}`;
    await page.$eval(`${row} [data-template-edit] input[name="title"]`, (el, v) => { el.value = v; }, long);
    await page.click(`${row} [data-template-edit] button[type=submit]`);
    await page.waitForFunction((sel) => document.querySelector(sel)?.classList.contains("is-invalid"), `${row} [data-template-edit] input[name="title"]`, { timeout: 8000 });
    let seen = await field(page, `${row} [data-template-edit] input[name="title"]`);
    assert(seen.value === long && seen.said === "Keep the title to 60 characters.", `the long title reads ${JSON.stringify(seen)}`);
    assert(await shown(page, `${row} [data-template-edit]`), "the refusal closed the edit");
    await page.fill(`${row} [data-template-edit] input[name="title"]`, `${TAG} beta release`);
    assert(!(await field(page, `${row} [data-template-edit] input[name="title"]`)).invalid, "typing does not lift the mark");
    const big = "y".repeat(33 * 1024);
    await page.fill(`${row} [data-template-edit] textarea`, big);
    await page.click(`${row} [data-template-edit] button[type=submit]`);
    await page.waitForFunction((sel) => document.querySelector(sel)?.classList.contains("is-invalid"), `${row} [data-template-edit] textarea`, { timeout: 8000 });
    seen = await field(page, `${row} [data-template-edit] textarea`);
    assert(seen.value.length === big.length && seen.said === "That text is too long for a message. Keep it under 32 KB.", `the long text reads ${JSON.stringify({ ...seen, value: seen.value.length })}`);
    await page.keyboard.press("Escape");
    await sleep(300);
    assert(await shown(page, `${row} [data-template-view]`) && !(await shown(page, `${row} [data-template-edit]`)), "Escape did not leave the edit");
    assert(await shown(page, `${SHEET}.show`), "Escape in the edit closed the sheet");
    assert(await page.evaluate((sel) => document.activeElement === document.querySelector(sel), `${row} [data-template-edit-open]`), "Escape did not hand the pencil the focus");
    const refused = await post(page, "/assistants/templates", { form: "save", title: " ", text: "x" });
    assert(refused.status === 422 && refused.body.field === "title" && refused.body.error === "A template needs a title.", `an empty title answered ${JSON.stringify(refused)}`);
    const blank = await post(page, "/assistants/templates", { form: "save", title: `${TAG} blank`, text: " \n " });
    assert(blank.status === 422 && blank.body.field === "text", `a blank text answered ${JSON.stringify(blank)}`);
    assert(mine(await read(page)).find((t) => t.slug === first).text === TEXT, "a refused save changed the template");
    return "refused at the field, typed text kept";
  });

  await run("the same title twice is two templates, an edit in place keeps its row, delete asks the memory's bare question first and Escape on it keeps the sheet", async () => {
    await post(page, "/assistants/templates", { form: "save", title: `${TAG} Alpha`, text: "second of its name" });
    const alphas = mine(await read(page)).filter((t) => t.title === `${TAG} Alpha`);
    assert(alphas.length === 2 && alphas[0].slug !== alphas[1].slug, `the same title saved twice reads ${JSON.stringify(alphas)}`);
    await closeSheet(page);
    await openSheet(page, OPENER);
    const row = `${SHEET} [data-template-entry="${first}"]`;
    await page.click(`${row} [data-template-edit-open]`);
    assert(await page.evaluate(() => document.activeElement?.getAttribute("name")) === "title", "the edit does not start on the title");
    await page.fill(`${row} [data-template-edit] textarea`, "\nedited in place");
    await page.click(`${row} [data-template-edit] button[type=submit]`);
    await page.waitForFunction((sel) => document.querySelector(sel)?.textContent.includes("edited in place"), `${row} [data-template-start]`, { timeout: 10000 });
    const edited = mine(await read(page)).filter((t) => t.slug === first);
    assert(edited.length === 1 && edited[0].text === "\nedited in place", `the edit reads ${JSON.stringify(edited)}`);
    assert(await page.evaluate((sel) => document.activeElement === document.querySelector(sel), `${row} [data-template-edit-open]`), "the save did not leave the focus on its row");
    const before = (await read(page)).length;
    await page.click(`${row} form[data-confirm] button[type=submit]`);
    await page.waitForSelector(".swal2-confirm", { state: "visible", timeout: 8000 });
    const asked = await page.evaluate(() => ({
      title: document.querySelector(".dc-ask-title")?.textContent.trim(),
      text: document.querySelector(".swal2-popup .dc-ask-body")?.textContent.trim() || "",
      inSheet: !!document.querySelector("#assistant-templates .swal2-container"),
      focus: !!document.activeElement?.closest(".swal2-popup"),
    }));
    assert(asked.title === "Delete this template?" && !asked.text && asked.inSheet && asked.focus, `the question reads ${JSON.stringify(asked)}`);
    await page.keyboard.press("Escape");
    await page.waitForSelector(".swal2-container", { state: "detached", timeout: 8000 });
    assert(await shown(page, `${SHEET}.show`) && (await read(page)).length === before, "Escape on the question closed the sheet or deleted");
    await page.click(`${row} form[data-confirm] button[type=submit]`);
    await L.confirmSwal(page);
    await page.waitForSelector(row, { state: "detached", timeout: 10000 });
    assert((await read(page)).length === before - 1 && !(await read(page)).some((t) => t.slug === first), "the delete did not remove the template");
    return "two of a title, edited in place, asked before the delete";
  });

  await run("Ctrl+Enter or Cmd+Enter saves the add form and an edit in place from any field, in the memory's sheet as in the templates', Enter alone breaks the line", async () => {
    await closeSheet(page);
    const memory = await keyed(page, "memory");
    const template = await keyed(page, "template");
    return `${memory}; ${template}`;
  });

  await run("a second Ctrl+Enter or click on Save while the list is still out saves nothing twice, in the memory's sheet as in the templates'", async () => {
    await openAssistant(page, id);
    const presses = {
      "Ctrl+Enter": async (s) => {
        await page.focus(`${s.sheet} ${s.text}`);
        await page.keyboard.press("Control+Enter");
      },
      "a click": async (s) => page.click(`${s.sheet} ${s.form} button[type=submit]`, { force: true }),
    };
    for (const kind of ["memory", "template"]) for (const [how, press] of Object.entries(presses)) await pressedAgain(page, kind, how, press);
  });

  await run("a template's row looks like a memory's, its pencil and bin, its check and x in the edit, sizes, gaps and type", async () => {
    await closeSheet(page);
    return withMemory(page, async (memory) => {
      await openMemory(page, ".dc-app > .dc-ctx [data-assistant-memory-button]", memory);
      const theirs = await look(page, "memory", memory);
      await closeMemory(page);
      await openSheet(page, OPENER);
      const ours = await look(page, "template", `${TAG} Alpha`);
      await closeSheet(page);
      return sameLook(theirs, ours);
    });
  });

  await run("the picker's read answers slug, title, text and recent, the ones inserted last first and the rest by title, and no template reaches the instruction files", async () => {
    const word = `${TAG}word${Date.now().toString(36)}`;
    await post(page, "/assistants/templates", { form: "save", title: `${TAG} ${word}`, text: `say ${word}` });
    const list = await read(page);
    assert(Array.isArray(list) && list.every((t) => Object.keys(t).sort().join() === "recent,slug,text,title"), `the read answers ${JSON.stringify(list).slice(0, 200)}`);
    const recent = list.filter((t) => t.recent).length;
    assert(recent <= 3 && list.slice(0, recent).every((t) => t.recent), `the recent ones do not lead: ${JSON.stringify(list.map((t) => [t.title, t.recent]))}`);
    const titles = list.slice(recent).map((t) => t.title.toLowerCase());
    assert(titles.every((t, i) => i === 0 || titles[i - 1] <= t), `the rest is not sorted by title: ${titles}`);
    await closeSheet(page);
    await openAssistant(page, id);
    const before = await page.locator('[data-assistant-message][data-role="assistant"]').count();
    await page.fill("[data-assistant-input]", `INSTRUCTIONS:${word}`);
    await page.click("[data-assistant-send]");
    await page.waitForFunction((count) => {
      const rows = document.querySelectorAll('[data-assistant-message][data-role="assistant"]');
      return rows.length > count && rows[rows.length - 1].getAttribute("data-state") === "complete";
    }, before, { timeout: 40000 });
    const answer = await page.locator('[data-assistant-message][data-role="assistant"] [data-assistant-text]').last().innerText();
    assert(answer.trim() === `no line carries ${word}`, `the instructions carry the template: ${answer}`);
    return "JSON of three fields, CLAUDE.md without it";
  });

  await run("phone: the template icon in the list sheet opens the Templates sheet full width, a tap edits in place like a memory, the form fits beside the keyboard", async () => {
    const mp = await mobilePage();
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const listSheet = async (opener) => {
      await mp.tap('.dc-tabbar [data-ctx-area="assistants"]');
      await mp.waitForSelector(`[data-ctx-sheet] ${opener}`, { state: "visible", timeout: 8000 });
    };
    const alike = await withMemory(mp, async (memory) => {
      await listSheet("[data-assistant-memory-button]");
      await openMemory(mp, "[data-ctx-sheet] [data-assistant-memory-button]", memory, { tap: true });
      const theirs = await look(mp, "memory", memory, { tap: true });
      await closeMemory(mp, { tap: true });
      await listSheet("[data-assistant-templates-button]");
      await openSheet(mp, "[data-ctx-sheet] [data-assistant-templates-button]", { tap: true });
      return sameLook(theirs, await look(mp, "template", `${TAG} Alpha`, { tap: true }));
    });
    await mp.waitForSelector("[data-ctx-sheet] [data-assistant-templates-button]", { state: "hidden", timeout: 5000 }).catch(() => {});
    assert(!(await shown(mp, "[data-ctx-sheet] [data-assistant-templates-button]")), "the list sheet stayed under the templates");
    const box = await mp.$eval(SHEET, (el) => { const r = el.getBoundingClientRect(); return { w: r.width, h: r.height }; });
    assert(box.w === 390, `the sheet stands ${JSON.stringify(box)} on a 390px phone`);
    const row = `${SHEET} [data-template-entry]`;
    await mp.setViewportSize({ width: 390, height: 480 });
    await mp.tap(`${row} [data-template-edit-open]`);
    const save = `${row} [data-template-edit] button[type=submit]`;
    await mp.waitForSelector(save, { state: "visible", timeout: 5000 });
    await mp.$eval(save, (el) => el.scrollIntoView({ block: "nearest" }));
    const reach = await mp.$eval(save, (el) => el.getBoundingClientRect().bottom);
    assert(reach <= 480, `Save stands under the keyboard at ${reach}`);
    await mp.tap(`${row} [data-template-edit-cancel]`);
    assert(await mp.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page scrolls sideways");
    await mp.setViewportSize({ width: 390, height: 844 });
    return `${box.w}x${box.h}, ${alike}, Save at ${Math.round(reach)}`;
  });

  await run("a template added on another device shows on the next opening of the sheet, without a reload", async () => {
    await openAssistant(page, id);
    await openSheet(page, OPENER);
    const mp = await mobilePage();
    const made = await post(mp, "/assistants/templates", { form: "save", title: `${TAG} from the phone`, text: "sent from the phone" });
    assert(made.status === 200 && made.body.slug, `the phone's save answered ${JSON.stringify(made)}`);
    const navigations = [];
    page.on("framenavigated", (frame) => { if (frame === page.mainFrame()) navigations.push(frame.url()); });
    await closeSheet(page);
    await openSheet(page, OPENER);
    await page.waitForSelector(`${SHEET} [data-template-entry="${made.body.slug}"]`, { timeout: 8000 });
    assert(!navigations.length, `the page loaded again: ${navigations}`);
    return "shown on reopening";
  });

  await run("an assistant's editor tab carries the template icon in its head and opens the same sheet", async () => {
    const project = `${TAG}-${Date.now().toString(36)}`;
    await L.createProject(page, project);
    try {
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      await page.keyboard.press("Control+i");
      await page.waitForSelector(`[data-asst-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      const head = await page.$$eval(`${host} [data-assistant-head] > button, ${host} [data-assistant-head] > .dropdown > button`, (els) => els.map((el) => el.getAttribute("aria-label")));
      assert(head.includes("Templates"), `the tab's head holds ${JSON.stringify(head)}`);
      assert(await page.$eval(`${host} [data-assistant-templates-button] > i`, (i) => i.className) === "ti ti-template", "the tab's head wears another icon for the templates");
      await openSheet(page, `${host} [data-assistant-templates-button]`);
      assert(await page.locator(`${SHEET} [data-template-entry]`).count() >= 1, "the tab's sheet lists nothing");
      await closeSheet(page);
      return `the head reads ${head.join(", ")}`;
    } finally {
      await L.deleteProject(page, project).catch(() => {});
    }
  });

  await require("./assistant-template-picker").pickerChecks({ page, run, mobilePage, id, helpers: { openAssistant, post, read, shown, openSheet, closeSheet, TAG } });
  await require("./assistant-template-placeholders").placeholderChecks({ page, run, mobilePage, id, helpers: { openAssistant, post, read, TAG } });
  await dropMine(page).catch(() => {});
}

module.exports = { templateChecks };
