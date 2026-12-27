const L = require("./lib");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const path = require("path");

// What the reaction of a global trigger can do on the cockpit: every line runs
// through ./cockpit in a reaction of one trigger (COCKPIT64 of the fake
// claude), whose task the page changes before each fire. What it covers stands
// in the README's row.
//
// It needs the instance of global-triggers.js with its claude inbox mounted
// and the docker daemon reachable with alpine:latest local:
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const PROJECT = "zzgtacts";
const EXTRA = "zzgtextra";
const NAME = "Night shift";
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}/;
const COMPOSE = "services:\n  idle:\n    image: alpine:latest\n    command: [\"sh\", \"-c\", \"trap exit TERM; while true; do sleep 1; done\"]\n";

const encoded = (line) => `COCKPIT64:${Buffer.from(line).toString("base64")}`;

function ring(session) {
  const file = path.join(NOTIFY_DIR, `${Date.now()}-${Math.floor(Math.random() * 1e6)}`);
  fs.writeFileSync(`${file}.tmp`, JSON.stringify({ session_id: session, hook_event_name: "Stop" }));
  fs.renameSync(`${file}.tmp`, `${file}.json`);
}

async function waitFor(what, read, timeout = 30000) {
  const deadline = Date.now() + timeout;
  let seen;
  while (Date.now() < deadline) {
    seen = await read().catch((e) => ({ error: e.message }));
    if (seen && !seen.error) return seen;
    await sleep(250);
  }
  assert(false, `timed out waiting for ${what}, last ${JSON.stringify(seen)}`);
}

