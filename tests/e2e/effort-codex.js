const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: effort.js runs these checks with its helpers on
// its instance, against the fake codex of tests/e2e/fakes. codex has no
// effort flag, a level reaches it as `-c model_reasoning_effort="<level>"`,
// the config value of that one process, on a terminal's start and on every
// turn, never on a resume. Its levels are each model's own out of
// `codex debug models`: the fake lists gpt-fake-sol at low to max and
// ultra, gpt-fake-luna at minimal to max, and its API refuses minimal on
// luna the way the real one answers a level it does not know, with a 400
// that codex passes on. codex itself checks no level, so the cockpit refuses
// one the model does not list wherever it is picked, and an effort without a
// model, whose levels nobody here can name.

const CODEX_LEVELS = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"];
const SOL_LEVELS = ["low", "medium", "high", "xhigh", "max", "ultra"];
const LUNA = "gpt-fake-luna takes the effort levels minimal, low, medium, high, xhigh, max.";
const NEEDS = "Codex takes an effort only with a model, each model has its own levels.";
const UNLISTED = "codex debug models does not list gpt-typed, so its levels are unknown.";

async function codexChecks(t) {
  const { page, run, call, newAssistant, openAssistant, openMenu, closeMenu, send, idle, readBlocks, mobilePage, project, projectDir, tag, assistants, coders, MENU } = t;
  const pane = async (id, want) => {
    await page.goto(`${BASE}/coders/${id}`, { waitUntil: "domcontentloaded" });
    let text = "";
    for (let i = 0; i < 40 && !text.includes(want); i++) {
      await sleep(300);
      text = await page.evaluate(() => document.querySelector(".attach-selection")?.textContent || "");
    }
    return text;
  };

  await run("codex: the dialog's effort select stands under its model over the levels its catalog lists, on a phone", async () => {
    const phone = await mobilePage();
    await phone.goto(`${BASE}/coders/new?project=${encodeURIComponent(projectDir)}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(phone);
    assert((await L.waitUpgraded(phone, ["dc-coder-select", "dc-model-pick"], 8000)).length === 0, "the dialog's elements did not upgrade");
    await phone.selectOption('select[name="coder"]', "codex");
    await sleep(150);
    const blocks = await readBlocks(phone);
    const codex = blocks.find((b) => b.coder === "codex");
    assert(codex && codex.shown && !codex.disabled && codex.label === "Effort" && codex.afterModel, `codex's effort select is not live under its model: ${JSON.stringify(codex)}`);
    assert(JSON.stringify(codex.options) === JSON.stringify(["Default (CLI)", ...CODEX_LEVELS]), `codex's levels are off: ${JSON.stringify(codex.options)}`);
    assert(blocks.filter((b) => b.coder !== "codex").every((b) => b.none || (!b.shown && b.disabled)), `another effort select is live beside codex's: ${JSON.stringify(blocks)}`);
    const listed = await call(page, "GET", "/assistants/models?coder=codex");
    const entry = listed.body.coders?.[0] || {};
    const sol = (entry.models || []).find((m) => m.name === "gpt-fake-sol");
    assert(JSON.stringify(entry.efforts) === JSON.stringify(CODEX_LEVELS) && JSON.stringify(sol?.efforts) === JSON.stringify(SOL_LEVELS), `model-list does not name codex's levels: ${JSON.stringify(entry)}`);
    return `${codex.options.length - 1} levels, gpt-fake-sol ${sol.efforts.join(" ")}`;
  });

  await run("codex: a start at a level runs the terminal at it, the started line names it, and a resume passes none", async () => {
    const started = await call(page, "POST", "/coders/new", { name: `tcx-${tag.slice(-5)}`, project: projectDir, coder: "codex", model: "gpt-fake-sol", effort: "ultra", prompt: "hello" });
    assert(started.status === 200 && started.body.id && started.body.effort === "ultra", `the start did not take the level: ${JSON.stringify(started)}`);
    const id = started.body.id;
    coders.push(id);
    const first = await pane(id, "effort: ultra");
    assert(first.includes("effort: ultra") && first.replace(/\s+/g, "").includes('"-c","model_reasoning_effort=\\"ultra\\"","--","hello"'), `the start did not carry the override: ${JSON.stringify(first.slice(0, 600))}`);
    await call(page, "POST", `/coders/${id}/stop`);
    await sleep(800);
    const resumed = await call(page, "POST", `/coders/${id}/resume`);
    assert(resumed.status === 200, `the resume answered ${resumed.status}: ${JSON.stringify(resumed.body)}`);
    const text = await pane(id, "RESUMED");
    assert(text.includes(`RESUMED ${id}`) && !text.includes("effort:") && !text.includes("model_reasoning_effort"), `the resume carried a level: ${JSON.stringify(text.slice(0, 600))}`);
    return "started at ultra, resumed without the override";
  });

  await run("codex: a level the model does not list is refused at the dialog's start and the start default", async () => {
    for (const [fields, want] of [[{ model: "gpt-fake-luna", effort: "ultra" }, LUNA], [{ effort: "high" }, NEEDS], [{ model: "gpt-typed", effort: "high" }, UNLISTED]]) {
      const refused = await call(page, "POST", "/coders/new", { name: `tcxn-${tag.slice(-5)}`, project: projectDir, coder: "codex", ...fields });
      assert(refused.status === 400 && refused.body.error === want, `${JSON.stringify(fields)} was not refused with ${want}: ${JSON.stringify(refused)}`);
    }
    await page.goto(`${BASE}/settings/coders/codex/models`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    await page.selectOption('select[name="start"]', "gpt-fake-luna");
    await page.selectOption('select[name="start_effort"]', "ultra");
    await page.click('#coder-models button[type="submit"]');
    await page.waitForFunction((text) => document.body.innerText.includes(text), LUNA, { timeout: 8000 });
    const kept = await page.$eval('select[name="start_effort"]', (s) => s.value);
    assert(kept === "", `the refused start effort was stored: ${kept}`);
    return "luna at ultra, an effort without a model and an unlisted model refused";
  });

  let codexID = "";
  await run("codex: the ring and the trigger form refuse a level the model does not list, and the CLI says the same", async () => {
    codexID = await newAssistant(page, "codex");
    assistants.push(codexID);
    await openAssistant(page, codexID);
    for (const [fields, want] of [
      [{ model: "gpt-fake-luna", effort: "ultra" }, `Chat: ${LUNA}`],
      [{ check_model: "gpt-fake-luna", check_effort: "ultra" }, `Checks: ${LUNA}`],
      [{ trigger_model: "gpt-fake-luna", trigger_effort: "ultra" }, `Triggers: ${LUNA}`],
      [{ effort: "high" }, `Chat: ${NEEDS}`],
    ]) {
      const refused = await call(page, "POST", `/assistants/${codexID}`, { form: "model", ...fields });
      assert(refused.status === 400 && refused.body.error === want, `the ring took ${JSON.stringify(fields)}: ${JSON.stringify(refused)}`);
    }
    const form = await call(page, "POST", "/assistants/triggers", { form: "new", assistant: codexID, event: "cron", spec: "0 3 * * *", task: "EVENT_NOTHING", model: "gpt-fake-luna", effort: "ultra" });
    assert(form.status === 400 && (form.body.error || "").includes(LUNA), `the trigger form took ultra on luna: ${JSON.stringify(form)}`);
    const made = await call(page, "POST", "/assistants/triggers", { form: "new", assistant: codexID, event: "cron", spec: "0 3 * * *", task: "EVENT_NOTHING", model: "gpt-fake-luna", effort: "high" });
    assert(made.status === 200 && made.body.effort === "high", `luna at high was not taken: ${JSON.stringify(made)}`);
    const edit = await call(page, "POST", "/assistants/triggers", { form: "edit", id: made.body.id, effort: "ultra" });
    assert(edit.status === 400 && (edit.body.error || "").includes(LUNA), `the edit took ultra on luna: ${JSON.stringify(edit)}`);

    const cli = await send(page, codexID, `COCKPIT:coder-new ${project} tcxc --coder codex --model gpt-fake-luna --effort ultra`);
    assert(cli.state === "complete" && cli.text.includes(LUNA), `coder-new did not refuse: ${JSON.stringify(cli)}`);
    const cliNew = await send(page, codexID, "COCKPIT:trigger-new job-done --model gpt-fake-luna --effort ultra --task EVENT_NOTHING");
    assert(cliNew.state === "complete" && cliNew.text.includes(LUNA), `trigger-new did not refuse: ${JSON.stringify(cliNew)}`);
    const cliEdit = await send(page, codexID, `COCKPIT:trigger-edit ${made.body.id} --effort ultra`);
    assert(cliEdit.state === "complete" && cliEdit.text.includes(LUNA), `trigger-edit did not refuse: ${JSON.stringify(cliEdit)}`);
    const listed = await send(page, codexID, "COCKPIT:model-list codex");
    assert(listed.text.includes(`gpt-fake-sol (${SOL_LEVELS.join(", ")})`) && listed.text.includes(`efforts: ${CODEX_LEVELS.join(", ")}`), `model-list does not name codex's levels: ${JSON.stringify(listed.text)}`);
    await call(page, "POST", "/assistants/triggers", { form: "remove", id: made.body.id });
    const kept = await call(page, "POST", `/assistants/${codexID}`, { form: "model" });
    assert(kept.status === 200 && !kept.body.model && !kept.body.effort && !kept.body.checkEffort && !kept.body.triggerEffort, `a refused save moved a pick: ${JSON.stringify(kept.body)}`);
    return "ring, form, coder-new, trigger-new and trigger-edit refused alike";
  });

  await run("codex: a chat turn runs at the ring's level and names it, and the API's refusal of a listed level is the answer's error", async () => {
    assert(codexID, "no codex assistant from the check before");
    await openAssistant(page, codexID);
    await openMenu(page);
    const options = await page.$eval(`${MENU} [data-assistant-effort-pick="chat"]`, (s) => [...s.options].map((o) => o.textContent.trim()));
    assert(JSON.stringify(options) === JSON.stringify(["Coder default (CLI)", ...CODEX_LEVELS]), `the ring's codex levels are off: ${JSON.stringify(options)}`);
    await page.selectOption(`${MENU} [data-assistant-model-pick="chat"] select`, "gpt-fake-sol");
    await page.waitForSelector('.dc-toast:has-text("Chat, checks and triggers on gpt-fake-sol.")', { timeout: 8000 });
    await page.selectOption(`${MENU} [data-assistant-effort-pick="chat"]`, "ultra");
    await page.waitForSelector('.dc-toast:has-text("Chat, checks and triggers on gpt-fake-sol at ultra effort.")', { timeout: 8000 });
    await closeMenu(page);
    const answer = await send(page, codexID, "EFFORT please");
    assert(answer.state === "complete" && answer.text.includes("effort: ultra") && answer.model === "gpt-fake-sol · ultra effort", `the turn did not run at ultra: ${JSON.stringify(answer)}`);

    const luna = await call(page, "POST", `/assistants/${codexID}`, { form: "model", model: "gpt-fake-luna", effort: "minimal" });
    assert(luna.status === 200, `luna at minimal was not taken: ${JSON.stringify(luna)}`);
    const refused = await send(page, codexID, "hello");
    assert(refused.state === "failed" && refused.error === "The coder does not take the effort minimal with the model gpt-fake-luna. Pick another effort at the ring button of this assistant.",
      `the API's refusal did not reach the answer: ${JSON.stringify(refused)}`);
    const back = await call(page, "POST", `/assistants/${codexID}`, { form: "model", model: "gpt-fake-sol", effort: "ultra" });
    assert(back.status === 200, `the picks did not go back: ${JSON.stringify(back)}`);
    return "effort: ultra, labelled gpt-fake-sol · ultra effort, minimal on luna refused by the API";
  });

  await run("codex: a trigger on a model of its own runs at codex's level while the chat runs at ultra", async () => {
    assert(codexID, "no codex assistant from the check before");
    const made = await call(page, "POST", "/assistants/triggers", { form: "new", assistant: codexID, event: "cron", spec: "* * * * *", once: "on", task: "EFFORT of the trigger", model: "gpt-fake-luna" });
    assert(made.status === 200 && made.body.effort === "" && made.body.effortDefault === "", `the trigger was not made at the CLI's level: ${JSON.stringify(made)}`);
    let reaction = null;
    for (let i = 0; i < 30 && !reaction; i++) {
      await sleep(3000);
      reaction = await page.evaluate(async (id) => {
        const res = await fetch(`/assistants/${id}`);
        const doc = new DOMParser().parseFromString(await res.text(), "text/html");
        const auto = [...doc.querySelectorAll("[data-assistant-auto]")].pop();
        if (!auto || auto.getAttribute("data-state") === "streaming") return null;
        return { state: auto.getAttribute("data-state"), text: auto.textContent.replace(/\s+/g, " ").trim(), model: auto.querySelector("[data-assistant-model]")?.textContent.trim() || "" };
      }, codexID);
    }
    await call(page, "POST", "/assistants/triggers", { form: "remove", id: made.body.id });
    assert(reaction && reaction.state === "complete" && reaction.model === "gpt-fake-luna" && reaction.text.includes("effort: default"), `the reaction did not run on its own model at codex's level: ${JSON.stringify(reaction)}`);
    return "the reaction answered effort: default on gpt-fake-luna";
  });

  await run("codex: a compaction names no level, it resumes the thread without one", async () => {
    assert(codexID, "no codex assistant from the check before");
    await openAssistant(page, codexID);
    await idle(page);
    const asked = await call(page, "POST", `/assistants/${codexID}`, { form: "compact" });
    assert(asked.status === 200, `the compaction was not taken: ${JSON.stringify(asked)}`);
    let line = null;
    for (let i = 0; i < 40 && !line; i++) {
      await sleep(1500);
      line = await page.evaluate(async (id) => {
        const res = await fetch(`/assistants/${id}`);
        const doc = new DOMParser().parseFromString(await res.text(), "text/html");
        const n = [...doc.querySelectorAll("[data-assistant-compaction]")].pop();
        if (!n || n.getAttribute("data-state") === "streaming") return null;
        return { mark: n.getAttribute("data-assistant-compaction"), model: n.querySelector("[data-assistant-model]")?.textContent.trim() || "" };
      }, codexID);
    }
    assert(line && line.mark === "compacted" && line.model === "gpt-fake-sol", `the compaction line names a level codex never ran at: ${JSON.stringify(line)}`);
    return `the line reads ${line.model} while the chat runs at ultra`;
  });
}

module.exports = { codexChecks };
