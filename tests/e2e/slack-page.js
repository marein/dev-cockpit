const fs = require("fs");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The page side of the Slack runners, which runs nowhere on its own: the
// Slack tab of Settings › Messengers, its status, saving the tokens, picking
// the owner and the invited users from the fake Slack's workspace, and the
// assistants as the instance lists them.

const TAB = `${BASE}/settings/messengers/slack`;

async function until(what, fn, timeout = 30000) {
  const deadline = Date.now() + timeout;
  let last;
  while (Date.now() < deadline) {
    last = await fn();
    if (last) return last;
    await sleep(250);
  }
  throw new Error(`never: ${what}`);
}

const getJSON = (page, url) => page.evaluate(async (u) => (await fetch(u, { headers: { Accept: "application/json" } })).json(), url);

async function postTo(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { status: res.status, text: await res.text() };
  }, [url, fields]);
}

async function openTab(page) {
  await page.goto(TAB, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-bot-steps [data-slack-status]", { timeout: 15000 });
}

// status reads the tab: the connection, the state of each step of the setup,
// the steps that stand open (seen, not a class), the summaries, the badges
// and whether they stand in one column, the line over the tokens, what each
// token field says, the owner and the owner's picker. The Coder row is a
// setting another run may have changed, so steps leaves it out.
const status = (page) => page.evaluate(() => {
  const q = (s) => document.querySelector(s);
  const text = (s) => q(s)?.textContent.trim() || "";
  const steps = {};
  const summary = {};
  const badges = {};
  const edges = new Set();
  const open = [];
  for (const step of document.querySelectorAll("[data-slack-step]")) {
    const key = step.dataset.slackStep;
    if (key !== "coder") steps[key] = step.dataset.slackState;
    summary[key] = step.querySelector('[data-slack-live="summary"]')?.textContent.trim() || "";
    const badge = step.querySelector("[data-slack-badge]");
    badges[key] = badge?.textContent.trim() || "";
    if (badge) edges.add(Math.round(badge.getBoundingClientRect().right));
    const body = step.querySelector(".collapse");
    if (body && body.getBoundingClientRect().height > 0 && getComputedStyle(body).display !== "none") open.push(key);
  }
  return {
    state: q("[data-slack-status]")?.dataset.slackConnection || "",
    steps,
    open: open.join(" "),
    summary,
    badges,
    column: edges.size === 1,
    tokens: text('[data-slack-live="tokens-status"]'),
    botError: text("#slack-bot-token-error"),
    appError: text("#slack-app-token-error"),
    appStepError: text('[data-slack-live="app-error"]'),
    owner: text("[data-slack-owner] [data-slack-person-name]"),
    bind: text("[data-slack-bind]"),
    pick: text('[data-slack-pick-form="owner"] [data-slack-pick-button]'),
  };
});

// manifest is the manifest Copy manifest copies.
const manifest = (page) => page.evaluate(() => document.querySelector("[data-slack-manifest]").content.textContent);

// unfold opens a folded step by its chevron and waits until its body shows.
async function unfold(page, key) {
  const fold = page.locator(`[data-slack-step="${key}"] [data-slack-step-fold]`);
  if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
  await page.waitForFunction((k) => {
    const body = document.querySelector(`[data-slack-step="${k}"] .collapse`);
    return body && body.classList.contains("show") && !body.classList.contains("collapsing");
  }, key, { timeout: 5000 });
}

async function saveTokens(page, bot, app, wantURL = true) {
  await openTab(page);
  await unfold(page, "tokens");
  await page.fill("[data-slack-bot-token]", bot);
  await page.fill("[data-slack-app-token]", app);
  const answer = page.waitForResponse((r) => r.request().method() === "POST" && r.url().startsWith(TAB));
  await page.click('#settings-assistant-slack button[type="submit"]:not([form])');
  const res = await answer;
  if (wantURL) await page.waitForFunction(() => document.body.innerText.includes("Tokens saved."), null, { timeout: 10000 });
  return res.status();
}

// pickIn searches the tab's picker which ("owner" or "invite") for query,
// picks the member user and sends the pick. A pick that asks first leaves
// its question standing.
async function pickIn(page, which, query, user) {
  await openTab(page);
  await unfold(page, which === "owner" ? "owner" : "people");
  const form = `[data-slack-pick-form="${which}"]`;
  await page.fill(`${form} [data-slack-pick-search]`, query);
  await page.click(`${form} [data-slack-pick-option="${user}"]`, { timeout: 15000 });
  await page.click(`${form} [data-slack-pick-button]`);
}

// fixCoder sets the coder new assistants of the bot whose tab is tab run
// on, empty to ask every time, the way the tab's Coder row saves it.
async function fixCoder(page, tab, coder) {
  const res = await postTo(page, tab, { form: "coder", coder });
  if (res.status !== 200) throw new Error(`the coder ${coder} answered ${res.status}`);
}

// connectAndBind saves the tokens, waits for the connection and picks the
// fake's owner Markus, unless the bot has an owner. New assistants run on
// claude, so a message starts one without a question.
async function connectAndBind(page, fake, bot, app) {
  await saveTokens(page, bot, app);
  await until("connected", async () => (await status(page)).state === "connected", 20000);
  await fixCoder(page, TAB, "claude");
  if ((await status(page)).owner === "Markus") return;
  await postTo(page, TAB, { form: "owner", user: "U0OWNER" });
  await until("bound", async () => (await status(page)).owner === "Markus");
}

const assistants = async (page) => (await getJSON(page, "/assistants/instances")).assistants;
const transcript = async (page, id) => (await getJSON(page, `/assistants/instances/${id}?entries=50&full=1`)).messages || [];

// restartThrough has an assistant on the fake claude end the cockpit and start
// it again, the tmux server untouched.
async function restartThrough(page, id) {
  const before = (await transcript(page, id)).length;
  const sent = await postTo(page, `/assistants/${id}`, { form: "message", message: "RESTART_CHAT" });
  assert(sent.status === 200, `the message answered ${sent.status}: ${sent.text.slice(0, 200)}`);
  await until("the answer across the restart", async () => {
    const all = await transcript(page, id).catch(() => []);
    return all.length > before && all.some((m, i) => i >= before && /and after it/.test(m.content || ""));
  }, 40000);
}

// newAssistant waits for the one assistant that is not among before.
async function newAssistant(page, before) {
  const known = new Set(before.map((a) => a.id));
  return until("a new assistant", async () => (await assistants(page)).find((a) => !known.has(a.id)), 20000);
}

// sendQuotes has the assistant answer SIGNS, characters a markup could read. It
// quotes that answer with a reply and the user's message without one, by the
// icons in their heads, and sends the quotes without a text. The quote of the
// answer holds SHOWN, SIGNS as the page shows them.
const SIGNS = "a < b & *c* `d` **e**";
const SHOWN = "a < b & c d e";
async function sendQuotes(page, id) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  const idle = () => page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
  await idle();
  await page.fill("[data-assistant-input]", `ECHO_ANSWER\n${SIGNS}`);
  await page.click("[data-assistant-send]");
  const answer = page.locator('[data-assistant-log] [data-role="assistant"]').last();
  await page.waitForFunction(() => [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].at(-1)?.textContent.includes("a < b & "), null, { timeout: 30000 });
  await idle();
  await answer.locator("[data-assistant-quote-msg]").click();
  await page.click("[data-quote-tray-card] [data-quote-tray-comment]");
  await page.fill("[data-quote-tray-reply-input]", "x < y & z");
  await page.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-assistant-quote-msg]").click();
  await page.waitForFunction(() => document.querySelectorAll("[data-quote-tray-card]").length === 2, null, { timeout: 5000 });
  const messages = await page.locator("[data-assistant-log] [data-role]").count();
  await page.click("[data-assistant-send]");
  await page.waitForFunction((n) => document.querySelectorAll("[data-assistant-log] [data-role]").length >= n + 2, messages, { timeout: 30000 });
  await idle();
}

