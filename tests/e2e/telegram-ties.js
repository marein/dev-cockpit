const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeTelegram } = require("./fakes/telegram");
const { startFakeSlack } = require("./fakes/slack");
const slackTab = require("./slack-page");
const { logSince, until, postTo, assistants, transcript, newAssistant } = slackTab;
const { TOKEN, OWNER, TAB, control, botIn, topicsOf, status, saveToken, bind } = require("./telegram-page");

// Telegram in an assistant's menu (step 5 of internal/telegram, ties.go,
// the telegram-tie and telegram-untie forms of POST /assistants/:id,
// botItems of @dc/assistant-actions, assistant_bot_attrs.gohtml), chromium,
// against the fake Telegram of telegram.js and, for an assistant in both
// chats, the fake Slack of slack.js, through the fake claude's MAGIC,
// ECHO_ANSWER and RESTART_CHAT: the row's menu with no Telegram item while
// Telegram is not set up; Telegram has no owner and Telegram is not
// connected disabled in a menu that stood open before, without a reload;
// Bring to Telegram opening a topic in the owner's direct message named
// after the assistant, its first message linking the assistant's page, the
// row marked live and nothing from before replayed; the brought menu
// opening its topic and offering Untie, in the list and in the editor's
// assistant picker, the head linking the topic; a message typed on the page
// and its answer landing in the topic, the owner's message there reaching
// the assistant; a restart keeping the topic, the answer cut by it arriving
// once and a message after it reaching the same assistant; an assistant
// tied to a Slack thread brought to Telegram too, each chat getting its
// posts and the other's messages named by where they were written; Untie
// asking first, the topic hearing one last note, the page no longer posting
// there and a message there starting a new assistant; no Telegram item for
// a guest of a link; the local socket bringing and untying nothing; no
// token in the log; the run's assistants, project, owner and tokens gone at
// the end.
//
// The instance is the one telegram.js describes, with
// DEV_COCKPIT_SLACK_API_URL pointing at FAKE_SLACK_PORT (3199) too and its
// local API socket mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/api:/apisock -e APISOCK=/apisock/s
//
// SHOTS_DIR with a mount takes the menus and the question.

const PORT = Number(process.env.FAKE_TELEGRAM_PORT || 3198);
const SLACK_PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const SLACK_BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const SLACK_APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const SHOTS = process.env.SHOTS_DIR || "";
const BOT_LINK = "https://t.me/cockpit_test_bot";
const SLACK_DM = "DU0OWNER";
const TAG = `tt${Date.now().toString(36)}`;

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

const rowSel = (id) => `dc-assistant-list[history] [data-assistant-instance="${id}"]`;
const readMenu = (p) => p.$$eval(".dc-context-menu .dropdown-item", (els) => els.map((el) => ({
  label: (el.querySelector(".dc-menu-label-head") || el).textContent.trim(),
  icon: el.querySelector("i")?.className || "",
  disabled: !!el.disabled,
  href: el.getAttribute("href") || "",
  target: el.getAttribute("target") || "",
})));
const labels = (menu) => menu.map((i) => i.label).join(",");

async function menuOf(p, id) {
  await p.keyboard.press("Escape").catch(() => {});
  await p.waitForSelector(rowSel(id), { state: "visible", timeout: 15000 });
  await p.click(rowSel(id), { button: "right" });
  await p.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
  return readMenu(p);
}

async function chooseItem(p, label) {
  await p.locator(".dc-context-menu .dropdown-item", { hasText: new RegExp(`^${label}$`) }).first().click();
}

async function openAssistant(p, id) {
  await p.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(p);
  await p.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
}

async function typeOnPage(p, id, text) {
  await openAssistant(p, id);
  await p.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
  await p.fill("[data-assistant-input]", text);
  await p.click("[data-assistant-send]");
}

