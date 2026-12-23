const http = require("http");
const https = require("https");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// Write on an assistant of a shared link (share.Write, POST
// /share/<token>/assistants/<id>, dc-share-chat with @dc/share-composer),
// chromium. The owner grants it per assistant in New link and in Edit, off at
// first, under a line that says what comes with it, a project beside it keeps
// Comment alone, and the list and the created link name the grant. The guest,
// on a phone beside the owner's desktop, writes into a message box of their
// own: Enter breaks the line on touch and sends on a desktop, the message
// stands live in both threads under the link's name, the answer streams to
// both, the next message waits while the turn runs. The assistant reads the
// link's name and that they speak as the user. Each message is news for the
// owner once, with the link's name. The owner's unsent words never reach the
// guest and outlast the guest's sends, the guest's own outlast a reload. The
// other assistant of the link takes nothing. A hand built request reaches no
// other action of the owner's form, no local call writes through a link. With
// Write taken away, the assistant off the link and the link revoked the next
// send is refused in a sentence under the box and its words stay. A message
// or comment whose body the guest holds back until Write, Comment or the link
// is gone is refused like one sent then. An answer and a compaction the owner
// stops read You to the owner and name nobody to the guest.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME), its local API socket mounted (APISOCK, default /apisock/s). It
// removes what it makes. Under a minute.

const APISOCK = process.env.APISOCK || "/apisock/s";
const TAG = Date.now().toString(36).slice(-5);
const PROJECT = `awrite${TAG}`;
const GUEST = `Anna ${TAG}`;
const DENIED = "The link does not let you write to this assistant.";
const GONE = "This conversation is no longer shared.";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };

const postAs = (page, path, body) => page.evaluate(async ({ path, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { path, body });

async function newAssistant(page, title) {
  const made = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text);
  await postAs(page, `/assistants/${made.id}`, { form: "rename", title });
  return made.id;
}

function overSocket(path, form, headers) {
  return new Promise((resolve) => {
    const data = new URLSearchParams(form).toString();
    const req = http.request({ socketPath: APISOCK, path, method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), ...headers } }, (res) => {
      res.resume();
      res.on("end", () => resolve(res.statusCode));
    });
    req.on("error", () => resolve(0));
    req.end(data);
  });
}

function bare(url) {
  return new Promise((resolve, reject) => {
    https.get(url, { rejectUnauthorized: false }, (res) => { res.resume(); resolve(res.statusCode); }).on("error", reject);
  });
}

// held starts a POST of a guest and keeps its body back until finish, which
// answers the status and the words of the answer.
async function held(link, path, type, body) {
  const url = new URL(link + path);
  const token = await fetchCsrf(link);
  let req;
  const answered = new Promise((resolve, reject) => {
    req = https.request(url, { method: "POST", rejectUnauthorized: false, headers: { "Content-Type": type, "Content-Length": Buffer.byteLength(body), Accept: "application/json", "X-CSRF-Token": token } }, (res) => {
      let text = "";
      res.on("data", (chunk) => { text += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, text }));
    });
    req.on("error", reject);
    req.write(body.slice(0, 5));
  });
  await sleep(300);
  return () => { req.end(body.slice(5)); return answered; };
}

function fetchCsrf(link) {
  const read = (url) => new Promise((resolve, reject) => {
    https.get(url, { rejectUnauthorized: false }, (res) => {
      if (res.headers.location) { res.resume(); resolve(read(new URL(res.headers.location, url))); return; }
      let text = "";
      res.on("data", (chunk) => { text += chunk; });
      res.on("end", () => resolve(text.match(/name="csrf-token" content="([^"]+)"/)?.[1] || ""));
    }).on("error", reject);
  });
  return read(new URL(link));
}

// thread reads the messages a surface shows: who, in which state, the words.
const thread = (p) => p.$$eval("[data-assistant-message]", (els) => els.map((el) => ({
  id: el.dataset.messageId, role: el.dataset.role, state: el.dataset.state,
  from: el.querySelector("dc-message-from")?.textContent.trim() || "",
  who: el.querySelector(".fw-medium")?.textContent.trim() || "",
  waiting: el.querySelector("[data-assistant-queued]")?.textContent.trim() || "",
  text: el.querySelector("[data-assistant-text]")?.innerText.trim() || "",
})));

// until waits for a reading of the thread that holds, and tells the last one.
async function until(p, holds, what, ms = 15000) {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await thread(p);
    if (holds(seen)) return seen;
    await sleep(100);
  } while (Date.now() < end);
  throw new Error(`${what}: ${JSON.stringify(seen.slice(-4))}`);
}

