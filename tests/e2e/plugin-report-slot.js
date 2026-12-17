#!/usr/bin/env node
const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The plugins' report slot, assistant-report, through the example plugin
// examples/plugins/hello (Python), chromium only: its element under every
// job report of the owner's chat (a DONE and a BLOCKED rung by the fake
// claude) naming that report's assistant, message, terminal, project and
// verdict, and under no message of the user or the assistant; a report that
// arrives live on a phone with its element; the elements again after a
// reload; the plugin switched off taking its elements away live without a gap
// and switched on bringing them back; a guest's link of the assistant showing
// no slot, and the plugin's addresses and the slot's region answering a guest
// 404. Routes /assistants/<id>, /settings/plugins,
// /plugin-regions/slot-assistant-report, element dc-plugin-region.
//
// The instance MUST run with tests/e2e/fakes ahead of the real CLIs on PATH,
// a scratch HOME and python3 on PATH, and hold no plugin named hello. Mounts:
//   -v <state-dir>/external-plugins:/plugins -e PLUGINS_DIR=/plugins
//   -v $PWD/examples/plugins/hello:/example:ro -e EXAMPLE=/example
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
// The run removes the plugin, the link, the assistant and the project it made.
//
// Gotchas:
// - a note that lands while a turn runs waits in the bar above the composer,
//   so every ring waits for the assistant to be idle,
// - one ring closes the coder's job, every report wanted is a coder of its own.

const PLUGINS_DIR = process.env.PLUGINS_DIR || "/plugins";
const EXAMPLE = process.env.EXAMPLE || "/example";
const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const TAG = `rs${Date.now().toString(36)}`;

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

async function postTo(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { status: res.status, text: await res.text() };
  }, [url, fields]);
}

