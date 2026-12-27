const L = require("./lib");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const path = require("path");

// The global triggers: made, listed, changed and removed through ./cockpit in
// the turns of two assistants (COCKPIT64 of the fake claude), fired by the job
// of either, with their answers on /triggers/:id and in the bell.
// What it covers stands in the README's row.
//
// It needs the instance of events.js with its claude inbox mounted:
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox
//
// The last check deletes both assistants of the run, so on an instance of its
// own it proves a global trigger fires with no assistant at all.

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const PROJECT = "zzglobal";
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}/;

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
    await sleep(300);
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

async function document(page, url) {
  const res = await page.evaluate(async (target) => {
    const got = await fetch(target, { headers: { Accept: "text/html" } });
    const holder = new DOMParser().parseFromString(await got.text(), "text/html");
    return {
      status: got.status,
      answers: [...holder.querySelectorAll("[data-global-trigger] [data-assistant-message]")].map((m) => ({
        id: m.dataset.messageId,
        state: m.dataset.state,
        headline: m.querySelector("[data-assistant-note-headline]")?.textContent.trim() || "",
        text: m.querySelector("[data-assistant-text]")?.textContent.trim() || "",
        error: m.querySelector("[data-assistant-error]")?.textContent.trim() || "",
      })),
    };
  }, url);
  return res;
}

const pageOf = (id) => `/triggers/${id}`;
const answersOf = async (page, id) => (await document(page, pageOf(id))).answers;
const waitAnswers = (page, id, n, timeout) => waitFor(`${n} answers of ${id}`, async () => {
  const got = await answersOf(page, id);
  return got.length >= n ? got : null;
}, timeout);
const row = async (page, id) => (await json(page, "/triggers?all=1")).triggers.find((t) => t.id === id);
const news = async (page, id) => (await json(page, "/notifications")).notifications.filter((n) => n.targetId === `trigger:${id}`);

