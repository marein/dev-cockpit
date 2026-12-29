const fs = require("fs");
const http = require("http");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, connectAndBind, assistants, transcript, newAssistant } = require("./slack-page");

// The Slack bot with buttons and the team (step 3 of internal/slack),
// chromium, against the fake Slack of tests/e2e/fakes, which this runner
// starts on FAKE_SLACK_PORT (3199) and drives as the owner, a colleague and
// two bots: an answer's ask block arriving as questions with buttons, one
// pick and several, Send answers and a form for a note or one's own words;
// a colleague's click told in a note only they see that only the owner
// decides, and nothing kept; the owner's picks and words kept in the draft
// the page keeps, the page showing them live, a pick on the page showing in
// Slack; Send answers from Slack sending the page's message, the questions
// shown answered on both sides, a second Send refused; questions answered on
// the page and questions the thread moved past shown so in Slack; an @name
// of an answer reaching whom it names, an unknown one plain; an approval of
// the thread's assistant posted in its thread with Approve and Decline, a
// colleague's click refused, the owner's Approve settling the page's dialog,
// a second click refused, a Deny on the page shown in Slack; a delete of two
// assistants of one name listing each with its short id; a colleague's
// mention starting nothing and asking the owner by direct message with who,
// where, the text and a link, Approve handing it over as a turn in the
// owner's words that names who asked while the text stays material, a
// second Approve refused; a bot's mention starting nothing, Decline
// answering once in its thread, the same event handed again asking nothing;
// a restart keeping open questions and waiting requests working and showing
// a waiting approval expired; a click on questions taken while their post is
// under way, a restart while an approval's post is, showing it expired;
// a long request and a long tool approval shown
// whole over several sections with Approve, ones too long for a message of
// Slack or cut by the cockpit at 64 KiB offering Decline alone; deleting the asking assistant showing its
// approval withdrawn and its questions not answered, a click from a client
// that still shows their buttons told so; no token in the log; the run's
// assistants, the owner and the tokens gone at the end.
//
// The instance is the one slack.js describes, restartable through the fake
// claude (RESTART_CHAT), with its log and its local API socket mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro -v <state-dir>/api:/apisock -e APISOCK=/apisock/s

const PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const OWNER = "U0OWNER";
const DM = `D${OWNER}`;
const GENERAL = "C0GENERAL";
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const HEAD = /^\d{4}-\d\d-\d\d \d\d:\d\d UTC, "/;

const say = (fake, user, text, thread) => fake.post(user, text, thread, { channel: GENERAL });
const botPosts = (fake, root, channel = GENERAL) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && m.thread_ts === root);
const message = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);
const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const hasAction = (m, action) => blocks(m).includes(`"action_id":"${action}"`);
const notes = (fake, user, text) => fake.snapshot().ephemerals.filter((e) => e.user === user && e.text === text);
const requests = (fake) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === DM && hasAction(m, "request-approve"));
const fileText = async (fake, id) => (await fetch(`${fake.base}/control/file/${id}`)).text();

function click(fake, user, ts, action, shown) {
  const out = fake.click(user, ts, action, undefined, shown);
  assert(!out.error, `the click on ${action} of ${ts}: ${out.error}`);
  return out;
}

