const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeTelegram } = require("./fakes/telegram");
const { startFakeSlack } = require("./fakes/slack");
const slackTab = require("./slack-page");
const { logSince, until, postTo, fixCoder, assistants, transcript } = slackTab;
const tgTab = require("./telegram-page");
const { TOKEN, OWNER, ANNA, control, botIn, topicsOf } = tgTab;

// The coder of an assistant a chat bot starts (internal/chatbot coder.go,
// the Coder row of Settings › Messengers › Slack and › Telegram,
// settings_bot_coder in settings_bot_steps.gohtml), chromium, against the
// fake Slack of slack.js and the fake Telegram of telegram.js, through the
// fake claude's RESTART_CHAT: both tabs with a folded Coder row reading
// Ask every time, its select offering the coders the assistants page's New
// offers; the owner's Slack message answered in its thread with a button
// per coder and starting nothing, a later message there told to pick first;
// the owner's Telegram message opening a topic that asks with a button per
// coder, each button's data within 64 bytes, Anna's tap told only the owner
// decides; both questions standing through a restart, asked once; a tap
// starting the assistant on that coder with the waiting message as its
// first, the question then reading Runs on <coder> without buttons, a
// second tap told the question is no longer open; a colleague's click in
// Slack refused; a fixed coder starting without a question and its row
// reading the coder; a colleague's request in Slack offering Approve with
// each coder and Decline in one message, Approve with Codex starting the
// assistant on codex; Bring to Telegram of that assistant keeping its coder
// and asking nothing; the rows on a 390px phone; no token in the log, every
// tap answered; the run's assistants, owners and tokens gone at the end.
//
// The instance is the one telegram-ties.js describes, with both fake APIs,
// restartable through the fake claude, and its log mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//
// SHOTS_DIR with a mount takes the rows and the questions.

const PORT = Number(process.env.FAKE_TELEGRAM_PORT || 3198);
const SLACK_PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const SLACK_BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const SLACK_APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const SHOTS = process.env.SHOTS_DIR || "";
const SLACK_OWNER = "U0OWNER";
const SLACK_DM = `D${SLACK_OWNER}`;
const QUESTION = "Pick the coder for the new assistant.";

const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const slackPost = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);
const slackIn = (fake, root, channel = SLACK_DM) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && m.thread_ts === root);
const notes = (fake, user, text) => fake.snapshot().ephemerals.filter((e) => e.user === user && e.text === text);
const tgMessage = (fake, id) => fake.snapshot().messages.find((m) => m.chat === OWNER && m.id === id);
const keysOf = (m) => (m && m.keys ? m.keys : []);
const tgLabels = (m) => keysOf(m).flat().map((b) => b.text);
const tgDatas = (m) => keysOf(m).flat().map((b) => b.data);

// coderRow reads a tab's Coder row: its state, summary, badge, whether it
// stands open, the select's options and pick, and the hint under it.
const coderRow = (page, prefix) => page.evaluate((p) => {
  const row = document.querySelector(`[data-${p}-step="coder"]`);
  const body = row?.querySelector(".collapse");
  const select = row?.querySelector(`[data-${p}-coder]`);
  return {
    state: row?.getAttribute(`data-${p}-state`) || "",
    summary: row?.querySelector(`[data-${p}-live="summary"]`)?.textContent.trim() || "",
    badge: row?.querySelector(`[data-${p}-badge]`)?.textContent.trim() || "",
    open: !!body && body.getBoundingClientRect().height > 0 && getComputedStyle(body).display !== "none",
    options: select ? [...select.options].map((o) => `${o.value}=${o.textContent.trim()}`) : [],
    picked: select?.value ?? null,
    hint: row?.querySelector(`[data-${p}-live="coder-hint"]`)?.textContent.trim() || "",
  };
}, prefix);

