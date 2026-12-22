const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, openTab, saveTokens, status, manifest: readManifest, connectAndBind, assistants, transcript, newAssistant } = require("./slack-page");

// The Slack bot in group DMs (step 4 of internal/slack), chromium, against
// the fake Slack of tests/e2e/fakes, which this runner starts on
// FAKE_SLACK_PORT (3199): the manifest asking for mpim:history, mpim:read
// and message.mpim, and the link that creates the app carrying it; talk without a mention starting nothing; the owner's mention at the
// top of the group DM G0TEAM, handed as a message and as a mention, starting
// one assistant that reads what was said at the top before it as material
// of a Slack group DM, the hourglass on the mention and the answer in its
// thread; a mention in that thread going to the same assistant with what
// was said since; files both ways; questions as buttons only the owner
// decides; an approval of the assistant in its thread; a job's DONE report
// in its thread; a colleague's mention asking the owner first, once, with a
// link to the thread, Approve handing it over with the group DM before it; a
// bot's mention asking too, Decline answering in the thread; the mention
// handed first as a mention, or as a message alone, starting once and
// reading the group DM; a group DM without the bot reaching nothing; a token
// without the group DM scopes keeping direct messages and channels, a group
// DM mention starting nothing even as a mention event, the Slack app step
// open as Update naming the scopes on a phone too; after the reinstall,
// Check again bringing group DMs back and the step folded; no token in the log; the run's
// assistants, the owner and the tokens gone at the end.
//
// The instance is the one slack.js describes, with its log, its claude
// inbox and its local API socket mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
//   -v <state-dir>/api:/apisock -e APISOCK=/apisock/s

const PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const OWNER = "U0OWNER";
const DM = `D${OWNER}`;
const GROUP = "G0TEAM";
const TAG = `sg${Date.now().toString(36)}`;
const OLD_SCOPES = "app_mentions:read,channels:history,chat:write,files:read,files:write,groups:history,im:history,im:write,reactions:write,users:read";

const say = (fake, user, text, thread, files, channel = GROUP) => fake.post(user, text, thread, { channel, attach: files });
const botPosts = (fake, root, channel = GROUP) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && m.thread_ts === root);
const inGroup = (fake) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === GROUP);
const message = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);
const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const hasAction = (m, action) => blocks(m).includes(`"action_id":"${action}"`);
const requests = (fake) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === DM && hasAction(m, "request-approve"));
const fileText = async (fake, id) => (await fetch(`${fake.base}/control/file/${id}`)).text();
const setState = (fake, values) => fetch(`${fake.base}/control/state`, { method: "POST", body: JSON.stringify(values) });

function click(fake, user, ts, action) {
  const out = fake.click(user, ts, action);
  assert(!out.error, `the click on ${action} of ${ts}: ${out.error}`);
}

// promptAfter waits for the prompt.txt a SHOW_PROMPT turn shares into the
// thread after the ones counted before, and reads it.
async function promptAfter(fake, root, before) {
  const shared = await until("the prompt in the thread", () => {
    const files = botPosts(fake, root).flatMap((m) => m.files || []).filter((f) => f.name === "prompt.txt");
    return files.length > before && files;
  }, 40000);
  return fileText(fake, shared[shared.length - 1].id);
}

const prompts = (fake, root) => botPosts(fake, root).flatMap((m) => m.files || []).filter((f) => f.name === "prompt.txt").length;

