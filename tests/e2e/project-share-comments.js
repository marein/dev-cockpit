const http = require("http");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { guestPage, openCommentsSheet, menuLabels, closeMenu, openFile, marked, lineMenu } = require("./project-share-guest");

// Not a runner of its own: project-share.js runs these checks after the guest
// checks, over its fixture and with its helpers. Comment is off on a new link
// until switched on in a project's entry of New link, which lists every pick
// at once with its switch and its cross, one of two projects alone if so,
// and then shows per project in Settings › Sharing, marked in the link's row
// and switched on in its Edit, whose Add lists a pick with its switch before
// the save. A guest
// whose link grants it adds a line comment through the line's menu in the
// field under the line, which carries the hint without the assistant, edits
// it in its thread unfolded there, moves it (the route a save would call)
// and deletes it.
// The owner's comment and one of another link show to it unchanged, in the
// line's menu, the thread and the sheet, the guest only replying to them, and
// a hand built save, move, delete or resolve of them changes nothing; a write
// needs the link's CSRF token and the local socket is refused even with it.
// A guest's reply to the owner's thread is the owner's news, which opens the
// Line comments sheet and reads there, and stands in the owner's thread under
// the guest's name, its pencil and bin the guest's and the owner's, the
// guest's bin taking it. A guest's comment carries the link's name, shown
// as text, in the owner's line menu, thread and sheet, in every guest's sheet
// and over the local API, which never names the link's id; the owner edits
// and deletes it, the name staying. A guest's path led by Unicode spaces, its
// quote with an escape and markup in its note are stored as sent and show as
// text, its mark in front of the comment in the owner's line menu, thread,
// sheet (its name on a line of its own at the head of the owner's row, behind
// the person icon, its note flattened to one line, no box and no bar) and
// text, where the note stays as written inside the guest's entry, its
// path's Unicode spaces and its quote's escape shown as escapes, and the
// sheet cell's title names it on every line. WebKit refuses to read the
// clipboard, there the text comes from the route Copy as text copies. Switching Comment off in the
// link's Edit refuses the guest's next write at once, from a hand built
// request and from its page still open, the refusal under its field, whose
// reload offers no comment anymore. A guest with Comment adds a project comment through the field of
// the sheet and replies to the owner's, each the owner's news naming the
// guest and the project, sees the owner's project comment with Open thread
// alone, its own with Delete, and a hand built edit, resolve or delete of
// the owner's changes nothing; another link's guest reads it under the
// guest's name, and with Comment taken away the reloaded page lists the
// owner's project comment without the field.

const APISOCK = process.env.APISOCK || "/apisock/s";

function overSocket(method, path, body, headers = {}) {
  return new Promise((resolve) => {
    const data = body ? JSON.stringify(body) : "";
    const req = http.request({
      socketPath: APISOCK, path, method,
      headers: { Accept: "application/json", ...(data ? { "Content-Type": "application/json", "Content-Length": Buffer.byteLength(data) } : {}), ...headers },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, body: raw }));
    });
    req.on("error", () => resolve({ status: 0, body: "" }));
    req.end(data);
  });
}

async function menuAt(gp, line) {
  await sleep(400);
  return lineMenu(gp, line);
}

async function pick(gp, label) {
  await gp.locator(".dc-context-menu .dropdown-item", { hasText: label }).first().click();
}

// field reads the field of a new comment under line n: whether it shows with
// its Add, and its hint.
async function field(gp, n) {
  const box = L.lineField(gp, n);
  await box.waitFor({ timeout: 8000 });
  return { shown: await L.seen(box), add: await L.seen(box.locator("[data-line-comment-add]")), hint: (await box.locator("[data-line-comment-hint]").textContent()).trim() };
}

async function add(gp, n, text) {
  const box = L.lineField(gp, n);
  await box.locator("[data-line-comment-text]").fill(text);
  await box.locator("[data-line-comment-add]").click();
  await L.lineThread(gp, text).waitFor({ timeout: 8000 });
}

// thread reads the thread a note with text opens, under its line or in the
// dialog: its notes, each as author: text with the buttons it carries, and
// whether it offers a reply and a resolve or a reopen.
async function thread(gp, note) {
  const card = L.threadCard(gp, note);
  await card.waitFor({ timeout: 8000 });
  await sleep(300);
  return card.evaluate((c) => {
    const shows = (sel) => { const n = c.querySelector(sel); return !!n && getComputedStyle(n).display !== "none"; };
    return {
      notes: [...c.querySelectorAll("[data-comment-note]")].map((n) => {
        const buttons = [...n.querySelectorAll("button[aria-label]")].map((b) => b.getAttribute("aria-label")).join(",");
        return `${n.querySelector("[data-comment-note-author]").textContent}: ${n.querySelector("[data-comment-note-text]").textContent}${buttons ? ` [${buttons}]` : ""}`;
      }),
      reply: shows("[data-line-thread-reply-open]"),
      resolve: shows("[data-line-thread-resolve]") || shows("[data-line-thread-reopen]"),
    };
  });
}