const refusal = (p) => p.locator("[data-share-refused]").evaluate((el) => (el.getClientRects().length ? el.textContent : ""));

L.runFeature("assistant-share-write", async ({ browser, page, run, bag }) => {
  const fx = {};
  const guest = async (options = {}) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 }, ...options });
    const p = await ctx.newPage();
    L.wirePage(p, bag);
    return p;
  };
  const news = () => page.evaluate(async (id) => (await (await fetch("/notifications", { headers: { Accept: "application/json" } })).json()).notifications.filter((n) => n.targetId === id), fx.a);
  const refusedSend = async (gp, words, want) => {
    await gp.fill("[data-share-input]", words);
    await gp.click("[data-share-send]");
    await gp.waitForFunction((s) => document.querySelector("[data-share-refused]")?.textContent === s, want, { timeout: 8000 })
      .catch(async () => { throw new Error(`the refusal reads ${JSON.stringify(await refusal(gp))}, want ${want}`); });
    assert(await refusal(gp) === want && await gp.inputValue("[data-share-input]") === words, "the refusal is unseen or the words left the box");
  };
  const edit = async (change) => {
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    await page.locator("[data-share-row]", { hasText: GUEST }).locator("[data-share-edit]").click();
    const form = page.locator("[data-form-modal].show [data-share-edit-form]");
    await form.waitFor({ state: "visible", timeout: 10000 });
    await change(form);
    await form.locator("[data-share-save]").click();
    await form.waitFor({ state: "detached", timeout: 10000 });
  };
  try {
    await run("Write stands on every assistant of New link, off, with what comes with it, and never on a project", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      await L.createProject(page, PROJECT);
      fx.a = await newAssistant(page, `writer ${TAG}`);
      fx.b = await newAssistant(page, `reader ${TAG}`);
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      await page.click("[data-share-new-link]");
      const form = page.locator("[data-form-modal].show [data-share-new]");
      await form.waitFor({ state: "visible", timeout: 10000 });
      await form.locator('[name="name"]').fill(GUEST);
      for (const query of [PROJECT, `writer ${TAG}`, `reader ${TAG}`]) {
        await form.locator("[data-picker-toggle]").click();
        await form.locator("[data-picker-filter]").fill(query);
        await page.keyboard.press("Enter");
        await page.keyboard.press("Escape");
      }
      const entries = await form.locator("[data-share-picked]").evaluateAll((els) => els.map((el) => ({
        key: el.dataset.sharePicked, warns: [...el.querySelectorAll("[data-share-warning]")].filter((w) => w.getClientRects().length).map((w) => w.textContent),
        switches: [...el.querySelectorAll("[data-share-grant]")].map((s) => `${s.name}:${s.checked}`).join(),
      })));
      for (const e of entries) {
        const helper = e.key.startsWith("assistant:");
        assert(e.switches === (helper ? "grant:write:false" : "grant:comments:false"), `${e.key} offers ${e.switches}`);
        assert(e.warns.join() === (helper ? "With Write, the guest can pick the assistant's models, change and delete its files and have it run anything it can run on this host." : ""), `${e.key} says ${e.warns}`);
      }
      assert(entries.length === 3, `the list holds ${entries.length} entries`);
      await form.locator(`[data-share-assistant="${fx.a}"] label`, { hasText: "Write" }).click();
      await form.locator('button[type="submit"]').click();
      const field = page.locator("[data-form-modal].show [data-share-url]");
      await field.waitFor({ state: "visible", timeout: 10000 });
      fx.link = await field.inputValue();
      const grants = await page.locator("[data-share-created-grants]").allTextContents();
      assert(grants.join() === "Read, write", `the created link names ${grants}`);
      await page.click("[data-share-created] .btn-primary");
      const row = page.locator("[data-share-row]", { hasText: GUEST });
      await row.waitFor({ state: "visible", timeout: 10000 });
      const marks = await row.locator("[data-share-grant]").evaluateAll((els) => els.map((el) => `${el.closest("[data-share-assistant]")?.dataset.shareAssistant}:${el.getAttribute("aria-label")}`));
      assert(marks.join() === `${fx.a}:Write`, `the list marks ${marks}`);
      fx.id = await row.getAttribute("data-share-row");
    });

    await run("a form built by hand grants no Write on a project and no Comment on an assistant", async () => {
      const base = [["name", "forged"], ["amount", "1"], ["unit", "hours"], ["project", PROJECT], ["assistant", fx.b]];
      for (const grant of [["grant:write", PROJECT], ["grant:comments", fx.b]]) {
        const made = await postAs(page, "/settings/sharing/new?modal=1", [...base, grant]);
        const saved = await postAs(page, `/settings/sharing/${fx.id}?modal=1`, [["form", "save"], ["resource", `project:${PROJECT}`], ["resource", `assistant:${fx.b}`], grant]);
        assert(made.status === 400 && saved.status === 400 && made.text.includes("A link cannot allow that."), `${grant} answered ${made.status} and ${saved.status}`);
      }
      await page.reload({ waitUntil: "domcontentloaded" });
      assert(!(await page.locator("[data-share-row]", { hasText: "forged" }).count()), "a forged link was made");
    });

    await run("a message of the guest's phone stands live in both threads under the link's name and the answer streams to both", async () => {
      await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      await page.fill("[data-assistant-input]", `OWNERS_DRAFT ${TAG}`);
      await sleep(600);
      const gp = fx.gp = await guest(PHONE);
      const bodies = [];
      gp.on("response", (res) => { if (res.request().resourceType() !== "eventsource") res.text().then((t) => bodies.push(t), () => {}); });
      fx.bodies = bodies;
      await gp.goto(`${fx.link}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector("[data-share-input]", { state: "visible", timeout: 10000 });
      assert(!(await gp.$("[data-template-open], [data-assistant-talk-hint], dc-template-picker, [data-assistant-cancel]")), "an owner's control stands at the guest's box");
      await gp.tap("[data-share-input]");
      for (const line of ["ECHO_ANSWER", "first", "second", "third", "fourth", "fifth"]) {
        await gp.keyboard.type(line);
        await gp.keyboard.press("Enter");
      }
      assert((await thread(gp)).length === 0, "Enter sent on touch");
      await gp.tap("[data-share-send]");
      const started = (seen) => seen.length === 2 && seen[0].from === GUEST && seen[0].text.startsWith("ECHO_ANSWER") && seen[1].state === "streaming" && seen[1].text.includes("first") && !seen[1].text.includes("fifth");
      await Promise.all([until(gp, started, "the guest's thread"), until(page, started, "the owner's thread")]);
      assert(await gp.inputValue("[data-share-input]") === "", "the sent words stay in the box");
      await gp.fill("[data-share-input]", "SHOW_PROMPT please");
      await gp.tap("[data-share-send]");
      const waits = (seen) => seen.some((m) => m.text === "SHOW_PROMPT please" && m.state === "queued" && m.waiting === "Waiting" && m.from === GUEST);
      await Promise.all([until(gp, waits, "the guest's waiting message"), until(page, waits, "the owner's waiting message")]);
      const done = (seen) => seen.length === 4 && seen.every((m) => m.state === "complete") && seen[1].text.includes("fifth");
      await Promise.all([until(gp, done, "the guest's end"), until(page, done, "the owner's end")]);
    });

    await run("the assistant reads the link's name and that the guest speaks as the user", async () => {
      const prompt = await page.evaluate(async (id) => (await fetch(`/assistants/${id}/media/assistant-files/prompt.txt`)).text(), fx.a);
      assert(prompt.includes(`From a shared link, by "${GUEST}", who speaks as the user.`) && prompt.includes("SHOW_PROMPT please"), `the prompt reads ${JSON.stringify(prompt.slice(0, 300))}`);
    });

    await run("the owner's unsent words stay and never reach the guest", async () => {
      assert(await page.inputValue("[data-assistant-input]") === `OWNERS_DRAFT ${TAG}`, "the guest's send emptied the owner's box");
      await page.reload({ waitUntil: "domcontentloaded" });
      assert(await page.inputValue("[data-assistant-input]") === `OWNERS_DRAFT ${TAG}`, "the stored draft is gone");
      await fx.gp.reload({ waitUntil: "domcontentloaded" });
      await sleep(500);
      assert(fx.bodies.length > 3 && !fx.bodies.some((b) => b.includes("OWNERS_DRAFT")), "the owner's draft reached the guest");
      assert(!fx.bodies.some((b) => b.includes(fx.id)), "the link's id reached the guest");
    });

    await run("the guest's unsent words outlast a reload, a sent message leaves none", async () => {
      const gp = fx.gp;
      await gp.fill("[data-share-input]", "half a\nthought");
      await gp.reload({ waitUntil: "domcontentloaded" });
      await gp.waitForFunction(() => document.querySelector("[data-share-input]")?.value === "half a\nthought", null, { timeout: 8000 });
      const box = await gp.locator("[data-share-input]").boundingBox();
      assert(box.height > 50, `the box of two lines is ${box.height}px high`);
      await gp.fill("[data-share-input]", "MAGIC");
      const before = (await thread(gp)).length;
      await gp.tap("[data-share-send]");
      await until(gp, (seen) => seen.length === before + 2 && seen[before + 1].state === "complete", "the answer");
      await gp.reload({ waitUntil: "domcontentloaded" });
      await gp.waitForSelector("[data-share-input]");
      await sleep(400);
      assert(await gp.inputValue("[data-share-input]") === "", "the sent words came back");
    });

    await run("each message is news for the owner once, with the link's name, on the assistant's row", async () => {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      await postAs(page, "/notifications/read", { all: "1" });
      const gp = fx.gp;
      for (const words of ["STREAM_PARAGRAPH news one", "news two"]) {
        await gp.fill("[data-share-input]", words);
        await gp.tap("[data-share-send]");
        await gp.waitForFunction(() => document.querySelector("[data-share-input]").value === "", null, { timeout: 8000 });
        const [entry, ...rest] = (await news()).filter((n) => !n.read);
        assert(entry && !rest.length && entry.title === "Guest wrote a message." && entry.detail === `${GUEST} to writer ${TAG}: ${words}` && entry.url.includes("#message-"), `the news reads ${JSON.stringify([entry, ...rest])}`);
      }
      await page.waitForFunction((words) => [...document.querySelectorAll(".toast")].some((t) => t.textContent.includes(words)), "news two", { timeout: 8000 });
      await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await until(page, (seen) => seen.at(-1).state === "complete" && seen.at(-1).role === "assistant", "the last answer");
      await sleep(800);
      assert((await news()).every((n) => n.read), "the open thread left the news unread");
    });

    await run("on a desktop Enter sends, Shift and Enter break the line and the focus stays in the box", async () => {
      const gp = fx.desk = await guest();
      await gp.goto(`${fx.link}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await gp.waitForFunction(() => document.activeElement?.matches("[data-share-input]"), null, { timeout: 8000 });
      await gp.keyboard.type("MAGIC one");
      await gp.keyboard.press("Shift+Enter");
      await gp.keyboard.type("two");
      await gp.keyboard.press("Enter");
      await until(gp, (seen) => seen.at(-2)?.text === "MAGIC one\ntwo" && seen.at(-2).from === GUEST, "the sent lines");
      assert(await gp.evaluate(() => document.activeElement?.matches("[data-share-input]") && !document.activeElement.value), "the focus left the box or the words stayed");
      await gp.keyboard.press("Enter");
      await sleep(300);
      assert((await refusal(gp)) === "", "an empty box says something");
    });

    await run("the owner's message reads Owner to the guest and You to the owner", async () => {
      await page.fill("[data-assistant-input]", "MAGIC of the owner");
      await page.keyboard.press("Enter");
      const holds = (who) => (seen) => seen.some((m) => m.text === "MAGIC of the owner" && !m.from && m.who === who);
      await Promise.all([until(page, holds("You"), "the owner's thread"), until(fx.desk, holds("Owner"), "the guest's thread")]);
    });

    await run("the other assistant of the link offers no box and refuses a hand built send, like every other action and the socket", async () => {
      const gp = fx.desk;
      const before = (await thread(gp)).length;
      const at = new URL(fx.link).pathname;
      const other = await guest();
      await other.goto(`${fx.link}/assistants/${fx.b}`, { waitUntil: "domcontentloaded" });
      assert(!(await other.$("[data-share-composer]")) && (await other.textContent(".dc-work-head")).includes("Read only"), "the read only assistant offers a box");
      const sent = await postAs(other, `${at}/assistants/${fx.b}`, { form: "message", message: "MAGIC" });
      assert(sent.status === 403 && sent.text.includes(DENIED), `the read only assistant answered ${sent.status} ${sent.text}`);
      for (const form of ["delete", "rename", "retry", "pin", "draft", "answers-draft", "new"]) {
        const res = await postAs(gp, `${at}/assistants/${fx.a}`, { form, title: "taken", message: "x" });
        assert(res.status === 400, `form=${form} answered ${res.status}`);
      }
      const csrf = await gp.getAttribute('meta[name="csrf-token"]', "content");
      const local = await overSocket(`${at}/assistants/${fx.a}`, { form: "message", message: "MAGIC" }, { "X-CSRF-Token": csrf });
      assert(local === 403 || local === 404, `the socket answered ${local}`);
      await other.goto(`${fx.link}/assistants/${fx.b}`, { waitUntil: "domcontentloaded" });
      assert((await thread(other)).length === 0 && (await thread(gp)).length === before && (await page.textContent("[data-assistant-title]")).trim() === `writer ${TAG}`, "a refused request changed something");
      await other.context().close();
    });

    await run("an answer and a compaction the owner stops read You to the owner and name nobody to the guest", async () => {
      const gp = fx.gp;
      const wording = (p) => p.$$eval('[data-assistant-message][data-state="cancelled"]', (els) => els.map((el) => (el.querySelector("[data-assistant-error]") || el.querySelector("[data-assistant-compact-line]"))?.innerText.trim()));
      const reads = async (p, want, who) => {
        const end = Date.now() + 15000;
        let seen;
        do { seen = (await wording(p)).join("|"); if (seen === want) return; await sleep(100); } while (Date.now() < end);
        throw new Error(`the ${who} reads ${seen}, want ${want}`);
      };
      const stop = async () => {
        await page.locator("[data-assistant-cancel]").waitFor({ state: "visible", timeout: 10000 });
        await page.click("[data-assistant-cancel]");
      };
      await gp.fill("[data-share-input]", "SLOW");
      await gp.tap("[data-share-send]");
      await until(gp, (seen) => seen.at(-1).state === "streaming", "the running answer");
      await stop();
      await reads(page, "You stopped this answer.", "owner");
      await reads(gp, "This answer was stopped.", "guest");
      await gp.fill("[data-share-input]", "COMPACT_LONG");
      await gp.tap("[data-share-send]");
      await until(page, (seen) => seen.at(-1).state === "complete" && seen.at(-2).text === "COMPACT_LONG", "the turn before the compaction");
      const compact = await postAs(page, `/assistants/${fx.a}`, { form: "compact" });
      assert(compact.status < 400, `the compaction answered ${compact.status} ${compact.text}`);
      await stop();
      await reads(page, "You stopped this answer.|You stopped the compaction.", "owner");
      await reads(gp, "This answer was stopped.|The compaction was stopped.", "guest");
      await gp.reload({ waitUntil: "domcontentloaded" });
      await reads(gp, "This answer was stopped.|The compaction was stopped.", "guest after a reload");
    });

    await run("a message and a comment held back past their grant or their link are refused and change nothing", async () => {
      const made = [];
      const link = async (name) => {
        const res = await postAs(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["project", PROJECT], ["assistant", fx.a], ["grant:write", fx.a], ["grant:comments", PROJECT]]);
        const url = res.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)?.[0];
        assert(url, `making ${name} answered ${res.status}`);
        await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
        const id = await page.locator("[data-share-row]", { hasText: `${name} ${TAG}` }).getAttribute("data-share-row");
        made.push(id);
        return { id, url: BASE + new URL(url).pathname };
      };
      const message = (url) => held(url, `/assistants/${fx.a}`, "application/x-www-form-urlencoded", "form=message&message=MAGIC+held+back");
      const comment = (url) => held(url, `/projects/${PROJECT}/editor/comments`, "application/json", JSON.stringify({ project: true, text: "held back" }));
      try {
        const kept = await link("kept");
        const go = await message(kept.url);
        const went = await go();
        assert(went.status === 200, `a late message under a standing grant answered ${went.status} ${went.text}`);
        const note = await (await comment(kept.url))();
        assert(note.status === 200, `a late comment under a standing grant answered ${note.status} ${note.text}`);

        const dropped = await link("dropped");
        const [late, lateNote] = [await message(dropped.url), await comment(dropped.url)];
        const saved = await postAs(page, `/settings/sharing/${dropped.id}?modal=1`, [["form", "save"], ["resource", `project:${PROJECT}`], ["resource", `assistant:${fx.a}`]]);
        assert(saved.status < 400, `taking the grants away answered ${saved.status} ${saved.text.slice(0, 200)}`);
        const [denied, deniedNote] = [await late(), await lateNote()];
        assert(denied.status === 403 && denied.text.includes(DENIED) && deniedNote.status === 403, `after the grants went: ${JSON.stringify([denied, deniedNote])}`);

        const revoked = await link("revoked");
        const [gone, goneNote] = [await message(revoked.url), await comment(revoked.url)];
        await postAs(page, `/settings/sharing/${revoked.id}`, { form: "revoke" });
        const answers = [await gone(), await goneNote()];
        assert(answers.every((a) => a.status === 404), `after the revoke: ${JSON.stringify(answers)}`);

        await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
        await sleep(500);
        const took = (await thread(page)).filter((m) => m.text === "MAGIC held back").length;
        const notes = await page.evaluate(async (name) => (await (await fetch(`/projects/${name}/editor/comments`)).json()).comments.filter((c) => c.text === "held back").length, PROJECT);
        assert(took === 1 && notes === 1, `the thread took ${took} held messages, the project ${notes} held comments`);
      } finally {
        for (const id of made) await postAs(page, `/settings/sharing/${id}`, { form: "revoke" }).catch(() => {});
      }
    });

    await run("with Write taken away in Edit the next send is refused in a sentence and its words stay", async () => {
      await edit(async (form) => {
        const box = form.locator(`[data-share-assistant="${fx.a}"] [data-share-grant="write"]`);
        assert(await box.isChecked() && !(await form.locator(`[data-share-assistant="${fx.b}"] [data-share-grant="write"]`).isChecked()), "the Edit shows other grants than the link holds");
        await box.click();
      });
      await refusedSend(fx.desk, "words worth keeping", DENIED);
      await refusedSend(fx.gp, "on the phone too", DENIED);
      await fx.desk.reload({ waitUntil: "domcontentloaded" });
      assert(!(await fx.desk.$("[data-share-composer]")), "the box stands after the reload");
    });

    await run("Write given back in Edit brings the box with the words in it, and the refusals end with the link", async () => {
      await edit((form) => form.locator(`[data-share-assistant="${fx.a}"] [data-share-grant="write"]`).click());
      await fx.desk.reload({ waitUntil: "domcontentloaded" });
      await fx.desk.waitForFunction(() => document.querySelector("[data-share-input]")?.value === "on the phone too" || document.querySelector("[data-share-input]")?.value === "words worth keeping", null, { timeout: 8000 });
      await edit((form) => form.locator(`[data-share-assistant="${fx.a}"] [title="Remove from the link"]`).click());
      await refusedSend(fx.desk, "off the link", GONE);
      const revoked = await postAs(page, `/settings/sharing/${fx.id}`, { form: "revoke" });
      assert(revoked.status < 400, `the revoke answered ${revoked.status}`);
      await refusedSend(fx.gp, "after the revoke", GONE);
      assert(await bare(fx.link) === 404, "the revoked link still opens");
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    if (fx.id) await postAs(page, `/settings/sharing/${fx.id}`, { form: "revoke" }).catch(() => {});
    for (const id of [fx.a, fx.b].filter(Boolean)) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
