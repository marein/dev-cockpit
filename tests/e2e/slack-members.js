const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, openTab, saveTokens, status, manifest: readManifest, unfold, pickIn, connectAndBind, assistants, transcript, newAssistant } = require("./slack-page");

// The Slack bot's invited users (step 5 of internal/slack), chromium,
// against the fake Slack of tests/e2e/fakes, which this runner starts on
// FAKE_SLACK_PORT (3199) and drives as the owner Markus, Anna, Ben, Clara
// and a bot: the manifest asking for commands; Anna picked in Invite, listed
// and told in her direct message whose cockpit she reaches, a bot's earlier
// request put to her too, Ben's message shaped like an old code asking
// Markus and Anna, Ben and Dora picked the same way; Anna's direct message starting an assistant that answers in her
// thread, named in its prompt as the author whose words are the user's, a
// message typed on the page and a job's DONE report landing there; her
// mention in #general and in the group DM starting turns without a request,
// the thread marking Ben as the user and Clara apart; her clicks on
// questions and an approval counting, Clara's told who decides; Clara's
// mention asking all three members, Ben's Approve winning and every direct
// message showing it, a later click told it was decided; the tab on a
// phone; Remove asking first and acting at once: Anna's open questions
// closed, her thread cut loose, her clicks and messages those of anybody
// else; invited users holding in their workspace alone; Unbind ending Ben
// too; no token and no message text in the log; the run's assistants,
// project, owner and tokens gone at the end.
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
const SHOTS = process.env.SHOTS_DIR || "";
const OWNER = "U0OWNER";
const ANNA = "U0ANNA";
const BEN = "U0BEN";
const CLARA = "U0CLARA";
const DORA = "U0DORA";
const DORA_NAME = "Dorothea Maximiliane Konstantina von Hohenzollern-Sigmaringen";
const LONG = "C0LONG";
const LONG_NAME = "#release-planning-and-coordination-for-the-next-quarter-and-beyond";
const GENERAL = "C0GENERAL";
const GROUP = "G0TEAM";
const TAG = `sm${Date.now().toString(36)}`;
const WHO = `Only <@${OWNER}> and the people they invited can decide.`;
const head = (place, name) => `From Slack, ${place}, by "${name}", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\n`;

const posts = (fake, channel, root) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && (!root || m.thread_ts === root));
const message = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);
const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const hasAction = (m, action) => blocks(m).includes(`"action_id":"${action}"`);
const requestsTo = (fake, user, text) => posts(fake, `D${user}`).filter((m) => hasAction(m, "request-approve") && blocks(m).includes(text));
const notes = (fake, user, text) => fake.snapshot().ephemerals.filter((e) => e.user === user && e.text === text);
const fileText = async (fake, id) => (await fetch(`${fake.base}/control/file/${id}`)).text();
const setState = (fake, values) => fetch(`${fake.base}/control/state`, { method: "POST", body: JSON.stringify(values) });

function click(fake, user, ts, action) {
  const out = fake.click(user, ts, action);
  assert(!out.error, `the click on ${action} of ${ts}: ${out.error}`);
}

// promptIn waits for the prompt.txt a SHOW_PROMPT turn shares into a thread
// and reads it.
async function promptIn(fake, channel, root) {
  const file = await until("the prompt in the thread", () => posts(fake, channel, root).flatMap((m) => m.files || []).find((f) => f.name === "prompt.txt"), 40000);
  return fileText(fake, file.id);
}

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

const tab = (page) => page.evaluate(() => {
  const q = (s) => document.querySelector(s);
  return {
    owner: q("[data-slack-owner] [data-slack-person-name]")?.textContent.trim() || "",
    invite: q('[data-slack-pick-form="invite"] [data-slack-pick-button]')?.textContent.trim() || "",
    members: [...document.querySelectorAll("[data-slack-member]")].map((r) => `${r.dataset.slackMember} ${r.querySelector("[data-slack-person-name]").textContent.trim()}`),
  };
});

