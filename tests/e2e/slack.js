const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, openTab, status, manifest: readManifest, unfold, saveTokens, pickIn, fixCoder, assistants, transcript, newAssistant, SIGNS, SHOWN, sendQuotes, RAW, FILES, sendFiles, SPACED, SPACED_TEXT, sendSpaced } = require("./slack-page");

// The Slack bot of step 1 (Settings › Assistants › Slack, GET and POST
// /settings/assistant/slack, GET .../status, dc-bot-steps, internal/slack),
// chromium, against the fake Slack of tests/e2e/fakes, which this runner
// starts on FAKE_SLACK_PORT (3199) and nothing else reaches slack.com: the
// tab after Thread with its four steps, the app and its tokens open before
// the tokens, Create the app in Slack a new tab's link carrying the whole
// manifest, Copy manifest copied on a 390px phone too; a token of the wrong
// shape refused at its field and shown back nowhere; saved tokens connecting
// live, the app and the tokens folding to one line each and the owner's
// step opening, the same after a reload, no token on the page; an unbound
// bot answering nobody, the owner picked in the tab and told in a direct
// message, People opening, a step unfolded by its chevron staying open
// over a pull; the owner's
// direct message starting a new assistant answered in its thread in Slack's
// mrkdwn, with an hourglass on the message while the turn runs and its own
// words never sent back; a reply in the thread reaching the same assistant;
// an event handed twice, under its id and under a new one, starting once;
// a colleague and a bot starting nothing and hearing nothing, the owner asked
// about each message, the log naming each sender once without the text; a
// long answer split between paragraphs within 3000 characters and nothing
// lost; a refused format sent again as plain
// text; a message typed on the page arriving marked Written in the cockpit,
// the hourglass on it; quotes of an answer and of the owner's own message, sent
// without a text, arriving as typed with the reply; attached files, a picture
// among them, following their message once though the first share answers 429,
// a line naming the one Slack refuses; a linked picture with spaces in its
// name following the answer, its Markdown not in the text; a job's DONE report
// arriving; the row's mark and the head's link to the thread, on the phone
// too; one connection standing
// through 75 seconds of the fake's pings, each answered with a pong, the tab
// never leaving Connected, a message answered before and after; a refresh
// request and a broken connection coming back, the break named once in the
// log with its reason; an answer cut by a restart of the cockpit
// arriving once, the thread keeping its assistant; a delete freeing the
// thread for a new assistant; a refused bot token and a refused app token
// marked at their fields and stopping until saved again, Socket Mode off
// marked at the app with Check again;
// tokens of another workspace leaving the bot unbound there and bindable;
// Remove disconnecting at once; no token in the log; the run's assistants
// and project deleted at the end.
//
// The instance MUST be a throwaway with tests/e2e/fakes first on PATH, a
// scratch HOME, DEV_COCKPIT_SLACK_API_URL=http://127.0.0.1:3199/api and HTTPS
// (the clipboard), started so the fake claude may restart it (RESTART_CHAT).
// It runs with --network host, the instance reaches the fake on loopback:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox

const PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const OWNER = "U0OWNER";
const DM = `D${OWNER}`;
const TAG = `sl${Date.now().toString(36)}`;

const botPosts = (fake, channel = DM) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel);
const inThread = (fake, root) => botPosts(fake).filter((m) => m.thread_ts === root);
const message = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

const LONG = Array.from({ length: 30 }, (_, i) => `Paragraph ${i} ${"says something worth reading ".repeat(5).trim()}.`).join("\n\n");

const MARKDOWN = [
  "# Plan",
  "",
  "**Bold**, *italic*, ~~gone~~ and `npm test`, see [the docs](https://example.com/docs?a=1&b=2).",
  "",
  "- one",
  "- two",
  "",
  "```",
  "if (a < b) { run(); }",
  "```",
].join("\n");

const MRKDWN = "*Plan*\n\n*Bold*, _italic_, ~gone~ and `npm test`, see <https://example.com/docs?a=1&amp;b=2|the docs>.\n\n• one\n• two\n\n```\nif (a &lt; b) { run(); }\n```";