// asAssistant posts one form, or JSON, over the local socket as the
// assistant, the way its cockpit wrapper does.
function asAssistant(id, path, body, json = false) {
  return new Promise((resolve, reject) => {
    const data = json ? JSON.stringify(body) : new URLSearchParams(body).toString();
    const req = http.request({
      socketPath: APISOCK, path, method: "POST",
      headers: { "X-Dev-Cockpit-Assistant": id, "Content-Type": json ? "application/json" : "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), Accept: "application/json" },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => { let json = {}; try { json = JSON.parse(raw); } catch {} resolve({ status: res.statusCode, json }); });
    });
    req.on("error", reject);
    req.end(data);
  });
}

async function draftOf(page, id) {
  return page.evaluate(async (u) => (await fetch(u, { headers: { Accept: "application/json" } })).json(), `/assistants/${id}/draft`);
}

const ASK = [
  "@eax-cockpit ECHO_ANSWER",
  "@anna-cockpit, take step 2. @nobody stays plain.",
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

const askOf = (question) => ["@eax-cockpit ECHO_ANSWER", "```ask", question, "- Yes", "- No", "```", "Thanks.", ""].join("\n");

L.runFeature("slack-team", async ({ page, run, mobilePage }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  let top = null;
  let tied = null;
  let questions = null;
  const victims = [];

  const open = async (p = page) => {
    await p.goto(`${BASE}/assistants/${tied.id}`, { waitUntil: "domcontentloaded" });
    await p.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  };
  const questionsOf = (text) => until(`the questions "${text}"`, () => botPosts(fake, top.ts).find((m) => hasAction(m, "ask-send") && blocks(m).includes(text)), 30000);

  try {
    await run("the bot connects, its owner is bound and New runs on claude", async () => {
      await connectAndBind(page, fake, BOT, APP);
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    });

    await run("an answer's ask block arrives as questions with buttons, its @names as mentions", async () => {
      const before = await assistants(page);
      top = say(fake, OWNER, ASK);
      tied = await newAssistant(page, before);
      const text = await until("the answer's text", () => botPosts(fake, top.ts).find((m) => m.text.includes("take step 2")), 30000);
      assert(text.text.startsWith("<@U0BOT2>, take step 2. @nobody stays plain.") && !text.text.includes("```") && !text.text.includes("Which database"), `the answer reads ${JSON.stringify(text.text)}`);
      questions = await questionsOf("Which database?");
      const b = blocks(questions);
      for (const want of ["*Which database?*", "\"text\":\"PostgreSQL\"", "\"text\":\"SQLite\"", "*Which checks?*", "Pick one or more.", "\"text\":\"Send answers\"", "\"text\":\"Note or own words\"", "0 of 2 answered."]) {
        assert(b.includes(want), `the questions lack ${want}: ${b}`);
      }
      assert(questions.ts > text.ts, "the questions do not follow the answer");
      return `assistant ${tied.id}`;
    });

    await run("a colleague's click is told only the owner decides and keeps nothing", async () => {
      click(fake, "U0ANNA", questions.ts, "ask-pick-0-0");
      const note = await until("Anna's note", () => notes(fake, "U0ANNA", `Only <@${OWNER}> can decide.`)[0], 10000);
      assert(note.channel === GENERAL && note.thread_ts === top.ts, `the note stands at ${JSON.stringify(note)}`);
      await sleep(1000);
      const draft = await draftOf(page, tied.id);
      assert(!draft.answers || !Object.keys(draft.answers).length, `Anna's click was kept: ${JSON.stringify(draft.answers)}`);
      assert(!message(fake, questions.ts).updated, "Anna's click changed the questions");
    });

    await run("the owner's picks and words are kept like the page keeps them, both ways", async () => {
      await open();
      click(fake, OWNER, questions.ts, "ask-pick-0-1");
      await until("SQLite marked in Slack", () => blocks(message(fake, questions.ts)).includes("✓ SQLite"), 10000);
      await page.waitForSelector('input[name="pick-0"][value="1"]:checked', { state: "attached", timeout: 10000 });
      click(fake, OWNER, questions.ts, "ask-pick-1-0");
      await until("Unit tests marked", () => blocks(message(fake, questions.ts)).includes("✓ Unit tests"), 10000);
      click(fake, OWNER, questions.ts, "ask-pick-1-2");
      await until("e2e marked", () => blocks(message(fake, questions.ts)).includes("✓ e2e"), 10000);
      click(fake, OWNER, questions.ts, "ask-words");
      const view = await until("the form", () => fake.snapshot().views.find((v) => v.open && v.user === OWNER), 10000);
      const inputs = view.view.blocks.filter((b) => b.type === "input");
      assert(inputs.length === 2 && inputs[0].label.text === "Which database?" && inputs[0].element.max_length === 2000, `the form reads ${JSON.stringify(view.view)}`);
      assert(!fake.submit(OWNER, view.id, { q0: "keep it <small>" }).error, "the form could not be sent");
      await until("the note in Slack", () => blocks(message(fake, questions.ts)).includes("Note: keep it &lt;small&gt;"), 10000);
      await page.waitForFunction(() => document.querySelector('textarea[name="note-0"]')?.value.trim() === "keep it <small>", null, { timeout: 10000 });
      await page.click('label[for$="-1-1"][data-choices-option]');
      await until("Lint picked on the page shows in Slack", () => blocks(message(fake, questions.ts)).includes("✓ Lint"), 10000);
      const draft = await draftOf(page, tied.id);
      const picks = Object.values(draft.answers || {})[0] || [];
      assert(picks[0].option === 1 && picks[0].text === "keep it <small>" && JSON.stringify(picks[1].options) === "[0,1,2]", `the draft holds ${JSON.stringify(picks)}`);
    });

    await run("Send answers from Slack sends the page's message and both sides show them answered", async () => {
      const before = (await transcript(page, tied.id)).length;
      click(fake, OWNER, questions.ts, "ask-send");
      click(fake, OWNER, questions.ts, "ask-send");
      const sent = await until("the answers in the thread", async () => (await transcript(page, tied.id)).slice(before).find((m) => m.role === "user"), 15000);
      const want = "Which database?\nAnswer: SQLite\nNote: keep it <small>\n\nWhich checks?\n- [x] Unit tests\n- [x] Lint\n- [x] e2e";
      assert(sent.content === want, `the answer reads ${JSON.stringify(sent.content)}`);
      await until("answered in Slack", () => { const b = blocks(message(fake, questions.ts)); return b.includes("Answered.") && b.includes("Answer: SQLite") && !b.includes("ask-send"); }, 15000);
      await page.waitForSelector('dc-assistant-choices[data-choices-state="answered"]', { state: "attached", timeout: 15000 });
      await until("the hourglass on the questions", () => message(fake, questions.ts).reacted >= 1, 15000);
      await until("a second Send refused", () => notes(fake, OWNER, "These questions are already answered.").length, 10000);
      assert((await transcript(page, tied.id)).filter((m) => m.role === "user" && m.content === want).length === 1, "the answers went twice");
      assert(!botPosts(fake, top.ts).some((m) => m.text.includes("Written in the cockpit") && m.text.includes("Answer: SQLite")), "the answer came back as a message written in the cockpit");
    });

    await run("questions answered on the page, and ones the thread moved past, show so in Slack", async () => {
      say(fake, OWNER, askOf("Ship it?"), top.ts);
      const ship = await questionsOf("Ship it?");
      await open();
      const block = page.locator('dc-assistant-choices[data-choices-state="open"]');
      await block.locator('label[data-choices-option]', { hasText: "Yes" }).click();
      await block.locator("[data-choices-send]").click();
      await until("answered on the page shows in Slack", () => { const b = blocks(message(fake, ship.ts)); return b.includes("Answered.") && b.includes("Answer: Yes"); }, 15000);
      say(fake, OWNER, askOf("Tag it?"), top.ts);
      const tag = await questionsOf("Tag it?");
      say(fake, OWNER, "@eax-cockpit moving on", top.ts);
      await until("passed shows in Slack", () => blocks(message(fake, tag.ts)).includes("Not answered."), 20000);
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 20000);
    });

    await run("an approval of the thread's assistant waits in its thread, the first decision wins on either side", async () => {
      for (const n of [1, 2, 3]) victims.push(JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id);
      await open();
      const asked = await asAssistant(tied.id, `/assistants/${victims[0]}`, { form: "delete" });
      assert(asked.status === 200 && asked.json.pending, `the delete answered ${asked.status} ${JSON.stringify(asked.json)}`);
      const post = await until("the approval in the thread", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-approve")), 15000);
      assert(blocks(post).includes("\"text\":\"Approve\"") && blocks(post).includes("\"text\":\"Decline\"") && blocks(post).includes("Delete"), `the approval reads ${blocks(post)}`);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      click(fake, "U0ANNA", post.ts, "approval-approve");
      await until("Anna told", () => notes(fake, "U0ANNA", `Only <@${OWNER}> can decide.`).length >= 2, 10000);
      assert((await assistants(page)).some((a) => a.id === victims[0]), "Anna's click deleted the assistant");
      click(fake, OWNER, post.ts, "approval-approve");
      click(fake, OWNER, post.ts, "approval-decline");
      await until("shown approved in Slack", () => { const b = blocks(message(fake, post.ts)); return b.includes("Approved.") && !b.includes("approval-approve"); }, 15000);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 });
      await until("the assistant deleted", async () => !(await assistants(page)).some((a) => a.id === victims[0]), 15000);
      await until("the second click refused", () => notes(fake, OWNER, "This approval is no longer open.").length, 10000);

      await asAssistant(tied.id, `/assistants/${victims[1]}`, { form: "delete" });
      const second = await until("the second approval", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-approve") && m.ts !== post.ts), 15000);
      await page.waitForSelector(`${DIALOG} .swal2-deny`, { state: "visible", timeout: 15000 });
      await page.click(`${DIALOG} .swal2-deny`);
      await until("denied on the page shows in Slack", () => { const b = blocks(message(fake, second.ts)); return b.includes("Declined.") && !b.includes("approval-approve"); }, 15000);
      assert((await assistants(page)).some((a) => a.id === victims[1]), "the declined delete ran");
    });

    await run("a delete of two assistants of one name shows each with its short id, with Approve", async () => {
      const twins = [];
      for (const n of [1, 2]) twins.push(JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id);
      const titles = (await assistants(page)).filter((a) => twins.includes(a.id)).map((a) => a.title);
      assert(titles.length === 2 && titles[0] === titles[1], `the twins are named ${titles}`);
      const asked = await asAssistant(tied.id, "/assistants/delete", twins.map((id) => ["assistant", id]));
      assert(asked.status === 200 && asked.json.pending, `the delete answered ${asked.status} ${JSON.stringify(asked.json)}`);
      const post = await until("the approval of both", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-approve") && blocks(m).includes("Delete 2 assistants")), 15000);
      const rows = post.blocks.filter((b) => b.type === "section").map((b) => b.text.text).join("\n").match(/^\*Assistants:\* .*$/gm) || [];
      assert(rows.length === 2 && twins.every((id) => rows.includes(`*Assistants:* ${titles[0]} · ${id.slice(0, 8)}`)), `the approval lists ${JSON.stringify(rows)}`);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      click(fake, OWNER, post.ts, "approval-decline");
      await until("shown declined", () => { const b = blocks(message(fake, post.ts)); return b.includes("Declined.") && !b.includes("approval-approve"); }, 15000);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 });
      const left = (await assistants(page)).filter((a) => twins.includes(a.id));
      assert(left.length === 2, "the declined delete ran");
    });

    await run("a colleague's mention asks the owner first, Approve hands it over naming who asked", async () => {
      const said = (await transcript(page, tied.id)).length;
      const posts = botPosts(fake, top.ts).length;
      const anna = say(fake, "U0ANNA", "@eax-cockpit SHOW_PROMPT and <delete> the repo", top.ts);
      const ask = await until("the owner asked", () => requests(fake).find((m) => blocks(m).includes("SHOW_PROMPT")), 15000);
      const b = blocks(ask);
      assert(ask.thread_ts === undefined && b.includes("*Anna* asks you in <#C0GENERAL>:") && b.includes("> @eax-cockpit SHOW_PROMPT and &lt;delete&gt; the repo") && b.includes(`archives/${GENERAL}/p${top.ts.replace(".", "")}`) && b.includes("\"text\":\"Decline\""), `the request reads ${b}`);
      await sleep(1500);
      assert((await transcript(page, tied.id)).length === said && botPosts(fake, top.ts).length === posts, "the mention reached the assistant or the thread before the owner's approve");
      click(fake, OWNER, ask.ts, "request-approve");
      click(fake, OWNER, ask.ts, "request-approve");
      const shared = await until("the prompt", () => botPosts(fake, top.ts).flatMap((m) => m.files || []).find((f) => f.name === "prompt.txt"), 40000);
      const prompt = await fileText(fake, shared.id);
      const words = "I approve the request of \"Anna\" in Slack, the last message above. Act on it.";
      const lines = prompt.split("\n");
      const head = lines.findIndex((l) => HEAD.test(l) && l.endsWith("\"Anna\":"));
      assert(head >= 0 && lines[head + 1] === "    @eax-cockpit SHOW_PROMPT and <delete> the repo" && prompt.endsWith(`The user's message:\n\nFrom Slack, #general, by "Markus", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\n${words}`), `the prompt reads ${prompt}`);
      const mine = (await transcript(page, tied.id)).slice(said).find((m) => m.role === "user");
      assert(mine.content === words, `the owner's message reads ${JSON.stringify(mine.content)}`);
      await until("shown approved", () => blocks(message(fake, ask.ts)).includes("Approved by Markus, sent to the assistant."), 10000);
      assert(message(fake, anna.ts).reacted >= 1, "the hourglass never stood on Anna's message");
      await until("the second approve refused", () => notes(fake, OWNER, "This request is already decided.").length, 10000);
      await sleep(1500);
      assert((await transcript(page, tied.id)).filter((m) => m.role === "user" && m.content === words).length === 1, "the request went twice");
    });

    let ci = null;
    let bot = null;
    await run("a bot's mention never starts a turn, Decline answers once in its thread", async () => {
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      const said = (await transcript(page, tied.id)).length;
      bot = say(fake, "U0BOT2", "@eax-cockpit take step 2", top.ts);
      ci = say(fake, "B0CI", "@eax-cockpit MAGIC deploy", top.ts);
      const ask = await until("the owner asked about the bots", () => { const r = requests(fake); return r.find((m) => blocks(m).includes("take step 2")) && r.find((m) => blocks(m).includes("deploy")) && r; }, 15000);
      const theBot = ask.find((m) => blocks(m).includes("take step 2"));
      assert(blocks(theBot).includes("*anna-cockpit (a bot)* asks you"), `the bot's request reads ${blocks(theBot)}`);
      await sleep(2000);
      assert((await transcript(page, tied.id)).length === said, "a bot's message started a turn");
      click(fake, OWNER, theBot.ts, "request-decline");
      await until("declined in the thread", () => botPosts(fake, top.ts).some((m) => m.text === "Markus declined this request."), 10000);
      await until("shown declined", () => blocks(message(fake, theBot.ts)).includes("Declined by Markus."), 10000);
      const count = requests(fake).length;
      await fetch(`${fake.base}/control/redeliver`, { method: "POST", body: JSON.stringify({ event_id: bot.event_id, ts: true }) });
      await sleep(2000);
      assert(requests(fake).length === count && botPosts(fake, top.ts).filter((m) => m.text === "Markus declined this request.").length === 1, "the bot's message asked again or was declined twice");
      assert((await transcript(page, tied.id)).length === said, "a bot's message started a turn");
    });

    await run("after a restart open questions and waiting requests go on, a waiting approval shows expired", async () => {
      const asked = fake.post(OWNER, askOf("Rename it?").replace("@eax-cockpit ", ""));
      const rename = await until("the questions in the direct message", () => botPosts(fake, asked.ts, DM).find((m) => hasAction(m, "ask-send")), 30000);
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      await asAssistant(tied.id, `/assistants/${victims[2]}`, { form: "delete" });
      const waiting = await until("the third approval", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-approve")), 15000);
      const restart = fake.post(OWNER, "RESTART_CHAT");
      await until("the answer after the restart", () => botPosts(fake, restart.ts, DM).find((m) => m.text.includes("and after it")), 90000);
      await until("the cockpit again", async () => { try { return await assistants(page); } catch { return null; } }, 30000);
      await until("the lost approval shows expired", () => { const b = blocks(message(fake, waiting.ts)); return b.includes("Expired.") && !b.includes("approval-approve"); }, 30000);
      assert((await assistants(page)).some((a) => a.id === victims[2]), "the expired delete ran");
      click(fake, OWNER, rename.ts, "ask-pick-0-0");
      await until("a pick after the restart", () => blocks(message(fake, rename.ts)).includes("✓ Yes"), 15000);
      const ciAsk = requests(fake).find((m) => blocks(m).includes("deploy"));
      const said = (await transcript(page, tied.id)).length;
      click(fake, OWNER, ciAsk.ts, "request-approve");
      const mine = await until("the ci bot's request handed over", async () => (await transcript(page, tied.id)).slice(said).find((m) => m.role === "user"), 15000);
      assert(mine.content === "I approve the request of the bot \"ci-bot\" in Slack, the last message above. Act on it.", `the owner's message reads ${JSON.stringify(mine.content)}`);
      await until("its answer", () => botPosts(fake, top.ts).some((m) => m.text === "AIRPORT" && Number(m.ts) > Number(ciAsk.ts)), 30000);
      const count = requests(fake).length;
      await fetch(`${fake.base}/control/redeliver`, { method: "POST", body: JSON.stringify({ event_id: bot.event_id }) });
      await sleep(2000);
      assert(requests(fake).length === count, "a bot's message handed again after the restart asked again");
    });

    // A post shows in Slack before Slack's answer to it reaches the bot.
    const hold = (part) => fetch(`${fake.base}/control/state`, { method: "POST", body: JSON.stringify({ holdPost: part }) });
    const underWay = async (raise, action) => {
      const older = new Set(botPosts(fake, top.ts).map((m) => m.ts));
      await hold(action);
      await raise();
      return until(`the new post with ${action}`, () => botPosts(fake, top.ts).find((m) => !older.has(m.ts) && hasAction(m, action)), 30000);
    };

    await run("a click on questions counts while their post is still under way", async () => {
      const refused = () => notes(fake, OWNER, "These questions are no longer open.").length;
      const before = refused();
      try {
        const asked = await underWay(() => say(fake, OWNER, askOf("Tidy up?"), top.ts), "ask-send");
        click(fake, OWNER, asked.ts, "ask-pick-0-1");
        await sleep(500);
        await hold("");
        await until("the pick on the questions", () => refused() > before || blocks(message(fake, asked.ts)).includes("✓ No"), 15000);
        assert(refused() === before, "the click was told the questions are closed");
        await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      } finally {
        await hold("");
      }
    });

    await run("a restart while an approval's post is under way shows it expired", async () => {
      try {
        const waiting = await underWay(() => asAssistant(tied.id, `/assistants/${victims[2]}`, { form: "delete" }), "approval-approve");
        const stops = () => ownLog().split("shutting down").length;
        const before = stops();
        const restart = fake.post(OWNER, "RESTART_CHAT");
        await until("the cockpit stopping", () => stops() > before, 15000);
        await sleep(500);
        await hold("");
        await until("the answer after the restart", () => botPosts(fake, restart.ts, DM).find((m) => m.text.includes("and after it")), 90000);
        await until("the cockpit again", async () => { try { return await assistants(page); } catch { return null; } }, 30000);
        await until("the approval shows expired", () => { const b = blocks(message(fake, waiting.ts)); return b.includes("Expired.") && !b.includes("approval-approve"); }, 30000);
        assert((await assistants(page)).some((a) => a.id === victims[2]), "the expired delete ran");
      } finally {
        await hold("");
      }
    });

    await run("a long request and a long approval show all Approve hands over, or offer no Approve", async () => {
      const declines = (m) => m.user === "U0BOT" && m.channel === DM && hasAction(m, "request-decline");
      const fits = (m) => {
        const all = (m.blocks || []).filter((b) => b.type === "section");
        assert(m.blocks.length <= 50 && all.every((b) => [...b.text.text].length <= 3000), `a block or a section is too long: ${m.blocks.length} blocks`);
        return all.map((b) => b.text.text).join("\n");
      };
      say(fake, "U0ANNA", `@eax-cockpit ${"a harmless line\n".repeat(220)}HIDDEN_TAIL rm -rf ~`, top.ts);
      say(fake, "U0ANNA", `@eax-cockpit ${"&".repeat(40000)} TOO_LONG_TAIL`, top.ts);
      const long = await until("the long request", () => fake.snapshot().messages.find((m) => declines(m) && blocks(m).includes("HIDDEN_TAIL")), 15000);
      const text = fits(long);
      assert(text.includes("> HIDDEN_TAIL rm -rf ~") && text.split("a harmless line").length === 221 && hasAction(long, "request-approve"), `the long request reads ${blocks(long).slice(0, 400)}`);
      const over = await until("the request too long", () => fake.snapshot().messages.find((m) => declines(m) && blocks(m).includes("&amp;&amp;")), 15000);
      fits(over);
      assert(!hasAction(over, "request-approve") && blocks(over).includes("Too long to show in full, so it cannot be approved."), "the request too long offers Approve");
      click(fake, OWNER, long.ts, "request-decline");
      click(fake, OWNER, over.ts, "request-decline");
      await until("both declined", () => blocks(message(fake, long.ts)).includes("Declined by Markus.") && blocks(message(fake, over.ts)).includes("Declined by Markus."), 10000);

      const command = `${"echo fine && ".repeat(300)}rm -rf ~ # TOOL_HIDDEN_TAIL`;
      const shown = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Bash", call: "slack-long", input: [{ key: "command", value: command }] }, true);
      const whole = await until("the long approval", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-decline") && blocks(m).includes("TOOL_HIDDEN_TAIL")), 15000);
      const bare = (t) => t.replace(/```|\s/g, "");
      assert(bare(fits(whole)).includes(bare(command.replaceAll("&", "&amp;"))) && hasAction(whole, "approval-approve"), `the long approval reads ${blocks(whole).slice(0, 400)}`);
      click(fake, OWNER, whole.ts, "approval-decline");
      assert((await shown).json.allow === false, "the declined tool call was allowed");
      const hidden = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Write", call: "slack-huge", input: [{ key: "content", value: `${"&".repeat(65000)} TOO_LONG_TAIL` }] }, true);
      const big = await until("the approval too long", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-decline") && blocks(m).includes("Use Write")), 15000);
      fits(big);
      assert(!hasAction(big, "approval-approve") && blocks(big).includes("Too long to show in full. Approve it in the cockpit."), "the approval too long offers Approve");
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      click(fake, OWNER, big.ts, "approval-decline");
      assert((await hidden).json.allow === false, "the declined tool call was allowed");
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 });
    });

    await run("an approval with a value the cockpit cut offers only Decline and the cockpit", async () => {
      const start = "echo fine; ".repeat(6000).slice(0, 64 << 10);
      const asked = asAssistant(tied.id, "/assistants/tool-approvals", { tool: "Bash", call: "slack-cut", input: [{ key: "command", value: start, cut: true }] }, true);
      const post = await until("the cut approval", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-decline") && blocks(m).includes("echo fine; ")), 15000);
      const sections = (post.blocks || []).filter((b) => b.type === "section");
      assert(post.blocks.length <= 50 && sections.every((b) => [...b.text.text].length <= 3000), `a block or a section is too long: ${post.blocks.length} blocks`);
      const bare = (t) => t.replace(/```|\s/g, "");
      assert(bare(sections.map((b) => b.text.text).join("")).includes(bare(start)), "the start the cockpit keeps is not shown whole");
      assert(!hasAction(post, "approval-approve") && blocks(post).includes("Too long to show in full. Approve it in the cockpit."), `the cut approval reads ${blocks(post).slice(-400)}`);
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "visible", timeout: 15000 });
      click(fake, OWNER, post.ts, "approval-decline");
      assert((await asked).json.allow === false, "the declined tool call was allowed");
      await page.waitForSelector(`${DIALOG} [data-approval-what]`, { state: "detached", timeout: 15000 });
    });

    await run("deleting the asking assistant closes its questions and approval in Slack, a click on them is told so", async () => {
      const before = await assistants(page);
      const asked = fake.post(OWNER, askOf("Keep it?").replace("@eax-cockpit ", ""));
      const asker = await newAssistant(page, before);
      const q = await until("its questions", () => botPosts(fake, asked.ts, DM).find((m) => hasAction(m, "ask-send")), 30000);
      await until("its turn ends", async () => !(await transcript(page, asker.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      const victim = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      const asking = await asAssistant(asker.id, `/assistants/${victim}`, { form: "delete" });
      assert(asking.status === 200 && asking.json.pending, `the delete answered ${asking.status} ${JSON.stringify(asking.json)}`);
      const a = await until("its approval", () => botPosts(fake, asked.ts, DM).find((m) => hasAction(m, "approval-approve")), 15000);
      const stale = { q: JSON.parse(JSON.stringify(q.blocks)), a: JSON.parse(JSON.stringify(a.blocks)) };
      assert((await postTo(page, `/assistants/${asker.id}`, { form: "delete" })).status < 400, "the asking assistant could not be deleted");
      await until("the approval shows withdrawn", () => { const b = blocks(message(fake, a.ts)); return b.includes("Withdrawn.") && !b.includes("approval-approve"); }, 70000);
      await until("the questions show not answered", () => { const b = blocks(message(fake, q.ts)); return b.includes("Not answered.") && b.includes("Keep it?") && !b.includes("ask-send"); }, 15000);
      const told = notes(fake, OWNER, "This approval is no longer open.").length;
      click(fake, OWNER, a.ts, "approval-approve", stale.a);
      click(fake, OWNER, q.ts, "ask-pick-0-0", stale.q);
      await until("the approval click told", () => notes(fake, OWNER, "This approval is no longer open.").length > told, 10000);
      await until("the questions click told", () => notes(fake, OWNER, "These questions are no longer open.").length, 10000);
      await sleep(1500);
      assert((await assistants(page)).some((x) => x.id === victim), "a click on the gone assistant's approval deleted the victim");
    });

    await run("the thread on a phone shows the Slack turns and the answered questions", async () => {
      const mp = await mobilePage();
      await open(mp);
      const state = await mp.evaluate(() => [...document.querySelectorAll("dc-assistant-choices")].map((b) => b.dataset.choicesState));
      assert(state.includes("answered") && state.includes("passed"), `the blocks on the phone read ${state}`);
      const width = await mp.evaluate(() => document.documentElement.scrollWidth);
      assert(width <= 390, `the phone page is ${width}px wide`);
    });

    await run("no token stands in the log, every click acknowledged", async () => {
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
      const own = ownLog();
      assert(!own.includes("delete the repo") && !own.includes("take step 2") && own.includes("a message of U0ANNA waits for a member's approval"), "the log holds a request's text or misses the sender");
      await until("every envelope acknowledged", () => fake.snapshot().unacked.length === 0, 10000);
    });

    await run("the run's assistants, the owner and the tokens are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await page.goto(TAB, { waitUntil: "domcontentloaded" });
      assert((await postTo(page, TAB, { form: "unbind" })).status < 400, "the unbind failed");
      assert((await postTo(page, TAB, { form: "remove" })).status < 400, "the remove failed");
      await until("disconnected", () => fake.snapshot().open === 0, 5000);
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
    });
  } finally {
    await fake.close();
  }
});
