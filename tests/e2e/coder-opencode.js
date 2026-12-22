// Coder coverage: the session create + attach path with the opencode coder
// picked in the new-session form. Needs the opencode CLI on the host. What is
// special about opencode is the session: its TUI has no flag for a name, a
// model or an agent, so every start creates the session over opencode's server
// API and opens it, and a task waits in the session until a plugin starts it.
// Both paths have to end on a /coders/ses_… URL, a tab that stays on the
// cockpit's temp key means that failed. The line under opencode's input names
// the agent and the model, both have to be the picked ones with the task sent
// once, and still after a resume. Without a pick the task has to run on the
// model the input shows. The picks need opencode's free models, which
// need no login. Model answers are checked softly, the rest is hard. Run
// against a throwaway instance with an isolated XDG_DATA_HOME, the sessions
// land in opencode's global database.
const { chromium } = require("playwright-core");
const L = require("./lib");
const { assert, sleep } = L;

(async () => {
  const browser = await chromium.launch({ args: ["--no-sandbox"] });
  const bag = { consoleErrors: [], pageErrors: [] };
  const { results, run } = L.makeRunner();
  const tag = `oc-${Date.now().toString(36)}`;
  const project = `zztc-${tag}`;
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  let sessionUrl = null;
  let taskUrl = null;
  let pickUrl = null;
  let defaultUrl = null;
  const agent = `tcagent${tag.slice(-4)}`;
  const agents = `${L.BASE}/settings/coders/opencode/agents`;
  let model = null;
  const mirror = () => page.evaluate(() => (document.querySelector(".attach-selection") || {}).textContent || "");

  // The page renders no task field, the assistant's create posts it as
  // `prompt` into the same handler: the runner rides that same POST.
  const taskForm = () => page.locator('form:has(select[name="agent"])').first();
  const openForm = async (name) => {
    await page.goto(`${L.BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
    const f = taskForm();
    await f.locator('input[name="name"]').fill(name);
    await f.locator('select[name="coder"]').selectOption("opencode");
    return f;
  };
  const submitTask = async (task) => {
    const f = taskForm();
    await f.evaluate((form, value) => {
      const input = document.createElement("input");
      input.type = "hidden";
      input.name = "prompt";
      input.value = value;
      form.appendChild(input);
    }, task);
    await Promise.all([
      page.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 30000 }),
      f.locator('button[type="submit"]').first().click(),
    ]);
  };

  try {
    await L.login(page);
    await run("opencode: a session without a task lands on opencode's own id", async () => {
      await L.createProject(page, project);
      sessionUrl = await L.createSession(page, project, `tcoc-${tag.slice(-4)}`, "opencode");
      const id = new URL(sessionUrl).pathname.split("/").pop();
      assert(id.startsWith("ses"), `the pane kept the temp key, pre-create or promote failed: ${id}`);
      const missing = await L.waitUpgraded(page, [
        "terminal-attach", "terminal-input", "terminal-scroll-zone", "terminal-direction-pad",
        "terminal-setting-select", "coder-file-upload",
      ], 12000);
      assert(missing.length === 0, `not upgraded: ${missing}`);
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
    });

    await run("opencode: the TUI comes up in the pane", async () => {
      let text = "";
      let ready = false;
      for (let i = 0; i < 40; i++) {
        await sleep(1000);
        text = await mirror();
        if (/ctrl\+p commands/.test(text)) { ready = true; break; }
      }
      assert(ready, `opencode UI not visible, mirror tail: ${text.slice(-200)}`);
    }, { soft: true });

    // Insert hands opencode the path as one paste with a space on either side,
    // quoted for the space in its name, and never Enter, the dialog stays and
    // closing it hands the terminal the focus. The empty input
    // takes it as text, text already there stays around the cursor. The input
    // wraps between its border marks and shares its rows with the sidebar, so
    // the pane is read without whitespace and marks, at the path's two ends.
    await run("opencode: Insert pastes a file's path quoted into the input, nothing submits, the dialog stays, closing it focuses the terminal", async () => {
      for (let i = 0; i < 90 && !/ctrl\+p commands/.test(await mirror()); i++) await sleep(1000);
      const flat = async () => (await mirror()).replace(/[\s┃]+/g, "");
      const name = `in sert_${tag.slice(-4)}.txt`;
      await page.click(".attach-desktop .coder-files-button");
      await L.modalShown(page, "coder-files-modal");
      await page.setInputFiles('#coder-files-modal input[type="file"][name="files"]', [{ name, mimeType: "text/plain", buffer: Buffer.from("insert\n") }]);
      const row = page.locator("#coder-files-modal .list-group-item", { hasText: name });
      await row.locator("[data-insert-file-path]").waitFor({ state: "visible", timeout: 15000 });
      const path = await row.locator("[data-copy-file-path]").getAttribute("data-copy-file-path");
      const end = `/${name.replace(/\s+/g, "")}'`;
      const sent = [];
      const watch = (r) => { if (/\/input$/.test(r.url()) && r.method() === "POST") sent.push(JSON.stringify({ items: r.postDataJSON().items })); };
      const insert = async () => {
        sent.length = 0;
        if (!(await page.locator("#coder-files-modal").isVisible())) {
          await page.click(".attach-desktop .coder-files-button");
          await L.modalShown(page, "coder-files-modal");
          await sleep(400);
        }
        await row.locator("[data-insert-file-path]").click();
        await row.locator("[data-insert-file-path] .ti-check").waitFor({ state: "visible", timeout: 3000 });
        assert(await page.locator("#coder-files-modal .modal-content").isVisible(), "the dialog closed on Insert");
        await page.click("#coder-files-modal .btn-close");
        await page.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
        await sleep(2500);
      };
      const want = JSON.stringify({ items: [{ paste: ` '${path}' ` }] });
      const focused = () => page.evaluate(() => document.activeElement?.matches(".xterm-helper-textarea") && !!document.activeElement.closest("#terminal"));
      page.on("request", watch);
      try {
        await insert();
        assert(sent.length === 1 && sent[0] === want, `Insert sent ${JSON.stringify(sent)}, wanted ${want}`);
        assert(await focused(), "the terminal does not have the focus after Insert and close");
        assert((await flat()).includes(end), `the path is not in opencode's input: ${JSON.stringify((await mirror()).slice(-600))}`);
        await page.keyboard.press("Control+C");
        await sleep(800);
        assert(!(await flat()).includes(end), "Ctrl+C left the path in the input");
        await page.keyboard.type("abc def", { delay: 40 });
        for (let i = 0; i < 4; i++) await page.keyboard.press("ArrowLeft");
        await sleep(800);
        await insert();
        assert(sent.length === 1 && sent[0] === want, `the second Insert sent ${JSON.stringify(sent)}`);
        const around = await flat();
        assert(around.includes("abc'/") && around.includes(`${end}def`), `the path did not land at the cursor: ${JSON.stringify((await mirror()).slice(-600))}`);
        assert(await focused(), "the terminal does not have the focus after the second Insert and close");
        await page.keyboard.press("Control+C");
        await sleep(800);
      } finally {
        page.off("request", watch);
      }
    });

    await run("opencode: stop session redirects", async () => {
      await L.stopSession(page, sessionUrl);
      sessionUrl = null;
    });

    await run("opencode: a session with a task lands on opencode's own id too", async () => {
      await openForm(`tcot-${tag.slice(-4)}`);
      await submitTask("say just: ok");
      taskUrl = page.url();
      const id = new URL(taskUrl).pathname.split("/").pop();
      assert(id.startsWith("ses"), `the pane kept the temp key, the promote missed the fresh session: ${id}`);
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
    });

    await run("opencode: the task reaches the session", async () => {
      let text = "";
      let seen = false;
      for (let i = 0; i < 40; i++) {
        await sleep(1000);
        text = await mirror();
        if (text.includes("say just: ok")) { seen = true; break; }
      }
      assert(seen, `the task is not on the screen, mirror tail: ${text.slice(-200)}`);
    }, { soft: true });

    // Without free messages the turn fails, which ends it too.
    await run("opencode: the record says the turn is over, the copy view shows task and answer", async () => {
      const id = new URL(taskUrl).pathname.split("/").pop();
      let activity = {};
      for (let i = 0; i < 90 && !activity.finished; i++) {
        await sleep(1000);
        activity = await (await page.request.get(`${L.BASE}/coders/${id}/activity`)).json();
      }
      assert(activity.finished, `the turn never ended: ${JSON.stringify(activity)}`);
      const failed = activity.text.includes("\nthe turn failed");
      assert(activity.text.startsWith("user: say just: ok\n") && (failed || activity.text.includes("\ncoder: ")), `the reading: ${JSON.stringify(activity.text)}`);
      await page.click(".attach-desktop [data-terminal-copy]");
      await page.waitForSelector("[data-copy-log] [data-message-id]", { timeout: 10000 });
      const shown = await page.$$eval("[data-copy-log] [data-message-id]", (all) => all.map((m) => [m.dataset.role, m.innerText]));
      assert(shown[0][0] === "user" && shown[0][1].includes("say just: ok"), `the task is no bubble: ${JSON.stringify(shown)}`);
      assert(failed || (shown.length === 2 && shown[1][0] === "coder"), `the answer is no bubble: ${JSON.stringify(shown)}`);
      await page.click("[data-copy-close]");
      return failed ? "the turn failed, no answer to show" : "";
    });

    // The last bordered lines are the input with its agent and model, what
    // stands above them is the conversation. Once the day's free messages are
    // used up opencode puts the sent task back into the input by itself.
    const parts = async () => {
      const lines = (await mirror()).split("\n");
      const box = lines.map((l, i) => (/^\s*┃/.test(l) ? i : -1)).filter((i) => i >= 0).slice(-4);
      return { thread: lines.slice(0, box[0]).join("\n"), box: box.map((i) => lines[i]).join("\n") };
    };
    const inputBox = async () => (await parts()).box;
    const onPicks = async (what) => {
      let box = "";
      for (let i = 0; i < 40; i++) {
        box = await inputBox();
        if (box.toLowerCase().includes(agent) && box.includes(model.label)) return box;
        await sleep(500);
      }
      throw new Error(`${what}: opencode does not stand on ${agent} and ${model.label}: ${JSON.stringify(box)}`);
    };
    const task = "-say just: picked";

    await run("opencode: a picked agent and model take the task, sent once", async () => {
      await page.goto(`${agents}/new`, { waitUntil: "domcontentloaded" });
      await page.fill('input[name="agent_id"]', agent);
      await page.fill('input[name="agent_description"]', "throwaway");
      await page.fill('textarea[name="agent_instructions"]', "Answer in one word.");
      await Promise.all([page.waitForURL(/\/agents$/, { timeout: 10000 }), L.submitBtn(page, 'input[name="agent_id"]').click()]);
      const f = await openForm(`tcop-${tag.slice(-4)}`);
      // Never the first free model alone: the one opencode takes by itself
      // would pass without the pick. The label is the name opencode shows.
      const free = await f.locator("#model-opencode option").evaluateAll((all) => all.map((o) => o.value).filter((v) => /^opencode\/.*-free$/.test(v)));
      const labels = { "opencode/mimo-v2.6-flash-free": "MiMo-V2.6-Flash Free", "opencode/hy4-flash-free": "Hy4 flash Free" };
      const name = Object.keys(labels).find((v) => free.includes(v));
      assert(name, `none of the known free models is offered: ${free}`);
      model = { name, label: labels[name] };
      await f.locator("#model-opencode").selectOption(name);
      await f.locator('select[name="agent"]:enabled').selectOption(agent);
      await submitTask(task);
      pickUrl = page.url();
      assert(new URL(pickUrl).pathname.split("/").pop().startsWith("ses"), `the pane kept the temp key: ${pickUrl}`);
      await onPicks("after the start");
      await sleep(3000);
      const { thread, box } = await parts();
      const limited = /used today's free messages/.test(thread);
      assert(thread.split(task).length === 2, `the task does not stand once: ${JSON.stringify(thread.slice(0, 900))}`);
      assert(limited || !box.includes(task), "the task sits unsent in the input");
      assert(!/Switched (agent|model)/.test(thread), `opencode left the picks: ${JSON.stringify(thread.slice(0, 900))}`);
      return limited ? "opencode's free messages are used up, no answer" : "";
    });

    await run("opencode: a resumed session keeps its conversation, agent and model", async () => {
      assert(model && pickUrl, "no session on picks");
      const id = new URL(pickUrl).pathname.split("/").pop();
      await L.stopSession(page, pickUrl);
      await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
      const token = await page.getAttribute('meta[name="csrf-token"]', "content");
      const resumed = await page.request.post(`${L.BASE}/coders/${id}/resume`, { form: { csrf_token: token } });
      assert(resumed.ok(), `resume answered ${resumed.status()}`);
      await page.goto(pickUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await onPicks("after the resume");
      const { thread } = await parts();
      assert(thread.split(task).length === 2, `the conversation is not back: ${JSON.stringify(thread.slice(0, 900))}`);
    });

    // opencode's server gives a session without a model the one of the newest
    // session, here the picked one, while its TUI shows its own default.
    await run("opencode: a task without a pick runs on the model the input shows, not on the last session's", async () => {
      assert(model && pickUrl, "no session on picks");
      await openForm(`tcod-${tag.slice(-4)}`);
      await submitTask("say just: default");
      defaultUrl = page.url();
      let ran = null;
      let last = null;
      for (let i = 0; i < 120 && !ran; i++) {
        await sleep(500);
        last = await parts();
        ran = last.thread.match(/ · (\S.*?) · [\d.]+m?s\b/);
      }
      assert(ran, `the turn names no model: ${JSON.stringify(last.thread.slice(0, 900))}`);
      assert(last.box.includes(ran[1]), `the task ran on ${ran[1]}, the input shows ${JSON.stringify(last.box)}`);
      return ran[1];
    });
  } finally {
    try {
      if (pickUrl) await L.stopSession(page, pickUrl);
      if (defaultUrl) await L.stopSession(page, defaultUrl);
      if (model) await page.request.post(`${agents}/${agent}/delete`, { form: { csrf_token: await page.getAttribute('meta[name="csrf-token"]', "content") } });
      if (sessionUrl) await L.stopSession(page, sessionUrl);
      if (taskUrl) await L.stopSession(page, taskUrl);
      await L.deleteProject(page, project);
    } catch (e) { console.log("cleanup note:", e.message); }
  }

  const anyFail = L.report("PROVIDER-OPENCODE", results, bag);
  await ctx.close();
  await browser.close();
  process.exit(anyFail ? 1 : 0);
})();