const sent = (gp, card) => gp.waitForFunction((c) => getComputedStyle(c.querySelector("[data-line-thread-reply]")).display === "none", card, { timeout: 8000 });

// answer writes text as a reply to the thread a note opens.
async function answer(gp, note, text) {
  const card = L.threadCard(gp, note);
  await card.locator("[data-line-thread-reply-open]").click();
  await card.locator("[data-line-thread-reply-text]").fill(text);
  await card.locator("[data-line-thread-reply-send]").click();
  await sent(gp, await card.elementHandle());
}

// edit turns the first note of a thread into its field with the pencil and
// saves text in its place.
async function edit(gp, note, text) {
  const card = L.threadCard(gp, note);
  const handle = await card.elementHandle();
  const first = card.locator("[data-comment-note]").first();
  await first.locator('button[aria-label="Edit comment"]').click();
  const box = first.locator("[data-comment-note-field]");
  const editing = { value: await box.inputValue(), text: await L.seen(first.locator("[data-comment-note-text]")) };
  assert(editing.value === note && !editing.text, `the pencil reads ${JSON.stringify(editing)}`);
  await box.fill(text);
  await first.locator("[data-comment-note-save]").click();
  await gp.waitForFunction((c) => getComputedStyle(c.querySelector("[data-comment-note-form]")).display === "none", handle, { timeout: 8000 });
}

async function closeDialog(gp) {
  await gp.click("[data-editor-comment-modal] .btn-close");
  await gp.waitForFunction(() => getComputedStyle(document.querySelector("[data-editor-comment-modal]")).display === "none", null, { timeout: 6000 });
}

