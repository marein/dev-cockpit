const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE } = L;

// Projects shows Getting started above the board until there is an assistant:
// a project, then an assistant, and a line below for a coder or a shell
// started by hand. A project ticks its step, a coder changes nothing, the
// first assistant ends the panel for good, also after a reload, and so does
// Hide. The panel warns of the default login (so the instance runs with it),
// and Create project says what each choice makes. Needs a fresh instance, one
// no assistant ever ran on, with tests/e2e/fakes first on PATH, and its state
// directory mounted at the same path as STATE_DIR: the runner takes the
// getting started mark out of settings.json once to see the panel come back.

const STATE_DIR = process.env.STATE_DIR;
const SETTINGS = path.join(STATE_DIR || "", "settings.json");
const PROJECT = `dcgs-${Date.now().toString(36)}`;
const PANEL = "[data-getting-started]";

const shown = (page, selector) => L.seen(page.locator(selector).first());

const gone = async (page) => (await page.locator(PANEL).count()) === 0;

const openProjects = (page) => page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });

// A fresh instance has no settings file until something is set.
const readSettings = () => (fs.existsSync(SETTINGS) ? JSON.parse(fs.readFileSync(SETTINGS, "utf8")) : {});

const mark = () => readSettings()["getting-started"];

function forgetTheMark() {
  const settings = readSettings();
  delete settings["getting-started"];
  fs.writeFileSync(SETTINGS, JSON.stringify(settings));
}

const TICK = `${PANEL} [data-getting-started-mark] .ti-check`;

const deleteCoder = (page, url) => page.evaluate(async (path) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  await fetch(`${path}/delete`, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" } });
}, new URL(url).pathname);

L.runFeature("GETTING-STARTED", async ({ page, run }) => {
  assert(STATE_DIR && fs.existsSync(STATE_DIR), "STATE_DIR names no mounted state directory");
  const coders = [];
  try {
    await run("a fresh install shows Getting started: a project, then an assistant, and the direct way as a line", async () => {
      await openProjects(page);
      await L.dismissUpdate(page);
      assert(await shown(page, PANEL), "no Getting started on a fresh install");
      const steps = await page.locator(`${PANEL} li`).allTextContents();
      assert(steps.length === 2 && /Create or clone a project/.test(steps[0]) && /Start an assistant/.test(steps[1]), `the steps read ${JSON.stringify(steps)}`);
      const docs = await page.locator(`${PANEL} li`).evaluateAll((items) => items.map((li) => li.querySelector('a[href^="/docs#"]')?.getAttribute("href")));
      assert(JSON.stringify(docs) === JSON.stringify(["/docs#concepts", "/docs#assistants"]), `the steps lead to ${JSON.stringify(docs)}`);
      assert(await shown(page, `${PANEL} [data-getting-started-direct]`), "no line for a coder or a shell");
      assert(await page.locator(`${PANEL} [data-getting-started-direct] a`).count() === 0, "the line offers a coder without a project");
      assert(await page.locator(TICK).count() === 0, "a step is ticked on a fresh install");
    });

    await run("making a project keeps Getting started and ticks its step, also in an open page", async () => {
      const open = await page.context().newPage();
      await openProjects(open);
      await L.waitUpgraded(open, ["dc-project-list"]);
      await L.createProject(page, PROJECT);
      await open.waitForSelector(TICK, { timeout: 8000 });
      await open.close();
      await openProjects(page);
      assert(await shown(page, PANEL), "making a project ended Getting started");
      assert(await shown(page, TICK), "the project step is not ticked");
    });

    await run("the panel leads on: a project, a coder and a shell open their dialogs, Open Assistants its page", async () => {
      for (const [step, field] of [["project", "project_name"], ["coder", "automatic_approval"], ["shell", "project"]]) {
        await openProjects(page);
        await L.waitUpgraded(page, ["dc-form-modal"]);
        await page.click(`${PANEL} [data-getting-started-step="${step}"]`);
        await page.waitForSelector(`.modal.show form[action^="/${step}s"] [name="${field}"]`, { state: "attached", timeout: 8000 });
      }
      await openProjects(page);
      await Promise.all([page.waitForURL(/\/assistants$/, { timeout: 8000 }), page.click(`${PANEL} [data-getting-started-step="assistant"]`)]);
    });

    await run("the panel warns of the default login and leads to the docs", async () => {
      await openProjects(page);
      assert(await shown(page, `${PANEL} [data-default-login]`), "no warning, this instance has to run with the default login");
      await page.click(`${PANEL} [data-default-login] a`);
      await page.waitForURL(/\/docs#settings$/, { timeout: 8000 });
      assert(/--auth-password-hash/.test(await page.locator("section#settings").textContent()), "the docs do not say how to change the login");
    });

    await run("Create project says what each choice makes", async () => {
      await page.goto(`${BASE}/projects/new`, { waitUntil: "domcontentloaded" });
      assert(/empty folder/.test(await page.locator("[data-project-source-hint]").textContent()), "an empty project is not explained");
      await page.goto(`${BASE}/projects/new?create=clone`, { waitUntil: "domcontentloaded" });
      assert(/Clones/.test(await page.locator("[data-project-source-hint]").textContent()), "a clone is not explained");
    });

    await run("a coder keeps Getting started", async () => {
      coders.push(await L.createSession(page, PROJECT, "dcgs-alone", "claude"));
      await openProjects(page);
      assert(await shown(page, PANEL), "a coder ended Getting started");
      assert(mark() === undefined, `the settings hold ${mark()}`);
    });

    await run("Hide ends Getting started for good", async () => {
      await openProjects(page);
      await Promise.all([page.waitForResponse((r) => r.url().endsWith("/projects/getting-started")), page.click("[data-getting-started-hide]")]);
      await page.waitForSelector(PANEL, { state: "detached", timeout: 8000 });
      await page.reload({ waitUntil: "domcontentloaded" });
      assert(await gone(page), "Getting started came back after a reload");
      assert(mark() === "hidden", `the settings hold ${mark()}`);
    });

    await run("an assistant ends Getting started, also in an open page and after a reload", async () => {
      forgetTheMark();
      await openProjects(page);
      assert(await shown(page, PANEL), "Getting started did not come back without its mark");
      const open = await page.context().newPage();
      await openProjects(open);
      await L.waitUpgraded(open, ["dc-project-list"]);
      await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
      const start = page.locator("[data-assistant-none] .btn-primary").first();
      const before = page.url();
      if (await start.getAttribute("data-bs-toggle")) {
        await start.click();
        await page.waitForSelector("[data-assistant-none] .dropdown-menu.show", { timeout: 8000 });
        await page.locator("[data-assistant-none] [data-assistant-new]").first().click();
      } else {
        await start.click();
      }
      await page.waitForFunction((was) => location.href !== was && /\/assistants\/[^/]+$/.test(location.pathname), before, { timeout: 15000 });
      await open.waitForSelector(PANEL, { state: "detached", timeout: 8000 });
      await open.close();
      await openProjects(page);
      assert(await gone(page), "Getting started stands beside an assistant");
      await page.reload({ waitUntil: "domcontentloaded" });
      assert(await gone(page), "Getting started came back after a reload");
      assert(mark() === "done", `the settings hold ${mark()}`);
    });
  } finally {
    for (const url of coders) await deleteCoder(page, url).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
