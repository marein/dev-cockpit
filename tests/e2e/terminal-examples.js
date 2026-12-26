const L = require("./lib");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const path = require("path");

// The examples of the empty terminals area: tapped by hand on a 390px touch
// phone and opened with the keyboard on the desktop, the coder picked, the
// Party page crashed for real. What it covers stands in the README's row.
//
// It needs two fresh instances without a project and with the fake coders:
// BASE_URL offers several of them and reaches a Docker daemon, with
// nginx:1-alpine local and its projects dir mounted at PROJECTS_DIR. ONE_URL
// offers one coder and has no docker on its PATH.

const ONE = process.env.ONE_URL || "";
const PROJECTS_DIR = process.env.PROJECTS_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const NAMES = ["Add confetti", "Crash the party"];
const SHEET = "dc-ctx-sheet:not([hidden])";
const COLUMN = ".dc-app > .dc-ctx";
const WORK = ".dc-work-body [data-terminals-empty]";
const MODAL = "[data-form-modal].show";
const PICK = `${MODAL} [data-coder-pick]`;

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
const example = (page, box, i) => page.locator(`${box} [data-example]:visible`).nth(i);
const onDisk = () => fs.readdirSync(PROJECTS_DIR).sort().join();
const idOf = (page) => page.url().split("?")[0].split("/").pop();
const post = (page, url, fields = {}) => page.evaluate(async ([target, values]) => {
  const body = new URLSearchParams(values);
  body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
  return (await fetch(target, { method: "POST", body, headers: { Accept: "application/json" } })).status;
}, [url, fields]);

// The live terminals as addresses, read from the strip's own fragment.
const running = (page) => page.evaluate(async () => {
  const holder = document.createElement("div");
  holder.innerHTML = await (await fetch("/terminal-tabs?path=/docs")).text();
  return [...holder.querySelectorAll("a.terminal-tab")].map((n) => n.getAttribute("href"));
});

async function stopAll(page) {
  for (const url of await running(page)) await post(page, `${url}/delete`);
  await waitFor("no terminal", async () => (await running(page)).length === 0);
}

const typeIn = (page, id, line) => page.evaluate(async ([at, text]) => fetch(`/shells/${at}/input`, {
  method: "POST",
  headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
  body: JSON.stringify({ items: [{ text }, { control: "enter" }] }),
}), [id, line]);

const screenOf = (page, id) => page.evaluate(async (at) => (await (await fetch(`/shells/${at}/copy`)).json()).text || "", id);

