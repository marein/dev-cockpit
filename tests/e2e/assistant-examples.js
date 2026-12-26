const L = require("./lib");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const path = require("path");

// The examples of the empty assistants page: tapped by hand on a 390px touch
// phone and opened with the keyboard on the desktop, the coder picked, the
// message on its way and answered. What it covers stands in the README's row.
//
// It needs two fresh instances without a project and with the fake coders:
// BASE_URL offers several of them and has its projects dir mounted at
// PROJECTS_DIR. ONE_URL offers one, claude, from a directory mounted at ONE_BIN.

const ONE = process.env.ONE_URL || "";
const ONE_BIN = process.env.ONE_BIN || "";
const PROJECTS_DIR = process.env.PROJECTS_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const EXAMPLES = [
  { id: "rsvp", name: "Add an RSVP form", start: "Add an RSVP form to party-page" },
  { id: "battle", name: "Design battle", start: "I can't decide how party-page should look" },
  { id: "feature", name: "Pick the next feature", start: "What should party-page get next?" },
];
const NAMES = EXAMPLES.map((e) => e.name);
const SHEET = "dc-ctx-sheet:not([hidden])";
const COLUMN = ".dc-app > .dc-ctx";
const WORK = "[data-assistant-none]";
const MODAL = "[data-form-modal].show";
const PICK = `${MODAL} [data-coder-pick]`;
const INPUT = "dc-assistant [data-assistant-input]";
const MESSAGE = "dc-assistant [data-assistant-message]";

async function waitFor(what, read, timeout = 15000) {
  const deadline = Date.now() + timeout;
  let last;
  while (Date.now() < deadline) {
    last = await read().catch((e) => ({ error: e.message }));
    if (last && !last.error) return last;
    await sleep(150);
  }
  assert(false, `timed out waiting for ${what}, last ${JSON.stringify(last)}`);
}

const seen = (locator) => locator.first().waitFor({ state: "visible", timeout: 10000 });
const names = (page, box) => page.locator(`${box} [data-example]:visible .fw-medium`).allInnerTexts();
const typing = (page) => page.evaluate(() => document.activeElement?.matches("input, textarea, [contenteditable]") || false);
const onDisk = () => fs.readdirSync(PROJECTS_DIR).sort().join();
const USES = "Creates the project party-page.";
const picksOf = (page, box) => page.locator(`${box} :is([data-assistant-new], [data-coder-pick])`).evaluateAll((nodes) => nodes.map((n) => [n.dataset.assistantNew || n.dataset.coderPick, n.textContent.trim().replace("Start with", "New with"), n.querySelector(".dc-term-icon").innerHTML.trim()].join("|")));

async function post(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", body, headers: { Accept: "application/json" } });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
}

const living = (page) => page.evaluate(async () => {
  const holder = document.createElement("div");
  holder.innerHTML = await (await fetch("/ctx/assistants?path=/docs")).text();
  return [...holder.querySelectorAll("[data-assistant-instance]")].map((n) => n.dataset.assistantInstance);
});

async function clear(page) {
  for (const id of await living(page)) await post(page, `/assistants/${id}`, { form: "delete" });
  await waitFor("no assistant", async () => (await living(page)).length === 0);
}

