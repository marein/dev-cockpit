const L = require("./lib");
const { assert, BASE, sleep } = L;
const { hideSetup, showSetup } = require("./setup-page");
const fs = require("fs");
const path = require("path");

// The area of the global triggers, /triggers with the list column and the page
// of each, /triggers/:id: made, changed, read and deleted by hand on a 390px
// touch phone, whose list is a sheet of the Cockpit tab, while a desktop page
// watches both move. What it covers stands in the README's row.
//
// It needs a fresh instance of global-triggers.js with its claude inbox
// mounted, the first check wants a list without a global trigger:
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const PROJECT = "zzgtpage";
const LIST = "/triggers";
const SHEET = "dc-ctx-sheet:not([hidden])";
const COLUMN = ".dc-app > .dc-ctx";
const COCKPIT = '.dc-tabbar button[data-ctx-area="cockpit"]';
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const MODAL = "dc-form-modal .modal.show";
const LONG = Array.from({ length: 14 }, (_, i) => `Paragraph ${i} of a long answer, with enough words in it to wrap a few times on a phone.`).join("\n\n");
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}/;

const b64 = (text) => Buffer.from(text).toString("base64");
const says = (text) => `ANSWER64:${b64(text)}`;
const runs = (line) => `COCKPIT64:${b64(line)}`;
const json = (page, url) => page.evaluate(async (target) => (await fetch(target, { headers: { Accept: "application/json" } })).json(), url);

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
    await sleep(200);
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

async function fits(page, where) {
  const wide = await page.evaluate(() => Math.max(document.documentElement.scrollWidth, ...[...document.querySelectorAll(".dc-work-body, .modal-body, dc-ctx-sheet .dc-ctx-body")].map((n) => n.scrollWidth)));
  assert(wide <= 390, `${where} is ${wide}px wide`);
}

// stand reads the height of every row and the place of its buttons at each width
// of a phone. It finds and reads them in one go, a refresh in between drops them.
async function stand(page, selector) {
  const size = page.viewportSize();
  const out = [];
  for (const width of [320, 360, 390, 430]) {
    await page.setViewportSize({ width, height: size.height });
    await sleep(150);
    out.push(await page.evaluate(([at, rows]) => [...document.querySelectorAll(rows)].map((el) => {
      const box = el.getBoundingClientRect();
      const wide = [...el.querySelectorAll(".btn, .badge, dc-time")].filter((n) => n.getBoundingClientRect().right > box.right + 0.5 || n.scrollWidth > n.clientWidth + 1);
      const buttons = [...el.querySelectorAll(".btn-sm:not(.btn-icon)")].map((n) => n.getBoundingClientRect());
      return `${at}: ${box.height} [${buttons.map((b) => `${b.left - box.left} ${b.top - box.top} ${b.width}`).join(", ")}]${wide.length ? " too wide" : ""}`;
    }), [width, selector]));
  }
  await page.setViewportSize(size);
  const read = out.flat().join("\n");
  assert(read && !read.includes("too wide"), `a row does not hold what it shows:\n${read}`);
  return read;
}

const seen = (locator) => locator.first().waitFor({ state: "visible", timeout: 10000 });

