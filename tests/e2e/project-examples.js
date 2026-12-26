const L = require("./lib");
const { assert, BASE, sleep } = L;
const fs = require("fs");
const net = require("net");
const path = require("path");

// The Party page, the example of the empty projects page: created with one tap
// on a 390px touch phone and with the keyboard on the desktop, started with
// Compose up, opened, edited, forked into a worktree that runs beside it and
// stopped for real. What it covers stands in the README's row.
//
// It needs a fresh instance without a project, that reaches a Docker daemon,
// with nginx:1-alpine local, and its projects dir mounted:
//   -v <projects-dir>:/projects -e PROJECTS_DIR=/projects

const PROJECTS_DIR = process.env.PROJECTS_DIR || "";
const SHOTS_DIR = process.env.SHOTS_DIR || "";
const SHEET = "dc-ctx-sheet:not([hidden])";
const BOARD = "dc-project-list";
const COLUMN = ".dc-app > .dc-ctx";
const MODAL = "[data-form-modal].show";
const LABEL = "Party page";
const NAME = "party-page";
const TAKEN = `The name ${NAME} is already taken.`;
const SOURCE = "public/index.html";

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

const seen = (locator) => locator.first().waitFor({ state: "visible", timeout: 10000 });
const onDisk = () => fs.readdirSync(PROJECTS_DIR);