async function openEmpty(page, base = BASE) {
  await page.goto(`${base}/assistants`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  assert((await L.waitUpgraded(page, ["dc-form-modal", "dc-assistant-list"])).length === 0, "the page did not upgrade");
  await seen(page.locator(WORK));
}

async function landed(page) {
  await page.waitForURL(/\/assistants\/[0-9a-f-]{36}$/, { timeout: 20000 });
  await seen(page.locator(INPUT));
  assert((await L.waitUpgraded(page, ["dc-assistant"])).length === 0, "the assistant did not upgrade");
  await page.locator(".modal-backdrop").waitFor({ state: "detached" });
  return page.url().split("/").pop();
}

// The message stands in the thread as the user's own, the box is empty and the
// coder answers.
async function answered(page, example) {
  await waitFor("the answer", async () => (await page.locator(MESSAGE).count()) === 2 && !(await page.locator("dc-assistant .working").count()));
  const first = page.locator(MESSAGE).first();
  assert((await first.innerText()).includes(example.start), `the thread begins with ${await first.innerText()}`);
  assert((await first.getAttribute("data-role")) === "user", "the message is not the user's");
  assert((await page.locator(INPUT).inputValue()) === "", "the message box is not empty");
}

// Back leads to the area's own address, which shows the assistant.
const showing = (page) => page.evaluate(() => document.querySelector("dc-assistant")?.getAttribute("assistant-id") || "");

async function doubleTap(page, locator) {
  await locator.scrollIntoViewIfNeeded();
  const box = await locator.boundingBox();
  await page.touchscreen.tap(box.x + 60, box.y + 20);
  await page.touchscreen.tap(box.x + 60, box.y + 20);
}

const dropProjects = () => fs.rmSync(path.join(PROJECTS_DIR, "party-page"), { recursive: true, force: true });

L.runFeature("assistant-examples", async ({ browser, page, run, mobilePage }) => {
  assert(ONE && ONE_BIN && PROJECTS_DIR, "ONE_URL, ONE_BIN or PROJECTS_DIR is not set, see the header");
  const phone = await mobilePage();
  const shot = async (name, target) => { if (SHOTS_DIR) await target.screenshot({ path: path.join(SHOTS_DIR, `${name}.png`) }); };
  const openSheet = async (target = phone) => {
    await target.tap('.dc-tabbar button[data-ctx-area="assistants"]');
    await seen(target.locator(`${SHEET} [data-assistants-empty]`));
    await sleep(400);
  };
  const example = (target, box, i) => target.locator(`${box} [data-example]:visible`).nth(i);
  const choose = async (target, box, i, tap = true) => {
    const row = example(target, box, i);
    if (tap) await row.tap();
    else await row.click();
    await seen(target.locator(PICK));
    await sleep(400);
  };
  assert((await living(page)).length === 0 && onDisk() === "", "the instance is not fresh");
  const fresh = (name, fn) => run(name, async () => { await clear(page); dropProjects(); await fn(); });

  await run("without an assistant the page and the phone's sheet offer the examples, the desktop's column does not", async () => {
    for (const target of [page, phone]) {
      await openEmpty(target);
      assert((await names(target, WORK)).join() === NAMES.join(), `the page offers ${await names(target, WORK)}`);
      for (const [i, e] of EXAMPLES.entries()) assert((await example(target, WORK, i).innerText()).includes(USES), `${e.id} does not say what it creates`);
      assert((await example(target, WORK, 1).innerText()).includes("Three coders"), "the battle does not say that three coders work");
      assert(await target.locator(`${WORK} [data-assistant-new-label]:visible`).count() === 1, "the New button is gone");
      const wide = await target.evaluate(() => Math.max(document.documentElement.scrollWidth - innerWidth, ...[...document.querySelectorAll(".dc-work-body")].map((n) => n.scrollWidth - n.clientWidth)));
      assert(wide <= 0, `the page is ${wide}px too wide`);
      assert(!(await typing(target)), "the empty page took the focus into a field");
    }
    assert((await names(page, COLUMN)).length === 0 && (await page.locator(COLUMN).innerText()).includes("No assistant yet."), "the column repeats the examples");
    await shot("desktop", page);
    await shot("phone", phone);
    await openSheet();
    assert((await names(phone, SHEET)).join() === NAMES.join(), `the sheet offers ${await names(phone, SHEET)}`);
    await shot("sheet", phone);
    await phone.locator(`${SHEET} .dc-ctx-body`).evaluate((n) => { n.scrollTop = n.scrollHeight; });
    const end = await phone.locator(`${SHEET} [data-assistants-empty] > :last-child`).boundingBox();
    assert(end.y + end.height <= (await phone.locator(".dc-tabbar").boundingBox()).y, "the sheet's end stands under the tab bar");
    await phone.locator(`${SHEET} .dc-sheet-close`).tap();
  });

  await run("an example shows its whole message and asks for the coder like the New button, leaving it makes nothing", async () => {
    await openEmpty(phone);
    await openEmpty(page);
    const menu = await picksOf(page, WORK);
    assert(menu.length > 1, `BASE_URL offers ${menu.length} coders`);
    for (const [i, e] of EXAMPLES.entries()) {
      await choose(phone, WORK, i);
      const got = await picksOf(phone, MODAL);
      assert(got.join("\n") === menu.join("\n"), `the choice offers ${got}`);
      assert((await phone.locator(`${MODAL} [data-form-modal-title]`).innerText()) === e.name, "the choice does not name the example");
      const message = await phone.locator(`${MODAL} [data-coder-task]`).evaluate((n) => ({ text: n.innerText.trim(), cut: n.scrollHeight > n.clientHeight + 1 || n.scrollWidth > n.clientWidth + 1 }));
      assert(message.text.startsWith(e.start) && message.text.length > 200 && !message.cut, `the message reads ${JSON.stringify(message)}`);
      assert(await phone.locator(`${MODAL} [data-coder-uses]`).innerText() === USES, "the choice does not say what it creates");
      assert(!(await typing(phone)), "the choice took the focus into a field");
      if (i === 0) await shot("choice", phone);
      for (const button of await phone.locator(`${PICK}, ${MODAL} .modal-footer .btn`).all()) {
        await button.scrollIntoViewIfNeeded();
        const hit = await button.evaluate((n) => { const b = n.getBoundingClientRect(); return b.height >= 36 && n.contains(document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2)); });
        assert(hit, `${await button.innerText()} is out of reach`);
      }
      if (i === 1) {
        await phone.locator(MODAL).evaluate((n) => { n.scrollTop = 0; });
        await phone.touchscreen.tap(195, 8);
      } else await phone.locator(`${MODAL} .modal-footer [data-bs-dismiss=modal]`).tap();
      await phone.locator(".modal-backdrop").waitFor({ state: "detached" });
    }
    await example(page, WORK, 0).focus();
    await page.keyboard.press("Enter");
    await seen(page.locator(PICK));
    await waitFor("the first coder to take the focus", () => page.locator(PICK).first().evaluate((n) => n === document.activeElement));
    await sleep(400);
    await page.keyboard.press("Escape");
    await page.locator(".modal-backdrop").waitFor({ state: "detached" });
    await waitFor("the focus back on the example", () => example(page, WORK, 0).evaluate((n) => n === document.activeElement));
    assert((await living(page)).length === 0 && onDisk() === "", "a look at the choice made something");
  });

  for (const [i, e] of EXAMPLES.entries()) {
    await fresh(`${e.name}: two taps on a coder make one assistant that answers the message, back, reload and a late pick make no second one`, async () => {
      await openEmpty(phone);
      if (i === 0) await openSheet();
      await choose(phone, i === 0 ? SHEET : WORK, i);
      const pick = phone.locator(PICK).last();
      const coder = await pick.getAttribute("data-coder-pick");
      await doubleTap(phone, pick);
      const id = await landed(phone);
      assert(await phone.locator(`${MODAL}, ${SHEET}`).count() === 0, "the choice or the sheet stayed open");
      assert(await phone.locator("dc-assistant").getAttribute("data-assistant-coder") === coder, "another coder runs it");
      await answered(phone, e);
      assert(!(await typing(phone)), "the keyboard comes up on its own");
      assert(onDisk() === "party-page", `the projects are ${onDisk()}`);
      if (i === 0) await shot("thread", phone);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await landed(phone);
      await answered(phone, e);
      await phone.goBack();
      await waitFor("the way back to the assistant", async () => (await showing(phone)) === id);
      assert(await post(page, "/assistants/new", { example: e.id, coder }).then((r) => r.status) === 200, "a late pick was refused");
      assert((await living(page)).join() === id, `there are the assistants ${await living(page)}`);
      assert(await phone.locator(MESSAGE).count() === 2, "the message went out twice");
    });
  }

  await fresh("a choice opened from the sheet outlives the list's own refresh, the New button's answer stays", async () => {
    await openEmpty(phone);
    await openSheet();
    await choose(phone, SHEET, 1);
    // The dialog closes the sheet, the page's own column refreshes unseen.
    const rows = () => phone.locator(`${COLUMN} [data-assistant-instance]`).count();
    const other = (await post(page, "/assistants/new", { form: "new" })).body;
    assert(other.id && Object.keys(other).sort().join() === "id,name", `the JSON answer is ${JSON.stringify(other)}`);
    await waitFor("the refreshed list", async () => (await rows()) === 1);
    assert(await phone.locator(PICK).first().isVisible(), "the refresh closed the choice");
    await post(page, `/assistants/${other.id}`, { form: "delete" });
    await waitFor("the examples again", async () => (await rows()) === 0 && await phone.locator(`${COLUMN} [data-example]`).count() === 3);
    assert(await phone.locator(PICK).first().isVisible(), "the refresh closed the choice");
    assert(onDisk() === "", "a plain assistant made a project");
  });

  for (const by of ["mouse", "keyboard"]) {
    await fresh(`the desktop picks the second coder by ${by}, what is typed then lands in the box`, async () => {
      await openEmpty(page);
      const want = (await picksOf(page, WORK))[1].split("|")[0];
      if (by === "mouse") {
        await choose(page, WORK, 2, false);
        await page.locator(PICK).nth(1).click();
      } else {
        await example(page, WORK, 2).focus();
        await page.keyboard.press("Enter");
        await waitFor("the first coder to take the focus", () => page.locator(PICK).first().evaluate((n) => n === document.activeElement));
        await page.keyboard.press("Tab");
        await page.keyboard.press("Enter");
      }
      const id = await landed(page);
      assert(await page.locator("dc-assistant").getAttribute("data-assistant-coder") === want, "another coder runs it");
      await answered(page, EXAMPLES[2]);
      assert((await living(page)).join() === id && onDisk() === "party-page", "not one assistant beside the project");
      // The dialog fades on over the new page and can take the focus with it.
      await page.locator("[data-form-modal]").waitFor({ state: "hidden" });
      await page.keyboard.type("Typed.");
      assert((await page.locator(INPUT).inputValue()) === "Typed.", "typing does not reach the box");
      await phone.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
      await phone.tap('.dc-tabbar button[data-ctx-area="assistants"]');
      await seen(phone.locator(`${SHEET} [data-assistant-instance]`));
      assert((await names(phone, SHEET)).length === 0, "the examples stay beside an assistant");
    });
  }

  await fresh("the choice stands as a page too, back from the thread it makes no second one, an unknown example is the empty area", async () => {
    await page.goto(`${BASE}/assistants/new?example=nope`, { waitUntil: "domcontentloaded" });
    await seen(page.locator(WORK));
    await page.goto(`${BASE}/assistants/new?example=battle`, { waitUntil: "domcontentloaded" });
    assert(await page.locator(".dc-work-title").innerText() === NAMES[1] && await page.locator("[data-coder-choice] [data-coder-task]").isVisible(), "the choice is no page");
    await page.locator('[data-coder-choice] a:text("Cancel")').click();
    await seen(page.locator(WORK));
    assert((await living(page)).length === 0 && onDisk() === "", "a look made something");
    await page.goto(`${BASE}/assistants/new?example=battle`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(page, ["dc-form-modal"]);
    const pick = page.locator("[data-coder-choice] [data-coder-pick]").first();
    await pick.dblclick();
    const id = await landed(page);
    await answered(page, EXAMPLES[1]);
    await page.goBack();
    await pick.click();
    assert((await landed(page)) === id && (await living(page)).join() === id, "a pick after back made a second assistant");
    assert(await page.locator(MESSAGE).count() === 2, "the message went out twice");
  });

  await fresh("another project named party-page is refused and stays untouched", async () => {
    fs.mkdirSync(path.join(PROJECTS_DIR, "party-page"));
    fs.writeFileSync(path.join(PROJECTS_DIR, "party-page", "compose.yaml"), "services: {}\n");
    await openEmpty(phone);
    const taken = "The name party-page is already taken.";
    assert((await phone.locator(WORK).innerText()).split(taken).length === 4, "a row does not say that the name is taken");
    await choose(phone, WORK, 0);
    assert(await phone.locator(`${MODAL} [data-coder-uses]`).innerText() === taken, "the choice does not say that the name is taken");
    await phone.locator(PICK).first().tap();
    await seen(phone.locator("[data-form-modal-error]", { hasText: taken }));
    assert((await living(page)).length === 0, "a refused pick made an assistant");
    assert(onDisk() === "party-page" && fs.readdirSync(path.join(PROJECTS_DIR, "party-page")).join() === "compose.yaml", `the projects are ${onDisk()}`);
    dropProjects();
  });

  await run("one coder is a choice too, a coder that cannot start leaves the assistant with the reason and Try again", async () => {
    const ctx = await L.newMobile(browser);
    const cli = path.join(ONE_BIN, "claude");
    try {
      const solo = await ctx.newPage();
      await solo.goto(ONE, { waitUntil: "domcontentloaded" });
      await solo.fill('input[name="username"]', "admin");
      await solo.fill('input[name="password"]', "password");
      await solo.locator('button[type="submit"]').first().click();
      await solo.waitForURL((url) => !url.pathname.startsWith("/login"));
      await openEmpty(solo, ONE);
      assert(await solo.locator(`${WORK} button[data-assistant-new]`).count() === 1, "ONE_URL offers more than one coder");
      await choose(solo, WORK, 2);
      assert(await solo.locator(PICK).count() === 1 && await solo.locator(`${MODAL} [data-coder-task]`).isVisible(), "one coder leaves no choice");
      await solo.locator(`${MODAL} .modal-footer [data-bs-dismiss=modal]`).tap();
      await solo.locator(".modal-backdrop").waitFor({ state: "detached" });
      assert((await living(solo)).length === 0, "leaving the choice made an assistant");
      await choose(solo, WORK, 2);
      fs.renameSync(cli, `${cli}.away`);
      await solo.locator(PICK).tap();
      await landed(solo);
      const why = await waitFor("the reason", async () => { const t = await solo.locator(MESSAGE).last().innerText(); return t.includes("Try again") ? t : ""; });
      assert((await solo.locator(MESSAGE).first().innerText()).includes(EXAMPLES[2].start) && why.includes("could not be started"), `the thread says ${why}`);
      await shot("failed", solo);
      fs.renameSync(`${cli}.away`, cli);
      await solo.locator(MESSAGE).last().locator("[data-assistant-retry]").tap();
      await answered(solo, EXAMPLES[2]);
      await clear(solo);
    } finally {
      if (fs.existsSync(`${cli}.away`)) fs.renameSync(`${cli}.away`, cli);
      await ctx.close();
    }
  });
});