L.runFeature("global-triggers-page", async ({ browser, page, run, mobilePage, bag }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  await hideSetup(page);
  const phone = await mobilePage();
  let coder = "";
  let owner = "";
  let main = "";
  const shot = async (name, target = phone) => { if (SHOTS_DIR) await target.screenshot({ path: path.join(SHOTS_DIR, `gt-${name}.png`) }); };
  const rowsAt = (target = phone, id = "") => `${target === phone ? SHEET : COLUMN} [data-global-trigger-row${id && `="${id}"`}]`;
  const rows = (target = phone) => target.locator(rowsAt(target));
  const row = (id, target = phone) => target.locator(rowsAt(target, id));
  // openList is the phone's way to the list, through the Cockpit tab.
  const openList = async () => {
    await phone.tap(COCKPIT);
    await phone.locator(`${SHEET} button[data-ctx-area="triggers"]`).tap();
    await seen(phone.locator(`${SHEET} [data-global-triggers]`));
    await L.waitUpgraded(phone, ["dc-assistant-list", "dc-global-triggers"]);
  };
  const closeList = () => phone.locator(`${SHEET} .dc-sheet-close`).tap();
  // press rests a real finger on the row and lifts it off the menu it opened,
  // L.longPress sends no touch events.
  const press = async (id) => {
    const cdp = await phone.context().newCDPSession(phone);
    const box = await row(id).boundingBox();
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: box.x + 100, y: box.y + 14 }] });
    await seen(phone.locator(".dc-context-menu"));
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await cdp.detach();
    await sleep(600);
  };
  const entries = (target = phone) => target.locator("[data-trigger-log] > [data-assistant-message]");
  const make = async (fields) => {
    const made = await post(page, LIST, { form: "new", batch: "0s", coder: "claude", model: "cli", ...fields });
    assert(made.status === 200, `the trigger answered ${made.status} ${JSON.stringify(made.body)}`);
    return made.body.id;
  };
  const listed = async (id) => (await json(page, `${LIST}?all=1`)).triggers.find((t) => t.id === id);
  // fire runs one task in a reaction of the trigger, and with it waits for its end.
  const fire = async (id, task, wait = true) => {
    const { fired } = await listed(id);
    const edited = await post(page, LIST, { form: "edit", id, task });
    assert(edited.status === 200, `the edit answered ${edited.status} ${JSON.stringify(edited.body)}`);
    ring(coder);
    await waitFor("the fire", async () => (await listed(id)).fired > fired);
    if (wait) await waitFor("its end", async () => !(await listed(id)).reacting, 40000);
  };

  await L.createProject(page, PROJECT).catch(() => {});
  const session = await post(page, "/coders/new", { name: "watched", project: await L.projectPath(page, PROJECT), coder: "claude", automatic_approval: "on", prompt: "Write the README." });
  coder = session.body.id;
  owner = (await post(page, "/assistants/new", { form: "new", coder: "claude" })).body.id;
  assert(coder && owner, "no coder or no assistant to run with");

  await run("Triggers is an area of its own, in the rail under Assistants and first of the pages in the Cockpit sheet", async () => {
    await page.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await seen(page.locator(`${COLUMN} [data-assistant-instance]`));
    assert(await page.locator(`${COLUMN} .dc-ctx-head .ti-bolt`).count() === 0, "the assistants' column carries the bolt");
    const rail = await page.$$eval(".dc-rail-areas > .dc-rail-btn", (els) => els.map((el) => el.innerText.trim().split("\n")[0]));
    assert(rail.join() === "Projects,Terminals,Editor,Assistants,Triggers", `the rail holds ${rail}`);
    await page.click(`.dc-rail a[href="${LIST}"]`);
    await page.waitForURL((url) => url.pathname === LIST);
    await seen(page.locator(".dc-work [data-global-triggers-empty]"));
    assert((await page.locator(".dc-rail .active").innerText()).startsWith("Triggers"), "the rail does not mark the area");
    assert(await page.getByRole("link", { name: "Global triggers", exact: true }).getAttribute("title") === "Global triggers", "the rail's entry has another name or tooltip");
    assert(await page.locator(".dc-work-title").innerText() === "Global triggers" && await page.title().then((title) => title.startsWith("Global triggers")), "the page has another title");
    assert(await page.locator(`${COLUMN} .dc-ctx-title`).innerText() === "Global triggers" && await page.locator(`${COLUMN} [data-assistant-instance]`).count() === 0, "another list stands beside the page");
    await shot("empty-desktop", page);
    await phone.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await phone.tap('.dc-tabbar button[data-ctx-area="assistants"]');
    await seen(phone.locator(`${SHEET} [data-assistant-instance]`));
    assert(await phone.locator(`${SHEET} .dc-ctx-head .ti-bolt`).count() === 0, "the assistants' sheet carries the bolt");
    await closeList();
    const tabs = await phone.$$eval(".dc-tabbar .dc-tabbar-btn", (els) => els.map((el) => el.textContent.trim()));
    assert(tabs.join() === "Projects,Terminals,Editor,Assistants,Cockpit", `the tab bar holds ${tabs}`);
    await openList();
    await seen(phone.locator(`${SHEET} [data-global-triggers-empty]`));
    assert(await phone.locator(`${SHEET} .dc-ctx-title`).innerText() === "Global triggers", "the sheet is not the triggers' list");
    await fits(phone, "the empty list");
    await shot("empty");
  });

  await run("the empty page says what it is good for, an example fills in the form and stores nothing", async () => {
    const want = [["Morning summary", "0 8 * * *"], ["Evening shutdown", "0 20 * * *"], ["Weekly review", "0 16 * * 5"]];
    const field = (form, name) => form.locator(`[name=${name}]:enabled:visible`).inputValue();
    const filled = async (target, [name, spec]) => {
      const form = target.locator(`${MODAL} [data-assistant-trigger-form]`);
      await seen(form);
      await L.waitUpgraded(target, ["dc-assistant-trigger"]);
      assert(await target.locator(`${MODAL} .modal-title`).innerText() === "New global trigger", "the dialog has another title");
      assert(await target.locator(`${MODAL} button[type=submit]`).innerText() === "Add global trigger", "the button has another name");
      const got = { name: await field(form, "name"), event: await field(form, "event"), spec: await field(form, "spec"), task: await field(form, "task") };
      assert(got.name === name && got.event === "cron" && got.spec === spec && got.task.length > 100, `the form holds ${JSON.stringify(got)}`);
      assert(await field(form, "coder") && await field(form, "model"), "coder and model are left to pick");
      return form;
    };
    for (const [target, box] of [[phone, `${SHEET} [data-global-triggers-empty]`], [page, ".dc-work [data-global-triggers-empty]"]]) {
      const text = await target.locator(box).innerText();
      assert(text.includes("does a task for you"), `the empty page reads ${text}`);
      const names = await target.locator(`${box} [data-example] .fw-medium`).allInnerTexts();
      assert(names.join() === want.map(([name]) => name).join(), `the examples are ${names}`);
    }
    const idea = "Got your own idea? Tell an assistant what you need and when: “Make a global trigger that reminds me every evening what I forgot to push.” Say “global” so it shows up here, otherwise it belongs to that assistant. New global trigger";
    for (const [target, box] of [[phone, `${SHEET} [data-global-triggers-empty]`], [page, ".dc-work [data-global-triggers-empty]"]]) {
      const text = (await target.locator(box).innerText()).replace(/\s+/g, " ").trim();
      assert(text.endsWith(idea), `below the examples stands ${text}`);
    }
    await phone.locator(`${SHEET} [data-global-triggers-ask] button`).tap();
    await seen(phone.locator(`${SHEET} [data-assistant-instance="${owner}"]`));
    assert(await phone.locator(`${SHEET} .dc-ctx-title`).innerText() === "Assistants", "the link does not lead to the assistants' list");
    await closeList();
    await openList();
    await page.locator(".dc-work [data-example]").last().focus();
    await page.keyboard.press("Tab");
    assert(await page.evaluate(() => document.activeElement.innerText) === "an assistant", "the link is no stop of the keyboard");
    await page.keyboard.press("Enter");
    await page.waitForURL((url) => url.pathname === `/assistants/${owner}`);
    await page.click(`.dc-rail a[href="${LIST}"]`);
    await seen(page.locator(".dc-work [data-global-triggers-empty]"));
    const last = await phone.locator(`${SHEET} [data-example]`).last().boundingBox();
    assert(last.y + last.height <= (await phone.locator(".dc-tabbar").boundingBox()).y, "the last example stands under the tab bar");
    for (const [i, example] of want.entries()) {
      if (i > 0) await openList();
      await phone.locator(`${SHEET} [data-example]`).nth(i).tap();
      const form = await filled(phone, example);
      await sleep(400);
      await fits(phone, `the form of ${example[0]}`);
      await form.locator("[name=name]").fill("Mine");
      assert(await form.locator("[name=name]").inputValue() === "Mine", "the example cannot be changed");
      await phone.locator(`${MODAL} [data-bs-dismiss=modal]`).last().tap();
      await phone.locator(MODAL).waitFor({ state: "detached" });
    }
    await page.locator(".dc-work [data-example]").nth(1).focus();
    await page.keyboard.press("Enter");
    await filled(page, want[1]);
    await waitFor("the task to take the focus", () => page.evaluate(() => document.activeElement?.name === "task"));
    await page.keyboard.press("Escape");
    await page.locator(".modal-backdrop").waitFor({ state: "detached" });
    assert((await json(page, `${LIST}?all=1`)).triggers.length === 0, "a look at an example stored it");
    await openList();
  });

  await run("a low window cuts nothing off the foot of the rail, the areas scroll", async () => {
    const size = page.viewportSize();
    await page.setViewportSize({ width: 1280, height: 440 });
    const reached = (selector) => page.locator(selector).evaluate((n) => {
      const box = n.getBoundingClientRect();
      return n.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2)) && box.bottom <= document.querySelector(".dc-rail").getBoundingClientRect().bottom;
    });
    for (const foot of ['a[href="/setup"]', ".dc-notify-bell", '[aria-label="Logout"]']) assert(await reached(`.dc-rail ${foot}`), `the rail cuts off ${foot}`);
    await waitFor("the active Triggers entry in sight", () => reached(`.dc-rail a[href="${LIST}"]`));
    const entry = '.dc-rail-areas a[href="/projects"]';
    assert(!await reached(entry), "the window is not low enough to tell");
    await page.locator(".dc-rail-areas").hover();
    await page.mouse.wheel(0, -400);
    await waitFor("Projects scrolled into sight", () => reached(entry));
    await page.setViewportSize(size);
  });

  await run("the first one is made on the phone, a refusal keeps every field", async () => {
    await phone.locator(`${SHEET} [data-global-triggers-empty] a.btn`).tap();
    const form = phone.locator(`${MODAL} [data-assistant-trigger-form]`);
    await seen(form);
    await sleep(500);
    await fits(phone, "the form");
    assert(await form.locator("[name=name]").inputValue() === "" && await form.locator("[name=task]").inputValue() === "", "the button does not open an empty form");
    await form.locator("[name=name]").fill("Nightly check");
    await form.locator("[name=spec]").fill("99 9 * * *");
    await form.locator("[name=timezone]").fill("Europe/Berlin");
    await form.locator("[name=task]").fill("Say what is open");
    const model = form.locator("select[name=model]");
    assert(await form.locator("[data-trigger-runs-on]").inputValue() === "claude" && await model.inputValue() === "cli", "coder and model do not stand on a pick");
    assert((await model.locator("option:checked").innerText()) === "Default (CLI)", "the CLI's own default has no name");
    const claude = await form.locator("select[name=model] option").allTextContents();
    await model.selectOption({ label: "Other…" });
    await phone.locator(`${MODAL} button[type=submit]`).tap();
    assert(await form.locator("[data-trigger-picks=task] [data-model-other-input]").evaluate((n) => n.offsetParent && n.validity.valueMissing), "an empty model name may be sent");
    await form.locator("[data-trigger-runs-on]").selectOption("copilot");
    await waitFor("copilot's models", async () => {
      const now = await form.locator("select[name=model]:enabled option").allTextContents();
      return now.length && now.join() !== claude.join();
    });
    assert(await form.locator("[name=task]").inputValue() === "Say what is open", "another coder took the task along");
    await form.locator("[data-trigger-runs-on]").selectOption("claude");
    await waitFor("claude's models", async () => (await form.locator("select[name=model]:enabled option").allTextContents()).join() === claude.join());
    await form.locator("select[name=model]").selectOption("haiku");
    await phone.locator(`${MODAL} button[type=submit]`).tap();
    await seen(phone.locator("[data-form-modal-error]"));
    for (const [name, value] of Object.entries({ name: "Nightly check", spec: "99 9 * * *", task: "Say what is open", coder: "claude" })) {
      assert(await form.locator(`[name=${name}]`).inputValue() === value, `the refusal lost ${name}`);
    }
    assert(await form.locator("select[name=model]").inputValue() === "haiku", "the refusal lost the model");
    await form.locator("[name=spec]").fill("0 9 * * *");
    await phone.locator(`${MODAL} button[type=submit]`).tap();
    await phone.waitForURL((url) => url.pathname.startsWith(`${LIST}/`));
    await seen(phone.locator("[data-trigger-none]"));
    await phone.locator("[data-trigger-back]").tap();
    await seen(rows());
    assert(await rows().count() === 1 && await rows().evaluate((n) => n.classList.contains("active")), "the list does not mark the open one");
    const text = await rows().innerText();
    for (const word of ["Nightly check", "Next 20", "No answer yet."]) assert(text.includes(word), `the row reads ${text}, not ${word}`);
    assert(!text.includes("0 9 * * *"), `the row still names the schedule: ${text}`);
    await seen(rows(page));
    await seen(page.locator("[data-triggers-pick]"));
    assert(await page.locator(".dc-work [data-global-triggers-empty]").isHidden(), "the page still says there is none");
    for (const target of [phone, page]) assert(await target.locator("[data-example]:visible").count() === 0, "the examples stay beside a trigger");
    await page.click(`.dc-rail a[href="${LIST}"]`);
    await page.waitForURL((url) => url.pathname.startsWith(`${LIST}/`));
    const [made] = (await json(page, LIST)).triggers;
    assert(made.coder === "claude" && made.model === "haiku", `stored ${JSON.stringify(made)}`);
    await L.waitUpgraded(page, ["dc-trigger-history"]);
    await page.click("dc-trigger-history [data-trigger-change]");
    const change = page.locator(`${MODAL} [data-assistant-trigger-form]`);
    await seen(change);
    assert(await change.locator("select[name=model]").inputValue() === "haiku", "the change does not stand on the stored model");
    await change.locator("select[name=model]").selectOption("cli");
    await page.click(`${MODAL} button[type=submit]`);
    await waitFor("the CLI's default stored", async () => (await json(page, LIST)).triggers[0].model === "cli");
    await page.click('[data-bs-target="#trigger-details"]');
    await seen(page.locator("[data-assistant-trigger-model]", { hasText: "Default (CLI)" }));
    await page.goto(`${BASE}/settings/assistant/models`, { waitUntil: "domcontentloaded" });
    assert(await page.locator("[data-model-defaults-note]").innerText() === "Applies to new assistants.", "the defaults still name the global triggers");
    await page.goto(`${BASE}${LIST}`, { waitUntil: "domcontentloaded" });
  });

  await run("a refused form page keeps what was sent", async () => {
    await phone.goto(`${BASE}${LIST}?form=new`, { waitUntil: "domcontentloaded" });
    const form = phone.locator(".card [data-assistant-trigger-form]");
    await L.waitUpgraded(phone, ["dc-assistant-trigger"]);
    await form.locator("[name=name]").fill("Kept");
    await form.locator("[name=spec]").fill("not a schedule");
    await form.locator("[name=task]").fill("Keep me\nand me");
    await form.locator("[name=once][type=checkbox]").check();
    const answered = phone.waitForResponse((res) => res.request().method() === "POST" && res.url().endsWith(LIST));
    await form.locator("button[type=submit]").tap();
    assert((await answered).status() === 400, `the refusal answered ${(await answered).status()}`);
    await seen(phone.locator(".alert-danger"));
    const kept = await form.evaluate((f) => ({ name: f.elements.name.value, spec: f.elements.spec.value, task: f.elements.task.value, event: f.elements.event.value, once: f.querySelector("[type=checkbox]").checked }));
    assert(JSON.stringify(kept) === JSON.stringify({ name: "Kept", spec: "not a schedule", task: "Keep me\nand me", event: "cron", once: true }), `the page kept ${JSON.stringify(kept)}`);
    bag.consoleErrors = bag.consoleErrors.filter((line) => !/status of 400/.test(line));
  });

  await run("both forms group the events, start on Schedule and show the fields of the picked one, before the scripts run too", async () => {
    const groups = [
      ["", "Schedule"],
      ["Jobs and coders", "Job done", "Job blocked", "Job expired", "Job closed", "Coder has news"],
      ["Compose", "Compose done", "Compose failed", "Compose declined", "Compose ended"],
      ["Forge", "Pipeline succeeded", "Pipeline failed", "Pipeline ended", "Review comment"],
    ];
    const read = (target) => target.locator("[data-assistant-trigger-form]").evaluate((form) => {
      const select = form.elements.event;
      const fields = [...form.querySelectorAll("[data-trigger-target], [data-trigger-mode], [data-trigger-batch]")];
      return {
        groups: [...select.children].map((n) => (n.tagName === "OPTGROUP" ? [n.label, ...[...n.children].map((o) => o.text)] : ["", n.text])),
        picked: select.selectedOptions[0].text,
        shown: fields.filter((n) => n.checkVisibility()).map((n) => n.dataset.triggerTarget || (n.matches("[data-trigger-mode]") ? "mode" : "batch")).join(" "),
        posts: fields.every((n) => [...n.querySelectorAll("select, input")].every((f) => f.disabled !== n.checkVisibility())),
        above: form.elements.task.getBoundingClientRect().top - form.getBoundingClientRect().top,
      };
    });
    const bare = await browser.newContext({ ignoreHTTPSErrors: true, javaScriptEnabled: false, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, storageState: await phone.context().storageState() });
    const still = await bare.newPage();
    for (const at of [`${LIST}?form=new`, `/assistants/triggers?form=new&assistant=${owner}`]) {
      await still.goto(BASE + at, { waitUntil: "load" }); // without scripts domcontentloaded does not wait for the styles
      const before = await read(still);
      assert(JSON.stringify(before.groups) === JSON.stringify(groups), `${at} lists ${JSON.stringify(before.groups)}`);
      assert(before.picked === "Schedule" && before.shown === "cron" && before.posts, `${at} starts on ${JSON.stringify(before)}`);
      await phone.goto(BASE + at, { waitUntil: "domcontentloaded" });
      await L.waitUpgraded(phone, ["dc-assistant-trigger"]);
      const after = await read(phone);
      assert(after.shown === "cron" && after.posts && Math.abs(after.above - before.above) < 1, `${at} jumps from ${JSON.stringify(before)} to ${JSON.stringify(after)}`);
      for (const [label, shown] of [["Job blocked", "job mode batch"], ["Coder has news", "coder mode batch"], ["Compose failed", "batch"], ["Review comment", "forge batch"], ["Schedule", "cron"]]) {
        await phone.locator("[data-trigger-event]").selectOption({ label });
        const now = await read(phone);
        assert(now.shown === shown && now.posts, `${at} shows ${now.shown} for ${label}`);
      }
    }
    await bare.close();
  });

  await run("one an assistant makes shows by itself, runs in sight and rings", async () => {
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    await seen(rows());
    const sent = await post(page, `/assistants/${owner}`, { form: "message", message: runs('./cockpit trigger-new coder-news --global --name "Watch the coders" --batch 0s --coder claude --task LATER') });
    assert(sent.status === 200, `the message answered ${JSON.stringify(sent)}`);
    const watch = rows().filter({ hasText: "Watch the coders" });
    await seen(watch);
    main = await watch.getAttribute("data-global-trigger-row");
    assert(UUID.test(main), `the row carries ${main}`);
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await waitFor("the assistant's own answer", async () => (await json(page, "/notifications")).notifications.some((n) => n.targetId === owner));
    await post(page, "/notifications/read", { target: owner });
    ring(coder);
    const running = row(main).locator(".dc-term-icon.working");
    await seen(running);
    const mark = await running.evaluate((icon) => ({ role: icon.getAttribute("role"), label: icon.getAttribute("aria-label"), title: icon.title, row: icon.closest("[data-global-trigger-row]").innerText }));
    assert(mark.role === "img" && mark.label.startsWith("Running") && mark.title === mark.label && !mark.row.includes("Running"), `the running row reads ${JSON.stringify(mark)}`);
    await seen(row(main).locator("[data-trigger-answer]", { hasText: "AIRPORT" }));
    await running.waitFor({ state: "detached" });
    await seen(row(main).locator(".dc-news-dot"));
    await shot("list");
    await closeList();
    await seen(phone.locator(`${COCKPIT} [data-cockpit-dot]`));
    await seen(page.locator('.dc-rail a[href="/triggers"] .dc-news-dot'));
    for (const target of [phone, page]) assert(await target.locator('[data-notify-any="assistant"]:visible').count() === 0, "its news marks the assistants");
    await phone.tap(COCKPIT);
    await seen(phone.locator(`${SHEET} button[data-ctx-area="triggers"] .dc-news-dot`));
    await shot("cockpit");
    await closeList();
    await phone.tap('.dc-tabbar button[data-ctx-area="assistants"]');
    await seen(phone.locator(`${SHEET} [data-assistant-instance]`));
    assert(await phone.locator(`${SHEET} [data-assistant-instance="${main}"]`).count() === 0, "it stands among the assistants");
    await closeList();
  });

  await run("the answers read like an assistant's, with their files", async () => {
    await fire(main, runs("mkdir assistant-files; echo '# Old' > assistant-files/old.md; printf '%s' '<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"300\" height=\"200\"><rect width=\"300\" height=\"200\" fill=\"teal\"/><script>window.top.pwned=1</script></svg>' > trigger-files/a.svg; echo '<script>document.title=1</script>' > trigger-files/a.html; echo '# Plan' > 'trigger-files/my plan.md'; ln -sf /etc/hostname trigger-files/out; echo made"));
    await fire(main, says(`# Two projects\n\nRead **both**.\n\n\`\`\`\n${"wide ".repeat(40)}\n\`\`\`\n\n![Chart](trigger-files/a.svg)\n\nThe [report](trigger-files/a.html) and [nothing](trigger-files/out), the [plan](trigger-files/my plan.md). Before: [old](assistant-files/old.md), trigger-files/a.svg. Missing: [gone](trigger-files/gone.md).\n\n<img src=x onerror=alert(1)>`));
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    await waitFor("its news", async () => (await json(page, "/notifications")).notifications.some((n) => n.targetId === `trigger:${main}` && !n.read));
    await seen(row(main).locator(".dc-news-dot"));
    await row(main).tap({ position: { x: 100, y: 14 } });
    await phone.waitForURL((url) => url.pathname === `${LIST}/${main}`);
    await waitFor("its news read by opening it", async () => (await json(page, "/notifications")).notifications.every((n) => n.targetId !== `trigger:${main}` || n.read));
    await phone.locator('.dc-rail [data-notify-any="trigger"].d-none').waitFor({ state: "attached" });
    await seen(entries());
    const top = entries().first();
    assert(await top.locator("h1").innerText() === "Two projects" && await top.locator("strong").innerText() === "both", "the Markdown is not rendered");
    assert((await top.locator("[data-assistant-note-headline]").innerText()).includes("Coder ended its turn"), `the head reads ${await top.locator("[data-assistant-note-headline]").innerText()}`);
    assert(await top.locator("[onerror]").count() === 0, "raw HTML of an answer is on the page");
    await fits(phone, "the history");
    await waitFor("the picture", () => top.locator("img.dc-assistant-media").evaluate((img) => img.complete && img.naturalWidth === 300));
    await top.locator("img.dc-assistant-media").tap();
    await seen(phone.locator(".pswp--open"));
    await phone.goBack();
    await phone.locator(".pswp--open").waitFor({ state: "detached" });
    assert(new URL(phone.url()).pathname === `${LIST}/${main}`, "Back left the page with the viewer");
    const media = `${BASE}${LIST}/${main}/media/`;
    for (const [text, file] of [["old", "assistant-files/old.md"], ["trigger-files/a.svg", "trigger-files/a.svg"]]) {
      assert(await top.locator("a", { hasText: text }).evaluate((link) => link.href) === media + file, `${text} leads elsewhere`);
    }
    const [spaced] = await Promise.all([phone.waitForEvent("download"), top.locator("a", { hasText: "plan" }).tap()]);
    assert(spaced.suggestedFilename() === "my plan.md" && fs.readFileSync(await spaced.path(), "utf8") === "# Plan\n", `a file with a space came as ${spaced.suggestedFilename()}`);
    const gone = entries().filter({ hasText: "Two projects" }).locator("a", { hasText: "gone" });
    const toast = phone.locator(".dc-toast", { hasText: "This file was moved or deleted." });
    await gone.tap();
    await seen(toast);
    assert(new URL(phone.url()).pathname === `${LIST}/${main}`, `a missing file leads to ${phone.url()}`);
    await toast.waitFor({ state: "detached" });
    await fire(main, runs("echo back > trigger-files/gone.md; echo written"));
    const [back] = await Promise.all([phone.waitForEvent("download"), gone.tap()]);
    assert(back.suggestedFilename() === "gone.md" && fs.readFileSync(await back.path(), "utf8") === "back\n", `a file that is back came as ${back.suggestedFilename()}`);
    assert(await toast.count() === 0, "a file that is back counts as missing");
    for (const [file, want] of [["assistant-files/old.md", 200], ["trigger-files/a.html", 200], ["trigger-files/a.svg", 200], ["trigger-files/my%20plan.md", 200], ["trigger-files/out", 404], ["..%2fhistory.json", 404], ["%2e%2e/history.json", 404], ["CLAUDE.md", 404], ["cockpit", 404], ["%2fetc%2fhostname", 404]]) {
      const got = await phone.request.get(media + file);
      assert(got.status() === want, `${file} answered ${got.status()}`);
      if (want === 200) assert(got.headers()["content-security-policy"] === "sandbox" && got.headers()["x-content-type-options"] === "nosniff", `${file} may run script here`);
    }
    await shot("answer");
  });

  await run("the fold button is a square, a finger hits more of it than it shows", async () => {
    const read = (target) => target.locator("[data-trigger-fold]").evaluate((button) => {
      const box = button.getBoundingClientRect();
      const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
      const hits = (by) => [[-by, 0], [by, 0], [0, -by], [0, by]].every(([dx, dy]) => document.elementFromPoint(x + dx, y + dy)?.closest("[data-trigger-fold]") === button);
      return { width: box.width, height: box.height, finger: hits(21), shown: hits(box.width / 2 - 1), x, y };
    });
    const open = phone.locator("[data-trigger-details].show");
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await page.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    for (const target of [phone, page]) await L.waitUpgraded(target, ["dc-trigger-history"]);
    const [touch, desk] = [await read(phone), await read(page)];
    for (const got of [touch, desk]) assert(Math.abs(got.width - got.height) < 1 && got.height < 36 && got.shown, `the button reads ${JSON.stringify(got)}`);
    assert(touch.finger && !desk.finger, `a tap area of 44px stands on the phone ${touch.finger}, on the desktop ${desk.finger}`);
    await phone.touchscreen.tap(touch.x - 20, touch.y + 20);
    await seen(open);
    await phone.touchscreen.tap(touch.x + 20, touch.y - 20);
    await open.waitFor({ state: "hidden" });
    // Left open there, the desktop page would read the news of the checks below.
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  });

  await run("a new answer stands on top and moves nothing a reader reads", async () => {
    await fire(main, says(LONG));
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await seen(entries());
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    assert(await entries().first().locator("[data-assistant-note-fold]").count() === 0, "the newest answer is folded");
    const second = phone.locator(`#message-${await entries().filter({ hasText: "Two projects" }).getAttribute("data-message-id")}`);
    await second.locator("[data-assistant-note-fold]").tap();
    await seen(second.locator("h1"));
    await second.locator("[data-assistant-text] p").first().scrollIntoViewIfNeeded();
    await sleep(600);
    const line = second.locator("[data-assistant-text] p").first();
    const before = (await line.boundingBox()).y;
    const count = await entries().count();
    await fire(main, says("Something **new**"));
    await waitFor("the new entry", async () => await entries().count() === count + 1);
    const after = (await line.boundingBox()).y;
    assert(Math.abs(after - before) <= 1, `the line moved from ${before} to ${after}`);
    assert(await second.locator("[data-assistant-text]").isVisible(), "the unfolded answer closed");
    const jump = phone.locator("[data-trigger-new-answer]");
    await seen(jump);
    await shot("jump");
    await jump.tap();
    await waitFor("the top", () => phone.locator("[data-trigger-scroll]").evaluate((n) => n.scrollTop === 0));
    assert(await jump.isHidden(), "the button stands at the top");
    assert((await entries().first().innerText()).includes("Something new"), "the newest does not stand on top");
    await waitFor("its news read", async () => (await json(page, "/notifications")).notifications.filter((n) => n.targetId === `trigger:${main}`).every((n) => n.read));
  });

  await run("at the top a long answer leaves the one being read, a short one shows", async () => {
    const scroller = phone.locator("[data-trigger-scroll]");
    const jump = phone.locator("[data-trigger-new-answer]");
    await fire(main, says(LONG));
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await seen(entries());
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    const read = phone.locator(`#message-${await entries().first().getAttribute("data-message-id")}`);
    const before = (await read.boundingBox()).y;
    assert(await scroller.evaluate((n) => n.scrollTop) === 0, "the page does not stand at its top");
    await fire(main, says(LONG));
    await seen(jump);
    const after = (await read.boundingBox()).y;
    // The Running row stood over it meanwhile, at the top it shows by itself.
    assert(after >= before - 1 && after - before <= 60, `the answer moved from ${before} to ${after}`);
    await jump.tap();
    await waitFor("the top", () => scroller.evaluate((n) => n.scrollTop === 0));
    await fire(main, says("Short"));
    await waitFor("the short one", async () => (await entries().first().innerText()).includes("Short"));
    assert(await scroller.evaluate((n) => n.scrollTop) === 0 && await jump.isHidden(), "a short answer does not show at the top");
  });

  await run("news opens the answer it is about and marks it read", async () => {
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await fire(main, says(`The one that rang. ${LONG}`));
    const rang = (await json(page, "/notifications")).notifications.find((n) => n.targetId === `trigger:${main}` && !n.read);
    const id = rang.url.split("#message-")[1];
    await phone.tap(COCKPIT);
    await phone.locator(`dc-ctx-sheet a[data-notify-target="trigger:${main}"]:visible`).first().tap();
    await phone.waitForURL((url) => url.hash === `#message-${id}`);
    await waitFor("it on the screen", async () => { const box = await phone.locator(`#message-${id}`).boundingBox(); return box && box.y > 30 && box.y < 400; });
    await waitFor("it read", async () => (await json(page, "/notifications")).notifications.filter((n) => n.targetId === `trigger:${main}`).every((n) => n.read));
    const older = await entries().nth(3).getAttribute("data-message-id");
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await phone.goto(`${BASE}${LIST}/${main}#message-${older}`, { waitUntil: "domcontentloaded" });
    await waitFor("an older one unfolded", async () => (await phone.locator(`#message-${older} [data-assistant-text]`).isVisible()) && (await phone.locator(`#message-${older}`).boundingBox()).y < 700);
  });

  await run("an open approval stands on the page with its buttons, the dialog elsewhere", async () => {
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    const count = await entries().count();
    await L.createProject(page, "zzgtgone").catch(() => {});
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await fire(main, runs("./cockpit project-delete zzgtgone"));
    const card = phone.locator("dc-approval");
    await seen(card);
    await seen(page.locator(`${DIALOG} [data-approval-what]`));
    assert((await card.locator("[data-approval-what]").innerText()).includes("zzgtgone"), "the card does not name what it asks");
    assert(await phone.locator(DIALOG).count() === 0, "the dialog stands over the card");
    await fits(phone, "the approval");
    await shot("approval");
    await waitFor("Approve", () => card.locator("[data-approval-approve]").isEnabled());
    await card.locator("[data-approval-deny]").tap();
    await card.waitFor({ state: "detached" });
    await page.waitForSelector(DIALOG, { state: "detached" });
    await waitFor("its note", async () => await phone.locator("[data-assistant-approval-note=declined]").count() === 1 && await entries().count() === count + 2);
    await fire(main, runs("./cockpit project-delete zzgtgone"));
    await seen(card);
    await phone.locator("[data-trigger-back]").tap();
    await seen(row(main).locator("[data-trigger-asks]"));
    await closeList();
    await phone.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await seen(phone.locator(`${DIALOG} [data-approval-what]`));
    await waitFor("Approve", () => phone.locator(`${DIALOG} .swal2-confirm`).isEnabled());
    await phone.locator(`${DIALOG} .swal2-confirm`).tap();
    await waitFor("the project gone", async () => !(await page.evaluate(async () => (await fetch("/projects")).text())).includes("project-zzgtgone"));
    await phone.locator(DIALOG).waitFor({ state: "detached" });
    await openList();
    await seen(row(main));
    assert(await row(main).locator("[data-trigger-asks]").count() === 0, "the row still asks");
    await closeList();
  });

  await run("a change in another tab shows, with the details left open", async () => {
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    await phone.locator("[data-trigger-card] [data-bs-toggle=collapse]").tap();
    await seen(phone.locator("[data-assistant-trigger-task]"));
    await page.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await page.locator("dc-trigger-history [data-trigger-change]").click();
    const form = page.locator(`${MODAL} [data-assistant-trigger-form]`);
    await seen(form);
    assert(await form.locator("[name=event]").isDisabled(), "the event can be changed");
    assert(await form.locator("[data-trigger-runs-on]").inputValue() === "claude", "the form lost the coder");
    await form.locator("[name=name]").fill("Renamed <b>one</b>");
    await form.locator("[name=task]").fill("Another task");
    await form.locator("[name=task]").press("Tab");
    await page.locator(`${MODAL} button[type=submit]`).click();
    for (const target of [phone, page]) {
      await waitFor("the new name", async () => await target.locator("h1[data-trigger-heading]").innerText() === "Renamed <b>one</b>" && (await target.title()).includes("Renamed <b>one</b>"));
    }
    assert(await phone.locator("[data-assistant-trigger-task]").innerText() === "Another task", "the task did not follow");
  });

  await run("the keyboard opens a row and its menu changes it", async () => {
    const beside = await make({ event: "job-done", name: "Open beside", task: "x" });
    await page.goto(`${BASE}${LIST}/${beside}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(page, ["dc-global-triggers", "dc-form-modal"]);
    await row(main, page).focus();
    await row(main, page).click({ button: "right" });
    await page.locator(".dc-context-menu .dropdown-item", { hasText: "Change" }).click();
    await seen(page.locator(`${MODAL} [data-assistant-trigger-form]`));
    await waitFor("the task to take the focus", () => page.evaluate(() => document.activeElement?.name === "task"));
    await page.keyboard.press("Escape");
    await page.locator(MODAL).waitFor({ state: "detached" });
    await row(main, page).focus();
    const other = await make({ event: "job-done", name: "Beside it", task: "x" });
    await seen(row(other, page));
    assert(await row(main, page).evaluate((n) => n === document.activeElement), "the refresh took the focus off the row");
    await post(page, LIST, { form: "remove", id: other });
    await row(other, page).waitFor({ state: "detached" });
    await page.keyboard.press("Enter");
    await page.waitForURL((url) => url.pathname === `${LIST}/${main}`);
    await waitFor("its row marked", () => row(main, page).evaluate((n) => n.classList.contains("active")));
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await page.click(`.dc-rail a[href="${LIST}"]`);
    await page.waitForURL((url) => url.pathname === `${LIST}/${main}`);
    await post(page, LIST, { form: "remove", id: beside });
  });

  await run("the list keeps the row being looked at where it is", async () => {
    const made = [];
    for (let i = 0; i < 12; i += 1) made.push(await make({ event: "job-done", name: `Filler ${i}`, task: "x" }));
    const grows = await make({ event: "coder-news", name: "Grows", task: says("x") });
    made.push(grows);
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    await seen(row(grows));
    const scroller = phone.locator(`${SHEET} .dc-ctx-body`);
    const order = await rows().evaluateAll((rows) => rows.map((n) => n.dataset.globalTriggerRow));
    assert(order.indexOf(grows) < order.indexOf(made[8]), "the growing row stands below the one looked at");
    await scroller.evaluate((n, id) => { n.scrollTop += n.querySelector(`[data-global-trigger-row="${id}"]`).getBoundingClientRect().top - n.getBoundingClientRect().top - 120; }, made[8]);
    await sleep(600);
    const y = async () => (await row(made[8]).boundingBox()).y;
    const before = await y();
    const holds = async (what, off = 1) => {
      await sleep(600);
      const now = await y();
      assert(Math.abs(now - before) <= off, `${what} moved the row from ${before} to ${now}`);
    };
    const count = order.length;
    made.push(await make({ event: "job-done", name: "On top", task: "x" }));
    await waitFor("the new row", async () => await rows().count() === count + 1);
    await holds("a new trigger");
    const height = (await row(grows).boundingBox()).height;
    await fire(grows, says("Long enough to take the second line of the row on a phone, and then some more of it."));
    await waitFor("the row to grow", async () => (await row(grows).boundingBox()).height > height + 5);
    await holds("a longer answer");
    await post(page, LIST, { form: "remove", id: made.pop() });
    await waitFor("the row gone", async () => await rows().count() === count);
    await holds("a deleted trigger");
    await row(made[8]).tap({ position: { x: 100, y: 14 } });
    await phone.waitForURL((url) => url.pathname === `${LIST}/${made[8]}`);
    await phone.locator("[data-trigger-back]").tap();
    await seen(row(made[8]));
    await holds("the way there and back", 3);
    await scroller.evaluate((n) => { n.scrollTop = 0; });
    made.push(await make({ event: "job-done", name: "At the top", task: "x" }));
    await seen(rows().filter({ hasText: "At the top" }));
    await sleep(600);
    assert(await scroller.evaluate((n) => n.scrollTop) === 0, "a new trigger does not show at the top");
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    for (const id of made) await post(page, LIST, { form: "remove", id });
  });

  await run("the list goes on after the menu of a long press", async () => {
    const gone = await make({ event: "job-done", name: "Pressed", task: "x" });
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    await seen(row(gone));
    const menu = phone.locator(".dc-context-menu");
    await press(gone);
    await menu.locator(".dropdown-item", { hasText: "Delete" }).tap();
    await phone.locator(`${DIALOG} .swal2-confirm`).tap();
    await row(gone).waitFor({ state: "detached", timeout: 5000 });
    await phone.locator(".swal2-container").waitFor({ state: "detached" });
    await press(main);
    await phone.locator(`${SHEET} .dc-ctx-title`).tap();
    await menu.waitFor({ state: "detached" });
    const came = await make({ event: "job-done", name: "After the menu", task: "x" });
    await row(came).waitFor({ state: "visible", timeout: 5000 });
    await post(page, LIST, { form: "remove", id: came });
    await row(came).waitFor({ state: "detached", timeout: 5000 });
  });

  await run("done and expired ones keep their place and all stand in the one list", async () => {
    const spent = [];
    for (let i = 0; i < 7; i += 1) spent.push(await make({ event: "cron", spec: "0 9 * * *", name: `Spent ${i}`, until: "1s", task: "x" }));
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    const over = rows().filter({ has: phone.locator("[data-trigger-state]", { hasText: /^Expired$/ }) });
    await waitFor("the spent ones", async () => await over.count() === 7, 40000);
    const order = await rows().evaluateAll((els) => els.map((n) => n.dataset.globalTriggerRow));
    assert(order.length === 9 && order.slice(0, 7).join() === [...spent].reverse().join(), `the list holds ${order}`);
    assert((await over.locator("[data-trigger-next]").allInnerTexts()).join() === Array(7).fill("No next run").join(), "an expired one names a next run");
    await row(spent[0]).locator("[data-trigger-menu]").tap();
    await seen(phone.locator(".dc-context-menu"));
    assert(!(await phone.locator(".dc-context-menu").innerText()).match(/Change|Pause|Resume/), "a spent one can be changed or paused");
    await phone.keyboard.press("Escape");
    for (const id of spent) await post(page, LIST, { form: "remove", id });
    await waitFor("the spent ones gone", async () => await rows().count() === 2);
  });

  await run("a pause from the row's menu shows on both devices and lets nothing fire, a resume from the page makes up for nothing", async () => {
    const cron = await make({ event: "cron", spec: "0 9 * * *", name: "Each morning", task: "x" });
    await fire(main, says("before the pause"));
    await page.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(page, ["dc-trigger-history"]);
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    const line = (id, target) => row(id, target).locator("[data-trigger-next]");
    await seen(line(cron).filter({ hasText: "Next 20" }));
    const order = () => rows().evaluateAll((els) => els.map((n) => n.dataset.globalTriggerRow).join());
    const before = await order();
    const state = (id, target) => row(id, target).locator("[data-trigger-state]");
    const [stood, schedule] = [await stand(phone, rowsAt()), await stand(phone, rowsAt(phone, cron))];
    for (const id of [cron, main]) {
      await row(id).locator("[data-trigger-menu]").tap();
      await phone.locator(".dc-context-menu .dropdown-item", { hasText: "Pause" }).tap();
      for (const target of [phone, page]) await seen(state(id, target).filter({ hasText: /^Paused$/ }));
    }
    await seen(line(cron).filter({ hasText: /^No next run$/ }));
    assert(await stand(phone, rowsAt()) === stood, "a pause changes the height of a row");
    assert(await row(cron).locator(".dc-term-icon[aria-label]").count() === 0, "the icon says Paused beside the badge");
    assert(await phone.locator(DIALOG).count() === 0 && await order() === before, "a pause asks or moves the row");
    assert(await phone.evaluate((at) => new Set(["heading", "event"].map((part) => getComputedStyle(document.querySelector(`${at} [data-trigger-${part}]`)).color)).size, rowsAt(phone, main)) === 1, "the paused row is not greyed out");
    await seen(page.locator("[data-trigger-stand]", { hasText: /^Paused$/ }));
    const { fired } = await listed(main);
    ring(coder);
    await sleep(2500);
    assert((await listed(main)).fired === fired && (await listed(main)).pending === 0, "a paused trigger took an event");
    await page.locator('[data-trigger-pause="resume"]').click();
    await seen(page.locator('[data-trigger-pause="pause"][aria-label="Pause"]'));
    await state(main).waitFor({ state: "detached" });
    await sleep(1500);
    assert((await listed(main)).fired === fired, "the resume made up for the pause");
    ring(coder);
    await waitFor("one fire", async () => (await listed(main)).fired === fired + 1 && !(await listed(main)).reacting);
    await post(page, LIST, { form: "edit", id: cron, until: "1s" });
    await waitFor("the cockpit's next look for expired ones, one every ten seconds", async () => (await listed(cron)).state === "expired");
    await seen(state(cron).filter({ hasText: /^Expired$/ }));
    assert(await stand(phone, rowsAt(phone, cron)) === schedule, "the end changes the height of a row");
    await post(page, LIST, { form: "remove", id: cron });
    await waitFor("the schedule gone", async () => await rows().count() === 2);
  });

  await run("an assistant's own tab holds its own ones alone and pauses and resumes them", async () => {
    await post(page, "/assistants/triggers", { form: "new", assistant: owner, event: "job-done", name: "Its own", task: "x" });
    await page.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await page.click("[data-assistant-triggers-tab]");
    await seen(page.locator("[data-assistant-trigger]"));
    const names = await page.locator("[data-assistant-trigger-name]").allInnerTexts();
    assert(names.join() === "Its own", `the tab holds ${names}`);
    const pause = page.locator("[data-assistant-trigger-pause]");
    const paused = page.locator("[data-assistant-trigger] [data-trigger-state]", { hasText: /^Paused$/ });
    const places = () => page.evaluate(() => [...document.querySelectorAll("[data-assistant-trigger], [data-assistant-trigger] .btn-sm:not(.btn-icon)")].map((n) => { const b = n.getBoundingClientRect(); return `${b.top} ${b.height}`; }));
    const stood = await places();
    assert(new Set(stood.slice(1)).size === 1 && stood.length === 4, `the buttons stand at ${stood}`);
    await pause.filter({ hasText: "Pause" }).click();
    await seen(paused);
    await seen(pause.filter({ hasText: "Resume" }));
    assert((await places()).join() === stood.join(), "a pause changes the lines of the row's buttons");
    await pause.filter({ hasText: "Resume" }).click();
    await paused.waitFor({ state: "detached" });
    await seen(pause.filter({ hasText: "Pause" }));
    assert((await places()).join() === stood.join(), "a resume changes the lines of the row's buttons");
    const global = await rows().allInnerTexts();
    assert(global.length === 2 && !global.join().includes("Its own"), `the list holds ${global}`);
  });

  await run("nothing of it opens without a session, for a guest or with an extension's token", async () => {
    const made = await page.evaluate(async (assistant) => {
      const csrf_token = document.querySelector('meta[name="csrf-token"]').content;
      const send = (url, fields, Accept) => fetch(url, { method: "POST", body: new URLSearchParams({ csrf_token, ...fields }), headers: { Accept } });
      const link = await (await send("/settings/sharing/new", { amount: "1", unit: "hours", name: "gtpage", assistant }, "text/html")).text();
      const token = await (await send("/settings/browser", { form: "new-token", name: "gtpage" }, "application/json")).json();
      return { link, token: token.token };
    }, owner);
    const link = (made.link.match(/value="[^"]*(\/share\/[^"]+)"/) || [])[1];
    assert(link && made.token, `no link or no token: ${link} ${made.token}`);
    const stranger = await browser.newContext({ ignoreHTTPSErrors: true });
    const guest = await stranger.newPage();
    await guest.goto(BASE + link, { waitUntil: "domcontentloaded" });
    await seen(guest.locator(".dc-app"));
    assert(await guest.locator('.dc-rail .ti-bolt, .dc-tabbar .ti-bolt, a[href*="/triggers"]').count() === 0, "a guest's page leads to the triggers");
    const base = new URL(guest.url()).pathname.split("/").slice(0, 3).join("/");
    for (const at of [LIST, "/ctx/triggers", `${LIST}?form=new`, `${LIST}/${main}`, `${LIST}/${main}?after=`, `${LIST}/${main}/media/trigger-files/a.html`]) {
      for (const headers of [{}, { Authorization: `Bearer ${made.token}` }]) {
        const res = await stranger.request.get(BASE + at, { maxRedirects: 0, headers });
        assert(res.status() === 303 && res.headers().location.startsWith("/login"), `${at} answered ${res.status()}`);
      }
      const json = await stranger.request.get(BASE + at, { maxRedirects: 0, headers: { Accept: "application/json", Authorization: `Bearer ${made.token}` } });
      assert(json.status() === 401, `${at} answered a token ${json.status()}`);
      const under = await stranger.request.get(BASE + base + at, { maxRedirects: 0 });
      assert(under.status() === 404, `the link opens ${at} with ${under.status()}`);
    }
    for (const at of [`/assistants/triggers/${main}`, `/assistants/triggers?form=edit&id=${main}`]) assert((await page.request.get(BASE + at)).status() === 404, `the old address ${at} answers`);
    await stranger.close();
  });

  await run("deleting asks first, and another tab leaves with it", async () => {
    await phone.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    await page.goto(`${BASE}${LIST}/${main}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(page, ["dc-trigger-history"]);
    await phone.locator("[data-trigger-delete]").tap();
    await seen(phone.locator(DIALOG));
    await phone.locator(`${DIALOG} .swal2-cancel`).tap();
    await phone.locator(DIALOG).waitFor({ state: "detached" });
    assert(await listed(main), "Cancel deleted it");
    await phone.locator("[data-trigger-delete]").tap();
    await phone.locator(`${DIALOG} .swal2-confirm`).tap();
    for (const target of [phone, page]) {
      await target.waitForURL((url) => url.pathname.startsWith(LIST) && !url.pathname.endsWith(main), { timeout: 10000 });
      await seen(target.locator("dc-trigger-history h1", { hasText: "Nightly check" }));
    }
    assert(await row(main, page).count() === 0, "its row stands");
    assert((await phone.request.get(`${BASE}${LIST}/${main}`)).status() === 404, "its page stands");
    for (const trigger of (await json(page, `${LIST}?all=1`)).triggers) await post(page, LIST, { form: "remove", id: trigger.id });
    await seen(phone.locator(".dc-work [data-global-triggers-empty]"));
  });

  await post(page, `/assistants/${owner}`, { form: "delete" }).catch(() => {});
  await L.deleteProject(page, PROJECT).catch(() => {});
  await showSetup(page).catch(() => {});
});
