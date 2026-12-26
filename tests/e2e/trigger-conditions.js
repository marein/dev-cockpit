const L = require("./lib");
const { editorOf, writeScript, scriptLook } = require("./script-editor");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const path = require("path");

// The condition of a trigger in the browser: the form of a global trigger and
// of an assistant's, the row and the page that say what came out, by touch on
// a 390px phone and on the desktop. What it covers stands in the README's row.
//
// It needs the instance of global-triggers.js with its claude inbox mounted:
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
// It removes its triggers, its assistant and its link.

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const PROJECT = "zzcondition";
const MODAL = "dc-form-modal .modal.show";
const KIND = "#assistant-trigger-condition";
const SCRIPT = "#assistant-trigger-script";
const EDITOR = editorOf(SCRIPT);
const QUESTION = "#assistant-trigger-question";
const MODEL = "#assistant-trigger-condition-model";
const EFFORT = "#assistant-trigger-condition-effort";
const LINE = "[data-trigger-condition]";
const PAGE = "dc-trigger-history";
const NEEDS = "must name its interpreter";

const answer = (text) => `ANSWER64:${Buffer.from(text).toString("base64")}`;
// Twenty lines with tabs, a long line and quotes of both kinds. It finds
// a coder's news alone.
const LONG = [
  "#!/usr/bin/env python3",
  "# Finds a coder's news.",
  "import json",
  "import sys",
  "import time",
  "",
  "events = json.load(sys.stdin)['events']",
  "found = []",
  "for event in events:",
  "\tif event['type'] != \"coder-news\":",
  "\t\tcontinue",
  "\tname = event['name']",
  `\tfound.append(f"{name} ended its turn, “quoted” -- and this line is ${"very ".repeat(24)}long")`,
  "",
  "time.sleep(2)",
  "",
  "if not found:",
  "\tprint(\"NOTHING\")",
  "\tsys.exit(0)",
  `print("${answer("The condition found it.")}", *found)`,
  "",
].join("\n");
const NO = "#!/bin/sh\necho NOTHING\n";
const FAILS = "#!/bin/sh\necho '<b>the server is away</b>' >&2\nexit 7\n";

function ring(session) {
  const file = path.join(NOTIFY_DIR, `${Date.now()}-${Math.floor(Math.random() * 1e6)}`);
  fs.writeFileSync(`${file}.tmp`, JSON.stringify({ session_id: session, hook_event_name: "Stop" }));
  fs.renameSync(`${file}.tmp`, `${file}.json`);
}

async function waitFor(what, read, timeout = 20000) {
  const deadline = Date.now() + timeout;
  let seen;
  while (Date.now() < deadline) {
    seen = await read().catch((e) => ({ error: e.message }));
    if (seen && !seen.error) return seen;
    await sleep(100);
  }
  assert(false, `timed out waiting for ${what}, last ${JSON.stringify(seen)}`);
}

const post = (page, url, fields) => page.evaluate(async ([target, values]) => {
  const body = new URLSearchParams(values);
  body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
  const res = await fetch(target, { method: "POST", body, headers: { Accept: "application/json" } });
  const text = await res.text();
  let json = {};
  try { json = JSON.parse(text); } catch {}
  return { status: res.status, body: json, text };
}, [url, fields]);

const json = (page, url) => page.evaluate(async (target) => (await fetch(target, { headers: { Accept: "application/json" } })).json(), url);