// The end of ab's output with the prompt under it.
const crashed = (page, id) => waitFor("the end of ab", async () => {
  const text = await screenOf(page, id);
  return /\(longest request\)\s+\S[\s\S]*[$#]\s*$/.test(text) ? text : "";
}, 90000);

function assertCrashed(text) {
  assert(text.replace(/\n/g, "").includes("docker run --rm -it --network container:$(docker compose ps -q web) httpd:2-alpine ab -n 10000 -c 100 http://127.0.0.1/"), `the shell does not show its command: ${text}`);
  assert(/Complete requests:\s+10000\s+Failed requests:\s+0\s/.test(text) && /Requests per second:\s+[\d.]+/.test(text), `the crash ends with ${text}`);
}

// Where the shell stands, whether the page runs and what is left of ab.
async function leftBehind(page, id) {
  await typeIn(page, id, "clear; echo in-$(basename $PWD); docker ps --all --format '{{.Names}}={{.State}}={{.Image}}' | grep -E 'party-page|httpd'; echo listed");
  const left = await waitFor("the containers", async () => { const t = await screenOf(page, id); return /\nlisted/.test(t) ? t : ""; });
  assert(left.includes("in-party-page") && left.includes("party-page-web-1=running") && !left.includes("=httpd:"), `there is ${left}`);
}

async function openEmpty(page, base = BASE) {
  await page.goto(`${base}/terminals`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  assert((await L.waitUpgraded(page, ["dc-form-modal", "terminal-tabs"])).length === 0, "the page did not upgrade");
  await seen(page.locator(WORK));
}

async function openSheet(page) {
  await page.tap('.dc-tabbar button[data-ctx-area="terminals"]');
  await seen(page.locator(`${SHEET} [data-terminals-empty]`));
  await sleep(400);
}

async function openChoice(page, box, tap = true) {
  if (tap) await example(page, box, 0).tap();
  else await example(page, box, 0).click();
  await seen(page.locator(PICK));
  await sleep(400);
}

async function landed(page, kind) {
  await page.waitForURL(new RegExp(`/${kind}/[0-9a-zA-Z_-]+$`), { timeout: 20000 });
  await seen(page.locator("terminal-attach"));
  assert((await L.waitUpgraded(page, ["terminal-attach"])).length === 0, "the terminal did not upgrade");
  return idOf(page);
}

async function doubleTap(page, locator) {
  const box = await locator.boundingBox();
  await page.touchscreen.tap(box.x + 60, box.y + 20);
  await page.touchscreen.tap(box.x + 60, box.y + 20);
}

// Reload and back each show a terminal that already runs.
async function staysOne(page, url) {
  await page.reload({ waitUntil: "domcontentloaded" });
  await seen(page.locator("terminal-attach"));
  await page.goBack({ waitUntil: "domcontentloaded" }).catch(() => {});
  await sleep(800);
  const left = await running(page);
  assert(left.length === 1 && left[0] === url, `back and reload left ${left}`);
}

L.runFeature("terminal-examples", async ({ browser, page, run, mobilePage }) => {
  assert(ONE && PROJECTS_DIR, "ONE_URL or PROJECTS_DIR is not set, see the header");
  const phone = await mobilePage();
  const shot = async (name, target) => { if (SHOTS_DIR) await target.screenshot({ path: path.join(SHOTS_DIR, `${name}.png`) }); };
  assert(onDisk() === "" && (await running(page)).length === 0, "the instance is not fresh");
  const fresh = (name, fn) => run(name, async () => { await stopAll(page); await fn(); });

  await run("without a project the page and the phone's sheet offer both examples, the desktop's column does not", async () => {
    for (const target of [page, phone]) {
      await openEmpty(target);
      assert((await names(target, WORK)).join() === NAMES.join(), `the page offers ${await names(target, WORK)}`);
      const text = await target.locator(WORK).innerText();
      assert(text.split("Creates the project party-page.").length === 3, "an example does not say what it creates");
      for (const href of ["/coders/new", "/shells/new", "/projects/new"]) assert(await target.locator(`${WORK} a[href="${href}"]:visible`).count() === 1, `${href} is gone`);
      const wide = await target.evaluate(() => Math.max(document.documentElement.scrollWidth - innerWidth, ...[...document.querySelectorAll(".dc-work-body")].map((n) => n.scrollWidth - n.clientWidth)));
      assert(wide <= 0, `the page is ${wide}px too wide`);
    }
    assert((await names(page, COLUMN)).length === 0 && (await page.locator(COLUMN).innerText()).includes("Nothing is running."), "the column repeats the examples");
    await shot("desktop", page);
    await shot("phone", phone);
    await openSheet(phone);
    assert((await names(phone, SHEET)).join() === NAMES.join(), `the sheet offers ${await names(phone, SHEET)}`);
    await phone.locator(`${SHEET} .dc-ctx-body`).evaluate((n) => { n.scrollTop = n.scrollHeight; });
    const end = await phone.locator(`${SHEET} [data-terminals-empty] > :last-child`).boundingBox();
    assert(end.y + end.height <= (await phone.locator(".dc-tabbar").boundingBox()).y, "the sheet's end stands under the tab bar");
    await shot("sheet", phone);
  });

  await run("Add confetti shows the whole task, the project and every coder, leaving it makes nothing", async () => {
    await openEmpty(phone);
    await openSheet(phone);
    await openChoice(phone, SHEET);
    const task = await phone.locator(`${MODAL} [data-coder-task]`).evaluate((n) => ({ text: n.innerText.trim(), cut: n.scrollHeight > n.clientHeight + 1 || n.scrollWidth > n.clientWidth + 1 }));
    assert(task.text.startsWith("Add a big button") && task.text.length > 150 && !task.cut, `the task reads ${JSON.stringify(task)}`);
    assert(await phone.locator(`${MODAL} [data-coder-uses]`).innerText() === "Creates the project party-page.", "the choice does not name the project");
    assert(await phone.locator(PICK).count() > 1, "BASE_URL offers one coder");
    for (const pick of await phone.locator(PICK).all()) {
      await pick.scrollIntoViewIfNeeded();
      assert((await pick.boundingBox()).height >= 44, "a coder is too small for a thumb");
    }
    await shot("choice", phone);
    await phone.locator(`${MODAL} .modal-footer [data-bs-dismiss=modal]`).tap();
    await phone.locator(".modal-backdrop").waitFor({ state: "detached" });
    await openEmpty(page);
    await example(page, WORK, 0).focus();
    await page.keyboard.press("Enter");
    await seen(page.locator(PICK));
    await waitFor("the first coder to take the focus", () => page.locator(PICK).first().evaluate((n) => n === document.activeElement));
    await sleep(400);
    await page.keyboard.press("Escape");
    await page.locator(".modal-backdrop").waitFor({ state: "detached" });
    await waitFor("the focus back on the example", () => example(page, WORK, 0).evaluate((n) => n === document.activeElement));
    assert(onDisk() === "" && (await running(page)).length === 0, "a look made something");
  });

  await fresh("two taps on a coder start one, with the task, in a new project", async () => {
    await openEmpty(phone);
    await openChoice(phone, WORK);
    await doubleTap(phone, phone.locator(`${MODAL} [data-coder-pick="claude"]`));
    const id = await landed(phone, "coders");
    assert(await phone.locator(MODAL).count() === 0, "the choice stayed open");
    await waitFor("the task on the screen", () => phone.evaluate(async (at) => (await (await fetch(`/coders/${at}/copy`)).json()).text.replace(/\s/g, "").includes("task:Addabigbuttontothepartypage.Atapon"), id));
    assert(onDisk() === "party-page", `the projects are ${onDisk()}`);
    await staysOne(phone, `/coders/${id}`);
    assert(await post(page, "/terminals/new", { example: "confetti", coder: "claude" }) === 200 && (await running(page)).join() === `/coders/${id}`, "a late second pick started another coder");
    await stopAll(page);
    fs.rmSync(path.join(PROJECTS_DIR, "party-page"), { recursive: true });
  });

  await fresh("two taps on Crash the party start one shell, which starts the page and ends with ab's result", async () => {
    await openEmpty(phone);
    await doubleTap(phone, example(phone, WORK, 1));
    const id = await landed(phone, "shells");
    const text = await crashed(phone, id);
    assert(text.includes("Container party-page-web-1 Started"), `the shell says ${text}`);
    assertCrashed(text);
    assert(onDisk() === "party-page" && (await running(phone)).join() === `/shells/${id}`, "not one project and one shell");
    await sleep(1000);
    await shot("crash", phone);
    await leftBehind(phone, id);
    fs.appendFileSync(path.join(PROJECTS_DIR, "party-page", "compose.yaml"), "    cpus: 0.02\n");
    await typeIn(phone, id, "docker compose --progress quiet up --detach && echo slow-''now");
    await waitFor("the slow page", async () => /\nslow-now/.test(await screenOf(phone, id)), 30000);
    await staysOne(phone, `/shells/${id}`);
  });

  await fresh("Ctrl+C in the middle leaves a shell in the project, the page up and no container", async () => {
    await openEmpty(phone);
    await example(phone, WORK, 1).tap();
    const id = await landed(phone, "shells");
    await waitFor("ab", async () => (await screenOf(phone, id)).includes("Benchmarking 127.0.0.1"), 30000);
    await sleep(1500);
    await phone.locator("button:visible").filter({ hasText: "^C" }).first().tap();
    await waitFor("the end of the crash", async () => /[$#]\s*$/.test(await screenOf(phone, id)));
    assert(!(await screenOf(phone, id)).includes("Finished 10000 requests"), "the crash was over before Ctrl+C");
    await leftBehind(phone, id);
    const compose = path.join(PROJECTS_DIR, "party-page", "compose.yaml");
    fs.writeFileSync(compose, fs.readFileSync(compose, "utf8").replace("    cpus: 0.02\n", ""));
    await typeIn(phone, id, "docker compose --progress quiet up --detach && echo quick-''now");
    await waitFor("the quick page", async () => /\nquick-now/.test(await screenOf(phone, id)), 30000);
  });

  await fresh("the desktop uses the project there is, a running page is not started again", async () => {
    fs.appendFileSync(path.join(PROJECTS_DIR, "party-page", "public", "index.html"), "<!-- mine -->");
    await openEmpty(page);
    assert((await page.locator(WORK).innerText()).split("Uses the project party-page.").length === 3, "the page does not say that it uses the project");
    await example(page, WORK, 1).focus();
    await page.keyboard.press("Enter");
    const id = await landed(page, "shells");
    const text = await crashed(page, id);
    assert(text.includes("Container party-page-web-1 Running") && !text.includes("Started"), `the shell says ${text}`);
    assertCrashed(text);
    assert(fs.readFileSync(path.join(PROJECTS_DIR, "party-page", "public", "index.html"), "utf8").endsWith("<!-- mine -->"), "the page was written over");
    await stopAll(page);
    await openEmpty(page);
    await openChoice(page, WORK, false);
    assert(await page.locator(`${MODAL} [data-coder-uses]`).innerText() === "Uses the project party-page.", "the choice does not name the project");
    const second = (await page.locator(PICK).nth(1).innerText()).trim();
    await page.keyboard.press("Tab");
    await page.keyboard.press("Enter");
    await landed(page, "coders");
    const strip = page.locator(`${COLUMN} a.terminal-tab`);
    await waitFor("the coder in the column", async () => (await strip.count()) === 1);
    assert(`Start ${await strip.getAttribute("data-tab-coder-label")}` === second, `another coder than ${second} runs`);
    assert(onDisk() === "party-page", `the projects are ${onDisk()}`);
    await stopAll(page);
  });

  await fresh("the choice stands as a page too, an unknown example is the empty area", async () => {
    await page.goto(`${BASE}/terminals/new?example=confetti`, { waitUntil: "domcontentloaded" });
    assert(await page.locator(".dc-work-title").innerText() === NAMES[0] && await page.locator("[data-coder-choice] [data-coder-task]").isVisible(), "the choice is no page");
    await page.locator('[data-coder-choice] a:text("Cancel")').click();
    await seen(page.locator(WORK));
    await page.goto(`${BASE}/terminals/new?example=nope`, { waitUntil: "domcontentloaded" });
    await seen(page.locator(WORK));
    assert((await running(page)).length === 0, "a look started something");
  });

  await fresh("the project goes with its stack, another project of the name is refused and stays untouched", async () => {
    assert(await post(page, "/projects/delete", { project: "party-page" }) < 400, "the project was not deleted");
    await waitFor("the project to go", async () => onDisk() === "", 60000);
    fs.mkdirSync(path.join(PROJECTS_DIR, "party-page"));
    fs.writeFileSync(path.join(PROJECTS_DIR, "party-page", "compose.yaml"), "services: {}\n");
    await openEmpty(phone);
    const taken = "The name party-page is already taken.";
    assert((await phone.locator(WORK).innerText()).split(taken).length === 3, "a row does not say that the name is taken");
    await openChoice(phone, WORK);
    assert(await phone.locator(`${MODAL} [data-coder-uses]`).innerText() === taken, "the choice does not say that the name is taken");
    await phone.locator(`${MODAL} [data-coder-pick="claude"]`).tap();
    await seen(phone.locator("[data-form-modal-error]", { hasText: taken }));
    await openEmpty(phone);
    await example(phone, WORK, 1).tap();
    await seen(phone.locator(".alert-danger", { hasText: taken }));
    assert((await running(phone)).length === 0, "a refused example started something");
    assert(onDisk() === "party-page" && fs.readdirSync(path.join(PROJECTS_DIR, "party-page")).join() === "compose.yaml", `the projects are ${onDisk()}`);
    fs.rmSync(path.join(PROJECTS_DIR, "party-page"), { recursive: true });
  });

  await run("one coder is a choice too, without docker the shell stays usable", async () => {
    const ctx = await L.newMobile(browser);
    try {
      const solo = await ctx.newPage();
      await solo.goto(ONE, { waitUntil: "domcontentloaded" });
      await solo.fill('input[name="username"]', "admin");
      await solo.fill('input[name="password"]', "password");
      await solo.locator('button[type="submit"]').first().click();
      await solo.waitForURL((url) => !url.pathname.startsWith("/login"));
      await openEmpty(solo, ONE);
      await openChoice(solo, WORK);
      assert(await solo.locator(PICK).count() === 1, "ONE_URL offers more than one coder");
      await solo.touchscreen.tap(195, 20);
      await solo.locator(".modal-backdrop").waitFor({ state: "detached" });
      assert((await running(solo)).length === 0, "leaving the choice started something");
      await openSheet(solo);
      await example(solo, SHEET, 1).tap();
      const id = await landed(solo, "shells");
      await waitFor("the missing docker", async () => /docker: (command )?not found.*party-page[$#]$/.test((await screenOf(solo, id)).replace(/\n/g, "").trim()));
      await stopAll(solo);
    } finally {
      await ctx.close();
    }
  });
});
