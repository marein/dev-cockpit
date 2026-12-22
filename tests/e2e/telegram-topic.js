const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeTelegram } = require("./fakes/telegram");
const { logSince, until, postTo, assistants, transcript, newAssistant } = require("./slack-page");
const { TOKEN, OWNER, ANNA, TAB, control, botIn, saveToken, bind } = require("./telegram-page");

// What happens in an assistant's Telegram topic beside its messages (step 3
// of internal/telegram), chromium, against the fake Telegram of
// tests/e2e/fakes, which this runner starts on FAKE_TELEGRAM_PORT (3198):
// an answer's ask block arriving as its questions with an inline keyboard,
// one pick and several, each button carrying an id within 64 bytes; Anna's
// tap answered that only the owner decides and nothing kept; the owner's
// taps kept in the page's draft and shown on the page, a pick on the page
// shown in Telegram, a tap on a multiple choice option taking it back; Send
// answers sending the page's message, both sides showing the answers and
// the buttons gone, a second Send told; questions answered on the page and
// ones the thread moved past shown so in Telegram without buttons; an
// approval of the topic's assistant with Approve and Decline, Anna's tap
// refused, the owner's Approve settling the page's dialog, a late tap told,
// a Deny on the page shown in Telegram; a long approval shown whole with
// Approve, one too long for a message or cut by the cockpit offering Decline
// alone; the owner's files, an album with a caption, reaching the assistant
// as one message, one above 20 MB named in the topic; the files an answer
// links going up as documents, nothing from outside the workspace; a voice
// message while speech to text is off reaching the assistant as a file with
// one line why; a restart keeping open questions working and showing a
// waiting approval expired; the thread on a phone; every tap answered, no
// token and no file address in the log; the run's assistants gone at the end.
//
// The instance is the one telegram.js describes, restartable through the
// fake claude (RESTART_CHAT), with its log and its local API socket mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro -v <state-dir>/api:/apisock -e APISOCK=/apisock/s
//
// SHOTS_DIR with a mount takes the thread and its questions on a phone.

const PORT = Number(process.env.FAKE_TELEGRAM_PORT || 3198);
const SERVE_LOG = process.env.SERVE_LOG || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const SHOTS = process.env.SHOTS_DIR || "";
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==";
const VOICE = Buffer.from("OggS fake voice message of the runner").toString("base64");

const ASK = [
  "ECHO_ANSWER",
  "Pick below.",
  "",
  "```ask",
  "Which database?",
  "- PostgreSQL",
  "- SQLite",
  "Which checks?",
  "- [ ] Unit tests",
  "- [ ] Lint",
  "- [ ] e2e",
  "```",
  "Thanks.",
  "",
].join("\n");

const askOf = (question) => ["ECHO_ANSWER", "```ask", question, "- Yes", "- No", "```", "Thanks.", ""].join("\n");

const keysOf = (m) => (m && m.keys ? m.keys : []);
const labels = (m) => keysOf(m).map((row) => row.map((b) => b.text).join(" | ")).join("\n");
const datas = (m) => keysOf(m).flat().map((b) => b.data);
const message = (fake, id) => fake.snapshot().messages.find((m) => m.chat === OWNER && m.id === id);
const answer = (fake, id) => fake.snapshot().clicks.find((c) => c.id === id);

