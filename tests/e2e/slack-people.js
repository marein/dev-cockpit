const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;
const { startFakeSlack } = require("./fakes/slack");
const { logSince, TAB, until, postTo, openTab, saveTokens, status, unfold, pickIn, fixCoder, assistants, transcript, newAssistant } = require("./slack-page");

// The owner and the invited users picked from the workspace (step 7 of
// internal/slack, people.go, members.go, GET /settings/messengers/slack/members,
// dc-slack-pick), chromium, against the fake Slack of slack.js with its 450
// members over three pages of users.list, bots, an app user, Slackbot, a
// deactivated user and a guest of another workspace: no picker while Slack is
// not set up; the owner's step waiting for the connection and the search
// saying why while the bot is not connected; the owner's picker loading live
// once Slack connects without a reload, searching by handle, name and real
// name with a picture,
// the real name and the handle of each hit, the list read once in three pages
// with a 429 waited out, a word typed key by key asking the cockpit less
// often than it was typed and Slack never again, no bot, app, Slackbot,
// deactivated user or guest of another workspace offered; Markus picked,
// told in his direct message, owner.json holding his id and no name; a
// message shaped like an old code asking first from Anna and starting a turn
// from Markus; Anna invited, told whose cockpit she reaches and starting a
// turn without asking; the pickers marking the owner and the invited; a
// changed owner asking first with both names, Cancel keeping Markus, Change
// telling both, the invited keeping their rights, and Markus back; Remove and
// Unbind telling each one they no longer use the bot; the picker on a
// 390px phone; the local socket reading no member and picking nobody; no
// token in the log; the run's assistants, owner and tokens gone at the end.
//
// The instance is the one slack.js describes, with its local API socket and
// its state directory mounted:
//
//   -e BASE_URL=https://localhost:<port> -e SERVE_LOG=/serve.log
//   -v <instance log>:/serve.log:ro
//   -v <state-dir>/api:/apisock -e APISOCK=/apisock/s
//   -v <state-dir>:/state:ro -e STATE_DIR=/state

const PORT = Number(process.env.FAKE_SLACK_PORT || 3199);
const BOT = process.env.FAKE_SLACK_BOT || "xoxb-fake-e2e-bot";
const APP = process.env.FAKE_SLACK_APP || "xapp-fake-e2e-app";
const SERVE_LOG = process.env.SERVE_LOG || "";
const APISOCK = process.env.APISOCK || "/apisock/s";
const STATE_DIR = process.env.STATE_DIR || "";
const SHOTS = process.env.SHOTS_DIR || "";
const OWNER = "U0OWNER";
const ANNA = "U0ANNA";
const BEN = "U0BEN";
const OWNER_PICK = '[data-slack-pick-form="owner"]';
const INVITE_PICK = '[data-slack-pick-form="invite"]';

const posts = (fake, channel, root) => fake.snapshot().messages.filter((m) => m.user === "U0BOT" && m.channel === channel && (!root || m.thread_ts === root));
const told = (fake, user, start) => posts(fake, `D${user}`).filter((m) => !m.thread_ts && m.text.startsWith(start));
const blocks = (m) => JSON.stringify((m && m.blocks) || []);
const requestsTo = (fake, user, text) => posts(fake, `D${user}`).filter((m) => blocks(m).includes("request-approve") && blocks(m).includes(text));
const lists = (fake) => fake.snapshot().calls.filter((c) => c.method === "users.list").length;
const setState = (fake, values) => fetch(`${fake.base}/control/state`, { method: "POST", body: JSON.stringify(values) });