async function openTab(page, tab, prefix) {
  await page.goto(tab, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector(`dc-bot-steps [data-${prefix}-status]`, { timeout: 15000 });
}

async function unfoldCoder(page, prefix) {
  const fold = page.locator(`[data-${prefix}-step="coder"] [data-${prefix}-step-fold]`);
  if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
  await page.waitForFunction((p) => {
    const body = document.querySelector(`[data-${p}-step="coder"] .collapse`);
    return body && body.classList.contains("show") && !body.classList.contains("collapsing");
  }, prefix, { timeout: 5000 });
}

async function typeOnPage(p, id, text) {
  await p.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
  await p.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
  await p.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 });
  await p.fill("[data-assistant-input]", text);
  await p.click("[data-assistant-send]");
}

L.runFeature("chat-coder", async ({ page, run, mobilePage }) => {
  const tg = await startFakeTelegram({ port: PORT, token: TOKEN });
  const slack = await startFakeSlack({ port: SLACK_PORT, bot: SLACK_BOT, app: SLACK_APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const shot = async (p, name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `chat-coder-${name}.png`) }); };
  const made = async (before) => (await assistants(page)).filter((a) => !before.has(a.id) && !theirs.has(a.id));
  const tgTap = async (user, m, data) => {
    const out = await control(tg, "click", { user, chat: OWNER, message: m.id, data });
    assert(out.id, `the tap on ${data}: ${JSON.stringify(out)}`);
    return until(`the answer to the tap on ${data}`, () => { const c = tg.snapshot().clicks.find((x) => x.id === out.id); return c && c.answered && c; }, 15000);
  };
  const slackClick = (user, ts, action, shown) => {
    const out = slack.click(user, ts, action, undefined, shown);
    assert(!out.error, `the click on ${action}: ${out.error}`);
  };
  let coders = [];
  let seed = "";
  let slackRoot = "";
  let slackAsk = null;
  let topic = 0;
  let tgAsk = null;
  let tgRef = 0;

  try {
    await run("both tabs stand with a folded Coder row on Ask every time that offers the coders of New", async () => {
      await page.goto(tgTab.TAB, { waitUntil: "domcontentloaded" });
      await postTo(page, tgTab.TAB, { form: "unbind" });
      await postTo(page, tgTab.TAB, { form: "remove" });
      await control(tg, "reset");
      await tgTab.saveToken(page, TOKEN);
      await tgTab.bind(page, tg);
      await fixCoder(page, tgTab.TAB, "");
      await slackTab.connectAndBind(page, slack, SLACK_BOT, SLACK_APP);
      await fixCoder(page, slackTab.TAB, "");
      seed = JSON.parse((await postTo(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${seed}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
      const offered = await page.$$eval('form[id^="assistant-ctx-new-"] input[name="coder"]', (els) => els.map((el) => el.value));
      assert(offered.length >= 2 && offered.includes("claude") && offered.includes("codex") && offered.includes("copilot"), `New offers ${offered}`);
      for (const [tab, prefix] of [[slackTab.TAB, "slack"], [tgTab.TAB, "telegram"]]) {
        await openTab(page, tab, prefix);
        const row = await coderRow(page, prefix);
        assert(row.state === "optional" && row.summary === "Ask every time" && row.badge === "Optional" && !row.open, `the ${prefix} row reads ${JSON.stringify(row)}`);
        await unfoldCoder(page, prefix);
        const open = await coderRow(page, prefix);
        assert(open.options[0] === "=Ask every time" && JSON.stringify(open.options.slice(1).map((o) => o.split("=")[0])) === JSON.stringify(offered) && open.picked === "", `the ${prefix} select offers ${JSON.stringify(open)}`);
        assert(open.hint === "The bot asks for the coder of each new assistant, with a button per coder.", `the ${prefix} hint reads ${open.hint}`);
        coders = open.options.slice(1).map((o) => { const [id, name] = o.split("="); return { id, name }; });
        await shot(page, `${prefix}-desktop`);
      }
    });

    await run("the owner's Slack message waits in its thread for a click on a coder, a later message there is told to pick first", async () => {
      const before = new Set((await assistants(page)).map((a) => a.id));
      slackRoot = slack.post(SLACK_OWNER, "fix the build").ts;
      slackAsk = await until("the question in the thread", () => slackIn(slack, slackRoot).find((m) => blocks(m).includes("coder-start-")), 20000);
      for (const c of coders) assert(blocks(slackAsk).includes(`"action_id":"coder-start-${c.id}"`) && blocks(slackAsk).includes(`"text":"${c.name}"`), `the question lacks ${c.name}: ${blocks(slackAsk)}`);
      assert(slackAsk.text === QUESTION, `the question reads ${slackAsk.text}`);
      slack.post(SLACK_OWNER, "and the tests", slackRoot);
      await until("the later message told", () => slackIn(slack, slackRoot).some((m) => m.text === "Pick the coder above first, then send this message again."), 15000);
      await sleep(1500);
      assert((await made(before)).length === 0, "a Slack message started an assistant before a coder was picked");
    });

    await run("the owner's Telegram message opens a topic that asks with a button per coder within 64 bytes, Anna's tap decides nothing", async () => {
      const before = new Set((await assistants(page)).map((a) => a.id));
      const topics = topicsOf(tg).length;
      tgRef = (await control(tg, "message", { user: OWNER, text: "Fix the flaky test" })).message_id;
      tgAsk = await until("the question in a new topic", () => tg.snapshot().messages.find((m) => m.from === "bot" && m.chat === OWNER && tgDatas(m).some((d) => d.startsWith("coder-start-"))), 20000);
      topic = tgAsk.thread;
      assert(topicsOf(tg).length === topics + 1 && topic > 0 && topicsOf(tg).some((t) => t.id === topic && t.name === "Fix the flaky test"), `the topics are ${JSON.stringify(topicsOf(tg))}`);
      assert(tgAsk.html === `<b>${QUESTION}</b>` && JSON.stringify(tgLabels(tgAsk)) === JSON.stringify(coders.map((c) => c.name)), `the question reads ${tgAsk.html} with ${tgLabels(tgAsk)}`);
      for (const d of tgDatas(tgAsk)) assert(Buffer.byteLength(d) <= 64 && d.endsWith(` ${tgRef}`), `a button carries ${d}`);
      const anna = await tgTap(ANNA, tgAsk, `coder-start-codex ${tgRef}`);
      assert(anna.text === "Only the owner of this bot can decide.", `Anna was told ${anna.text}`);
      await control(tg, "message", { user: OWNER, text: "and the other one", thread: topic });
      await until("the later message told", () => botIn(tg, topic).some((m) => m.text === "Pick the coder above first, then send this message again."), 15000);
      await sleep(1500);
      assert((await made(before)).length === 0, "a Telegram message started an assistant before a coder was picked");
    });

    await run("both questions wait through a restart and are asked once", async () => {
      const before = new Set((await assistants(page)).map((a) => a.id));
      await typeOnPage(page, seed, "RESTART_CHAT");
      await until("the answer after the restart", async () => { try { return (await transcript(page, seed)).some((m) => m.role === "assistant" && m.content.includes("and after it")); } catch { return false; } }, 90000);
      await until("both bots back", async () => {
        try {
          await openTab(page, slackTab.TAB, "slack");
          const s = await slackTab.status(page);
          await openTab(page, tgTab.TAB, "telegram");
          const t = await tgTab.status(page);
          return s.state === "connected" && t.state === "connected";
        } catch { return false; }
      }, 40000);
      await sleep(2000);
      assert(slackIn(slack, slackRoot).filter((m) => m.text === QUESTION).length === 1, "the Slack question was asked again");
      assert(botIn(tg, topic).filter((m) => tgDatas(m).length && m.html === `<b>${QUESTION}</b>`).length === 1, "the Telegram question was asked again");
      assert((await made(before)).length === 0, "the restart started an assistant");
    });

    await run("a tap starts the assistant on its coder with the waiting message, a second tap and a colleague's click start nothing", async () => {
      const before = new Set((await assistants(page)).map((a) => a.id));
      await tgTap(OWNER, tgAsk, `coder-start-codex ${tgRef}`);
      const tgMade = await until("the Telegram assistant", async () => (await made(before))[0], 20000);
      assert(tgMade.coderId === "codex", `it runs on ${tgMade.coderId}`);
      const first = (await transcript(page, tgMade.id)).find((m) => m.role === "user");
      assert(first && first.content === "Fix the flaky test", `its first message is ${JSON.stringify(first)}`);
      await until("the question closed", () => { const m = tgMessage(tg, tgAsk.id); return m.html.includes("Runs on Codex.") && keysOf(m).length === 0; }, 15000);
      const again = await tgTap(OWNER, tgAsk, `coder-start-claude ${tgRef}`);
      assert(again.text === "This question is no longer open.", `the second tap was told ${again.text}`);
      await control(tg, "message", { user: OWNER, text: "go on", thread: topic });
      await until("the topic goes to its assistant", async () => (await transcript(page, tgMade.id)).some((m) => m.role === "user" && m.content === "go on"), 20000);

      const stale = JSON.parse(JSON.stringify(slackAsk.blocks));
      slackClick("U0ANNA", slackAsk.ts, "coder-start-copilot");
      await until("Anna told", () => notes(slack, "U0ANNA", "Only <@U0OWNER> can decide.").length === 1, 15000);
      slackClick(SLACK_OWNER, slackAsk.ts, "coder-start-copilot");
      const slackMade = await until("the Slack assistant", async () => (await made(before)).find((a) => a.id !== tgMade.id), 20000);
      assert(slackMade.coderId === "copilot", `it runs on ${slackMade.coderId}`);
      const said = (await transcript(page, slackMade.id)).find((m) => m.role === "user");
      assert(said && said.content === "fix the build", `its first message is ${JSON.stringify(said)}`);
      await until("the Slack question closed", () => { const b = blocks(slackPost(slack, slackAsk.ts)); return b.includes("Runs on Copilot.") && !b.includes("coder-start-"); }, 15000);
      slackClick(SLACK_OWNER, slackAsk.ts, "coder-start-claude", stale);
      await until("the second click told", () => notes(slack, SLACK_OWNER, "This question is no longer open.").length === 1, 15000);
      await sleep(1000);
      assert((await made(before)).length === 2, "a second tap started another assistant");
    });

    await run("a fixed coder asks nothing and its row reads it", async () => {
      await fixCoder(page, tgTab.TAB, "copilot");
      await openTab(page, tgTab.TAB, "telegram");
      const row = await coderRow(page, "telegram");
      assert(row.state === "done" && row.summary === "Copilot" && !row.open && row.picked === "copilot" && row.hint === "New assistants run on Copilot.", `the row reads ${JSON.stringify(row)}`);
      const before = new Set((await assistants(page)).map((a) => a.id));
      const topics = topicsOf(tg).length;
      await control(tg, "message", { user: OWNER, text: "on the fixed one" });
      const fixed = await until("the assistant", async () => (await made(before))[0], 20000);
      assert(fixed.coderId === "copilot" && topicsOf(tg).length === topics + 1, `it runs on ${fixed.coderId}`);
      const t = topicsOf(tg)[topicsOf(tg).length - 1].id;
      await sleep(1000);
      assert(!botIn(tg, t).some((m) => tgDatas(m).length), "a fixed coder asked");
      await fixCoder(page, tgTab.TAB, "");
    });

    let approved = null;
    await run("a colleague's request in Slack offers Approve with each coder, Approve with Codex starts it on codex", async () => {
      const before = new Set((await assistants(page)).map((a) => a.id));
      slack.post("U0ANNA", "@eax-cockpit run the tests", undefined, { channel: "C0GENERAL" });
      const ask = await until("the owner asked", () => slack.snapshot().messages.find((m) => m.user === "U0BOT" && m.channel === SLACK_DM && blocks(m).includes("request-approve-codex")), 20000);
      for (const c of coders) assert(blocks(ask).includes(`"text":"Approve with ${c.name}"`) && blocks(ask).includes(`"action_id":"request-approve-${c.id}"`), `the request lacks ${c.name}`);
      assert(blocks(ask).includes('"action_id":"request-decline"') && !blocks(ask).includes('"action_id":"request-approve"'), `the request reads ${blocks(ask)}`);
      slackClick(SLACK_OWNER, ask.ts, "request-approve-codex");
      approved = await until("the approved assistant", async () => (await made(before))[0], 20000);
      assert(approved.coderId === "codex", `it runs on ${approved.coderId}`);
      await until("the request reads its coder", () => blocks(slackPost(slack, ask.ts)).includes("Approved by Markus, sent to a new assistant on Codex."), 15000);
    });

    await run("Bring to Telegram keeps the assistant's coder and asks nothing", async () => {
      const topics = topicsOf(tg).length;
      assert((await postTo(page, `/assistants/${approved.id}`, { form: "telegram-tie" })).status < 400, "the bring failed");
      const t = await until("its topic", () => topicsOf(tg).length === topics + 1 && topicsOf(tg)[topics].id, 15000);
      await control(tg, "message", { user: OWNER, text: "hello there", thread: t });
      await until("the brought assistant", async () => (await transcript(page, approved.id)).some((m) => m.role === "user" && m.content === "hello there"), 20000);
      assert(!botIn(tg, t).some((m) => tgDatas(m).length), "Bring asked for a coder");
      assert((await assistants(page)).find((a) => a.id === approved.id).coderId === "codex", "Bring changed the coder");
    });

    await run("the Coder rows on a 390px phone", async () => {
      const mp = await mobilePage();
      for (const [tab, prefix] of [[slackTab.TAB, "slack"], [tgTab.TAB, "telegram"]]) {
        await openTab(mp, tab, prefix);
        await unfoldCoder(mp, prefix);
        await mp.locator(`[data-${prefix}-step="coder"]`).scrollIntoViewIfNeeded();
        const box = await mp.evaluate((p) => {
          const r = document.querySelector(`[data-${p}-step="coder"] [data-${p}-coder]`).getBoundingClientRect();
          const b = document.querySelector(`[data-${p}-coder-form] button[type="submit"]`).getBoundingClientRect();
          return { width: document.documentElement.scrollWidth, select: r.width, right: b.right };
        }, prefix);
        assert(box.width <= 390 && box.right <= 390 && box.select > 150, `the ${prefix} row on a phone reads ${JSON.stringify(box)}`);
        await shot(mp, `${prefix}-phone`);
      }
    });

    await run("no token in the log and every tap answered", async () => {
      assert(tg.snapshot().clicks.every((c) => c.answered), "a tap waits for its answer");
      const log = ownLog();
      assert(!log.includes(TOKEN) && !log.includes(SLACK_BOT) && !log.includes(SLACK_APP) && !log.includes("AAHfake"), "a token is in the log");
      assert(log.includes("waits for a member to pick its coder") && !log.includes("fix the build") && !log.includes("Fix the flaky test"), "the log misses the wait or holds a message's text");
    });

    await run("the run's assistants, owners and tokens are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      for (const tab of [tgTab.TAB, slackTab.TAB]) {
        await page.goto(tab, { waitUntil: "domcontentloaded" });
        assert((await postTo(page, tab, { form: "unbind" })).status < 400, "the unbind failed");
        assert((await postTo(page, tab, { form: "remove" })).status < 400, "the remove failed");
      }
      const left = (await assistants(page)).filter((a) => !theirs.has(a.id));
      assert(left.length === 0, `${left.length} assistants of the run are left`);
    });
  } finally {
    await slack.close().catch(() => {});
    await tg.close();
  }
});
