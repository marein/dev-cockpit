const L = require("./lib");
const { BASE, assert, sleep, dismissUpdate } = L;

// Not a runner of its own: docker.js runs these with its postAs. A project
// whose stack lost its folder while its container runs cannot be deleted, the
// down does not start there, and its row says why. The container ignores the
// stop signal, so the delete that works takes the four seconds it is given and
// the row can be read.

const COMPOSE = "services:\n  web:\n    image: nginx:alpine\n    entrypoint: [\"sleep\", \"300\"]\n    stop_grace_period: 4s\n";
const FILTER = "[data-project-filter]";
const WHY = /Compose down in ".*-stack" did not start/;

async function deleteFailedChecks({ page, run, mobilePage, postAs }) {
  const own = `dcfail-${Date.now().toString(36)}`;
  const main = `${own}-main`;
  const tree = `${own}-tree`;
  const row = (name) => `#project-${name}`;
  const editor = async (name, route, fields) => {
    const done = await postAs(page, `/projects/${name}/editor/${route}`, fields);
    assert(done.ok, `${route} in ${name} answered ${done.status}`);
  };
  // The root's own file only makes the cockpit offer a stack, .env names the
  // one that runs, and docker keeps that one's folder.
  const stack = (name) => `${name}-stack`;
  const folder = async (name) => {
    await editor(name, "mkdir", { path: stack(name) });
    await editor(name, "file", { path: `${stack(name)}/compose.yaml`, content: COMPOSE });
  };
  const noFolder = (name) => editor(name, "delete", { path: stack(name) });
  const open = async (p, name = own) => {
    await p.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(p);
    await p.waitForSelector(row(name), { timeout: 8000 });
    await p.evaluate(() => { window.dcSamePage = true; });
  };
  const up = async (name) => {
    await folder(name);
    await editor(name, "file", { path: "compose.yaml", content: "services: {}\n" });
    await editor(name, "file", { path: ".env", content: `COMPOSE_FILE=${stack(name)}/compose.yaml\n` });
    const started = await postAs(page, `/projects/${name}/docker/compose`, { stack: "", action: "up" });
    assert(started.ok, `compose up in ${name} answered ${started.status}`);
    await page.waitForSelector(`${row(name)}:has([data-chip-kind="docker"] .dc-term-icon.running):not(:has(.dc-docker-working))`, { state: "attached", timeout: 90000 });
  };
  const read = (p, name) => p.evaluate((sel) => {
    const el = document.querySelector(sel);
    const shown = (node) => !!node && node.getClientRects().length > 0;
    return {
      same: window.dcSamePage === true,
      row: !!el,
      shown: shown(el),
      deleting: shown(el?.querySelector("[data-project-deleting]")),
      button: shown(el?.querySelector('form[action="/projects/delete"] button')),
      says: [...(el?.querySelectorAll(".alert") || [])].filter(shown).map((alert) => alert.textContent.trim()),
    };
  }, row(name));
  const pressDelete = async () => {
    await page.click(`${row(own)} form[action="/projects/delete"] button`);
    await L.confirmSwal(page);
  };
  const saysWhy = async (p, name, where) => {
    let seen;
    for (const end = Date.now() + 10000; Date.now() < end; await sleep(100)) {
      seen = await read(p, name);
      if (seen.button && seen.says.length) break;
    }
    assert(seen.same, `${where}: the page was loaded again`);
    assert(seen.button && !seen.deleting, `${where}: the row offers no new delete: ${JSON.stringify(seen)}`);
    assert(seen.says.length === 1 && WHY.test(seen.says[0]), `${where}: the open page does not say why the delete failed: ${JSON.stringify(seen)}`);
  };
  const filterFor = async (p, name) => {
    await p.fill(FILTER, name);
    await p.waitForSelector(row(name), { state: "visible", timeout: 4000 });
  };
  const cleared = async (p, name, where) => {
    await p.fill(FILTER, "");
    await p.waitForSelector(row(main), { state: "visible", timeout: 4000 });
    await saysWhy(p, name, `${where}, the filter cleared`);
    assert(await p.inputValue(FILTER) === "", `${where}: the filter came back`);
  };

  try {
    await run("an open projects page says why a delete failed, on the desktop and the phone", async () => {
      await L.createProject(page, own);
      await up(own);
      await noFolder(own);
      const phone = await mobilePage();
      await open(phone);
      await open(page);
      await pressDelete();
      await saysWhy(page, own, "desktop");
      await saysWhy(phone, own, "phone");
    });

    await run("a new try takes the error of the delete that failed from the row", async () => {
      const phone = await mobilePage();
      for (const p of [page, phone]) {
        await open(p);
        await saysWhy(p, own, "after a reload");
      }
      await folder(own);
      await pressDelete();
      const tried = new Set();
      let beside = "";
      for (const end = Date.now() + 60000; ; await sleep(100)) {
        assert(Date.now() < end, "the project never went");
        const seen = await Promise.all([page, phone].map((p) => read(p, own)));
        seen.forEach((state, i) => {
          if (!state.deleting) return;
          tried.add(i);
          if (state.says.length) beside ||= `${i ? "phone" : "desktop"}: the old error stands beside Deleting…: ${JSON.stringify(state)}`;
        });
        if (seen.every((state) => !state.row)) break;
      }
      assert(!beside, beside);
      assert(tried.size === 2, `Deleting… was read on ${tried.size} of 2 pages`);
    });

    await run("a folded worktree whose delete failed comes out to say why", async () => {
      await L.createProject(page, main);
      const path = await L.projectPath(page, main);
      for (const args of [["init", "-q", "-b", "master"], ["config", "user.email", "e2e@example.com"], ["config", "user.name", "e2e"], ["config", "commit.gpgsign", "false"], ["commit", "-q", "--allow-empty", "-m", "init"], ["worktree", "add", "-q", "-b", "side", `../${tree}`]]) {
        const ran = await page.evaluate(async ([cwd, args]) => {
          const res = await fetch("/git", { method: "POST", headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, "Content-Type": "application/json" }, body: JSON.stringify({ cwd, args }) });
          return res.ok ? (await res.json()).exitCode : `status ${res.status}`;
        }, [path, args]);
        assert(ran === 0, `git ${args.join(" ")}: ${ran}`);
      }
      await open(page, main);
      await up(tree);
      await noFolder(tree);
      await page.evaluate(() => localStorage.removeItem("dc-project-worktrees-open"));
      await open(page, main);
      await sleep(500);
      const folded = await read(page, tree);
      assert(folded.row && !folded.shown, `the worktree is not folded: ${JSON.stringify(folded)}`);
      const phone = await mobilePage();
      await open(phone, main);
      await phone.waitForSelector(row(tree), { state: "hidden", timeout: 4000 });
      await filterFor(phone, tree);
      const asked = await postAs(page, "/projects/delete", { project: tree });
      assert(asked.ok, `the delete answered ${asked.status}`);
      await saysWhy(page, tree, "the worktree");
      await saysWhy(phone, tree, "the worktree shown by the filter of the phone");
      await cleared(phone, tree, "the phone");
    });

    await run("a worktree shown by a filter still says why its delete failed once the filter is cleared", async () => {
      await open(page, main);
      await page.click(`${row(main)} [data-worktrees-toggle][aria-expanded="true"]`);
      await page.waitForSelector(row(tree), { state: "hidden", timeout: 4000 });
      await filterFor(page, tree);
      await open(page, tree);
      await L.waitUpgraded(page, ["dc-project-list"]);
      assert(await page.inputValue(FILTER) === tree, "the filter did not outlive the reload");
      await cleared(page, tree, "a reload with the filter");
    });
  } finally {
    await page.goto(`${BASE}/projects`).catch(() => {});
    for (const name of [tree, main, own]) {
      await folder(name).catch(() => {});
      await L.deleteProject(page, name).catch(() => {});
      await page.waitForSelector(row(name), { state: "detached", timeout: 60000 }).catch(() => {});
    }
  }
}

module.exports = { deleteFailedChecks };
