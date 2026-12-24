const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeTelegram } = require("./fakes/telegram");
const { logSince, until, postTo, assistants, transcript, newAssistant, SIGNS, SHOWN, sendQuotes, RAW, FILES, sendFiles, SPACED, SPACED_TEXT, sendSpaced } = require("./slack-page");
const { TOKEN, OWNER, ANNA, TAB, control, botIn, own, topicsOf, calls, openTab, status, unfold, saveToken, bind } = require("./telegram-page");

// The Telegram bot of step 2 (Settings › Assistants › Telegram, GET and POST
// /settings/assistant/telegram, GET .../status, dc-bot-steps,
// internal/telegram on internal/chatbot), chromium, against the fake
// Telegram of tests/e2e/fakes, which this runner starts on
// FAKE_TELEGRAM_PORT (3198) and nothing else reaches api.telegram.org: no
// call to Telegram before a token is set; the tab after Slack with its three
// steps, the bot and its token open before the token, Open BotFather a new
// tab's link, the tab inside a 390px phone; a token of the wrong shape
// refused at its field and shown back nowhere; a saved token polling live,
// the bot and the token folding and the owner's step opening, the same after
// a reload, no token on the page; an unbound bot answering nobody; a binding
// link made in the tab, a wrong code binding nobody, Start binding the owner
// and telling them, the link spent, Anna starting nothing and the log naming
// her once without her text; the owner's message in the main chat opening a
// topic named after it with a new assistant, answered there in Telegram's
// HTML, the eyes on the message and typing in the topic while the turn runs;
// a message in the topic reaching the same assistant; a long answer in
// pieces below 4096 that add up to it; a refused format sent again as plain
// text; a 429 waiting retry_after; a message typed on the page marked
// Written in the cockpit; quotes of an answer and of the owner's own message,
// sent without a text, arriving as typed with the reply; attached files
// following their message once though the first upload answers 429, a picture as
// a photo, another file as a document, a line naming the one Telegram refuses;
// a linked picture with spaces in its name following the answer as a photo, its
// Markdown not in the text; the row's mark, the head's link to the topic and
// the message head's Telegram mark, on a phone too; a job's DONE report; a
// lost poll keeping the tab connected; a restart in the middle of an answer
// and a message sent during it handled once each; a delete freeing the topic
// for a new assistant; the known bugs of topics in direct messages starting
// a new assistant at worst, logged once; a webhook and a second poller named
// in the tab; Unbind letting the topic go, also after Anna binds; Remove
// stopping at once; no token in the log.
//
// The instance MUST be a throwaway with tests/e2e/fakes first on PATH, a
// scratch HOME, DEV_COCKPIT_TELEGRAM_API_URL=http://127.0.0.1:3198 and HTTPS
// (the clipboard), started so the fake claude may restart it (RESTART_CHAT).
// It runs with --network host, the instance reaches the fake on loopback:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
//
// SHOTS_DIR with a mount takes the tab and the thread on the desktop and a
// phone.

const PORT = Number(process.env.FAKE_TELEGRAM_PORT || 3198);
const SERVE_LOG = process.env.SERVE_LOG || "";
const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const SHOTS = process.env.SHOTS_DIR || "";
const TAG = `tg${Date.now().toString(36)}`;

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

const HTML = '<b>Plan</b>\n\n<b>Bold</b>, <i>italic</i>, <s>gone</s> and <code>npm test</code>, see <a href="https://example.com/docs?a=1&amp;b=2">the docs</a>.\n\n• one\n• two\n\n<pre>if (a &lt; b) { run(); }</pre>';

const LONG = Array.from({ length: 30 }, (_, i) => `Paragraph ${i} ${"says something worth reading & more ".repeat(5).trim()}.`).join("\n\n");

function ring(sessionID) {
  const name = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  fs.writeFileSync(path.join(NOTIFY_DIR, `${name}.tmp`), JSON.stringify({ session_id: sessionID, hook_event_name: "Stop" }));
  fs.renameSync(path.join(NOTIFY_DIR, `${name}.tmp`), path.join(NOTIFY_DIR, `${name}.json`));
}

async function shot(page, name) {
  if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `${name}.png`) });
}

