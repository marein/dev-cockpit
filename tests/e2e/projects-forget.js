const L = require("./lib");
const { assert, BASE } = L;

// What a browser keeps of a project's editor (KEYS of @dc/editor-root) leaves
// once the projects page pulls its list and the project is gone. projects.js
// runs these checks, source has the worktree project <source>-wt1.
const KINDS = ["tabs", "tree", "tree-scroll", "tree-width", "tree-folded", "view", "commit-msg", "commit-list", "revdiff", "revdiff-list"];

module.exports.forgetChecks = async function forgetChecks({ page, run, project, source, tag }) {
  const worktree = `${source}-wt1`;
  const gone = `zzgone-${tag}`;
  const fresh = `zznew-${tag}`;
  const strangers = [`dc-editor-tabs:assistant/${tag}`, `dc-editor-view:trigger/${tag}`, `dc-guest:dc-editor-tabs:${gone}`, "dc-editor-tree-width", `dc-other:${gone}`];

  const seed = (names) => page.evaluate(({ names, kinds, strangers }) => {
    for (const name of names) for (const kind of kinds) localStorage.setItem(`dc-editor-${kind}:${name}`, `"${name}"`);
    for (const key of strangers) localStorage.setItem(key, "1");
  }, { names, kinds: KINDS, strangers });
  const kept = (name) => page.evaluate(({ name, kinds }) => kinds.filter((kind) => localStorage.getItem(`dc-editor-${kind}:${name}`) !== null).length, { name, kinds: KINDS });
  const expectAll = async (names, when) => {
    for (const name of names) assert((await kept(name)) === KINDS.length, `${when}: ${name} kept ${await kept(name)} of ${KINDS.length} keys`);
    const missing = await page.evaluate((keys) => keys.filter((key) => localStorage.getItem(key) === null), strangers);
    assert(missing.length === 0, `${when}: lost ${missing.join(", ")}`);
  };
  const clear = (names) => page.evaluate(({ names, kinds, strangers }) => {
    for (const name of names) for (const kind of kinds) localStorage.removeItem(`dc-editor-${kind}:${name}`);
    for (const key of strangers) localStorage.removeItem(key);
  }, { names, kinds: KINDS, strangers });
  const open = async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await page.waitForFunction(() => document.querySelector("dc-project-list")?.ac);
  };
  // pull asks the page for its list once and waits until it was judged.
  const pull = () => page.evaluate(async () => {
    const list = document.querySelector("dc-project-list");
    while (list.inFlight) await new Promise((done) => setTimeout(done, 20));
    list.refreshProjectList();
    while (list.inFlight) await new Promise((done) => setTimeout(done, 20));
  });

  await run("forget: deleting a project on the page forgets its editor keys, those of living projects behind a filter and a sort, of a worktree, of workspaces and of a guest stay", async () => {
    await L.createProject(page, gone);
    await open();
    await page.fill("[data-project-filter]", gone);
    await page.click("[data-project-sort-toggle]");
    await page.click('[data-project-sort-option="recent"]');
    assert(!(await page.locator(`#project-${project}`).isVisible()), "the filter shows the living project");
    await seed([gone, project, source, worktree]);
    await pull();
    await expectAll([gone, project, source, worktree], "before the delete");
    await page.click(`#project-${gone} form[action="/projects/delete"] button[type="submit"]`);
    await L.confirmSwal(page);
    await page.waitForFunction(({ name, kinds }) => kinds.every((kind) => localStorage.getItem(`dc-editor-${kind}:${name}`) === null), { name: gone, kinds: KINDS }, { timeout: 10000 });
    await expectAll([project, source, worktree], "after the delete");
    await page.fill("[data-project-filter]", "");
    await page.click("[data-project-sort-toggle]");
    await page.click('[data-project-sort-option="alpha"]');
    await clear([project, source, worktree]);
  });

  await run("forget: a project deleted while no page was open is forgotten at the next load of the projects page", async () => {
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await seed([gone, project]);
    await open();
    await page.waitForFunction((name) => localStorage.getItem(`dc-editor-tabs:${name}`) === null, gone, { timeout: 10000 });
    assert((await kept(gone)) === 0, `${await kept(gone)} keys stayed`);
    await expectAll([project], "after the load");
    await clear([project]);
  });

  await run("forget: a project deleted elsewhere, its signal heard on another page, is forgotten when a click in the rail opens the projects page", async () => {
    await L.createProject(page, gone);
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await seed([gone, project]);
    // The connect snapshot names the projects too, the delete's signal is the
    // next one.
    await page.waitForFunction(async () => (await import("@dc/events")).latestServerEvent("projects") !== undefined, null, { timeout: 10000 });
    const status = await page.evaluate(async (name) => {
      window.stands = true;
      const heard = new Promise((done, fail) => {
        document.addEventListener("dc:projects", done, { once: true });
        setTimeout(() => fail(new Error("no projects signal in 10 s")), 10000);
      });
      const { postForm } = await import("@dc/http");
      const response = await postForm("/projects/delete", { project: name });
      await heard;
      return response.status;
    }, gone);
    assert(status === 200, `the delete answered ${status}`);
    await expectAll([gone, project], "before the click");
    await page.click('.dc-rail-btn[href="/projects"]');
    await page.waitForSelector(`#project-${project}`, { state: "attached", timeout: 10000 });
    assert(await page.evaluate(() => window.stands === true), "the click loaded the page anew");
    await page.waitForFunction(({ name, kinds }) => kinds.every((kind) => localStorage.getItem(`dc-editor-${kind}:${name}`) === null), { name: gone, kinds: KINDS }, { timeout: 6000 }).catch(() => {});
    assert((await kept(gone)) === 0, `${await kept(gone)} keys stayed`);
    await expectAll([project], "after the click");
    await clear([project]);
  });

  await run("forget: a click in the rail asks for the projects page once with nothing to forget and once more with something to forget", async () => {
    // Without the stream no signal of another session pulls the list.
    await page.route("**/events", () => {});
    const click = async (names) => {
      await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
      await seed(names);
      let asked = 0;
      const count = (request) => { if (request.url() === `${BASE}/projects`) asked += 1; };
      page.on("request", count);
      await page.click('.dc-rail-btn[href="/projects"]');
      await page.waitForFunction(() => document.querySelector("dc-project-list")?.ac);
      await L.sleep(1500);
      page.off("request", count);
      return asked;
    };
    try {
      const idle = await click([project, source, worktree]);
      assert(idle === 1, `nothing to forget made ${idle} requests`);
      const busy = await click([gone, project, source, worktree]);
      assert(busy === 2, `something to forget made ${busy} requests`);
      assert((await kept(gone)) === 0, `${await kept(gone)} keys stayed`);
      await expectAll([project, source, worktree], "after both clicks");
    } finally {
      await page.unroute("**/events");
      await clear([project, source, worktree]);
      await open();
    }
  });

  await run("forget: a failed pull, a root that could not be read and a project missing from the rows forget nothing", async () => {
    await open();
    await pull();
    await seed([gone, project]);
    const real = await page.evaluate(() => fetch("/projects").then((response) => response.text()));
    const answers = {
      "a 500": { status: 500, body: real },
      "no entries": { body: real.replace(/ data-project-entries="[^"]*"/, "") },
      "empty entries": { body: real.replace(/ data-project-entries="[^"]*"/, ' data-project-entries=""') },
    };
    for (const [when, answer] of Object.entries(answers)) {
      await page.route("**/projects", (route) => route.fulfill({ contentType: "text/html", ...answer }));
      await pull();
      await page.unroute("**/projects");
      await expectAll([gone, project], when);
    }
    const rowless = real.replaceAll(`data-project-name="${project}"`, "").replaceAll(`id="project-${project}"`, "");
    assert(rowless !== real, "the row was not taken out");
    await page.route("**/projects", (route) => route.fulfill({ contentType: "text/html", body: rowless }));
    await pull();
    await page.unroute("**/projects");
    await expectAll([project], "a missing row");
    assert((await kept(gone)) === 0, "the control kept the deleted project");
    await clear([project]);
    await open();
  });

  await run("forget: a project made and opened in another tab while the pull is out keeps what its editor wrote, under a new name and under a deleted one's", async () => {
    await open();
    await pull();
    await page.evaluate((name) => localStorage.setItem(`dc-editor-tabs:${name}`, '"old"'), fresh);
    let release;
    const held = new Promise((done) => { release = done; });
    await page.route("**/projects", async (route) => {
      const response = await route.fetch();
      await held;
      await route.fulfill({ response });
    });
    const other = await page.context().newPage();
    try {
      const asked = page.waitForRequest((request) => request.url() === `${BASE}/projects`);
      const answered = pull();
      await asked;
      await page.waitForTimeout(500);
      await L.createProject(other, fresh);
      await other.goto(`${BASE}/projects/${fresh}/editor`, { waitUntil: "domcontentloaded" });
      await L.editorReady(other);
      await other.evaluate((name) => {
        localStorage.setItem(`dc-editor-tabs:${name}`, '"new"');
        localStorage.setItem(`dc-editor-commit-msg:${name}`, "words");
      }, fresh);
      const before = await kept(fresh);
      release();
      await answered;
      assert((await kept(fresh)) === before, `${await kept(fresh)} of ${before} keys stayed`);
      const tabs = await page.evaluate((name) => localStorage.getItem(`dc-editor-tabs:${name}`), fresh);
      assert(tabs === '"new"', `the tabs read ${tabs}`);
    } finally {
      release();
      await page.unroute("**/projects");
      await other.close();
      await L.deleteProject(page, fresh).catch(() => {});
    }
  });
};