function overSocket(method, target, body) {
  return new Promise((resolve, reject) => {
    const data = body ? new URLSearchParams(body).toString() : "";
    const req = http.request({
      socketPath: APISOCK, path: target, method,
      headers: { "X-Dev-Cockpit-Assistant": "nobody", "Content-Type": "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), Accept: "application/json" },
    }, (res) => {
      let raw = "";
      res.on("data", (chunk) => { raw += chunk; });
      res.on("end", () => resolve({ status: res.statusCode, text: raw }));
    });
    req.on("error", reject);
    req.end(data);
  });
}

// hits reads the open list of a picker: each row's id, picture, name, handle
// and role, the notes, and whether the list stands inside the window.
const hits = (p, form) => p.evaluate((sel) => {
  const menu = document.querySelector(`${sel} [data-slack-pick-menu]`);
  const box = menu.getBoundingClientRect();
  return {
    shown: menu.classList.contains("show") && box.height > 0,
    inside: box.left >= 0 && box.right <= innerWidth + 1,
    searching: !!menu.querySelector("[data-slack-pick-searching]"),
    notes: [...menu.querySelectorAll("[data-slack-pick-note]")].map((n) => n.textContent.trim()),
    rows: [...menu.querySelectorAll("[data-slack-pick-option]")].map((r) => {
      const img = r.querySelector("img");
      return { user: r.dataset.slackPickOption, image: img?.getAttribute("src") || "", loaded: !!img && img.complete && img.naturalWidth > 0, name: r.querySelector("[data-slack-pick-name]")?.textContent || "", handle: r.querySelector("[data-slack-pick-handle]")?.textContent || "", role: r.querySelector("[data-slack-pick-role]")?.textContent || "" };
    }),
  };
}, form);

async function search(p, form, words) {
  await p.fill(`${form} [data-slack-pick-search]`, words);
  return until(`the hits of ${words}`, async () => { const h = await hits(p, form); return h.shown && !h.searching && h; }, 30000);
}

async function choose(p, form, words, user) {
  await search(p, form, words);
  await p.click(`${form} [data-slack-pick-option="${user}"]`, { timeout: 15000 });
  await p.click(`${form} [data-slack-pick-button]`);
}

L.runFeature("slack-people", async ({ page, run, mobilePage, browser }) => {
  const fake = await startFakeSlack({ port: PORT, bot: BOT, app: APP });
  const ownLog = logSince(SERVE_LOG);
  const theirs = new Set((await assistants(page)).map((a) => a.id));
  const asked = [];
  page.on("request", (r) => { if (new URL(r.url()).pathname === "/settings/messengers/slack/members") asked.push(r.url()); });
  const shot = async (p, name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `sl-s7-runner-${name}.png`), fullPage: false }); };
  const ownerNow = async () => (await status(page)).owner;

  try {
    await run("without tokens the tab offers no picker", async () => {
      await openTab(page);
      const st = await status(page);
      assert(st.steps.owner === "later" && st.steps.people === "later" && (await page.locator("[data-slack-pick-form]").count()) === 0, `the tab reads ${JSON.stringify(st)}`);
    });

    await run("while the bot is not connected the owner's step waits and the search says why", async () => {
      assert((await postTo(page, TAB, { form: "unbind" })).status < 400, "an owner of an earlier run stays");
      await setState(fake, { badBot: true });
      try {
        await saveTokens(page, BOT, APP);
        await until("stopped", async () => (await status(page)).state === "stopped", 15000);
        await openTab(page);
        const st = await status(page);
        assert(st.steps.owner === "later" && st.summary.owner === "Connect first." && (await page.locator(OWNER_PICK).count()) === 0, `the tab reads ${JSON.stringify(st)}`);
        const answer = await page.evaluate(async () => (await fetch("/settings/messengers/slack/members?q=mar", { headers: { Accept: "application/json" } })).json());
        assert(answer.members.length === 0 && answer.failure === "Slack is not connected.", `the search answered ${JSON.stringify(answer)}`);
        await shot(page, "not-connected");
      } finally {
        await setState(fake, { badBot: false });
      }
      await setState(fake, { delayAuth: 600 });
      try {
        await saveTokens(page, "", "");
        assert(await page.evaluate(() => !customElements.get("dc-slack-pick") && !document.querySelector("dc-slack-pick")), "the picker loaded before Slack connected");
        await page.evaluate(() => { window.dcLiveConnect = true; });
        await until("connected", async () => (await status(page)).state === "connected", 20000);
      } finally {
        await setState(fake, { delayAuth: 0 });
      }
    });

    await run("the owner's picker loads live on connect and finds people by handle, name and real name with picture, name and handle, the list read once in three pages, a 429 waited out", async () => {
      const live = await page.evaluate((sel) => {
        const el = document.querySelector(`${sel} dc-slack-pick`);
        return { samePage: !!window.dcLiveConnect, defined: !!customElements.get("dc-slack-pick"), upgraded: !!el && !el.matches(":not(:defined)") };
      }, OWNER_PICK);
      assert(live.samePage && live.defined && live.upgraded, `the owner picker did not load live: ${JSON.stringify(live)}`);
      await setState(fake, { limitList: 1 });
      const before = asked.length;
      await page.click(`${OWNER_PICK} [data-slack-pick-search]`);
      await page.keyboard.type("number 41", { delay: 40 });
      const h = await until("the hits", async () => { const x = await hits(page, OWNER_PICK); return !x.searching && x.rows.length && x; }, 30000);
      const typed = asked.length - before;
      assert(typed < "number 41".length, `typing asked the cockpit ${typed} times`);
      const row = h.rows.find((r) => r.user === "U0M410");
      assert(row && row.name === "Member Number 410" && row.handle === "@member410" && row.image.endsWith("/avatar/U0M410.svg") && row.loaded, `the row reads ${JSON.stringify(row)}`);
      assert(h.rows.every((r) => r.name.includes("Number") && r.name.includes("41")), `the hits read ${JSON.stringify(h.rows.map((r) => r.name))}`);
      assert(lists(fake) === 4, `users.list was called ${lists(fake)} times`);
      await shot(page, "owner-hits");
      for (const words of ["Markus", "marein"]) assert((await search(page, OWNER_PICK, words)).rows.some((r) => r.user === OWNER), `${words} does not find Markus`);
      for (const words of ["cockpit", "slackbot", "gone", "appy", "guest", "ci-bot"]) {
        const none = await search(page, OWNER_PICK, words);
        assert(none.rows.length === 0 && none.notes.join() === "No member matches.", `${words} offers ${JSON.stringify(none)}`);
      }
      assert(lists(fake) === 4, `the searches read the list again, ${lists(fake)} calls`);
    });

    await run("picking Markus binds him by his id alone and tells him in his direct message", async () => {
      await choose(page, OWNER_PICK, "marein", OWNER);
      await page.waitForFunction(() => document.body.innerText.includes("Owner set."), null, { timeout: 10000 });
      await fixCoder(page, TAB, "claude");
      const st = await status(page);
      assert(st.owner === "Markus" && st.pick === "Change" && st.open === "people", `the tab reads ${JSON.stringify(st)}`);
      assert(await page.evaluate(() => !!window.dcLiveConnect), "picking Markus reloaded the page");
      const dm = await until("Markus told", () => told(fake, OWNER, "You own this bot now.")[0], 10000);
      assert(dm.text === "You own this bot now. A message here starts a new assistant in your cockpit, a reply in its thread goes to that assistant.", `Markus heard ${dm.text}`);
      assert(STATE_DIR, "STATE_DIR is not set: mount the instance's state directory");
      const stored = fs.readFileSync(path.join(STATE_DIR, "slack", "owner.json"), "utf8");
      assert(stored.includes(`"user": "${OWNER}"`) && !stored.includes("Markus") && !stored.includes("marein"), `owner.json holds ${stored}`);
    });

    await run("a message shaped like an old code asks first from Anna and starts a turn from Markus", async () => {
      const before = await assistants(page);
      fake.post(ANNA, "ABCD-EFGH");
      await until("Anna's message asks Markus", () => requestsTo(fake, OWNER, "ABCD-EFGH").length === 1, 15000);
      assert((await status(page)).owner === "Markus" && (await page.locator("[data-slack-member]").count()) === 0, "a code shaped message changed who acts");
      fake.post(OWNER, "WXYZ-2345");
      const started = await newAssistant(page, before);
      assert((await transcript(page, started.id)).some((m) => m.role === "user" && m.content === "WXYZ-2345"), "Markus's message is not the turn's");
    });

    await run("Invite picks Anna, she is told whose cockpit she reaches and starts a turn without asking", async () => {
      const inviteLive = await page.evaluate((sel) => {
        const el = document.querySelector(`${sel} dc-slack-pick`);
        return { samePage: !!window.dcLiveConnect, defined: !!customElements.get("dc-slack-pick"), upgraded: !!el && !el.matches(":not(:defined)") };
      }, INVITE_PICK);
      assert(inviteLive.samePage && inviteLive.defined && inviteLive.upgraded, `the invite picker is not live: ${JSON.stringify(inviteLive)}`);
      await choose(page, INVITE_PICK, "anna", ANNA);
      await page.waitForFunction(() => document.body.innerText.includes("User invited."), null, { timeout: 10000 });
      const row = await page.textContent(`[data-slack-member="${ANNA}"] [data-slack-person-name]`);
      assert(row.trim() === "Anna" && (await status(page)).summary.people === "Anna", `the row reads ${row}`);
      const dm = await until("Anna told", () => told(fake, ANNA, "You now use this bot with the rights of its owner, Markus.")[0], 10000);
      assert(dm.text === "You now use this bot with the rights of its owner, Markus. A message here starts a new assistant in their cockpit, a reply in its thread goes to that assistant.", `Anna heard ${dm.text}`);
      const before = await assistants(page);
      fake.post(ANNA, "MAGIC from Anna");
      await newAssistant(page, before);
      assert(requestsTo(fake, OWNER, "MAGIC from Anna").length === 0, "Anna's message asked first");
    });

    await run("the pickers mark the owner and the invited", async () => {
      await openTab(page);
      const h = await search(page, INVITE_PICK, "a");
      const role = (user) => h.rows.find((r) => r.user === user)?.role;
      assert(role(OWNER) === "Owner" && role(ANNA) === "Invited" && role("U0CLARA") === "", `the roles read ${JSON.stringify(h.rows.slice(0, 6))}`);
      await shot(page, "invite-hits");
      await page.keyboard.press("Escape");
    });

    await run("a changed owner asks first naming both, Cancel keeps Markus, Change tells both and keeps Anna invited", async () => {
      await pickIn(page, "owner", "ben", BEN);
      await page.waitForSelector(".swal2-popup .dc-ask-title", { state: "visible", timeout: 8000 });
      const question = await page.evaluate(() => [document.querySelector(".swal2-popup .dc-ask-title").textContent.trim(), document.querySelector(".swal2-popup .dc-ask-body").textContent.trim()]);
      assert(question[0] === "Make Ben the owner?" && question[1] === "Markus no longer owns the bot. The threads in their direct message with the bot get untied. The invited people keep their rights.", `the question reads ${JSON.stringify(question)}`);
      await shot(page, "change-question");
      await page.click(".swal2-cancel");
      await sleep(1000);
      assert((await ownerNow()) === "Markus" && told(fake, BEN, "You own").length === 0, "Cancel changed the owner");
      await pickIn(page, "owner", "ben", BEN);
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner set."), null, { timeout: 10000 });
      assert((await ownerNow()) === "Ben" && (await page.locator(`[data-slack-member="${ANNA}"]`).count()) === 1, `the tab reads ${await ownerNow()}`);
      await until("both told", () => told(fake, BEN, "You own this bot now.").length === 1 && told(fake, OWNER, "You no longer own this bot.").length === 1, 10000);
      await pickIn(page, "owner", "marein", OWNER);
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner set."), null, { timeout: 10000 });
      assert((await ownerNow()) === "Markus", "Markus is not the owner again");
    });

    await run("Remove and Unbind ask first and tell each one they no longer use the bot", async () => {
      await pickIn(page, "invite", "ben", BEN);
      await page.waitForFunction(() => document.body.innerText.includes("User invited."), null, { timeout: 10000 });
      await page.click(`[data-slack-member="${BEN}"] [data-slack-uninvite]`);
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("User removed."), null, { timeout: 10000 });
      await until("Ben told", () => told(fake, BEN, "You no longer use this bot with the rights of Markus.").length === 1, 10000);
      await openTab(page);
      await unfold(page, "owner");
      await page.click("[data-slack-bind]");
      await L.confirmSwal(page);
      await page.waitForFunction(() => document.body.innerText.includes("Owner unbound."), null, { timeout: 10000 });
      await until("Markus and Anna told", () => told(fake, OWNER, "You no longer own this bot.").length === 2 && told(fake, ANNA, "You no longer use this bot with the rights of Markus.").length === 1, 10000);
      assert(!(await status(page)).owner && (await status(page)).open === "owner", "the owner is still named");
      await pickIn(page, "owner", "marein", OWNER);
      await page.waitForFunction(() => document.body.innerText.includes("Owner set."), null, { timeout: 10000 });
    });

    await run("on a 390px phone the picker searches and picks within the screen", async () => {
      const mp = await mobilePage();
      await mp.goto(TAB, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await mp.waitForSelector(`${INVITE_PICK} [data-slack-pick-search]`, { state: "visible", timeout: 15000 });
      await mp.tap(`${INVITE_PICK} [data-slack-pick-search]`);
      await mp.keyboard.type("number 40");
      const h = await until("the phone's hits", async () => { const x = await hits(mp, INVITE_PICK); return !x.searching && x.rows.length && x; }, 20000);
      assert(h.inside && (await mp.evaluate(() => document.documentElement.scrollWidth)) <= 390, `the list stands at ${JSON.stringify(h)}`);
      await shot(mp, "phone-hits");
      await mp.tap(`${INVITE_PICK} [data-slack-pick-option="U0M405"]`);
      const picked = await mp.evaluate((sel) => ({ value: document.querySelector(`${sel} [data-slack-pick-value]`).value, text: document.querySelector(`${sel} [data-slack-pick-search]`).value, button: document.querySelector(`${sel} [data-slack-pick-button]`).disabled }), INVITE_PICK);
      assert(picked.value === "U0M405" && picked.text === "Member Number 405" && !picked.button, `the pick reads ${JSON.stringify(picked)}`);
    });

    await run("the local socket reads no member and picks nobody", async () => {
      const members = await overSocket("GET", "/settings/messengers/slack/members?q=mar");
      const pick = await overSocket("POST", "/settings/messengers/slack", { form: "invite", user: BEN });
      assert(members.status === 403 && pick.status === 403 && !members.text.includes("Markus"), `the socket answered ${members.status} and ${pick.status}`);
      assert((await page.locator(`[data-slack-member="${BEN}"]`).count()) === 0, "the socket invited Ben");
    });

    await run("no token in the log, the picks named by id", async () => {
      assert(SERVE_LOG, "SERVE_LOG is not set: mount the instance's log");
      const log = fs.readFileSync(SERVE_LOG, "utf8");
      assert(!log.includes(BOT) && !log.includes(APP) && !log.includes("ticket="), "a token or a socket ticket is in the log");
      const own = ownLog();
      assert(own.includes(`${OWNER} owns the bot now`) && own.includes(`${BEN} owns the bot now`) && own.includes(`${ANNA} acts with the bot now`) && own.includes(`${BEN} acts with the bot no more`), "the log misses a pick");
      assert(!own.includes("Markus owns") && !own.includes("ABCD-EFGH"), "the log names a person or holds a message's text");
    });

    await run("the run's assistants, owner and tokens are gone", async () => {
      for (const a of await assistants(page)) {
        if (!theirs.has(a.id)) await postTo(page, `/assistants/${a.id}`, { form: "delete" });
      }
      await page.goto(TAB, { waitUntil: "domcontentloaded" });
      assert((await postTo(page, TAB, { form: "unbind" })).status < 400, "the unbind failed");
      assert((await postTo(page, TAB, { form: "remove" })).status < 400, "the remove failed");
      await until("disconnected", () => fake.snapshot().open === 0, 5000);
      assert((await assistants(page)).filter((a) => !theirs.has(a.id)).length === 0, "assistants of the run are left");
    });
  } finally {
    await setState(fake, { badBot: false, limitList: 0, delayAuth: 0 }).catch(() => {});
    await fake.close();
  }
});