L.runFeature("project-examples", async ({ browser, page, run, mobilePage }) => {
  assert(PROJECTS_DIR, "PROJECTS_DIR is not set: run with -v <projects-dir>:/projects -e PROJECTS_DIR=/projects");
  assert(onDisk().length === 0, `the instance already holds ${onDisk()}`);
  const phone = await mobilePage();
  const shot = async (name, target) => { if (SHOTS_DIR) await target.screenshot({ path: path.join(SHOTS_DIR, `${name}.png`) }); };
  const open = async (target) => {
    await target.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(target);
    assert((await L.waitUpgraded(target, ["dc-form-modal", BOARD])).length === 0, "the page did not upgrade");
    await target.evaluate(() => { window.stayed = true; });
  };
  const stayed = (target) => target.evaluate(() => window.stayed === true);
  const openSheet = async () => {
    await phone.tap('.dc-tabbar button[data-ctx-area="projects"]');
    await seen(phone.locator(`${SHEET} .dc-ctx-title`));
  };
  const names = (target, box) => target.locator(`${box} [data-example]:visible .fw-medium`).allInnerTexts();

  await run("without a project the page and the phone's sheet offer the Party page alone, the desktop's column does not", async () => {
    for (const target of [page, phone]) await open(target);
    for (const target of [page, phone]) {
      assert((await names(target, BOARD)).join() === LABEL, `the page offers ${await names(target, BOARD)}`);
      assert(await target.locator(`${BOARD} a.btn[href="/projects/new"]:visible`).count() === 1, "the Create project button is gone");
      assert(await target.locator('[data-region="slot-projects-empty-actions"]').count() === 1, "the plugins' slot does not stand on the page once");
      assert((await target.locator(`${BOARD} [data-example]`).innerText()).includes(`Creates the project ${NAME}.`), "the row does not say what it creates");
      const wide = await target.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      assert(wide <= 0, `the page is ${wide}px too wide`);
    }
    assert((await names(page, COLUMN)).length === 0 && (await page.locator(COLUMN).innerText()).includes("No projects yet."), "the column repeats the example");
    await shot("desktop", page);
    await shot("phone", phone);
    await openSheet();
    await waitFor("the sheet's example", async () => (await names(phone, SHEET)).join() === LABEL);
    await sleep(400);
    const button = await phone.locator(`${SHEET} [data-projects-empty] a.btn`).boundingBox();
    assert(button.y + button.height <= (await phone.locator(".dc-tabbar").boundingBox()).y, "Create project stands under the tab bar");
    await phone.locator(`${SHEET} .dc-sheet-close`).tap();
  });

  // The new card, and nothing but one project behind it.
  const created = async (target) => {
    await seen(target.locator(`#project-${NAME}`));
    await waitFor("the address of the card", async () => new URL(target.url()).hash === `#project-${NAME}`);
    assert(await target.locator(`${MODAL}, .modal-backdrop, .alert-danger`).count() === 0, "something stands over the new card");
    assert(await target.locator("[data-example]:visible").count() === 0, "the example stays");
    assert(onDisk().join() === NAME, `the projects are ${onDisk()}`);
  };
  const doubleTap = async (locator) => {
    const box = await locator.boundingBox();
    for (let i = 0; i < 2; i++) await phone.touchscreen.tap(box.x + 60, box.y + 20);
  };

  await run("a taken name is refused before and after the tap, the example works once it is free", async () => {
    const file = path.join(PROJECTS_DIR, NAME);
    fs.writeFileSync(file, "mine");
    await open(page);
    const row = page.locator(`${BOARD} [data-example]`);
    assert((await row.innerText()).includes(TAKEN), "the row does not say that the name is taken");
    await row.click();
    await seen(page.locator(".alert-danger", { hasText: TAKEN }));
    assert(fs.readFileSync(file, "utf8") === "mine" && onDisk().join() === NAME, `the refusal leaves ${onDisk()}`);
    fs.rmSync(file);
    await row.click();
    await created(page);
    await L.deleteProject(page, NAME);
  });

  await run("in the phone's sheet a directory of the name stays untouched, two taps make one project", async () => {
    const taken = path.join(PROJECTS_DIR, NAME);
    const row = phone.locator(`${SHEET} [data-example]`);
    const ready = async () => {
      await open(phone);
      await openSheet();
      await seen(row);
      await sleep(400);
    };
    await ready();
    fs.mkdirSync(taken);
    await row.tap();
    await seen(phone.locator(".alert-danger", { hasText: TAKEN }));
    assert(onDisk().join() === NAME && fs.readdirSync(taken).length === 0, `the tap left ${onDisk()} and ${fs.readdirSync(taken)}`);
    fs.rmdirSync(taken);
    await ready();
    await doubleTap(row);
    await created(phone);
    await sleep(1000);
    assert(onDisk().join() === NAME, `the taps left ${onDisk()}`);
    await L.deleteProject(phone, NAME);
  });

  // A menu that just closed ignores the next click for 350 ms.
  const press = (locator, target) => (target === phone ? locator.tap() : locator.click());
  const entry = (target, label) => target.locator(".dc-context-menu .dropdown-item", { hasText: new RegExp(`^\\s*${label}\\s*$`) });
  const menu = async (target, name, kind) => {
    await sleep(400);
    await press(target.locator(`#project-${name} [data-${kind}-project-menu]`), target);
    await seen(target.locator(".dc-context-menu"));
    await sleep(200);
  };
  const act = async (target, name, label) => {
    await menu(target, name, "docker");
    await press(entry(target, label), target);
  };
  const submit = async (target, name) => {
    await press(target.locator(`${MODAL} button[type=submit]`), target);
    await seen(target.locator(`#project-${name} [data-docker-project-menu]`));
    await target.locator(".modal-backdrop").waitFor({ state: "detached" });
  };
  const files = (name) => fs.readdirSync(path.join(PROJECTS_DIR, name), { recursive: true }).filter((f) => !/^\.git(\/|$)/.test(f)).sort().join();
  const start = async (target, name) => {
    await act(target, name, "Compose up");
    await waitFor(`the link of ${name}`, () => target.locator(`#project-${name} [data-docker-link]`).first().getAttribute("data-link-port", { timeout: 500 }), 30000);
  };
  const openApp = async (target, name) => {
    await sleep(300);
    await menu(target, name, "docker");
    const link = target.locator(".dc-context-menu a.dropdown-item[href^='http://']").first();
    const href = await link.getAttribute("href");
    assert(new URL(href).hostname === new URL(BASE).hostname, `the link of ${name} leads to ${href}`);
    const [app] = await Promise.all([target.context().waitForEvent("page"), press(link, target)]);
    await waitFor(`the page of ${name}`, async () => (await app.locator("body").innerText()).includes("You are invited") || (await app.reload(), false));
    await target.keyboard.press("Escape");
    return app;
  };
  const headline = (app) => app.locator("h1").innerText();
  const edit = (name, word) => {
    const file = path.join(PROJECTS_DIR, name, SOURCE);
    fs.writeFileSync(`${file}.tmp`, fs.readFileSync(file, "utf8").replace(/<h1>[^<]*/, `<h1>${word}`));
    fs.renameSync(`${file}.tmp`, file);
  };

  for (const device of ["phone", "desktop"]) {
    const target = device === "phone" ? phone : page;
    const main = NAME;
    const fork = `${main}-rsvp`;
    const apps = {};

    await run(`${device}: created at once with one commit on main, started and opened over a link that comes without a reload`, async () => {
      await open(target);
      const row = target.locator(`${BOARD} [data-example]`);
      if (device === "phone") await doubleTap(row);
      else { await row.focus(); await target.keyboard.press("Enter"); }
      await created(target);
      if (device === "phone") await shot("created", target);
      assert(files(main) === "compose.yaml,public,public/index.html", `${main} holds ${files(main)}`);
      const log = fs.readFileSync(path.join(PROJECTS_DIR, main, ".git/logs/refs/heads/main"), "utf8").trim().split("\n");
      assert(log.length === 1 && log[0].includes("commit (initial)"), `the branch main reads ${log}`);
      await start(target, main);
      const app = apps[main] = await openApp(target, main);
      assert(await headline(app) === "Let’s party", `the page says ${await headline(app)}`);
      const wide = await app.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      assert(wide <= 0, `the party page is ${wide}px too wide`);
      const outside = await app.evaluate(() => performance.getEntriesByType("resource").map((e) => e.name).filter((n) => !n.endsWith("/favicon.ico")));
      assert(outside.length === 0, `the party page loads ${outside}`);
      if (SHOTS_DIR) { await app.bringToFront(); await shot(`party-${device}`, app); }
      for (const hidden of ["compose.yaml", ".git/HEAD"]) assert((await app.request.get(new URL(hidden, app.url()).href)).status() === 404, `the page serves ${hidden}`);
      assert(await stayed(target), "the page was reloaded on the way");
      return app.url();
    });

    await run(`${device}: an edit shows on reload, a new worktree starts from main and runs beside it`, async () => {
      const app = apps[main];
      for (const word of ["Edited once", "Edited twice"]) {
        edit(main, word);
        await app.reload();
        assert(await headline(app) === word, `the page still shows ${await headline(app)}`);
      }
      await target.bringToFront();
      await menu(target, main, "git");
      await press(entry(target, "New worktree"), target);
      await seen(target.locator(`${MODAL} #new_branch`));
      await sleep(400);
      assert(await target.inputValue(`${MODAL} [name=start]`) === "main", "the new branch does not start at main");
      await target.fill(`${MODAL} #new_branch`, "rsvp");
      await waitFor("the suggested name", async () => await target.inputValue(`${MODAL} #project_name`) === fork);
      await submit(target, fork);
      assert(files(fork) === "compose.yaml,public,public/index.html", `${fork} holds ${files(fork)}`);
      await start(target, fork);
      const beside = apps[fork] = await openApp(target, fork);
      edit(fork, "Beside it");
      await Promise.all([app.reload(), beside.reload()]);
      const says = [await headline(app), await headline(beside)];
      assert(says.join() === "Edited twice,Beside it" && new URL(app.url()).port !== new URL(beside.url()).port, `${app.url()} and ${beside.url()} say ${says}`);
      return `${app.url()} ${beside.url()}`;
    });

    if (device === "desktop") {
      await run("the countdown runs and points into the future on any day", async () => {
        const app = await browser.newPage();
        const url = apps[main].url();
        const read = () => app.evaluate(() => ["days", "hours", "minutes", "seconds"].map((id) => Number(document.getElementById(id).textContent)));
        await app.goto(url);
        const first = (await read()).join();
        await waitFor("the next second", async () => (await read()).join() !== first);
        const left = {};
        for (const now of ["2027-01-02T19:59:59", "2027-01-02T20:00:00", "2027-01-02T20:00:01", "2027-01-03T00:00:00", "2028-02-29T12:00:00", "2031-12-31T23:59:59"]) {
          await app.clock.setFixedTime(new Date(now));
          await app.goto(url);
          const [days, hours, minutes, seconds] = await read();
          left[now] = ((days * 24 + hours) * 60 + minutes) * 60 + seconds;
          assert(left[now] > 0 && left[now] <= 7 * 86400 + 3600, `at ${now} ${left[now]}s are left`);
        }
        assert(left["2027-01-02T19:59:59"] === 1 && left["2027-01-02T20:00:00"] === 7 * 86400, `around the party stand ${JSON.stringify(left)}`);
        await app.close();
      });

      await run("a date of your own counts down once the slashes before it are gone", async () => {
        const file = path.join(PROJECTS_DIR, main, SOURCE);
        const source = fs.readFileSync(file, "utf8");
        const own = source.replace(/^(\s*)\/\/ (return new Date\(.*)$/m, "$1$2");
        assert(own !== source, "the page shows no line for a date of your own");
        const app = await browser.newPage();
        const errors = [];
        app.on("pageerror", (e) => errors.push(e.message));
        await app.clock.setFixedTime(new Date("2030-05-30T18:58:57"));
        fs.writeFileSync(file, own);
        try {
          await app.goto(apps[main].url());
          const says = (await app.locator(".countdown").innerText()).replace(/\s+/g, " ").trim();
          const when = await app.locator("#when").innerText();
          assert(errors.length === 0, `the page fails with ${errors}`);
          assert(/^2 days 1 hours 1 minutes 3 seconds$/i.test(says) && when.startsWith("Saturday, June 1"), `the page says ${says}, ${when}`);
        } finally {
          fs.writeFileSync(file, source);
          await app.close();
        }
      });
    }

    await run(`${device}: Compose down stops each within seconds, a browser's idle connection too`, async () => {
      const took = [];
      await target.bringToFront();
      for (const name of [main, fork]) {
        const { hostname, port } = new URL(apps[name].url());
        const idle = net.connect(Number(port), hostname).on("error", () => {});
        await new Promise((done) => idle.once("connect", done));
        await menu(target, name, "docker");
        const begun = Date.now();
        await press(entry(target, "Compose down"), target);
        await waitFor(`${name} to stop`, async () => await target.locator(`#project-${name} [data-chip-kind=docker]`).count() === 0);
        took.push(Date.now() - begun);
        idle.destroy();
        await apps[name].close();
      }
      assert(Math.max(...took) < 6000, `the stops took ${took}ms`);
      return `${took}ms`;
    });

    await run(`${device}: the example comes back without a reload once the last project is gone`, async () => {
      await open(target);
      const deleter = await page.context().newPage();
      await L.deleteProject(deleter, main);
      await deleter.close();
      await waitFor("the example", async () => (await names(target, BOARD)).join() === LABEL);
      assert(await stayed(target), "the page was reloaded");
      assert(onDisk().length === 0, `the runner leaves ${onDisk()}`);
    });
  }
});
