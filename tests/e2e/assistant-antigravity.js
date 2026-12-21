const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// An assistant on Antigravity, chromium, the chat on a 390px phone, against
// the fake agy of tests/e2e/fakes. A turn is `agy -p` with stream-json
// output: the first makes agy's conversation, every later one resumes it by
// the id agy named, which the cockpit writes down for the assistant.
//
// What stands here: the first answer and the second turn in the same agy
// conversation, the turn's argv (every tool approved, slash commands
// as words, the prompt last), an answer in blocks with a tool line while it
// runs, a stopped turn keeping its part, a message starting with a slash
// staying words, the ring's model picks holding agy's models and the chat
// pick reaching the argv, an unknown model named, a failed turn recovering, a
// long failure cut, the cockpit's own commands from
// inside a turn, a turn outliving a restart of the cockpit, a steered job's
// check and a trigger's reaction on their own models in conversations that
// go when they are over, a compaction from the ring that leaves the ring
// empty without promising a fill and nothing to compact right after it, the
// ring filling on a model whose window is known, dashed after Compact until
// the next answer, on agy's default model too, a
// turn without a login refused at once, a conversation agy lost started
// anew, and the delete taking agy's conversation along.
//
// Instance: the assistant shape of the README (tests/e2e/fakes ahead of the
// real CLIs on PATH, a scratch HOME), that HOME's .gemini mounted into the
// runner at the same path and named in AGY_HOME, and the claude inbox
// mounted like wake.js mounts it (NOTIFY_DIR). One check restarts the
// instance, point this runner at a throwaway only.

const AGY_HOME = process.env.AGY_HOME || "";
const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const ANSWERS = '[data-assistant-message][data-role="assistant"]';
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const RING = 'dc-assistant [data-bs-toggle="dropdown"][data-assistant-new-label]';
const COMPACT = "dc-assistant button[data-assistant-compact]";
const LINE = "[data-assistant-message][data-assistant-compaction]";
const APP = () => path.join(AGY_HOME, "antigravity-cli");

function conversations() {
  const dir = path.join(APP(), "conversations");
  return fs.existsSync(dir) ? fs.readdirSync(dir).filter((f) => /\.db$/.test(f)).map((f) => f.replace(/\.db$/, "")) : [];
}

function turns() {
  const dir = path.join(AGY_HOME, "fake-argv");
  return fs.existsSync(dir) ? fs.readdirSync(dir).sort().map((f) => JSON.parse(fs.readFileSync(path.join(dir, f), "utf8"))) : [];
}

function option(argv, name) {
  const found = argv.find((arg) => arg.startsWith(`--${name}=`));
  return found === undefined ? undefined : found.slice(name.length + 3);
}

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

