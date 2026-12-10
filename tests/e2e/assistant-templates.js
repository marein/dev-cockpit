const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: assistant.js runs these. The message templates,
// texts the user sends again and again, kept once for every assistant and read
// by none (GET and POST /assistants/templates, one file per template under
// <state-dir>/assistant/templates). The bolt beside the memory's brain in the
// list column's head opens their sheet, the same kind of sheet as the memory's
// (#assistant-templates, a dc-assistant-list with edits="template"), and so
// does the bolt in the head of an assistant's editor tab. Checked: an empty
// sheet saying what templates are for with its add form open (only where the
// instance holds no template yet), a text that comes back byte for byte, the
// list sorted by title with the start of each text, the bounds the page names
// refused by the server at their field with what was typed kept, the same
// title twice as two templates, the edit in place and its Escape, a delete
// that asks first and an Escape on that question that keeps the sheet, the
// JSON read for the composer's picker in its order, no template in the
// instruction files (the fake claude's INSTRUCTIONS:<word>), the phone's
// sheet from the list sheet's bolt with a tap and the keyboard's room, a
// change from another device on the sheet's next opening, and the editor
// tab's bolt. The picker itself is in assistant-template-picker.js, which
// runs at the end. The guest's side is in assistant-share.js, the backup's
// in backup.js.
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

