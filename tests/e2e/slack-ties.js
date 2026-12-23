const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, saveTokens, status, connectAndBind, assistants, transcript, newAssistant } = require("./slack-page");

// Slack in an assistant's menu (step 6 of internal/slack, ties.go, the
// slack-tie and slack-untie forms of POST /assistants/:id, botItems of
// @dc/assistant-actions), chromium, against the fake Slack of slack.js
// (its owner's direct message, #general, #random the bot is not in, its
// Copy link shapes), through the fake claude's MAGIC, ECHO_ANSWER,
// SHOW_PROMPT and RESTART_CHAT: the row's menu with no Slack item while
// Slack is not set up; Slack has no owner and Slack is not connected
// disabled in a menu that stood open before, without a reload; Tie to
// Slack with no link opening a thread in the owner's direct message that
// names the assistant with a link to its page, the row marked live and
// nothing from before replayed; the tied menu opening the thread and
// offering Untie, in the list and in the editor's assistant picker; a
// message typed on the page and its answer landing in that thread, the
// owner's reply there reaching the assistant; the Slack and the share mark
// side by side while a shared link opens it; a link of another workspace,
// of #random and no link at all refused at the field, the dialog keeping
// the text; a pasted link of a reply in #general tying its thread, the
// first mention reading the thread before the tie as material; a thread
// with an assistant moving only after a question that names it, Cancel
// moving nothing, the one it leaves untied and its questions closed, the
// mention after it reaching the new one; a pasted link of a thread in the
// owner's direct message and of one in a group DM with the bot tying it,
// the first message there reaching the tied assistant with the thread
// before the tie as material; Untie asking first, the thread
// hearing one last note, the page no longer posting there and a reply
// starting a new assistant; no Slack item for a guest of a link; the local
// socket tying and untying nothing; a restart keeping the tie; no token in
// the log; the run's assistants, project, owner and tokens gone at the end.
//
// The instance is the one slack.js describes, with its local API socket
// mounted like slack-team.js's:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/api:/apisock -e APISOCK=/apisock/s

const PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const SHOTS = process.env.SHOTS_DIR || "";
const OWNER = "U0OWNER";
const DM = `D${OWNER}`;
const GENERAL = "C0GENERAL";
const GROUP = "G0TEAM";
const TAG = `st${Date.now().toString(36)}`;

const posts = (fake, channel, root) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && (!root || m.thread_ts === root));
const message = (fake, ts) => fake.snapshot().messages.find((m) => m.ts === ts);
const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const fileText = async (fake, id) => (await fetch(`${fake.base}/control/file/${id}`)).text();
const setState = (fake, values) => fetch(`${fake.base}/control/state`, { method: "POST", body: JSON.stringify(values) });
const linkOf = (fake, channel, ts, thread) => `${fake.base}/archives/${channel}/p${ts.replace(".", "")}${thread ? `?thread_ts=${thread}&cid=${channel}` : ""}`;

async function promptIn(fake, channel, root, seen) {
  const file = await until("the prompt in the thread", () => posts(fake, channel, root).flatMap((m) => m.files || []).find((f) => f.name === "prompt.txt" && !seen.has(f.id)), 40000);
  seen.add(file.id);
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

const rowSel = (id) => `dc-assistant-list[history] [data-assistant-instance="${id}"]`;
const readMenu = (p) => p.$$eval(".dc-context-menu .dropdown-item", (els) => els.map((el) => ({
  label: (el.querySelector(".dc-menu-label-head") || el).textContent.trim(),
  icon: el.querySelector("i")?.className || "",
  disabled: !!el.disabled,
  href: el.getAttribute("href") || "",
  target: el.getAttribute("target") || "",
})));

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
  input: document.querySelector(".swal2-popup .swal2-input")?.value ?? null,
  refused: (() => { const v = document.querySelector(".swal2-validation-message"); return v && getComputedStyle(v).display !== "none" ? v.textContent.trim() : ""; })(),
}));