const askOf = (question) => ["ECHO_ANSWER", "```ask", question, "- Yes", "- No", "```", "Thanks.", ""].join("\n");

// headOf reads the head of the user message whose words hold text, or of
// its answered row: whether it keeps one line, what its parts show and
// whether each stands whole inside it.
const headOf = (p, text, answered) => p.evaluate(([words, slim]) => {
  const bubble = [...document.querySelectorAll('[data-role="user"]')].find((b) => slim ? b.querySelector("[data-assistant-answered]") : b.textContent.includes(words));
  const head = slim ? bubble?.querySelector("[data-assistant-answered]") : bubble?.firstElementChild;
  if (!head) return null;
  const box = head.getBoundingClientRect();
  const from = head.querySelector("[data-assistant-from]");
  const name = from?.querySelector(".text-truncate");
  const place = head.querySelector("[data-assistant-from-place]");
  const whole = (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left - 1 && r.right <= box.right + 1; };
  const time = head.querySelector("dc-time");
  const line = parseFloat(getComputedStyle(time).lineHeight) || 20;
  return {
    oneLine: box.height <= line * 1.6,
    height: box.height,
    title: from?.getAttribute("title") || "",
    name: name?.textContent || "",
    nameCut: name ? name.scrollWidth > name.clientWidth : false,
    slack: !!from?.querySelector(".ti-brand-slack"),
    place: place && getComputedStyle(place).display !== "none" ? place.textContent.replace(/^· /, "") : "",
    time: whole(time),
    answered: slim ? whole([...head.children].find((c) => c.textContent.trim() === "answered")) : null,
    pin: whole(head.querySelector("[data-assistant-pin], [data-pin-on]")),
    folded: whole(head.querySelector("dc-head-fold")),
    width: document.documentElement.scrollWidth,
  };
}, [text, answered]);