L.runFeature("trigger-conditions", async ({ browser, page, run, mobilePage, bag }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  const phone = await mobilePage();
  for (const p of [page, phone]) p.setDefaultTimeout(10000);
  const cdp = await phone.context().newCDPSession(phone);
  const made = [];
  let link = "";
  const shot = async (name, target = phone) => { if (SHOTS_DIR) await target.screenshot({ path: path.join(SHOTS_DIR, `tc-${name}.png`) }); };

  const swipe = async (x, y, dy) => {
    const touch = (type, at) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y: at }] });
    await touch("touchStart", y);
    for (let i = 1; i <= 12; i++) {
      await touch("touchMove", y + (dy * i) / 12);
      await sleep(16);
    }
    await touch("touchEnd");
    await sleep(500);
  };
  const paste = (text) => writeScript(phone, SCRIPT, text, { touch: true });
  const opened = async () => {
    await phone.locator(`${MODAL} ${KIND}`).waitFor();
    await L.waitUpgraded(phone, ["dc-assistant-trigger"]);
    await sleep(400);
  };
  const save = async () => phone.locator(`${MODAL} .modal-footer [type=submit]`).tap();
  const closed = () => phone.locator(MODAL).waitFor({ state: "hidden" });
  const fits = (where) => phone.evaluate(() => Math.max(document.documentElement.scrollWidth, ...[...document.querySelectorAll(".modal-body, .dc-work-body, .offcanvas-body")].map((n) => n.scrollWidth))).then((wide) => assert(wide <= 390, `${where} is ${wide}px wide`));
  // refused reads the field a refusal stands at, and that the reader sees it.
  const refused = (target, at = SCRIPT) => target.evaluate((sel) => {
    const field = document.querySelector(sel);
    const says = document.querySelector(`[data-field-error="${field.name}"]`);
    const box = says.getBoundingClientRect();
    const frame = (says.closest(".modal-body") || says.closest(".dc-work-body")).getBoundingClientRect();
    return { value: field.value, red: field.classList.contains("is-invalid"), says: says.textContent, inView: box.height > 0 && box.top >= frame.top && box.bottom <= frame.bottom, alert: !!document.querySelector("[data-form-modal-error], form .alert-danger") };
  }, at);
  // line reads the condition's line below a root, as it shows.
  const line = (target, root) => target.evaluate(([base, sel]) => {
    const el = document.querySelector(`${base} ${sel}`);
    if (!el?.getClientRects().length) return null;
    const probe = document.createElement("span");
    probe.className = "text-danger";
    el.before(probe);
    const red = getComputedStyle(probe).color;
    probe.remove();
    return {
      stand: el.dataset.triggerCondition,
      running: "triggerConditionRunning" in el.dataset,
      text: el.children[1].textContent.trim(),
      red: getComputedStyle(el).color === red,
      iconRuns: !!document.querySelector(`${base} [data-assistant-working="condition"].working`),
      at: !!el.querySelector("dc-time")?.textContent.trim(),
    };
  }, [root, LINE]);
  const listed = async (id, list) => (await json(page, list)).triggers.find((t) => t.id === id);

  await L.createProject(page, PROJECT).catch(() => {});
  const coder = (await post(page, "/coders/new", { name: "watched", project: await L.projectPath(page, PROJECT), coder: "claude", automatic_approval: "on", prompt: "Write the README." })).body.id;
  const owner = (await post(page, "/assistants/new", { form: "new", coder: "claude" })).body.id;
  assert(coder && owner, "no coder or no assistant to run with");
  let id = "";

  await run("the form of a global trigger starts on None, Script opens the field with a script and the event's example", async () => {
    const seed = (await post(page, "/triggers", { form: "new", event: "compose-done", task: "x", coder: "claude", model: "cli" })).body.id;
    made.push(["/triggers", seed]);
    await phone.goto(`${BASE}/triggers/${seed}`, { waitUntil: "domcontentloaded" });
    assert(await phone.locator(`${PAGE} ${LINE}`).count() === 0, "a trigger without a condition shows one");
    await L.waitUpgraded(phone, ["dc-form-modal"]);
    await phone.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
    await phone.locator('dc-ctx-sheet button[data-ctx-area="triggers"]').tap();
    await phone.locator("dc-ctx-sheet [data-global-trigger-new]").tap();
    await opened();
    const options = await phone.$$eval(`${KIND} option`, (els) => els.map((el) => `${el.textContent}${el.selected ? "*" : ""}`));
    assert(options.join() === "None*,Script,AI", `Condition offers ${options}`);
    assert(await phone.locator("#assistant-trigger-condition-hint").innerText() === "Decides whether the task starts. What it writes is passed on to the task.", "another sentence stands under Condition");
    assert(!await phone.locator(SCRIPT).isVisible() && !await phone.locator(EDITOR).count(), "the script shows under None");
    await phone.selectOption(KIND, "script");
    await phone.locator(EDITOR).waitFor();
    const field = await phone.locator(EDITOR).evaluate((el, sel) => {
      const text = document.querySelector(sel);
      const scroller = el.closest(".cm-scroller");
      return { mono: /mono/i.test(getComputedStyle(el).fontFamily), attrs: ["autocorrect", "autocapitalize", "spellcheck"].map((name) => el.getAttribute(name)).join(), text: ["autocorrect", "autocapitalize", "spellcheck", "autocomplete"].map((name) => text.getAttribute(name)).join(), value: text.value, whole: scroller.scrollHeight <= scroller.clientHeight + 2 };
    }, SCRIPT);
    assert(field.mono && field.attrs === "off,off,false" && field.text === "off,off,false,off" && field.value.startsWith("#!/usr/bin/env bash\n") && field.whole, `the field is ${JSON.stringify(field)}`);
    const example = phone.locator("[data-trigger-example]:visible");
    assert(await example.count() === 0, "the example is unfolded");
    await phone.locator("[data-trigger-examples] summary").tap();
    const types = [];
    for (const event of ["cron", "job-done", "coder-news", "compose-failed", "forge-review-comment"]) {
      await phone.selectOption("#assistant-trigger-event", event);
      assert(await example.count() === 1, `${await example.count()} examples show for ${event}`);
      const shown = JSON.parse(await example.innerText());
      assert(Object.keys(shown).join() === "lastRun,events" && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(shown.lastRun) && shown.events.length === 1, `the example of ${event} is ${JSON.stringify(shown)}`);
      const [input] = shown.events;
      types.push(input.type);
      if (event === "forge-review-comment") assert(input.author && input.changeRequest.number, "the review comment lacks its fields");
    }
    assert(types.join() === "cron,job-done,coder-news,compose-failed,forge-review-comment", `the examples are ${types}`);
    await fits("the form");
    await phone.selectOption("#assistant-trigger-event", "coder-news");
    await phone.locator("[data-trigger-examples] summary").tap();
  });

  await run("a pasted script survives the switch, a swipe over it moves the form, a refusal stands at the field", async () => {
    await paste(LONG);
    assert(await phone.inputValue(SCRIPT) === LONG, "the paste changed the script");
    await shot("form");
    const top = () => phone.locator(".modal-body").evaluate((el) => el.scrollTop);
    const before = await top();
    await swipe(195, 560, -320);
    assert(await top() > before + 100, `a swipe over the script moved the form from ${before} to ${await top()}`);
    await phone.selectOption(KIND, "none");
    assert(!await phone.locator(SCRIPT).isVisible() && !await phone.locator(EDITOR).isVisible() && !await phone.locator("[data-trigger-examples]").isVisible(), "None leaves the script's fields");
    await phone.selectOption(KIND, "script");
    assert(await phone.inputValue(SCRIPT) === LONG && await phone.locator(EDITOR).isVisible(), "the switch lost the script");
    await phone.fill("#assistant-trigger-name", "Watch");
    await phone.fill("#assistant-trigger-task", "Say what it found.");
    await phone.selectOption("#assistant-trigger-runs-on", "claude");
    await phone.waitForFunction(() => !document.querySelector("[data-trigger-picks] select").disabled);
    await phone.fill("#assistant-trigger-batch", "0");
    await paste("echo “hi”\n");
    await save();
    const got = await waitFor("the refusal", async () => { const r = await refused(phone); return r.red && r; });
    assert(got.says.includes(NEEDS) && got.inView && !got.alert && got.value === "echo “hi”\n", `the refusal is ${JSON.stringify(got)}`);
    const look = await scriptLook(phone, SCRIPT);
    assert(look.editor && look.red && look.invalid, `the refused editor is ${JSON.stringify(look)}`);
    await shot("refused");
    await paste(LONG);
    assert(!(await refused(phone)).red && !(await scriptLook(phone, SCRIPT)).red, "the error stays while it is fixed");
    await save();
    await phone.waitForURL((url) => /^\/triggers\/[0-9a-f-]{36}$/.test(url.pathname) && !url.pathname.endsWith(made[0][1]));
    id = phone.url().split("/").pop();
    made.push(["/triggers", id]);
    const kept = await json(page, `/assistants/triggers/${id}/condition`);
    assert(kept.script === LONG, "another script is stored");
    const stand = await line(phone, PAGE);
    assert(stand.stand === "new" && stand.text === "Condition not run yet" && !stand.at, `a new one says ${JSON.stringify(stand)}`);
  });

  await run("typing at the end of a long script or task leaves the form where it stands, on the phone and the desktop", async () => {
    const jumps = [];
    for (const [target, where] of [[await phone.context().newPage(), "phone"], [await page.context().newPage(), "desktop"]]) {
      await target.goto(`${BASE}/triggers?form=new`, { waitUntil: "domcontentloaded" });
      await L.waitUpgraded(target, ["dc-assistant-trigger"]);
      await target.selectOption(KIND, "script");
      const task = "#assistant-trigger-task";
      await writeScript(target, SCRIPT, LONG);
      await target.fill(task, "One more line.\n".repeat(14));
      for (const [field, typed] of [[`${SCRIPT} + dc-script-field .cm-editor`, EDITOR], [task, task]]) {
        await target.focus(typed);
        await target.keyboard.press("Control+End");
        // Each place brings the end of the field to another height of the form.
        for (let part = 0.2; part < 0.95; part += 0.1) {
          await target.evaluate(([sel, share]) => {
            const el = document.querySelector(sel);
            const box = el.closest(".dc-work-body");
            const frame = box.getBoundingClientRect();
            box.scrollTo({ top: box.scrollTop + el.getBoundingClientRect().bottom - frame.top - frame.height * share, behavior: "instant" });
          }, [field, part]);
          await sleep(80);
          const top = () => target.locator(field).evaluate((el) => Math.round(el.getBoundingClientRect().top));
          const before = await top();
          await target.keyboard.type("x");
          await sleep(80);
          const after = await top();
          if (Math.abs(after - before) > 1) jumps.push(`${where} ${field} ${before} to ${after}`);
        }
      }
      await target.close();
    }
    assert(!jumps.length, `the field moved: ${jumps.join(", ")}`);
  });

  await run("the page and the row show the condition running and met without a reload, the task reads what it found", async () => {
    await page.goto(`${BASE}/triggers`, { waitUntil: "domcontentloaded" });
    const row = `.dc-app > .dc-ctx [data-global-trigger-row="${id}"]`;
    ring(coder);
    for (const [target, root] of [[phone, PAGE], [page, row]]) {
      const got = await waitFor("the run", async () => { const l = await line(target, root); return l?.running && l; });
      assert(got.text === "Condition running" && got.iconRuns && !got.red, `while it runs it says ${JSON.stringify(got)}`);
    }
    await shot("running");
    for (const [target, root] of [[phone, PAGE], [page, row]]) {
      const got = await waitFor("the answer", async () => { const l = await line(target, root); return l?.stand === "answered" && !l.running && l; });
      assert(got.text === "Condition met" && got.at && !got.red && !got.iconRuns, `a condition that is met says ${JSON.stringify(got)}`);
    }
    await phone.locator(`${PAGE} [data-assistant-message]`, { hasText: "The condition found it." }).waitFor();
    await shot("met");
  });

  const change = async (script) => {
    await phone.locator(`${PAGE} [data-trigger-change]`).tap();
    await opened();
    const stood = await phone.evaluate(([kind, field]) => [document.querySelector(kind).value, document.querySelector(field).value], [KIND, SCRIPT]);
    await paste(script);
    await save();
    await closed();
    return stood;
  };

  await run("a failure is red on the page and the row with the script's words, a no after it is calm", async () => {
    const row = `.dc-app > .dc-ctx [data-global-trigger-row="${id}"]`;
    const [kind, script] = await change(FAILS);
    assert(kind === "script" && script === LONG, "the form does not open on what stands");
    ring(coder);
    for (const [target, root] of [[phone, PAGE], [page, row]]) {
      const got = await waitFor("the failure", async () => { const l = await line(target, root); return l?.stand === "failed" && l; });
      assert(got.red && got.at && got.text.startsWith("Condition failed, the script ended with exit status 7: <b>the server is away</b>"), `a failure says ${JSON.stringify(got)}`);
    }
    assert(await page.locator(`${row} .dc-term-icon.text-danger[title="Condition failed"]`).isVisible(), "the row's icon is not red");
    assert((await page.locator(`${row} [data-trigger-answer]`).innerText()).includes("The condition found it."), "the row takes the failure for an answer");
    await phone.locator(`${PAGE} [data-assistant-message]`, { hasText: "The condition failed" }).waitFor();
    await fits("the page");
    await shot("failed");
    const { fired } = await listed(id, "/triggers?all=1");
    const entries = await phone.locator(`${PAGE} [data-assistant-message]`).count();
    await change(NO);
    ring(coder);
    const got = await waitFor("the no", async () => { const l = await line(phone, PAGE); return l?.stand === "answered" && l; });
    assert(got.text === "Condition not met" && !got.red && got.at, `a no says ${JSON.stringify(got)}`);
    assert(!await phone.locator(`${PAGE} .dc-term-icon.text-danger`).first().evaluate((el) => !!el.closest("[data-trigger-card]")).catch(() => false), "the icon stays red after a no");
    assert((await listed(id, "/triggers?all=1")).fired === fired && await phone.locator(`${PAGE} [data-assistant-message]`).count() === entries, "a no left a trace");
    await shot("no");
  });

  const labels = (sel) => phone.$$eval(`${sel} option`, (els) => els.map((el) => el.textContent));
  const changeToAI = async (question, model) => {
    await phone.locator(`${PAGE} [data-trigger-change]`).tap();
    await opened();
    await phone.selectOption(KIND, "ai");
    await phone.fill(QUESTION, question);
    await pickModel(model);
  };
  const pickModel = async (model) => {
    if ((await labels(MODEL)).includes(model)) return phone.selectOption(MODEL, { label: model });
    await phone.selectOption(MODEL, { label: "Other…" });
    await phone.locator(`dc-model-pick:has(${MODEL}) [data-model-other-input]`).fill(model);
  };

  await run("AI takes a question with a model and an effort of its own, a refusal stands at the question", async () => {
    await phone.locator(`${PAGE} [data-trigger-change]`).tap();
    await opened();
    await phone.selectOption(KIND, "ai");
    assert(await phone.locator(QUESTION).isVisible() && !await phone.locator(SCRIPT).isVisible() && !await phone.locator(EDITOR).isVisible(), "AI does not switch the fields");
    const [own, task] = [await labels(MODEL), await labels("#assistant-trigger-model")];
    assert(own[0] === "Same as task" && own.slice(1).join() === task.join(), `the AI picks from ${own}, the task from ${task}`);
    assert((await labels(EFFORT))[0] === "Same as task" && (await labels(EFFORT)).slice(1).join() === (await labels("#assistant-trigger-effort")).slice(1).join(), `the AI's levels are ${await labels(EFFORT)}`);
    await phone.fill(QUESTION, " ");
    await save();
    const got = await waitFor("the refusal", async () => { const r = await refused(phone, QUESTION); return r.red && r; });
    assert(got.says === "The question is empty." && got.inView && !got.alert, `the refusal is ${JSON.stringify(got)}`);
    await shot("ai-refused");
    await phone.fill(QUESTION, "Is it only a thank you?");
    assert(!(await refused(phone, QUESTION)).red, "the error stays while it is fixed");
    await pickModel("my-model");
    await phone.locator(EFFORT).focus();
    await phone.waitForFunction((sel) => document.querySelector(sel).options[0].textContent === "Default (CLI)", EFFORT);
    await phone.selectOption(EFFORT, "low");
    await fits("the form with AI");
    await shot("ai-form");
    // Another coder brings its own models to both picks and leaves the question.
    await phone.selectOption("#assistant-trigger-runs-on", "copilot");
    await phone.waitForFunction((sel) => !document.querySelector(sel).disabled && document.querySelector(sel).value === "", MODEL);
    assert((await labels(MODEL)).slice(1).join() === (await labels("#assistant-trigger-model")).join() && await phone.inputValue(EFFORT) === "", "the AI keeps the models of the coder before");
    assert(await phone.inputValue(QUESTION) === "Is it only a thank you?", "another coder lost the question");
    await phone.selectOption("#assistant-trigger-runs-on", "claude");
    await phone.waitForFunction((sel) => !document.querySelector(sel).disabled, MODEL);
    await pickModel("my-model");
    await phone.selectOption(EFFORT, "low");
    await phone.fill(QUESTION, answer("NOTHING"));
    await save();
    await closed();
    const kept = (await listed(id, "/triggers?all=1")).condition;
    assert(kept.kind === "ai" && kept.model === "my-model" && kept.effort === "low" && kept.says === "", `stored ${JSON.stringify(kept)}`);
  });

  await run("the AI's NOTHING starts nothing, its text goes to the task, a model nobody knows is a failure in red", async () => {
    const row = `.dc-app > .dc-ctx [data-global-trigger-row="${id}"]`;
    const answered = async (outcome) => {
      // The answer of the condition before shows until the edit reached the page.
      for (const [target, root] of [[phone, PAGE], [page, row]]) await waitFor("the new condition", async () => (await line(target, root))?.stand === "new");
      ring(coder);
      const lines = [];
      for (const [target, root] of [[phone, PAGE], [page, row]]) lines.push(await waitFor(`the AI's ${outcome}`, async () => { const l = await line(target, root); return l?.stand === outcome && !l.running && l; }));
      return lines;
    };
    const { fired } = await listed(id, "/triggers?all=1");
    for (const got of await answered("answered")) assert(got.text === "Condition not met" && !got.red, `the AI's NOTHING says ${JSON.stringify(got)}`);
    assert((await listed(id, "/triggers?all=1")).fired === fired, "the AI's NOTHING fired");
    await phone.locator(`${PAGE} [data-trigger-fold]`).first().tap();
    await phone.locator(`${PAGE} [data-assistant-trigger-question]`).waitFor();
    assert(/^AI on my-model at low effort, /.test(await phone.locator(`${PAGE} [data-assistant-trigger-condition]`).innerText()), "the details do not say what the AI runs on");

    await changeToAI(answer(answer("The AI found it.")), "Same as task");
    await save();
    await closed();
    for (const got of await answered("answered")) assert(got.text === "Condition met" && !got.red, `the AI's text says ${JSON.stringify(got)}`);
    await phone.locator(`${PAGE} [data-assistant-message]`, { hasText: "The AI found it." }).waitFor();
    await shot("ai-met");

    await changeToAI("Is it?", "no-such-model");
    await save();
    await closed();
    for (const got of await answered("failed")) assert(got.red && got.text.startsWith("Condition failed, the coder does not know the model no-such-model. Pick another on the trigger"), `an unknown model says ${JSON.stringify(got)}`);
    await phone.locator(`${PAGE} [data-assistant-message]`, { hasText: "does not know the model no-such-model" }).waitFor();
    await fits("the page after an AI failed");
    await shot("ai-failed");
  });

  await run("an assistant's trigger takes a condition in the same form, its row says what came out", async () => {
    await phone.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(phone, ["dc-form-modal", "dc-assistant"]);
    const aside = async () => {
      if (!await phone.locator("#assistant-aside.show").count()) await phone.locator("[data-assistant-watching-button]").tap();
      await phone.locator("#assistant-aside.show").waitFor();
      await phone.locator("[data-assistant-triggers-tab]").tap();
    };
    await aside();
    await phone.locator("[data-assistant-trigger-new]").tap();
    await opened();
    assert(await phone.inputValue(KIND) === "none", "it does not start on None");
    await phone.selectOption("#assistant-trigger-event", "coder-news");
    await phone.fill("#assistant-trigger-name", "Mine");
    await phone.fill("#assistant-trigger-task", "x");
    await phone.fill("#assistant-trigger-batch", "0");
    await phone.selectOption(KIND, "script");
    const start = await phone.inputValue(SCRIPT);
    await save();
    await closed();
    const mine = (await json(page, `/assistants/triggers?assistant=${owner}`)).triggers[0].id;
    made.push(["/assistants/triggers", mine]);
    assert((await json(page, `/assistants/triggers/${mine}/condition`)).script === start, "the script the form starts on is not stored as it stood");
    await aside();
    const row = `[data-assistant-trigger="${mine}"]`;
    assert((await line(phone, row)).text === "Condition not run yet", "the row does not show its condition");
    ring(coder);
    const got = await waitFor("its answer", async () => { const l = await line(phone, row); return l?.at && !l.running && l; });
    assert(["Condition not met", "Condition met"].includes(got.text), `the script the form starts on says ${JSON.stringify(got)}`);
    await phone.locator(`${row} [data-assistant-trigger-edit]`).tap();
    await opened();
    assert(await phone.inputValue(SCRIPT) === start, "the form does not open on the script");
    await paste(FAILS);
    await save();
    await closed();
    await aside();
    ring(coder);
    const failed = await waitFor("its failure", async () => { const l = await line(phone, row); return l?.stand === "failed" && l; });
    assert(failed.red && failed.text.includes("the server is away"), `the row says ${JSON.stringify(failed)}`);
    await fits("the aside");
    await shot("assistant");
    await phone.locator(`${row} [data-assistant-trigger-edit]`).tap();
    await opened();
    await phone.selectOption(KIND, "ai");
    assert((await labels(MODEL))[0] === "Same as task", `the AI of an assistant's trigger picks from ${await labels(MODEL)}`);
    await phone.fill(QUESTION, answer("NOTHING"));
    await save();
    await closed();
    await aside();
    await waitFor("the new condition", async () => (await line(phone, row))?.stand === "new");
    ring(coder);
    const no = await waitFor("its AI's no", async () => { const l = await line(phone, row); return l?.stand === "answered" && l; });
    assert(no.text === "Condition not met" && !no.red, `the row says ${JSON.stringify(no)}`);
  });

  await run("a guest of a shared link sees nothing of it", async () => {
    const res = await post(page, "/settings/sharing/new?modal=1", { name: "condition", amount: "10", unit: "minutes", assistant: owner });
    const at = res.text.match(/https:\/\/[^"<\s]+(\/share\/[\w-]+)/)?.[1];
    assert(at, `the link answered ${res.status}`);
    link = await page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].find((el) => el.textContent.includes("condition")).dataset.shareRow);
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
    const guest = await ctx.newPage();
    L.wirePage(guest, bag);
    await guest.goto(`${BASE}${at}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await guest.locator("[data-assistant-triggers-tab]").click();
    await guest.locator("[data-assistant-trigger-name]", { hasText: "Mine" }).waitFor();
    const list = await guest.locator("[data-assistant-triggers]").innerHTML();
    assert(!/condition|the server is away/i.test(list), "the guest's row tells of the condition");
    assert(!(await guest.content()).includes("the server is away"), "the guest's page holds what the script said");
    await ctx.close();
  });

  await run("the page of the form keeps a refused script too, for both kinds, in the dark on the desktop", async () => {
    await page.emulateMedia({ colorScheme: "dark" });
    for (const form of ["/triggers?form=new", `/assistants/triggers?form=new&assistant=${owner}`]) {
      await page.goto(`${BASE}${form}`, { waitUntil: "domcontentloaded" });
      await L.waitUpgraded(page, ["dc-assistant-trigger"]);
      await page.fill("#assistant-trigger-spec", "0 9 * * *");
      await page.fill("#assistant-trigger-task", "keep me");
      await page.selectOption(KIND, "script");
      await writeScript(page, SCRIPT, "\necho hi\n\tdone");
      await page.click(".card-footer [type=submit]");
      const got = await waitFor("the refusal", async () => { const r = await refused(page); return r.red && r; });
      assert(got.says.includes(NEEDS) && got.inView && !got.alert && got.value === "\necho hi\n\tdone", `${form} answers ${JSON.stringify(got)}`);
      assert(await page.inputValue(KIND) === "script" && await page.inputValue("#assistant-trigger-task") === "keep me", `${form} lost a field`);
      await page.fill("#assistant-trigger-spec", "nonsense");
      await page.selectOption(KIND, "none");
      await page.click(".card-footer [type=submit]");
      await page.locator("form .alert-danger").waitFor();
      await page.selectOption(KIND, "script");
      assert(await page.inputValue(SCRIPT) === "\necho hi\n\tdone", `${form} lost the script under None`);
      await shot(form.startsWith("/triggers") ? "page-global" : "page-assistant", page);
      await page.selectOption(KIND, "ai");
      await page.click(".card-footer [type=submit]");
      const empty = await waitFor("the refusal of no question", async () => { const r = await refused(page, QUESTION); return r.red && r; });
      assert(empty.says === "The question is empty." && empty.inView && !empty.alert && await page.inputValue("#assistant-trigger-task") === "keep me", `${form} answers ${JSON.stringify(empty)}`);
      await shot(form.startsWith("/triggers") ? "page-ai-global" : "page-ai-assistant", page);
    }
    await page.emulateMedia({ colorScheme: null });
  });

  for (const p of [page, phone]) await p.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  if (link) await post(page, `/settings/sharing/${link}`, { form: "revoke" }).catch(() => {});
  for (const [list, trigger] of made) await post(page, list, { form: "remove", id: trigger }).catch(() => {});
  await post(page, `/assistants/${owner}`, { form: "delete" }).catch(() => {});
  await L.deleteProject(page, PROJECT).catch(() => {});
});