async function postForm(page, url, fields) {
  return page.evaluate(async ([to, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(to, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

async function open(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

async function idle(page, timeout = 60000) {
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await page.waitForFunction((sel) => {
    const nodes = document.querySelectorAll(sel);
    const settled = !nodes.length || nodes[nodes.length - 1].getAttribute("data-state") !== "streaming";
    return settled && !document.querySelector("dc-assistant")?.hasAttribute("running");
  }, ANSWERS, { timeout });
}

// send types the message and taps Send, the way a phone does, and waits for
// the answer's bubble to appear.
async function send(page, text) {
  await idle(page);
  const before = await page.locator(ANSWERS).count();
  await page.fill("[data-assistant-input]", text);
  await page.tap("[data-assistant-send]");
  await page.waitForFunction(([sel, count]) => document.querySelectorAll(sel).length > count, [ANSWERS, before], { timeout: 20000 });
}

async function last(page) {
  return page.evaluate((sel) => {
    const nodes = document.querySelectorAll(sel);
    const bubble = nodes[nodes.length - 1];
    return { text: (bubble.querySelector("[data-assistant-text]")?.innerText || "").trim(), state: bubble.getAttribute("data-state"), all: bubble.innerText.trim() };
  }, ANSWERS);
}

async function answer(page, text, timeout = 60000) {
  await send(page, text);
  await idle(page, timeout);
  return last(page);
}

async function waitFor(fn, what, tries = 120) {
  for (let i = 0; i < tries; i += 1) {
    const got = await fn();
    if (got) return got;
    await sleep(250);
  }
  throw new Error(`timed out waiting for ${what}`);
}

// compact opens the ring's menu, taps Compact conversation, confirms and
// waits for the line's words to settle on mark.
async function compact(page, mark) {
  await idle(page);
  const count = (await page.locator(LINE).count()) + 1;
  await page.locator(RING).first().tap();
  await page.waitForSelector("dc-assistant .dc-model-menu.show", { timeout: 8000 });
  await page.locator(COMPACT).first().tap();
  await page.waitForSelector(`${DIALOG} .swal2-confirm`, { state: "visible", timeout: 8000 });
  await sleep(150);
  await page.tap(`${DIALOG} .swal2-confirm`);
  await page.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
  await page.waitForFunction(([sel, n, want]) => {
    const nodes = document.querySelectorAll(sel);
    return nodes.length === n && nodes[n - 1].getAttribute("data-assistant-compaction") === want;
  }, [LINE, count, mark], { timeout: 30000 });
  await idle(page);
  return page.locator(LINE).last().locator("[data-assistant-compact-line]").innerText();
}

// gauge opens the ring's menu and reads the ring, its label and the context
// line of the menu as the phone shows them, then closes the menu.
async function gauge(page) {
  await page.locator(RING).first().tap();
  await page.waitForSelector("dc-assistant .dc-model-menu.show", { timeout: 8000 });
  const got = await page.evaluate((sel) => {
    const visible = (node) => {
      const style = getComputedStyle(node);
      const box = node.getBoundingClientRect();
      return style.display !== "none" && style.visibility !== "hidden" && box.width > 0 && box.height > 0;
    };
    const button = document.querySelector(sel);
    const svg = button?.querySelector("[data-assistant-ring]");
    return {
      pending: Boolean(svg?.hasAttribute("data-assistant-ring-pending")),
      fill: svg?.querySelector("[data-assistant-ring-fill]")?.getAttribute("stroke-dasharray") || "",
      label: button?.getAttribute("aria-label") || "",
      title: button?.getAttribute("title") || "",
      context: [...document.querySelectorAll("dc-assistant [data-assistant-context-line] > span")].filter(visible).map((n) => n.textContent.trim()).join(" "),
    };
  }, RING);
  await page.locator(RING).first().tap();
  await page.waitForSelector("dc-assistant .dc-model-menu.show", { state: "detached", timeout: 8000 }).catch(() => {});
  return got;
}

// The fake's own models have no known context window, so the ring stays
// empty and promises no fill, after a compaction too.
function emptyRing(got) {
  return !got.pending && got.fill === "0 100" && got.label === "This assistant's models" && got.title.startsWith("This assistant's models") && !got.title.includes("Compacted") && got.context === "";
}

L.runFeature("ASSISTANT ANTIGRAVITY", async ({ page, run, mobilePage }) => {
  assert(AGY_HOME && fs.existsSync(AGY_HOME), `AGY_HOME ${AGY_HOME || "(unset)"} is not mounted`);
  assert(NOTIFY_DIR && fs.existsSync(NOTIFY_DIR), `NOTIFY_DIR ${NOTIFY_DIR || "(unset)"} is not mounted`);

  const project = "zzagyassistant";
  let phone = null;
  let id = "";
  let native = "";
  let coder = "";

  await run("a new assistant on Antigravity answers in a conversation agy made and wears agy's glyph", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    const known = conversations();
    const made = await postForm(page, "/assistants/new", { form: "new", coder: "antigravity" });
    assert(made.status === 200 && made.body.id, `no Antigravity assistant: ${made.status} ${JSON.stringify(made.body)}`);
    id = made.body.id;
    assert(conversations().length === known.length, "an assistant nobody wrote to has an agy conversation already");
    phone = await mobilePage();
    await open(phone, id);
    assert((await phone.locator("dc-assistant").getAttribute("data-assistant-coder")) === "antigravity", "the assistant runs on another coder");
    const glyph = await phone.locator("dc-assistant .assistant-composer [data-assistant-ring-icon] i").first().getAttribute("class");
    assert(glyph.includes("ti-brand-google"), `the ring wears ${glyph}`);
    const first = await answer(phone, "TURNS first");
    assert(first.state === "complete" && /^turn 1 of conversation /.test(first.text), `the first answer reads "${first.text}" (${first.state})`);
    native = first.text.replace("turn 1 of conversation ", "");
    assert(native !== id && conversations().includes(native), `the conversation ${native} is not agy's`);
    return native;
  });

  await run("the next message continues agy's conversation with every tool approved", async () => {
    const second = await answer(phone, "TURNS second");
    assert(second.text === `turn 2 of conversation ${native}`, `the second answer reads "${second.text}"`);
    const argv = turns().pop();
    assert(option(argv, "conversation") === native && option(argv, "output-format") === "stream-json" && argv.includes("--disable-slash-commands"), `argv = ${JSON.stringify(argv)}`);
    assert(argv.includes("--dangerously-skip-permissions") && option(argv, "settings") === undefined, `the turn asks for approvals: ${JSON.stringify(argv)}`);
    assert(argv[argv.length - 1] === "--print=TURNS second" && option(argv, "model") === undefined, `the argv ends ${JSON.stringify(argv.slice(-2))}`);
    return argv.slice(0, -1).join(" ");
  });

  await run("an answer arrives block by block with the tool it runs, and Stop keeps what arrived", async () => {
    await send(phone, "SLOW TOOL please");
    await phone.waitForSelector("[data-assistant-cancel]:not(.d-none)", { timeout: 10000 });
    const tool = await waitFor(() => phone.evaluate((sel) => {
      const nodes = document.querySelectorAll(sel);
      const line = nodes[nodes.length - 1].querySelector("[data-assistant-tool]");
      if (!line || getComputedStyle(line).display === "none" || line.getBoundingClientRect().height === 0) return "";
      return line.querySelector("[data-assistant-tool-name]").textContent.trim();
    }, ANSWERS), "the tool line", 40);
    assert(tool === "run_command", `the tool line names "${tool}"`);
    assert((await last(phone)).all.includes("still working"), "the block that arrived is not shown while the turn runs");
    await phone.tap("[data-assistant-cancel]");
    await idle(phone);
    const stopped = await last(phone);
    assert(stopped.state === "cancelled" && stopped.text.includes("still working"), `the stopped answer: ${JSON.stringify(stopped)}`);
    const next = await answer(phone, "MAGIC after the stop");
    assert(next.text === "AIRPORT" && next.state === "complete", `the turn after a stop: ${JSON.stringify(next)}`);
  });

  await run("two blocks around a tool stand as two paragraphs, and a slash stays words", async () => {
    const got = await answer(phone, "TOOL please");
    assert(got.state === "complete", `the answer is ${got.state}`);
    const blocks = await phone.locator(`${ANSWERS} [data-assistant-text]`).last().locator("p").allInnerTexts();
    assert(JSON.stringify(blocks) === JSON.stringify(["Looking at the project.", "I looked at the project."]), `the blocks read ${JSON.stringify(blocks)}`);
    const words = await answer(phone, "/clear");
    assert(words.text === "words: /clear", `a slash command reached agy as "${words.text}"`);
    assert(conversations().filter((c) => c === native).length === 1 && (await answer(phone, "TURNS after the slash")).text.endsWith(native), "the slash left the conversation");
  });

  await run("the ring's model picks hold agy's models and the chat pick reaches the turn", async () => {
    const options = await phone.evaluate(() => Object.fromEntries(["chat", "check", "trigger"].map((kind) => [kind,
      [...document.querySelectorAll(`dc-assistant [data-assistant-model-pick="${kind}"] select option`)].map((o) => o.value)])));
    for (const kind of ["chat", "check", "trigger"]) {
      assert(options[kind].includes("gemini-fake-neon-high") && options[kind].includes("gemini-fake-flash"), `the ${kind} pick offers ${JSON.stringify(options[kind])}`);
    }
    const set = await postForm(phone, `/assistants/${id}`, { form: "model", model: "gemini-fake-flash" });
    assert(set.status === 200, `the pick was refused: ${set.status} ${JSON.stringify(set.body)}`);
    const picked = await answer(phone, "MODEL please");
    assert(picked.text === "model: gemini-fake-flash", `the turn ran on "${picked.text}"`);
  });

  await run("a model agy does not have is named, with where to change it", async () => {
    await postForm(phone, `/assistants/${id}`, { form: "model", model: "no-such-model" });
    const refused = await answer(phone, "MODEL please");
    assert(refused.state === "failed" && refused.all.includes("The coder does not know the model no-such-model. Pick another at the ring button of this assistant."), `the refusal reads "${refused.all}"`);
    await postForm(phone, `/assistants/${id}`, { form: "model", model: "" });
    const back = await answer(phone, "MODEL please");
    assert(back.text === "model: default", `after the pick was cleared the turn ran on "${back.text}"`);
  });

  await run("a failed turn says so and recovers, and a long failure is cut", async () => {
    const failed = await answer(phone, "FAIL once");
    assert(failed.state === "failed" && failed.all.includes("The coder could not finish this answer.") && failed.all.includes("stream disconnected before completion"), `the failure reads "${failed.all}"`);
    const retry = await answer(phone, "FAIL again");
    assert(retry.text === "Recovered after the retry.", `the retry answered "${retry.text}"`);
    const timeout = await answer(phone, "TIMEOUT please");
    assert(timeout.state === "failed" && timeout.all.includes("context deadline exceeded") && timeout.all.length < 600, `the long failure reads ${timeout.all.length} characters: "${timeout.all.slice(0, 200)}"`);
    return timeout.all.split("\n").pop();
  });

  await run("a turn reaches the cockpit's own commands as its assistant", async () => {
    const listed = await answer(phone, "OWNER please");
    const text = await phone.locator(ANSWERS).last().innerText();
    const own = text.split("\n").find((line) => line.includes(`id ${id}`));
    assert(listed.state === "complete" && own && text.includes("* is you"), `assistant-list from inside the turn (${listed.state}) printed:\n${text}`);
    return own.trim();
  });

  await run("a turn in flight survives a restart of the cockpit", async () => {
    await idle(phone);
    await phone.evaluate(() => { window.__dcSamePage = true; });
    await send(phone, "please RESTART_CHAT now");
    await idle(phone, 90000);
    assert(await phone.evaluate(() => window.__dcSamePage === true), "the page reloaded, so this says nothing about the open stream");
    const got = await last(phone);
    assert(got.state === "complete" && got.text.includes("before the restart") && got.text.includes("and after it"), `the answer across the restart: ${JSON.stringify(got)}`);
    const after = await answer(phone, "TURNS after the restart");
    assert(new RegExp(`^turn \\d+ of conversation ${native}$`).test(after.text), `after the restart the turn ran as "${after.text}"`);
  });

  await run("a steered job's check runs on agy, on the check model, and gives its verdict", async () => {
    await open(page, id);
    await L.createProject(page, project).catch(() => {});
    const projectDir = await L.projectPath(page, project);
    await open(page, id);
    const created = await postForm(page, "/coders/new", { name: "agy-job", project: projectDir, coder: "claude", automatic_approval: "on", prompt: "Write the README." });
    assert(created.status === 200 && created.body.id, `no coder to steer: ${created.status} ${JSON.stringify(created.body)}`);
    coder = created.body.id;
    assert((await postForm(page, `/assistants/${id}`, { form: "model", check_model: "gemini-fake-flash" })).status === 200, "the check model was refused");
    const steered = await postForm(page, "/assistants/jobs", { form: "steer", assistant: id, terminal: coder, task: "Write the README", done_when: "WAKE_DONE: README.md exists" });
    assert(steered.status === 200, `steer answered ${steered.status}: ${JSON.stringify(steered.body)}`);
    await idle(phone);
    const before = await phone.locator("[data-assistant-message]").count();
    ring(coder);
    await phone.waitForFunction((count) => document.querySelectorAll("[data-assistant-message]").length > count, before, { timeout: 40000 });
    await phone.locator('[data-assistant-wake="done"]').last().waitFor({ state: "attached", timeout: 10000 });
    const report = await phone.locator("[data-assistant-message]").last().innerText();
    assert(report.includes("job is finished"), `the report reads "${report}"`);
    const check = turns().reverse().find((argv) => argv[argv.length - 1].includes("you are steering"));
    assert(check && option(check, "model") === "gemini-fake-flash" && option(check, "conversation") === undefined, `the check ran as ${JSON.stringify(check && check.slice(0, -1))}`);
    await waitFor(() => conversations().length === 1 && conversations()[0] === native, "the check's conversation to go");
  });

  await run("a trigger's reaction runs on agy, on the trigger's own model", async () => {
    const made = await postForm(page, "/assistants/triggers", { form: "new", assistant: id, event: "coder-news", terminal: coder, task: "MODEL say it", batch: "0", once: "on", model: "gemini-fake-neon-high" });
    assert(made.status === 200 && made.body.id, `the trigger was refused: ${made.status} ${JSON.stringify(made.body)}`);
    await idle(phone);
    ring(coder);
    await phone.waitForFunction((sel) => [...document.querySelectorAll(sel)].some((n) => n.innerText.includes("model: gemini-fake-neon-high")), "[data-assistant-message]", { timeout: 40000 });
    await waitFor(() => conversations().length === 1, "the reaction's conversation to go");
  });

  await run("Compact from the ring compacts once through agy acp, and right after there is nothing to compact", async () => {
    assert((await postForm(phone, `/assistants/${id}`, { form: "model", model: "gemini-fake-flash" })).status === 200, "the chat model was refused");
    await open(phone, id);
    assert((await answer(phone, "MAGIC on a model whose window is unknown")).text === "AIRPORT", "the turn on the fake's model did not answer");
    await open(phone, id);
    const compactions = () => (fs.existsSync(path.join(AGY_HOME, "fake-compactions")) ? fs.readFileSync(path.join(AGY_HOME, "fake-compactions"), "utf8").trim().split("\n").filter(Boolean) : []);
    const before = await gauge(phone);
    assert(emptyRing(before), `before the compaction the ring reads ${JSON.stringify(before)}`);
    const first = await compact(phone, "compacted");
    assert(first.trim() === "Conversation compacted.", `the compaction's line reads "${first}"`);
    const compactedRing = await gauge(phone);
    assert(emptyRing(compactedRing), `after the compaction the ring reads ${JSON.stringify(compactedRing)}`);
    assert(JSON.stringify(compactions()) === JSON.stringify([`${native} gemini-fake-flash`]), `agy compacted ${JSON.stringify(compactions())}`);
    const argv = turns().pop();
    assert(JSON.stringify(argv) === JSON.stringify(["acp", "--dangerously-skip-permissions"]), `the compaction ran as ${JSON.stringify(argv)}`);
    const second = await compact(phone, "nothing");
    assert(second.trim() === "Nothing to compact.", `the second line reads "${second}"`);
    assert(compactions().length === 1, "agy was asked to compact a summary");
    const next = await answer(phone, "ACP_LEFT after the compaction");
    assert(next.text === "acp servers: 0", `the answer after the compaction: ${JSON.stringify(next)}`);
    const answered = await gauge(phone);
    assert(emptyRing(answered), `after the next answer the ring reads ${JSON.stringify(answered)}`);
    await open(phone, id);
    const reloaded = await gauge(phone);
    assert(emptyRing(reloaded), `after a reload the ring reads ${JSON.stringify(reloaded)}`);

    await answer(phone, "MAGIC COMPACT_REFUSE");
    const refusedLine = await compact(phone, "failed");
    const refusedErr = await phone.locator(LINE).last().locator("[data-assistant-error]").innerText();
    assert(refusedLine.trim() === "The conversation was not compacted." && refusedErr.includes("Compaction failed: the summary was too long."), `refusal read "${refusedLine}" / "${refusedErr}"`);

    await answer(phone, "MAGIC COMPACT_RESTART");
    await phone.evaluate(() => { window.__dcSamePage = true; });
    const count = (await phone.locator(LINE).count()) + 1;
    await phone.locator(RING).first().tap();
    await phone.waitForSelector("dc-assistant .dc-model-menu.show", { timeout: 8000 });
    await phone.locator(COMPACT).first().tap();
    await phone.waitForSelector(`${DIALOG} .swal2-confirm`, { state: "visible", timeout: 8000 });
    await sleep(150);
    await phone.tap(`${DIALOG} .swal2-confirm`);
    await phone.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
    await phone.waitForFunction(([sel, n]) => {
      const nodes = document.querySelectorAll(sel);
      return nodes.length === n && nodes[n - 1].getAttribute("data-assistant-compaction") === "compacted";
    }, [LINE, count], { timeout: 60000 });
    await idle(phone, 30000);
    assert(await phone.evaluate(() => window.__dcSamePage === true), "the page reloaded across the compaction restart");
    assert((await answer(phone, "ACP_LEFT after restart")).text === "acp servers: 0", "an agy acp process survived compaction");
    return first;
  });

  await run("on a model whose window is known the ring fills, waits dashed after Compact and fills again, on agy's default too", async () => {
    const PENDING = "Compacted, the next answer shows how full the context is.";
    const filled = (got) => !got.pending && got.fill === "6 100" && got.label === "This assistant's models. Context 6 percent" && got.context === "Context 6 percent full.";
    assert((await postForm(phone, `/assistants/${id}`, { form: "model", model: "gemini-4-neon-high" })).status === 200, "the chat model was refused");
    await open(phone, id);
    assert((await answer(phone, "MAGIC on a known model")).text === "AIRPORT", "the turn on the known model did not answer");
    const first = await gauge(phone);
    assert(filled(first), `after the answer the ring reads ${JSON.stringify(first)}`);
    await compact(phone, "compacted");
    const waiting = await gauge(phone);
    assert(waiting.pending && waiting.fill === "0 100" && waiting.label === `This assistant's models. ${PENDING}` && waiting.context === PENDING, `after the compaction the ring reads ${JSON.stringify(waiting)}`);
    await open(phone, id);
    const reloaded = await gauge(phone);
    assert(reloaded.pending && reloaded.context === PENDING, `after a reload the ring reads ${JSON.stringify(reloaded)}`);
    await answer(phone, "MAGIC after the compaction on a known model");
    const again = await gauge(phone);
    assert(filled(again), `the next answer did not fill the ring again: ${JSON.stringify(again)}`);

    const settings = path.join(APP(), "settings.json");
    const named = fs.existsSync(settings) ? JSON.parse(fs.readFileSync(settings, "utf8") || "{}").model : undefined;
    assert(!named, `agy's settings name the model ${named}`);
    assert((await postForm(phone, `/assistants/${id}`, { form: "model", model: "" })).status === 200, "the default model was refused");
    await open(phone, id);
    await answer(phone, "MAGIC on agy's default");
    const argv = turns().pop();
    assert(option(argv, "model") === undefined, `the turn named a model: ${JSON.stringify(argv)}`);
    await open(phone, id);
    const onDefault = await gauge(phone);
    assert(filled(onDefault), `on agy's default the ring reads ${JSON.stringify(onDefault)}`);
    assert((await postForm(phone, `/assistants/${id}`, { form: "model", model: "gemini-fake-flash" })).status === 200, "the chat model was not set back");
  });

  await run("without a login a turn says so at once", async () => {
    const marker = path.join(AGY_HOME, "fake-signed-out");
    fs.writeFileSync(marker, "");
    try {
      const before = turns().length;
      const started = Date.now();
      const refused = await answer(phone, "MAGIC signed out");
      assert(refused.state === "failed" && refused.all.includes("The coder is not logged in on this machine."), `the turn without a login reads "${refused.all}"`);
      assert(Date.now() - started < 15000 && turns().length === before, "agy ran a turn without a login");
    } finally {
      fs.rmSync(marker, { force: true });
    }
  });

  await run("a conversation agy no longer holds starts anew", async () => {
    for (const suffix of ["", "-wal", "-shm"]) fs.rmSync(path.join(APP(), "conversations", `${native}.db${suffix}`), { force: true });
    const fresh = await answer(phone, "TURNS anew");
    assert(fresh.state === "complete" && /^turn 1 of conversation /.test(fresh.text), `the turn after the loss reads "${fresh.text}"`);
    const again = fresh.text.replace("turn 1 of conversation ", "");
    assert(again !== native && option(turns().pop(), "conversation") === undefined, "the lost conversation was resumed");
    fs.rmSync(path.join(APP(), "brain", native), { recursive: true, force: true });
    native = again;
    assert((await answer(phone, "TURNS next")).text === `turn 2 of conversation ${native}`, "the new conversation is not continued");
  });

  await run("deleting the assistant removes its agy conversation", async () => {
    assert(conversations().includes(native), "the conversation went before the delete");
    await L.stopSession(page, `${BASE}/coders/${coder}`).catch(() => {});
    const gone = await postForm(phone, `/assistants/${id}`, { form: "delete" });
    assert(gone.status === 200, `the delete answered ${gone.status}: ${JSON.stringify(gone.body)}`);
    await waitFor(() => !conversations().includes(native) && !fs.existsSync(path.join(APP(), "brain", native)), "the agy conversation to go");
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.deleteProject(page, project).catch(() => {});
    // The unknown model a pick named is remembered as an added one, the
    // model list of every later runner would hold it.
    await postForm(page, "/settings/coders/antigravity/models/delete", { name: "no-such-model" });
    const models = await (await page.request.get(`${BASE}/assistants/models?coder=antigravity`)).json();
    assert(!JSON.stringify(models).includes("no-such-model"), `the unknown model stays listed: ${JSON.stringify(models)}`);
    fs.rmSync(path.join(AGY_HOME, "fake-argv"), { recursive: true, force: true });
    fs.rmSync(path.join(AGY_HOME, "fake-compactions"), { force: true });
    for (const name of fs.readdirSync(AGY_HOME)) {
      if (name.startsWith("fake-failed-")) fs.rmSync(path.join(AGY_HOME, name));
    }
  });
});