async function post(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", body, headers: { Accept: "application/json" } });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

const json = (page, url) => page.evaluate(async (target) => (await fetch(target, { headers: { Accept: "application/json" } })).json(), url);

L.runFeature("global-trigger-actions", async ({ page, run, mobilePage }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  let owner = "";
  let trigger = "";
  let coder = "";
  let phone;
  const made = [];

  const history = async () => page.evaluate(async (target) => {
    const got = await fetch(target, { headers: { Accept: "text/html" } });
    const holder = new DOMParser().parseFromString(await got.text(), "text/html");
    return [...holder.querySelectorAll("[data-global-trigger] [data-assistant-message]")].map((m) => ({
      id: m.dataset.messageId,
      note: m.querySelector("[data-assistant-note]")?.dataset.assistantNote || "",
      headline: m.querySelector("[data-assistant-note-headline]")?.textContent.trim() || "",
      text: m.querySelector("[data-assistant-text]")?.textContent.trim() || "",
    }));
  }, `/triggers/${trigger}`);
  const answers = async () => (await history()).filter((m) => !m.note);
  const notes = async () => (await history()).filter((m) => m.note);
  const row = async () => (await json(page, "/triggers?all=1")).triggers.find((t) => t.id === trigger);

  // acts runs one task in a reaction and answers what it wrote.
  const start = async (task) => {
    const before = (await answers())[0]?.id;
    const edited = await post(page, "/triggers", { form: "edit", id: trigger, task });
    assert(edited.status === 200, `the edit answered ${edited.status} ${JSON.stringify(edited.body)}`);
    ring(coder);
    return async () => {
      const got = await waitFor(`the answer to ${task}`, async () => {
        const now = await answers();
        return now[0] && now[0].id !== before && !(await row()).reacting ? now : null;
      });
      return got[0].text;
    };
  };
  const acts = async (line) => (await start(encoded(line)))();
  const says = async (line, ...want) => {
    const out = await acts(line);
    for (const text of want) assert(out.includes(text), `${line} printed ${out}, not ${text}`);
    return out;
  };
  const labelOf = (name) => waitFor(`the coder ${name}`, () => page.evaluate(async ([target, called]) => {
    const holder = document.createElement("div");
    holder.innerHTML = await (await fetch(target)).text();
    return holder.querySelector(`[data-term-name="${called}"]`)?.dataset.termCoderLabel;
  }, [`/projects/${PROJECT}/editor/terminals`, name]));
  const waitNote = (kind, count, timeout) => waitFor(`${count} ${kind} notes`, async () => {
    const got = (await notes()).filter((m) => m.note === kind);
    return got.length >= count ? got : null;
  }, timeout);
  const asked = async () => {
    await phone.waitForSelector(`${DIALOG} [data-approval-what]`, { timeout: 15000 });
    return phone.evaluate((sel) => {
      const root = document.querySelector(sel);
      return {
        what: root.querySelector("[data-approval-what]").textContent.trim(),
        asker: root.querySelector("[data-approval-asker]").textContent.replace(/\s+/g, " ").trim(),
        bolt: !!root.querySelector("[data-approval-asker] .ti-bolt"),
        wide: document.documentElement.scrollWidth,
      };
    }, DIALOG);
  };
  const decide = async (button) => {
    await phone.tap(`${DIALOG} ${button}`);
    await phone.waitForSelector(DIALOG, { state: "detached", timeout: 8000 });
  };

  await run("the reaction reads the cockpit", async () => {
    await L.createProject(page, PROJECT).catch(() => {});
    const dir = await L.projectPath(page, PROJECT);
    const assistant = await post(page, "/assistants/new", { form: "new", coder: "claude" });
    owner = assistant.body.id;
    await post(page, `/assistants/${owner}`, { form: "rename", title: "Ops" });
    const session = await post(page, "/coders/new", { name: "watched", project: dir, coder: "claude", automatic_approval: "on", prompt: "Write the README." });
    coder = session.body.id;
    assert(owner && coder, `made ${JSON.stringify([assistant, session])}`);
    made.push(owner);
    const steered = await post(page, "/assistants/jobs", { form: "steer", assistant: owner, terminal: coder, task: "Write it", done_when: "WAKE_NOTHING: it exists" });
    assert(steered.status === 200, `the steer answered ${JSON.stringify(steered.body)}`);
    const created = await post(page, "/triggers", { form: "new", event: "coder-news", name: NAME, batch: "0s", task: "MAGIC", coder: "claude", model: "cli", terminal: coder });
    trigger = created.body.id;
    assert(trigger, `made ${JSON.stringify(created)}`);

    await says("./cockpit status; ./cockpit job-list; ./cockpit assistant-list", "watched", PROJECT, "steered by: Ops", owner);
    await says(`./cockpit job-show ${coder}; ./cockpit coder-activity ${coder}; ./cockpit notification-list`, "Job \"watched\"", "fake claude worked on it", "Unread notifications");
    await says("./cockpit cost-show --range week; ./cockpit model-list claude; ./cockpit timezone-get; ./cockpit project-tag-list; ./cockpit project-worktree-script-show >/dev/null && echo script-read", "This week, ", "Models of claude", "script-read");
    const file = await acts("cat CLAUDE.md");
    assert(file.includes("`coder-new <project> <name>") && !/coder-(steer|release)|assistant-models/.test(file), `its instructions read ${file.slice(0, 2000)}`);
  });

  await run("what it may not do is refused with the way that works", async () => {
    const own = (await post(page, "/assistants/triggers", { form: "new", assistant: owner, event: "job-done", task: "x" })).body.id;
    for (const [line, want] of [
      [`coder-new ${PROJECT} zzgtnever --prompt hi --done-when x`, "Leave out --done-when and --then, or start an assistant"],
      [`coder-new ${PROJECT} zzgtnever --prompt hi --then y`, "Leave out --done-when and --then, or start an assistant"],
      [`coder-new ${PROJECT} zzgtnever --prompt hi --done-when x --then y`, "Leave out --done-when and --then, or start an assistant"],
      [`coder-steer ${coder} --done-when x`, "assistant-new --message"],
      [`coder-release ${coder}`, "assistant-send-prompt"],
      ["assistant-models-get", "trigger-edit"],
      ["assistant-models-set --chat haiku", "trigger-edit"],
      ["trigger-new job-done --task x", "trigger-new <event> --global"],
      ["trigger-list", "trigger-list --global"],
      ["trigger-list --assistant all", "trigger-list --global"],
      [`trigger-edit ${own} --task y`, "assistant-send-prompt"],
      [`trigger-delete ${own}`, "assistant-send-prompt"],
    ]) {
      const out = await acts(`./cockpit ${line}; echo "left $?"`);
      assert(out.includes(want) && out.includes("left 1"), `${line} printed ${out}`);
    }
    const job = await acts(`./cockpit job-show ${coder}`);
    assert(job.includes("state     steering"), `the job reads ${job}`);
    assert(!(await acts("./cockpit status")).includes("zzgtnever"), "a refused start left a coder");
  });

  await run("it starts, answers, prompts, stops and resumes a coder that has no job", async () => {
    const out = await says(`./cockpit coder-new ${PROJECT} zzgtown --prompt "QUESTION run them"`, `started in ${PROJECT}, working on the task`);
    const own = out.match(UUID)[0];
    const offered = await page.evaluate(async () => new DOMParser().parseFromString(await (await fetch("/coders/new")).text(), "text/html").querySelector('select[name="coder"] option').value);
    assert(offered !== "claude", "claude is the first coder, the start proves nothing");
    assert(await labelOf("zzgtown") === "Claude", `without --coder it started ${await labelOf("zzgtown")}`);
    const screen = (text) => says(`for i in $(seq 20); do ./cockpit terminal-screen ${own} > screen.txt; grep -q "${text}" screen.txt && break; sleep 0.5; done; cat screen.txt`, text);
    await screen("Yes, run them");
    await says(`./cockpit coder-send-control-keys ${own} arrow-down enter`, `pressed arrow-down enter in ${own}`);
    await screen("answered: option 2");
    await says(`./cockpit coder-send-prompt ${own} "and the linter"`, `sent to ${own}`);
    await screen("and the linter");
    await says("./cockpit status", own, "zzgtown");
    const jobs = await acts(`./cockpit job-list; ./cockpit job-show ${own} || true`);
    assert(!jobs.includes("zzgtown") && jobs.includes("watched"), `the jobs read ${jobs}`);
    await page.goto(`${BASE}/coders/${own}`, { waitUntil: "domcontentloaded" });
    await page.locator("terminal-attach").first().waitFor({ timeout: 10000 });
    await says(`./cockpit coder-stop ${own}`, "stopped, it can be resumed");
    await says(`./cockpit coder-resume ${own}`, `coder ${own} resumed in ${PROJECT}`);
    await screen(`resumed ${own}`);
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
  });

  await run("it makes, changes, lists and deletes global triggers", async () => {
    const out = await says('./cockpit trigger-new job-done --global --name "Second one" --task x', "added ");
    const id = out.match(UUID)[0];
    await says(`./cockpit trigger-edit ${id} --task y; ./cockpit trigger-edit ${trigger} --name "${NAME}s"; ./cockpit trigger-edit ${trigger} --name "${NAME}"`, "changed: task", "changed: name");
    await says(`./cockpit trigger-pause ${id}; ./cockpit trigger-pause ${id}; ./cockpit trigger-list --global; ./cockpit trigger-resume ${id}; ./cockpit trigger-resume ${id}`,
      id, trigger, "Second one", `${id} is paused\n${id} is already paused, nothing changed`, "state     paused, fired 0 times", `${id} is resumed\n${id} is not paused, nothing changed`);
    await says(`./cockpit trigger-delete ${id}; ./cockpit trigger-pause ${trigger}; ./cockpit trigger-show ${trigger}; ./cockpit trigger-resume ${trigger}`, "is removed", "state     paused, reacting now", `${trigger} is resumed`);
  });

  await run("it works with projects and line comments", async () => {
    await says(`./cockpit project-new ${EXTRA} --tag night; ./cockpit project-tag-set ${EXTRA} --add shift; ./cockpit project-tag-edit shift --color red; ./cockpit project-tag-list`, `project ${EXTRA} created`, "night", "shift");
    const dir = await L.projectPath(page, EXTRA);
    await acts(`cd ${dir} && git init -q -b main . && echo one > a.txt && git add . && git -c user.name=e2e -c user.email=e2e@test commit -qm one`);
    await says(`./cockpit project-worktree-new ${EXTRA} side --from main; ./cockpit project-worktree-list ${EXTRA}`, `${EXTRA}-side`);
    const added = await says(`./cockpit line-comment-add ${EXTRA} a.txt 1 "look here"; ./cockpit line-comment-list ${EXTRA}`, "look here");
    const thread = (added.match(/\b[0-9a-f]{8,}\b/) || [])[0];
    await says(`./cockpit line-comment-add ${EXTRA} --reply ${thread} "seen"; ./cockpit line-comment-resolve ${EXTRA} ${thread}; ./cockpit line-comment-list ${EXTRA}; ./cockpit line-comment-remove ${EXTRA} ${thread}`, "seen");
  });

  await run("an approval names the trigger on the phone and ends in its history", async () => {
    phone = await mobilePage();
    await phone.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(phone).catch(() => {});
    const done = await start(encoded(`./cockpit project-delete ${EXTRA}`));
    const question = await asked();
    const news = (await json(page, "/notifications")).notifications.find((n) => (n.targetId || "").startsWith("approval:"));
    assert(question.what === `Delete project ${EXTRA}` && question.asker === `${NAME} ${trigger.slice(0, 8)}` && question.bolt && question.wide <= 390, `the dialog reads ${JSON.stringify(question)}`);
    assert(news && news.title === "Global trigger asks approval." && news.detail.startsWith(NAME), `the news reads ${JSON.stringify(news)}`);
    if (SHOTS_DIR) await phone.screenshot({ path: path.join(SHOTS_DIR, "global-trigger-approval.png") });
    const out = await done();
    assert(out.includes("waits for the user's approval. A note lands in your trigger's history"), `the command printed ${out}`);
    await decide(".swal2-confirm");
    const [note] = await waitNote("approval", 1);
    assert(note.headline === `Approved: Delete project ${EXTRA}`, `the note reads ${JSON.stringify(note)}`);
    await phone.goto(`${BASE}/triggers/${trigger}`, { waitUntil: "domcontentloaded" });
    const bubble = phone.locator(`#message-${note.id}`);
    await bubble.scrollIntoViewIfNeeded();
    const box = await bubble.boundingBox();
    assert(box && box.x >= 0 && box.x + box.width <= 390 && box.height > 20, `the note stands at ${JSON.stringify(box)}`);
    if (SHOTS_DIR) await phone.screenshot({ path: path.join(SHOTS_DIR, "global-trigger-history.png") });
    // The trigger's own page shows its questions as cards, global-triggers-page.js reads those.
    await phone.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
  });

  await run("a compose run ends in its history, a denied one says so", async () => {
    const saved = await post(page, `/projects/${PROJECT}/editor/file`, { path: "compose.yaml", content: COMPOSE });
    assert(saved.status === 200, `writing the compose file answered ${saved.status} ${JSON.stringify(saved.body)}`);
    await says(`./cockpit compose-list ${PROJECT}; ./cockpit compose-start ${PROJECT} up`, "asks the user first", "a note lands in your trigger's history when it ends");
    const [note] = await waitNote("compose", 1, 60000);
    assert(note.headline === `Compose done: Compose up on ${PROJECT}`, `the note reads ${JSON.stringify(note)}`);
    const news = (await json(page, "/notifications")).notifications.find((n) => n.targetId === `trigger:${trigger}`);
    assert(news && news.title, "the end of the run rang nobody");

    const done = await start(encoded(`./cockpit compose-start ${PROJECT} down-volumes`));
    await asked();
    await done();
    await decide(".swal2-deny");
    const [denied] = await waitNote("approval", 2);
    assert(denied.headline === `Declined: Compose down with volumes on ${PROJECT}` || denied.headline.startsWith("Declined: Compose down with volumes"), `the note reads ${JSON.stringify(denied)}`);

    const again = await start(encoded(`./cockpit compose-start ${PROJECT} down-volumes`));
    await asked();
    await again();
    await decide(".swal2-confirm");
    const [approved] = await waitNote("approval", 3);
    assert(approved.headline.startsWith("Approved: Compose down with volumes") && approved.text.includes("a note lands in this trigger's history when it ends."), `the note reads ${JSON.stringify(approved)}`);
    await waitNote("compose", 2, 60000);
    const thread = await json(page, `/assistants/instances/${owner}?full=1`);
    assert(!JSON.stringify(thread.messages).includes("Compose"), "an assistant's thread holds a note of the trigger");
  });

  await run("a tool call waits for the user in the reaction", async () => {
    const before = (await notes()).length;
    const done = await start("PERMIT:mcp__night__lookup");
    const question = await asked();
    assert(question.what === "Use lookup" && question.asker.startsWith(NAME), `the dialog reads ${JSON.stringify(question)}`);
    await decide(".swal2-confirm");
    const out = await done();
    assert(out === "Tool mcp__night__lookup: allowed", `the turn answered ${out}`);
    assert((await notes()).length === before, "the tool call left a note");
  });

  await run("an assistant it starts answers and steers a coder", async () => {
    const first = `./cockpit coder-new ${PROJECT} helped --prompt "Write it" --done-when "WAKE_NOTHING: done"`;
    const out = await says(`./cockpit assistant-new --coder claude --name Helper --message ${encoded(first)}`, "called \"Helper\"", "answering its first message");
    const helper = out.match(UUID)[0];
    made.push(helper);
    await waitFor("the helper to steer", async () => {
      const got = await json(page, `/assistants/instances/${helper}?full=1`);
      return JSON.stringify(got.messages || []).includes("steering it, ") || null;
    });
    assert(await labelOf("helped") === "Claude", `without --coder the helper started ${await labelOf("helped")}`);
    await says(`./cockpit assistant-rename ${helper} Mate; ./cockpit assistant-send-prompt ${helper} MAGIC`, 'to "Mate"', "prompt sent");
    await waitFor("its second answer", async () => {
      const got = await json(page, `/assistants/instances/${helper}?full=1`);
      return got.messages.some((m) => m.content === "AIRPORT") || null;
    });
    await says(`./cockpit assistant-show ${helper} --contains AIRPORT`, "AIRPORT");
    const done = await start(encoded(`./cockpit assistant-delete ${helper}`));
    await asked();
    await done();
    await decide(".swal2-confirm");
    await waitNote("approval", 4);
    const list = await acts("./cockpit assistant-list");
    assert(!list.includes(helper) && list.includes(owner), `assistant-list printed ${list}`);
  });

  await run("a coder it stops ends the job as the user's stop does", async () => {
    await says(`./cockpit coder-stop ${coder}`, "stopped, it can be resumed");
    const out = await acts(`./cockpit job-show ${coder}`);
    assert(out.includes("state     stopped"), `the job reads ${out}`);
  });

  await run("deleting the trigger takes its question along", async () => {
    const resumed = await post(page, `/coders/${coder}/resume`, {});
    assert(resumed.status === 200, `the resume answered ${resumed.status}`);
    const done = await start(encoded(`./cockpit coder-delete ${coder}`));
    await asked();
    await done();
    const gone = await post(page, "/triggers", { form: "remove", id: trigger });
    assert(gone.status === 200, `the removal answered ${gone.status}`);
    await phone.waitForSelector(DIALOG, { state: "detached", timeout: 10000 });
    const open = (await json(page, "/git/prompt")).questions || [];
    assert(open.length === 0, `still asked: ${JSON.stringify(open)}`);
    for (const id of made) await post(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.removeTags(page, ["night", "shift"]).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  });
});