const dialog = (p) => p.evaluate(() => ({
  title: document.querySelector(".swal2-popup .dc-ask-title")?.textContent.trim() || "",
  body: document.querySelector(".swal2-popup .dc-ask-body")?.textContent.trim() || "",
}));
const closed = (p) => p.waitForSelector(".swal2-popup", { state: "detached", timeout: 10000 });
const marked = (p, id, on) => p.waitForFunction(([s, want]) => !!document.querySelector(`${s} [data-assistant-telegram-mark]`) === want, [rowSel(id), on], { timeout: 15000 });
const slackPosts = (fake, root) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === SLACK_DM && (!root || m.thread_ts === root));

L.runFeature("telegram-ties", async ({ page, run, browser }) => {
  const fake = await startFakeTelegram({ port: PORT, token: TOKEN });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  const made = {};
  let topic = 0;
  let slack = null;
  const shot = async (p, name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `tg-s5-runner-${name}.png`), fullPage: false }); };
  const fresh = async (name) => {
    const id = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
    assert((await postTo(page, `/assistants/${id}`, { form: "rename", title: `${name} ${TAG}` })).status < 400, "the rename failed");
    made[name] = id;
    return id;
  };
  const other = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
  const side = await other.newPage();
  L.wirePage(side, { consoleErrors: [], pageErrors: [], cdnNoise: [] });

  try {
    await run("without Telegram set up the menu offers nothing of it", async () => {
      await page.goto(TAB, { waitUntil: "domcontentloaded" });
      await postTo(page, TAB, { form: "unbind" });
      await postTo(page, TAB, { form: "remove" });
      await control(fake, "reset");
      await fresh("alpha");
      await typeOnPage(page, made.alpha, "MAGIC before the bring");
      await until("the answer before the bring", async () => (await transcript(page, made.alpha)).some((m) => m.role === "assistant" && m.content.includes("AIRPORT")), 30000);
      await L.login(side);
      await openAssistant(side, made.alpha);
      const menu = await menuOf(side, made.alpha);
      assert(labels(menu) === "Open,Files,Rename,Share,Delete", `the menu reads ${labels(menu)}`);
    });

    await run("a menu standing open says Telegram has no owner, then Telegram is not connected, without a reload", async () => {
      await saveToken(page, TOKEN);
      await until("connected", async () => (await status(page)).state === "connected", 20000);
      const unbound = await until("the reason in the menu", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Telegram has no owner") && m; }, 15000);
      const item = unbound.find((i) => i.label === "Telegram has no owner");
      assert(item.disabled && item.icon.includes("ti-brand-telegram") && labels(unbound) === "Open,Files,Rename,Share,Telegram has no owner,Delete", `the menu reads ${JSON.stringify(unbound)}`);
      await shot(side, "menu-no-owner");
      await control(fake, "state", { conflict: 1000 });
      await control(fake, "message", { user: 1002, text: "wakes the poll" });
      const down = await until("the reason in the menu", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Telegram is not connected") && m; }, 30000);
      assert(down.find((i) => i.label === "Telegram is not connected").disabled, "the item is not disabled");
      await control(fake, "state", { conflict: 0 });
      await until("connected again", async () => { await page.goto(TAB, { waitUntil: "domcontentloaded" }); return (await status(page)).state === "connected"; }, 90000);
      await bind(page, fake);
      const ready = await until("Bring to Telegram offered", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Bring to Telegram") && m; }, 15000);
      const bring = ready.find((i) => i.label === "Bring to Telegram");
      assert(!bring.disabled && bring.icon.includes("ti-brand-telegram") && !bring.href, `Bring to Telegram reads ${JSON.stringify(bring)}`);
      await side.keyboard.press("Escape");
    });

    await run("Bring to Telegram opens a topic in the owner's direct message named after the assistant, its first message links the page, nothing from before follows", async () => {
      const before = topicsOf(fake).length;
      await openAssistant(page, made.alpha);
      await menuOf(page, made.alpha);
      await chooseItem(page, "Bring to Telegram");
      await page.waitForSelector('.dc-toast:has-text("The assistant answers in a new Telegram topic now.")', { timeout: 10000 });
      const opened = await until("the topic", () => topicsOf(fake).slice(before).find((t) => !t.deleted), 10000);
      assert(opened.name === `alpha ${TAG}` && opened.byBot, `the topic is ${JSON.stringify(opened)}`);
      topic = opened.id;
      const first = botIn(fake, topic)[0];
      assert(first && first.text === `This topic is tied to the assistant alpha ${TAG}. A message here goes to it, and it posts here.`, `the first message reads ${first && first.text}`);
      assert(first.html.includes(`<a href="${BASE}/assistants/${made.alpha}">alpha ${TAG}</a>`), `the first message links ${first.html}`);
      await marked(page, made.alpha, true);
      await marked(side, made.alpha, true);
      await sleep(2500);
      const later = botIn(fake, topic);
      assert(later.length === 1 && !fake.snapshot().messages.some((m) => m.from === "bot" && (m.text.includes("AIRPORT") || m.text.includes("before the bring"))), `the topic got ${JSON.stringify(later.map((m) => m.text))}`);
      await shot(page, "brought");
    });

    await run("the menu of the brought assistant opens its topic and offers Untie, in the list and in the editor's picker", async () => {
      const link = `${BOT_LINK}/${topic}`;
      const menu = await menuOf(page, made.alpha);
      assert(labels(menu) === "Open,Files,Rename,Share,Open in Telegram,Untie from Telegram,Delete", `the menu reads ${labels(menu)}`);
      const open = menu.find((i) => i.label === "Open in Telegram");
      const untie = menu.find((i) => i.label === "Untie from Telegram");
      assert(open.href === link && open.target === "_blank" && open.icon.includes("ti-brand-telegram") && untie.icon.includes("ti-unlink") && !untie.disabled, `the items read ${JSON.stringify([open, untie])}`);
      await shot(page, "menu-tied");
      await page.keyboard.press("Escape");
      await openAssistant(page, made.alpha);
      assert((await page.getAttribute("[data-assistant-telegram]", "href")) === link, "the head does not link the topic");
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      await page.keyboard.press("Control+i");
      await page.waitForSelector(`[data-editor-sheet-body] [data-asst-pick="${made.alpha}"]`, { timeout: 10000 });
      await sleep(150);
      await page.click(`[data-editor-sheet-body] [data-asst-pick="${made.alpha}"]`);
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      const editorMenu = await readMenu(page);
      assert(labels(editorMenu) === "Open,Open assistant page,Rename,Share,Open in Telegram,Untie from Telegram,Delete" && editorMenu.find((i) => i.label === "Open in Telegram").href === link, `the editor's menu reads ${labels(editorMenu)}`);
      await page.keyboard.press("Escape");
    });

    await run("a message typed on the page and its answer land in the topic, the owner's message there reaches the assistant", async () => {
      await typeOnPage(page, made.alpha, "ECHO_ANSWER\ntyped after the bring");
      await until("the typed message and its answer", () => {
        const p = botIn(fake, topic);
        return p.some((m) => m.text.startsWith("Written in the cockpit")) && p.some((m) => m.text === "typed after the bring");
      }, 30000);
      await control(fake, "message", { user: OWNER, text: "MAGIC from the topic", thread: topic });
      await until("the message in the assistant", async () => (await transcript(page, made.alpha)).some((m) => m.role === "user" && m.content === "MAGIC from the topic"), 20000);
      await until("its answer in the topic", () => botIn(fake, topic).some((m) => m.text === "AIRPORT"), 30000);
      assert(topicsOf(fake).filter((t) => !t.deleted).length === 1, "a message in the topic opened another");
    });

    await run("a restart keeps the topic, the answer cut by it arrives once and a message after it reaches the same assistant", async () => {
      const before = (await assistants(page)).length;
      await typeOnPage(page, made.alpha, "RESTART_CHAT");
      await until("the answer after the restart", () => botIn(fake, topic).find((m) => m.text.includes("and after it")), 90000);
      await sleep(3000);
      assert(botIn(fake, topic).filter((m) => m.text.includes("and after it")).length === 1, "the answer arrived twice");
      await until("the instance back", async () => { try { await openAssistant(page, made.alpha); return true; } catch { return false; } }, 30000);
      await marked(page, made.alpha, true);
      assert(labels(await menuOf(page, made.alpha)).includes("Open in Telegram,Untie from Telegram"), "the menu lost the topic");
      await page.keyboard.press("Escape");
      await control(fake, "message", { user: OWNER, text: "ECHO_ANSWER\nafter the restart", thread: topic });
      await until("its answer in the topic", () => botIn(fake, topic).some((m) => m.text === "after the restart"), 30000);
      assert((await assistants(page)).length === before && (await transcript(page, made.alpha)).some((m) => m.role === "user" && m.content.endsWith("after the restart")), "the message after the restart went elsewhere");
    });

    await run("an assistant in a Slack thread is brought to Telegram too, each chat gets its posts and names where the other's messages were written", async () => {
      slack = await startFakeSlack({ port: SLACK_PORT, bot: SLACK_BOT, app: SLACK_APP });
      await fresh("beta");
      await slackTab.connectAndBind(page, slack, SLACK_BOT, SLACK_APP);
      assert((await postTo(page, `/assistants/${made.beta}`, { form: "slack-tie" })).status < 400, "the Slack tie failed");
      const root = (await until("the Slack thread", () => slackPosts(slack).find((m) => !m.thread_ts && m.text.includes(`beta ${TAG}`)), 10000)).ts;
      const before = topicsOf(fake).length;
      await openAssistant(page, made.beta);
      await menuOf(page, made.beta);
      await chooseItem(page, "Bring to Telegram");
      const opened = await until("beta's topic", () => topicsOf(fake).slice(before).find((t) => t.name === `beta ${TAG}`), 10000);
      const menu = await menuOf(page, made.beta);
      assert(labels(menu) === "Open,Files,Rename,Share,Open Slack thread,Untie from Slack,Open in Telegram,Untie from Telegram,Delete", `the menu reads ${labels(menu)}`);
      await shot(page, "menu-both");
      await page.keyboard.press("Escape");
      await typeOnPage(page, made.beta, "ECHO_ANSWER\ntyped for both");
      await until("both chats got it", () => botIn(fake, opened.id).some((m) => m.text === "typed for both") && slackPosts(slack, root).some((m) => m.text === "typed for both"), 30000);
      await control(fake, "message", { user: OWNER, text: "MAGIC from Telegram", thread: opened.id });
      await until("Slack names Telegram", () => slackPosts(slack, root).some((m) => m.text.startsWith("Written in Telegram") && m.text.includes("MAGIC from Telegram")), 30000);
      slack.post("U0OWNER", "MAGIC from Slack", root);
      await until("Telegram names Slack", () => botIn(fake, opened.id).some((m) => m.text.startsWith("Written in Slack") && m.text.includes("MAGIC from Slack")), 30000);
      assert(!botIn(fake, opened.id).some((m) => m.text.includes("MAGIC from Telegram")) && !slackPosts(slack, root).some((m) => m.text.includes("MAGIC from Slack")), "a chat got its own message back");
      await postTo(page, slackTab.TAB, { form: "unbind" });
      await postTo(page, slackTab.TAB, { form: "remove" });
    });

    await run("Untie asks first, the topic hears one last note, the page posts there no more and a message there starts a new assistant", async () => {
      await openAssistant(page, made.alpha);
      await menuOf(page, made.alpha);
      await chooseItem(page, "Untie from Telegram");
      await page.waitForSelector(".swal2-popup .dc-ask-title", { state: "visible", timeout: 8000 });
      const asked = await dialog(page);
      assert(asked.title === `Untie "alpha ${TAG}" from Telegram?` && asked.body === "The topic gets a last note. A new message to the bot there starts a new assistant.", `the dialog reads ${JSON.stringify(asked)}`);
      await shot(page, "untie-question");
      await L.confirmSwal(page);
      await closed(page);
      const note = await until("the last note", () => botIn(fake, topic).find((m) => m.text === `This topic is no longer tied to the assistant alpha ${TAG}. A new message here starts a new assistant.`), 10000);
      assert(note.html.includes(`<b>alpha ${TAG}</b>`), `the note reads ${note.html}`);
      await marked(page, made.alpha, false);
      const menu = await menuOf(page, made.alpha);
      assert(labels(menu) === "Open,Files,Rename,Share,Bring to Telegram,Delete", `the menu reads ${labels(menu)}`);
      await page.keyboard.press("Escape");
      const count = botIn(fake, topic).length;
      const answers = async () => (await transcript(page, made.alpha)).filter((m) => m.role === "assistant" && m.content.includes("AIRPORT")).length;
      const answered = await answers();
      await typeOnPage(page, made.alpha, "MAGIC after the untie");
      assert(!(await page.$("[data-assistant-telegram]")), "the head still links Telegram");
      await until("its answer on the page", async () => (await answers()) > answered, 30000);
      await sleep(3000);
      assert(botIn(fake, topic).length === count, "the page still posts into the untied topic");
      const before = await assistants(page);
      await control(fake, "message", { user: OWNER, text: "MAGIC a new one please", thread: topic });
      made.delta = (await newAssistant(page, before)).id;
      await until("the new one answers in the topic", () => botIn(fake, topic).slice(count).some((m) => m.text === "AIRPORT"), 30000);
    });

    await run("a guest of a link sees no Telegram item and no menu", async () => {
      const res = await postTo(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `ties-${TAG}`, assistant: made.beta });
      const link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(res.status < 400 && link, `the link was not made: ${res.status}`);
      const guestCtx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
      try {
        const guest = await guestCtx.newPage();
        await guest.goto(`${BASE}${new URL(link).pathname}/assistants/${made.beta}`, { waitUntil: "domcontentloaded" });
        await guest.waitForSelector(`[data-assistant-instance="${made.beta}"]`, { timeout: 15000 });
        const seenByGuest = await guest.evaluate(() => ({
          telegram: document.querySelectorAll("[data-assistant-telegram-topic], [data-assistant-telegram-tie], [data-assistant-telegram-mark]").length,
          menu: document.querySelectorAll("[data-assistant-menu]").length,
        }));
        assert(seenByGuest.telegram === 0 && seenByGuest.menu === 0, `the guest sees ${JSON.stringify(seenByGuest)}`);
        await guest.click(`[data-assistant-instance="${made.beta}"]`, { button: "right" });
        await sleep(500);
        assert(!(await guest.$(".dc-context-menu")), "a guest's row opened a menu");
      } finally {
        await guestCtx.close();
      }
    });

    await run("the local socket brings and unties nothing", async () => {
      for (const form of ["telegram-tie", "telegram-untie"]) {
        const res = await asAssistant(made.beta, `/assistants/${made.alpha}`, { form });
        assert(res.status === 403 && res.json.error === "Only the user ties an assistant to Telegram, in the browser. Ask the user.", `${form} over the socket answered ${res.status} ${JSON.stringify(res.json)}`);
      }
      await openAssistant(page, made.alpha);
      assert(!(await page.$(`${rowSel(made.alpha)} [data-assistant-telegram-mark]`)) && (await page.$(`${rowSel(made.beta)} [data-assistant-telegram-mark]`)), "the socket changed a tie");
    });

    await run("no token in the log, the ties named by id", async () => {
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(TOKEN) && !log.includes(TOKEN.split(":")[1]) && !log.includes(SLACK_BOT) && !log.includes(SLACK_APP), "a token is in the log");
      const own = ownLog();
      assert(own.includes(`the assistant ${made.alpha} is tied to a new topic`) && own.includes(`the assistant ${made.beta} is tied to a new topic`) && own.includes(`the assistant ${made.alpha} is untied`), "the log misses a bring or the untie");
      assert(!own.includes("MAGIC from the topic") && !own.includes("typed after the bring"), "the log holds a message's text");
    });

    await run("the run's assistants, project, owner and tokens are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await L.deleteProject(page, project).catch(() => {});
      await page.goto(TAB, { waitUntil: "domcontentloaded" });
      assert((await postTo(page, TAB, { form: "unbind" })).status < 400, "the unbind failed");
      assert((await postTo(page, TAB, { form: "remove" })).status < 400, "the remove failed");
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
    });
  } finally {
    await control(fake, "state", { conflict: 0 }).catch(() => {});
    await other.close().catch(() => {});
    if (slack) await slack.close().catch(() => {});
    await fake.close();
  }
});
