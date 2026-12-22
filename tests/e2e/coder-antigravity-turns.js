#!/usr/bin/env node
// Coder coverage: what the cockpit knows about an agy coder's turns, against
// the fake agy of tests/e2e/fakes, which runs its status line the way agy
// 1.5.30 does and keeps the transcript agy keeps. Chromium only.
//
// agy fires no hook the cockpit could use, it reports through its status
// line: the cockpit's own reader rides the session's --settings below agy's
// line and turns each change of agy's state into a signal of the inbox. A
// turn opens with working, ends with idle, Escape and Ctrl+C included, and
// waits on its person while an approval or a question stands. The
// transcript answers /coders/:id/activity, which `coder-activity` and the job
// checks read, and the conversation of the copy view; a turn canceled before
// its answer began leaves no step there, agy's index says it is over. Nothing of it is
// written into agy's own files.
//
// A steered agy coder gets its check on the turn's end and on an approval:
// the job's criterion names what the fake claude that runs the check answers
// (WAKE_DONE, WAKE_BLOCKED, see wake.js). A turn that waits on a command agy
// moved to the background stays working, with no news and no check, until
// agy answered the command's report.
//
// Needs the instance of coder-antigravity.js: tests/e2e/fakes first on PATH,
// a scratch HOME mounted into the runner at the same path and named in
// AGY_HOME, see the README.
const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright-core");
const L = require("./lib");
const { assert, sleep } = L;

const BASE = process.env.BASE_URL || "https://localhost:3010";
const AGY_HOME = process.env.AGY_HOME || "";