async function openSheet(page, bolt, { tap = false } = {}) {
  const pulled = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/templates" && r.request().method() === "GET", { timeout: 10000 });
  if (tap) await page.tap(bolt);
  else await page.click(bolt);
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

const BOLT = ".dc-app > .dc-ctx [data-assistant-templates-button]";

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

async function templateChecks({ page, run, mobilePage, helpers: { openAssistant } }) {
  let id = "";
  let first = "";

  await run("the bolt beside the brain opens the Templates sheet, an empty one says what templates are for with its add form open", async () => {
    id = await openAssistant(page);
    await dropMine(page);
    const order = await page.$$eval(".dc-app > .dc-ctx .dc-ctx-tools > button", (buttons) => buttons.map((b) => b.getAttribute("aria-label")));
    assert(order[0] === "Memory" && order[1] === "Templates", `the column head reads ${JSON.stringify(order)}`);
    await openSheet(page, BOLT);
    assert(await page.textContent(`${SHEET} .dc-ctx-title`) === "Templates", "the sheet is not headed Templates");
    const others = (await read(page)).length;
    if (others) {
      assert(await shown(page, "[data-template-add]"), "a sheet with templates offers no add button");
      return `the instance holds ${others} templates, the empty state is not read`;
    }
    assert(await shown(page, "[data-templates-empty]"), "the empty sheet does not say what templates are for");
    assert((await page.textContent("[data-templates-empty]")).includes("messages you send again and again"), "the empty sheet says something else");
    assert(await shown(page, "#templates-title") && await shown(page, "#templates-text"), "the empty sheet does not show its add form");
    assert(!(await page.$("[data-template-add]")), "the empty sheet still asks for a press on Add");
    return "empty, explained, form open";
  });

  await run("a typed template keeps its line breaks, Markdown, code fence, umlauts and emoji and is listed by title with the start of its text", async () => {
    if (!(await shown(page, "#templates-title"))) {
      await page.click("[data-template-add]");
      await page.waitForSelector("#templates-new.show", { timeout: 8000 });
    }
    const hint = await page.textContent("#templates-new");
    assert(hint.includes("Up to 60 characters.") && hint.includes("Up to 32 KB, the most one message holds."), `the form names no bounds: ${hint}`);
    await page.fill("#templates-title", `${TAG} beta release`);
    await page.click("#templates-text");
    const lines = TEXT.split("\n");
    for (let i = 0; i < lines.length; i += 1) {
      await page.keyboard.type(lines[i]);
      if (i < lines.length - 1) await page.keyboard.press("Enter");
    }
    const grown = await page.$eval("#templates-text", (el) => el.clientHeight >= el.scrollHeight - 2 && getComputedStyle(el).resize === "none");
    assert(grown, "the text box does not grow with its text");
    await page.click("#templates-new button[type=submit]");
    await page.waitForSelector(`${SHEET} [data-template-entry]`, { timeout: 10000 });
    await post(page, "/assistants/templates", { form: "save", title: `${TAG} Alpha`, text: "first in line" });
    const stored = mine(await read(page));
    const beta = stored.find((t) => t.title === `${TAG} beta release`);
    assert(beta && beta.text === TEXT, `the text came back as ${JSON.stringify(beta?.text)}`);
    first = beta.slug;
    await closeSheet(page);
    await openSheet(page, BOLT);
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

  await run("the same title twice is two templates, an edit in place keeps its row, delete asks first and Escape on the question keeps the sheet", async () => {
    await post(page, "/assistants/templates", { form: "save", title: `${TAG} Alpha`, text: "second of its name" });
    const alphas = mine(await read(page)).filter((t) => t.title === `${TAG} Alpha`);
    assert(alphas.length === 2 && alphas[0].slug !== alphas[1].slug, `the same title saved twice reads ${JSON.stringify(alphas)}`);
    await closeSheet(page);
    await openSheet(page, BOLT);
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
      inSheet: !!document.querySelector("#assistant-templates .swal2-container"),
      focus: !!document.activeElement?.closest(".swal2-popup"),
    }));
    assert(asked.title === "Delete this template?" && asked.inSheet && asked.focus, `the question reads ${JSON.stringify(asked)}`);
    await page.keyboard.press("Escape");
    await page.waitForSelector(".swal2-container", { state: "detached", timeout: 8000 });
    assert(await shown(page, `${SHEET}.show`) && (await read(page)).length === before, "Escape on the question closed the sheet or deleted");
    await page.click(`${row} form[data-confirm] button[type=submit]`);
    await L.confirmSwal(page);
    await page.waitForSelector(row, { state: "detached", timeout: 10000 });
    assert((await read(page)).length === before - 1 && !(await read(page)).some((t) => t.slug === first), "the delete did not remove the template");
    return "two of a title, edited in place, asked before the delete";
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

  await run("phone: the bolt in the list sheet opens the Templates sheet full width, a tap edits in place, the form fits beside the keyboard", async () => {
    const mp = await mobilePage();
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await mp.tap('.dc-tabbar [data-ctx-area="assistants"]');
    await mp.waitForSelector("[data-ctx-sheet] [data-assistant-templates-button]", { state: "visible", timeout: 8000 });
    await openSheet(mp, "[data-ctx-sheet] [data-assistant-templates-button]", { tap: true });
    await mp.waitForSelector("[data-ctx-sheet] [data-assistant-templates-button]", { state: "hidden", timeout: 5000 }).catch(() => {});
    assert(!(await shown(mp, "[data-ctx-sheet] [data-assistant-templates-button]")), "the list sheet stayed under the templates");
    const box = await mp.$eval(SHEET, (el) => { const r = el.getBoundingClientRect(); return { w: r.width, h: r.height }; });
    assert(box.w === 390, `the sheet stands ${JSON.stringify(box)} on a 390px phone`);
    const row = `${SHEET} [data-template-entry]`;
    const pencil = await mp.$eval(`${row} [data-template-edit-open]`, (el) => { const r = el.getBoundingClientRect(); return { w: r.width, h: r.height }; });
    assert(pencil.w >= 32 && pencil.h >= 32, `the pencil is ${JSON.stringify(pencil)}, too small for a thumb`);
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
    return `${box.w}x${box.h}, pencil ${pencil.w}px, Save at ${Math.round(reach)}`;
  });

  await run("a template added on another device shows on the next opening of the sheet, without a reload", async () => {
    await openAssistant(page, id);
    await openSheet(page, BOLT);
    const mp = await mobilePage();
    const made = await post(mp, "/assistants/templates", { form: "save", title: `${TAG} from the phone`, text: "sent from the phone" });
    assert(made.status === 200 && made.body.slug, `the phone's save answered ${JSON.stringify(made)}`);
    const navigations = [];
    page.on("framenavigated", (frame) => { if (frame === page.mainFrame()) navigations.push(frame.url()); });
    await closeSheet(page);
    await openSheet(page, BOLT);
    await page.waitForSelector(`${SHEET} [data-template-entry="${made.body.slug}"]`, { timeout: 8000 });
    assert(!navigations.length, `the page loaded again: ${navigations}`);
    return "shown on reopening";
  });

  await run("an assistant's editor tab carries the bolt in its head and opens the same sheet", async () => {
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
      await openSheet(page, `${host} [data-assistant-templates-button]`);
      assert(await page.locator(`${SHEET} [data-template-entry]`).count() >= 1, "the tab's sheet lists nothing");
      await closeSheet(page);
      return `the head reads ${head.join(", ")}`;
    } finally {
      await L.deleteProject(page, project).catch(() => {});
    }
  });

  await require("./assistant-template-picker").pickerChecks({ page, run, mobilePage, id, helpers: { openAssistant, post, read, shown, openSheet, closeSheet, TAG } });
  await dropMine(page).catch(() => {});
}

module.exports = { templateChecks };
