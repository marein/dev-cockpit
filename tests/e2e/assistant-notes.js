const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// What the cockpit writes into a thread unasked arriving folded or unfolded per
// kind (Settings › Assistants › Thread, GET and POST /settings/assistant/thread,
// one switch `unfold-<kind>` per kind, a hidden 0 in front of each): the tab
// after Jobs with its six kinds, a hint each and every kind off, clean at
// phone width; a switch saved on the desktop reading the same on the phone,
// and a check's DONE then arriving folded live and after a reload; with Done
// and Trigger answer switched on a DONE and a trigger's answer arriving
// unfolded on an open phone page that follows the end and on a desktop page
// scrolled away from it, neither page moving, rendered open from the first
// frame (no fold opens after the insert), the preview with its chevron still
// standing above the whole text, a long one taller than half a phone screen
// uncut; a note that arrived unfolded folding back onto its preview by a tap
// on the chevron or on the preview, and unfolding again the same way, whole
// under its preview; a switch moved later holding for the notes already there
// after a reload, in the assistant's tab of the editor and on a guest's share
// link, whose guest reaches no switch. The start of every kind, the three the
// fakes cannot ring included, is pinned in Go (assistantnotes_test.go).
//
// The instance MUST be the assistant one (tests/e2e/fakes ahead of the real
// CLIs on PATH, a scratch HOME), with the notify inbox mounted like wake.js:
//
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
//
// Gotchas:
// - a check steered with WAKE_LONG reports DONE past the preview, a trigger
//   with INSTRUCTIONS:the answers with every line of the assistant's
//   instruction file that holds the word, taller than half a phone screen,
// - one ring closes the coder's job, so every DONE wanted is a coder of its own,
// - the first check stores the defaults, so a run that broke off before its
//   cleanup leaves the next one nothing to trip over.

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const TAG = `nu${Date.now().toString(36)}`;
const KINDS = ["done", "blocked", "stopped", "event", "compose", "approval"];

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

async function postTo(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams();
    for (const [key, value] of Object.entries(values)) {
      for (const one of Array.isArray(value) ? value : [value]) body.append(key, one);
    }
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: body.toString(),
    });
    return { status: res.status, text: await res.text() };
  }, [url, fields]);
}

async function openAssistant(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

async function openThreadTab(page) {
  await page.goto(`${BASE}/settings/assistant/thread`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("#settings-assistant-thread", { timeout: 15000 });
}

const switches = (page) => page.$$eval("[data-assistant-unfold-kind]", (rows) => rows.map((row) => ({
  kind: row.dataset.assistantUnfoldKind,
  label: row.querySelector(".d-block")?.textContent.trim() || "",
  hint: row.querySelector(".small")?.textContent.trim() || "",
  on: row.querySelector('input[type="checkbox"]').checked,
})));

// save posts the tab's own form with the switches set as asked.
async function save(page, wanted) {
  await openThreadTab(page);
  for (const [kind, on] of Object.entries(wanted)) {
    const box = page.locator(`[data-assistant-unfold-kind="${kind}"] input[type="checkbox"]`);
    if ((await box.isChecked()) !== on) await box.click();
  }
  await Promise.all([page.waitForURL(/\/settings\/assistant\/thread$/, { timeout: 15000 }), page.click('#settings-assistant-thread button[type="submit"]')]);
  await page.waitForFunction(() => document.body.innerText.includes("Settings saved."), null, { timeout: 8000 });
}

const defaults = () => Object.fromEntries(KINDS.map((k) => [k, false]));

// note reads one message of the thread as the reader sees it.
function note(page, id, scope = "") {
  return page.evaluate(([i, s]) => {
    const row = document.querySelector(`${s} [data-message-id="${i}"]`);
    if (!row) return null;
    const shown = (el) => !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden";
    const text = row.querySelector("[data-assistant-text]");
    return {
      kind: row.querySelector("[data-assistant-note-kind]")?.dataset.assistantNoteKind || "",
      fold: !!row.querySelector("[data-assistant-note-fold]"),
      open: shown(text),
      preview: shown(row.querySelector("[data-assistant-note-preview]")),
      textHeight: Math.round(text?.getBoundingClientRect().height || 0),
      cut: !!text && text.scrollHeight > text.clientHeight + 1,
      top: Math.round(row.getBoundingClientRect().top),
      above: (() => {
        const fold = row.querySelector("[data-assistant-note-fold]");
        return !!fold && !!text && fold.getBoundingClientRect().bottom <= text.getBoundingClientRect().top + 1;
      })(),
    };
  }, [id, scope]);
}

// arrivals records every message the log takes from now on, with its fold at
// the insert and its height over the first frames, and the scroller's place.
// Two notes landing at once make the page swap its whole surface for a fresh
// one, so it reads the message and the scroller that stand at each frame.
const RECORD = (scope) => {
  const log = () => document.querySelector(`${scope} [data-assistant-log]`);
  const known = new Set([...log().children].map((node) => node.dataset.messageId));
  window.__arrivals = [];
  window.__place = () => {
    const scroller = document.querySelector(`${scope} [data-assistant-scroll]`);
    return { top: Math.round(scroller.scrollTop), rest: Math.round(scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight) };
  };
  new MutationObserver(() => {
    for (const node of log()?.children || []) {
      if (!node.matches("[data-assistant-message]") || known.has(node.dataset.messageId)) continue;
      known.add(node.dataset.messageId);
      const rest = node.querySelector("[data-assistant-note-rest]");
      const entry = { id: node.dataset.messageId, openAtInsert: rest ? rest.classList.contains("show") : null, heights: [], places: [] };
      window.__arrivals.push(entry);
      let n = 0;
      const sample = () => {
        entry.heights.push(Math.round(document.querySelector(`${scope} [data-message-id="${entry.id}"]`)?.getBoundingClientRect().height || 0));
        entry.places.push(window.__place());
        if (++n < 10) requestAnimationFrame(sample);
      };
      requestAnimationFrame(sample);
    }
  }).observe(document.body, { childList: true, subtree: true });
};

// A note that lands while a turn runs waits in the bar above the composer, so
// a ring waits for the turn to end.
async function idle(page) {
  await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 60000 });
}