(async () => {
  assert(AGY_HOME && fs.existsSync(AGY_HOME), "AGY_HOME has to name the instance's HOME, mounted into the runner");
  const gemini = (...parts) => path.join(AGY_HOME, ".gemini", ...parts);
  const browser = await chromium.launch({ args: ["--no-sandbox"] });
  const bag = { consoleErrors: [], pageErrors: [] };
  const { results, run } = L.makeRunner();
  const tag = `at-${Date.now().toString(36)}`;
  const project = `zzat-${tag}`;
  const ctx = await L.newDesktop(browser, "chromium");
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  const board = await ctx.newPage();
  L.wirePage(board, bag);
  const phoneCtx = await L.newMobile(browser);
  const phone = await phoneCtx.newPage();
  L.wirePage(phone, bag);

  const mirrorOf = (p) => p.evaluate(() => (document.querySelector(".attach-selection") || {}).textContent || "");
  const flat = (text) => text.replace(/\s+/g, "");
  const idOf = (url) => new URL(url).pathname.split("/").pop();
  const waitFor = async (probe, what, tries = 60) => {
    for (let i = 0; i < tries; i++) {
      if (await probe()) return;
      await sleep(250);
    }
    throw new Error(`timed out waiting for ${what}`);
  };
  const shows = (p, needle, what) => waitFor(async () => flat(await mirrorOf(p)).includes(flat(needle)), what || `the pane showing ${needle}`, 80);
  const count = async (p, needle) => flat(await mirrorOf(p)).split(flat(needle)).length - 1;
  const post = (p, path, values = {}) => p.evaluate(async ([path, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: body.toString(),
    });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [path, values]);
  const started = [];
  const start = async (name, prompt, approval = "on") => {
    const res = await post(page, "/coders/new", { name: `${name} ${tag}`, project: dir, coder: "antigravity", prompt, automatic_approval: approval });
    assert(res.status === 200 && res.body.id, `start answered ${res.status} ${JSON.stringify(res.body)}`);
    started.push(res.body.id);
    return res.body.id;
  };
  const open = async (p, id) => {
    await p.goto(`${BASE}/coders/${id}`, { waitUntil: "domcontentloaded" });
    await p.waitForSelector(p === phone ? "#terminal-cursor-input" : "#terminal .xterm-screen canvas", { timeout: 15000 });
  };
  const typeLine = async (p, text) => {
    await p.keyboard.type(text, { delay: 15 });
    await p.keyboard.press("Enter");
  };
  const icon = (id) => `#project-${project} [data-notify-target="${id}"]`;
  const marked = (id) => board.evaluate((sel) => {
    const el = document.querySelector(sel);
    return !!el && el.classList.contains("working") && el.hasAttribute("data-working-since");
  }, icon(id));
  const working = (id, what) => waitFor(() => marked(id), what || `the working mark of ${id}`, 60);
  const idle = (id, what) => waitFor(async () => !(await marked(id)), what || `the working mark of ${id} going down`, 60);
  const news = async (id) => {
    const list = (await (await page.request.get(`${BASE}/notifications`)).json()).notifications || [];
    return list.filter((n) => n.targetId === id);
  };
  const newsCount = async (id) => (await news(id)).length;
  const activity = async (id) => (await page.request.get(`${BASE}/coders/${id}/activity`)).json();
  const running = () => page.evaluate(async (project) => {
    const html = await (await fetch("/projects")).text();
    const row = new DOMParser().parseFromString(html, "text/html").getElementById(`project-${project}`);
    return [...new Set([...(row ? row.querySelectorAll('a[href^="/coders/"]') : [])]
      .map((a) => (a.getAttribute("href").match(/^\/coders\/([0-9a-f-]{36})$/) || [])[1]).filter(Boolean))];
  }, project);
  const inactive = () => page.evaluate(async (project) => {
    const html = await (await fetch("/projects")).text();
    const row = new DOMParser().parseFromString(html, "text/html").getElementById(`project-${project}`);
    return [...(row ? row.querySelectorAll('form[action$="/resume"]') : [])]
      .map((f) => (f.getAttribute("action").match(/^\/coders\/([0-9a-f-]{36})\/resume$/) || [])[1]).filter(Boolean);
  }, project);
  const cleared = async (p, before) => {
    let id = "";
    await waitFor(async () => {
      const ids = [...flat(await mirrorOf(p)).matchAll(/CLEARED([0-9a-f-]{36})/g)].map((m) => m[1]).filter((m) => !before.includes(m));
      id = ids[0] || "";
      return id !== "";
    }, "agy starting a new conversation on /clear", 80);
    started.push(id);
    return id;
  };
  const switched = (from, to) => waitFor(async () => {
    const [now, left] = [await running(), await inactive()];
    return now.includes(to) && !now.includes(from) && left.includes(from) && !left.includes(to);
  }, `the coder listed under ${to}, ${from} as inactive`, 60);
  // renames answers the id of the coder the heading of a coder's page renames.
  const renames = async (html) => {
    const launch = (html.match(/rename-id="([^"]+)"/) || [])[1];
    const res = await page.request.get(`${BASE}/coders/${launch}`, { maxRedirects: 0 });
    return (res.headers().location || "").split("/").pop();
  };
  const jobs = (fields) => post(page, "/assistants/jobs", fields);
  const jobState = (terminal) => page.evaluate(async (id) => {
    const holder = document.createElement("div");
    holder.innerHTML = await (await fetch("/assistants/jobs", { headers: { Accept: "text/html" } })).text();
    const row = holder.querySelector(`[data-assistant-job="${id}"]`);
    return row ? (row.querySelector("[data-assistant-job-state]") || { dataset: {} }).dataset.assistantJobState || "" : "none";
  }, terminal);
  const settingsFile = gemini("antigravity-cli", "settings.json");
  const settingsBefore = fs.existsSync(settingsFile) ? fs.readFileSync(settingsFile, "utf8") : null;

  let dir = "";
  let workID = "";
  let askID = "";
  let questionID = "";
  let lateKey = "";
  let lateID = "";
  let assistant = "";

  try {
    await L.login(page);
    await L.login(phone);
    await L.createProject(page, project);
    dir = await L.projectPath(page, project);
    await board.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });

    await run("the session's --settings runs the cockpit's reader below agy's own line", async () => {
      workID = await start("work", "WORK");
      await open(page, workID);
      await shows(page, "STATUSLINE cockpit");
      await shows(page, "TRUST session");
      await shows(page, "WORKING");
    });

    await run("the working mark is up while agy works, no news", async () => {
      await working(workID);
      const a = await activity(workID);
      assert(a.finished === false && a.empty === false && a.screen === false, `the activity of a working agy reads ${JSON.stringify(a)}`);
      assert(a.text === "user: WORK", `the activity text is ${JSON.stringify(a.text)}`);
      await sleep(3500);
      assert(await marked(workID), "the mark went down while agy worked");
      assert(await newsCount(workID) === 0, `a working agy made news: ${JSON.stringify(await news(workID))}`);
    });

    await run("the turn's end takes the mark down within seconds and is news once", async () => {
      await page.click("#terminal");
      const ended = Date.now();
      await page.keyboard.press("Enter");
      await shows(page, "FINISHED");
      await idle(workID);
      await waitFor(async () => (await newsCount(workID)) === 1, "the news of the turn's end", 40);
      assert(Date.now() - ended < 8000, `the end took ${Date.now() - ended} ms to arrive`);
      const [n] = await news(workID);
      assert(n.title === "Coder has news." && n.project === project, `the news reads ${JSON.stringify(n)}`);
      await sleep(2500);
      assert(await newsCount(workID) === 1, "agy's second idle run made news again");
    });

    await run("the activity reading shows the words and that the turn is over, nothing agy sent beside them", async () => {
      const a = await activity(workID);
      assert(a.finished === true && a.screen === false, `the activity reads ${JSON.stringify(a)}`);
      assert(a.text === "user: WORK\ncoder: The work is finished.", `the activity text is ${JSON.stringify(a.text)}`);
      assert(!a.text.includes("ADDITIONAL_METADATA") && !a.text.includes("local time"), "what agy sent the model beside the prompt stands in the reading");
    });

    await run("Escape ends a turn: the mark goes down, the activity reads it over", async () => {
      await page.click("#terminal");
      await typeLine(page, "SLOW");
      await waitFor(async () => (await count(page, "WORKING")) >= 2, "the second turn working");
      await working(workID, "the mark of the second turn");
      await page.keyboard.press("Escape");
      await shows(page, "INTERRUPTED");
      await idle(workID, "the mark going down after Escape");
      const a = await activity(workID);
      assert(a.finished === true && a.text.endsWith("user: SLOW"), `a turn ended by Escape reads ${JSON.stringify(a)}`);
    });

    await run("Ctrl+C before the answer began ends a turn the transcript says nothing about, agy's index does", async () => {
      await page.click("#terminal");
      await typeLine(page, "HALT");
      await waitFor(async () => (await count(page, "WORKING")) >= 3, "the third turn working");
      await working(workID, "the mark of the third turn");
      await page.keyboard.press("Control+c");
      await waitFor(async () => (await count(page, "INTERRUPTED")) >= 2, "the fake reporting the interrupt");
      await idle(workID, "the mark going down after Ctrl+C");
      await waitFor(async () => (await activity(workID)).finished === true, "the activity reading the turn over", 40);
      assert((await activity(workID)).text.endsWith("user: HALT"), "the reading lost the message of the canceled turn");
    });

    await run("an approval is news within seconds, the mark down while agy waits", async () => {
      askID = await start("ask", "", "off");
      await open(page, askID);
      await shows(page, "MODE ask");
      await page.click("#terminal");
      await typeLine(page, "ASK");
      const asked = Date.now();
      await shows(page, "Run this command?");
      await waitFor(async () => {
        const now = (await running()).find((id) => ![workID, askID].includes(id));
        if (now) askID = now;
        return (await newsCount(askID)) === 1;
      }, "the news of the approval", 40);
      started.push(askID);
      assert(Date.now() - asked < 8000, `the approval took ${Date.now() - asked} ms to arrive`);
      await idle(askID, "the mark of an agy that waits for its person");
      const a = await activity(askID);
      assert(a.finished === false, `a turn that waits at an approval reads as over: ${JSON.stringify(a)}`);
      await sleep(2500);
      assert(!(await marked(askID)), "the mark went up while the approval stands");
    });

    await run("the answer from the page lets the turn go on, its end is news like any other", async () => {
      const before = await newsCount(askID);
      await page.click("#terminal");
      await typeLine(page, "y");
      await shows(page, "APPROVED");
      await waitFor(async () => (await activity(askID)).finished === true, "the turn's end in the activity");
      const a = await activity(askID);
      assert(a.text === "user: ASK\ncoder ran run_command\ncoder: approved", `the activity text is ${JSON.stringify(a.text)}`);
      await idle(askID, "the mark behind the turn's end");
      const list = await news(askID);
      assert(list.length >= before && list.some((n) => !n.read || n.title === "Coder has news."), `the end made no news: ${JSON.stringify(list)}`);
    });

    await run("a question is news, the mark stays down until it is answered", async () => {
      questionID = await start("question", "QUESTION", "on");
      await open(page, questionID);
      await shows(page, "Which color do you like?");
      await waitFor(async () => (await newsCount(questionID)) === 1, "the news of the question", 40);
      await idle(questionID, "the mark of an agy whose question stands");
      await sleep(2500);
      assert(!(await marked(questionID)), "the mark went up while the question stands");
      assert((await activity(questionID)).finished === false, "a standing question reads as a turn that is over");
      await page.click("#terminal");
      await typeLine(page, "red");
      await shows(page, "CHOSE red");
      await waitFor(async () => (await activity(questionID)).finished === true, "the turn's end after the answer");
      await idle(questionID, "the mark after the answered question");
    });

    await run("the conversation is readable on a phone: the typed words alone, one coder turn with its tool line", async () => {
      await open(phone, askID);
      await phone.locator("[data-terminal-copy]:visible").first().tap();
      const view = "terminal-copy";
      await phone.waitForSelector(`${view} [data-copy-log] [data-message-id]`, { timeout: 10000 });
      const roles = await phone.locator(`${view} [data-copy-log] [data-message-id]`).evaluateAll((els) => els.map((el) => el.getAttribute("data-role")));
      assert(roles.join(",") === "user,coder", `the conversation holds ${roles}`);
      const text = await phone.locator(`${view} [data-copy-log]`).innerText();
      assert(text.includes("ASK") && text.includes("approved") && !text.includes("ADDITIONAL_METADATA"), `the conversation reads ${text.slice(0, 300)}`);
      const tools = await phone.locator(`${view} [data-copy-tool="run_command"]`).allInnerTexts();
      assert(tools.length === 1 && tools[0].includes("make all"), `the tool lines are ${JSON.stringify(tools)}`);
      const box = await phone.locator(`${view} [data-copy-tool="run_command"]`).first().boundingBox();
      assert(box && box.x >= 0 && box.x + box.width <= 390, `the tool line leaves the phone's width: ${JSON.stringify(box)}`);
    });

    await run("a stopped session still says what it did and that its turn is over", async () => {
      const res = await post(page, `/coders/${askID}/stop`);
      assert(res.status < 400, `stop answered ${res.status}`);
      await waitFor(async () => !(await running()).includes(askID), "the coder leaving the running ones");
      const a = await activity(askID);
      assert(a.finished === true && a.text.endsWith("coder: approved"), `a stopped session reads ${JSON.stringify(a)}`);
    });

    await run("a resumed session comes back idle without news, its next turn raises and drops the mark again", async () => {
      const before = await newsCount(askID);
      const res = await post(page, `/coders/${askID}/resume`);
      assert(res.status < 400, `resume answered ${res.status}`);
      await open(page, askID);
      await shows(page, `RESUMED ${askID}`);
      await sleep(3000);
      assert(!(await marked(askID)), "a resumed session came back marked as working");
      assert(await newsCount(askID) === before, "a resumed session that came up made news");
      await page.click("#terminal");
      await typeLine(page, "WORK");
      await shows(page, "WORKING");
      await working(askID, "the mark of a turn in a resumed session");
      await page.keyboard.press("Enter");
      await shows(page, "FINISHED");
      await idle(askID, "the mark going down in a resumed session");
    });

    await run("a coder stopped in the middle of a turn reads as over, resumed it comes back idle", async () => {
      await open(page, workID);
      await page.click("#terminal");
      await typeLine(page, "WORK");
      await waitFor(async () => (await count(page, "WORKING")) >= 4, "the fourth turn working");
      await working(workID, "the mark of the turn that is about to be cut off");
      const stopped = await post(page, `/coders/${workID}/stop`);
      assert(stopped.status < 400, `stop answered ${stopped.status}`);
      await waitFor(async () => !(await running()).includes(workID), "the coder leaving the running ones");
      const left = await activity(workID);
      assert(left.finished === true && left.text.endsWith("user: WORK"), `a session stopped mid turn reads ${JSON.stringify(left)}`);
      // agy dates a step in whole seconds, and a step of the second a terminal
      // started in counts as that terminal's own, so the resume waits it out.
      await sleep(1100);
      const resumed = await post(page, `/coders/${workID}/resume`);
      assert(resumed.status < 400, `resume answered ${resumed.status}`);
      await open(page, workID);
      await shows(page, `RESUMED ${workID}`);
      await sleep(3000);
      assert(!(await marked(workID)), "the turn a previous life left open marks the resumed coder as working");
      assert((await activity(workID)).finished === true, "the turn a previous life left open reads as running");
    });

    await run("a coder started without a prompt on the phone: the first turn is marked and its news lands under agy's id", async () => {
      await phone.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const f = phone.locator('form:has(select[name="agent"])').first();
      await f.locator('select[name="coder"]').selectOption("antigravity");
      await f.locator('input[name="name"]').fill(`late ${tag}`);
      await Promise.all([phone.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), f.locator('button[type="submit"]').first().tap()]);
      lateKey = idOf(phone.url());
      started.push(lateKey);
      await phone.waitForSelector("#terminal-cursor-input", { timeout: 15000 });
      await shows(phone, "STATUSLINE cockpit");
      await sleep(3000);
      assert(!(await marked(lateKey)), "an agy nobody talked to is marked as working");
      await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
      await typeLine(phone, "WORK");
      await shows(phone, "WORKING");
      await waitFor(async () => {
        lateID = (await running()).find((id) => ![workID, askID, questionID, lateKey].includes(id)) || "";
        return lateID !== "";
      }, "the coder being listed under agy's own id");
      started.push(lateID);
      await working(lateID, "the mark under agy's own id");
      await phone.keyboard.press("Enter");
      await shows(phone, "FINISHED");
      await idle(lateID, "the mark going down under agy's own id");
      await waitFor(async () => (await newsCount(lateID)) === 1, "the news under agy's own id", 40);
      assert(await newsCount(lateKey) === 0, "the news went to the key the coder was started under");
    });

    await run("a coder started without a prompt whose first turn ends while the index lags still clears its mark and makes news", async () => {
      await phone.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const f = phone.locator('form:has(select[name="agent"])').first();
      await f.locator('select[name="coder"]').selectOption("antigravity");
      await f.locator('input[name="name"]').fill(`lag ${tag}`);
      await Promise.all([phone.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), f.locator('button[type="submit"]').first().tap()]);
      const lagKey = idOf(phone.url());
      started.push(lagKey);
      await phone.waitForSelector("#terminal-cursor-input", { timeout: 15000 });
      await shows(phone, "STATUSLINE cockpit");
      await sleep(1600);
      const before = new Set(await running());
      await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
      await typeLine(phone, "LAG");
      await shows(phone, "LAGGED");
      let lagID = "";
      await waitFor(async () => {
        lagID = (await running()).find((id) => !before.has(id) && id !== lagKey) || "";
        return lagID !== "";
      }, "the lagged coder being listed under agy's own id");
      started.push(lagID);
      await idle(lagID, "the mark going down once the lagging index clears");
      await waitFor(async () => (await newsCount(lagID)) === 1, "the news landing once the lagging index clears", 40);
      assert(await newsCount(lagKey) === 0, "the news went to the start key");
      const stopped = await post(page, `/coders/${lagID}/stop`);
      assert(stopped.status < 400, `stop of lagged coder answered ${stopped.status}`);
    });

    await run("a steered agy coder gets its check on the turn's end, the job closes done and its own news stays quiet", async () => {
      const made = await post(page, "/assistants/new", { form: "new", coder: "claude" });
      assistant = made.body.id || "";
      assert(assistant, `the run could not start an assistant of its own: ${made.status}`);
      const doneID = await start("done", "WORK");
      await open(page, doneID);
      await shows(page, "WORKING");
      const steered = await jobs({ form: "steer", assistant, terminal: doneID, done_when: "WAKE_DONE the work is finished" });
      assert(steered.status === 200, `steering an agy coder answered ${steered.status} ${JSON.stringify(steered.body)}`);
      await sleep(2500);
      assert(await jobState(doneID) === "steering", `the job is ${await jobState(doneID)} while agy works`);
      await page.click("#terminal");
      await page.keyboard.press("Enter");
      await shows(page, "FINISHED");
      await waitFor(async () => (await jobState(doneID)) === "done", "the job closing done", 160);
      const own = await news(doneID);
      assert(own.length >= 1 && own.every((n) => n.read), `a steered agy coder rang the user: ${JSON.stringify(own)}`);
    });

    await run("a steered agy coder waiting on a command agy moved to the background stays working without news or check until the report is answered", async () => {
      const bgID = await start("background", "BACKGROUND");
      await open(page, bgID);
      await shows(page, "BACKGROUND");
      const steered = await jobs({ form: "steer", assistant, terminal: bgID, done_when: "WAKE_DONE the tests pass" });
      assert(steered.status === 200, `steering answered ${steered.status} ${JSON.stringify(steered.body)}`);
      await sleep(3500);
      assert(await marked(bgID), "the mark went down while the command runs in the background");
      assert(await newsCount(bgID) === 0, `the background wait made news: ${JSON.stringify(await news(bgID))}`);
      assert(await jobState(bgID) === "steering", `the job is ${await jobState(bgID)} while the command runs`);
      const a = await activity(bgID);
      assert(a.finished === false && a.text === "user: BACKGROUND\ncoder ran run_command\ncoder: Waiting for make test.", `the activity reads ${JSON.stringify(a)}`);
      await page.click("#terminal");
      await page.keyboard.press("Enter");
      await shows(page, "REPORTED");
      await idle(bgID, "the mark going down once the report is answered");
      await waitFor(async () => (await jobState(bgID)) === "done", "the job closing done", 160);
      assert((await activity(bgID)).finished === true, "the answered report reads as a turn still running");
    });

    await run("a steered agy coder that asks gets its check on the approval, the job closes blocked", async () => {
      const blockedID = await start("blocked", "hello", "off");
      await open(page, blockedID);
      await shows(page, "ANSWER pong");
      await waitFor(async () => (await newsCount(blockedID)) >= 1, "the initial turn's stop landing before steering", 40);
      const steered = await jobs({ form: "steer", assistant, terminal: blockedID, done_when: "WAKE_BLOCKED it asks for a permission" });
      assert(steered.status === 200, `steering answered ${steered.status} ${JSON.stringify(steered.body)}`);
      await sleep(2500);
      assert(await jobState(blockedID) === "steering", `the job is ${await jobState(blockedID)} before agy asks`);
      await page.click("#terminal");
      await typeLine(page, "ASK");
      await shows(page, "Run this command?");
      await waitFor(async () => (await jobState(blockedID)) === "blocked", "the job closing blocked", 160);
    });

    let beganID = "";
    let clearedID = "";
    await run("a steered agy coder started with a task follows /clear: list, mark, activity and the job's check go to the new conversation", async () => {
      beganID = await start("clear", "hello");
      await open(page, beganID);
      await shows(page, "ANSWER pong");
      await waitFor(async () => (await newsCount(beganID)) >= 1, "the initial turn's stop landing before steering", 40);
      const steered = await jobs({ form: "steer", assistant, terminal: beganID, done_when: "WAKE_DONE the work is finished" });
      assert(steered.status === 200, `steering answered ${steered.status} ${JSON.stringify(steered.body)}`);
      const before = await newsCount(beganID);
      await page.click("#terminal");
      await typeLine(page, "/clear");
      clearedID = await cleared(page, [beganID]);
      await switched(beganID, clearedID);
      await waitFor(async () => (await jobState(clearedID)) === "steering", "the job moving to the new conversation", 40);
      assert(await jobState(beganID) === "none", "a job still stands under the conversation agy left");
      await typeLine(page, "WORK");
      await waitFor(async () => (await count(page, "WORKING")) >= 1, "the turn after /clear working");
      await working(clearedID, "the mark under the new conversation");
      for (const id of [clearedID, beganID]) {
        const a = await activity(id);
        assert(a.finished === false && a.text === "user: WORK", `the activity under ${id === beganID ? "the start address" : "the new id"} reads ${JSON.stringify(a)}`);
      }
      await page.keyboard.press("Enter");
      await shows(page, "FINISHED");
      await idle(clearedID, "the mark going down under the new conversation");
      await waitFor(async () => (await jobState(clearedID)) === "done", "the job closing done on the turn's end", 160);
      assert(await newsCount(beganID) === before, `news went to the conversation agy left: ${JSON.stringify(await news(beganID))}`);
    });

    await run("a resumed agy coder follows /clear: its news links to the conversation it runs", async () => {
      const stopped = await post(page, `/coders/${clearedID}/stop`);
      assert(stopped.status < 400, `stop answered ${stopped.status}`);
      await waitFor(async () => !(await running()).includes(clearedID), "the coder of the first case stopping");
      const resumed = await post(page, `/coders/${beganID}/resume`);
      assert(resumed.status < 400, `resume answered ${resumed.status}`);
      await open(page, beganID);
      await shows(page, `RESUMED ${beganID}`);
      await waitFor(async () => (await running()).includes(beganID), "the resumed coder running");
      const before = await newsCount(beganID);
      await page.click("#terminal");
      await typeLine(page, "/clear");
      const againID = await cleared(page, [beganID, clearedID]);
      await switched(beganID, againID);
      await typeLine(page, "WORK");
      await working(againID, "the mark under the conversation after /clear");
      await page.keyboard.press("Enter");
      await shows(page, "FINISHED");
      await idle(againID);
      await waitFor(async () => (await newsCount(againID)) === 1, "the news of the turn after /clear", 40);
      const [n] = await news(againID);
      assert(n.url === `/coders/${againID}`, `the news links ${n.url}`);
      await page.goto(`${BASE}${n.url}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      assert(new URL(page.url()).pathname === n.url, `the news landed on ${page.url()}`);
      assert(await newsCount(beganID) === before, "news went to the conversation agy left");
      const [atStart, atNew] = [await activity(beganID), await activity(againID)];
      assert(atNew.text === "user: WORK\ncoder: The work is finished." && atStart.text === atNew.text, `the start address reads ${JSON.stringify(atStart)}`);
    });

    let pinBegan = "";
    let pinFirst = "";
    let pinSecond = "";
    let pinThird = "";
    await run("a page open on any id an agy coder had keeps typing through /clear and /resume, a reload lands on the conversation it runs", async () => {
      const refused = [];
      const watch = (res) => {
        if (/\/coders\/[^/]+\/input$/.test(new URL(res.url()).pathname) && res.status() >= 400) refused.push(`${res.status()} ${res.url()}`);
      };
      page.on("response", watch);
      phone.on("response", watch);
      try {
        pinBegan = await start("pages", "hello");
        await open(page, pinBegan);
        await shows(page, "ANSWER pong");
        await page.click("#terminal");
        await typeLine(page, "/clear");
        pinFirst = await cleared(page, [pinBegan]);
        await switched(pinBegan, pinFirst);
        await open(phone, pinFirst);
        await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
        await typeLine(phone, "/clear");
        pinSecond = await cleared(phone, [pinBegan, pinFirst]);
        await switched(pinFirst, pinSecond);
        const worked = await count(phone, "WORKING");
        await typeLine(phone, "WORK");
        await waitFor(async () => (await count(phone, "WORKING")) > worked, "the page on the id listed before the second /clear typing into agy");
        await working(pinSecond, "the mark of the turn typed on the page of an id the coder left");
        const finished = await count(page, "FINISHED");
        await page.click("#terminal");
        await page.keyboard.press("Enter");
        await waitFor(async () => (await count(page, "FINISHED")) > finished, "the page on the start address typing into agy");
        await idle(pinSecond);
        await page.goto(`${BASE}/coders/${pinBegan}`, { waitUntil: "domcontentloaded" });
        assert(new URL(page.url()).pathname === `/coders/${pinSecond}`, `a reload of the start address landed on ${page.url()}`);
        await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
        await typeLine(phone, `/resume ${pinBegan}`);
        await shows(phone, `SWITCHED ${pinBegan}`);
        await switched(pinSecond, pinBegan);
        assert(await renames(await page.content()) === pinBegan, "the rename of a page on an id the coder left misses the conversation it runs");
        const again = await count(page, "WORKING");
        await page.click("#terminal");
        await typeLine(page, "WORK");
        await waitFor(async () => (await count(page, "WORKING")) > again, "the page on the id listed before /resume typing into agy");
        await working(pinBegan, "the mark after /resume");
        await phone.keyboard.press("Enter");
        await shows(page, "FINISHED");
        await idle(pinBegan);
        for (const [p, at] of [[phone, pinFirst], [page, pinSecond]]) {
          await p.goto(`${BASE}/coders/${at}`, { waitUntil: "domcontentloaded" });
          assert(new URL(p.url()).pathname === `/coders/${pinBegan}`, `a reload of ${at} landed on ${p.url()}`);
        }
        assert(refused.length === 0, `typing was refused: ${refused.join(", ")}`);
      } finally {
        page.off("response", watch);
        phone.off("response", watch);
      }
    });

    await run("stop, rename, files and delete on a conversation an agy coder left act on that conversation alone", async () => {
      await open(page, pinBegan);
      await page.click("#terminal");
      await typeLine(page, "/clear");
      pinThird = await cleared(page, [pinBegan, pinFirst, pinSecond]);
      await switched(pinBegan, pinThird);
      const db = (id) => gemini("antigravity-cli", "conversations", `${id}.db`);
      const renamed = await post(page, `/coders/${pinFirst}/rename`, { name: "taken over" });
      assert(renamed.status === 409, `a rename of the conversation the coder left answered ${renamed.status}`);
      const stopped = await post(page, `/coders/${pinBegan}/stop`);
      assert(stopped.status === 400, `a stop of the conversation the coder began with answered ${stopped.status}`);
      const uploaded = await page.evaluate(async (id) => {
        const body = new FormData();
        body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
        body.set("files", new File(["left"], "left.txt"));
        const res = await fetch(`/coders/${id}/files`, { method: "POST", body });
        return res.status;
      }, pinSecond);
      assert(uploaded === 200, `an upload to the conversation the coder left answered ${uploaded}`);
      const listed = async (id) => (await (await page.request.get(`${BASE}/coders/${id}/files`)).text()).includes("left.txt");
      assert(await listed(pinSecond) && !(await listed(pinThird)), "the upload landed beside the running conversation");
      await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const form = phone.locator(`#project-${project} form[action="/coders/${pinBegan}/delete"]`);
      await form.locator("button").waitFor({ state: "attached", timeout: 15000 });
      if (!(await form.locator("button").isVisible())) await phone.locator(`#project-${project} [data-chip-fold="terminals"] [data-chips-toggle]`).tap();
      await form.locator("button").waitFor({ state: "visible", timeout: 15000 });
      const name = await form.getAttribute("data-inactive-coder-name");
      await form.locator("button").tap();
      await phone.waitForSelector(".swal2-confirm", { state: "visible", timeout: 8000 });
      const title = await phone.locator(".swal2-popup").textContent();
      assert(name && title.includes(name), `the delete of ${JSON.stringify(name)} asks ${JSON.stringify(title)}`);
      await sleep(150);
      await phone.locator(".swal2-confirm").tap();
      await waitFor(async () => !(await inactive()).includes(pinBegan) && !fs.existsSync(db(pinBegan)), "the conversation the coder began with going");
      const deleted = await post(page, `/coders/${pinFirst}/delete`);
      assert(deleted.status === 200, `a delete of the conversation the coder left first answered ${deleted.status}`);
      await waitFor(async () => !(await inactive()).includes(pinFirst) && !fs.existsSync(db(pinFirst)), "the conversation the coder left first going");
      assert((await running()).includes(pinThird) && fs.existsSync(db(pinThird)), "the running conversation went with the one it left");
      assert((await inactive()).includes(pinSecond), "the conversation nobody deleted went");
      const worked = await count(page, "WORKING");
      await page.click("#terminal");
      await typeLine(page, "WORK");
      await waitFor(async () => (await count(page, "WORKING")) > worked, "the running coder taking its next turn");
      await working(pinThird);
      await page.keyboard.press("Enter");
      await idle(pinThird);
    });

    await run("a conversation an agy coder left, resumed from its chip while that coder runs, is a coder of its own: page, input, activity and a steered job stay on it", async () => {
      await open(phone, lateID);
      await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
      await typeLine(phone, "/clear");
      const lateNext = await cleared(phone, [lateID]);
      await switched(lateID, lateNext);
      for (const [leaving, left] of [[lateNext, lateID], [pinThird, pinSecond]]) {
        await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        const chip = phone.locator(`#project-${project} form[action="/coders/${left}/resume"] button`);
        await chip.waitFor({ state: "attached", timeout: 15000 });
        if (!(await chip.isVisible())) await phone.locator(`#project-${project} [data-chip-fold="terminals"] [data-chips-toggle]`).tap();
        await chip.waitFor({ state: "visible", timeout: 15000 });
        await Promise.all([phone.waitForURL(new RegExp(`/coders/${left}$`), { timeout: 20000 }), chip.tap()]);
        await phone.waitForSelector("#terminal-cursor-input", { timeout: 15000 });
        await shows(phone, `RESUMED ${left}`);
        await waitFor(async () => {
          const now = await running();
          return now.includes(left) && now.includes(leaving);
        }, "the resumed conversation running beside the coder that left it");
        const opened = await page.request.get(`${BASE}/coders/${left}`, { maxRedirects: 0 });
        assert(opened.status() === 200, `the page of the resumed conversation answered ${opened.status()} ${opened.headers().location || ""}`);
        const renamed = await renames(await opened.text());
        assert(renamed === left, `the heading of the resumed conversation renames ${renamed}`);
        await sleep(2500);
        const steered = await jobs({ form: "steer", assistant, terminal: left, done_when: "WAKE_DONE the work is finished" });
        assert(steered.status === 200, `steering the resumed conversation answered ${steered.status} ${JSON.stringify(steered.body)}`);
        await sleep(2500);
        const [mine, theirs] = [await jobState(left), await jobState(leaving)];
        assert(mine === "steering" && theirs === "none", `the job is ${mine} on the resumed conversation and ${theirs} on the coder that left it`);
        const newsIDs = async (id) => (await news(id)).map((n) => n.id);
        const [leavingRead, leavingNews] = [await activity(leaving), await newsIDs(leaving)];
        await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
        await typeLine(phone, "WORK");
        await shows(phone, "WORKING");
        await working(left, "the mark of the resumed conversation");
        assert(!(await marked(leaving)), "the coder that left it is marked for the turn of the resumed conversation");
        const a = await activity(left);
        assert(a.finished === false && a.text.endsWith("user: WORK"), `the resumed conversation reads ${JSON.stringify(a)}`);
        const b = await activity(leaving);
        assert(JSON.stringify(b) === JSON.stringify(leavingRead), `the coder that left it reads ${JSON.stringify(b)}`);
        await phone.keyboard.press("Enter");
        await shows(phone, "FINISHED");
        await idle(left);
        await waitFor(async () => (await jobState(left)) === "done", "the job on the resumed conversation closing done", 160);
        const own = await news(left);
        assert(own.length >= 1 && own.every((n) => n.url === `/coders/${left}`), `the news of the resumed conversation reads ${JSON.stringify(own)}`);
        assert(JSON.stringify(await newsIDs(leaving)) === JSON.stringify(leavingNews), "the turn of the resumed conversation was news of the coder that left it");
        await open(page, leaving);
        assert(new URL(page.url()).pathname === `/coders/${leaving}`, `the coder that left it opened on ${page.url()}`);
        const worked = await count(page, "WORKING");
        await page.click("#terminal");
        await typeLine(page, "WORK");
        await waitFor(async () => (await count(page, "WORKING")) > worked, "the coder that left it taking its next turn");
        await working(leaving, "the mark of the coder that left it");
        assert(!(await marked(left)), "the resumed conversation is marked for the turn of the coder that left it");
        const c = await activity(leaving);
        assert(c.finished === false && c.text.endsWith("user: WORK"), `the coder that left it reads ${JSON.stringify(c)}`);
        assert((await activity(left)).finished === true, "the resumed conversation reads the turn of the coder that left it");
        await page.keyboard.press("Enter");
        await idle(leaving);
        await waitFor(async () => (await newsIDs(leaving)).some((n) => !leavingNews.includes(n)), "the news of the coder that left it", 40);
        assert((await news(leaving)).every((n) => n.url === `/coders/${leaving}`), "the news of the coder that left it links elsewhere");
      }
    });

    await run("agy's own files hold nothing of the cockpit's reader: no settings, no hooks", async () => {
      const now = fs.existsSync(settingsFile) ? fs.readFileSync(settingsFile, "utf8") : null;
      assert(now === settingsBefore, `settings.json changed: ${now}`);
      assert(!fs.existsSync(gemini("config", "hooks.json")), "a global hooks.json was written");
      assert(!fs.existsSync(path.join(dir, ".agents")), "the project got agy hooks");
    });
  } finally {
    for (const id of started.filter(Boolean)) {
      await post(page, `/coders/${id}/stop`).catch(() => {});
      await post(page, `/coders/${id}/delete`).catch(() => {});
    }
    if (assistant) await post(page, `/assistants/${assistant}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
  const anyFail = L.report("CODER-ANTIGRAVITY-TURNS", results, bag);
  await browser.close();
  process.exit(anyFail ? 1 : 0);
})();