L.runFeature("slack", async ({ page, run, mobilePage }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  let root = "";
  let first = null;
  let rootDM = null;
  try {
    await run("the Slack tab stands after Thread, opens the app and its tokens and hands out the manifest, copied on a phone too", async () => {
      await openTab(page);
      const tabs = await page.$$eval("[data-assistant-sections] a", (as) => as.map((a) => a.textContent.trim() + (a.classList.contains("active") ? "*" : "")));
      assert(tabs.join(",") === "Models,Approvals,Voice,Jobs,Thread,Slack*,Telegram", `the tabs read ${tabs}`);
      const manifest = await readManifest(page);
      for (const want of ["socket_mode_enabled: true", "- message.im", "- app_mention", "- chat:write", "- reactions:write", "is_enabled: true"]) assert(manifest.includes(want), `the manifest lacks ${want}`);
      const st = await status(page);
      assert(JSON.stringify(st.steps) === '{"app":"todo","tokens":"todo","owner":"later","people":"later"}' && st.open === "app tokens" && st.state === "off", `the tab reads ${JSON.stringify(st)}`);
      assert(st.column && st.badges.owner === "Waiting" && st.badges.people === "Optional", `the badges read ${JSON.stringify(st.badges)}, in one column: ${st.column}`);
      assert(st.summary.owner === "Connect first." && st.summary.people === "Needs the owner." && (await page.locator('[data-slack-step="owner"] [data-slack-step-fold]').count()) === 0, `the steps after read ${JSON.stringify(st.summary)}`);
      const create = await page.evaluate(() => { const a = document.querySelector("[data-slack-create]"); return { href: a.href, target: a.target, rel: a.rel, text: a.textContent.trim() }; });
      const link = new URL(create.href);
      assert(link.origin === "https://api.slack.com" && link.pathname === "/apps" && link.searchParams.get("new_app") === "1" && link.searchParams.get("manifest_yaml") === manifest, `the create link is ${create.href}`);
      assert(!create.href.includes("+") && create.target === "_blank" && create.rel === "noopener" && create.text === "Create the app in Slack", `the create link reads ${JSON.stringify(create)}`);
      const hints = await page.evaluate(() => [document.querySelector("[data-slack-bot-token-hint]").textContent.trim(), document.querySelector("[data-slack-app-token-hint]").textContent.trim()]);
      assert(hints[0] === "Install App or OAuth & Permissions, under Bot User OAuth Token. Starts with xoxb-." && hints[1] === "Basic Information › App-Level Tokens › Generate Token and Scopes. Any name, Add Scope connections:write, Generate. Starts with xapp-.", `the hints read ${JSON.stringify(hints)}`);
      await page.click("dc-copy-field [data-copy]:has-text('Copy manifest')");
      const copied = await until("the clipboard", () => page.evaluate(() => navigator.clipboard.readText()), 5000);
      assert(copied.trim() === manifest.trim(), "the clipboard does not hold the manifest");
      const mp = await mobilePage();
      await openTab(mp);
      const onPhone = await status(mp);
      assert(onPhone.open === "app tokens" && onPhone.column, `the phone reads ${JSON.stringify(onPhone)}`);
      await mp.tap("dc-copy-field [data-copy]:has-text('Copy manifest')");
      await mp.waitForSelector(".toast:has-text('Copied.')", { state: "visible", timeout: 5000 });
      const wide = await mp.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1);
      assert(!wide, "the tab overflows a phone");
      return "copied on desktop and phone";
    });

    await run("a token of the wrong shape is refused at its field and shown back nowhere", async () => {
      const code = await saveTokens(page, "xoxp-wrong-kind", APP, false);
      assert(code === 400, `the save answered ${code}`);
      await page.waitForSelector("#slack-bot-token-error", { state: "visible", timeout: 10000 });
      const field = await page.evaluate(() => ({ error: document.querySelector("#slack-bot-token-error")?.textContent.trim(), bot: document.querySelector("[data-slack-bot-token]").value, app: document.querySelector("[data-slack-app-token]").value }));
      assert(field.error === "Paste the bot token, it starts with xoxb-." && !field.bot && !field.app, `the field reads ${JSON.stringify(field)}`);
      const html = await page.content();
      assert(!html.includes("xoxp-wrong-kind") && !html.includes(APP), "a refused token stands on the page");
    });

    await run("saved tokens connect live, the app and the tokens fold and the owner's step opens, also after a reload", async () => {
      await saveTokens(page, BOT, APP);
      const st = await until("connected", async () => { const s = await status(page); return s.state === "connected" && s.open === "owner" && s; }, 20000);
      assert(JSON.stringify(st.steps) === '{"app":"done","tokens":"done","owner":"todo","people":"later"}' && st.summary.app === "eax-cockpit in Acme", `the tab reads ${JSON.stringify(st)}`);
      assert(!st.owner && st.pick === "Make owner" && !st.bind, `the owner reads ${JSON.stringify(st)}`);
      await openTab(page);
      const again = await status(page);
      assert(again.open === "owner" && JSON.stringify(again.steps) === JSON.stringify(st.steps), `after a reload the tab reads ${JSON.stringify(again)}`);
      const rows = await page.evaluate(() => [...document.querySelectorAll("[data-slack-step]")].map((r) => Math.round(r.querySelector(":scope > .d-flex").getBoundingClientRect().height)));
      assert(rows[0] <= 40 && rows[1] <= 40, `the done steps are not one line each: ${rows}`);
      const html = await page.content();
      assert(!html.includes(BOT) && !html.includes(APP), "a token stands on the page");
      await unfold(page, "tokens");
      const unfolded = await status(page);
      assert(unfolded.tokens === "The bot is @eax-cockpit in Acme." && (await page.textContent("[data-slack-bot-token-hint]")).trim() === "A token is set, Slack accepted it. A new one replaces it.", `the tokens read ${JSON.stringify(unfolded)}`);
      assert(fake.snapshot().open === 1, `${fake.snapshot().open} connections stand`);
    });

    await run("an unbound bot answers nobody, picking the owner binds them and tells them in their direct message", async () => {
      const before = await assistants(page);
      fake.post(OWNER, "hello bot");
      await sleep(2500);
      assert(botPosts(fake).length === 0 && (await assistants(page)).length === before.length, "an unbound bot answered");
      await pickIn(page, "owner", "marein", OWNER);
      await page.waitForFunction(() => document.body.innerText.includes("Owner set."), null, { timeout: 10000 });
      await fixCoder(page, TAB, "claude");
      const bound = await status(page);
      assert(bound.owner === "Markus" && bound.bind === "Unbind" && bound.pick === "Change" && bound.open === "people" && bound.summary.owner === "Markus", `the owner reads ${JSON.stringify(bound)}`);
      const told = await until("the owner told", () => botPosts(fake).find((m) => !m.thread_ts), 10000);
      assert(told.text === "You own this bot now. A message here starts a new assistant in your cockpit, a reply in its thread goes to that assistant.", `the owner heard ${told.text}`);
      await unfold(page, "app");
      await page.evaluate(() => document.querySelector("dc-bot-steps").refresh());
      await sleep(1500);
      assert((await status(page)).open === "app people", "a pull folded the step the reader opened");
    });

    await run("the owner's direct message starts an assistant that answers in its thread, marked while it works", async () => {
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const before = await assistants(page);
      rootDM = fake.post(OWNER, `ECHO_ANSWER\n${MARKDOWN}`);
      root = rootDM.ts;
      first = await newAssistant(page, before);
      await until("the hourglass on the message", () => message(fake, root).reacted >= 1, 15000);
      const answer = await until("the answer in the thread", () => inThread(fake, root)[0], 30000);
      assert(answer.text === MRKDWN, `the answer arrived as ${JSON.stringify(answer.text)}`);
      assert(answer.blocks && answer.blocks[0].type === "section", `the answer is no section: ${JSON.stringify(answer.blocks)}`);
      await until("the hourglass goes", () => message(fake, root).reactions.length === 0, 10000);
      assert(!botPosts(fake).some((m) => m.text.includes("ECHO_ANSWER")), "the owner's message went back to Slack");
      const said = await transcript(page, first.id);
      assert(said[0].role === "user" && said[0].content === `ECHO_ANSWER\n${MARKDOWN}`, `the assistant got ${JSON.stringify(said[0])}`);
      return `assistant ${first.id}`;
    });

    await run("a reply in the thread reaches the same assistant", async () => {
      const before = await assistants(page);
      fake.post(OWNER, "ECHO_ANSWER\nthe second answer", root);
      await until("the second answer", () => inThread(fake, root).find((m) => m.text === "the second answer"), 30000);
      assert((await assistants(page)).length === before.length, "a reply started another assistant");
      assert((await transcript(page, first.id)).some((m) => m.content === "ECHO_ANSWER\nthe second answer"), "the reply did not reach the assistant");
    });

    await run("an event Slack hands twice, under its id and under a new one, starts once", async () => {
      const before = await assistants(page);
      const once = fake.post(OWNER, "ECHO_ANSWER\nonly once");
      await fetch(`${fake.base}/control/redeliver`, { method: "POST", body: JSON.stringify({ event_id: once.event_id }) });
      await fetch(`${fake.base}/control/redeliver`, { method: "POST", body: JSON.stringify({ event_id: once.event_id, ts: true }) });
      await until("the answer", () => inThread(fake, once.ts).length > 0, 30000);
      await sleep(3000);
      const made = (await assistants(page)).length - before.length;
      assert(made === 1 && inThread(fake, once.ts).length === 1, `${made} assistants and ${inThread(fake, once.ts).length} answers`);
    });

    await run("a colleague and a bot start nothing, hear nothing, ask the owner first, and the log names each once without the text", async () => {
      const before = await assistants(page);
      const asked = botPosts(fake).filter((m) => !m.thread_ts && JSON.stringify(m.blocks || []).includes("request-approve")).length;
      fake.post("U0ANNA", "the secret plan of anna");
      fake.post("U0ANNA", "the secret plan of anna again");
      fake.post("U0BOT2", "the secret plan of a bot");
      await until("the owner asked three times", () => botPosts(fake).filter((m) => !m.thread_ts && JSON.stringify(m.blocks || []).includes("request-approve")).length === asked + 3, 15000);
      await sleep(1000);
      assert((await assistants(page)).length === before.length, "somebody else started an assistant");
      assert(botPosts(fake, "DU0ANNA").length === 0 && botPosts(fake, "DU0BOT2").length === 0, "somebody else got an answer");
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = ownLog();
      const anna = log.split("\n").filter((l) => l.includes("a message of U0ANNA waits for a member's approval")).length;
      const bots = log.split("\n").filter((l) => l.includes("a message of U0BOT2 waits for a member's approval")).length;
      assert(anna === 1 && bots === 1 && !log.includes("secret plan"), `the log names anna ${anna} and the bot ${bots} times`);
    });

    await run("a long answer comes split between paragraphs within 3000 characters, nothing lost", async () => {
      fake.post(OWNER, `ECHO_ANSWER\n${LONG}`, root);
      const parts = await until("the pieces", () => { const p = inThread(fake, root).filter((m) => m.text.includes("Paragraph")); return p.some((m) => m.text.includes("Paragraph 29")) && p; }, 60000);
      assert(parts.length >= 2 && parts.every((m) => m.text.length <= 3000), `${parts.length} pieces of ${parts.map((m) => m.text.length)}`);
      const joined = parts.map((m) => m.text).join("\n\n");
      assert(joined === LONG, "the pieces do not add up to the answer");
      return `${parts.length} pieces`;
    });

    await run("a format Slack refuses goes again as plain text", async () => {
      Object.assign(fake.state, { refuseBlocks: true });
      fake.post(OWNER, "ECHO_ANSWER\n**plain** now", root);
      const plain = await until("the plain answer", () => inThread(fake, root).find((m) => m.text === "*plain* now"), 30000).finally(() => Object.assign(fake.state, { refuseBlocks: false }));
      assert(plain.mrkdwn === false && !plain.blocks, `the resend is ${JSON.stringify(plain)}`);
    });

    await run("a message typed on the page arrives marked as written in the cockpit, the hourglass on it", async () => {
      await page.goto(`${BASE}/assistants/${first.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
      await page.fill("[data-assistant-input]", "ECHO_ANSWER\ntyped answer");
      await page.click("[data-assistant-send]");
      const typed = await until("the typed message in Slack", () => inThread(fake, root).find((m) => m.text.includes("ECHO_ANSWER\ntyped answer")), 20000);
      assert(typed.blocks[0].type === "context" && typed.blocks[0].elements[0].text === "Written in the cockpit", `the typed message is ${JSON.stringify(typed.blocks)}`);
      await until("the hourglass on it", () => message(fake, typed.ts).reacted >= 1, 15000);
      await until("its answer", () => inThread(fake, root).find((m) => m.text === "typed answer"), 30000);
      await until("the hourglass goes", () => message(fake, typed.ts).reactions.length === 0, 10000);
    });

    await run("quotes sent without a text arrive as typed, in their order, each with its reply", async () => {
      await sendQuotes(page, first.id);
      const sent = await until("the quotes in Slack", () => inThread(fake, root).find((m) => m.text.includes("Assistant:")), 20000);
      const quote = (of, text) => ({ type: "rich_text", elements: [["rich_text_section", `${of}:`], ["rich_text_quote", text]].map(([type, words]) => ({ type, elements: [{ type: "text", text: words }] })) });
      const want = [quote("Assistant", SHOWN), { type: "section", text: { type: "mrkdwn", text: "x &lt; y &amp; z" } }, quote("Owner", `ECHO_ANSWER\n${SIGNS}`)];
      const sorted = (v) => JSON.stringify(v, (_, x) => (x && typeof x === "object" && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort()) : x));
      assert(sent.blocks[0].elements[0].text === "Written in the cockpit" && sorted(sent.blocks.slice(1)) === sorted(want), `the quotes arrived as ${JSON.stringify(sent.blocks)}`);
    });

    await run("attached files follow their message once, the one Slack refuses is named", async () => {
      Object.assign(fake.state, { limitShare: 1, refuseFile: RAW });
      const from = inThread(fake, root).length;
      const got = await sendFiles(page, first.id, "MAGIC with files", FILES)
        .then(() => until("the answer after the files", () => { const p = inThread(fake, root).slice(from); return p.some((m) => m.text === "AIRPORT") && p; }, 30000))
        .finally(() => Object.assign(fake.state, { limitShare: 0, refuseFile: "" }));
      const read = got.map((m) => (m.files ? m.files.map((f) => `${f.name}:${f.mimetype}`).join(",") : m.text));
      const want = ["Written in the cockpit\nMAGIC with files", "shot.png:image/png,notes.txt:text/plain", "Files not sent: raw &amp; &lt;1&gt;.bin", "AIRPORT"];
      assert(JSON.stringify(read) === JSON.stringify(want), `the thread got ${JSON.stringify(read)}`);
      const data = Buffer.from(await (await fetch(`${fake.base}/control/file/${got[1].files[0].id}`)).arrayBuffer());
      assert(data.equals(FILES[0].buffer), "the picture arrived changed");
      await until("the hourglass on the message", () => message(fake, got[0].ts).reacted >= 1, 10000);
      await until("the hourglass goes", () => message(fake, got[0].ts).reactions.length === 0, 10000);
    });

    await run("a linked picture with spaces in its name follows the answer, code and a missing file stay as written", async () => {
      const from = inThread(fake, root).length;
      await sendSpaced(page, first.id);
      const got = await until("the linked picture", () => { const p = inThread(fake, root).slice(from); return p.filter((m) => m.files).length === 2 && p; }, 30000);
      const read = got.slice(-2).map((m) => (m.files ? m.files.map((f) => `${f.name}:${f.mimetype}`).join(",") : m.text));
      assert(JSON.stringify(read) === JSON.stringify([SPACED_TEXT, `${SPACED}:image/png`]), `the thread got ${JSON.stringify(read)}`);
      const data = Buffer.from(await (await fetch(`${fake.base}/control/file/${got.at(-1).files[0].id}`)).arrayBuffer());
      assert(data.equals(FILES[0].buffer), "the picture arrived changed");
    });

    await run("the row marks the tied assistant and the head links its thread, on a phone too", async () => {
      const link = `${fake.base}/archives/${DM}/p${root.replace(".", "")}`;
      const desk = await page.evaluate((id) => ({
        href: document.querySelector("[data-assistant-slack]")?.getAttribute("href"),
        mark: !!document.querySelector(`[data-assistant-instance="${id}"] [data-assistant-slack-mark]`),
      }), first.id);
      assert(desk.href === link && desk.mark, `the page reads ${JSON.stringify(desk)}`);
      const [view] = await Promise.all([page.waitForEvent("popup"), page.click("[data-assistant-slack]")]);
      await view.waitForSelector(`[data-ts="${root}"]`, { timeout: 10000 });
      await view.close();
      const mp = await mobilePage();
      await mp.goto(`${BASE}/assistants/${first.id}`, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const box = await mp.locator("[data-assistant-slack]").boundingBox();
      assert(box && box.width > 0 && box.x + box.width <= 390, `the phone head link stands at ${JSON.stringify(box)}`);
    });

    await run("a job's DONE report reaches the thread", async () => {
      assert(NOTIFY_DIR, "NOTIFY_DIR is not set: mount <state-dir>/notification-inbox/claude");
      await L.createProject(page, project).catch(() => {});
      const dir = await L.projectPath(page, project);
      const made = await postTo(page, "/coders/new", { name: `${TAG}-job`, project: dir, coder: "claude", automatic_approval: "on", prompt: "Write the file." });
      assert(made.status === 200, `the coder answered ${made.status}`);
      const terminal = JSON.parse(made.text).id;
      const steered = await postTo(page, "/assistants/jobs", { form: "steer", assistant: first.id, terminal, task: "Write the file", done_when: "WAKE_DONE" });
      assert(steered.status === 200, `the steer answered ${steered.status}: ${steered.text.slice(0, 200)}`);
      await sleep(1500);
      ring(terminal);
      const done = await until("the report", () => inThread(fake, root).find((m) => m.text.startsWith("*DONE:")), 90000);
      return done.text.split("\n")[0];
    });

    await run("one connection stands through a minute of Slack's pings, the tab never leaves Connected", async () => {
      const start = fake.snapshot();
      const logFrom = ownLog().length;
      await openTab(page);
      assert((await status(page)).badges.tokens === "Connected", "the tab is not connected");
      await page.evaluate(() => {
        const seen = (window.dcSlackSeen = []);
        const note = () => seen.push(`${document.querySelector("[data-slack-status]")?.dataset.slackConnection}|${document.querySelector('[data-slack-step="tokens"] [data-slack-badge]')?.textContent.trim()}`);
        new MutationObserver(note).observe(document.querySelector("dc-bot-steps"), { subtree: true, childList: true, attributes: true, characterData: true });
      });
      const answers = () => inThread(fake, root).filter((m) => m.text === "AIRPORT").length;
      const answered = answers();
      fake.post(OWNER, "MAGIC before the pings", root);
      await until("the answer before the pings", () => answers() === answered + 1, 30000);
      await sleep(75000);
      const end = fake.snapshot();
      assert(end.connections === start.connections && end.open === 1, `connections went from ${start.connections} to ${end.connections}, ${end.open} open`);
      assert(end.pongs - start.pongs >= 14 && end.missed === start.missed, `${end.pings - start.pings} pings, ${end.pongs - start.pongs} pongs, ${end.missed - start.missed} unanswered`);
      const seen = await page.evaluate(() => window.dcSlackSeen);
      const st = await status(page);
      assert(seen.every((v) => v === "connected|Connected") && st.state === "connected" && st.badges.tokens === "Connected" && !st.open.includes("tokens"), `the tab moved: ${JSON.stringify(seen)}, now ${JSON.stringify(st)}`);
      const log = ownLog().slice(logFrom);
      assert(!log.includes("slack: the connection broke off") && !log.includes("slack: connected to"), "the log names a new connection");
      fake.post(OWNER, "MAGIC after the pings", root);
      await until("the answer after the pings", () => answers() === answered + 2, 30000);
      return `${end.pongs - start.pongs} pongs on one connection`;
    });

    await run("a refresh request and a broken connection come back by themselves, the break named once in the log", async () => {
      const before = fake.snapshot().connections;
      const logFrom = ownLog().length;
      await fetch(`${fake.base}/control/disconnect`, { method: "POST", body: JSON.stringify({ reason: "refresh_requested" }) });
      await until("reconnected after the refresh", () => fake.snapshot().connections === before + 1 && fake.snapshot().open === 1, 15000);
      assert(!ownLog().slice(logFrom).includes("slack: the connection broke off"), "the refresh request is logged as a break");
      await fetch(`${fake.base}/control/drop`, { method: "POST", body: "{}" });
      await until("reconnected after the drop", () => fake.snapshot().connections === before + 2 && fake.snapshot().open === 1, 20000);
      const broke = ownLog().slice(logFrom).split("\n").filter((l) => l.includes("slack: the connection broke off"));
      assert(broke.length === 1 && /slack: the connection broke off, \S/.test(broke[0]), `the log names the break as ${JSON.stringify(broke)}`);
      await openTab(page);
      await until("connected", async () => (await status(page)).state === "connected", 10000);
      return broke[0].slice(broke[0].indexOf("slack: "));
    });

    await run("an answer a restart of the cockpit cut arrives once, and the thread keeps its assistant", async () => {
      fake.post(OWNER, "RESTART_CHAT", root);
      await until("the answer after the restart", () => inThread(fake, root).find((m) => m.text.includes("and after it")), 90000);
      await sleep(3000);
      assert(inThread(fake, root).filter((m) => m.text.includes("and after it")).length === 1, "the answer came twice");
      await until("the hourglass goes", () => fake.snapshot().messages.filter((m) => m.thread_ts === root && m.user === OWNER).every((m) => !m.reactions.length), 15000);
      const before = await assistants(page);
      fake.post(OWNER, "ECHO_ANSWER\nafter the restart", root);
      await until("an answer after the restart", () => inThread(fake, root).find((m) => m.text === "after the restart"), 30000);
      assert((await assistants(page)).length === before.length, "the restart lost the thread's assistant");
    });

    await run("a delete frees the thread, a later reply there starts a new assistant", async () => {
      const gone = await postTo(page, `/assistants/${first.id}`, { form: "delete" });
      assert(gone.status === 200, `the delete answered ${gone.status}`);
      const before = await assistants(page);
      fake.post(OWNER, "ECHO_ANSWER\na fresh start", root);
      const fresh = await newAssistant(page, before);
      await until("its answer in the same thread", () => inThread(fake, root).find((m) => m.text === "a fresh start"), 30000);
      await page.goto(`${BASE}/assistants/${fresh.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      assert((await page.getAttribute("[data-assistant-slack]", "href")).endsWith(`/p${root.replace(".", "")}`), "the new assistant does not link the thread");
    });

    await run("Unbind asks first, then the owner's messages start nothing until bound again", async () => {
      await openTab(page);
      await unfold(page, "owner");
      await page.click("[data-slack-bind]");
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner unbound."), null, { timeout: 10000 });
      const st = await status(page);
      assert(!st.owner && st.steps.owner === "todo" && st.open === "owner" && st.steps.people === "later", `after Unbind the tab reads ${JSON.stringify(st)}`);
      const before = await assistants(page);
      const posts = botPosts(fake).length;
      fake.post(OWNER, "ECHO_ANSWER\nnobody hears this");
      await sleep(3000);
      assert((await assistants(page)).length === before.length && botPosts(fake).length === posts, "an unbound bot answered its old owner");
      await pickIn(page, "owner", "marein", OWNER);
      await until("bound again", async () => (await status(page)).owner === "Markus");
    });

    await run("a refused token is marked at its field and not tried again until saved, Socket Mode off is marked at the app", async () => {
      Object.assign(fake.state, { badBot: true });
      try {
        await saveTokens(page, "", "");
        const st = await until("stopped", async () => { const s = await status(page); return s.state === "stopped" && s.steps.tokens === "failed" && s; }, 15000);
        assert(st.botError === "Slack refused the bot token. Paste a new one." && !st.appError && st.open === "tokens" && st.steps.app === "done", `the tab reads ${JSON.stringify(st)}`);
        const tries = fake.snapshot().calls.filter((c) => c.method === "auth.test").length;
        await sleep(4000);
        assert(fake.snapshot().calls.filter((c) => c.method === "auth.test").length === tries, "a refused token was tried again");
        await openTab(page);
        const again = await status(page);
        assert(again.botError === st.botError && again.open === "tokens", `after a reload the tab reads ${JSON.stringify(again)}`);
      } finally {
        Object.assign(fake.state, { badBot: false });
      }
      Object.assign(fake.state, { badApp: true });
      try {
        await saveTokens(page, "", "");
        const st = await until("the app token refused", async () => { const s = await status(page); return s.state === "stopped" && s.appError && s; }, 15000);
        assert(st.appError === "Slack refused the app token. Paste a new one." && !st.botError && st.tokens === "The bot is @eax-cockpit in Acme." && st.open === "tokens", `the tab reads ${JSON.stringify(st)}`);
        const hints = await page.evaluate(() => [document.querySelector("[data-slack-bot-token-hint]").textContent.trim(), document.querySelector("[data-slack-app-token-hint]").textContent.trim()]);
        assert(hints[0] === "A token is set, Slack accepted it. A new one replaces it." && hints[1].startsWith("Basic Information › App-Level Tokens"), `the hints read ${JSON.stringify(hints)}`);
      } finally {
        Object.assign(fake.state, { badApp: false });
      }
      await saveTokens(page, "", "");
      await until("connected again", async () => (await status(page)).state === "connected", 15000);
      await fetch(`${fake.base}/control/disconnect`, { method: "POST", body: JSON.stringify({ reason: "link_disabled" }) });
      const off = await until("Socket Mode off", async () => { const s = await status(page); return s.state === "stopped" && s.steps.app === "failed" && s; }, 15000);
      assert(off.appStepError === "Socket Mode is off in the app's settings. Turn it on, then check again." && off.open === "app" && off.steps.tokens === "done", `the tab reads ${JSON.stringify(off)}`);
      assert(off.badges.app === "Failed" && off.badges.tokens === "Done" && off.column, `the badges read ${JSON.stringify(off.badges)}, in one column: ${off.column}`);
      await page.click("[data-slack-check] button");
      await page.waitForFunction(() => document.body.innerText.includes("Connecting again."), null, { timeout: 10000 });
      await until("connected after Check again", async () => (await status(page)).state === "connected", 15000);
      assert((await status(page)).open === "people", "the calm page does not return");
    });

    await run("tokens of another workspace leave the bot unbound there, a pick binds it", async () => {
      Object.assign(fake.state, { team: "T0OTHER" });
      try {
        await saveTokens(page, "", "");
        const st = await until("connected unbound", async () => { const s = await status(page); return s.state === "connected" && s.pick === "Make owner" && s; }, 15000);
        assert(!st.owner && st.open === "owner" && st.column, `the owner reads ${JSON.stringify(st)}`);
        await pickIn(page, "owner", "marein", OWNER);
        const bound = await until("bound there", async () => { const s = await status(page); return s.owner === "Markus" && s; });
        assert(bound.bind === "Unbind", `the owner reads ${JSON.stringify(bound)}`);
      } finally {
        Object.assign(fake.state, { team: "T0TEAM" });
      }
    });

    await run("Remove disconnects at once and the tab offers the setup again", async () => {
      await openTab(page);
      await unfold(page, "tokens");
      await page.click("[data-slack-remove]");
      await L.confirmSwal(page);
      await until("disconnected", () => fake.snapshot().open === 0, 5000);
      await page.waitForFunction(() => document.body.innerText.includes("Tokens removed."), null, { timeout: 10000 });
      assert((await status(page)).open === "app tokens", "the tab does not offer the setup");
      const calls = fake.snapshot().calls.length;
      await sleep(3000);
      assert(fake.snapshot().calls.length === calls, "the bot still calls Slack without tokens");
    });

    await run("the run's assistants and project are cleaned up", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await L.deleteProject(page, project).catch(() => {});
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
      return "cleaned";
    });

    await run("no token stands in the instance's log", async () => {
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
    });
  } finally {
    await fake.close();
  }
});