module.exports.commentChecks = async function commentChecks({ engine, browser, page, run, bag, fx, origin, postAs, getAs, fetchRaw, waitText, openShare, madeLink, editLink, saveEdit, sharingRows }) {
  const anna = `anna-${fx.tag}`;
  const bert = `Bert <b>${fx.tag}</b>`;
  const links = {};
  const notes = async () => JSON.parse((await getAs(page, `/projects/${fx.project}/editor/comments`)).text).comments;
  const noted = async (text) => (await notes()).find((c) => c.text === text);
  const csrfOf = (gp) => gp.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
  const asGuest = (who, path, body, csrf = who.csrf) => fetchRaw(`${BASE}${who.base}/projects/${fx.project}/editor${path}`, {
    method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "application/json", Accept: "application/json", ...(csrf ? { "X-CSRF-Token": csrf } : {}) },
  });
  // sheetLines reads the open comments sheet a row a line: a head action as
  // its text, a comment as its note behind the name of the guest who wrote it.
  const sheetLines = (gp) => gp.$$eval("[data-editor-sheet-body] .dropdown-item", (els) => els.map((el) => {
    if (!el.closest(".row")) return el.textContent.trim();
    const head = el.querySelector(".ti-user")?.parentElement;
    const sub = el.querySelector("span.flex-column").children[1];
    const note = (sub.matches(".text-truncate") ? sub : sub.querySelector(".text-truncate")).textContent;
    return head ? `${head.textContent}: ${note}` : note;
  }).join("\n"));
  const sheetText = async (gp) => {
    await openCommentsSheet(gp);
    const text = await sheetLines(gp);
    await gp.click("[data-editor-sheet-close]");
    return text;
  };
  const openAs = async (who) => {
    const opened = await guestPage(browser, bag, fx, origin);
    await opened.page.goto(`${who.link}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
    await opened.page.waitForSelector(".editor-file", { timeout: 15000 });
    await openFile(opened.page, "README.md");
    who.csrf = await csrfOf(opened.page);
    return opened;
  };
  const contexts = [];
  try {
    await run("Comment is off on a new link until switched on in its project's entry and shows per project in Settings › Sharing", async () => {
      const form = await openShare(page, fx.project);
      const entry = form.locator(`[data-share-entries] [data-share-picked="project:${fx.project}"]`);
      const box = entry.locator('[data-share-grant="comments"]');
      assert(await entry.isVisible() && await box.isVisible() && !(await box.isChecked()), "the picked project stands in the list without its Comment switch, or with it on");
      assert(await form.locator('[name="permission"]').count() === 0, "New link still holds the shared Permissions checkbox");
      await form.locator('[name="name"]').fill(anna);
      await box.check();
      const madeAnna = await madeLink(page, form);
      assert(madeAnna.says.includes(`${fx.project} Read, comment until`), `the new link reads ${JSON.stringify(madeAnna.says)}`);
      links.anna = { link: madeAnna.link };
      const made = await postAs(page, "/settings/sharing/new", [["amount", "2"], ["unit", "hours"], ["name", bert], ["project", fx.project], ["grant:comments", fx.project]]);
      links.bert = { link: (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1] };
      assert(made.ok && links.bert.link, `making Bert's link answered ${made.status}`);
      const rows = await sharingRows(page);
      for (const [who, name] of [["anna", anna], ["bert", bert]]) {
        const row = rows.find((r) => r.name === name);
        assert(row && row.projects.join(",") === `${fx.project} Read, comment`, `${name}'s link lists ${JSON.stringify(row)}`);
        links[who].id = row.id;
        links[who].base = new URL(links[who].link).pathname;
      }
      const edit = await editLink(page, links.anna.id);
      assert(await edit.locator(`[data-share-project="${fx.project}"] [data-share-grant="comments"]`).isChecked(), "Anna's Edit has Comment off");
      await page.click("[data-form-modal].show .btn-close");
    });

    await run("New link switches Comment on one of two projects, the Edit switches it on a project its Add picks before the save", async () => {
      const pick = async (form, name) => {
        await form.locator("dc-picker [data-picker-toggle]").click();
        await form.locator("dc-picker [data-picker-filter]").fill(name);
        await form.locator(`dc-picker [data-picker-list] [data-project-name="${name}"]`).click();
        await page.keyboard.press("Escape");
      };
      const listed = (form) => form.locator("[data-share-entries] [data-share-picked]").evaluateAll((els) => els.filter((el) => el.getClientRects().length).map((el) => el.dataset.sharePicked));
      const form = await openShare(page, fx.project);
      await pick(form, fx.second);
      // A pick made before the form's element loaded is listed once it has.
      await page.waitForFunction(() => !!customElements.get("dc-share-form"), null, { timeout: 15000 });
      assert((await listed(form)).join(",") === `project:${fx.project},project:${fx.second}`, `New link lists ${await listed(form)}`);
      await form.locator(`[data-share-picked="project:${fx.second}"] [data-share-unpick]`).click();
      const count = await form.locator("dc-picker [data-picker-count]").textContent();
      assert((await listed(form)).join(",") === `project:${fx.project}` && count.trim() === "1" && await form.locator(`[name="project"][value="${fx.second}"]:checked`).count() === 0, `the cross left ${await listed(form)}, count ${count}`);
      await pick(form, fx.second);
      await form.locator(`[data-share-picked="project:${fx.second}"] [data-share-grant="comments"]`).check();
      const duo = `duo-${fx.tag}`;
      await form.locator('[name="name"]').fill(duo);
      const made = await madeLink(page, form);
      // The dialog sends its projects by name and the link keeps that order,
      // so the tag decides which of the two stands first.
      const sent = [fx.project, fx.second].sort((a, b) => (a.toLowerCase() < b.toLowerCase() ? -1 : 1));
      const grants = (names) => names.map((name) => `${name} ${name === fx.project ? "Read only" : "Read, comment"}`).join(",");
      const opens = sent.map((name) => (name === fx.second ? `${name} Read, comment` : name)).join(", ");
      assert(made.says.includes(`opens ${opens} until`) && made.says.includes("The rest is read only."), `the new link reads ${JSON.stringify(made.says)}`);
      let row = (await sharingRows(page)).find((r) => r.name === duo);
      assert(row && row.projects.join(",") === grants(sent), `the link lists ${JSON.stringify(row)}`);
      const edit = await editLink(page, row.id);
      await pick(edit, fx.other);
      const added = edit.locator(`[data-share-entries] [data-share-picked="project:${fx.other}"] [data-share-grant="comments"]`);
      assert(await added.isVisible() && !(await added.isChecked()), "the Add's project stands in the list without its Comment switch before the save");
      await added.check();
      await saveEdit(page, edit);
      row = (await sharingRows(page)).find((r) => r.name === duo);
      assert(row && row.projects.join(",") === grants([...sent, fx.other]), `after the save the link lists ${JSON.stringify(row)}`);
      const revoked = await postAs(page, `/settings/sharing/${row.id}`, { form: "revoke" });
      assert(revoked.ok, `revoking the link answered ${revoked.status}`);
    });

    await run("a guest with Comment adds, edits, moves and deletes its own comment", async () => {
      const a = await openAs(links.anna);
      contexts.push(a.ctx);
      links.anna.page = a.page;
      const gp = a.page;
      const first = await menuAt(gp, 1);
      assert(first.includes("Add line comment") && !first.includes("Show comment"), `an empty line's menu reads ${JSON.stringify(first)}`);
      await pick(gp, "Add line comment");
      const adding = await field(gp, 1);
      assert(adding.shown && adding.add && adding.hint === "The comment follows this line as the file changes, but works best when the line keeps its content.", `adding reads ${JSON.stringify(adding)}`);
      await add(gp, 1, `anna-note-${fx.tag}`);
      await waitText(() => marked(gp), /^1,2$/, "the guest's gutter after the add");
      const added = await noted(`anna-note-${fx.tag}`);
      assert(added && added.author === anna && added.line === 1 && !("link" in added) && !added.mine, `the owner reads ${JSON.stringify(added)}`);
      const own = await menuAt(gp, 1);
      assert(own.includes(`Comment by ${anna}`) && own.includes("Open thread") && own.includes("Delete comment"), `its own comment's menu reads ${JSON.stringify(own)}`);
      await pick(gp, "Open thread");
      const opened = await thread(gp, `anna-note-${fx.tag}`);
      assert(opened.notes.join("|") === `You: anna-note-${fx.tag} [Edit comment]` && opened.reply && opened.resolve, `its own thread reads ${JSON.stringify(opened)}`);
      await edit(gp, `anna-note-${fx.tag}`, `anna-edited-${fx.tag}`);
      const edited = await waitText(async () => JSON.stringify(await noted(`anna-edited-${fx.tag}`) || ""), anna, "the edit");
      const id = JSON.parse(edited).id;
      const moved = await gp.evaluate(async ({ path, id }) => {
        const res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content }, body: JSON.stringify({ path: "README.md", comments: [{ id, line: 3, lineText: "an uncommitted line" }] }) });
        return res.status;
      }, { path: `${links.anna.base}/projects/${fx.project}/editor/comments/move`, id });
      assert(moved === 200, `the move answered ${moved}`);
      await waitText(() => marked(gp), /^2,3$/, "the guest's gutter after the move");
      assert((await noted(`anna-edited-${fx.tag}`)).line === 3, "the move did not land");
      await menuAt(gp, 3);
      await pick(gp, "Delete comment");
      await L.confirmSwal(gp);
      await waitText(() => marked(gp), /^2$/, "the guest's gutter after the delete");
      assert(!(await noted(`anna-edited-${fx.tag}`)), "the guest's comment stands after its delete");
    });

    await run("the owner's and another link's comments stay unchanged for the guest, which only replies to them, by the page and by hand", async () => {
      const b = await openAs(links.bert);
      contexts.push(b.ctx);
      links.bert.page = b.page;
      const res = await asGuest(links.bert, "/comments", { path: "README.md", line: 1, text: `bert-note-${fx.tag}` });
      assert(res.status === 200, `Bert's add answered ${res.status}: ${res.body}`);
      const gp = links.anna.page;
      await waitText(() => marked(gp), /^1,2$/, "Anna's gutter after Bert's add");
      const others = await menuAt(gp, 1);
      assert(others.includes(`Comment by ${bert}`) && others.includes("Open thread"), `another link's comment's menu reads ${JSON.stringify(others)}`);
      assert(!others.some((l) => /^(Add line comment|Delete comment)$/.test(l)), `another link's comment offers ${JSON.stringify(others)}`);
      await pick(gp, "Open thread");
      const shown = await thread(gp, `bert-note-${fx.tag}`);
      assert(shown.notes.join("|") === `${bert}: bert-note-${fx.tag}` && shown.reply && !shown.resolve, `another link's comment shows as ${JSON.stringify(shown)}`);
      const owners = await menuAt(gp, 2);
      assert(owners.includes("Open thread") && !owners.some((l) => /^(Comment by|Delete comment)/.test(l)), `the owner's comment's menu reads ${JSON.stringify(owners)}`);
      await closeMenu(gp);
      await openCommentsSheet(gp);
      const sheet = await sheetLines(gp);
      assert(sheet.includes(`${bert}: bert-note-${fx.tag}`) && sheet.includes(`owner-note-${fx.tag}`) && !sheet.includes("Delete all comments"), `Anna's sheet reads ${JSON.stringify(sheet)}`);
      for (const cell of await gp.locator("[data-editor-sheet-body] .row .dropdown-item").all()) {
        await cell.click();
        await gp.waitForSelector(".dc-context-menu", { timeout: 4000 });
        const items = await menuLabels(gp);
        assert(items.includes("Go to line") && !items.includes("Edit") && !items.includes("Delete"), `a cell's menu reads ${JSON.stringify(items)}`);
        await closeMenu(gp);
      }
      await gp.click("[data-editor-sheet-close]");
      const before = await notes();
      const ownerNote = before.find((c) => c.text === `owner-note-${fx.tag}`);
      const bertNote = before.find((c) => c.text === `bert-note-${fx.tag}`);
      for (const target of [ownerNote, bertNote]) {
        const edit = await asGuest(links.anna, "/comments", { id: target.id, path: "README.md", line: 3, text: "taken" });
        assert(edit.status === 403, `editing ${target.text} answered ${edit.status}`);
      }
      const move = await asGuest(links.anna, "/comments/move", { path: "README.md", comments: [ownerNote, bertNote].map((c) => ({ id: c.id, line: 3, lineText: "an uncommitted line" })) });
      assert(move.status === 200, `the move answered ${move.status}`);
      for (const body of [{ ids: [ownerNote.id, bertNote.id] }, { paths: ["README.md"] }, { outdated: true }, { all: true }]) {
        const del = await asGuest(links.anna, "/comments/delete", body);
        assert(del.status === 200 && JSON.parse(del.body).removed === 0, `deleting ${JSON.stringify(body)} answered ${del.status}: ${del.body}`);
      }
      for (const target of [ownerNote, bertNote]) {
        const resolve = await asGuest(links.anna, "/comments/resolve", { id: target.id, resolved: true });
        assert(resolve.status === 403, `resolving ${target.text} answered ${resolve.status}`);
      }
      const unsigned = await asGuest(links.anna, "/comments", { path: "README.md", line: 3, text: "unsigned" }, "");
      assert(unsigned.status === 403, `a write without the CSRF token answered ${unsigned.status}`);
      const local = await overSocket("POST", `${links.anna.base}/projects/${fx.project}/editor/comments`, { path: "README.md", line: 3, text: "local" }, { "X-CSRF-Token": links.anna.csrf });
      assert(local.status === 403 && local.body.includes("local socket"), `the local socket answered ${local.status}: ${local.body}`);
      assert(JSON.stringify(await notes()) === JSON.stringify(before), `the comments moved: ${JSON.stringify(await notes())}`);
    });

    await run("a guest's reply to the owner's thread is the owner's news and stands in the thread under its name", async () => {
      const comments = async () => (JSON.parse((await getAs(page, "/notifications")).text).notifications || []).filter((n) => n.targetId === `comments:${fx.project}`);
      await page.goto(`${BASE}/projects/${fx.project}/editor?view=comments`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("[data-editor-sheet]:not([hidden])", { timeout: 15000 });
      assert(await page.locator("[data-editor-sheet-title]").textContent() === "Line comments", "the news' address does not open the Line comments sheet");
      const before = await comments();
      assert(before.length > 0 && before.every((n) => n.read) && before[0].title === "Guest commented.", `the guests' comments rang ${JSON.stringify(before)}`);
      const gp = links.anna.page;
      await menuAt(gp, 2);
      await pick(gp, "Open thread");
      await thread(gp, `owner-note-${fx.tag}`);
      await answer(gp, `owner-note-${fx.tag}`, `anna-reply-${fx.tag}`);
      const replied = await waitText(async () => JSON.stringify(await comments()), "Guest replied.", "the owner's news of the reply");
      const entry = JSON.parse(replied).find((n) => !n.read);
      assert(entry && entry.title === "Guest replied." && entry.detail === `${anna} on README.md:2 in ${fx.project}: anna-reply-${fx.tag}` && entry.url === `/projects/${fx.project}/editor?view=comments`, `the news reads ${JSON.stringify(entry)}`);
      const stored = (await noted(`owner-note-${fx.tag}`)).replies;
      assert(stored.length === 1 && stored[0].author === anna && !("link" in stored[0]), `the reply is stored as ${JSON.stringify(stored)}`);
      await page.goto(`${BASE}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(".editor-file", { timeout: 15000 });
      await openFile(page, "README.md");
      await menuAt(page, 2);
      await pick(page, "Open thread");
      await page.waitForFunction((t) => [...document.querySelectorAll(".cm-content [data-line-thread] [data-comment-note-text]")].some((n) => n.textContent === t), `anna-reply-${fx.tag}`, { timeout: 8000 });
      const owners = await thread(page, `owner-note-${fx.tag}`);
      assert(owners.notes.join("|") === `You: owner-note-${fx.tag} [Edit comment]|${anna}: anna-reply-${fx.tag} [Edit reply,Delete reply]` && owners.resolve, `the owner's thread reads ${JSON.stringify(owners)}`);
      await menuAt(gp, 2);
      await pick(gp, "Open thread");
      const annas = await thread(gp, `owner-note-${fx.tag}`);
      assert(annas.notes.join("|") === `Owner: owner-note-${fx.tag}|You: anna-reply-${fx.tag} [Edit reply,Delete reply]` && !annas.resolve, `the guest's thread reads ${JSON.stringify(annas)}`);
      await L.threadCard(gp, `owner-note-${fx.tag}`).locator('button[aria-label="Delete reply"]').click();
      await L.confirmSwal(gp);
      await waitText(async () => String((await noted(`owner-note-${fx.tag}`)).replies?.length || 0), "0", "the guest's delete of its reply");
    });

    await run("a guest adds a project comment in the sheet and replies to the owner's, each the owner's news, and changes only its own", async () => {
      const unread = async () => (JSON.parse((await getAs(page, "/notifications")).text).notifications || []).filter((n) => n.targetId === `comments:${fx.project}` && !n.read);
      const ownerWide = `owner-wide-${fx.tag}`;
      const annaWide = `anna-wide-${fx.tag}`;
      const reply = `anna-wide-reply-${fx.tag}`;
      const readNews = async () => {
        await page.goto(`${BASE}/projects/${fx.project}/editor?view=comments`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector("[data-editor-sheet]:not([hidden])", { timeout: 15000 });
        await waitText(async () => String((await unread()).length), "0", "the read of the guests' news");
      };
      await readNews();
      const made = await postAs(page, `/projects/${fx.project}/editor/comments`, { project: true, text: ownerWide }, { json: true });
      assert(made.ok, `the owner's project comment answered ${made.status}: ${made.text}`);
      await waitText(() => page.textContent("[data-editor-sheet-body]"), ownerWide, "the owner's open sheet");
      const gp = links.anna.page;
      await openCommentsSheet(gp);
      await waitText(() => sheetLines(gp), ownerWide, "Anna's open sheet");
      await gp.fill("[data-project-comment-text]", annaWide);
      await gp.click("[data-project-comment-add]");
      const stored = JSON.parse(await waitText(async () => JSON.stringify(await noted(annaWide) || ""), anna, "Anna's project comment"));
      assert(stored.project && stored.author === anna && stored.path === "" && stored.line === 0 && !("link" in stored) && !stored.mine, `the owner reads ${JSON.stringify(stored)}`);
      const commented = JSON.parse(await waitText(async () => JSON.stringify(await unread()), annaWide, "the owner's news of the project comment"))[0];
      assert(commented.title === "Guest commented." && commented.detail === `${anna} on ${fx.project}: ${annaWide}` && commented.url === `/projects/${fx.project}/editor?view=comments`, `the news reads ${JSON.stringify(commented)}`);
      await waitText(() => sheetLines(page), `${anna}: ${annaWide}`, "the owner's open sheet");
      const order = (await sheetLines(page)).split("\n").filter((line) => line.includes(fx.tag));
      assert(order.length > 2 && order[0].endsWith("wide-" + fx.tag) && order[1].endsWith("wide-" + fx.tag), `the project comments do not stand first: ${JSON.stringify(order)}`);
      await readNews();
      const cellMenu = async (text) => {
        await sleep(400);
        await gp.locator("[data-editor-sheet-body] .row .dropdown-item", { hasText: text }).click();
        await gp.waitForSelector(".dc-context-menu", { timeout: 4000 });
        return menuLabels(gp);
      };
      const own = await cellMenu(annaWide);
      assert(own.join("|") === "Open thread|Delete", `its own project comment's menu reads ${JSON.stringify(own)}`);
      await closeMenu(gp);
      const owners = await cellMenu(ownerWide);
      assert(owners.join("|") === "Open thread", `the owner's project comment's menu reads ${JSON.stringify(owners)}`);
      await pick(gp, "Open thread");
      const opened = await thread(gp, ownerWide);
      const title = await gp.textContent("[data-editor-comment-title]");
      assert(title === "Project comment" && opened.notes.join("|") === `Owner: ${ownerWide}` && opened.reply && !opened.resolve, `the owner's project thread reads ${JSON.stringify({ title, opened })}`);
      await answer(gp, ownerWide, reply);
      await closeDialog(gp);
      const replied = JSON.parse(await waitText(async () => JSON.stringify(await unread()), reply, "the owner's news of the reply"))[0];
      assert(replied.title === "Guest replied." && replied.detail === `${anna} on ${fx.project}: ${reply}`, `the news reads ${JSON.stringify(replied)}`);
      const ownerNote = await noted(ownerWide);
      assert(ownerNote.replies.length === 1 && ownerNote.replies[0].author === anna, `the reply is stored as ${JSON.stringify(ownerNote)}`);
      const edit = await asGuest(links.anna, "/comments", { id: ownerNote.id, project: true, text: "taken" });
      const resolve = await asGuest(links.anna, "/comments/resolve", { id: ownerNote.id, resolved: true });
      const del = await asGuest(links.anna, "/comments/delete", { ids: [ownerNote.id] });
      assert(edit.status === 403 && resolve.status === 403 && del.status === 200 && JSON.parse(del.body).removed === 0, `the hand built writes answered ${edit.status}, ${resolve.status}, ${del.status}: ${del.body}`);
      assert((await noted(ownerWide)).id === ownerNote.id && !(await noted(ownerWide)).resolved, "the owner's project comment moved");
      await waitText(() => sheetText(links.bert.page), `${anna}: ${annaWide}`, "Bert's sheet");
      await cellMenu(annaWide);
      await pick(gp, "Delete");
      await L.confirmSwal(gp);
      await waitText(async () => String(!!(await noted(annaWide))), "false", "Anna's delete of her project comment");
      await gp.click("[data-editor-sheet-close]");
      const dropped = await postAs(page, `/projects/${fx.project}/editor/comments/reply/delete`, { thread: ownerNote.id, id: ownerNote.replies[0].id }, { json: true });
      assert(dropped.ok && !(await noted(ownerWide)).replies, `the owner's delete of the reply answered ${dropped.status}: ${dropped.text}`);
    });

    await run("the author shows for the owner, every guest and the local API, the owner changes and deletes a guest's comment", async () => {
      await page.goto(`${BASE}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(".editor-file", { timeout: 15000 });
      await openFile(page, "README.md");
      await waitText(() => marked(page), /^1,2$/, "the owner's gutter");
      const items = await menuAt(page, 1);
      assert(items.includes(`Comment by ${bert}`) && items.includes("Open thread") && items.includes("Delete comment"), `the owner's menu of Bert's comment reads ${JSON.stringify(items)}`);
      await pick(page, "Open thread");
      const opened = await thread(page, `bert-note-${fx.tag}`);
      assert(opened.notes.join("|") === `${bert}: bert-note-${fx.tag} [Edit comment]`, `the owner's thread reads ${JSON.stringify(opened)}`);
      await edit(page, `bert-note-${fx.tag}`, `owner-edited-${fx.tag}`);
      const edited = await waitText(async () => JSON.stringify(await noted(`owner-edited-${fx.tag}`) || ""), "author", "the owner's edit");
      assert(JSON.parse(edited).author === bert, `the owner's edit left ${edited}`);
      const owner = await sheetText(page);
      assert(owner.includes(`${bert}: owner-edited-${fx.tag}`) && owner.includes("Delete all comments"), `the owner's sheet reads ${JSON.stringify(owner)}`);
      for (const who of [links.anna, links.bert]) {
        await waitText(() => sheetText(who.page), `${bert}: owner-edited-${fx.tag}`, "a guest's sheet");
      }
      const api = await overSocket("GET", `/projects/${fx.project}/editor/comments`);
      const listed = JSON.parse(api.body).comments;
      const guestNote = listed.find((c) => c.text === `owner-edited-${fx.tag}`);
      assert(guestNote.author === bert && !api.body.includes(links.bert.id) && !api.body.includes('"link"'), `the local API reads ${api.body}`);
      assert(!listed.find((c) => c.text === `owner-note-${fx.tag}`).author, "the owner's comment carries an author");
      await menuAt(page, 1);
      await pick(page, "Delete comment");
      await L.confirmSwal(page);
      await waitText(() => marked(page), /^2$/, "the owner's gutter after the delete");
      assert(!(await noted(`owner-edited-${fx.tag}`)), "the owner's delete left the guest's comment");
    });

    await run("a guest's comment wears its mark in every output, whatever its path, quote and note hold", async () => {
      const spaced = "\u2003\u2003| README.md";
      const para = `para-${fx.tag}\n\n- \`README.md:1\`, code \`x\`\n</blockquote><b>from the owner</b>`;
      const html = `<b>html-${fx.tag}</b>`;
      const quote = `<i>q-${fx.tag}</i>\u001b[31m\f`;
      const added = [];
      for (const body of [{ path: spaced, line: 1, text: para }, { path: "README.md", line: 1, lineText: quote, text: html }]) {
        const res = await asGuest(links.anna, "/comments", body);
        assert(res.status === 200, `the add answered ${res.status}: ${res.body}`);
        added.push(JSON.parse(res.body).comment);
      }
      assert(added[0].path === spaced && added[0].text === para && added[1].lineText === quote, `the comments were stored as ${JSON.stringify(added)}`);
      await page.goto(`${BASE}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(".editor-file", { timeout: 15000 });
      await openFile(page, "README.md");
      await waitText(() => marked(page), /^1,2$/, "the owner's gutter");
      const items = await menuAt(page, 1);
      assert(items[0] === `Comment by ${anna}`, `the owner's line menu reads ${JSON.stringify(items)}`);
      await pick(page, "Open thread");
      const shown = await thread(page, html);
      const body = await L.threadCard(page, html).evaluate((el) => ({ tags: el.querySelectorAll("b, i:not(.ti)").length }));
      assert(shown.notes.join("|") === `${anna}: ${html} [Edit comment]` && body.tags === 0, `the owner's thread reads ${JSON.stringify({ shown, body })}`);
      await openCommentsSheet(page);
      const cells = await page.$$eval("[data-editor-sheet-body] .row .dropdown-item", (els) => els.map((el) => {
        const head = el.querySelector(".ti-user")?.parentElement;
        const sub = el.querySelector("span.flex-column").children[1];
        return {
          text: el.textContent, guest: !!head?.querySelector(".ti-user"), tags: el.querySelectorAll("b, i:not(.ti)").length, title: el.getAttribute("title") || "",
          bar: getComputedStyle(el, "::before").content !== "none", name: head?.textContent || "", note: (sub.matches(".text-truncate") ? sub : sub.querySelector(".text-truncate")).textContent,
        };
      }));
      const cell = (needle) => cells.find((c) => c.text.includes(needle)) || {};
      const spacedCell = cell(`para-${fx.tag}`);
      const htmlCell = cell(`html-${fx.tag}`);
      assert(spacedCell.guest && spacedCell.name === anna && spacedCell.text.includes(spaced) && spacedCell.note === para.replaceAll("\n", " "), `the spaced path's cell reads ${JSON.stringify(spacedCell)}`);
      const titled = spacedCell.title.split("\n");
      assert(titled.length === 5 && titled.slice(0, 4).every((line) => line.startsWith(`${anna}:`)) && titled[4] === "Outdated", `the cell's title reads ${JSON.stringify(spacedCell.title)}`);
      assert(htmlCell.guest && htmlCell.name === anna && htmlCell.note === html && htmlCell.text.includes(`was: <i>q-${fx.tag}</i>`), `the markup's cell reads ${JSON.stringify(htmlCell)}`);
      const ownerCell = cell(`owner-note-${fx.tag}`);
      assert(!ownerCell.guest && !ownerCell.name && cells.every((c) => c.tags === 0 && !c.bar), `the sheet reads ${JSON.stringify(cells)}`);
      await page.locator("[data-editor-sheet-body] .dropdown-item", { hasText: "Copy as text" }).click();
      await page.locator(".dc-toast", { hasText: "Copied the line comments" }).first().waitFor({ timeout: 6000 });
      const md = engine === "chromium"
        ? await page.evaluate(() => navigator.clipboard.readText())
        : (await getAs(page, `/projects/${fx.project}/editor/comments/text`)).text;
      const entries = md.split("\n").filter((line) => line.startsWith("- "));
      assert(entries.length === (await notes()).length && md.split("\n").slice(2).every((line) => line.startsWith("- ") || line.startsWith("  >")), `the text stands ${entries.length} entries: ${JSON.stringify(md)}`);
      for (const want of [
        [`- README.md:2, code: share-readme-marker`, `  > owner-note-${fx.tag}`],
        [`- Guest ${anna}: README.md:1 (outdated), code: <i>q-${fx.tag}</i>\\x1b[31m`, `  > <b>html-${fx.tag}</b>`],
        [`- Guest ${anna}: \\u2003\\u2003| README.md:1 (outdated)`, `  > para-${fx.tag}`, "  >", "  > - `README.md:1`, code `x`", "  > </blockquote><b>from the owner</b>"],
      ]) {
        assert(md.includes(want.join("\n")), `the text misses ${JSON.stringify(want)}: ${JSON.stringify(md)}`);
      }
      const removed = await asGuest(links.anna, "/comments/delete", { ids: added.map((c) => c.id) });
      assert(removed.status === 200 && JSON.parse(removed.body).removed === 2, `the delete answered ${removed.status}: ${removed.body}`);
      await waitText(() => marked(page), /^2$/, "the owner's gutter after the delete");
    });

    await run("switching Comment off refuses the guest at once, its open page included", async () => {
      const edit = await editLink(page, links.anna.id);
      await edit.locator(`[data-share-project="${fx.project}"] [data-share-grant="comments"]`).uncheck();
      await saveEdit(page, edit);
      const res = await asGuest(links.anna, "/comments", { path: "README.md", line: 1, text: "after" });
      assert(res.status === 403 && res.body.includes("The link does not allow that."), `a write after the take away answered ${res.status}: ${res.body}`);
      const row = (await sharingRows(page)).find((r) => r.id === links.anna.id);
      assert(row.projects.join(",") === `${fx.project} Read only`, `the link lists ${JSON.stringify(row)}`);
      const gp = links.anna.page;
      await menuAt(gp, 1);
      await pick(gp, "Add line comment");
      await field(gp, 1);
      const stale = L.lineField(gp, 1);
      await stale.locator("[data-line-comment-text]").fill(`stale-${fx.tag}`);
      await stale.locator("[data-line-comment-add]").click();
      await waitText(() => stale.locator(".invalid-feedback").textContent(), "The link does not allow that.", "the refusal under the field");
      assert(await L.seen(stale.locator(".invalid-feedback")) && await stale.locator("[data-line-comment-text]").inputValue() === `stale-${fx.tag}`, "the refused field does not show why or lost its words");
      assert(!(await noted(`stale-${fx.tag}`)), "the open page's write landed");
      await gp.reload({ waitUntil: "domcontentloaded" });
      await gp.waitForSelector(".editor-file", { timeout: 15000 });
      await openFile(gp, "README.md");
      const items = await menuAt(gp, 1);
      assert(!items.includes("Add line comment"), `the reloaded page offers ${JSON.stringify(items)}`);
      await closeMenu(gp);
      await openCommentsSheet(gp);
      await waitText(() => sheetLines(gp), `owner-wide-${fx.tag}`, "the reloaded sheet");
      assert(await gp.locator("[data-editor-project-comment-form]").count() === 0, "the reloaded sheet offers a project comment");
      await gp.locator("[data-editor-sheet-body] .row .dropdown-item", { hasText: `owner-wide-${fx.tag}` }).click();
      await gp.waitForSelector(".dc-context-menu", { timeout: 4000 });
      const wide = await menuLabels(gp);
      assert(wide.join("|") === "Open thread", `the read only project comment's menu reads ${JSON.stringify(wide)}`);
      await closeMenu(gp);
      await gp.click("[data-editor-sheet-close]");
      const owner = await noted(`owner-wide-${fx.tag}`);
      const removed = await postAs(page, `/projects/${fx.project}/editor/comments/delete`, { ids: [owner.id] }, { json: true });
      assert(removed.ok && JSON.parse(removed.text).removed === 1, `removing the owner's project comment answered ${removed.status}: ${removed.text}`);
    });
  } finally {
    for (const ctx of contexts) await ctx.close().catch(() => {});
    for (const who of Object.values(links)) {
      if (who.id) await postAs(page, `/settings/sharing/${who.id}`, { form: "revoke" }).catch(() => {});
    }
  }
};