// sendFiles sends a text with files from an assistant's page. RAW is the file of
// FILES the fakes refuse once told to.
const RAW = "raw & <1>.bin";
const FILES = [
  { name: "shot.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64") },
  { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("my notes\n") },
  { name: RAW, mimeType: "application/octet-stream", buffer: Buffer.from([0, 1]) },
];
async function sendFiles(page, id, text, files) {
  await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
  await page.setInputFiles("input[data-assistant-file]", files);
  await page.waitForFunction((n) => document.querySelectorAll("[data-assistant-attachment-remove]").length === n, files.length, { timeout: 15000 });
  await page.fill("[data-assistant-input]", text);
  await page.click("[data-assistant-send]");
}

// sendSpaced attaches a picture with spaces in its name and has the assistant
// link it without the < and > Markdown asks for, beside the same link in code
// and one to a missing file.
const SPACED = "Bild von iOS (1).png";
const SPACED_ANSWER = `![Bild von iOS](user-upload/${SPACED}) and \`[x](user-upload/${SPACED})\`, [no](user-upload/not there.png)`;
const SPACED_TEXT = `Bild von iOS (user-upload/${SPACED}) and \`[x](user-upload/${SPACED})\`, [no](user-upload/not there.png)`;
async function sendSpaced(page, id) {
  await sendFiles(page, id, "MAGIC with spaces", [{ ...FILES[0], name: SPACED }]);
  await until("the answer to the picture", async () => { const last = (await transcript(page, id)).pop(); return last.role === "assistant" && last.content === "AIRPORT"; }, 30000);
  await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
  await page.fill("[data-assistant-input]", `ECHO_ANSWER\n${SPACED_ANSWER}`);
  await page.click("[data-assistant-send]");
}

// logSince reads what the instance's log gained since the call, so a check
// counts the lines of its own run on an instance other runs used before.
function logSince(path) {
  const from = path ? fs.statSync(path).size : 0;
  return () => fs.readFileSync(path).subarray(from).toString("utf8");
}

module.exports = { logSince, TAB, until, postTo, openTab, status, manifest, unfold, saveTokens, pickIn, fixCoder, connectAndBind, assistants, transcript, restartThrough, newAssistant, SIGNS, SHOWN, sendQuotes, RAW, FILES, sendFiles, SPACED, SPACED_TEXT, sendSpaced };