function asAssistant(id, target, body) {
  return new Promise((resolve, reject) => {
    const data = new URLSearchParams(body).toString();
    const req = http.request({
      socketPath: APISOCK, path: target, method: "POST",
      headers: { "X-Dev-Cockpit-Assistant": id, "Content-Type": "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), Accept: "application/json" },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => { let json = {}; try { json = JSON.parse(raw); } catch {} resolve({ status: res.statusCode, json }); });
    });
    req.on("error", reject);
    req.end(data);
  });
}

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

const askOf = (question) => ["@eax-cockpit ECHO_ANSWER", "```ask", question, "- Yes", "- No", "```", "Thanks.", ""].join("\n");

// reconnect saves the same tokens again, which starts a new session that
// reads the token's scopes afresh and knows no conversation yet.
async function reconnect(page, fake) {
  const before = fake.snapshot().connections;
  await saveTokens(page, BOT, APP);
  await until("connected again", async () => fake.snapshot().connections > before && (await status(page)).state === "connected", 20000);
}

L.runFeature("slack-groups", async ({ page, run, mobilePage }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const fullScopes = fake.state.scopes;
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  let top = null;
  let tied = null;
  try {
    await run("the manifest asks for group DMs, and so does the link that creates the app", async () => {
      await openTab(page);
      const manifest = await readManifest(page);
      for (const want of ["- mpim:history", "- mpim:read", "- message.mpim", "- message.im", "- app_mention"]) assert(manifest.includes(want), `the manifest lacks ${want}`);
      assert(!manifest.includes("mpim:write") && !manifest.includes("groups:write"), "the manifest asks for more than group DMs need");
      const link = new URL(await page.getAttribute("[data-slack-create]", "href"));
      assert(link.searchParams.get("manifest_yaml") === manifest, "the create link does not carry the manifest");
    });

    await run("the bot connects with a full token, the tab names no missing scope", async () => {
      await connectAndBind(page, fake, BOT, APP);
      await openTab(page);
      assert((await page.locator("[data-slack-group-dms]").count()) === 0 && (await status(page)).steps.app === "done", "a full token shows the app as outdated");
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    });

    await run("talk without a mention starts nothing, the owner's mention at the top starts one assistant reading the group DM before it", async () => {
      const before = await assistants(page);
      say(fake, "U0ANNA", "Login page: we should switch to OAuth", "", [{ name: "spec.txt", text: "the spec" }]);
      say(fake, OWNER, "agreed, plan B");
      await sleep(2500);
      assert((await assistants(page)).length === before.length && inGroup(fake).length === 0, "talk without a mention started something");
      top = say(fake, OWNER, "@eax-cockpit SHOW_PROMPT do it like above");
      assert(top.event_ids.length === 2, `the mention made ${top.event_ids.length} events`);
      tied = await newAssistant(page, before);
      const prompt = await promptAfter(fake, top.ts, 0);
      for (const want of [
        "This message of the user comes from a Slack group DM.",
        ", \"Anna\":\n    Login page: we should switch to OAuth\n    Files: \"spec.txt\"\n",
        ", \"Markus\" (the user):\n    agreed, plan B\n",
        "End of the Slack group DM. The user's message:\n\nFrom Slack, a group DM, by \"Markus\", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\nSHOW_PROMPT do it like above",
      ]) assert(prompt.includes(want), `the prompt lacks ${JSON.stringify(want)}: ${prompt}`);
      assert(message(fake, top.ts).reacted >= 1, "the hourglass never stood on the mention");
      await sleep(2000);
      assert((await assistants(page)).length === before.length + 1 && prompts(fake, top.ts) === 1, "the two events of one mention started two turns");
      await page.goto(`${BASE}/assistants/${tied.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const href = await page.getAttribute("[data-assistant-slack]", "href");
      assert(href === `${fake.base}/archives/${GROUP}/p${top.ts.replace(".", "")}`, `the head links ${href}`);
      return `assistant ${tied.id}`;
    });

    await run("a mention in its thread goes to the same assistant with what was said there since", async () => {
      const before = await assistants(page);
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      say(fake, "U0ANNA", "and keep the old login for a week", top.ts);
      say(fake, OWNER, "fine by me", top.ts);
      await sleep(1500);
      assert(prompts(fake, top.ts) === 1, "a thread message without a mention started a turn");
      say(fake, OWNER, "@eax-cockpit SHOW_PROMPT", top.ts);
      const prompt = await promptAfter(fake, top.ts, 1);
      assert((await assistants(page)).length === before.length, "the thread's mention started another assistant");
      assert(prompt.includes("comes from a Slack thread.") && prompt.includes("\"Anna\":\n    and keep the old login for a week\n") && prompt.includes("(the user):\n    fine by me\n") && !prompt.includes("OAuth"), `the prompt reads ${prompt}`);
    });

    await run("files go both ways in the group DM's thread", async () => {
      const count = prompts(fake, top.ts);
      say(fake, OWNER, "@eax-cockpit SHOW_PROMPT", top.ts, [{ name: "notes.txt", text: "the owner's notes" }]);
      const prompt = await promptAfter(fake, top.ts, count);
      assert(/Attached files:\n- \/\S+\/notes\.txt\n/.test(prompt), `the prompt reads ${JSON.stringify(prompt)}`);
      const posts = botPosts(fake, top.ts).length;
      say(fake, OWNER, "@eax-cockpit SHARE_FILES", top.ts);
      const shared = await until("the files", () => botPosts(fake, top.ts).slice(posts).find((m) => m.files && m.files.some((f) => f.name === "shot.png")), 40000);
      assert(shared.files.map((f) => f.name).join(",") === "notes.txt,shot.png", `the thread got ${shared.files.map((f) => f.name)}`);
    });

    await run("questions arrive as buttons in the group DM's thread, only the owner decides", async () => {
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      say(fake, OWNER, askOf("Ship it?"), top.ts);
      const questions = await until("the questions", () => botPosts(fake, top.ts).find((m) => hasAction(m, "ask-send") && blocks(m).includes("Ship it?")), 30000);
      click(fake, "U0ANNA", questions.ts, "ask-pick-0-0");
      await until("Anna told", () => fake.snapshot().ephemerals.some((e) => e.user === "U0ANNA" && e.channel === GROUP && e.text === `Only <@${OWNER}> can decide.`), 10000);
      const said = (await transcript(page, tied.id)).length;
      click(fake, OWNER, questions.ts, "ask-pick-0-0");
      await until("Yes marked", () => blocks(message(fake, questions.ts)).includes("✓ Yes"), 10000);
      click(fake, OWNER, questions.ts, "ask-send");
      const sent = await until("the answers", async () => (await transcript(page, tied.id)).slice(said).find((m) => m.role === "user"), 15000);
      assert(sent.content === "Ship it?\nAnswer: Yes", `the answer reads ${JSON.stringify(sent.content)}`);
      await until("answered in Slack", () => blocks(message(fake, questions.ts)).includes("Answered."), 15000);
    });

    await run("an approval of the group DM's assistant waits in its thread, Approve decides it", async () => {
      await until("the turn ends", async () => !(await transcript(page, tied.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      const victim = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      const asked = await asAssistant(tied.id, `/assistants/${victim}`, { form: "delete" });
      assert(asked.status === 200 && asked.json.pending, `the delete answered ${asked.status} ${JSON.stringify(asked.json)}`);
      const post = await until("the approval in the thread", () => botPosts(fake, top.ts).find((m) => hasAction(m, "approval-approve")), 15000);
      click(fake, OWNER, post.ts, "approval-approve");
      await until("shown approved", () => { const b = blocks(message(fake, post.ts)); return b.includes("Approved.") && !b.includes("approval-approve"); }, 15000);
      await until("the assistant deleted", async () => !(await assistants(page)).some((a) => a.id === victim), 15000);
    });

    await run("a job's DONE report reaches the group DM's thread", async () => {
      assert(NOTIFY_DIR, "NOTIFY_DIR is not set: mount <state-dir>/notification-inbox/claude");
      await L.createProject(page, project).catch(() => {});
      const dir = await L.projectPath(page, project);
      const made = await postTo(page, "/coders/new", { name: `${TAG}-job`, project: dir, coder: "claude", automatic_approval: "on", prompt: "Write the file." });
      assert(made.status === 200, `the coder answered ${made.status}`);
      const terminal = JSON.parse(made.text).id;
      const steered = await postTo(page, "/assistants/jobs", { form: "steer", assistant: tied.id, terminal, task: "Write the file", done_when: "WAKE_DONE" });
      assert(steered.status === 200, `the steer answered ${steered.status}: ${steered.text.slice(0, 200)}`);
      await sleep(1500);
      ring(terminal);
      const done = await until("the report", () => botPosts(fake, top.ts).find((m) => m.text.startsWith("*DONE:")), 90000);
      return done.text.split("\n")[0];
    });

    await run("a colleague's mention asks the owner first, once, Approve hands it over with the group DM before it", async () => {
      const before = await assistants(page);
      say(fake, "U0ANNA", "the logout hangs too");
      const anna = say(fake, "U0ANNA", "@eax-cockpit SHOW_PROMPT check the <logout>");
      const ask = await until("the owner asked", () => requests(fake).find((m) => blocks(m).includes("check the")), 15000);
      const b = blocks(ask);
      assert(b.includes("*Anna* asks you in a group DM:") && b.includes("> @eax-cockpit SHOW_PROMPT check the &lt;logout&gt;") && b.includes(`archives/${GROUP}/p${anna.ts.replace(".", "")}`), `the request reads ${b}`);
      await sleep(2000);
      assert(requests(fake).filter((m) => blocks(m).includes("check the")).length === 1, "the two events of Anna's mention asked twice");
      assert((await assistants(page)).length === before.length && botPosts(fake, anna.ts).length === 0, "Anna's mention started something before the approve");
      click(fake, OWNER, ask.ts, "request-approve");
      const prompt = await promptAfter(fake, anna.ts, 0);
      assert(prompt.includes("comes from a Slack group DM.") && prompt.includes("\"Anna\":\n    the logout hangs too\n") && prompt.includes("\"Anna\":\n    @eax-cockpit SHOW_PROMPT check the <logout>\n") && !prompt.includes("OAuth"), `the prompt reads ${prompt}`);
      assert(prompt.endsWith("The user's message:\n\nFrom Slack, a group DM, by \"Markus\", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\nI approve the request of \"Anna\" in Slack, the last message above. Act on it."), `the prompt ends ${prompt.slice(-200)}`);
      await until("shown approved", () => blocks(message(fake, ask.ts)).includes("Approved by Markus, sent to the assistant."), 10000);
    });

    await run("a bot's mention asks the owner too, Decline answers once in its thread", async () => {
      const before = await assistants(page);
      const bot = say(fake, "U0BOT2", "@eax-cockpit take step 2", top.ts);
      const ask = await until("the owner asked about the bot", () => requests(fake).find((m) => blocks(m).includes("take step 2")), 15000);
      assert(blocks(ask).includes("*anna-cockpit (a bot)* asks you in a group DM:"), `the request reads ${blocks(ask)}`);
      click(fake, OWNER, ask.ts, "request-decline");
      await until("declined in the thread", () => botPosts(fake, top.ts).some((m) => m.text === "Markus declined this request."), 10000);
      await sleep(1500);
      assert((await assistants(page)).length === before.length && botPosts(fake, bot.ts).length === 0, "the bot's mention started something");
    });

    await run("a mention handed first as a mention, or as a message alone, starts once and reads the group DM", async () => {
      await reconnect(page, fake);
      const infos = fake.snapshot().calls.filter((c) => c.method === "conversations.info").length;
      await setState(fake, { groupEvents: "mention-first" });
      say(fake, "U0ANNA", "the signup mail is late");
      let before = await assistants(page);
      const first = say(fake, OWNER, "@eax-cockpit SHOW_PROMPT that one");
      await newAssistant(page, before);
      let prompt = await promptAfter(fake, first.ts, 0);
      assert(prompt.includes("comes from a Slack group DM.") && prompt.includes("\"Anna\":\n    the signup mail is late\n"), `the prompt reads ${prompt}`);
      await sleep(2000);
      assert((await assistants(page)).length === before.length + 1 && prompts(fake, first.ts) === 1, "the mention started twice");
      assert(fake.snapshot().calls.filter((c) => c.method === "conversations.info").length === infos + 1, "conversations.info was not asked once");
      await setState(fake, { groupEvents: "message" });
      before = await assistants(page);
      const plain = say(fake, OWNER, "@eax-cockpit MAGIC");
      assert(plain.event_ids.length === 1, "the message alone made more events");
      await newAssistant(page, before);
      const answer = await until("the answer", () => botPosts(fake, plain.ts)[0], 30000);
      assert(answer.text === "AIRPORT", `the answer reads ${answer.text}`);
      await setState(fake, { groupEvents: "both" });
    });

    await run("a group DM without the bot reaches nothing", async () => {
      const before = await assistants(page);
      const lost = say(fake, OWNER, "@eax-cockpit MAGIC", "", undefined, "G0NOBOT");
      assert(lost.event_ids.length === 0, "a group DM without the bot made events");
      await sleep(2000);
      assert((await assistants(page)).length === before.length && botPosts(fake, lost.ts, "G0NOBOT").length === 0, "a group DM without the bot reached the cockpit");
    });

    await run("a token without the group DM scopes keeps direct messages and channels, the tab names the scopes", async () => {
      await setState(fake, { scopes: OLD_SCOPES, groupEvents: "mention" });
      try {
        await reconnect(page, fake);
        await openTab(page);
        const row = page.locator("[data-slack-group-dms]");
        assert(await row.isVisible(), "the app step names no missing scope");
        const detail = (await row.textContent()).trim();
        assert(detail === "The bot token lacks mpim:history and mpim:read, so group DMs do not work.", `the app step reads ${detail}`);
        const st = await status(page);
        assert(st.steps.app === "update" && st.open === "app people" && (await page.locator("[data-slack-check]").isVisible()), `the tab reads ${JSON.stringify(st)}`);
        const mp = await mobilePage();
        await mp.goto(TAB, { waitUntil: "domcontentloaded" });
        await mp.waitForSelector("[data-slack-group-dms]", { state: "visible", timeout: 15000 });
        const box = await mp.locator("[data-slack-group-dms]").boundingBox();
        assert(box && box.width > 0 && box.x + box.width <= 390, `the phone shows the row at ${JSON.stringify(box)}`);
        const before = await assistants(page);
        const requested = requests(fake).length;
        const lost = say(fake, OWNER, "@eax-cockpit MAGIC");
        const inside = say(fake, OWNER, "@eax-cockpit MAGIC", top.ts);
        say(fake, "U0ANNA", "@eax-cockpit MAGIC");
        assert(lost.event_ids.length === 1 && inside.event_ids.length === 1, "the mention events never came");
        await sleep(3000);
        assert((await assistants(page)).length === before.length && botPosts(fake, lost.ts).length === 0 && requests(fake).length === requested && !message(fake, inside.ts).reacted, "a group DM mention without the scope started something");
        const dm = fake.post(OWNER, "MAGIC");
        await until("the direct message's answer", () => fake.snapshot().messages.find((m) => m.user === "U0BOT" && m.channel === DM && m.thread_ts === dm.ts && m.text === "AIRPORT"), 30000);
        const channel = say(fake, OWNER, "@eax-cockpit MAGIC", "", undefined, "C0GENERAL");
        await until("the channel's answer", () => botPosts(fake, channel.ts, "C0GENERAL").find((m) => m.text === "AIRPORT"), 30000);
        const lines = ownLog().split("\n").filter((l) => l.includes(`a mention in ${GROUP} starts nothing, the bot token lacks mpim:history`));
        assert(lines.length === 1, `the log names it ${lines.length} times`);
      } finally {
        await setState(fake, { scopes: fullScopes, groupEvents: "both" });
      }
    });

    await run("after the reinstall, Check again brings group DMs back and the app step folds", async () => {
      await openTab(page);
      assert(await page.locator("[data-slack-group-dms]").isVisible(), "the scopes went before a check");
      const connections = fake.snapshot().connections;
      await page.click("[data-slack-check] button");
      await page.waitForFunction(() => document.body.innerText.includes("Connecting again."), null, { timeout: 10000 });
      await until("connected again", async () => fake.snapshot().connections > connections && (await status(page)).state === "connected" && (await status(page)).steps.app === "done", 20000);
      assert((await page.locator("[data-slack-group-dms]").count()) === 0 && (await status(page)).open === "people", "the app step stays outdated after the check");
      const before = await assistants(page);
      const back = say(fake, OWNER, "@eax-cockpit MAGIC");
      await newAssistant(page, before);
      await until("the group DM's answer", () => botPosts(fake, back.ts).find((m) => m.text === "AIRPORT"), 30000);
    });

    await run("no token stands in the log", async () => {
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
    });

    await run("the run's assistants, project, owner and tokens are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await L.deleteProject(page, project).catch(() => {});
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