async function tieDialog(p, id, link) {
  await menuOf(p, id);
  await chooseItem(p, "Tie to Slack");
  await p.waitForSelector(".swal2-popup .swal2-input", { state: "visible", timeout: 8000 });
  await p.fill(".swal2-popup .swal2-input", link);
  await p.click(".swal2-confirm");
}

const closed = (p) => p.waitForSelector(".swal2-popup", { state: "detached", timeout: 10000 });
const marked = (p, id, on) => p.waitForFunction(([s, want]) => !!document.querySelector(`${s} [data-assistant-slack-mark]`) === want, [rowSel(id), on], { timeout: 15000 });

L.runFeature("slack-ties", async ({ page, run, browser }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const project = `zz${TAG}`;
  const seen = new Set();
  const made = {};
  let dmRoot = "";
  let dmLink = "";
  let threadRoot = "";
  let threadLink = "";
  const shot = async (p, name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `sl-s6-runner-${name}.png`), fullPage: false }); };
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
    await run("without Slack set up the menu offers nothing of it", async () => {
      await fresh("alpha");
      await typeOnPage(page, made.alpha, "MAGIC before the tie");
      await until("the answer before the tie", async () => (await transcript(page, made.alpha)).some((m) => m.role === "assistant" && m.content.includes("AIRPORT")), 30000);
      await L.login(side);
      await openAssistant(side, made.alpha);
      const labels = (await menuOf(side, made.alpha)).map((i) => i.label);
      assert(JSON.stringify(labels) === JSON.stringify(["Open", "Files", "Rename", "Share", "Delete"]), `the menu reads ${labels}`);
    });

    await run("a menu standing open says Slack has no owner, then Slack is not connected, without a reload", async () => {
      await saveTokens(page, BOT, APP);
      await until("connected", async () => (await status(page)).state === "connected", 20000);
      const unbound = await until("the reason in the menu", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Slack has no owner") && m; }, 15000);
      const item = unbound.find((i) => i.label === "Slack has no owner");
      assert(item.disabled && item.icon.includes("ti-brand-slack") && unbound.map((i) => i.label).join(",") === "Open,Files,Rename,Share,Slack has no owner,Delete", `the menu reads ${JSON.stringify(unbound)}`);
      await shot(side, "menu-no-owner");
      await setState(fake, { badApp: true });
      await saveTokens(page, "", "");
      await until("stopped", async () => ["stopped", "waiting"].includes((await status(page)).state), 20000);
      const down = await until("the reason in the menu", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Slack is not connected") && m; }, 15000);
      assert(down.find((i) => i.label === "Slack is not connected").disabled, "the item is not disabled");
      await setState(fake, { badApp: false });
      await connectAndBind(page, fake, BOT, APP);
      const ready = await until("Tie to Slack offered", async () => { const m = await menuOf(side, made.alpha); return m.find((i) => i.label === "Tie to Slack") && m; }, 15000);
      const tie = ready.find((i) => i.label === "Tie to Slack");
      assert(!tie.disabled && tie.icon.includes("ti-brand-slack") && !tie.href, `Tie to Slack reads ${JSON.stringify(tie)}`);
      await side.keyboard.press("Escape");
    });

    await run("Tie to Slack without a link opens a thread in the owner's direct message naming the assistant with a link to its page, nothing from before follows", async () => {
      const before = posts(fake, DM).length;
      await openAssistant(page, made.alpha);
      await menuOf(page, made.alpha);
      await chooseItem(page, "Tie to Slack");
      await page.waitForSelector(".swal2-popup .swal2-input", { state: "visible", timeout: 8000 });
      const asked = await dialog(page);
      assert(asked.title === `Tie "alpha ${TAG}" to Slack` && asked.body === "Paste the link of a Slack message or thread. Left empty, the bot starts a new thread in your direct message with it." && asked.input === "", `the dialog reads ${JSON.stringify(asked)}`);
      await shot(page, "tie-dialog");
      await page.click(".swal2-confirm");
      await closed(page);
      const first = await until("the first message", () => posts(fake, DM).slice(before).find((m) => !m.thread_ts), 10000);
      const page_ = `${BASE}/assistants/${made.alpha}`;
      assert(first.text === `This thread is tied to the assistant <${page_}|alpha ${TAG}>. A reply here goes to it, and it posts here.`, `the first message reads ${first.text}`);
      dmRoot = first.ts;
      dmLink = linkOf(fake, DM, dmRoot);
      await marked(page, made.alpha, true);
      await marked(side, made.alpha, true);
      await sleep(2500);
      const later = posts(fake, DM).slice(before);
      assert(later.length === 1 && !later.some((m) => m.text.includes("AIRPORT") || m.text.includes("MAGIC before the tie")), `the thread got ${JSON.stringify(later.map((m) => m.text))}`);
    });

    await run("the menu of the tied assistant opens its thread and offers Untie, in the list and in the editor's picker", async () => {
      const menu = await menuOf(page, made.alpha);
      assert(menu.map((i) => i.label).join(",") === "Open,Files,Rename,Share,Open Slack thread,Untie from Slack,Delete", `the menu reads ${menu.map((i) => i.label)}`);
      const open = menu.find((i) => i.label === "Open Slack thread");
      const untie = menu.find((i) => i.label === "Untie from Slack");
      assert(open.href === dmLink && open.target === "_blank" && open.icon.includes("ti-brand-slack") && untie.icon.includes("ti-unlink") && !untie.disabled, `the items read ${JSON.stringify([open, untie])}`);
      await shot(page, "menu-tied");
      const [view] = await Promise.all([page.waitForEvent("popup"), chooseItem(page, "Open Slack thread")]);
      await view.waitForSelector(`[data-ts="${dmRoot}"]`, { timeout: 10000 });
      await view.close();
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
      const labels = editorMenu.map((i) => i.label).join(",");
      assert(labels === "Open,Open assistant page,Rename,Share,Open Slack thread,Untie from Slack,Delete" && editorMenu.find((i) => i.label === "Open Slack thread").href === dmLink, `the editor's menu reads ${labels}`);
      await page.keyboard.press("Escape");
    });

    await run("a message typed on the page and its answer land in the new thread, the owner's reply there reaches the assistant", async () => {
      await typeOnPage(page, made.alpha, "ECHO_ANSWER\ntyped after the tie");
      await until("the typed message and its answer", () => {
        const p = posts(fake, DM, dmRoot);
        return p.some((m) => m.text.startsWith("Written in the cockpit")) && p.some((m) => m.text === "typed after the tie");
      }, 30000);
      fake.post(OWNER, "MAGIC from the thread", dmRoot);
      await until("the reply in the assistant", async () => (await transcript(page, made.alpha)).some((m) => m.role === "user" && m.content === "MAGIC from the thread"), 20000);
      await until("its answer in the thread", () => posts(fake, DM, dmRoot).some((m) => m.text === "AIRPORT"), 30000);
    });

    await run("a tied assistant on a shared link shows both marks side by side, alike in size, on a desktop and a phone, the share mark alone goes with the link", async () => {
      const marks = (p) => p.evaluate((sel) => {
        const read = (el) => { const r = el?.getBoundingClientRect(); return r?.width ? { x: r.x, y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), r: r.right } : null; };
        const seen = (s) => [...document.querySelectorAll(s)].find((el) => el.getClientRects().length);
        const line = seen(`${sel} [data-assistant-share-mark]`)?.parentElement;
        return { row: [seen(`${sel} [data-assistant-slack-mark]`), line?.querySelector("[data-assistant-share-mark]")].map(read), text: line?.textContent.trim() || "", head: [seen(".dc-work-head [data-assistant-slack]"), seen(".dc-work-head [data-assistant-share]")].map(read), edge: seen(".dc-work-head")?.lastElementChild.getBoundingClientRect().right, wide: innerWidth, over: document.documentElement.scrollWidth > innerWidth };
      }, rowSel(made.alpha));
      await openAssistant(page, made.alpha);
      const phone = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
      const mp = await phone.newPage();
      L.wirePage(mp, { consoleErrors: [], pageErrors: [], cdnNoise: [] });
      await L.login(mp);
      await openAssistant(mp, made.alpha);
      await mp.tap('.dc-tabbar [data-ctx-area="assistants"]');
      await mp.waitForSelector(`dc-ctx-sheet ${rowSel(made.alpha)}`, { state: "visible", timeout: 10000 });
      const res = await postTo(page, "/settings/sharing/new?modal=1", { name: `both ${TAG}`, amount: "10", unit: "minutes", assistant: made.alpha });
      assert(res.status < 400, `the link answered ${res.status}`);
      for (const [where, p] of [["desktop", page], ["phone", mp]]) {
        const got = await until(`both marks on the ${where}`, async () => { const m = await marks(p); return [...m.row, ...m.head].every(Boolean) && m; }, 10000);
        for (const [a, b] of [got.row, got.head]) assert(a.y === b.y && a.w === b.w && a.h === b.h && b.x >= a.r && b.x - a.r < 12, `the marks on the ${where} stand apart or differ: ${JSON.stringify(got)}`);
        assert(got.text.startsWith("Claude ·") && got.edge <= got.wide && !got.over, `the ${where} runs over: ${JSON.stringify(got)}`);
        await shot(p, `both-marks-${where}`);
      }
      const id = await page.evaluate(async (n) => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].find((el) => el.textContent.includes(n)).dataset.shareRow, `both ${TAG}`);
      await postTo(page, `/settings/sharing/${id}`, { form: "revoke" });
      await until("the share mark leaving", async () => { const m = await marks(mp); return !m.row[1] && !m.head[1] && m.head[0]; }, 10000);
      await phone.close();
    });

    await run("a link of another workspace, of a channel without the bot and no link at all are refused at the field, the dialog keeps the text", async () => {
      await fresh("beta");
      await openAssistant(page, made.beta);
      const outside = fake.post("U0ANNA", "a channel without the bot", undefined, { channel: "C0RANDOM" });
      for (const [link, why] of [
        ["https://other.slack.com/archives/C0GENERAL/p1700000000000100", "That link is from another Slack workspace."],
        [linkOf(fake, "C0RANDOM", outside.ts), "The bot is not a member of that conversation."],
        ["the plan in #general", "Paste the link of a Slack message or thread."],
      ]) {
        await tieDialog(page, made.beta, link);
        const said = await until("the refusal", async () => { const d = await dialog(page); return d.refused && d; }, 10000);
        assert(said.refused === why && said.input === link, `${link} reads ${JSON.stringify(said)}`);
        if (why.startsWith("The bot")) await shot(page, "tie-refused");
        await page.click(".swal2-cancel");
        await closed(page);
      }
      assert(!(await page.$(`${rowSel(made.beta)} [data-assistant-slack-mark]`)), "a refused link tied the assistant");
    });

    await run("a pasted link of a reply in #general ties its thread, the first mention reads the thread before the tie", async () => {
      const top = fake.post("U0ANNA", "the plan for the release", undefined, { channel: GENERAL });
      const reply = fake.post("U0BEN", "I agree, ship it on friday", top.ts, { channel: GENERAL });
      threadRoot = top.ts;
      threadLink = linkOf(fake, GENERAL, threadRoot);
      await tieDialog(page, made.beta, linkOf(fake, GENERAL, reply.ts, top.ts));
      await closed(page);
      await until("the tie named in the thread", () => posts(fake, GENERAL, threadRoot).some((m) => m.text === `This thread is now tied to the assistant *beta ${TAG}*.`), 10000);
      await marked(page, made.beta, true);
      fake.post(OWNER, "@eax-cockpit SHOW_PROMPT do it like above", threadRoot, { channel: GENERAL });
      const prompt = await promptIn(fake, GENERAL, threadRoot, seen);
      for (const want of [", \"Anna\":\n    the plan for the release\n", ", \"Ben\":\n    I agree, ship it on friday\n"]) assert(prompt.includes(want), `the prompt lacks ${JSON.stringify(want)}: ${prompt}`);
      assert(prompt.endsWith("From Slack, #general, by \"Markus\", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\nSHOW_PROMPT do it like above"), `the prompt ends ${JSON.stringify(prompt.slice(-160))}`);
    });

    await run("a thread with an assistant moves only after a question naming it, the one it leaves is untied and its questions close", async () => {
      await typeOnPage(page, made.beta, ["ECHO_ANSWER", "```ask", "Ship it?", "- Yes", "- No", "```", ""].join("\n"));
      const ask = await until("beta's questions in the thread", () => posts(fake, GENERAL, threadRoot).find((m) => blocks(m).includes("ask-send")), 30000);
      await fresh("gamma");
      await openAssistant(page, made.gamma);
      await tieDialog(page, made.gamma, threadLink);
      await page.waitForFunction(() => document.querySelector(".swal2-popup .dc-ask-title")?.textContent.startsWith("Move this thread"), null, { timeout: 10000 });
      const question = await dialog(page);
      assert(question.title === `Move this thread to "gamma ${TAG}"?` && question.body === `It is tied to "beta ${TAG}" now. That assistant gets untied.`, `the question reads ${JSON.stringify(question)}`);
      await shot(page, "move-question");
      await page.click(".swal2-cancel");
      await closed(page);
      await sleep(1500);
      assert(!(await page.$(`${rowSel(made.gamma)} [data-assistant-slack-mark]`)) && (await page.$(`${rowSel(made.beta)} [data-assistant-slack-mark]`)), "Cancel moved the thread");
      await tieDialog(page, made.gamma, threadLink);
      await page.waitForFunction(() => document.querySelector(".swal2-popup .dc-ask-title")?.textContent.startsWith("Move this thread"), null, { timeout: 10000 });
      await L.confirmSwal(page);
      await closed(page);
      await until("the move named in the thread", () => posts(fake, GENERAL, threadRoot).some((m) => m.text === `This thread is now tied to the assistant *gamma ${TAG}*, no longer to *beta ${TAG}*.`), 10000);
      await marked(page, made.gamma, true);
      await marked(page, made.beta, false);
      await until("beta's questions closed", () => blocks(message(fake, ask.ts)).includes("Not answered.") && !blocks(message(fake, ask.ts)).includes("ask-send"), 15000);
      const count = posts(fake, GENERAL, threadRoot).length;
      await typeOnPage(page, made.beta, "MAGIC beta after the move");
      await until("beta's answer", async () => (await transcript(page, made.beta)).filter((m) => m.role === "assistant" && m.content.includes("AIRPORT")).length >= 1, 30000);
      fake.post(OWNER, "@eax-cockpit SHOW_PROMPT and now you", threadRoot, { channel: GENERAL });
      const prompt = await promptIn(fake, GENERAL, threadRoot, seen);
      assert((await transcript(page, made.gamma)).some((m) => m.role === "user" && m.content === "SHOW_PROMPT and now you"), "the mention did not reach gamma");
      assert(prompt.includes("the plan for the release") && prompt.includes("do it like above"), `gamma did not read the thread before its tie: ${prompt}`);
      assert(!posts(fake, GENERAL, threadRoot).slice(count).some((m) => m.text.includes("MAGIC beta after the move")), "beta still posts into the thread it left");
    });

    await run("a pasted link of a thread in the owner's direct message ties it, the first reply there reads the thread before the tie", async () => {
      const before = await assistants(page);
      const start = fake.post(OWNER, "ECHO_ANSWER\nthe plan before the tie");
      const earlier = await newAssistant(page, before);
      await until("its answer", () => posts(fake, DM, start.ts).some((m) => m.text === "the plan before the tie"), 30000);
      assert((await postTo(page, `/assistants/${earlier.id}`, { form: "delete" })).status < 400, "the delete failed");
      await fresh("zeta");
      await openAssistant(page, made.zeta);
      await tieDialog(page, made.zeta, linkOf(fake, DM, start.ts));
      await closed(page);
      await until("the tie named in the thread", () => posts(fake, DM, start.ts).some((m) => m.text === `This thread is now tied to the assistant *zeta ${TAG}*.`), 10000);
      await marked(page, made.zeta, true);
      const count = (await assistants(page)).length;
      fake.post(OWNER, "SHOW_PROMPT go on from here", start.ts);
      const prompt = await promptIn(fake, DM, start.ts, seen);
      for (const want of ["This message of the user comes from a Slack thread.", "\"Markus\" (the user):\n    ECHO_ANSWER\n    the plan before the tie\n", "\"eax-cockpit\" (a bot):\n    the plan before the tie\n"]) assert(prompt.includes(want), `the prompt lacks ${JSON.stringify(want)}: ${prompt}`);
      assert(prompt.endsWith("From Slack, a direct message, by \"Markus\", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\nSHOW_PROMPT go on from here"), `the prompt ends ${JSON.stringify(prompt.slice(-160))}`);
      assert((await transcript(page, made.zeta)).some((m) => m.role === "user" && m.content === "SHOW_PROMPT go on from here") && (await assistants(page)).length === count, "the reply did not reach zeta alone");
    });

    await run("a pasted link of a thread in a group DM with the bot ties it, the first mention there reads the thread before the tie", async () => {
      const before = await assistants(page);
      const top = fake.post("U0ANNA", "the group DM plan: rename the settings", undefined, { channel: GROUP });
      fake.post(OWNER, "agreed, without a mention", top.ts, { channel: GROUP });
      const reply = fake.post("U0ANNA", "then the docs follow", top.ts, { channel: GROUP });
      await sleep(2000);
      assert((await assistants(page)).length === before.length && posts(fake, GROUP, top.ts).length === 0, "talk without a mention started something");
      await fresh("eta");
      await openAssistant(page, made.eta);
      await tieDialog(page, made.eta, linkOf(fake, GROUP, reply.ts, top.ts));
      await closed(page);
      await until("the tie named in the thread", () => posts(fake, GROUP, top.ts).some((m) => m.text === `This thread is now tied to the assistant *eta ${TAG}*.`), 10000);
      await marked(page, made.eta, true);
      const count = (await assistants(page)).length;
      fake.post(OWNER, "@eax-cockpit SHOW_PROMPT do the group plan", top.ts, { channel: GROUP });
      const prompt = await promptIn(fake, GROUP, top.ts, seen);
      for (const want of [", \"Anna\":\n    the group DM plan: rename the settings\n", "\"Markus\" (the user):\n    agreed, without a mention\n", ", \"Anna\":\n    then the docs follow\n"]) assert(prompt.includes(want), `the prompt lacks ${JSON.stringify(want)}: ${prompt}`);
      assert(prompt.endsWith("From Slack, a group DM, by \"Markus\", who speaks as the user. You are part of that conversation: your answer is posted there as it stands.\n\nSHOW_PROMPT do the group plan"), `the prompt ends ${JSON.stringify(prompt.slice(-160))}`);
      assert((await transcript(page, made.eta)).some((m) => m.role === "user" && m.content === "SHOW_PROMPT do the group plan") && (await assistants(page)).length === count, "the mention did not reach eta alone");
    });

    await run("Untie asks first, the thread hears one last note, the page posts there no more and a reply starts a new assistant", async () => {
      await openAssistant(page, made.alpha);
      await menuOf(page, made.alpha);
      await chooseItem(page, "Untie from Slack");
      await page.waitForSelector(".swal2-popup .dc-ask-title", { state: "visible", timeout: 8000 });
      const asked = await dialog(page);
      assert(asked.title === `Untie "alpha ${TAG}" from Slack?` && asked.body === "The thread gets a last note. A new message to the bot there starts a new assistant.", `the dialog reads ${JSON.stringify(asked)}`);
      await shot(page, "untie-question");
      await L.confirmSwal(page);
      await closed(page);
      await until("the last note", () => posts(fake, DM, dmRoot).some((m) => m.text === `This thread is no longer tied to the assistant *alpha ${TAG}*. A new message to the bot here starts a new assistant.`), 10000);
      await marked(page, made.alpha, false);
      const menu = await menuOf(page, made.alpha);
      assert(menu.map((i) => i.label).join(",") === "Open,Files,Rename,Share,Tie to Slack,Delete", `the menu reads ${menu.map((i) => i.label)}`);
      await page.keyboard.press("Escape");
      const count = posts(fake, DM, dmRoot).length;
      await typeOnPage(page, made.alpha, "MAGIC after the untie");
      await until("its answer on the page", async () => (await transcript(page, made.alpha)).filter((m) => m.role === "user").some((m) => m.content === "MAGIC after the untie"), 20000);
      await sleep(3000);
      assert(posts(fake, DM, dmRoot).length === count, "the page still posts into the untied thread");
      const before = await assistants(page);
      fake.post(OWNER, "MAGIC a new one please", dmRoot);
      const started = await newAssistant(page, before);
      made.delta = started.id;
      await until("the new one answers in the thread", () => posts(fake, DM, dmRoot).slice(count).some((m) => m.text === "AIRPORT"), 30000);
    });

    await run("a guest of a link sees no Slack item and no menu", async () => {
      const res = await postTo(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `ties-${TAG}`, assistant: made.gamma });
      const link = (res.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(res.status < 400 && link, `the link was not made: ${res.status}`);
      const guestCtx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
      try {
        const guest = await guestCtx.newPage();
        await guest.goto(`${BASE}${new URL(link).pathname}/assistants/${made.gamma}`, { waitUntil: "domcontentloaded" });
        await guest.waitForSelector(`[data-assistant-instance="${made.gamma}"]`, { timeout: 15000 });
        const seenByGuest = await guest.evaluate(() => ({
          slack: document.querySelectorAll("[data-assistant-slack-thread], [data-assistant-slack-tie]").length,
          menu: document.querySelectorAll("[data-assistant-menu]").length,
        }));
        assert(seenByGuest.slack === 0 && seenByGuest.menu === 0, `the guest sees ${JSON.stringify(seenByGuest)}`);
        await guest.click(`[data-assistant-instance="${made.gamma}"]`, { button: "right" });
        await sleep(500);
        assert(!(await guest.$(".dc-context-menu")), "a guest's row opened a menu");
      } finally {
        await guestCtx.close();
      }
    });

    await run("the local socket ties and unties nothing", async () => {
      for (const form of ["slack-tie", "slack-untie"]) {
        const res = await asAssistant(made.gamma, `/assistants/${made.alpha}`, { form, link: threadLink });
        assert(res.status === 403 && res.json.error === "Only the user ties an assistant to Slack, in the browser. Ask the user.", `${form} over the socket answered ${res.status} ${JSON.stringify(res.json)}`);
      }
      assert((await assistants(page)).find((a) => a.id === made.alpha), "alpha is gone");
      await openAssistant(page, made.alpha);
      assert(!(await page.$(`${rowSel(made.alpha)} [data-assistant-slack-mark]`)) && (await page.$(`${rowSel(made.gamma)} [data-assistant-slack-mark]`)), "the socket changed a tie");
    });

    await run("a restart keeps the tie, the answer cut by it arrives once in the thread", async () => {
      await typeOnPage(page, made.gamma, "RESTART_CHAT");
      await until("the answer after the restart", () => posts(fake, GENERAL, threadRoot).find((m) => m.text.includes("and after it")), 90000);
      await sleep(3000);
      assert(posts(fake, GENERAL, threadRoot).filter((m) => m.text.includes("and after it")).length === 1, "the answer arrived twice");
      await until("the instance back", async () => { try { await openAssistant(page, made.gamma); return true; } catch { return false; } }, 30000);
      await marked(page, made.gamma, true);
    });

    await run("no token in the log, the ties named by id", async () => {
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
      const own = ownLog();
      assert(own.includes(`the assistant ${made.alpha} is tied to a new thread`) && own.includes(`the assistant ${made.gamma} is tied to a Slack thread of a link`) && own.includes(`the assistant ${made.alpha} is untied`), "the log misses a tie or the untie");
      assert(!own.includes("the plan for the release") && !own.includes("MAGIC from the thread"), "the log holds a message's text");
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
    await setState(fake, { badApp: false }).catch(() => {});
    await other.close().catch(() => {});
    await fake.close();
  }
});