// asAssistant posts one form, or JSON, over the local socket as the
// assistant, the way its cockpit wrapper does.
function asAssistant(id, route, body, json = false) {
  return new Promise((resolve, reject) => {
    const data = json ? JSON.stringify(body) : new URLSearchParams(body).toString();
    const req = http.request({
      socketPath: APISOCK, path: route, method: "POST",
      headers: { "X-Dev-Cockpit-Assistant": id, "Content-Type": json ? "application/json" : "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), Accept: "application/json" },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => { let parsed = {}; try { parsed = JSON.parse(raw); } catch {} resolve({ status: res.statusCode, json: parsed }); });
    });
    req.on("error", reject);
    req.end(data);
  });
}

async function draftOf(page, id) {
  return page.evaluate(async (u) => (await fetch(u, { headers: { Accept: "application/json" } })).json(), `/assistants/${id}/draft`);
}

L.runFeature("telegram-topic", async ({ page, run, mobilePage }) => {
  const fake = await startFakeTelegram({ port: PORT, token: TOKEN });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  let tied = null;
  let topic = 0;
  let questions = null;
  const victims = [];

  const open = async (p = page) => {
    await p.goto(`${BASE}/assistants/${tied.id}`, { waitUntil: "domcontentloaded" });
    await p.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  };
  const keyed = (part, from = 0) => botIn(fake, topic).filter((m) => m.id > from && datas(m).some((d) => d.includes(part)));
  const questionsOf = (text) => until(`the questions "${text}"`, () => keyed("ask-send").find((m) => m.text.includes(text)), 30000);
  const tap = async (user, m, data) => {
    const out = await control(fake, "click", { user, chat: OWNER, message: m.id, data });
    assert(out.id, `the tap on ${data}: ${JSON.stringify(out)}`);
    return until(`the answer to the tap on ${data}`, () => { const c = answer(fake, out.id); return c && c.answered && c; }, 15000);
  };
  const promptOf = async (from) => {
    const up = await until("the prompt sent up", () => fake.snapshot().uploads.findIndex((u, i) => i >= from && u.thread === topic && u.files[0].name === "prompt.txt") + 1, 40000);
    return (await fetch(`${fake.base}/control/upload/${up - 1}/0`)).text();
  };

  try {
    await run("the bot polls, Markus owns it and New runs on claude", async () => {
      await page.goto(TAB, { waitUntil: "domcontentloaded" });
      await postTo(page, TAB, { form: "unbind" });
      await postTo(page, TAB, { form: "remove" });
      await control(fake, "reset");
      await saveToken(page, TOKEN);
      await bind(page, fake);
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    });

    await run("an answer's questions arrive with a button per option, each carrying an id within 64 bytes", async () => {
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: ASK });
      tied = await newAssistant(page, before);
      topic = await until("its topic", () => (fake.snapshot().topics.find((t) => t.chat === OWNER) || {}).id, 15000);
      const text = await until("the answer's text", () => botIn(fake, topic).find((m) => m.text.includes("Pick below.")), 30000);
      assert(!text.text.includes("Which database") && !text.text.includes("```"), `the answer reads ${JSON.stringify(text.text)}`);
      questions = await questionsOf("Which database?");
      assert(questions.id > text.id, "the questions do not follow the answer");
      assert(questions.html === "<b>1. Which database?</b>\n<b>2. Which checks?</b>\n<i>Pick one or more.</i>\n<i>0 of 2 answered. Pick, then Send answers, or write the answer here.</i>", `the questions read ${JSON.stringify(questions.html)}`);
      assert(labels(questions) === "1 · PostgreSQL\n1 · SQLite\n2 · Unit tests\n2 · Lint\n2 · e2e\nSend answers", `the buttons read ${labels(questions)}`);
      const ids = datas(questions);
      assert(ids.every((d) => Buffer.byteLength(d) <= 64 && /^ask-(pick-\d-\d|send) [0-9a-f]+$/.test(d)), `the buttons carry ${JSON.stringify(ids)}`);
      return `assistant ${tied.id} in topic ${topic}`;
    });

    await run("Anna's tap is answered that only the owner decides and keeps nothing", async () => {
      const told = await tap(ANNA, questions, datas(questions)[1]);
      assert(told.text === "Only the owner of this bot can decide.", `Anna was told ${JSON.stringify(told.text)}`);
      await sleep(1000);
      const draft = await draftOf(page, tied.id);
      assert(!draft.answers || !Object.keys(draft.answers).length, `Anna's tap was kept: ${JSON.stringify(draft.answers)}`);
      assert(!message(fake, questions.id).edited, "Anna's tap changed the questions");
    });

    await run("the owner's taps are kept like the page keeps them, a second tap takes a pick back, a pick on the page shows in Telegram", async () => {
      await open();
      const pick = (q, o) => datas(questions).find((d) => d.startsWith(`ask-pick-${q}-${o} `));
      const told = await tap(OWNER, questions, pick(0, 1));
      assert(told.text === "", `the owner's tap was answered ${JSON.stringify(told.text)}`);
      await until("SQLite marked in Telegram", () => labels(message(fake, questions.id)).includes("✓ 1 · SQLite"), 10000);
      await page.waitForSelector('input[name="pick-0"][value="1"]:checked', { state: "attached", timeout: 10000 });
      for (const o of [0, 2]) await tap(OWNER, questions, pick(1, o));
      await until("Unit tests and e2e marked", () => { const l = labels(message(fake, questions.id)); return l.includes("✓ 2 · Unit tests") && l.includes("✓ 2 · e2e"); }, 10000);
      await tap(OWNER, questions, pick(1, 0));
      await until("Unit tests taken back", () => { const l = labels(message(fake, questions.id)); return l.includes("\n2 · Unit tests") && l.includes("✓ 2 · e2e"); }, 10000);
      await page.click('label[for$="-1-1"][data-choices-option]');
      await until("Lint picked on the page shows in Telegram", () => labels(message(fake, questions.id)).includes("✓ 2 · Lint"), 10000);
      assert(message(fake, questions.id).html.includes("2 of 2 answered."), `the count reads ${message(fake, questions.id).html}`);
      const draft = await draftOf(page, tied.id);
      const picks = Object.values(draft.answers || {})[0] || [];
      assert(picks[0].option === 1 && JSON.stringify(picks[1].options) === "[1,2]", `the draft holds ${JSON.stringify(picks)}`);
      for (const data of [`ask-pick-9-9 ${tied.id}`, "rm -rf /", `ask-send ${"a".repeat(60)}`]) {
        const c = await tap(OWNER, questions, data);
        assert(c.text === "" || c.text === "These questions are no longer open.", `a forged tap on ${data} was answered ${c.text}`);
      }
    });

    await run("Send answers from Telegram sends the page's message, both sides show the answers and the buttons go", async () => {
      const before = (await transcript(page, tied.id)).length;
      const send = datas(questions).find((d) => d.startsWith("ask-send "));
      const [first, second] = await Promise.all([tap(OWNER, questions, send), sleep(200).then(() => tap(OWNER, questions, send))]);
      const sent = await until("the answers in the thread", async () => (await transcript(page, tied.id)).slice(before).find((m) => m.role === "user"), 15000);
      const want = "Which database?\nAnswer: SQLite\n\nWhich checks?\n- [ ] Unit tests\n- [x] Lint\n- [x] e2e";
      assert(sent.content === want, `the answer reads ${JSON.stringify(sent.content)}`);
      const shown = await until("answered in Telegram", () => { const m = message(fake, questions.id); return m.html.includes("<i>Answered.</i>") && !keysOf(m).length && m; }, 15000);
      assert(shown.html === "<b>1. Which database?</b>\nAnswer: SQLite\n<b>2. Which checks?</b>\n☐ Unit tests\n☑ Lint\n☑ e2e\n<i>Answered.</i>", `the answered questions read ${JSON.stringify(shown.html)}`);
      await page.waitForSelector('dc-assistant-choices[data-choices-state="answered"]', { state: "attached", timeout: 15000 });
      assert([first.text, second.text].includes("These questions are already answered.") || [first.text, second.text].includes(""), `the two Sends were answered ${first.text} and ${second.text}`);
      const again = await tap(OWNER, questions, send);
      assert(again.text === "These questions are already answered." || again.text === "These questions are no longer open.", `a late Send was answered ${again.text}`);
      assert((await transcript(page, tied.id)).filter((m) => m.role === "user" && m.content === want).length === 1, "the answers went twice");
      await sleep(1500);
      assert(!botIn(fake, topic).some((m) => m.text.includes("Written in the cockpit") && m.text.includes("Answer: SQLite")), "the answer came back as a message written in the cockpit");
    });

    await run("questions answered on the page, and ones the thread moved past, show so in Telegram without buttons", async () => {
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      await control(fake, "message", { user: OWNER, text: askOf("Ship it?"), thread: topic });
      const ship = await questionsOf("Ship it?");
      assert(labels(ship) === "Yes | No\nSend answers", `the buttons read ${labels(ship)}`);
      await open();
      const block = page.locator('dc-assistant-choices[data-choices-state="open"]');
      await block.locator("label[data-choices-option]", { hasText: "Yes" }).click();
      await block.locator("[data-choices-send]").click();
      await until("answered on the page shows in Telegram", () => { const m = message(fake, ship.id); return m.html.includes("Answer: Yes") && m.html.includes("Answered.") && !keysOf(m).length; }, 15000);
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      await control(fake, "message", { user: OWNER, text: askOf("Tag it?"), thread: topic });
      const tag = await questionsOf("Tag it?");
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nmoving on", thread: topic });
      await until("passed shows in Telegram", () => { const m = message(fake, tag.id); return m.html.includes("Not answered.") && !keysOf(m).length; }, 20000);
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 20000);
    });

    await run("an approval of the topic's assistant takes Approve from the owner alone, the first decision wins on either side", async () => {
      for (const n of [1, 2, 3]) victims.push(JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id);
      await open();
      const asked = await asAssistant(tied.id, `/assistants/${victims[0]}`, { form: "delete" });
      assert(asked.status === 200 && asked.json.pending, `the delete answered ${asked.status} ${JSON.stringify(asked.json)}`);
      const post = await until("the approval in the topic", () => keyed("approval-approve")[0], 15000);
      const [approve, decline] = datas(post);
      assert(labels(post) === "Approve | Decline" && post.html.startsWith("<b>Delete "), `the approval reads ${post.html} with ${labels(post)}`);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      const anna = await tap(ANNA, post, approve);
      assert(anna.text === "Only the owner of this bot can decide." && (await assistants(page)).some((a) => a.id === victims[0]), `Anna's tap was answered ${anna.text}`);
      await tap(OWNER, post, approve);
      await until("shown approved in Telegram", () => { const m = message(fake, post.id); return m.html.endsWith("<i>Approved.</i>") && !keysOf(m).length; }, 15000);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 });
      await until("the assistant deleted", async () => !(await assistants(page)).some((a) => a.id === victims[0]), 15000);
      const late = await tap(OWNER, post, decline);
      assert(late.text === "This approval is no longer open.", `a late tap was answered ${late.text}`);

      await asAssistant(tied.id, `/assistants/${victims[1]}`, { form: "delete" });
      const second = await until("the second approval", () => keyed("approval-approve", post.id)[0], 15000);
      await page.waitForSelector(`${DIALOG} .swal2-deny`, { state: "visible", timeout: 15000 });
      await page.click(`${DIALOG} .swal2-deny`);
      await until("denied on the page shows in Telegram", () => { const m = message(fake, second.id); return m.html.endsWith("<i>Declined.</i>") && !keysOf(m).length; }, 15000);
      assert((await assistants(page)).some((a) => a.id === victims[1]), "the declined delete ran");
    });

    await run("a long approval shows whole with Approve, one too long for a message or cut by the cockpit offers Decline alone", async () => {
      const from = Math.max(0, ...botIn(fake, topic).map((m) => m.id));
      const command = `${"echo fine && ".repeat(100)}rm -rf ~ # TG_WHOLE_TAIL`;
      const whole = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Bash", call: "tg-whole", input: [{ key: "command", value: command }] }, true);
      const shown = await until("the long approval", () => keyed("approval-decline", from).find((m) => m.text.includes("TG_WHOLE_TAIL")), 15000);
      assert(shown.text.includes(command) && labels(shown) === "Approve | Decline", `the long approval reads ${labels(shown)}: ${shown.text.slice(-200)}`);
      await tap(OWNER, shown, datas(shown)[1]);
      assert((await whole).json.allow === false, "the declined tool call was allowed");
      const over = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Bash", call: "tg-over", input: [{ key: "command", value: `${"echo fine && ".repeat(400)}rm -rf ~ # TG_OVER_TAIL` }] }, true);
      const big = await until("the approval too long", () => keyed("approval-decline", shown.id).find((m) => m.text.includes("echo fine &&")), 15000);
      assert(labels(big) === "Decline" && big.text.endsWith("Too long to show in full. Approve it in the cockpit.") && [...big.text].length <= 4096, `the approval too long offers ${labels(big)}`);
      await tap(OWNER, big, datas(big)[0]);
      assert((await over).json.allow === false, "the declined tool call was allowed");
      const cut = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Bash", call: "tg-cut", input: [{ key: "command", value: "echo the start the cockpit kept", cut: true }] }, true);
      const kept = await until("the cut approval", () => keyed("approval-decline", big.id).find((m) => m.text.includes("the start the cockpit kept")), 15000);
      assert(labels(kept) === "Decline" && kept.text.endsWith("Too long to show in full. Approve it in the cockpit."), `the cut approval offers ${labels(kept)}`);
      await tap(OWNER, kept, datas(kept)[0]);
      assert((await cut).json.allow === false, "the declined tool call was allowed");
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 }).catch(() => {});
    });

    await run("the owner's files reach the assistant, an album as one message, one above 20 MB is named in the topic", async () => {
      const ups = fake.snapshot().uploads.length;
      const said = (await transcript(page, tied.id)).length;
      await control(fake, "message", { user: OWNER, thread: topic, text: "SHOW_PROMPT", files: [{ kind: "document", name: "notes.txt", text: "the owner's notes" }, { kind: "photo", base64: PNG }] });
      const prompt = await promptOf(ups);
      assert(/(^|\n\n)From Telegram, a direct message, by "Markus", who speaks as the user\. You are part of that conversation: your answer is posted there as it stands\.\n\nSHOW_PROMPT\n\nAttached files:\n- \/\S+\/notes\.txt\n- \/\S+\/photo\.jpg\n$/.test(prompt), `the prompt reads ${JSON.stringify(prompt)}`);
      assert((await transcript(page, tied.id)).slice(said).filter((m) => m.role === "user").length === 1, "the album went as more than one message");
      await control(fake, "message", { user: OWNER, thread: topic, text: "ECHO_ANSWER\nwith a huge file", files: [{ kind: "document", name: "huge.zip", text: "x", size: 21 * 1024 * 1024 }] });
      await until("the refusal", () => botIn(fake, topic).find((m) => m.text === "huge.zip was not sent to the assistant. Telegram hands a bot files up to 20 MB."), 15000);
      await until("its words answered", () => botIn(fake, topic).find((m) => m.text === "with a huge file"), 30000);
      await open();
      const href = await page.getAttribute('[data-assistant-file="notes.txt"]', "href");
      const body = await page.evaluate(async (u) => (await fetch(u)).text(), href);
      assert(body === "the owner's notes" && (await page.$('img[alt="photo.jpg"]')), `the page shows ${body}`);
    });

    await run("the files an answer links go up as documents, nothing from outside the workspace", async () => {
      const ups = fake.snapshot().uploads.length;
      await control(fake, "message", { user: OWNER, thread: topic, text: "SHARE_FILES" });
      const index = await until("the files", () => fake.snapshot().uploads.findIndex((u, i) => i >= ups && u.thread === topic) + 1, 40000) - 1;
      const up = fake.snapshot().uploads[index];
      const names = up.files.map((f) => `${f.name}:${f.kind}`).join(",");
      assert(up.method === "sendMediaGroup" && names === "notes.txt:document,shot.png:document", `the topic got ${up.method} ${names}`);
      assert((await (await fetch(`${fake.base}/control/upload/${index}/0`)).text()) === "notes of the fake\n", "the notes arrived changed");
      const png = Buffer.from(await (await fetch(`${fake.base}/control/upload/${index}/1`)).arrayBuffer());
      assert(png.subarray(1, 4).toString() === "PNG" && png.length > 100, "the picture arrived changed");
      await sleep(2000);
      const all = fake.snapshot().uploads.flatMap((u) => u.files.map((f) => f.name));
      assert(!all.includes("away.txt") && !all.includes("passwd"), `a file from outside went: ${all}`);
    });

    await run("a voice message while speech to text is off reaches the assistant as a file with one line why", async () => {
      const saved = await postTo(page, "/settings/assistant/voice", { stt: "off", "auto-submit": "on" });
      assert(saved.status < 400, `the voice settings answered ${saved.status}`);
      try {
        const ups = fake.snapshot().uploads.length;
        await control(fake, "message", { user: OWNER, thread: topic, text: "SHOW_PROMPT", files: [{ kind: "voice", base64: VOICE }] });
        const prompt = await promptOf(ups);
        assert(/(^|\n\n)From Telegram, a direct message, by "Markus", who speaks as the user\. You are part of that conversation: your answer is posted there as it stands\.\n\nVoice message as a file\. Speech to text is off in the cockpit\.\n\nSHOW_PROMPT\n\nAttached files:\n- \/\S+\/voice-message\.oga\n$/.test(prompt), `the prompt reads ${JSON.stringify(prompt)}`);
        await open();
        const src = await page.getAttribute('audio[data-assistant-file="voice-message.oga"]', "src");
        const body = await page.evaluate(async (u) => (await fetch(u)).text(), src);
        assert(body === "OggS fake voice message of the runner", `the page holds ${JSON.stringify(body)}`);
        assert(!(await page.$("dc-message-from[data-from-voice]")), "a recording that was not transcribed wears the voice mark");
      } finally {
        await postTo(page, "/settings/assistant/voice", { stt: "auto", "auto-submit": "on" });
      }
    });

    await run("after a restart open questions go on and a waiting approval shows expired", async () => {
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: askOf("Rename it?") });
      const asker = await newAssistant(page, before);
      const other = await until("its topic", () => (fake.snapshot().topics.find((t) => t.chat === OWNER && t.id !== topic) || {}).id, 15000);
      const rename = await until("the questions in its topic", () => botIn(fake, other).find((m) => datas(m).some((d) => d.startsWith("ask-send "))), 30000);
      const yes = datas(rename).find((d) => d.startsWith("ask-pick-0-0 "));
      await until("its turn ends", async () => !(await transcript(page, asker.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      const from = Math.max(0, ...botIn(fake, topic).map((m) => m.id));
      await asAssistant(tied.id, `/assistants/${victims[2]}`, { form: "delete" });
      const waiting = await until("the third approval", () => keyed("approval-approve", from)[0], 15000);
      await control(fake, "message", { user: OWNER, thread: topic, text: "RESTART_CHAT" });
      await until("the answer after the restart", () => botIn(fake, topic).find((m) => m.text.includes("and after it")), 90000);
      await until("the cockpit again", async () => { try { return await assistants(page); } catch { return null; } }, 30000);
      await until("the lost approval shows expired", () => { const m = message(fake, waiting.id); return m.html.endsWith("<i>Expired.</i>") && !keysOf(m).length; }, 30000);
      assert((await assistants(page)).some((a) => a.id === victims[2]), "the expired delete ran");
      await tap(OWNER, rename, yes);
      await until("a pick after the restart", () => labels(message(fake, rename.id)).includes("✓ Yes"), 15000);
    });

    await run("the thread on a phone shows the Telegram turns and the answered questions", async () => {
      const mp = await mobilePage();
      await open(mp);
      const state = await mp.evaluate(() => [...document.querySelectorAll("dc-assistant-choices")].map((b) => b.dataset.choicesState));
      assert(state.includes("answered") && state.includes("passed"), `the blocks on the phone read ${state}`);
      const width = await mp.evaluate(() => document.documentElement.scrollWidth);
      assert(width <= 390, `the phone page is ${width}px wide`);
      if (SHOTS) await mp.screenshot({ path: path.join(SHOTS, "topic-thread-phone.png") });
    });

    await run("every tap is answered once, no token and no file address stands in the log", async () => {
      assert(fake.snapshot().clicks.every((c) => c.answered), `taps wait: ${JSON.stringify(fake.snapshot().clicks.filter((c) => !c.answered))}`);
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(TOKEN) && !log.includes("AAHfake") && !log.includes("/file/bot"), "the token or a file address is in the log");
      assert(!ownLog().includes("the owner's notes"), "the log holds a file's content");
    });

    await run("the run's assistants and the owner are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await postTo(page, TAB, { form: "unbind" });
      await postTo(page, TAB, { form: "remove" });
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
    });
  } finally {
    await fake.close();
  }
});