L.runFeature("global-triggers", async ({ browser, page, run, mobilePage }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  let a = "";
  let b = "";
  let counting = "";
  let slow = "";
  const jobs = [];

  // The command goes in as a message to the assistant, so it runs in its turn
  // through its own ./cockpit.
  const cockpit = async (assistant, line) => {
    const before = (await json(page, `/assistants/instances/${assistant}`)).messageCount;
    const sent = await post(page, `/assistants/${assistant}`, { form: "message", message: `COCKPIT64:${Buffer.from(line).toString("base64")}` });
    assert(sent.status === 200, `the message answered ${sent.status} ${JSON.stringify(sent.body)}`);
    return waitFor(`the answer to ${line}`, async () => {
      const got = await json(page, `/assistants/instances/${assistant}?full=1`);
      const last = got.messages[got.messages.length - 1];
      return got.messageCount > before && last.role === "assistant" && last.content ? last.content : null;
    });
  };
  const make = async (assistant, flags) => {
    const out = await cockpit(assistant, `./cockpit trigger-new ${flags}`);
    const id = (out.match(UUID) || [])[0];
    assert(id && out.includes(`added ${id}`), `trigger-new printed ${out}`);
    return id;
  };
  const closeJob = async (assistant, name) => {
    const dir = await L.projectPath(page, PROJECT);
    const coder = await post(page, "/coders/new", { name, project: dir, coder: "claude", automatic_approval: "on", prompt: "Write the README." });
    assert(coder.status === 200, `the coder answered ${coder.status} ${JSON.stringify(coder.body)}`);
    jobs.push(coder.body.id);
    const steered = await post(page, "/assistants/jobs", { form: "steer", assistant, terminal: coder.body.id, task: "Write it", done_when: "WAKE_DONE: it exists" });
    assert(steered.status === 200, `the steer answered ${steered.status} ${JSON.stringify(steered.body)}`);
    await sleep(500);
    ring(coder.body.id);
  };

  await run("an assistant makes a global trigger and every assistant lists it", async () => {
    await L.createProject(page, PROJECT).catch(() => {});
    for (const set of [(id) => { a = id; }, (id) => { b = id; }]) {
      const made = await post(page, "/assistants/new", { form: "new", coder: "claude" });
      assert(made.body.id, `no assistant: ${JSON.stringify(made)}`);
      set(made.body.id);
    }
    counting = await make(a, 'job-done --global --name "Count the jobs" --batch 0s --task EVENT_COUNT');
    for (const id of [a, b]) {
      const global = await cockpit(id, "./cockpit trigger-list --global");
      assert(global.includes(counting) && global.includes("Count the jobs") && global.includes("any job"), `trigger-list --global printed ${global}`);
      const own = await cockpit(id, "./cockpit trigger-list");
      assert(!own.includes(counting), `trigger-list without the flag printed ${own}`);
      const all = await cockpit(id, "./cockpit trigger-list --assistant all");
      assert(!all.includes(counting), `trigger-list --assistant all printed ${all}`);
    }
    await page.goto(`${BASE}/assistants/${a}`, { waitUntil: "domcontentloaded" });
    const rows = await page.locator("[data-assistant-instance]").evaluateAll((els) => els.map((el) => el.dataset.assistantInstance));
    assert(rows.includes(a) && rows.includes(b) && !rows.includes(counting), `the assistants' list holds ${rows}`);
    const aside = await page.locator("[data-assistant-trigger]").count();
    assert(aside === 0, `the assistant's own Triggers tab holds ${aside} rows`);
  });

  await run("the jobs of either assistant fire it in one directory that stays", async () => {
    await closeJob(a, "global-one");
    let got = await waitAnswers(page, counting, 1);
    assert(got[0].text.startsWith("Run 1 in ") && got[0].text.includes(`/assistant/triggers/${counting}/workspace`), `the first run answered ${got[0].text}`);
    assert(got[0].headline.startsWith("Job done: global-one"), `the answer is headed ${got[0].headline}`);
    await closeJob(b, "global-two");
    got = await waitAnswers(page, counting, 2);
    assert(got[0].text.startsWith("Run 2 in "), `the newest answer reads ${got[0].text}`);
    for (const id of [a, b]) {
      const thread = await json(page, `/assistants/instances/${id}?full=1&entries=500`);
      assert(!JSON.stringify(thread.messages).includes("Run 1 in "), "an assistant's thread holds the answer of a global trigger");
    }
  });

  await run("on the phone the news leads to the answer and is read there", async () => {
    const phone = await mobilePage();
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    // A target holds one unread entry, so the runs before are read first and
    // this one is waited for on its row.
    await post(page, "/notifications/read", { target: `trigger:${counting}` });
    await closeJob(a, "global-three");
    await waitFor("the third run", async () => { const got = await row(page, counting); return got.fired === 3 && !got.reacting; });
    const [entry] = await waitFor("the news", async () => {
      const got = (await news(page, counting)).filter((n) => !n.read);
      return got.length ? got : null;
    });
    assert(entry.title === "Global trigger fired." && entry.detail.startsWith("Count the jobs: Run 3 in"), `the news reads ${JSON.stringify(entry)}`);
    await L.dismissUpdate(phone).catch(() => {});
    await phone.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
    const item = phone.locator(`dc-ctx-sheet [data-cockpit-section=news] a[data-notify-target="trigger:${counting}"]:visible`).first();
    await item.waitFor({ timeout: 8000 });
    await item.tap();
    await phone.waitForURL((url) => url.pathname === pageOf(counting), { timeout: 10000 });
    const newest = (await answersOf(page, counting))[0];
    const bubble = phone.locator(`#message-${newest.id}`);
    await bubble.waitFor({ timeout: 8000 });
    assert(new URL(phone.url()).hash === `#message-${newest.id}`, `the address is ${phone.url()}`);
    const box = await bubble.boundingBox();
    assert(box && box.y >= 0 && box.y < 844 && box.x >= 0 && box.x + box.width <= 390, `the answer stands at ${JSON.stringify(box)}`);
    const wide = await phone.evaluate(() => globalThis.document.documentElement.scrollWidth);
    assert(wide <= 390, `the page is ${wide}px wide`);
    await waitFor("the news read", async () => (await news(page, counting)).every((n) => n.read));
    if (SHOTS_DIR) await phone.screenshot({ path: path.join(SHOTS_DIR, "global-trigger-phone.png") });
  });

  await run("a file put into its folder before the first run is there for it", async () => {
    const out = await cockpit(a, './cockpit trigger-new coder-news --global --name "Reads a file" --batch 0s --once --task x');
    const id = out.match(UUID)[0];
    const [, folder] = out.match(/files for its task go into (\S+)/) || [];
    assert(folder && folder.endsWith(`/assistant/triggers/${id}/workspace/trigger-files`), `trigger-new printed ${out}`);
    const show = await cockpit(b, `echo "from an assistant" > ${folder}/list.md; ./cockpit trigger-show ${id}; ./cockpit trigger-list --global`);
    assert(show.includes(`files     ${folder}`), `trigger-show printed ${show}`);
    assert(show.split(`Files of each trigger: ${folder.replace(id, "<id>")}`).length === 2, `trigger-list --global printed ${show}`);
    await cockpit(a, `./cockpit trigger-edit ${id} --task COCKPIT64:${Buffer.from("cat trigger-files/list.md; ls").toString("base64")}`);
    ring(jobs[0]);
    const [answer] = await waitAnswers(page, id, 1);
    assert(answer.text.includes("from an assistant") && !answer.text.includes("assistant-files"), `it answered ${answer.text}`);
  });

  await run("--file hands copies to a global trigger, an edit replaces one", async () => {
    const task = `COCKPIT64:${Buffer.from("cat trigger-files/one.md trigger-files/two.md").toString("base64")}`;
    const out = await cockpit(a, `echo first > assistant-files/one.md; echo second > assistant-files/two.md; cd assistant-files; ../cockpit trigger-new coder-news --global --name "Gets files" --batch 0s --file one.md --file ./two.md --task ${task}`);
    const id = (out.match(UUID) || [])[0];
    assert(id && out.includes("copied trigger-files/one.md, trigger-files/two.md"), `trigger-new printed ${out}`);
    ring(jobs[0]);
    let got = await waitAnswers(page, id, 1);
    assert(got[0].text.includes("first") && got[0].text.includes("second"), `the first run answered ${got[0].text}`);

    const edit = await cockpit(b, `mkdir -p x; echo third > x/two.md; ./cockpit trigger-edit ${id} --file x/two.md`);
    assert(edit.includes(`${id} changed: trigger-files/two.md`), `trigger-edit printed ${edit}`);
    ring(jobs[0]);
    got = await waitAnswers(page, id, 2);
    assert(got[0].text.includes("first") && got[0].text.includes("third") && !got[0].text.includes("second"), `after the edit it answered ${got[0].text}`);

    const next = await cockpit(a, `./cockpit trigger-edit ${id} --task COCKPIT64:${Buffer.from("./cockpit trigger-new coder-news --global --once --name Passed --file trigger-files/one.md --task x").toString("base64")}`);
    assert(next.includes("changed: task"), `trigger-edit printed ${next}`);
    ring(jobs[0]);
    got = await waitAnswers(page, id, 3);
    assert(got[0].text.includes("copied trigger-files/one.md"), `a global trigger that makes one answered ${got[0].text}`);
    await post(page, "/triggers", { form: "remove", id });

    const count = async () => (await json(page, "/triggers?all=1")).triggers.length;
    const before = await count();
    for (const [flags, want] of [
      ["--global --file assistant-files/one.md --file gone.md", "gone.md does not exist."],
      ["--global --file assistant-files", "/assistant-files is a folder, --file takes a file."],
      ["--global --file assistant-files/one.md --file ./assistant-files/one.md", "Two files are called one.md."],
      ["--file assistant-files/one.md", "reads the assistant's own files."],
    ]) {
      const refused = await cockpit(a, `./cockpit trigger-new coder-news --task x ${flags}`);
      assert(refused.includes(want), `${flags} printed ${refused}`);
    }
    const paged = await post(page, "/triggers", { form: "new", event: "coder-news", task: "x", coder: "claude", model: "cli", file: "/etc/hostname" });
    assert(paged.status === 400 && paged.body.error.includes("Only the command line"), `a page that names a path got ${paged.status} ${JSON.stringify(paged.body)}`);
    assert(await count() === before, `the refused ones left ${await count()} triggers, before ${before}`);
  });

  await run("NOTHING keeps and rings nothing", async () => {
    const id = await make(a, 'coder-news --global --name "Quiet one" --batch 0s --once --task EVENT_NOTHING');
    ring(jobs[0]);
    const spent = await waitFor("the quiet reaction", async () => {
      const got = await row(page, id);
      return got && got.fired === 1 && !got.reacting && got.note.includes("nothing to do") ? got : null;
    });
    assert(spent.state === "done", `the one shot is ${spent.state}`);
    assert((await answersOf(page, id)).length === 0 && (await news(page, id)).length === 0, "NOTHING left an answer or news");
  });

  await run("a turn that broke off is kept with its reason and rings", async () => {
    const id = await make(a, 'coder-news --global --name "Wrong model" --batch 0s --once --model no-such-model --task MAGIC');
    ring(jobs[0]);
    const [answer] = await waitAnswers(page, id, 1);
    assert(answer.state === "failed" && answer.error.includes("no-such-model") && answer.error.includes("on the trigger"), `kept ${JSON.stringify(answer)}`);
    const [entry] = await waitFor("its news", async () => { const got = await news(page, id); return got.length ? got : null; });
    assert(entry.title === "Global trigger broke off." && entry.failed, `the news reads ${JSON.stringify(entry)}`);
  });

  await run("trigger-show prints the answers of a global trigger and reads nothing for the user", async () => {
    const shown = await cockpit(b, `./cockpit trigger-show ${counting} --entries 2`);
    for (const want of [`${counting}  Count the jobs`, "fired 3 times", "3 entries.", "Showing the last 2; 1 older is not shown, --entries brings them back.", "Job done: global-three", "Run 3 in "]) {
      assert(shown.includes(want), `trigger-show lacks ${want}: ${shown}`);
    }
    assert(!shown.includes("Run 1 in ") && shown.indexOf("Run 2 in ") < shown.indexOf("Run 3 in "), `trigger-show printed ${shown}`);
    const one = await cockpit(a, `./cockpit trigger-show ${counting} --contains global-one`);
    assert(one.includes('1 of 3 entries contain "global-one".') && one.includes("Run 1 in ") && !one.includes("Run 2 in "), `--contains printed ${one}`);

    const list = (await json(page, "/triggers?all=1")).triggers;
    const [quiet, wrong] = ["Quiet one", "Wrong model"].map((name) => list.find((t) => t.name === name).id);
    const none = await cockpit(a, `./cockpit trigger-show ${quiet}`);
    assert(none.includes("This trigger is spent, it fires no more.") && none.includes("This trigger has no answers."), `without an answer it printed ${none}`);
    const failed = await cockpit(a, `./cockpit trigger-show ${wrong}`);
    assert(/\[answer [^\]]+, failed\]/.test(failed) && /Error: .*no-such-model/.test(failed), `a failed answer printed ${failed}`);
    assert((await news(page, wrong)).some((n) => !n.read), "trigger-show read the news");

    const unknown = await cockpit(a, './cockpit trigger-show nobody; echo "exit $?"');
    assert(unknown.includes("There is no trigger with that id") && /exit [1-9]/.test(unknown), `an unknown id printed ${unknown}`);
    const own = (await cockpit(a, "./cockpit trigger-new job-done --name own --task x")).match(/added ([0-9a-f-]{36})/)[1];
    const thread = await cockpit(b, `./cockpit trigger-show ${own}`);
    assert(thread.includes(`assistant-show ${a}.`), `an assistant's own trigger printed ${thread}`);
    await cockpit(a, `./cockpit trigger-delete ${own}`);

    const pointed = await cockpit(a, "./cockpit trigger-list --global");
    assert(/last +Answered for Job done: global-three in zzglobal\. trigger-show prints it\./.test(pointed), `trigger-list --global printed ${pointed}`);
  });

  await run("a reaction reads itself and another global trigger", async () => {
    const id = await make(a, 'coder-news --global --name "Reads itself" --batch 0s --task x');
    const line = `./cockpit trigger-show ${id}; ./cockpit trigger-show ${counting} --entries 1`;
    await cockpit(a, `./cockpit trigger-edit ${id} --task COCKPIT64:${Buffer.from(line).toString("base64")}`);
    ring(jobs[0]);
    const [answer] = await waitAnswers(page, id, 1);
    assert(answer.text.includes("Still running, there is no answer yet.") && answer.text.includes("Run 3 in "), `the reaction read ${answer.text}`);
    await cockpit(a, `./cockpit trigger-delete ${id}`);
  });

  await run("a schedule fires on its minute", async () => {
    const id = await make(b, 'cron --cron "* * * * *" --global --once --name "Each minute" --task MAGIC');
    const [answer] = await waitAnswers(page, id, 1, 100000);
    assert(answer.text === "AIRPORT", `answered ${answer.text}`);
  });

  await run("the picks and the owners are checked", async () => {
    const wrong = await cockpit(a, "./cockpit trigger-new job-done --global --coder nobody --task x");
    assert(wrong.includes('No coder "nobody"') && wrong.includes("claude"), `a wrong coder printed ${wrong}`);
    const level = await cockpit(a, "./cockpit trigger-new job-done --global --effort absurd --task x");
    assert(!level.includes("added"), `a wrong effort printed ${level}`);
    const owned = await cockpit(a, "./cockpit trigger-new job-done --coder claude --task x");
    assert(owned.includes("Only a global trigger takes a coder"), `a coder on an own trigger printed ${owned}`);
    const own = (await cockpit(a, "./cockpit trigger-new job-done --name mine --task x")).match(/added ([0-9a-f-]{36})/)[1];
    for (const verb of [`trigger-edit ${own} --task y`, `trigger-delete ${own}`]) {
      const out = await cockpit(b, `./cockpit ${verb}`);
      assert(out.includes("belongs to another assistant"), `${verb} of another assistant printed ${out}`);
    }
    const edited = await cockpit(b, `./cockpit trigger-edit ${counting} --task "MODEL" --coder claude --model haiku`);
    assert(edited.includes("changed: task, model haiku"), `the edit printed ${edited}`);
    assert((await row(page, counting)).model === "haiku", "the edit is not on the trigger");
  });

  await run("it stores its coder and its model, nothing of the assistants moves or reaches it", async () => {
    const pick = async (model) => {
      const set = await post(page, `/assistants/${a}`, { form: "model", trigger_model: model });
      assert(set.status === 200, `the ring answered ${set.status} ${JSON.stringify(set.body)}`);
    };
    await pick("haiku");
    const made = await cockpit(a, './cockpit trigger-new coder-news --global --name "Stored" --batch 0s --task MODEL');
    const id = (made.match(UUID) || [])[0];
    assert(id && made.includes("Stored on claude, model haiku"), `trigger-new printed ${made}`);
    await pick("opus");
    ring(jobs[0]);
    assert((await waitAnswers(page, id, 1))[0].text === "model: haiku", "a pick moved later moved the trigger");
    const cli = await cockpit(b, `./cockpit trigger-edit ${id} --model cli`);
    assert(cli.includes("changed: the CLI's default model"), `trigger-edit --model cli printed ${cli}`);
    ring(jobs[0]);
    assert((await waitAnswers(page, id, 2))[0].text === "model: default", "the CLI's own default got a model");
    const listed = await cockpit(b, "./cockpit trigger-list --global");
    assert(/coder +claude\n +model +cli, the CLI's own default/.test(listed), `trigger-list --global printed ${listed}`);
    for (const [line, want] of [
      ["trigger-new job-done --global --coder copilot --task x", "model-list copilot"],
      [`trigger-edit ${id} --coder copilot`, "model-list copilot"],
      [`trigger-edit ${id} --coder default`, "needs a coder"],
      [`trigger-edit ${id} --model default`, "needs a model"],
    ]) {
      const out = await cockpit(a, `./cockpit ${line}`);
      assert(out.includes(want) && !/added|changed/.test(out), `${line} printed ${out}`);
    }
    const inside = (line) => `COCKPIT64:${Buffer.from(line).toString("base64")}`;
    await cockpit(b, `./cockpit trigger-edit ${id} --model sonnet --task ${inside('./cockpit trigger-new coder-news --global --name "Made by it" --once --task x; ./cockpit trigger-delete $(./cockpit trigger-list --global --contains "Made by it" | grep -o "^[0-9a-f-]\\{36\\}"); grep -ci memory CLAUDE.md')}`);
    ring(jobs[0]);
    const [own] = await waitAnswers(page, id, 3);
    assert(own.text.includes("Made by it on claude, model sonnet"), `a reaction's trigger-new printed ${own.text}`);
    assert(/\n0\s*(```)?$/.test(own.text.trim()), `its instruction file names the memory: ${own.text}`);
    assert(/[1-9]/.test(await cockpit(a, "grep -ci memory CLAUDE.md")), "the assistant's instruction file lost the memory");
    await cockpit(a, `./cockpit trigger-delete ${id}`);
  });

  await run("a restart in the middle of a reaction keeps one whole answer", async () => {
    const id = await make(a, 'coder-news --global --name "Restarted" --batch 0s --once --task RESTART_CHAT');
    ring(jobs[0]);
    const [answer] = await waitAnswers(page, id, 1, 60000);
    assert(answer.text.includes("before the restart") && answer.text.includes("and after it") && answer.state === "complete", `kept ${JSON.stringify(answer)}`);
    await sleep(1500);
    assert((await answersOf(page, id)).length === 1, "the restart kept the answer twice");
  });

  await run("a reaction is no coder, and deleting its trigger ends it", async () => {
    slow = await make(a, 'coder-news --global --name "Slow one" --batch 0s --task SLOW');
    ring(jobs[0]);
    await waitFor("the reaction to run", async () => { const got = await row(page, slow); return got && got.reacting; });
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    const listed = await page.evaluate(async () => (await fetch("/ctx/terminals")).text());
    assert(!listed.includes("cockpit reaction"), "the reaction stands among the coders");
    const out = await cockpit(b, `./cockpit trigger-delete ${slow}`);
    assert(out.includes("is removed"), `trigger-delete printed ${out}`);
    assert((await document(page, pageOf(slow))).status === 404, "the page of the deleted trigger stands");
    assert((await cockpit(a, "ls ../../../triggers")).includes(slow) === false, "the directory of the deleted trigger stands");
  });

  await run("the page is behind the login", async () => {
    const stranger = await browser.newContext({ ignoreHTTPSErrors: true });
    const res = await stranger.request.get(`${BASE}${pageOf(counting)}`, { maxRedirects: 0 });
    assert(res.status() === 303 && res.headers().location.startsWith("/login"), `answered ${res.status()} ${res.headers().location}`);
    await stranger.close();
  });

  await run("it stands and fires once its assistants are deleted", async () => {
    const before = (await answersOf(page, counting)).length;
    const id = await make(a, 'coder-news --global --name "Orphan" --coder claude --batch 0s --once --task EVENT_COUNT');
    for (const assistant of [a, b]) {
      const gone = await post(page, `/assistants/${assistant}`, { form: "delete" });
      assert(gone.status === 200, `the delete answered ${gone.status} ${JSON.stringify(gone.body)}`);
    }
    ring(jobs[0]);
    const [answer] = await waitAnswers(page, id, 1);
    assert(answer.text.startsWith("Run 1 in "), `answered ${answer.text}`);
    assert((await answersOf(page, counting)).length === before, "the history of a standing trigger moved");
    for (const trigger of (await json(page, "/triggers?all=1")).triggers) {
      await post(page, "/triggers", { form: "remove", id: trigger.id });
    }
    assert((await json(page, "/triggers?all=1")).triggers.length === 0, "a global trigger is left");
    await L.deleteProject(page, PROJECT).catch(() => {});
  });
});