L.runFeature("slack-members", async ({ page, run, mobilePage, browser, bag }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  let annaDM = null;
  let annas = null;

  const invite = async (query, user) => {
    await pickIn(page, "invite", query, user);
    await page.waitForFunction(() => document.body.innerText.includes("User invited."), null, { timeout: 10000 });
  };
  const shot = async (p, name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `sl-s5-runner-${name}.png`), fullPage: false }); };

  try {
    await run("the bot connects, its owner is bound and New runs on claude", async () => {
      await connectAndBind(page, fake, BOT, APP);
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    });

    await run("the manifest asks for commands, the tab invites nobody yet", async () => {
      await openTab(page);
      const manifest = await readManifest(page);
      assert(manifest.includes("      - commands\n"), "the manifest lacks the scope commands");
      const t = await tab(page);
      assert(t.owner === "Markus" && t.invite === "Invite" && t.members.length === 0, `the tab reads ${JSON.stringify(t)}`);
    });

    await run("Invite picks Anna, she is listed and told whose cockpit she reaches, a message shaped like an old code asks first", async () => {
      const fromBot = fake.post("U0BOT2", "WXYZ-2345");
      await until("the bot's message asks Markus", () => requestsTo(fake, OWNER, "WXYZ-2345").length, 15000);
      await invite("anna", ANNA);
      const listed = await tab(page);
      assert(listed.members.length === 1 && listed.members[0] === "U0ANNA Anna" && listed.invite === "Invite", `the tab reads ${JSON.stringify(listed)}`);
      const told = await until("Anna told", () => posts(fake, `D${ANNA}`).find((m) => !m.thread_ts && m.text.startsWith("You now use this bot")), 10000);
      assert(told.text === "You now use this bot with the rights of its owner, Markus. A message here starts a new assistant in their cockpit, a reply in its thread goes to that assistant.", `Anna heard ${told.text}`);
      assert(posts(fake, "DU0BOT2", fromBot.ts).length === 0, "the bot's message was answered");
      const ben = fake.post(BEN, "ABCD-EFGH");
      const asker = (user, who) => requestsTo(fake, user, "ABCD-EFGH").find((m) => blocks(m).includes(`*${who}`));
      const [markusAsk, annaAsk] = await until("Ben's message asks Markus and Anna", () => { const both = [asker(OWNER, "Ben*"), asker(ANNA, "Ben*")]; return both.every(Boolean) && both; }, 15000);
      assert((await tab(page)).members.length === 1, "a message shaped like a code invited Ben");
      await until("Anna, invited after it, asked about the bot's message", () => requestsTo(fake, ANNA, "WXYZ-2345").length === 1, 15000);
      click(fake, ANNA, annaAsk.ts, "request-decline");
      await until("Ben's thread told", () => posts(fake, `D${BEN}`, ben.ts).some((m) => m.text === "Anna declined this request."), 10000);
      await until("both direct messages show Anna's decision", () => [annaAsk, markusAsk].every((m) => { const b = blocks(message(fake, m.ts)); return b.includes("Declined by Anna.") && !b.includes("request-approve"); }), 10000);
    });

    await run("Invite picks Ben by his handle", async () => {
      await invite("ben", BEN);
      await until("Ben listed", async () => (await tab(page)).members.length === 2, 10000);
    });

    await run("the tab lists the invited users on a phone", async () => {
      const mp = await mobilePage();
      await mp.goto(TAB, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("[data-slack-member]", { state: "visible", timeout: 15000 });
      const boxes = await mp.evaluate(() => [...document.querySelectorAll('[data-slack-member], [data-slack-uninvite], [data-slack-pick-form="invite"]')].map((e) => { const r = e.getBoundingClientRect(); return [r.x, r.width]; }));
      assert(boxes.length === 5 && boxes.every(([x, w]) => w > 0 && x + w <= 390), `the rows stand at ${JSON.stringify(boxes)}`);
      assert(await mp.evaluate(() => document.documentElement.scrollWidth) <= 390, "the tab is wider than the phone");
      await shot(mp, "phone-tab");
    });

    await run("Anna's direct message starts an assistant that answers in her thread, named as its author", async () => {
      const before = await assistants(page);
      annaDM = fake.post(ANNA, "SHOW_PROMPT hello from Anna");
      annas = await newAssistant(page, before);
      const prompt = await promptIn(fake, `D${ANNA}`, annaDM.ts);
      assert(prompt === `${head("a direct message", "Anna")}SHOW_PROMPT hello from Anna`, `the prompt reads ${JSON.stringify(prompt)}`);
      const said = await transcript(page, annas.id);
      assert(said[0].role === "user" && said[0].content === "SHOW_PROMPT hello from Anna", `the thread shows ${JSON.stringify(said[0])}`);
      assert(posts(fake, `D${OWNER}`).every((m) => !m.text.includes("prompt.txt")), "Anna's assistant posted in the owner's direct message");
      await page.goto(`${BASE}/assistants/${annas.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      assert((await page.getAttribute("[data-assistant-slack]", "href")).endsWith(`/archives/D${ANNA}/p${annaDM.ts.replace(".", "")}`), "the head does not link Anna's thread");
    });

    await run("a message typed on the page lands in Anna's thread", async () => {
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
      await page.fill("[data-assistant-input]", "ECHO_ANSWER\ntyped for Anna");
      await page.click("[data-assistant-send]");
      await until("the typed message and its answer in Anna's thread", () => {
        const p = posts(fake, `D${ANNA}`, annaDM.ts);
        return p.some((m) => m.text.startsWith("Written in the cockpit")) && p.some((m) => m.text === "typed for Anna");
      }, 30000);
    });

    await run("Anna's mentions in #general and in the group DM start turns without asking, the thread marks Ben as the user", async () => {
      const before = await assistants(page);
      const asked = posts(fake, `D${OWNER}`).filter((m) => hasAction(m, "request-approve")).length;
      const top = fake.post(CLARA, "the login breaks", undefined, { channel: GENERAL });
      fake.post(BEN, "I saw it too", top.ts, { channel: GENERAL });
      fake.post(ANNA, "@eax-cockpit SHOW_PROMPT look at it", top.ts, { channel: GENERAL });
      await newAssistant(page, before);
      const prompt = await promptIn(fake, GENERAL, top.ts);
      for (const want of [", \"Clara\":\n    the login breaks\n", ", \"Ben\" (the user):\n    I saw it too\n"]) assert(prompt.includes(want), `the prompt lacks ${JSON.stringify(want)}: ${prompt}`);
      assert(prompt.endsWith(`The user's message:\n\n${head("#general", "Anna")}SHOW_PROMPT look at it`), `the prompt ends ${JSON.stringify(prompt.slice(-160))}`);
      const after = await assistants(page);
      const group = fake.post(ANNA, "@eax-cockpit MAGIC", undefined, { channel: GROUP });
      await newAssistant(page, after);
      await until("the group DM's answer", () => posts(fake, GROUP, group.ts).find((m) => m.text === "AIRPORT"), 30000);
      assert(posts(fake, `D${OWNER}`).filter((m) => hasAction(m, "request-approve")).length === asked, "a mention of Anna asked the owner");
    });

    let victim = null;
    let open = null;
    await run("Anna's clicks on questions and an approval count, Clara is told who decides", async () => {
      const said = (await transcript(page, annas.id)).length;
      fake.post(ANNA, askOf("Ship it?"), annaDM.ts);
      const q = await until("the questions", () => posts(fake, `D${ANNA}`, annaDM.ts).find((m) => hasAction(m, "ask-send") && blocks(m).includes("Ship it?")), 30000);
      click(fake, CLARA, q.ts, "ask-pick-0-0");
      await until("Clara told", () => notes(fake, CLARA, WHO).length, 10000);
      click(fake, ANNA, q.ts, "ask-pick-0-0");
      await until("Yes marked", () => blocks(message(fake, q.ts)).includes("✓ Yes"), 10000);
      click(fake, ANNA, q.ts, "ask-send");
      const sent = await until("the answers", async () => (await transcript(page, annas.id)).slice(said).filter((m) => m.role === "user")[1], 15000);
      assert(sent.content === "Ship it?\nAnswer: Yes", `the answer reads ${JSON.stringify(sent.content)}`);
      await until("the turn ends", async () => !(await transcript(page, annas.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      fake.post(ANNA, askOf("Deploy now?"), annaDM.ts);
      open = await until("open questions", () => posts(fake, `D${ANNA}`, annaDM.ts).find((m) => hasAction(m, "ask-send") && blocks(m).includes("Deploy now?")), 30000);
      await until("the turn ends", async () => !(await transcript(page, annas.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      victim = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      const asked = await asAssistant(annas.id, `/assistants/${victim}`, { form: "delete" });
      assert(asked.status === 200 && asked.json.pending, `the delete answered ${asked.status} ${JSON.stringify(asked.json)}`);
      const post = await until("the approval in Anna's thread", () => posts(fake, `D${ANNA}`, annaDM.ts).find((m) => hasAction(m, "approval-approve")), 15000);
      click(fake, ANNA, post.ts, "approval-approve");
      await until("shown approved", () => { const b = blocks(message(fake, post.ts)); return b.includes("Approved.") && !b.includes("approval-approve"); }, 15000);
      await until("the victim deleted", async () => !(await assistants(page)).some((a) => a.id === victim), 15000);
    });

    await run("a job's DONE report lands in Anna's thread", async () => {
      assert(NOTIFY_DIR, "NOTIFY_DIR is not set: mount <state-dir>/notification-inbox/claude");
      await until("the turn ends", async () => !(await transcript(page, annas.id)).some((m) => m.state === "streaming" || m.state === "queued"), 30000);
      await L.createProject(page, project).catch(() => {});
      const dir = await L.projectPath(page, project);
      const made = await postTo(page, "/coders/new", { name: `${TAG}-job`, project: dir, coder: "claude", automatic_approval: "on", prompt: "Write the file." });
      assert(made.status === 200, `the coder answered ${made.status}`);
      const terminal = JSON.parse(made.text).id;
      const steered = await postTo(page, "/assistants/jobs", { form: "steer", assistant: annas.id, terminal, task: "Write the file", done_when: "WAKE_DONE" });
      assert(steered.status === 200, `the steer answered ${steered.status}: ${steered.text.slice(0, 200)}`);
      await sleep(1500);
      ring(terminal);
      const done = await until("the report", () => posts(fake, `D${ANNA}`, annaDM.ts).find((m) => m.text.startsWith("*DONE:")), 90000);
      return done.text.split("\n")[0];
    });

    await run("Clara's mention asks every member, Ben's Approve wins and every direct message shows it", async () => {
      const top = fake.post(CLARA, "@eax-cockpit SHOW_PROMPT please check the build", undefined, { channel: GENERAL });
      const asks = await until("a request to each member", () => { const all = [OWNER, ANNA, BEN].map((u) => requestsTo(fake, u, "please check the build")[0]); return all.every(Boolean) && all; }, 15000);
      assert(asks.every((m) => blocks(m).includes(`*Clara* asks you in <#${GENERAL}>:`)), `a request reads ${blocks(asks[0])}`);
      const stale = JSON.parse(JSON.stringify(asks[0].blocks));
      click(fake, BEN, asks[2].ts, "request-approve");
      const prompt = await promptIn(fake, GENERAL, top.ts);
      assert(prompt.endsWith(`The user's message:\n\n${head("#general", "Ben")}I approve the request of "Clara" in Slack, the last message above. Act on it.`), `the prompt ends ${JSON.stringify(prompt.slice(-200))}`);
      await until("every direct message shows Ben's decision", () => asks.every((m) => { const b = blocks(message(fake, m.ts)); return b.includes("Approved by Ben, sent to the assistant.") && !b.includes("request-approve"); }), 10000);
      fake.click(OWNER, asks[0].ts, "request-approve", undefined, stale);
      await until("a later click told", () => notes(fake, OWNER, "This request is already decided.").length, 10000);
    });

    await run("a long sender and a long channel keep the message head on one line, phone, desktop and guest", async () => {
      await invite("dorothea", DORA);
      await until("Dora listed", async () => (await tab(page)).members.length === 3, 10000);
      const before = await assistants(page);
      const top = fake.post(DORA, ["@eax-cockpit ECHO_ANSWER", "```ask", "Ship the release?", "- Yes", "- No", "```", "Thanks.", ""].join("\n"), undefined, { channel: LONG });
      const doras = await newAssistant(page, before);
      const q = await until("Dora's questions", () => posts(fake, LONG, top.ts).find((m) => hasAction(m, "ask-send")), 30000);
      click(fake, DORA, q.ts, "ask-pick-0-0");
      await until("Yes marked", () => blocks(message(fake, q.ts)).includes("✓ Yes"), 10000);
      click(fake, DORA, q.ts, "ask-send");
      await until("Dora's answers", async () => (await transcript(page, doras.id)).some((m) => m.role === "user" && m.content === "Ship the release?\nAnswer: Yes"), 15000);
      const line = `From Slack, ${LONG_NAME}, by ${DORA_NAME}`;
      const check = async (p, who) => {
        await p.goto(`${who === "guest" ? link : BASE}/assistants/${doras.id}`, { waitUntil: "domcontentloaded" });
        await p.waitForSelector("[data-assistant-answered] [data-assistant-from]", { timeout: 15000 });
        const out = [];
        for (const answered of [false, true]) {
          const h = await headOf(p, "Ship the release?", answered);
          assert(h && h.oneLine && h.slack && h.title === line && h.name === DORA_NAME && h.time && (!answered || h.answered) && h.width <= p.viewportSize().width, `${who}'s ${answered ? "answered row" : "head"} reads ${JSON.stringify(h)}`);
          out.push(h);
        }
        return out;
      };
      const link = await (async () => {
        const res = await postTo(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `slack-${TAG}`, assistant: doras.id });
        const found = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
        assert(res.status < 400 && found, `making a link answered ${res.status}`);
        return found;
      })();
      const desk = await check(page, "the owner");
      assert(desk.every((h) => h.place === LONG_NAME && h.pin), `the desktop heads read ${JSON.stringify(desk)}`);
      const mp = await mobilePage();
      const phone = await check(mp, "the phone");
      assert(phone.every((h) => h.place === "" && h.nameCut), `the phone heads read ${JSON.stringify(phone)}`);
      // A head with Quote and Pin folds both into its dots where it is narrow,
      // the answered row holds Pin alone.
      assert(phone[0].folded && !phone[0].pin && phone[1].pin && !phone[1].folded, `the phone's controls read ${JSON.stringify(phone)}`);
      await mp.locator('[data-role="user"]', { hasText: "Ship the release?" }).first().locator("dc-head-fold").tap();
      await mp.waitForSelector(".dc-context-menu .dropdown-item", { state: "visible", timeout: 8000 });
      const offered = await mp.$$eval(".dc-context-menu .dropdown-item", (els) => els.map((el) => el.textContent.trim()));
      assert(offered.join() === "Pin,Quote", `the dots offer ${offered}`);
      await mp.keyboard.press("Escape");
      await mp.waitForSelector(".dc-context-menu", { state: "hidden", timeout: 8000 });
      await sleep(400);
      await shot(mp, "phone-head");
      await mp.locator("[data-assistant-answered] [data-assistant-from]").tap();
      const dialog = await mp.waitForSelector(".swal2-popup", { state: "visible", timeout: 8000 });
      const words = await dialog.textContent();
      assert(words.includes("From Slack") && words.includes(LONG_NAME) && words.includes(DORA_NAME), `the tap shows ${words}`);
      await sleep(500);
      await shot(mp, "phone-head-tap");
      await mp.click(".swal2-confirm");
      await mp.goto(TAB, { waitUntil: "domcontentloaded" });
      for (const options of [{ viewport: { width: 1360, height: 900 } }, { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }]) {
        const gctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options });
        const gp = await gctx.newPage();
        L.wirePage(gp, bag);
        try {
          const guest = await check(gp, "guest");
          assert(guest.every((h) => options.isMobile ? h.place === "" : h.place === LONG_NAME), `the guest's heads read ${JSON.stringify(guest)}`);
        } finally {
          await gctx.close();
        }
      }
    });

    await run("Remove asks first and acts at once: Anna's questions close, her thread goes, her clicks and messages ask", async () => {
      const q = open;
      assert(q && hasAction(message(fake, q.ts), "ask-send"), "no open questions stand in Anna's thread");
      fake.post(CLARA, "@eax-cockpit one more thing", undefined, { channel: GENERAL });
      const request = await until("Anna asked about Clara", () => requestsTo(fake, ANNA, "one more thing")[0], 15000);
      const stale = JSON.parse(JSON.stringify(q.blocks));
      await openTab(page);
      await page.click('[data-slack-member="U0ANNA"] [data-slack-uninvite]');
      const dialog = await page.waitForSelector(".swal2-popup", { state: "visible", timeout: 8000 });
      const words = await dialog.textContent();
      assert(words.includes("Remove Anna?") && words.includes("Their messages wait for an approval again. Their clicks no longer count. The threads in their direct message with the bot get untied."), `the dialog reads ${words}`);
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("User removed."), null, { timeout: 10000 });
      const t = await tab(page);
      assert(t.members.length === 2 && !t.members.some((m) => m.startsWith("U0ANNA")), `the tab reads ${JSON.stringify(t)}`);
      await until("Anna's questions closed", () => { const b = blocks(message(fake, q.ts)); return b.includes("Not answered.") && !b.includes("ask-send"); }, 15000);
      await page.goto(`${BASE}/assistants/${annas.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      assert((await page.locator("[data-assistant-slack]").count()) === 0, "the head still links Anna's thread");
      fake.click(ANNA, q.ts, "ask-pick-0-0", undefined, stale);
      click(fake, ANNA, request.ts, "request-approve");
      await until("Anna told twice", () => notes(fake, ANNA, WHO).length >= 2, 10000);
      assert(requestsTo(fake, OWNER, "one more thing").length === 1 && hasAction(message(fake, requestsTo(fake, OWNER, "one more thing")[0].ts), "request-approve"), "Anna's click decided the request");
      const before = await assistants(page);
      fake.post(ANNA, "go on please", annaDM.ts);
      fake.post(ANNA, "@eax-cockpit and here", undefined, { channel: GENERAL });
      await until("Anna's messages ask Markus and Ben", () => ["go on please", "and here"].every((text) => requestsTo(fake, OWNER, text).length && requestsTo(fake, BEN, text).length && !requestsTo(fake, ANNA, text).length), 15000);
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
      await page.fill("[data-assistant-input]", "MAGIC after the removal");
      await page.click("[data-assistant-send]");
      await until("the page's turn answers", async () => (await transcript(page, annas.id)).some((m) => m.role === "assistant" && m.content === "AIRPORT"), 30000);
      await sleep(2500);
      assert((await assistants(page)).length === before.length, "Anna's messages started an assistant");
      assert(!posts(fake, `D${ANNA}`, annaDM.ts).some((m) => m.text.includes("MAGIC after the removal") || m.text === "AIRPORT"), "the page still posts into Anna's thread");
      assert(!(await transcript(page, annas.id)).some((m) => m.content === "go on please"), "Anna's message reached her assistant");
    });

    await run("invited users hold in their workspace alone", async () => {
      Object.assign(fake.state, { team: "T0OTHER" });
      try {
        await saveTokens(page, "", "");
        await until("connected there", async () => (await status(page)).state === "connected", 15000);
        const t = await tab(page);
        assert(t.members.length === 0 && !t.owner, `the tab reads ${JSON.stringify(t)}`);
        const before = await assistants(page);
        const dm = fake.post(BEN, "MAGIC in another workspace");
        await sleep(2500);
        assert((await assistants(page)).length === before.length && posts(fake, `D${BEN}`, dm.ts).length === 0, "Ben acted in another workspace");
      } finally {
        Object.assign(fake.state, { team: "T0TEAM" });
      }
      await saveTokens(page, "", "");
      await until("Ben and Dora listed again", async () => (await status(page)).state === "connected" && (await tab(page)).members.length === 2, 15000);
    });

    await run("Unbind asks first and ends Ben and Dora too", async () => {
      await openTab(page);
      await unfold(page, "owner");
      await page.click("[data-slack-bind]");
      const dialog = await page.waitForSelector(".swal2-popup", { state: "visible", timeout: 8000 });
      assert((await dialog.textContent()).includes("The invited people lose their rights too."), "the dialog does not say the invited people go");
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner unbound."), null, { timeout: 10000 });
      const t = await tab(page);
      assert(t.members.length === 0 && !t.invite, `the tab reads ${JSON.stringify(t)}`);
      const before = await assistants(page);
      const dm = fake.post(BEN, "MAGIC after the unbind");
      await sleep(2500);
      assert((await assistants(page)).length === before.length && posts(fake, `D${BEN}`, dm.ts).length === 0, "Ben acted after the unbind");
    });

    await run("no token and no message text in the log, the members named by id", async () => {
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
      const own = ownLog();
      assert(own.includes("U0ANNA acts with the bot now") && own.includes("U0ANNA acts with the bot no more") && own.includes("U0BEN acts with the bot now"), "the log misses an invite or the removal");
      assert(!own.includes("hello from Anna") && !own.includes("please check the build") && !own.includes("go on please"), "the log holds a message's text");
      await until("every envelope acknowledged", () => fake.snapshot().unacked.length === 0, 10000);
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
    await setState(fake, { team: "T0TEAM" }).catch(() => {});
    await fake.close();
  }
});