L.runFeature("telegram", async ({ page, run, mobilePage }) => {
  const fake = await startFakeTelegram({ port: PORT, token: TOKEN });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  let first = null;
  let topic = 0;
  let asked = 0;
  try {
    await run("without a token nothing calls Telegram, the tab stands after Slack with its three steps, inside a phone too", async () => {
      await openTab(page);
      await postTo(page, TAB, { form: "unbind" });
      await postTo(page, TAB, { form: "remove" });
      await control(fake, "reset");
      await sleep(1500);
      assert(calls(fake) === 0 && fake.snapshot().polls === 0, `${calls(fake)} calls and ${fake.snapshot().polls} polls without a token`);
      await openTab(page);
      const tabs = await page.$$eval("[data-assistant-sections] a", (as) => as.map((a) => a.textContent.trim() + (a.classList.contains("active") ? "*" : "")));
      assert(tabs.join(",") === "Models,Approvals,Voice,Jobs,Thread,Slack,Telegram*", `the tabs read ${tabs}`);
      const st = await status(page);
      assert(JSON.stringify(st.steps) === '{"bot":"todo","token":"todo","owner":"later"}' && st.open === "bot token" && st.state === "off", `the tab reads ${JSON.stringify(st)}`);
      assert(st.column && st.badges.owner === "Waiting" && st.summary.owner === "Connect first.", `the badges read ${JSON.stringify(st.badges)}, in one column: ${st.column}`);
      const father = await page.evaluate(() => { const a = document.querySelector("[data-telegram-botfather]"); return { href: a.href, target: a.target, rel: a.rel }; });
      assert(father.href === "https://t.me/BotFather" && father.target === "_blank" && father.rel === "noopener", `the BotFather link is ${JSON.stringify(father)}`);
      const steps = await page.textContent('[data-telegram-step="bot"] ol');
      assert(steps.includes("/newbot") && steps.includes("Threaded Mode"), `the steps read ${steps}`);
      await shot(page, "tab-fresh-desktop");
      const mp = await mobilePage();
      await mp.goto(TAB, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("dc-bot-steps [data-telegram-status]", { timeout: 15000 });
      const onPhone = await status(mp);
      assert(onPhone.open === "bot token" && onPhone.column, `the phone reads ${JSON.stringify(onPhone)}`);
      assert(!(await mp.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1)), "the tab overflows a phone");
    });

    await run("a token of the wrong shape is refused at its field and shown back nowhere", async () => {
      const wrong = `xoxb-${TOKEN}`;
      const code = await saveToken(page, wrong, false);
      assert(code === 400, `the save answered ${code}`);
      await page.waitForSelector("#telegram-token-error", { state: "visible", timeout: 10000 });
      const st = await status(page);
      assert(st.tokenError === "Paste the token BotFather sent, like 123456789:AAH…" && !(await page.inputValue("[data-telegram-token]")), `the field reads ${JSON.stringify(st)}`);
      assert(!(await page.content()).includes(TOKEN), "a refused token stands on the page");
      assert(calls(fake) === 0, "a refused token called Telegram");
    });

    await run("a saved token polls live, the bot and the token fold and the owner's step opens, also after a reload", async () => {
      await saveToken(page, TOKEN);
      const st = await until("connected", async () => { const s = await status(page); return s.state === "connected" && s.open === "owner" && s; }, 20000);
      assert(JSON.stringify(st.steps) === '{"bot":"done","token":"done","owner":"todo"}' && st.summary.bot === "@cockpit_test_bot" && st.badges.token === "Connected", `the tab reads ${JSON.stringify(st)}`);
      await openTab(page);
      const again = await status(page);
      assert(again.open === "owner" && JSON.stringify(again.steps) === JSON.stringify(st.steps), `after a reload the tab reads ${JSON.stringify(again)}`);
      assert(!(await page.content()).includes(TOKEN) && !(await page.content()).includes("AAHfake"), "the token stands on the page");
      await unfold(page, "token");
      const unfolded = await status(page);
      assert(unfolded.token === "The bot is @cockpit_test_bot." && (await page.textContent("[data-telegram-token-hint]")).trim() === "A token is set, Telegram accepted it. A new one replaces it.", `the token reads ${JSON.stringify(unfolded)}`);
      assert(calls(fake, "getMe") === 1 && calls(fake, "getWebhookInfo") === 1, "the bot asked who it is more than once");
    });

    await run("an unbound bot answers nobody, a wrong code binds nobody, Start on the link binds the owner once", async () => {
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: "hello bot" });
      await control(fake, "start", { user: ANNA, link: "https://t.me/cockpit_test_bot?start=guessedcode1234" });
      await sleep(2500);
      assert(fake.snapshot().messages.every((m) => m.from !== "bot") && (await assistants(page)).length === before.length, "an unbound bot answered");
      const link = await bind(page, fake);
      assert(/^https:\/\/t\.me\/cockpit_test_bot\?start=[A-Za-z0-9_-]{16,64}$/.test(link), `the link is ${link}`);
      const told = await until("the owner told", () => botIn(fake, 0)[0], 10000);
      assert(told.text === "You own this bot now. A message here opens a topic with a new assistant in your cockpit. A message in a topic goes to its assistant.", `the owner heard ${told.text}`);
      const st = await status(page);
      assert(st.owner === "Markus" && st.summary.owner === "Markus" && st.steps.owner === "done" && !st.link, `the owner reads ${JSON.stringify(st)}`);
      await control(fake, "start", { user: ANNA, link });
      await control(fake, "message", { user: ANNA, text: "the secret plan of anna" });
      await sleep(2500);
      assert((await status(page)).owner === "Markus" && botIn(fake, 0, ANNA).length === 0 && (await assistants(page)).length === before.length, "the spent link bound Anna or she started a turn");
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const lines = ownLog().split("\n").filter((l) => l.includes("1002"));
      assert(lines.length === 2 && !ownLog().includes("secret plan") && !ownLog().includes(link.split("start=")[1]), `the log names Anna as ${JSON.stringify(lines)}`);
      await shot(page, "tab-bound-desktop");
    });

    await run("the owner's message in the main chat opens a topic for a new assistant that answers there, marked while it works", async () => {
      const seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const before = await assistants(page);
      asked = (await control(fake, "message", { user: OWNER, text: `ECHO_ANSWER\n${MARKDOWN}` })).message_id;
      first = await newAssistant(page, before);
      const opened = await until("a topic", () => topicsOf(fake)[0], 15000);
      topic = opened.id;
      assert(opened.name === `ECHO_ANSWER # Plan **Bold**, *italic*, ~~gone~~ and \`npm test\`, see [the docs](https://example.com/docs?a=1&b=2). - one - two \`\`\` if (a < b) { run(); } \`\`\``.slice(0, 120).trim(), `the topic is named ${opened.name}`);
      await until("the eyes on the message", () => own(fake, asked).reacted >= 1, 15000);
      await until("typing in the topic", () => fake.snapshot().actions.some((a) => a.thread === topic && a.action === "typing"), 15000);
      const answer = await until("the answer in the topic", () => botIn(fake, topic)[0], 30000);
      assert(answer.html === HTML && answer.mode === "HTML", `the answer arrived as ${JSON.stringify(answer.html)}`);
      await until("the eyes go", () => own(fake, asked).reactions.length === 0, 10000);
      assert(!fake.snapshot().messages.some((m) => m.from === "bot" && m.text.includes("ECHO_ANSWER")), "the owner's message went back to Telegram");
      const said = await transcript(page, first.id);
      assert(said[0].role === "user" && said[0].content === `ECHO_ANSWER\n${MARKDOWN}`, `the assistant got ${JSON.stringify(said[0])}`);
      return `assistant ${first.id} in topic ${topic}`;
    });

    await run("a message in the topic reaches the same assistant", async () => {
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nthe second answer", thread: topic });
      await until("the second answer", () => botIn(fake, topic).find((m) => m.text === "the second answer"), 30000);
      assert((await assistants(page)).length === before.length && topicsOf(fake).length === 1, "a message in the topic started another assistant");
    });

    await run("a long answer comes split between paragraphs below 4096, nothing lost", async () => {
      await control(fake, "message", { user: OWNER, text: `ECHO_ANSWER\n${LONG}`, thread: topic });
      const parts = await until("the pieces", () => { const p = botIn(fake, topic).filter((m) => m.text.includes("Paragraph")); return p.some((m) => m.text.includes("Paragraph 29")) && p; }, 60000);
      assert(parts.length >= 2 && parts.every((m) => m.text.length <= 4096), `${parts.length} pieces of ${parts.map((m) => m.text.length)}`);
      assert(parts.map((m) => m.text).join("\n\n") === LONG, "the pieces do not add up to the answer");
      return `${parts.length} pieces of ${parts.map((m) => m.text.length)}`;
    });

    await run("a format Telegram refuses goes again as plain text, a 429 waits retry_after", async () => {
      await control(fake, "state", { refuseFormat: true, limit: 1 });
      try {
        await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\n**plain** [now](https://example.com)", thread: topic });
        const plain = await until("the plain answer", () => botIn(fake, topic).find((m) => m.text.startsWith("plain")), 30000);
        assert(plain.text === "plain now (https://example.com)" && !plain.mode, `the resend is ${JSON.stringify(plain)}`);
        const sends = fake.snapshot().calls.filter((c) => c.method === "sendMessage" && c.thread === topic).map((c) => c.at);
        assert(sends.length >= 3 && sends[sends.length - 2] - sends[sends.length - 3] >= 1000, `the retry came after ${sends[sends.length - 2] - sends[sends.length - 3]} ms`);
      } finally {
        await control(fake, "state", { refuseFormat: false, limit: 0 });
      }
    });

    await run("a message typed on the page arrives marked as written in the cockpit, the eyes on it", async () => {
      await page.goto(`${BASE}/assistants/${first.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
      await page.fill("[data-assistant-input]", "ECHO_ANSWER\ntyped answer");
      await page.click("[data-assistant-send]");
      const typed = await until("the typed message in Telegram", () => botIn(fake, topic).find((m) => m.text.includes("ECHO_ANSWER\ntyped answer")), 20000);
      assert(typed.html === "<i>Written in the cockpit</i>\nECHO_ANSWER\ntyped answer", `the typed message is ${JSON.stringify(typed.html)}`);
      await until("the eyes on it", () => own(fake, typed.id).reacted >= 1, 15000);
      await until("its answer", () => botIn(fake, topic).find((m) => m.text === "typed answer"), 30000);
      await until("the eyes go", () => own(fake, typed.id).reactions.length === 0, 10000);
    });

    await run("quotes sent without a text arrive as typed, in their order, each with its reply", async () => {
      await sendQuotes(page, first.id);
      const sent = await until("the quotes in Telegram", () => botIn(fake, topic).find((m) => m.text.includes("Assistant:")), 20000);
      const [signs, shown] = [SIGNS, SHOWN].map((s) => s.replace("&", "&amp;").replace("<", "&lt;"));
      assert(sent.html === `<i>Written in the cockpit</i>\nAssistant:\n<blockquote>${shown}</blockquote>\nx &lt; y &amp; z\n\nOwner:\n<blockquote>ECHO_ANSWER\n${signs}</blockquote>`, `the quotes arrived as ${JSON.stringify(sent.html)}`);
      assert(sent.text === `Written in the cockpit\nAssistant:\n${SHOWN}\nx < y & z\n\nOwner:\nECHO_ANSWER\n${SIGNS}`, `they read ${JSON.stringify(sent.text)}`);
    });

    await run("attached files follow their message once, a picture as a photo, the one Telegram refuses is named", async () => {
      await control(fake, "state", { limitUpload: 1, refuseFile: RAW });
      const ups = fake.snapshot().uploads.length;
      try {
        for (const [text, files] of [["MAGIC with a picture", FILES.slice(0, 2)], ["MAGIC with the refused one", FILES.slice(2)]]) {
          const from = botIn(fake, topic).length;
          await sendFiles(page, first.id, text, files);
          const got = await until("the answer after the files", () => { const p = botIn(fake, topic).slice(from); return p.some((m) => m.text === "AIRPORT") && p; }, 30000);
          const read = got.map((m) => (m.files ? m.files.map((f) => `${f.name}:${f.kind}`).join(",") : m.html));
          const want = [`<i>Written in the cockpit</i>\n${text}`, ...(files.length > 1 ? ["shot.png:photo", "notes.txt:document"] : ["<i>Files not sent: raw &amp; &lt;1&gt;.bin</i>"]), "AIRPORT"];
          assert(JSON.stringify(read) === JSON.stringify(want), `the topic got ${JSON.stringify(read)}`);
          await until("the eyes on the message", () => own(fake, got[0].id).reacted >= 1, 10000);
        }
      } finally {
        await control(fake, "state", { limitUpload: 0, refuseFile: "" });
      }
      const data = Buffer.from(await (await fetch(`${fake.base}/control/upload/${ups}/0`)).arrayBuffer());
      assert(data.equals(FILES[0].buffer), "the picture arrived changed");
    });

    await run("a linked picture with spaces in its name follows the answer as a photo, code and a missing file stay as written", async () => {
      const from = botIn(fake, topic).length;
      await sendSpaced(page, first.id);
      const got = await until("the linked picture", () => { const p = botIn(fake, topic).slice(from); return p.filter((m) => m.files).length === 2 && p; }, 30000);
      const read = got.slice(-2).map((m) => (m.files ? m.files.map((f) => `${f.name}:${f.kind}`).join(",") : m.html));
      assert(JSON.stringify(read) === JSON.stringify([SPACED_TEXT.replace(/`(.*)`/, "<code>$1</code>"), `${SPACED}:photo`]), `the topic got ${JSON.stringify(read)}`);
    });

    await run("the row marks the tied assistant, the head links its topic and the thread marks the Telegram messages, on a phone too", async () => {
      const link = `https://t.me/cockpit_test_bot/${topic}`;
      const desk = await page.evaluate((id) => ({
        href: document.querySelector("[data-assistant-telegram]")?.getAttribute("href"),
        target: document.querySelector("[data-assistant-telegram]")?.getAttribute("target"),
        mark: !!document.querySelector(`[data-assistant-instance="${id}"] [data-assistant-telegram-mark]`),
        from: [...document.querySelectorAll('dc-message-from[data-from-label="Telegram"]')].map((f) => `${f.dataset.fromPlace}|${f.dataset.fromAuthor}|${!!f.querySelector(".ti-brand-telegram")}`),
      }), first.id);
      assert(desk.href === link && desk.target === "_blank" && desk.mark, `the page reads ${JSON.stringify(desk)}`);
      assert(desk.from.length >= 2 && desk.from.every((f) => f === "a direct message|Markus|true"), `the heads read ${JSON.stringify(desk.from)}`);
      await shot(page, "thread-desktop");
      const mp = await mobilePage();
      await mp.goto(`${BASE}/assistants/${first.id}`, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const box = await mp.locator("[data-assistant-telegram]").boundingBox();
      assert(box && box.width > 0 && box.x + box.width <= 390, `the phone head link stands at ${JSON.stringify(box)}`);
      const head = await mp.locator('dc-message-from[data-from-label="Telegram"]').first().boundingBox();
      assert(head && head.x + head.width <= 390, `the phone message head stands at ${JSON.stringify(head)}`);
      await shot(mp, "thread-phone");
    });

    await run("a lost poll keeps the tab connected and the log names it once", async () => {
      await openTab(page);
      const logFrom = ownLog().length;
      await page.evaluate(() => {
        const seen = (window.dcTelegramSeen = []);
        const note = () => seen.push(`${document.querySelector("[data-telegram-status]")?.dataset.telegramConnection}|${document.querySelector('[data-telegram-step="token"] [data-telegram-badge]')?.textContent.trim()}`);
        new MutationObserver(note).observe(document.querySelector("dc-bot-steps"), { subtree: true, childList: true, attributes: true, characterData: true });
      });
      const polls = fake.snapshot().polls;
      await control(fake, "state", { drop: 1 });
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nafter a lost poll", thread: topic });
      await until("the answer after the lost poll", () => botIn(fake, topic).find((m) => m.text === "after a lost poll"), 30000);
      await sleep(1500);
      const seen = await page.evaluate(() => window.dcTelegramSeen);
      assert(fake.snapshot().polls > polls + 1 && seen.every((v) => v === "connected|Connected") && (await status(page)).state === "connected", `the tab moved: ${JSON.stringify(seen)}`);
      const lost = ownLog().slice(logFrom).split("\n").filter((l) => l.includes("telegram: a call got no answer"));
      assert(lost.length === 1, `the log names the loss as ${JSON.stringify(lost)}`);
    });

    await run("a restart in the middle of an answer and a message sent during it arrive once each, the topic keeps its assistant", async () => {
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: "RESTART_CHAT", thread: topic });
      await sleep(1500);
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nsent during the restart", thread: topic });
      await until("the answer after the restart", () => botIn(fake, topic).find((m) => m.text.includes("and after it")), 90000);
      await until("the message of the restart", () => botIn(fake, topic).find((m) => m.text === "sent during the restart"), 90000);
      await sleep(3000);
      assert(botIn(fake, topic).filter((m) => m.text.includes("and after it")).length === 1 && botIn(fake, topic).filter((m) => m.text === "sent during the restart").length === 1, "an answer came twice");
      assert((await assistants(page)).length === before.length && topicsOf(fake).length === 1, "the restart lost the topic's assistant");
      await until("connected after the restart", async () => {
        try {
          await openTab(page);
          return (await status(page)).state === "connected";
        } catch {
          return false;
        }
      }, 30000);
    });

    await run("a job's DONE report reaches the topic", async () => {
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
      const done = await until("the report", () => botIn(fake, topic).find((m) => m.text.startsWith("DONE:")), 90000);
      assert(done.html.startsWith("<b>DONE:"), `the report reads ${done.html.slice(0, 80)}`);
      return done.text.split("\n")[0];
    });

    await run("a delete frees the topic, a later message there starts a new assistant that links it", async () => {
      const gone = await postTo(page, `/assistants/${first.id}`, { form: "delete" });
      assert(gone.status === 200, `the delete answered ${gone.status}`);
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\na fresh start", thread: topic });
      const fresh = await newAssistant(page, before);
      await until("its answer in the same topic", () => botIn(fake, topic).find((m) => m.text === "a fresh start"), 30000);
      await page.goto(`${BASE}/assistants/${fresh.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      assert((await page.getAttribute("[data-assistant-telegram]", "href")) === `https://t.me/cockpit_test_bot/${topic}`, "the new assistant does not link the topic");
      first = fresh;
    });

    await run("a message Telegram hands without its topic starts a new assistant at worst, a topic Telegram no longer finds is let go, each logged once", async () => {
      const logFrom = ownLog().length;
      await control(fake, "state", { firstNoThread: true });
      try {
        let before = await assistants(page);
        await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nopen a topic" });
        const opener = await newAssistant(page, before);
        const fresh = await until("its topic", () => topicsOf(fake).find((t) => t.id !== topic), 15000);
        await until("its answer", () => botIn(fake, fresh.id).find((m) => m.text === "open a topic"), 30000);
        before = await assistants(page);
        await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nfirst words in the bot's topic", thread: fresh.id });
        await control(fake, "state", { firstNoThread: false, dropThread: 1 });
        await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\ntyped in the old topic", thread: topic });
        await until("two new assistants", async () => (await assistants(page)).length === before.length + 2, 20000);
        await sleep(2000);
        for (const t of [topic, fresh.id]) assert(!botIn(fake, t).some((m) => m.text === "first words in the bot's topic" || m.text === "typed in the old topic"), "a message without its topic reached an assistant of a topic");
        assert(!(await transcript(page, opener.id)).some((m) => m.content.includes("first words")), "the message without its topic reached the topic's assistant");
        const noted = ownLog().slice(logFrom).split("\n").filter((l) => l.includes("came without its topic"));
        assert(noted.length === 1, `the log names it ${noted.length} times`);
        await control(fake, "state", { lostThreads: [fresh.id] });
        await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nlost on the way", thread: fresh.id });
        await until("let go", () => ownLog().slice(logFrom).includes("is cut loose: Telegram answered: Bad Request: message thread not found"), 30000);
        await sleep(2000);
        assert(!botIn(fake, fresh.id).some((m) => m.text === "lost on the way") && !botIn(fake, topic).some((m) => m.text === "lost on the way"), "the answer landed in a wrong topic");
        assert(ownLog().slice(logFrom).split("\n").filter((l) => l.includes("message thread not found")).length === 1, "the lost topic is logged more than once");
      } finally {
        await control(fake, "state", { firstNoThread: false, dropThread: 0, lostThreads: [] });
      }
    });

    await run("a webhook stops the bot at its step with Check again, a second poller is named in plain words", async () => {
      await control(fake, "state", { webhook: "https://example.com/hook" });
      try {
        await openTab(page);
        await postTo(page, TAB, { form: "check" });
        const st = await until("stopped", async () => { const s = await status(page); return s.state === "stopped" && s.steps.bot === "failed" && s; }, 20000);
        assert(st.botError === "The bot has a webhook, so its messages go elsewhere. Delete the webhook, then check again." && st.open.startsWith("bot") && st.steps.token === "done" && st.column, `the tab reads ${JSON.stringify(st)}`);
        const tries = calls(fake);
        await sleep(3000);
        assert(calls(fake) === tries, "a stopped bot called Telegram again");
      } finally {
        await control(fake, "state", { webhook: "" });
      }
      await control(fake, "state", { conflict: 3 });
      await openTab(page);
      await page.click("[data-telegram-check] button");
      await page.waitForFunction(() => document.body.innerText.includes("Checking again."), null, { timeout: 10000 });
      const rival = await until("the rival named", async () => { const s = await status(page); return s.state === "waiting" && s; }, 20000);
      assert(rival.token === "Another program reads this bot's messages. One bot serves one cockpit, stop the other program. Trying again." && rival.steps.token === "retry", `the tab reads ${JSON.stringify(rival)}`);
      await until("connected again", async () => {
        await openTab(page);
        return (await status(page)).state === "connected";
      }, 30000);
    });

    await run("Unbind asks first, then the owner's messages start nothing and the topic gets nothing more, also after Anna binds", async () => {
      const typeOnPage = async (text) => {
        await page.goto(`${BASE}/assistants/${first.id}`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
        await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
        await page.fill("[data-assistant-input]", `ECHO_ANSWER\n${text}`);
        await page.click("[data-assistant-send]");
        await until(`the answer ${text}`, async () => (await transcript(page, first.id)).some((m) => m.role === "assistant" && m.content.includes(text)), 30000);
        await sleep(2000);
      };
      await openTab(page);
      await unfold(page, "owner");
      await page.click("[data-telegram-bind]");
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner unbound."), null, { timeout: 10000 });
      const st = await status(page);
      assert(!st.owner && st.steps.owner === "todo" && st.open === "owner", `after Unbind the tab reads ${JSON.stringify(st)}`);
      await until("the owner told", () => botIn(fake, 0).find((m) => m.text.startsWith("You no longer own this bot.")), 10000);
      const before = await assistants(page);
      const posts = fake.snapshot().messages.filter((m) => m.from === "bot").length;
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nnobody hears this", thread: topic });
      await sleep(3000);
      assert((await assistants(page)).length === before.length && fake.snapshot().messages.filter((m) => m.from === "bot").length === posts, "an unbound bot answered its old owner");
      await typeOnPage("typed after the unbind");
      assert(fake.snapshot().messages.filter((m) => m.from === "bot").length === posts, "the topic still gets the assistant's thread after the unbind");
      await bind(page, fake, ANNA, "Anna");
      const bound = botIn(fake, topic).length;
      await typeOnPage("typed after Anna binds");
      assert(botIn(fake, topic).length === bound, "the old owner's topic gets the assistant's thread after Anna binds");
    });

    await run("Remove asks first and stops polling at once", async () => {
      await openTab(page);
      await unfold(page, "token");
      await page.click("[data-telegram-remove]");
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Token removed."), null, { timeout: 10000 });
      assert((await status(page)).open === "bot token", "the tab does not offer the setup");
      const n = calls(fake);
      const polls = fake.snapshot().polls;
      await sleep(3000);
      assert(calls(fake) === n && fake.snapshot().polls === polls, "the bot still calls Telegram without a token");
    });

    await run("the run's assistants, owner and project are cleaned up", async () => {
      await postTo(page, TAB, { form: "unbind" });
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await L.deleteProject(page, project).catch(() => {});
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
    });

    await run("no token stands in the instance's log", async () => {
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(TOKEN) && !log.includes("AAHfake"), "the token is in the log");
    });
  } finally {
    await fake.close();
  }
});
