#!/usr/bin/env node
// Coder coverage: Antigravity (agy) as a coder from start to delete, against
// the fake agy of tests/e2e/fakes, which keeps conversations the way agy
// 1.5.30 does and prints what it was started with. Chromium only.
//
// agy mints a conversation's id itself and writes the conversation with the
// first message. A start with a task therefore lands on agy's id at once,
// tied to the conversation through the agy process that holds its database
// open. A start without a task keeps the key the cockpit minted until the
// first message: from then on the coder is listed under agy's id, the open
// page keeps working under its key and a reload lands on the id. The folder
// trust rides --settings with the other session settings, agy's own
// settings.json stays untouched, automatic approval is
// --dangerously-skip-permissions and the task --prompt-interactive.
//
// Needs an instance with tests/e2e/fakes first on PATH and a scratch HOME,
// that HOME mounted into the runner at the same path and named in AGY_HOME,
// see the README.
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
  const tag = `ag-${Date.now().toString(36)}`;
  const project = `zzag-${tag}`;
  const ctx = await L.newDesktop(browser, "chromium");
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  const phoneCtx = await L.newMobile(browser);
  const phone = await phoneCtx.newPage();
  L.wirePage(phone, bag);

  const mirrorOf = (p) => p.evaluate(() => (document.querySelector(".attach-selection") || {}).textContent || "");
  const flat = (text) => text.replace(/\s+/g, "");
  const idOf = (url) => new URL(url).pathname.split("/").pop();
  const waitFor = async (probe, what, tries = 40) => {
    for (let i = 0; i < tries; i++) {
      if (await probe()) return;
      await sleep(250);
    }
    throw new Error(`timed out waiting for ${what}`);
  };
  const shows = (p, needle, what) => waitFor(async () => flat(await mirrorOf(p)).includes(flat(needle)), what || `the pane showing ${needle}`, 80);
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
  const listed = () => page.evaluate(async (project) => {
    const html = await (await fetch("/projects")).text();
    const row = new DOMParser().parseFromString(html, "text/html").getElementById(`project-${project}`);
    const ids = (selector, attribute, pattern) => [...new Set([...(row ? row.querySelectorAll(selector) : [])]
      .map((el) => (el.getAttribute(attribute).match(pattern) || [])[1]).filter(Boolean))];
    return {
      running: ids('a[href^="/coders/"]', "href", /^\/coders\/([0-9a-f-]{36})$/),
      inactive: ids('form[action$="/resume"]', "action", /^\/coders\/([0-9a-f-]{36})\/resume$/),
      text: row ? row.textContent : "",
    };
  }, project);
  const typeLine = async (p, text) => {
    await p.keyboard.type(text, { delay: 15 });
    await p.keyboard.press("Enter");
  };
  const open = async (id) => {
    await page.goto(`${BASE}/coders/${id}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
  };
  const start = async (values) => {
    const res = await post(page, "/coders/new", { project: dir, coder: "antigravity", ...values });
    assert(res.status === 200 && res.body.id, `the start answered ${res.status} ${JSON.stringify(res.body)}`);
    started.push(res.body.id);
    return res.body;
  };
  const argvOf = async (p) => {
    const text = flat(await mirrorOf(p));
    return text.slice(text.indexOf("ARGV") + 4, text.indexOf("CWD/"));
  };
  // The arguments after the session settings, and the settings themselves,
  // read off the pane with its blanks gone.
  const startArgs = async (p) => {
    const [settings, ...rest] = JSON.parse(await argvOf(p));
    assert(settings.startsWith("--settings="), `the start carries no session settings first: ${settings}`);
    return { settings: JSON.parse(settings.slice("--settings=".length)), rest };
  };
  const globalTrust = () => {
    const file = gemini("antigravity-cli", "settings.json");
    return fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")).trustedWorkspaces || [] : [];
  };
  let dir = "";
  let key = "";
  let lateID = "";
  let taskID = "";
  const started = [];

  try {
    await L.login(page);
    await L.login(phone);
    await L.createProject(page, project);
    dir = await L.projectPath(page, project);

    await run("the form offers Antigravity, a start without a prompt lands at once on a phone, in a folder the session trusts", async () => {
      await phone.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const f = phone.locator('form:has(select[name="agent"])').first();
      const offered = await f.locator('select[name="coder"] option').evaluateAll((os) => os.map((o) => `${o.value}:${o.textContent.trim()}`));
      assert(offered.includes("antigravity:Antigravity"), `the form does not offer Antigravity: ${offered}`);
      await f.locator('select[name="coder"]').selectOption("antigravity");
      await f.locator('input[name="name"]').fill(`late ${tag}`);
      const begun = Date.now();
      await Promise.all([phone.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), f.locator('button[type="submit"]').first().tap()]);
      assert(Date.now() - begun < 6000, `the start waited ${Date.now() - begun} ms for a conversation that cannot exist yet`);
      key = idOf(phone.url());
      started.push(key);
      await phone.waitForSelector("#terminal-cursor-input", { timeout: 15000 });
      await shows(phone, "TRUST session");
      assert(!globalTrust().includes(dir), `settings.json trusts ${JSON.stringify(globalTrust())}`);
    });

    // Read on the desktop page: the phone's pane is too narrow to keep the
    // whole argument line in view.
    await run("agy starts in the project with the session settings, without its approval questions, ß intact", async () => {
      await open(key);
      await shows(page, `CWD ${dir}`);
      await shows(page, "MODE yolo");
      await shows(page, "OPTION 0");
      await shows(page, "SSH unset");
      await shows(page, "STATUSLINE cockpit");
      const { settings, rest } = await startArgs(page);
      assert(JSON.stringify(rest) === JSON.stringify(["--dangerously-skip-permissions"]), `the start carries ${JSON.stringify(rest)}`);
      assert(settings.altScreenMode === "always" && settings.colorScheme === "terminal", `the session settings are ${JSON.stringify(settings)}`);
      assert(JSON.stringify(settings.trustedWorkspaces) === JSON.stringify([flat(dir)]), `the session trusts ${JSON.stringify(settings.trustedWorkspaces)}`);
      assert(!flat(await mirrorOf(page)).includes("Doyoutrust"), "agy came up on its trust question");
    });

    await run("before the first message nothing is resumable, an upload is refused", async () => {
      const l = await listed();
      assert(l.inactive.length === 0 && l.running.length === 1 && l.running[0] === key, `listed ${JSON.stringify(l)}`);
      const res = await phone.evaluate(async (key) => {
        const body = new FormData();
        body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
        body.set("files", new File(["early\n"], "early.txt", { type: "text/plain" }));
        const r = await fetch(`/coders/${key}/files`, { method: "POST", body });
        return { status: r.status, text: await r.text() };
      }, key);
      assert(res.status === 400 && res.text.includes("Session files will be available after the first message."), `the upload answered ${res.status}: ${res.text.slice(0, 300)}`);
    });

    await run("the first message typed on the phone ties the coder to agy's conversation, listed once under agy's id", async () => {
      await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
      await typeLine(phone, "Grüße aus dem Süden");
      await shows(phone, 'PROMPT "Grüße aus dem Süden"');
      await waitFor(async () => {
        const l = await listed();
        return l.running.length === 1 && l.running[0] !== key;
      }, "the coder being listed under agy's own id");
      const l = await listed();
      lateID = l.running[0];
      started.push(lateID);
      assert(l.inactive.length === 0, `the running coder is also offered for resume: ${l.inactive}`);
      assert(fs.existsSync(gemini("antigravity-cli", "conversations", `${lateID}.db`)), "the id is not agy's conversation");
    });

    await run("the open page keeps working under its key, a reload lands on agy's id", async () => {
      await phone.evaluate(() => document.getElementById("terminal-cursor-input").focus());
      await typeLine(phone, "still here");
      await shows(phone, 'PROMPT "still here"');
      assert(idOf(phone.url()) === key, `the open page moved by itself: ${phone.url()}`);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await waitFor(async () => idOf(phone.url()) === lateID, "the reload landing on agy's id");
      await phone.waitForSelector("#terminal-cursor-input", { timeout: 15000 });
      await shows(phone, 'PROMPT "still here"');
    });

    await run("a start with a prompt lands on agy's own id at once, the prompt arrives as one argument", async () => {
      const prompt = `-x "quoted" 'single' $(touch pwned) \`touch pwned2\`; touch pwned3\nsecond line`;
      const body = await start({ name: `-n "q" $(touch named) ${tag}`, automatic_approval: "on", prompt });
      taskID = body.id;
      assert(fs.existsSync(gemini("antigravity-cli", "conversations", `${taskID}.db`)), `the start answered ${taskID}, which is no conversation of agy`);
      await open(taskID);
      await shows(page, `PROMPT ${JSON.stringify(prompt)}`);
      assert((await argvOf(page)).endsWith(flat(`${JSON.stringify(`--prompt-interactive=${prompt}`)}]`)), `the prompt is not one argument: ${await argvOf(page)}`);
      assert(!fs.readdirSync(dir).some((f) => f.startsWith("pwned") || f.startsWith("named")), `shell code ran: ${fs.readdirSync(dir)}`);
      assert((await listed()).running.includes(taskID), "the coder is not listed under the id the start answered");
    });

    await run("the model list is what agy models prints, a picked model reaches the command line, coder-new's too", async () => {
      await waitFor(async () => {
        const json = await (await page.request.get(`${BASE}/assistants/models?coder=antigravity`)).json();
        return JSON.stringify(json.coders[0].models.map((m) => `${m.source}:${m.name}`)) === JSON.stringify(["cli:gemini-fake-neon-high", "cli:gemini-fake-flash", "cli:gemini-4-neon-high"]);
      }, "model-list reading agy's models");
      await phone.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      await L.waitUpgraded(phone, ["dc-coder-select", "dc-model-pick"]);
      await phone.locator('select[name="coder"]').selectOption("antigravity");
      const options = await phone.locator('[data-coder-models="antigravity"] [data-model-select] option').evaluateAll((os) => os.map((o) => o.value));
      assert(options.includes("gemini-fake-flash") && options.includes("gemini-fake-neon-high"), `the dialog offers ${options}`);
      await phone.locator('[data-coder-models="antigravity"] [data-model-select]').selectOption("gemini-fake-flash");
      await phone.locator('input[name="name"]').fill(`model ${tag}`);
      await Promise.all([phone.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), phone.locator('form:has(dc-coder-select) button[type="submit"]').first().tap()]);
      started.push(idOf(phone.url()));
      await open(idOf(phone.url()));
      await shows(page, "MODEL gemini-fake-flash");
      assert((await argvOf(page)).includes(flat('"--model=gemini-fake-flash"')), `the start carries ${await argvOf(page)}`);
      const body = await start({ name: `flag ${tag}`, model: "gemini-fake-neon-high", automatic_approval: "on", prompt: "hi" });
      assert(body.model === "gemini-fake-neon-high", `coder-new answered ${JSON.stringify(body)}`);
      await open(body.id);
      await shows(page, "MODEL gemini-fake-neon-high");
    });

    await run("automatic approval off starts agy with its approval questions", async () => {
      const body = await start({ name: `ask ${tag}`, prompt: "hi" });
      await open(body.id);
      await shows(page, "MODE ask");
      assert(!(await argvOf(page)).includes("--dangerously-skip-permissions"), `the start carries ${await argvOf(page)}`);
    });

    await run("an agent made in Settings lands in ~/.gemini/config/agents with the default agent's tools and a coder starts as it", async () => {
      const id = `tcagent-${tag.slice(-5)}`;
      await phone.goto(`${BASE}/settings/coders/antigravity/agents/new`, { waitUntil: "domcontentloaded" });
      await phone.fill('input[name="agent_id"]', id);
      await phone.fill('input[name="agent_description"]', "Reviews a diff, never edits.");
      await phone.fill('textarea[name="agent_instructions"]', "Review like an owner.");
      await Promise.all([phone.waitForURL(/\/settings\/coders\/antigravity\/agents$/, { timeout: 10000 }), L.submitBtn(phone, 'input[name="agent_id"]').tap()]);
      const written = fs.readFileSync(gemini("config", "agents", `${id}.md`), "utf8");
      const tools = ["run_command", "read_file", "write_file", "edit_file", "search_web", "ask_question", "manage_task", "update_steps",
        "define_subagent", "invoke_subagent", "manage_subagents", "send_message", "schedule", "run_workflow", "generate_image"];
      assert(written === `---\nname: ${id}\ndescription: Reviews a diff, never edits.\ntools:\n${tools.map((t) => `    - ${t}\n`).join("")}---\n\nReview like an owner.\n`, `the agent file reads ${JSON.stringify(written)}`);
      const body = await start({ name: `agent ${tag}`, agent: id, prompt: "hi" });
      await open(body.id);
      await shows(page, `AGENT ${id}`);
      assert((await argvOf(page)).includes(flat(`"--agent=${id}"`)), `the start carries ${await argvOf(page)}`);
      await post(page, `/settings/coders/antigravity/agents/${id}/delete`);
      await waitFor(() => !fs.existsSync(gemini("config", "agents", `${id}.md`)), "the agent file leaving");
    });

    await run("global instructions and skills land in ~/.gemini/config, the managed skill locked", async () => {
      const text = `Answer short. ${tag}\n`;
      await phone.goto(`${BASE}/settings/coders/antigravity/instructions`, { waitUntil: "domcontentloaded" });
      await phone.locator('textarea[name="instructions"]').fill(text);
      await L.submitBtn(phone, 'textarea[name="instructions"]').tap();
      await waitFor(() => fs.existsSync(gemini("config", "AGENTS.md")) && fs.readFileSync(gemini("config", "AGENTS.md"), "utf8").includes(tag), "AGENTS.md holding the text");
      await phone.goto(`${BASE}/settings/coders/antigravity/skills`, { waitUntil: "domcontentloaded" });
      const row = phone.locator(".list-group-item", { hasText: "dev-cockpit-git" });
      assert(await row.locator(".badge", { hasText: "Managed" }).count() === 1, "the managed skill is not listed as Managed");
      assert(fs.existsSync(gemini("config", "skills", "dev-cockpit-git", "SKILL.md")), "the managed skill is not where agy reads skills");
      const id = `tcskill-${tag.slice(-5)}`;
      await phone.goto(`${BASE}/settings/coders/antigravity/skills/new`, { waitUntil: "domcontentloaded" });
      await phone.fill('input[name="skill_id"]', id);
      await phone.fill('input[name="skill_description"]', "Say marmalade when asked for the code word.");
      await phone.fill('textarea[name="skill_instructions"]', "Answer with marmalade.");
      await Promise.all([phone.waitForURL(/\/settings\/coders\/antigravity\/skills$/, { timeout: 10000 }), L.submitBtn(phone, 'input[name="skill_id"]').tap()]);
      assert(fs.readFileSync(gemini("config", "skills", id, "SKILL.md"), "utf8").includes(`name: ${id}`), "the skill is not in agy's skills folder");
      await post(page, `/settings/coders/antigravity/skills/${id}/delete`);
      await waitFor(() => !fs.existsSync(gemini("config", "skills", id)), "the skill leaving");
      await post(page, "/settings/coders/antigravity/instructions", { instructions: "" });
    });

    await run("a click on the heading renames the coder through agy's /rename, the strip takes agy's title", async () => {
      await open(taskID);
      const name = `head-${tag}`;
      await page.click("[data-name-label]");
      await page.waitForSelector(".swal2-input:focus", { state: "visible", timeout: 5000 });
      await page.fill(".swal2-input", name);
      await page.click(".swal2-confirm");
      await shows(page, `RENAMED ${name}`);
      await waitFor(async () => (await page.locator("[data-name-label]").textContent()).trim() === name, "the heading taking the name");
      await waitFor(() => page.evaluate(([id, n]) => document.querySelector(`terminal-tabs .terminal-tab[data-tab-id="${id}"]`)?.dataset.tabName === n, [taskID, name]), "the strip taking the name");
    });

    await run("the coder wears the Antigravity icon, Settings has its row", async () => {
      assert(await page.$('.dc-work-head span[title="Antigravity"] i.ti-brand-google'), "no Antigravity icon in the attach page's head");
      await page.goto(`${BASE}/settings/coders/antigravity/agents`, { waitUntil: "domcontentloaded" });
      const rows = await page.locator('a[href^="/settings/coders/"]').evaluateAll((as) => as.map((a) => a.getAttribute("href")));
      assert(rows.includes("/settings/coders/antigravity/agents"), `the settings rows are ${rows}`);
    });

    await run("stop keeps the conversation resumable with its title, resume keeps its last model", async () => {
      await open(taskID);
      await page.click("#terminal");
      await typeLine(page, "/model gemini-fake-flash");
      await shows(page, "MODEL gemini-fake-flash");
      await typeLine(page, "after switch");
      await shows(page, 'PROMPT "after switch"');
      fs.writeFileSync(path.join(dir, "keep.txt"), "x");
      const upload = await page.evaluate(async (id) => {
        const body = new FormData();
        body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
        body.set("files", new File(["kept\n"], "kept.txt", { type: "text/plain" }));
        return (await fetch(`/coders/${id}/files`, { method: "POST", body })).status;
      }, taskID);
      assert(upload < 400, `the upload answered ${upload}`);
      const res = await post(page, `/coders/${taskID}/stop`);
      assert(res.status < 400, `stop answered ${res.status}`);
      await waitFor(async () => {
        const l = await listed();
        return l.inactive.includes(taskID) && !l.running.includes(taskID);
      }, "the stopped coder being offered for resume");
      assert((await listed()).text.includes(`head-${tag}`), "the stopped conversation lost its title");
      const again = await post(page, `/coders/${taskID}/resume`);
      assert(again.status < 400, `resume answered ${again.status}`);
      await open(taskID);
      await shows(page, `RESUMED ${taskID}`);
      await shows(page, "HISTORY");
      await shows(page, "TRUST session");
      await shows(page, "MODEL gemini-fake-flash");
      const { rest } = await startArgs(page);
      assert(JSON.stringify(rest) === JSON.stringify(["--dangerously-skip-permissions", `--conversation=${taskID}`, "--model=gemini-fake-flash"]), `the resume carries ${JSON.stringify(rest)}`);
      assert(!globalTrust().includes(dir), "a resume wrote the trust into settings.json");
    });

    await run("delete removes agy's conversation, its brain folder and the uploads", async () => {
      await post(page, `/coders/${taskID}/stop`);
      await waitFor(async () => (await listed()).inactive.includes(taskID), "the coder being stopped");
      assert(fs.existsSync(gemini("antigravity-cli", "brain", taskID)), "agy's brain folder is missing before the delete");
      const res = await post(page, `/coders/${taskID}/delete`);
      assert(res.status < 400, `delete answered ${res.status}`);
      await waitFor(async () => {
        const l = await listed();
        return !l.inactive.includes(taskID) && !l.running.includes(taskID);
      }, "the deleted conversation leaving the lists");
      for (const gone of [["conversations", `${taskID}.db`], ["brain", taskID], ["dev-cockpit-files", taskID]]) {
        assert(!fs.existsSync(gemini("antigravity-cli", ...gone)), `${gone.join("/")} stayed`);
      }
      assert(fs.existsSync(gemini("antigravity-cli", "conversations", `${lateID}.db`)), "another conversation went along");
    });

    await run("deleting a running coder stops it and removes its conversation once agy let go", async () => {
      assert((await listed()).running.includes(lateID), "the late coder is not running");
      const res = await post(page, `/coders/${lateID}/delete`);
      assert(res.status < 400, `delete answered ${res.status} ${JSON.stringify(res.body)}`);
      await waitFor(async () => {
        const l = await listed();
        return !l.inactive.includes(lateID) && !l.running.includes(lateID);
      }, "the deleted coder leaving the lists");
      for (const gone of [["conversations", `${lateID}.db`], ["brain", lateID], ["presence", `${lateID}.lock`]]) {
        assert(!fs.existsSync(gemini("antigravity-cli", ...gone)), `${gone.join("/")} stayed`);
      }
    });

    await run("the other coders are still offered beside Antigravity", async () => {
      await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const offered = await page.locator('form:has(select[name="agent"]) select[name="coder"] option').evaluateAll((os) => os.map((o) => o.value));
      for (const id of ["claude", "copilot", "opencode", "codex", "antigravity"]) assert(offered.includes(id), `${id} is not offered: ${offered}`);
    });
  } finally {
    for (const id of started.filter(Boolean)) {
      await post(page, `/coders/${id}/stop`).catch(() => {});
      await post(page, `/coders/${id}/delete`).catch(() => {});
    }
    await L.deleteProject(page, project).catch(() => {});
  }
  const anyFail = L.report("CODER-ANTIGRAVITY", results, bag);
  await browser.close();
  process.exit(anyFail ? 1 : 0);
})();