async function arrived(page, want, timeout = 90000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const all = await page.evaluate(() => window.__arrivals.map((a) => ({ ...a, kind: document.querySelector(`[data-message-id="${a.id}"] [data-assistant-note-kind]`)?.dataset.assistantNoteKind || "" })));
    const hit = all.filter((a) => want.includes(a.kind) && a.heights.length >= 10);
    if (hit.length >= want.length) return hit;
    await sleep(400);
  }
  assert(false, `the notes ${want} did not arrive: ${JSON.stringify(await page.evaluate(() => window.__arrivals))}`);
  return [];
}

L.runFeature("assistant-notes", async ({ page, run, mobilePage, browser, bag }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  const project = `zz${TAG}`;
  let projectDir = "";
  let assistant = "";
  let doneID = "";
  let eventID = "";
  let link = "";

  const coder = async (name, criterion, task) => {
    const made = await postTo(page, "/coders/new", { name, project: projectDir, coder: "claude", automatic_approval: "on", prompt: "Write the file." });
    assert(made.status === 200, `a coder answered ${made.status}: ${made.text.slice(0, 200)}`);
    const id = JSON.parse(made.text).id;
    const steered = await postTo(page, "/assistants/jobs", { form: "steer", assistant, terminal: id, task: "Write the file", done_when: criterion });
    assert(steered.status === 200, `steer answered ${steered.status}: ${steered.text.slice(0, 200)}`);
    if (task) {
      const trig = await postTo(page, "/assistants/triggers", { form: "new", assistant, event: "coder-news", terminal: id, batch: "0", once: "on", task });
      assert(trig.status === 200, `the trigger answered ${trig.status}: ${trig.text.slice(0, 200)}`);
    }
    return id;
  };

  await run("the Thread tab names every kind with a hint, every kind off, clean on a phone", async () => {
    await openThreadTab(page);
    await save(page, defaults());
    const tabs = await page.$$eval("[data-assistant-sections] a", (as) => as.map((a) => a.textContent.trim() + (a.classList.contains("active") ? "*" : "")));
    assert(tabs.join(",") === "Models,Voice,Jobs,Thread*", `the tabs read ${tabs}`);
    const rows = await switches(page);
    assert(rows.map((r) => r.kind).join(",") === KINDS.join(","), `the kinds read ${JSON.stringify(rows)}`);
    assert(rows.map((r) => r.label).join(",") === "Done,Blocked,Stopped,Trigger answer,Compose,Approval", `the labels read ${JSON.stringify(rows)}`);
    for (const row of rows) {
      assert(row.hint.length > 10 && row.hint.split(" ").length <= 6, `${row.kind} says nothing about itself: ${JSON.stringify(row)}`);
      assert(!row.on, `${row.kind} does not start off: ${JSON.stringify(row)}`);
    }
    assert(await page.getByRole("heading", { name: "Arrive unfolded", exact: true }).isVisible(), "the switches say nothing about what they do");
    const mp = await mobilePage();
    await openThreadTab(mp);
    await mp.waitForFunction(() => {
      const strip = document.querySelector("[data-assistant-sections]").getBoundingClientRect();
      const tab = document.querySelector("[data-assistant-sections] .active").getBoundingClientRect();
      return tab.left >= strip.left - 1 && tab.right <= strip.right + 1;
    }, null, { timeout: 5000 }).catch(() => {});
    const wide = await mp.evaluate(() => ({
      page: document.documentElement.scrollWidth > innerWidth + 1,
      tab: (() => {
        const strip = document.querySelector("[data-assistant-sections]").getBoundingClientRect();
        const tab = document.querySelector("[data-assistant-sections] .active").getBoundingClientRect();
        return tab.left < strip.left - 1 || tab.right > strip.right + 1;
      })(),
      rows: [...document.querySelectorAll("[data-assistant-unfold-kind]")].some((r) => r.getBoundingClientRect().right > innerWidth + 1),
    }));
    assert(!wide.page && !wide.tab && !wide.rows, `the tab overflows on a phone or hides its active tab: ${JSON.stringify(wide)}`);
    return rows.map((r) => `${r.kind}=${r.on ? "on" : "off"}`).join(" ");
  });

  await run("a switch saved on the desktop holds on the phone, and a DONE then arrives folded live and after a reload", async () => {
    await L.createProject(page, project).catch(() => {});
    projectDir = await L.projectPath(page, project);
    const made = await postTo(page, "/assistants/new", { form: "new", coder: "claude" });
    assistant = JSON.parse(made.text).id;
    assert(assistant, `no assistant: ${made.text.slice(0, 200)}`);
    await save(page, { ...defaults(), blocked: true });
    const mp = await mobilePage();
    await openThreadTab(mp);
    const phone = await switches(mp);
    assert(!phone.find((r) => r.kind === "done").on && phone.find((r) => r.kind === "blocked").on, `the phone reads ${JSON.stringify(phone)}`);
    const id = await coder(`${TAG}-folded`, "WAKE_LONG: the file is there");
    await openAssistant(mp, assistant);
    await mp.evaluate(RECORD, "dc-assistant");
    ring(id);
    const [hit] = await arrived(mp, ["done"]);
    const foldedDone = hit.id;
    assert(hit.openAtInsert === false, `the DONE came in open: ${JSON.stringify(hit)}`);
    const live = await note(mp, foldedDone);
    assert(live.fold && !live.open && live.preview, `the live DONE does not stand folded on its preview: ${JSON.stringify(live)}`);
    await mp.reload({ waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    const loaded = await note(mp, foldedDone);
    assert(loaded.fold && !loaded.open && loaded.preview, `the reloaded DONE does not stand folded: ${JSON.stringify(loaded)}`);
    await mp.tap(`[data-message-id="${foldedDone}"] [data-assistant-note-preview]`);
    await mp.waitForFunction((i) => document.querySelector(`[data-message-id="${i}"] [data-assistant-note-rest].show`), foldedDone, { timeout: 8000 });
    const opened = await note(mp, foldedDone);
    assert(opened.open && opened.preview && opened.above && !opened.cut, `a tap on the preview did not unfold it whole under its preview: ${JSON.stringify(opened)}`);
    return "Blocked on on the desktop reads on on the phone, the DONE stands folded and a tap unfolds it under its preview";
  });

  await run("with Done and Trigger answer on a DONE and a trigger's answer arrive unfolded, and neither a follower nor a reader above moves", async () => {
    await save(page, { ...defaults(), done: true, event: true });
    const id = await coder(`${TAG}-open`, "WAKE_LONG: the file is there", "INSTRUCTIONS:the");
    for (let i = 0; i < 5; i += 1) {
      const sent = await postTo(page, `/assistants/${assistant}`, { form: "message", message: "MAGIC filler" });
      assert(sent.status === 200, `a message answered ${sent.status}`);
      await sleep(1200);
    }
    const mp = await mobilePage();
    await openAssistant(mp, assistant);
    await idle(mp);
    await page.setViewportSize({ width: 1360, height: 520 });
    await openAssistant(page, assistant);
    await idle(page);
    await mp.evaluate(RECORD, "dc-assistant");
    await page.evaluate(RECORD, "dc-assistant");
    const box = await page.evaluate(() => { const r = document.querySelector("dc-assistant").follow.scroller.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; });
    await page.mouse.move(box.x, box.y);
    for (let i = 0; i < 8; i += 1) {
      await page.mouse.wheel(0, -120);
      await sleep(250);
      if (await page.evaluate(() => window.__place().rest > 200)) break;
    }
    await sleep(600);
    const away = await page.evaluate(() => ({ ...window.__place(), pinned: document.querySelector("dc-assistant").follow.pinned }));
    assert(!away.pinned && away.rest > 200, `the desktop reader did not leave the end: ${JSON.stringify(away)}`);
    ring(id);
    const phone = await arrived(mp, ["done", "event"], 120000);
    const desk = await arrived(page, ["done", "event"], 30000);
    for (const hit of phone) {
      assert(hit.openAtInsert === true, `a note came in folded on the phone: ${JSON.stringify(hit)}`);
      assert(new Set(hit.heights).size === 1, `a note changed its height after the insert: ${JSON.stringify(hit.heights)}`);
      assert(hit.places.every((p) => p.rest <= 2), `the follower left the end: ${JSON.stringify(hit.places)}`);
    }
    for (const hit of desk) {
      assert(hit.openAtInsert === true && new Set(hit.heights).size === 1, `a note did not come in open and still on the desktop: ${JSON.stringify(hit)}`);
      assert(hit.places.every((p) => p.top === away.top), `the reader above the end was moved: ${JSON.stringify(hit.places)} from ${away.top}`);
    }
    doneID = phone.find((h) => h.heights[0] < 300)?.id || "";
    eventID = phone.find((h) => h.id !== doneID)?.id || "";
    assert(doneID && eventID, `the two notes are not told apart: ${JSON.stringify(phone)}`);
    await page.setViewportSize({ width: 1360, height: 900 });
    return `phone heights ${phone.map((h) => h.heights[0]).join("/")}, desktop stayed at ${away.top}`;
  });

  await run("a short and a long note stand whole under their preview, and the chevron or the preview folds and unfolds an arrived open note", async () => {
    for (let i = 0; i < 4; i += 1) {
      await postTo(page, `/assistants/${assistant}`, { form: "message", message: "MAGIC below" });
      await sleep(1200);
    }
    const mp = await mobilePage();
    await openAssistant(mp, assistant);
    await idle(mp);
    const fits = await note(mp, doneID);
    assert(fits.kind === "done" && fits.open && fits.preview && fits.above && !fits.cut, `the DONE is cut, folded or without its preview on top: ${JSON.stringify(fits)}`);
    const whole = await note(mp, eventID);
    const half = await mp.evaluate(() => innerHeight / 2);
    assert(whole.kind === "event" && whole.open && whole.preview && whole.above && !whole.cut && whole.textHeight > half, `the long answer is cut, folded or without its preview on top: ${JSON.stringify(whole)}`);
    const toggle = async (id, target, open) => {
      await mp.evaluate((i) => document.querySelector(`[data-message-id="${i}"]`).scrollIntoView({ block: "start" }), id);
      await sleep(300);
      await mp.tap(`[data-message-id="${id}"] ${target}`);
      await mp.waitForFunction(([i, o]) => !document.querySelector(`[data-message-id="${i}"] [data-assistant-note-rest].collapsing`) && !!document.querySelector(`[data-message-id="${i}"] [data-assistant-note-rest].show`) === o, [id, open], { timeout: 8000 });
      await sleep(200);
      return note(mp, id);
    };
    const doneFolded = await toggle(doneID, "[data-assistant-note-fold] > .ti", false);
    assert(!doneFolded.open && doneFolded.preview, `the chevron did not fold the DONE that arrived open back onto its preview: ${JSON.stringify(doneFolded)}`);
    const doneOpen = await toggle(doneID, "[data-assistant-note-fold] > .ti", true);
    assert(doneOpen.open && doneOpen.preview && doneOpen.above, `the chevron did not unfold the DONE under its preview: ${JSON.stringify(doneOpen)}`);
    const folded = await toggle(eventID, "[data-assistant-note-preview]", false);
    assert(!folded.open && folded.preview, `a tap on the preview did not fold the answer that arrived open: ${JSON.stringify(folded)}`);
    const again = await toggle(eventID, "[data-assistant-note-preview]", true);
    assert(again.open && again.preview && again.above && !again.cut && again.textHeight === whole.textHeight, `unfolded again by its preview it is cut or lost its preview: ${JSON.stringify(again)}`);
    return `${fits.textHeight}px and ${whole.textHeight}px whole, folded and unfolded by chevron and preview`;
  });

  await run("a switch moved later holds for the notes already there after a reload, in the editor's tab and on a guest's link, and the guest reaches no switch", async () => {
    await save(page, { ...defaults(), event: true });
    const want = { [doneID]: false, [eventID]: true };
    await openAssistant(page, assistant);
    for (const [id, open] of Object.entries(want)) {
      const seen = await note(page, id);
      assert(seen && seen.open === open && seen.preview, `the reloaded thread starts ${id} as ${JSON.stringify(seen)}, want open=${open}`);
    }
    await postTo(page, `/projects/${project}/editor/create`, { path: "notes.txt" });
    await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
    await sleep(600);
    const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/editor", { timeout: 10000 }).catch(() => null);
    await page.keyboard.press("Control+i");
    await read;
    await page.waitForFunction(() => !!document.querySelector("[data-editor-sheet-body] [data-asst-pick]"), null, { timeout: 10000 });
    await sleep(150);
    await L.openPicked(page, `[data-asst-pick="${assistant}"]`);
    const host = `.editor-assistant-box dc-assistant[assistant-id="${assistant}"]`;
    await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
    await sleep(600);
    for (const [id, open] of Object.entries(want)) {
      const seen = await note(page, id, host);
      assert(seen && seen.open === open && seen.preview, `the editor tab starts ${id} as ${JSON.stringify(seen)}, want open=${open}`);
    }
    const made = await postTo(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `${TAG}-guest`, assistant });
    link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1] || "";
    assert(link, `no share link: ${made.status}`);
    const guest = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
    try {
      const gp = await guest.newPage();
      L.wirePage(gp, bag);
      const at = new URL(link);
      await gp.goto(`${BASE}${at.pathname}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector("[data-share-log] [data-assistant-message]", { timeout: 15000 });
      await sleep(800);
      for (const [id, open] of Object.entries(want)) {
        const seen = await note(gp, id, "[data-share-log]");
        assert(seen && seen.open === open && seen.preview, `the guest starts ${id} as ${JSON.stringify(seen)}, want open=${open}`);
      }
      const base = at.pathname.split("/").slice(0, 3).join("/");
      const answers = await gp.evaluate(async (b) => Promise.all(["GET", "POST"].map(async (method) => (await fetch(`${b}/settings/assistant/thread`, { method, headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: method === "POST" ? "unfold-done=1" : undefined })).status)), base);
      assert(answers.every((s) => s === 404), `the guest reached the switches: ${answers}`);
    } finally {
      await guest.close().catch(() => {});
    }
    await openThreadTab(page);
    const still = await switches(page);
    assert(!still.find((r) => r.kind === "done").on, `a guest's post moved a switch: ${JSON.stringify(still)}`);
    return "editor tab and guest link alike, the guest's GET and POST answered 404";
  });

  await run("the run's assistant, link, project and switches are cleaned up", async () => {
    await (await mobilePage()).goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await save(page, defaults());
    if (link) {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      const id = await page.evaluate((a) => document.querySelector(`[data-share-assistant="${a}"]`)?.closest("[data-share-row]")?.dataset.shareRow || "", assistant);
      if (id) await postTo(page, `/settings/sharing/${id}`, { form: "revoke" });
    }
    if (assistant) await postTo(page, `/assistants/${assistant}`, { form: "delete" });
    await L.deleteProject(page, project).catch(() => {});
    return "cleaned";
  });
});