async function openAssistant(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

async function idle(page, id) {
  const until = Date.now() + 60000;
  while (Date.now() < until) {
    const html = await page.evaluate(async (p) => (await fetch(p)).text(), `/assistants/${id}`);
    if (!/<dc-assistant\b[^>]*\srunning[\s>]/.test(html)) return;
    await sleep(300);
  }
  throw new Error(`the assistant ${id} never finished its turn`);
}

// reports reads every bubble of the thread: its role, the slot's data and
// what hello's element shows in it.
const bubbles = (page) => page.$$eval("[data-assistant-log] [data-assistant-message]", (nodes) => nodes.map((node) => {
  const slot = node.querySelector("[data-report-message]");
  const element = node.querySelector("hello-report");
  const read = (name) => element?.querySelector(`[data-hello-report="${name}"]`)?.textContent || "";
  return {
    id: node.dataset.messageId,
    role: node.dataset.role,
    slot: slot ? { ...slot.dataset } : null,
    element: element ? { defined: !!customElements.get("hello-report"), message: read("message"), assistant: read("assistant"), terminal: read("terminal"), project: read("project"), verdict: read("verdict"), height: element.getBoundingClientRect().height } : null,
  };
}));

async function waitElements(page, count, timeout = 20000) {
  await page.waitForFunction((n) => customElements.get("hello-report") && [...document.querySelectorAll("[data-assistant-log] hello-report [data-hello-report=message]")].filter((s) => s.textContent).length === n, count, { timeout });
}

L.runFeature("plugin-report-slot", async ({ engine, browser, page, run, mobilePage, bag }) => {
  assert(engine === "chromium", "this runner covers chromium only");
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  assert(fs.existsSync(path.join(EXAMPLE, "plugin.json")), `no example at ${EXAMPLE}`);
  assert(!fs.existsSync(path.join(PLUGINS_DIR, "hello")), "the instance already holds a plugin named hello");
  const project = `zz${TAG}`;
  let projectDir = "";
  let assistant = "";
  let link = "";
  const reports = {};

  const coder = async (name, criterion) => {
    const made = await postTo(page, "/coders/new", { name, project: projectDir, coder: "claude", automatic_approval: "on", prompt: "Write the file." });
    assert(made.status === 200, `a coder answered ${made.status}: ${made.text.slice(0, 200)}`);
    const id = JSON.parse(made.text).id;
    const steered = await postTo(page, "/assistants/jobs", { form: "steer", assistant, terminal: id, task: "Write the file", done_when: criterion });
    assert(steered.status === 200, `steer answered ${steered.status}: ${steered.text.slice(0, 200)}`);
    return id;
  };
  const report = async (p, terminal) => {
    await idle(page, assistant);
    ring(terminal);
    const until = Date.now() + 90000;
    while (Date.now() < until) {
      const found = (await bubbles(p)).find((b) => b.role === "cockpit" && b.slot?.reportTerminal === terminal);
      if (found) return found.id;
      await sleep(400);
    }
    throw new Error(`no report of ${terminal} arrived`);
  };

  await run("the example runs with its report element and the thread holds answers and two reports", async () => {
    fs.cpSync(EXAMPLE, path.join(PLUGINS_DIR, "hello"), { recursive: true });
    fs.chmodSync(path.join(PLUGINS_DIR, "hello", "hello.py"), 0o755);
    await page.goto(`${BASE}/settings/plugins`, { waitUntil: "domcontentloaded" });
    await page.waitForFunction(() => document.querySelector('[data-plugin-row="hello"]')?.dataset.pluginState === "running", null, { timeout: 30000 }).catch(async () => {
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => document.querySelector('[data-plugin-row="hello"]')?.dataset.pluginState === "running", null, { timeout: 20000 });
    });
    await L.createProject(page, project).catch(() => {});
    projectDir = await L.projectPath(page, project);
    const made = await postTo(page, "/assistants/new", { form: "new", coder: "claude" });
    assistant = JSON.parse(made.text).id;
    assert(assistant, `no assistant: ${made.text.slice(0, 200)}`);
    await openAssistant(page, assistant);
    for (let i = 0; i < 5; i++) {
      await page.fill("[data-assistant-input]", `MAGIC ${i}`);
      await page.press("[data-assistant-input]", "Enter");
      await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="assistant"][data-state="complete"]').length >= n, i + 1, { timeout: 30000 });
      await idle(page, assistant);
    }
    reports.done = await report(page, await coder(`${TAG}-done`, "WAKE_LONG: the file is there"));
    reports.blocked = await report(page, await coder(`${TAG}-blocked`, "WAKE_BLOCKED: the file is there"));
    return `assistant ${assistant}, reports ${reports.done} and ${reports.blocked}`;
  });

  await run("an element stands under each report naming it, and under no other message", async () => {
    await openAssistant(page, assistant);
    await waitElements(page, 2);
    const all = await bubbles(page);
    const others = all.filter((b) => b.role !== "cockpit");
    assert(others.length >= 10 && others.every((b) => !b.slot && !b.element), `a message that is no report carries the slot: ${JSON.stringify(others.filter((b) => b.slot || b.element))}`);
    for (const [verdict, id] of Object.entries(reports)) {
      const b = all.find((x) => x.id === id);
      assert(b?.element?.defined && b.element.height > 0, `the ${verdict} report shows no element: ${JSON.stringify(b)}`);
      const want = { message: id, assistant, project, verdict };
      for (const [key, value] of Object.entries(want)) assert(b.element[key] === value, `the ${verdict} report's element reads ${key} ${b.element[key]}, want ${value}`);
      assert(b.element.terminal && b.element.terminal === b.slot.reportTerminal, `the ${verdict} report names no terminal: ${JSON.stringify(b)}`);
    }
    return `${others.length} other messages bare, both reports named`;
  });

  await run("a report arriving live on a phone comes with its element", async () => {
    const mp = await mobilePage();
    await openAssistant(mp, assistant);
    await waitElements(mp, 2);
    reports.live = await report(mp, await coder(`${TAG}-live`, "WAKE_DONE: the file is there"));
    await waitElements(mp, 3);
    const height = await mp.$eval(`[data-message-id="${reports.live}"] hello-report`, (e) => e.getBoundingClientRect().height);
    assert(height > 0, `the live report's element stands ${height}px high`);
    return `element ${height}px`;
  });

  await run("after a reload every report carries its element", async () => {
    const mp = await mobilePage();
    await mp.reload({ waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await waitElements(mp, Object.keys(reports).length);
    const ids = (await bubbles(mp)).filter((b) => b.element).map((b) => b.element.message);
    assert(ids.join() === [reports.done, reports.blocked, reports.live].join(), `the reloaded thread shows elements for ${ids}`);
    return ids.join(" ");
  });

  await run("the plugin switched off takes its elements away without a gap, switched on brings them back", async () => {
    const count = Object.keys(reports).length;
    await openAssistant(page, assistant);
    await waitElements(page, count);
    const owner = await page.context().newPage();
    L.wirePage(owner, bag);
    try {
      await owner.goto(`${BASE}/settings/plugins`, { waitUntil: "domcontentloaded" });
      const off = await postTo(owner, "/settings/plugins", { form: "disable", id: "hello" });
      assert(off.status < 400, `disable answered ${off.status}`);
      await page.waitForFunction(() => !document.querySelector("[data-assistant-log] hello-report"), null, { timeout: 15000 });
      const slots = await page.$$eval("[data-assistant-log] [data-report-message]", (nodes) => nodes.map((n) => n.getBoundingClientRect().height));
      assert(slots.length === count && slots.every((h) => h === 0), `the slots stand ${slots} high with the plugin off`);
      const on = await postTo(owner, "/settings/plugins", { form: "enable", id: "hello" });
      assert(on.status < 400, `enable answered ${on.status}`);
      await waitElements(page, count, 30000);
    } finally {
      await owner.close().catch(() => {});
    }
    return "gone at 0px, back live";
  });

  await run("a guest's link of the assistant shows no slot and reaches no plugin address", async () => {
    const made = await postTo(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `${TAG}-guest`, assistant });
    link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1] || "";
    assert(link, `no share link: ${made.status}`);
    const guest = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
    try {
      const gp = await guest.newPage();
      L.wirePage(gp, bag);
      const at = new URL(link);
      await gp.goto(`${BASE}${at.pathname}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector(`[data-share-log] [data-message-id="${reports.live}"]`, { timeout: 15000 });
      await sleep(1000);
      const seen = await gp.evaluate(() => ({
        slots: document.querySelectorAll("[data-report-message], [data-share-log] dc-plugin-region, hello-report").length,
        defined: !!customElements.get("hello-report"),
      }));
      assert(seen.slots === 0 && !seen.defined, `the guest sees the slot: ${JSON.stringify(seen)}`);
      const base = at.pathname.split("/").slice(0, 3).join("/");
      const answers = await gp.evaluate(async (b) => Promise.all(["/plugin-regions/slot-assistant-report", "/plugins/hello/", "/plugins/hello/elements.js"].map(async (p) => (await fetch(b + p)).status)), base);
      assert(answers.every((s) => s === 404), `the guest reached a plugin address: ${answers}`);
    } finally {
      await guest.close().catch(() => {});
    }
    return "no slot, the plugin's addresses 404";
  });

  await run("cleanup: the link, the assistant, the project and the plugin go", async () => {
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
    if (link) {
      const id = await page.evaluate((a) => document.querySelector(`[data-share-assistant="${a}"]`)?.closest("[data-share-row]")?.dataset.shareRow || "", assistant);
      if (id) await postTo(page, `/settings/sharing/${id}`, { form: "revoke" });
    }
    if (assistant) await postTo(page, `/assistants/${assistant}`, { form: "delete" });
    await L.deleteProject(page, project).catch(() => {});
    await page.goto(`${BASE}/settings/plugins`, { waitUntil: "domcontentloaded" });
    await postTo(page, "/settings/plugins", { form: "remove", id: "hello" });
    const until = Date.now() + 15000;
    while (fs.existsSync(path.join(PLUGINS_DIR, "hello")) && Date.now() < until) await sleep(200);
    assert(!fs.existsSync(path.join(PLUGINS_DIR, "hello")), "the plugin's directory stayed");
    return "cleaned";
  });
});
