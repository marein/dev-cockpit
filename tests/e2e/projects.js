const L = require("./lib");
const { assert, sleep, submitBtn, confirmSwal, BASE } = L;

// addIdleChips puts n idle coder chips at the end of a project's terminal row
// and folds it again, the shape the server renders an inactive coder in.
async function addIdleChips(page, row, n) {
  await page.evaluate(({ row, n }) => {
    const body = document.querySelector(`${row} [data-sessions-body]`);
    const fold = body.querySelector('[data-chip-fold="terminals"]');
    for (let i = 0; i < n; i++) {
      const chip = document.createElement("div");
      chip.className = "project-chip is-idle";
      chip.setAttribute("data-chip", "");
      chip.setAttribute("data-chip-kind", "coder");
      chip.innerHTML = `<span class="project-chip-main"><span class="project-chip-name">idle-${i}</span></span>`;
      fold.appendChild(chip);
    }
    document.querySelector("dc-project-list").foldChips(body);
  }, { row, n });
}

// Projects: the dense board with filter, sort, chip fold, and the create +
// delete flows. Custom elements dc-project-list, dc-project-new, dc-form-modal.
// The create form stands on its own page and in the app wide create dialog,
// which asks for the same GET with modal=1 and posts to the same path. Routes:
// GET /projects, GET /projects/new, POST /projects, POST /projects/delete (from a
// card's options menu). Rows are
// .list-group-item[data-project-name] with id project-<name>; sessions render
// as [data-chip] entries inside [data-sessions-body]; running ones never fold,
// inactive coders past 8 chips fold behind a [data-chips-toggle] chip.

L.runFeature("PROJECTS", async ({ engine, page, run, mobilePage, bag }) => {
  const tag = `proj-${Date.now().toString(36)}`;
  const project = `zztc-${tag}`;
  const source = `zzwt-${tag}`;
  const remote = `zzrm-${tag}`;
  const solo = `zzsolo-${tag}`;
  const asker = `zzask-${tag}`;
  const shellUrls = [];
  const worktrees = [];
  let sourcePath = "";
  let remotePath = "";

  // git runs one command line in a project through the cockpit's own proxy
  // (POST /git), the same door `dev-cockpit git` uses. It is how this runner
  // builds real repositories without a shell of its own; the answer comes back
  // base64 with git's exit code.
  const git = async (cwd, args) => {
    const res = await page.evaluate(async ({ cwd, args }) => {
      const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
      const r = await fetch("/git", {
        method: "POST",
        headers: { "X-CSRF-Token": token, "Content-Type": "application/json" },
        body: JSON.stringify({ cwd, args }),
      });
      if (!r.ok) return { failed: `${r.status} ${await r.text()}` };
      const d = await r.json();
      return { code: d.exitCode, out: atob(d.stdout || ""), err: atob(d.stderr || "") };
    }, { cwd, args });
    if (res.failed || res.code !== 0) throw new Error(`git ${args.join(" ")}: ${res.failed || res.err}`);
    return res.out;
  };

  // seedRepo turns a project directory into a repository with one commit and
  // the given extra branches. The identity is set in the repository itself,
  // the host need not carry one.
  const seedRepo = async (path, branches) => {
    await git(path, ["init", "-q", "-b", "master"]);
    await git(path, ["config", "user.email", "e2e@example.com"]);
    await git(path, ["config", "user.name", "e2e"]);
    await git(path, ["config", "commit.gpgsign", "false"]);
    await git(path, ["commit", "-q", "--allow-empty", "-m", "init"]);
    for (const branch of branches) await git(path, ["branch", branch]);
  };

  const openCreateForm = async () => {
    await page.goto(`${BASE}/projects/new?create=${encodeURIComponent(`worktree:${source}`)}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    // The pickers, not the resync: that one lives inside the menus now and is
    // only visible while one of them is open.
    await page.waitForSelector('[data-branch-picker="branch"]', { state: "attached", timeout: 8000 });
    await page.waitForSelector("#branch", { state: "attached", timeout: 8000 });
  };

  // rows reads what one picker is showing right now: the value each row would
  // post, the text somebody reads on it, and whether it can be picked.
  const rows = (field) => page.evaluate((sel) => {
    const menu = document.querySelector(`${sel}`).closest("[data-branch-picker]").querySelector("[data-branch-menu]");
    return [...menu.querySelectorAll("[data-branch-option]")].map((el) => ({
      value: el.dataset.branchOption,
      label: el.textContent.replace(/\s+/g, " ").trim(),
      note: (el.querySelector("[data-branch-note]")?.textContent || "").trim(),
      disabled: el.classList.contains("disabled"),
    }));
  }, field);

  // idle is the honest end of a fetch: the row gives itself back. Waiting for
  // an origin row instead proves nothing once an earlier fetch already brought
  // them in, and the check then races on while the server still holds the
  // repository, which the next git call reads as a refusal.
  const idle = (field) => page.waitForSelector(
    `[data-branch-picker="${field === "#branch" ? "branch" : "start"}"] [data-branch-resync]:not([aria-busy="true"]):not([disabled])`,
    { timeout: 30000 },
  );

  const menuRows = (field) => page.waitForFunction((sel) => {
    const menu = document.querySelector(sel).closest("[data-branch-picker]").querySelector("[data-branch-menu]");
    return menu.classList.contains("show") && !!menu.querySelector("[data-branch-option]");
  }, field, { timeout: 10000 });

  try {
    await run("create project shows card with editor link and options menu, no delete button", async () => {
      await L.createProject(page, project);
      const ok = await page.evaluate((p) => {
        const c = [...document.querySelectorAll("[data-project-name]")].find((e) => e.dataset.projectName === p);
        if (!c) return { found: false };
        const s = c.closest('[id^="project-"]') || c;
        return { found: true, editor: !!s.querySelector('a[href*="/editor"]'), menu: !!s.querySelector("[data-project-menu]"), del: !!s.querySelector('form[action="/projects/delete"], .ti-trash.icon') };
      }, project);
      assert(ok.found && ok.editor && ok.menu && !ok.del, `card wrong: ${JSON.stringify(ok)}`);
    });

    // This self-contained runner creates its project before exercising the list.
    await run("base custom elements upgraded on /projects", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const missing = await L.waitUpgraded(page, ["dc-ctx-sheet", "dc-update-check", "dc-project-list"], 8000);
      assert(missing.length === 0, `not upgraded: ${missing}`);
    });

    await run("filter hides non-matching + empty state + clear restores", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const f = await page.$("[data-project-filter]");
      assert(f, "no filter");
      await f.fill(project); await sleep(300);
      const match = await page.evaluate((p) => { const v = [...document.querySelectorAll("[data-project-name]")].filter((c) => c.offsetParent !== null); return { visible: v.length, onlyMine: v.every((c) => c.dataset.projectName === p) }; }, project);
      assert(match.visible >= 1 && match.onlyMine, `filter wrong: ${JSON.stringify(match)}`);
      await f.fill("zzzz-no-such-xyz"); await sleep(300);
      assert(await page.evaluate(() => { const e = document.querySelector("[data-project-filter-empty]"); return e && e.offsetParent !== null; }), "no empty state");
      const clear = await page.$("[data-project-filter-clear]"); if (clear) await clear.click(); else await f.fill(""); await sleep(200);
      assert(await page.evaluate(() => [...document.querySelectorAll("[data-project-name]")].filter((c) => c.offsetParent !== null).length) >= 1, "not restored");
    });

    await run("sort toggle + option updates current + persists across reload", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.click("[data-project-sort-toggle]");
      await page.waitForSelector('[data-project-sort-option="alpha"]', { state: "visible", timeout: 5000 });
      await page.click('[data-project-sort-option="alpha"]'); await sleep(300);
      const cur1 = await page.textContent("[data-project-sort-current]");
      await page.reload({ waitUntil: "domcontentloaded" }); await sleep(300);
      const cur2 = await page.textContent("[data-project-sort-current]");
      assert(/alpha/i.test(cur2 || "") || cur1 === cur2, `sort not persisted '${cur1}' vs '${cur2}'`);
    });

    await run("the sort menu opens on its first row from the keyboard, on none from the mouse, the pointer marks rows", async () => {
      const marked = () => page.evaluate(() => document.activeElement?.getAttribute("data-project-sort-option") || "");
      const vp = page.viewportSize();
      await page.click("[data-project-sort-toggle]");
      await page.waitForSelector('[data-project-sort-option="alpha"]', { state: "visible", timeout: 5000 });
      assert((await marked()) === "", `a click opened the sort menu on "${await marked()}"`);
      await page.hover('[data-project-sort-option="active"]');
      assert((await marked()) === "active", `the pointer did not mark the hovered row: "${await marked()}"`);
      await page.keyboard.press("ArrowDown");
      assert((await marked()) === "recent", `the arrow did not continue from the hovered row: "${await marked()}"`);
      await page.mouse.move(vp.width - 2, vp.height - 2);
      assert((await marked()) === "", `leaving the menu left "${await marked()}" marked`);
      await page.keyboard.press("ArrowDown");
      assert((await marked()) === "alpha", `the arrow after leaving landed on "${await marked()}"`);
      await page.keyboard.press("Escape");
      await page.waitForSelector('[data-project-sort-option="alpha"]', { state: "hidden", timeout: 5000 });
      await page.focus("[data-project-sort-toggle]");
      await page.keyboard.press("Enter");
      await page.waitForSelector('[data-project-sort-option="alpha"]', { state: "visible", timeout: 5000 });
      assert((await marked()) === "alpha", `Enter on the toggle opened the sort menu on "${await marked()}"`);
      await page.keyboard.press("Escape");
      await page.waitForSelector('[data-project-sort-option="alpha"]', { state: "hidden", timeout: 5000 });
    });

    // Running terminals never fold, only inactive coders do. Nine running
    // shells stand in full; idle coder chips put into the row (a real one
    // needs a coder CLI and its record) fold behind the +N, never a shell.
    await run("running sessions never fold, inactive coders past 8 do", async () => {
      for (let i = 0; i < 9; i++) shellUrls.push(await L.createShell(page, project));
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-project-list"], 8000)).length === 0, "project list not upgraded");
      const row = `#project-${project}`;
      const visible = () => page.locator(`${row} [data-chip]:not(.d-none)`).count();
      await page.waitForSelector(`${row} [data-chip][data-chip-kind="shell"] >> nth=8`, { timeout: 8000 });
      assert((await visible()) === 9, `running shells folded: ${await visible()} visible`);
      assert((await page.locator(`${row} [data-chips-toggle]`).count()) === 0, "a toggle stands with only running sessions");
      await addIdleChips(page, row, 2);
      const toggle = page.locator(`${row} [data-chips-toggle]`);
      await toggle.waitFor({ state: "visible", timeout: 5000 });
      assert((await toggle.textContent()).trim() === "+2", `toggle reads "${await toggle.textContent()}"`);
      assert((await visible()) === 9, `collapsed chip count wrong: ${await visible()}`);
      assert((await page.locator(`${row} [data-chip].is-idle:not(.d-none)`).count()) === 0, "an idle chip stands in front of the fold");
      await toggle.click(); await sleep(400);
      assert((await visible()) === 11, "expand did not reveal all chips");
      await page.evaluate((sel) => { delete document.querySelector(`${sel} [data-sessions-body]`).dataset.terminalsExpanded; }, row);
    });

    // Stop and Delete on a chip act in place: the request asks for JSON, the
    // toast says what the flash used to, and the terminals event redraws the
    // chips inside the row. The row is never replaced, so the unfold survives.
    // Two idle chips make the row fold; the flag has to outlive the swap.
    await run("deleting a shell from its chip toasts and keeps the list unfolded", async () => {
      shellUrls.push(await L.createShell(page, project));
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-project-list"], 8000)).length === 0, "project list not upgraded");
      const row = `#project-${project}`;
      await page.waitForSelector(`${row} [data-chip][data-chip-kind="shell"] >> nth=9`, { timeout: 8000 });
      await addIdleChips(page, row, 2);
      const toggle = page.locator(`${row} [data-chips-toggle]`);
      await toggle.waitFor({ state: "visible", timeout: 8000 });
      await toggle.click(); await sleep(400);
      const visible = () => page.locator(`${row} [data-chip]:not(.d-none)`).count();
      assert((await visible()) === 12, "expand did not reveal all chips");
      await page.evaluate((sel) => { document.querySelector(sel).dataset.probe = "stands"; }, row);
      const chip = page.locator(`${row} [data-chip][data-chip-kind="shell"]:not(.d-none)`).last();
      const id = await chip.getAttribute("data-chip-id");
      const name = await chip.getAttribute("data-chip-name");
      await chip.locator("[data-chip-x] button").click();
      await confirmSwal(page);
      await page.waitForSelector(`.dc-toast:has-text('Shell "${name}" deleted.')`, { state: "visible", timeout: 8000 });
      assert((await page.locator(".dc-toast .ti-alert-circle").count()) === 0, "an error toast came with it");
      await page.waitForSelector(`${row} [data-chip][data-chip-id="${id}"]`, { state: "detached", timeout: 10000 });
      const after = await page.evaluate((sel) => {
        const r = document.querySelector(sel);
        return { probe: r.dataset.probe, expanded: r.querySelector("[data-sessions-body]").dataset.terminalsExpanded, url: location.pathname };
      }, row);
      assert(after.probe === "stands", "the row was replaced");
      assert(after.expanded === "1", "the unfold flag is gone");
      assert(after.url === "/projects", `the page moved to ${after.url}`);
      assert((await visible()) === 9, `running shells folded: ${await visible()} chips visible`);
      shellUrls.splice(shellUrls.findIndex((u) => u.endsWith(`/${id}`)), 1);
    });

    // The rename paints the new name into the chip at once, the chip the
    // server renders with it lands later on the terminals event and replaces
    // that one. Only the server's chip shows the rename was kept, and a check
    // that holds a chip after this one must not hold the one about to go.
    await run("chip context menu renames a shell (right click)", async () => {
      const chip = page.locator(`#project-${project} [data-chip][data-chip-kind="shell"]:not(.d-none)`).first();
      await chip.evaluate((el) => { el.dataset.beforeRename = "1"; });
      await chip.click({ button: "right" });
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      await page.click('.dc-context-menu .dropdown-item:has-text("Rename")');
      await page.waitForSelector(".swal2-input:focus", { state: "visible", timeout: 5000 });
      const newName = `ren-${tag.slice(-4)}`;
      await page.fill(".swal2-input", newName);
      await confirmSwal(page);
      await page.waitForFunction(
        ([row, n]) => [...document.querySelectorAll(`${row} [data-chip]:not([data-before-rename])`)].some((e) => e.querySelector(".project-chip-name")?.textContent.trim() === n),
        [`#project-${project}`, newName],
        { timeout: 8000 },
      );
    });

    // The iPhone path over a chip: the row holds a link, so iOS hands the long
    // press to its own gesture recognizer, which fires pointercancel and raises
    // no contextmenu. Only the touch timer survives that, and the lift must not
    // follow the link.
    // Synthesizing a touch needs the Touch constructor, which WebKit does not
    // expose, so the gesture runs in chromium; the code path under test is
    // plain JS and engine independent.
    await run("touch long-press on a chip link survives the iOS gesture recognizer", async () => {
      if (engine !== "chromium") return;
      // Fresh load and settle: the connect snapshot swaps the chip bodies right
      // after the page opens, and this test holds one chip element across
      // delayed dispatches, so the swap must be done before it is captured
      // (events on a detached node no longer bubble to the container).
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1200);
      const chip = page.locator(`#project-${project} [data-chip]:not(.d-none)`).first();
      const before = page.url();
      await chip.evaluate((el) => {
        const r = el.getBoundingClientRect();
        const x = r.x + 8;
        const y = r.y + 8;
        // Real device order: pointerdown fires BEFORE touchstart. Dispatching
        // them the other way around hides the bug where the press stays
        // pointer-owned and iOS's pointercancel kills it.
        el.dispatchEvent(new PointerEvent("pointerdown", {
          bubbles: true, cancelable: true, pointerId: 4, pointerType: "touch", clientX: x, clientY: y,
        }));
        const touch = new Touch({ identifier: 1, target: el, clientX: x, clientY: y });
        el.dispatchEvent(new TouchEvent("touchstart", {
          bubbles: true, cancelable: true, touches: [touch], targetTouches: [touch], changedTouches: [touch],
        }));
        // iOS claims the hold: the link drag recognizer ends the pointer stream
        // AND the touch stream, and tries to start a native drag. The armed
        // press must survive all three.
        setTimeout(() => {
          el.dispatchEvent(new PointerEvent("pointercancel", {
            bubbles: true, pointerId: 4, pointerType: "touch",
          }));
        }, 150);
        setTimeout(() => {
          el.dispatchEvent(new TouchEvent("touchcancel", {
            bubbles: true, touches: [], targetTouches: [], changedTouches: [touch],
          }));
        }, 250);
        window.__dragPrevented = null;
        setTimeout(() => {
          const link = el.querySelector("a") || el;
          const drag = new Event("dragstart", { bubbles: true, cancelable: true });
          link.dispatchEvent(drag);
          window.__dragPrevented = drag.defaultPrevented;
        }, 300);
      });
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
      assert(await page.evaluate(() => window.__dragPrevented) === true, "dragstart not prevented, iOS starts the native link drag");
      // Lifting must not navigate to the chip's href, with or without a
      // touchend (a cancelled stream delivers none and iOS then clicks).
      const followed = await chip.evaluate((el) => {
        const r = el.getBoundingClientRect();
        const touch = new Touch({ identifier: 1, target: el, clientX: r.x + 8, clientY: r.y + 8 });
        const ev = new TouchEvent("touchend", {
          bubbles: true, cancelable: true, touches: [], targetTouches: [], changedTouches: [touch],
        });
        el.dispatchEvent(ev);
        const click = new MouseEvent("click", { bubbles: true, cancelable: true });
        (el.querySelector("a") || el).dispatchEvent(click);
        return { touchend: !ev.defaultPrevented, click: !click.defaultPrevented };
      });
      assert(!followed.touchend, "touchend was not prevented, the lift would follow the link");
      assert(!followed.click, "the click after the hold was not suppressed");
      await sleep(300);
      assert(page.url() === before, `navigated away on lift: ${page.url()}`);
      await page.keyboard.press("Escape");
      await page.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
    });

    // A finger lands on the chip the page shows at that moment. WebKit finds a
    // locator's element and evaluates on it in two steps, a chip refresh in
    // between leaves a detached chip, so the chip is found where it is pressed.
    await run("chip context menu opens on touch long-press (timer path)", async () => {
      await page.evaluate((selector) => {
        const el = document.querySelector(selector);
        const r = el.getBoundingClientRect();
        el.dispatchEvent(new PointerEvent("pointerdown", {
          bubbles: true, cancelable: true, pointerId: 9, pointerType: "touch",
          clientX: r.x + 8, clientY: r.y + 8,
        }));
      }, `#project-${project} [data-chip]:not(.d-none)`);
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
      await page.keyboard.press("Escape");
      await page.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
    });

    // iOS Safari raises its own contextmenu on a long press and it carries no
    // coordinates. Anchored at 0,0 the menu lands in the screen corner, which is
    // what kept it invisible on the iPhone; it must anchor on the chip instead.
    await run("iOS-style contextmenu without coordinates anchors on the chip", async () => {
      // Clear the 600ms window that swallows a contextmenu right after a
      // timer-opened menu, so this checks the coordinate handling only.
      await sleep(700);
      const chip = page.locator(`#project-${project} [data-chip]:not(.d-none)`).first();
      // A finger rests on a chip it can see: the work column scrolls the row
      // into view first, the way the page did before the column scrolled.
      await chip.scrollIntoViewIfNeeded();
      await sleep(200);
      const box = await chip.boundingBox();
      await chip.evaluate((el) => {
        el.dispatchEvent(new MouseEvent("contextmenu", {
          bubbles: true, cancelable: true, clientX: 0, clientY: 0,
        }));
      });
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
      const menu = await page.evaluate(() => {
        const r = document.querySelector(".dc-context-menu").getBoundingClientRect();
        return { x: r.x, y: r.y };
      });
      assert(menu.x > 0 || menu.y > 0, "menu anchored at 0,0 (would be invisible on iOS)");
      assert(
        Math.abs(menu.y - box.y) < box.height + 60,
        `menu not anchored near the chip: menu.y=${menu.y} chip.y=${box.y}`,
      );
      await page.keyboard.press("Escape");
      await sleep(200);
    });

    await run("chip order follows the tab strip order (@dc_tab_pos)", async () => {
      const row = `#project-${project}`;
      const chipIds = () => page.$$eval(`${row} [data-chip][data-chip-kind="shell"]`, (els) => els.map((e) => e.dataset.chipId));
      const ids = await chipIds();
      assert(ids.length >= 2, "need two shells");
      const swapped = [ids[1], ids[0]];
      const ok = await page.evaluate(async (want) => {
        const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
        const r = await fetch("/terminal-tabs/order", {
          method: "POST",
          headers: { "X-CSRF-Token": token, "Content-Type": "application/json" },
          body: JSON.stringify({ ids: want }),
        });
        return r.ok;
      }, swapped);
      assert(ok, "order POST failed");
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const after = await chipIds();
      assert(
        after.indexOf(swapped[0]) < after.indexOf(swapped[1]),
        `chips do not follow the strip order: ${JSON.stringify(after)}`,
      );
    });

    // The create form's worktree half: a source project that is a real
    // repository, two branch autocompletes over it and the resync that brings
    // its remotes down. The repositories are built through the cockpit's own
    // git proxy (POST /git), so the runner needs no shell of its own and the
    // working copies live inside the projects it created.
    await run("worktree source: branch pickers search on the server, token by token", async () => {
      await L.createProject(page, source);
      await L.createProject(page, remote);
      sourcePath = await L.projectPath(page, source);
      remotePath = await L.projectPath(page, remote);
      await seedRepo(remotePath, ["only/on-remote"]);
      await seedRepo(sourcePath, ["topic/alpha-login", "topic/beta-logout"]);
      await git(sourcePath, ["remote", "add", "origin", remotePath]);

      await openCreateForm();
      // A click opens the list without a query: the plain answer, the
      // repository's own branches, and nothing from a remote yet.
      await page.click("#branch");
      await menuRows("#branch");
      const first = await rows("#branch");
      assert(first.some((r) => r.label.startsWith("topic/alpha-login")), `the branches are missing: ${JSON.stringify(first)}`);
      assert(!first.some((r) => r.label.startsWith("origin/")), `a branch nobody fetched is offered: ${JSON.stringify(first)}`);

      // Every token has to be contained, in any order and any case. A plain
      // substring match answers nothing for this query.
      await page.fill("#branch", "LOGIN topic");
      await page.waitForFunction(() => {
        const menu = document.querySelector('[data-branch-picker="branch"] [data-branch-menu]');
        const items = [...menu.querySelectorAll("[data-branch-option]")];
        return items.length === 1 && items[0].dataset.branchOption === "topic/alpha-login";
      }, null, { timeout: 8000 });

      // A token that matches nothing takes the whole query with it.
      await page.fill("#branch", "alpha beta");
      await page.waitForFunction(() => {
        const menu = document.querySelector('[data-branch-picker="branch"] [data-branch-menu]');
        return !menu.querySelector("[data-branch-option]") && /No matching branch/.test(menu.textContent);
      }, null, { timeout: 8000 });
    });

    // The three things that make it an autocomplete instead of a request per
    // keystroke: the round says it runs, and a slow answer to an older query
    // never paints over a newer one.
    await run("branch picker shows the round in flight and drops a stale answer", async () => {
      await openCreateForm();
      await page.route("**/branches**", async (route) => {
        if (route.request().url().includes("q=alpha")) await sleep(1500);
        // An unroute while this handler still sleeps hands the route on
        // without it, and continuing a second time throws into nobody's
        // catch, which takes the whole runner down.
        await route.continue().catch(() => {});
      });
      try {
        await page.click("#branch");
        await page.fill("#branch", "alpha");
        await page.waitForSelector('[data-branch-picker="branch"] [data-branch-searching]', { state: "visible", timeout: 4000 });
        // The slow round is out; a newer query overtakes it.
        await sleep(500);
        await page.fill("#branch", "logout");
        await page.waitForFunction(() => {
          const menu = document.querySelector('[data-branch-picker="branch"] [data-branch-menu]');
          const items = [...menu.querySelectorAll("[data-branch-option]")];
          return items.length === 1 && items[0].dataset.branchOption === "topic/beta-logout";
        }, null, { timeout: 8000 });
        // Long enough for the older answer to arrive. It must be dropped.
        await sleep(1800);
        const after = await rows("#branch");
        assert(
          after.length === 1 && after[0].label.startsWith("topic/beta-logout"),
          `a stale answer painted over the newer list: ${JSON.stringify(after)}`,
        );
      } finally {
        await page.unroute("**/branches**");
      }
    });

    await run("a branch another working copy holds is marked and cannot be picked", async () => {
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      const held = (await rows("#branch")).find((r) => r.value === "master");
      assert(held, "the source's own branch is not offered");
      assert(held.label.includes(`(in ${source})`), `the taken branch does not name its holder: ${held.label}`);
      assert(held.disabled, "the taken branch can be picked");
      const before = await page.inputValue('[data-branch-picker="branch"] [data-branch-value]');
      // Dispatched on the row itself: a real click on a disabled row lands on
      // whatever sits under it, and that would pick another branch instead of
      // proving this one cannot be picked.
      await page.locator('[data-branch-picker="branch"] [data-branch-option="master"]').dispatchEvent("click");
      await sleep(300);
      const after = await page.inputValue('[data-branch-picker="branch"] [data-branch-value]');
      assert(after === before, `a taken branch was picked anyway: ${after}`);
    });

    await run("the resync row heads the menu, above the hits, and stays put while they scroll", async () => {
      // Enough branches that the hit list has to scroll; without that the
      // check would pass on a list that never moved.
      for (let i = 0; i < 20; i++) await git(sourcePath, ["branch", `bulk/branch-${i}`]);
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      const seat = await page.evaluate(() => {
        const picker = document.querySelector('[data-branch-picker="branch"]');
        const menu = picker.querySelector("[data-branch-menu]");
        const list = picker.querySelector("[data-branch-list]");
        const row = picker.querySelector("[data-branch-resync]");
        return {
          inMenu: menu.contains(row),
          outsideTheScroller: !list.contains(row),
          aboveTheHits: row.getBoundingClientRect().bottom <= list.getBoundingClientRect().top + 0.5,
          says: row.textContent.replace(/\s+/g, " ").trim(),
        };
      });
      assert(seat.inMenu, "the resync is not a row of the menu");
      assert(seat.outsideTheScroller, "the resync scrolls away with the hits");
      assert(seat.aboveTheHits, "the resync does not head the menu");
      assert(/^Resync (fetched .+|never fetched)$/.test(seat.says), `the row does not say when it last fetched: "${seat.says}"`);

      // A list long enough to scroll must leave the row where it is.
      const moved = await page.evaluate(async () => {
        const picker = document.querySelector('[data-branch-picker="branch"]');
        const list = picker.querySelector("[data-branch-list]");
        const row = picker.querySelector("[data-branch-resync]");
        const before = row.getBoundingClientRect().top;
        list.scrollTop = list.scrollHeight;
        await new Promise((r) => requestAnimationFrame(r));
        return { scrolled: list.scrollTop, shift: Math.abs(row.getBoundingClientRect().top - before) };
      });
      assert(moved.scrolled > 0, "the hit list did not scroll, the check proves nothing");
      assert(moved.shift === 0, `the resync moved by ${moved.shift}px while the hits scrolled`);

      // And it is there when nothing matched, which is when it is looked for.
      await page.fill("#branch", "zzz-no-such-branch");
      await page.waitForFunction(() => {
        const picker = document.querySelector('[data-branch-picker="branch"]');
        return !picker.querySelector("[data-branch-option]")
          && /No matching branch/.test(picker.querySelector("[data-branch-list]").textContent);
      }, null, { timeout: 8000 });
      assert(await page.isVisible('[data-branch-picker="branch"] [data-branch-resync]'), "the resync is gone when nothing matches");
    });

    // The row is the first stop of the keyboard, but never the one a freshly
    // opened menu stands on: Enter has to mean a branch until somebody aims at
    // the fetch on purpose.
    await run("the resync row is the first keyboard stop and fetches on Enter", async () => {
      const marked = (field) => page.evaluate((sel) => {
        const root = document.querySelector(sel);
        const row = root.querySelector("[data-branch-resync]");
        const item = root.querySelector("[data-branch-list] .dropdown-item.active");
        if (row.classList.contains("active")) return "resync";
        return item ? item.dataset.branchOption : "";
      }, `[data-branch-picker="${field === "#branch" ? "branch" : "start"}"]`);

      for (const field of ["#branch", "#start"]) {
        await openCreateForm();
        if (field === "#start") {
          await page.selectOption("[data-branch-mode]", "new");
          await page.waitForSelector("#start", { state: "visible", timeout: 4000 });
        }
        await page.click(field);
        await menuRows(field);
        const opened = await marked(field);
        assert(opened && opened !== "resync", `${field}: a freshly opened menu marks the resync row (${opened})`);

        // The topmost branch, then one step up onto the row.
        await page.keyboard.press("ArrowUp");
        assert(await marked(field) === "resync", `${field}: ArrowUp from the top branch did not reach the resync row`);
        await page.keyboard.press("ArrowDown");
        const back = await marked(field);
        assert(back === opened, `${field}: ArrowDown from the row did not go back into the list (${back})`);
      }

      // Enter on the row fetches and leaves the menu standing, and the mark
      // stays on the row so a second Enter fetches again.
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      const before = await page.getAttribute('[data-branch-picker="branch"] [data-branch-value]', "value");
      await page.keyboard.press("ArrowUp");
      assert(await marked("#branch") === "resync", "the row is not marked before Enter");
      await page.keyboard.press("Enter");
      await idle("#branch");
      await page.waitForFunction(() => {
        const picker = document.querySelector('[data-branch-picker="branch"]');
        return picker.querySelector("[data-branch-menu]").classList.contains("show")
          && !!picker.querySelector('[data-branch-option^="origin/"]');
      }, null, { timeout: 20000 });
      assert(await marked("#branch") === "resync", "Enter moved the mark off the row it fetched from");
      const after = await page.getAttribute('[data-branch-picker="branch"] [data-branch-value]', "value");
      assert(after === before, `Enter on the resync row picked a branch (${before} -> ${after})`);
      await page.keyboard.press("Escape");
    });

    // The mark used to walk out of the box: the focus stays in the field, so
    // nothing scrolls by itself the way it did while this was a select.
    await run("the arrow keys keep the marked row in sight, never behind the resync row", async () => {
      const walk = async (field, steps) => {
        const picker = `[data-branch-picker="${field === "#branch" ? "branch" : "start"}"]`;
        await page.click(field);
        await menuRows(field);
        const seen = new Set();
        for (const key of ["ArrowDown", "ArrowUp"]) {
          for (let i = 0; i < steps; i++) {
            await page.keyboard.press(key);
            const at = await page.evaluate((sel) => {
              const root = document.querySelector(sel);
              const list = root.querySelector("[data-branch-list]");
              const head = root.querySelector("[data-branch-resync]");
              // The row is a stop of its own and sits outside the list, so it
              // has nothing to stay clear of.
              if (head.classList.contains("active")) {
                const h = head.getBoundingClientRect();
                return {
                  value: "resync",
                  inList: true,
                  belowHead: true,
                  inWindow: h.top >= -0.5 && h.bottom <= window.innerHeight + 0.5,
                };
              }
              const item = list.querySelector(".dropdown-item.active");
              if (!item) return null;
              const i = item.getBoundingClientRect();
              const l = list.getBoundingClientRect();
              const h = head.getBoundingClientRect();
              return {
                value: item.dataset.branchOption,
                // Half a pixel of slack, the boxes are fractional.
                inList: i.top >= l.top - 0.5 && i.bottom <= l.bottom + 0.5,
                belowHead: i.top >= h.bottom - 0.5,
                inWindow: i.top >= -0.5 && i.bottom <= window.innerHeight + 0.5,
              };
            }, picker);
            assert(at, `${field}: nothing is marked after ${key} ${i + 1}`);
            seen.add(at.value);
            assert(at.inList, `${field}: "${at.value}" left the box on ${key} ${i + 1}`);
            assert(at.belowHead, `${field}: "${at.value}" sits behind the resync row on ${key} ${i + 1}`);
            assert(at.inWindow, `${field}: "${at.value}" left the window on ${key} ${i + 1}`);
          }
        }
        return seen;
      };

      await openCreateForm();
      // The list has to be longer than the menu or the walk proves nothing.
      const long = await page.evaluate(async () => {
        const input = document.querySelector("#branch");
        input.focus();
        await new Promise((r) => setTimeout(r, 900));
        const list = document.querySelector('[data-branch-picker="branch"] [data-branch-list]');
        return list.scrollHeight > list.clientHeight + 4;
      });
      assert(long, "the hit list is not longer than the menu, the walk proves nothing");
      const branchSeen = await walk("#branch", 12);
      assert(branchSeen.size >= 6, `the mark barely moved: ${JSON.stringify([...branchSeen])}`);

      // The starting point is the same picker and gets the same walk.
      await page.keyboard.press("Escape");
      await page.selectOption("[data-branch-mode]", "new");
      await page.waitForSelector("#start", { state: "visible", timeout: 4000 });
      const startSeen = await walk("#start", 12);
      assert(startSeen.size >= 6, `the start mark barely moved: ${JSON.stringify([...startSeen])}`);
      await page.keyboard.press("Escape");
    });

    await run("resync fetches the source in place, the menu stays open and the remotes appear grouped", async () => {
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      await page.route("**/fetch", async (route) => { await sleep(2500); await route.continue().catch(() => {}); });
      const restTops = await page.evaluate(() =>
        [...document.querySelectorAll("[data-branch-block], [name=project_name], .card-footer, [data-branch-resync]")]
          .map((el) => el.getBoundingClientRect().top));
      try {
        await page.click('[data-branch-picker="branch"] [data-branch-resync]');
        await page.waitForSelector('[data-branch-picker="branch"] [data-branch-resync][aria-busy="true"] [data-branch-resync-icon].dc-spin', { timeout: 4000 });
        // The busy state may not move anything: the icon turns, no node is
        // swapped in, so the row and every field under it stand where they stood.
        const moved = await page.evaluate((before) => {
          const now = [...document.querySelectorAll("[data-branch-block], [name=project_name], .card-footer, [data-branch-resync]")]
            .map((el) => el.getBoundingClientRect().top);
          return now.map((top, i) => Math.abs(top - before[i]));
        }, restTops);
        assert(moved.length && moved.every((d) => d === 0), `the busy state moved the page by ${JSON.stringify(moved)}px`);
        // The list is answered again where it stands: the menu never closed.
        // This waits inside the route, so the delayed handler is through
        // before the route is taken away again.
        await idle("#branch");
        await page.waitForFunction(() => {
          const picker = document.querySelector('[data-branch-picker="branch"]');
          return picker.querySelector("[data-branch-menu]").classList.contains("show")
            && !!picker.querySelector('[data-branch-option^="origin/"]');
        }, null, { timeout: 20000 });
      } finally {
        await page.unroute("**/fetch");
      }
      const after = await rows("#branch");
      assert(after.some((r) => r.value === "origin/only/on-remote"), `the fetched branch is not offered: ${JSON.stringify(after)}`);
      assert(!after.some((r) => r.value === "origin/master"), `a remote branch whose local branch exists is offered twice: ${JSON.stringify(after)}`);
      const says = await page.textContent('[data-branch-picker="branch"] [data-branch-fetched]');
      assert(/^fetched /.test(says.trim()), `the row did not take the new fetch time: "${says}"`);
      const grouped = await page.evaluate(() => {
        const list = document.querySelector('[data-branch-picker="branch"] [data-branch-list]');
        const header = list.querySelector(".dropdown-header");
        if (!header) return { header: "" };
        const nodes = [...list.children];
        const at = nodes.indexOf(header);
        return { header: header.textContent.trim(), remoteAfter: (nodes[at + 1] || {}).dataset?.branchOption || "" };
      });
      assert(grouped.header === "On a remote", `the remote branches are not grouped: ${JSON.stringify(grouped)}`);
      assert(grouped.remoteAfter.startsWith("origin/"), `the group label does not head the remote rows: ${JSON.stringify(grouped)}`);
    });

    // A fetch reaches the network and may fail. It has to say so in git's own
    // words and give the button back, the form is not over.
    await run("a resync that fails says so and leaves the form standing", async () => {
      await git(sourcePath, ["remote", "set-url", "origin", "/nonexistent/repository.git"]);
      try {
        await openCreateForm();
        await page.click("#branch");
        await menuRows("#branch");
        await page.click('[data-branch-picker="branch"] [data-branch-resync]');
        await page.waitForSelector('.dc-toast:has-text("nonexistent")', { state: "visible", timeout: 20000 });
        await idle("#branch");
        await page.waitForFunction(() => {
          const button = document.querySelector('[data-branch-picker="branch"] [data-branch-resync]');
          const menu = document.querySelector('[data-branch-picker="branch"] [data-branch-menu]');
          return button && !button.disabled && !button.querySelector(".dc-spin") && menu.classList.contains("show");
        }, null, { timeout: 8000 });
      } finally {
        await git(sourcePath, ["remote", "set-url", "origin", remotePath]);
      }
    });

    // A branch name says nothing about how old the place behind it is. The row
    // carries the distance to the branch it follows, so a worktree is not
    // started three commits behind without a word.
    await run("a local branch row says how far it stands from its upstream", async () => {
      // The two repositories were seeded apart and their histories are not
      // related: whether their empty init commits share a hash depends only on
      // the second they were made in, same tree, no parent, same identity, same
      // message. A distance read off that is a coin toss, so the local branch is
      // put onto the remote's history here, once, before anything is measured.
      // It cannot happen at seed time, the checks above have to see a source
      // that has never fetched.
      await git(sourcePath, ["fetch", "-q"]);
      await git(sourcePath, ["reset", "--hard", "origin/master"]);
      // The source was made with init and a remote added, so nothing follows
      // anything yet. The upstream can only be set once the ref is here.
      await git(sourcePath, ["branch", "--set-upstream-to", "origin/master", "master"]);
      // Now the remote moves twice and this copy never pulls, which is the one
      // thing the row has to report.
      await git(remotePath, ["commit", "-q", "--allow-empty", "-m", "one"]);
      await git(remotePath, ["commit", "-q", "--allow-empty", "-m", "two"]);
      await git(sourcePath, ["fetch", "-q"]);
      // The fixture says what it built, so a broken one names itself instead of
      // failing as a wrong number on a row.
      const gap = async (range) => (await git(sourcePath, ["rev-list", "--count", range])).trim();
      assert(await gap("origin/master..master") === "0", "the fixture left commits on the local branch");
      assert(await gap("master..origin/master") === "2", "the fixture did not put the remote two commits ahead");
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      await page.fill("#branch", "master");
      await page.waitForFunction(() => {
        const list = document.querySelector('[data-branch-picker="branch"] [data-branch-list]');
        return [...list.querySelectorAll("[data-branch-option]")].some((el) => el.dataset.branchOption === "master");
      }, null, { timeout: 8000 });
      const master = (await rows("#branch")).find((r) => r.value === "master");
      assert(master, "master is not offered");
      assert(master.note === "2 behind origin/master", `the row does not carry the distance: "${master.note}"`);

      // A branch that follows nothing says nothing.
      const alpha = (await page.evaluate(async () => {
        const input = document.querySelector("#branch");
        input.value = "alpha";
        input.dispatchEvent(new Event("input", { bubbles: true }));
        await new Promise((r) => setTimeout(r, 900));
        const el = document.querySelector('[data-branch-option="topic/alpha-login"]');
        return el ? (el.querySelector("[data-branch-note]")?.textContent || "").trim() : null;
      }));
      assert(alpha === "", `a branch without an upstream carries a distance: "${alpha}"`);
    });

    // Branching off a head that has only fallen behind means branching off an
    // old commit. The default moves to the upstream, which is the same history
    // further along; a head with commits of its own keeps the start, or they
    // would be dropped without a word.
    await run("starting at defaults to the upstream when the head only fell behind", async () => {
      await openCreateForm();
      await page.selectOption("[data-branch-mode]", "new");
      const behind = await page.inputValue('[data-branch-picker="start"] [data-branch-value]');
      assert(behind === "origin/master", `a head that only fell behind starts at ${behind}`);
      // The start list is the one place a remote branch stands beside its local
      // one: the two have drifted apart, and they are different starting points.
      await page.click("#start");
      await menuRows("#start");
      await page.fill("#start", "master");
      await page.waitForFunction(() => {
        const list = document.querySelector('[data-branch-picker="start"] [data-branch-list]');
        const values = [...list.querySelectorAll("[data-branch-option]")].map((el) => el.dataset.branchOption);
        return values.includes("master") && values.includes("origin/master");
      }, null, { timeout: 8000 });

      // One commit of its own and the local branch keeps the start.
      await git(sourcePath, ["commit", "-q", "--allow-empty", "-m", "mine"]);
      await openCreateForm();
      await page.selectOption("[data-branch-mode]", "new");
      const diverged = await page.inputValue('[data-branch-picker="start"] [data-branch-value]');
      assert(diverged === "master", `a diverged head must keep its own commits, started at ${diverged}`);
    });

    await run("starting at is the same autocomplete, and takes a branch that is checked out elsewhere", async () => {
      await openCreateForm();
      await page.selectOption("[data-branch-mode]", "new");
      await page.waitForSelector("#start", { state: "visible", timeout: 4000 });
      await page.click("#start");
      await menuRows("#start");
      const all = await rows("#start");
      const head = all.find((r) => r.value === "master");
      assert(head && !head.disabled, `the source's own branch cannot start a new one: ${JSON.stringify(head)}`);
      assert(all.some((r) => r.value.startsWith("origin/")), `the start picker has no remotes: ${JSON.stringify(all)}`);
      await page.fill("#start", "logout topic");
      await page.waitForFunction(() => {
        const menu = document.querySelector('[data-branch-picker="start"] [data-branch-menu]');
        const items = [...menu.querySelectorAll("[data-branch-option]")];
        return items.length === 1 && items[0].dataset.branchOption === "topic/beta-logout";
      }, null, { timeout: 8000 });
    });

    // The two modes are one select now. The half that has nothing behind it is
    // closed rather than leading into an empty list: a project with a single
    // branch holds that branch itself, which is the ordinary state.
    await run("the branch mode is a select, and its existing half closes when every branch is taken", async () => {
      await openCreateForm();
      const both = await page.evaluate(() => {
        const select = document.querySelector("[data-branch-mode]");
        return {
          tag: select.tagName,
          name: select.getAttribute("name"),
          values: [...select.options].map((o) => `${o.value}${o.disabled ? ":disabled" : ""}`),
          value: select.value,
        };
      });
      assert(both.tag === "SELECT", `the branch mode is a ${both.tag}`);
      assert(both.name === "branch_mode", `the field name changed to ${both.name}`);
      assert(JSON.stringify(both.values) === JSON.stringify(["existing", "new"]), `the options are ${JSON.stringify(both.values)}`);
      assert(both.value === "existing", `the form opens on ${both.value} with free branches around`);
      // Switching swaps the blocks, which is what the select is for.
      await page.selectOption("[data-branch-mode]", "new");
      await page.waitForSelector("#new_branch", { state: "visible", timeout: 4000 });
      assert(!(await page.isVisible("#branch")), "the existing block stayed on screen");
      await page.selectOption("[data-branch-mode]", "existing");
      await page.waitForSelector("#branch", { state: "visible", timeout: 4000 });
      assert(!(await page.isVisible("#new_branch")), "the new block stayed on screen");

      // A repository with one branch holds it in the source project itself, so
      // there is nothing left to check out.
      await L.createProject(page, solo);
      const soloPath = await L.projectPath(page, solo);
      await seedRepo(soloPath, []);
      await page.goto(`${BASE}/projects/new?create=${encodeURIComponent(`worktree:${solo}`)}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-branch-mode]", { state: "attached", timeout: 8000 });
      const taken = await page.evaluate(() => {
        const select = document.querySelector("[data-branch-mode]");
        const existing = [...select.options].find((o) => o.value === "existing");
        return { value: select.value, existingDisabled: existing.disabled };
      });
      assert(taken.value === "new", `a source with nothing to check out opens on ${taken.value}`);
      assert(taken.existingDisabled, "the existing half is still selectable with nothing to check out");
      assert(await page.isVisible("#new_branch"), "the new branch block is not showing");
    });

    // What is chosen has to stay readable. Focusing selects instead of
    // emptying, a remote hit shows the branch it creates plus where it came
    // from, and leaving without a choice puts the choice back.
    await run("the field keeps showing what is chosen, and names the remote a pick came from", async () => {
      await openCreateForm();
      const shown = await page.inputValue("#branch");
      assert(shown && !shown.startsWith("origin/"), `the field opens on a raw ref: "${shown}"`);
      await page.click("#branch");
      const onFocus = await page.evaluate(() => {
        const el = document.querySelector("#branch");
        return { value: el.value, selected: el.value.slice(el.selectionStart, el.selectionEnd) };
      });
      assert(onFocus.value === shown, `focusing emptied the field: "${onFocus.value}"`);
      assert(onFocus.selected === shown, `focusing did not select the choice: "${onFocus.selected}"`);

      // A branch that only exists on a remote is shown by the branch it makes,
      // with its remote said beside the label.
      await menuRows("#branch");
      await page.fill("#branch", "only");
      await page.waitForSelector('[data-branch-option="origin/only/on-remote"]', { timeout: 8000 });
      await page.click('[data-branch-option="origin/only/on-remote"]');
      await sleep(200);
      assert(await page.inputValue("#branch") === "only/on-remote", `the field shows the ref, not the branch: "${await page.inputValue("#branch")}"`);
      assert(await page.inputValue('[data-branch-picker="branch"] [data-branch-value]') === "origin/only/on-remote", "the posted value is not the ref");
      const from = await page.textContent("[data-branch-from]");
      assert(from.trim() === "from origin", `the remote is not named: "${from}"`);

      // Typing without picking is a query, and leaving puts the choice back.
      await page.click("#branch");
      await page.fill("#branch", "zzz");
      await sleep(500);
      await page.click(".dc-work-head h1, .dc-work-head .dc-work-title, .dc-ctx-title");
      await sleep(300);
      assert(await page.inputValue("#branch") === "only/on-remote", "the field kept a query instead of the choice");
    });

    // A branch that only fell behind can be brought up on the way in. The offer
    // stands exactly where doing so is a fast forward, and the create really
    // moves the new working copy.
    await run("a branch that is purely behind is offered a catch up, and gets one", async () => {
      // A free branch that follows the remote and sits two commits behind it.
      // Free, because the offer is about a branch somebody can actually pick.
      await git(sourcePath, ["branch", "-f", "catch/up", "origin/master~2"]);
      await git(sourcePath, ["branch", "--set-upstream-to=origin/master", "catch/up"]);
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      await page.fill("#branch", "catch up");
      await page.waitForSelector('[data-branch-option="catch/up"]', { timeout: 8000 });
      await page.click('[data-branch-option="catch/up"]');
      await sleep(300);
      const offered = await page.evaluate(() => {
        const row = document.querySelector("[data-branch-ff]");
        const box = document.querySelector("[data-branch-ff-input]");
        return { hidden: row.hidden, label: row.textContent.replace(/\s+/g, " ").trim(), checked: box.checked, disabled: box.disabled };
      });
      assert(!offered.hidden, "no catch up offered for a branch that only fell behind");
      assert(offered.label === "Fast-forward to origin/master after creating", `the catch up does not name its target: "${offered.label}"`);
      assert(offered.checked && !offered.disabled, `the catch up is not ticked and live: ${JSON.stringify(offered)}`);

      // A branch from a remote is created here and stands behind nothing.
      await page.click("#branch");
      await menuRows("#branch");
      await page.fill("#branch", "only");
      await page.waitForSelector('[data-branch-option="origin/only/on-remote"]', { timeout: 8000 });
      await page.click('[data-branch-option="origin/only/on-remote"]');
      await sleep(300);
      assert(await page.evaluate(() => document.querySelector("[data-branch-ff]").hidden), "the catch up is offered for a branch from a remote");
      assert(await page.isDisabled("[data-branch-ff-input]"), "a hidden catch up would still be posted");

      // And the whole way through: pick it again and create.
      const name = `${source}-ff`;
      await page.click("#branch");
      await menuRows("#branch");
      await page.fill("#branch", "catch up");
      await page.waitForSelector('[data-branch-option="catch/up"]', { timeout: 8000 });
      await page.click('[data-branch-option="catch/up"]');
      await sleep(200);
      assert(await page.isChecked("[data-branch-ff-input]"), "the catch up came back unticked");
      await page.fill('input[name="project_name"]', name);
      worktrees.push(name);
      await Promise.all([
        page.waitForURL(/\/projects/, { timeout: 20000 }),
        submitBtn(page, 'input[name="project_name"]').click(),
      ]);
      await page.waitForSelector(`[data-project-name="${name}"]`, { timeout: 10000 });
      const made = sourcePath.replace(source, name);
      const head = (await git(made, ["rev-parse", "HEAD"])).trim();
      const upstream = (await git(sourcePath, ["rev-parse", "origin/master"])).trim();
      assert(head === upstream, `the new working copy was not caught up: ${head} vs ${upstream}`);
      assert((await git(made, ["rev-parse", "--abbrev-ref", "HEAD"])).trim() === "catch/up", "the new working copy is on the wrong branch");
    });

    await run("worktree group: one worktree reads as a bare 1 with its name in the singular", async () => {
      await page.waitForSelector(`#project-${source} [data-worktrees-toggle]`, { state: "visible", timeout: 8000 });
      // The create reveals the new row, which opens the group, so
      // the verb follows the state and the words stay in the singular.
      const g = await page.evaluate((p) => {
        const t = document.querySelector(`#project-${p} [data-worktrees-toggle]`);
        return { label: t.textContent.trim(), name: t.getAttribute("aria-label"), title: t.getAttribute("title"), expanded: t.getAttribute("aria-expanded") };
      }, source);
      assert(g.label === "1", `the badge reads ${JSON.stringify(g.label)}`);
      const words = `${g.expanded === "true" ? "Hide" : "Show"} its 1 worktree`;
      assert(g.name === words && g.title === words, `the badge's name reads ${JSON.stringify([g.name, g.title])}, expected ${JSON.stringify(words)}`);
    });

    await run("create a worktree on a picked existing branch", async () => {
      const name = `${source}-wt1`;
      await openCreateForm();
      await page.click("#branch");
      await menuRows("#branch");
      await page.fill("#branch", "alpha");
      await page.waitForSelector('[data-branch-picker="branch"] [data-branch-option="topic/alpha-login"]', { timeout: 8000 });
      await page.click('[data-branch-picker="branch"] [data-branch-option="topic/alpha-login"]');
      assert(
        await page.inputValue('[data-branch-picker="branch"] [data-branch-value]') === "topic/alpha-login",
        "the picked branch did not reach the field the form posts",
      );
      assert(await page.inputValue("#branch") === "topic/alpha-login", "the field does not show the picked branch");
      await page.fill('input[name="project_name"]', name);
      worktrees.push(name);
      await Promise.all([
        page.waitForURL(/\/projects/, { timeout: 20000 }),
        submitBtn(page, 'input[name="project_name"]').click(),
      ]);
      await page.waitForSelector(`[data-project-name="${name}"]`, { timeout: 10000 });
      const branch = await git(sourcePath.replace(source, name), ["rev-parse", "--abbrev-ref", "HEAD"]);
      assert(branch.trim() === "topic/alpha-login", `the working copy stands on ${branch}`);
    });

    await run("create a worktree on a new branch typed with a space, starting at a picked one", async () => {
      const name = `${source}-wt2`;
      await openCreateForm();
      await page.selectOption("[data-branch-mode]", "new");
      await page.fill("#new_branch", "wip/e2e two");
      await page.click("#start");
      await menuRows("#start");
      await page.fill("#start", "logout");
      await page.waitForSelector('[data-branch-picker="start"] [data-branch-option="topic/beta-logout"]', { timeout: 8000 });
      await page.click('[data-branch-picker="start"] [data-branch-option="topic/beta-logout"]');
      assert(
        await page.inputValue('[data-branch-picker="start"] [data-branch-value]') === "topic/beta-logout",
        "the picked start did not reach the field the form posts",
      );
      await page.fill('input[name="project_name"]', name);
      worktrees.push(name);
      await Promise.all([
        page.waitForURL(/\/projects/, { timeout: 20000 }),
        submitBtn(page, 'input[name="project_name"]').click(),
      ]);
      await page.waitForSelector(`[data-project-name="${name}"]`, { timeout: 10000 });
      const path = sourcePath.replace(source, name);
      const branch = await git(path, ["rev-parse", "--abbrev-ref", "HEAD"]);
      assert(branch.trim() === "wip/e2e-two", `the typed name did not become a branch git takes: ${branch}`);
      const base = await git(path, ["rev-parse", "topic/beta-logout"]);
      const head = await git(path, ["rev-parse", "HEAD"]);
      assert(base.trim() === head.trim(), "the new branch does not start where it was told to");
    });

    // The worktree projects of a repository fold under its row: the row wears
    // a count, the group opens and closes on it, the choice survives a reload,
    // the filter reaches into a closed group, every sort keeps the worktrees
    // right behind their main, and a link onto a folded worktree opens it.
    const groupOf = (name) => page.evaluate((p) => {
      const rows = [...document.querySelectorAll(".projects-card [data-project-name]")];
      const main = rows.findIndex((r) => r.dataset.projectName === p);
      const toggle = main >= 0 ? rows[main].querySelector("[data-worktrees-toggle]") : null;
      const dot = toggle && toggle.querySelector("[data-notify-project-dot]");
      const kids = rows
        .filter((r) => r.dataset.projectWorktreeOf === p)
        .map((r) => ({ name: r.dataset.projectName, index: rows.indexOf(r), visible: r.offsetParent !== null, grouped: r.hasAttribute("data-project-grouped") }));
      return {
        main,
        label: toggle ? toggle.textContent.trim() : null,
        name: toggle ? toggle.getAttribute("aria-label") : null,
        title: toggle ? toggle.getAttribute("title") : null,
        expanded: toggle ? toggle.getAttribute("aria-expanded") : null,
        dot: dot ? { shown: dot.offsetParent !== null, news: !dot.classList.contains("d-none") } : null,
        kids,
      };
    }, name);
    const contiguous = (g) => g.kids.map((k) => k.index).sort((a, b) => a - b).every((idx, i) => idx === g.main + 1 + i);
    const clearGroups = (target) => target.evaluate(() => localStorage.removeItem("dc-project-worktrees-open"));
    const openGroup = async (name) => {
      const toggle = page.locator(`#project-${name} [data-worktrees-toggle][aria-expanded="false"]`);
      if (await toggle.count()) await toggle.click();
      await page.waitForSelector(`[data-project-worktree-of="${name}"]`, { state: "visible", timeout: 4000 });
    };

    await run("worktree group: the main row counts its worktrees and holds them folded", async () => {
      await clearGroups(page);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${source} [data-worktrees-toggle]`, { state: "visible", timeout: 8000 });
      const g = await groupOf(source);
      assert(g.label === String(worktrees.length), `the badge reads ${JSON.stringify(g.label)}`);
      const words = `Show its ${worktrees.length} worktrees`;
      assert(g.name === words && g.title === words, `the badge's name reads ${JSON.stringify([g.name, g.title])}`);
      assert(g.dot && !g.dot.shown && !g.dot.news, `the badge's dot shows without news: ${JSON.stringify(g.dot)}`);
      assert(g.expanded === "false", "the group opens by itself");
      assert(g.kids.length === worktrees.length && g.kids.every((k) => k.grouped && !k.visible), `folded worktrees: ${JSON.stringify(g.kids)}`);
      assert(contiguous(g), `the worktrees do not follow their main: ${JSON.stringify(g.kids)} after ${g.main}`);
      // The plain project and the solo repository stand as they always did.
      assert((await page.locator(`#project-${project} [data-worktrees-toggle], #project-${solo} [data-worktrees-toggle]`).count()) === 0, "a row without worktrees carries a count");
    });

    await run("worktree group: a click opens, a second closes, and the choice survives a reload", async () => {
      await page.click(`#project-${source} [data-worktrees-toggle]`);
      await page.waitForSelector(`#project-${source}-wt1`, { state: "visible", timeout: 4000 });
      let g = await groupOf(source);
      assert(g.expanded === "true" && g.kids.every((k) => k.visible), `open group: ${JSON.stringify(g)}`);
      assert(g.label === String(worktrees.length) && g.name === `Hide its ${worktrees.length} worktrees` && g.title === g.name, `the open badge reads ${JSON.stringify([g.label, g.name, g.title])}`);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${source}-wt1`, { state: "visible", timeout: 8000 });
      g = await groupOf(source);
      assert(g.expanded === "true", "the open group did not survive the reload");
      await page.click(`#project-${source} [data-worktrees-toggle]`);
      await page.waitForSelector(`#project-${source}-wt1`, { state: "hidden", timeout: 4000 });
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${source} [data-worktrees-toggle]`, { state: "visible", timeout: 8000 });
      g = await groupOf(source);
      assert(g.expanded === "false" && g.kids.every((k) => !k.visible), `closed group: ${JSON.stringify(g)}`);
    });

    await run("worktree group: the filter finds a worktree inside a closed group", async () => {
      const f = page.locator("[data-project-filter]");
      await f.fill(`${source}-wt1`); await sleep(300);
      let g = await groupOf(source);
      const wt1 = g.kids.find((k) => k.name === `${source}-wt1`);
      assert(wt1 && wt1.visible, "the filtered worktree stays folded");
      assert(await page.isVisible(`#project-${source}-wt1 [data-project-worktree] a[href="/projects#project-${source}"]`), "the found worktree does not name its main");
      await f.fill(""); await sleep(300);
      g = await groupOf(source);
      assert(g.kids.every((k) => !k.visible), "clearing the filter did not fold the group again");
    });

    await run("worktree group: every sort keeps the worktrees right behind their main", async () => {
      for (const mode of ["active", "recent", "alpha"]) {
        await page.click("[data-project-sort-toggle]");
        await page.waitForSelector(`[data-project-sort-option="${mode}"]`, { state: "visible", timeout: 5000 });
        await page.click(`[data-project-sort-option="${mode}"]`); await sleep(300);
        const g = await groupOf(source);
        assert(contiguous(g), `${mode}: the worktrees left their main: ${JSON.stringify(g.kids)} after ${g.main}`);
        const order = await page.evaluate(() => ({
          board: [...document.querySelectorAll(".projects-card [data-project-name]")].map((el) => el.dataset.projectName),
          index: [...document.querySelectorAll("[data-project-index] [data-index-project]")].map((el) => el.dataset.indexProject),
        }));
        assert(JSON.stringify(order.index) === JSON.stringify(order.board), `${mode}: the index sorts unlike the board: ${order.index.join(",")} vs ${order.board.join(",")}`);
      }
    });

    await run("worktree group: a link onto a folded worktree opens its group", async () => {
      await page.goto(`${BASE}/projects#project-${source}-wt2`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${source}-wt2`, { state: "visible", timeout: 8000 });
      const g = await groupOf(source);
      assert(g.expanded === "true", "the group did not open for the link");
    });

    await run("worktree group: at 390px the badge stays on the row and a tap opens the group", async () => {
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await clearGroups(mp);
      await mp.reload({ waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      const toggle = mp.locator(`#project-${source} [data-worktrees-toggle]`);
      await toggle.waitFor({ state: "visible", timeout: 8000 });
      await toggle.scrollIntoViewIfNeeded();
      const fit = await mp.evaluate((p) => {
        const r = document.querySelector(`#project-${p} [data-worktrees-toggle]`).getBoundingClientRect();
        return {
          inside: r.left >= 0 && r.right <= window.innerWidth,
          overflow: document.documentElement.scrollWidth - window.innerWidth,
          folded: document.querySelector(`#project-${p}-wt1`).offsetParent === null,
        };
      }, source);
      assert(fit.inside && fit.overflow <= 0, `the badge leaves the viewport: ${JSON.stringify(fit)}`);
      assert(fit.folded, "the group stands open on the phone");
      await toggle.tap();
      await mp.waitForSelector(`#project-${source}-wt1`, { state: "visible", timeout: 4000 });
    });

    // A phone carries two filters over the projects at once: the board's own
    // field in the work head, and the list column's, which the sheet brings up.
    // They are two lists, so each remembers its own query, the board under
    // dc-project-filter and the sheet under dc-ctx-filter:projects, the key
    // shape the column's width and scroll already use. Neither writes the
    // other's memory: a query typed in the sheet that also moved the board's
    // field would hide cards nobody asked to hide, and the stored board filter
    // would stand in the sheet the next time it opens.
    await run("at 390px the sheet's filter and the board's filter keep their own memory", async () => {
      const mp = await mobilePage();
      const sheetField = "dc-ctx-sheet [data-ctx-filter]";
      const stored = (key) => mp.evaluate((k) => localStorage.getItem(k), key);
      const value = (sel) => mp.$eval(sel, (el) => el.value);
      const sheetRow = (name) => mp.$eval(`dc-ctx-sheet [data-index-project="${name}"]`, (el) => el.classList.contains("d-none"));
      const cardShown = (name) => mp.evaluate((n) => { const el = document.getElementById(`project-${n}`); return !!el && el.offsetParent !== null; }, name);
      const openSheet = async () => {
        await mp.click('.dc-tabbar button[data-ctx-area="projects"]');
        await mp.waitForSelector(`dc-ctx-sheet:not([hidden]) [data-index-project="${project}"]`, { state: "attached", timeout: 8000 });
        await sleep(300);
      };
      const closeSheet = async () => {
        await mp.click('.dc-tabbar button[data-ctx-area="projects"]');
        await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
      };
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      try {
        await mp.fill("[data-project-filter]", project);
        await sleep(300);
        assert(await stored("dc-project-filter") === project, `the board's filter is stored as ${JSON.stringify(await stored("dc-project-filter"))}`);

        await openSheet();
        assert(await value(sheetField) === "", `the board's filter stands in the sheet as '${await value(sheetField)}'`);
        assert(!(await sheetRow(source)), "the sheet hides a row the board's filter hides");

        await mp.fill(sheetField, source);
        await sleep(300);
        assert(await sheetRow(project), "the sheet's own filter does not hide a row");
        assert(await stored("dc-ctx-filter:projects") === source, `the sheet's filter is stored as ${JSON.stringify(await stored("dc-ctx-filter:projects"))}`);
        assert(await stored("dc-project-filter") === project, `the sheet wrote the board's memory: ${JSON.stringify(await stored("dc-project-filter"))}`);

        await closeSheet();
        assert(await value("[data-project-filter]") === project, `the sheet moved the board's field to '${await value("[data-project-filter]")}'`);
        assert(await cardShown(project) && !(await cardShown(source)), "the board no longer stands on its own filter");

        await mp.reload({ waitUntil: "domcontentloaded" });
        await L.dismissUpdate(mp);
        await mp.waitForSelector("[data-project-filter]", { state: "visible", timeout: 8000 });
        assert(await value("[data-project-filter]") === project, `the board forgot its filter: '${await value("[data-project-filter]")}'`);
        await openSheet();
        assert(await value(sheetField) === source, `the sheet forgot its filter: '${await value(sheetField)}'`);
        assert(await sheetRow(project), "the remembered sheet filter hides nothing on open");
      } finally {
        await mp.evaluate(() => { localStorage.removeItem("dc-ctx-filter:projects"); localStorage.removeItem("dc-project-filter"); });
        await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      }
    });

    // News in a folded worktree would vanish behind the badge, so the badge
    // wears the worktrees' dot while the group is closed: the same dot a row
    // wears, live over the one notification channel, server rendered on a
    // load, gone while the group is open because the rows then show theirs,
    // and away again live once the news is read. Work in a folded worktree
    // greens the badge's fork the same way, and the open group hands that
    // back to the rows' chips as well.
    await run("worktree group: news in a folded worktree lights the badge, live and on a load", async () => {
      await clearGroups(page);
      const wt = `${source}-wt1`;
      const badgeDot = `#project-${source} [data-worktrees-toggle] [data-notify-project-dot]`;
      const ownDot = `#project-${source} [data-project-meta] > span > [data-notify-project-dot]`;
      const rowDot = `#project-${wt} [data-notify-project-dot]`;
      const shown = (sel) => page.evaluate((s) => { const el = document.querySelector(s); return el ? el.offsetParent !== null : null; }, sel);
      const news = (sel) => page.evaluate((s) => { const el = document.querySelector(s); return el ? !el.classList.contains("d-none") : null; }, sel);
      const shellUrl = await L.createShell(page, wt);
      shellUrls.push(shellUrl);
      const shellId = new URL(shellUrl).pathname.split("/").pop();
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      // The command watcher attaches on a 3s reconcile; give it time before
      // the command starts, or the start mark fires unseen.
      await sleep(4000);
      await page.evaluate((href) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        return fetch(href + "/input", {
          method: "POST",
          headers: { "Content-Type": "application/json", "X-CSRF-Token": token },
          body: JSON.stringify({ items: [{ raw: "sleep 6\r" }] }),
        });
      }, new URL(shellUrl).pathname);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${source} [data-worktrees-toggle]`, { state: "visible", timeout: 8000 });
      assert((await news(badgeDot)) === false && (await shown(badgeDot)) === false, "the badge lights up before the command is through");
      // The page loaded while the command still ran, so this dot can only
      // have come through the live decoration.
      await page.waitForSelector(`${badgeDot}:not(.d-none)`, { state: "attached", timeout: 40000 });
      assert(await shown(badgeDot), "the badge's dot is not shown on the closed group");
      assert((await news(rowDot)) === true, "the worktree's own row does not carry the news");
      assert((await news(ownDot)) === false, "the main's own dot lit up for a worktree's news");
      // The badge reads fork, count, chevron, dot, and the fork is the running
      // chips' green (the shell's own chip icon is blue right now, its news
      // wins there), because that worktree is at work.
      const look = (p) => page.evaluate((p) => {
        const t = document.querySelector(`#project-${p} [data-worktrees-toggle]`);
        const probe = document.createElement("span");
        probe.style.color = "var(--tblr-green)";
        document.body.append(probe);
        const green = getComputedStyle(probe).color;
        probe.remove();
        const kids = [...t.children].map((el) => (el.matches("[data-notify-project-dot]") ? "dot" : el.className.replace(/.*(ti-[\w-]+).*/, "$1")));
        return { kids, active: t.hasAttribute("data-worktrees-active"), fork: getComputedStyle(t.querySelector(".ti-git-fork")).color, green, count: getComputedStyle(t).color };
      }, p);
      let l = await look(source);
      assert(l.kids.join(" ") === "ti-git-fork ti-chevron-right dot", `the badge is built as ${JSON.stringify(l.kids)}`);
      assert(l.active && l.green && l.fork === l.green, `the closed badge's fork is not the running green: ${JSON.stringify(l)}`);
      const html = await page.evaluate(() => fetch("/projects", { credentials: "same-origin" }).then((r) => r.text()));
      const row = html.indexOf(`id="project-${source}"`);
      const start = html.indexOf("data-worktrees-toggle", row);
      const badge = row >= 0 && start >= 0 ? html.slice(start, html.indexOf("</button>", start)) : "";
      assert(/status-blue dc-news-dot" data-notify-project-dot/.test(badge), `a load does not render the badge's dot: ${JSON.stringify(badge)}`);
      await page.click(`#project-${source} [data-worktrees-toggle]`);
      await page.waitForSelector(`#project-${wt}`, { state: "visible", timeout: 4000 });
      assert((await shown(badgeDot)) === false && (await news(badgeDot)) === true, "the open group's badge still wears the dot");
      assert(await shown(rowDot), "the open group's worktree row does not show its dot");
      l = await look(source);
      assert(l.active && l.fork !== l.green && l.fork === l.count, `the open badge's fork keeps the green: ${JSON.stringify(l)}`);
      await page.click(`#project-${source} [data-worktrees-toggle]`);
      await page.waitForSelector(`#project-${wt}`, { state: "hidden", timeout: 4000 });
      assert(await shown(badgeDot), "closing the group does not bring the badge's dot back");
      await page.evaluate((sid) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        return fetch("/notifications", { headers: { Accept: "application/json" } })
          .then((r) => r.json())
          .then((d) => {
            const own = (d.notifications || []).find((n) => n.targetId === sid && !n.read);
            return fetch("/notifications/read", {
              method: "POST",
              headers: { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": token },
              body: "id=" + encodeURIComponent(own.id),
            });
          });
      }, shellId);
      await page.waitForSelector(`${badgeDot}.d-none`, { state: "attached", timeout: 8000 });
      assert((await shown(badgeDot)) === false && (await news(rowDot)) === false, "the read news still lights a dot");
    });

    // Waiting on this page shows no line and no spinner: the chips are no
    // `.btn`, so they never wear the button spinner, which on a pill leaves an
    // empty shape with a spinner wherever the nearest positioned ancestor
    // happens to be. The chip only goes dead until the answer lands.
    await run("starting a shell from a chip shows no line, and the chip goes dead", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      // The create is held back, or the wait is over before it can be read.
      await page.route("**/shells/new", async (route) => {
        await new Promise((resolve) => setTimeout(resolve, 2500));
        await route.continue().catch(() => {});
      });
      let url = null;
      try {
        await page.click(`#project-${project} form[action="/shells/new"] button`);
        await sleep(700);
        const during = await page.evaluate((name) => {
          const card = document.querySelector(".projects-card");
          const button = document.querySelector(`#project-${name} form[action="/shells/new"] button`);
          return {
            bars: card.querySelectorAll(".dc-loading-bar").length,
            spinner: button?.classList.contains("btn-loading"),
            dead: button?.disabled,
          };
        }, project);
        assert(during.bars === 0, `the card shows a line: ${JSON.stringify(during)}`);
        assert(during.spinner === false, `the chip wears the button spinner: ${JSON.stringify(during)}`);
        assert(during.dead === true, "the chip stays clickable while it works");
        await page.waitForURL(/\/shells\/(?!new)[^/]+$/, { timeout: 20000 });
        url = page.url();
        shellUrls.push(url);
      } finally {
        await page.unroute("**/shells/new").catch(() => {});
      }
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1000);
      const after = await page.evaluate(() => document.querySelectorAll(".dc-loading-bar").length);
      assert(after === 0, `${after} lines left standing`);
      return url;
    });

    // The create form also stands in the app wide create dialog: the same GET
    // with modal=1 answers the form alone, and it posts to the same /projects.
    // The page stays a page, which every check above opens directly. The dialog
    // element upgrades lazily, and a click that beats it lands on the page,
    // which is the fallback and not what these checks are about.
    const dialogReady = async () => {
      assert((await L.waitUpgraded(page, ["dc-form-modal"], 8000)).length === 0, "dc-form-modal not upgraded");
    };

    await run("dialog: the create button opens the form over the projects page", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await dialogReady();
      await page.click('a[href="/projects/new"]');
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(700);
      const open = await page.evaluate(() => ({
        path: window.location.pathname,
        title: document.querySelector("[data-form-modal] .modal-title").textContent.trim(),
        action: document.querySelector("[data-form-modal] form").getAttribute("action"),
        focused: document.activeElement?.getAttribute("name") || "",
        wrapper: Boolean(document.querySelector("[data-form-modal] dc-project-new")),
      }));
      assert(open.path === "/projects", `the page moved to ${open.path}`);
      assert(open.title === "Create project", `dialog head reads ${open.title}`);
      assert(open.action.startsWith("/projects"), `the form posts to ${open.action}`);
      assert(open.focused === "create", `focus sits on ${open.focused || "nothing"}`);
      assert(open.wrapper, "the form came without its own element");
      return JSON.stringify(open);
    });

    // This form can more than the other two: the choice in its first select
    // reshapes it, and the shape comes from the server. In the dialog that is
    // the same GET swapped in place, so the worktree half with its branch
    // pickers stands inside the standing dialog.
    await run("dialog: the choice reshapes the form in place, worktree half included", async () => {
      await page.selectOption('[data-form-modal] select[name="create"]', `worktree:${source}`);
      await page.waitForSelector('[data-form-modal] [data-branch-picker="branch"]', { timeout: 10000 });
      await sleep(600);
      const shaped = await page.evaluate(() => ({
        path: window.location.pathname,
        open: document.querySelector("[data-form-modal]").classList.contains("show"),
        source: document.querySelector('[data-form-modal] select[name="create"]').value,
        mode: Boolean(document.querySelector('[data-form-modal] select[name="branch_mode"]')),
        name: document.querySelector('[data-form-modal] input[name="project_name"]').value,
        dialogs: document.querySelectorAll("[data-form-modal] form").length,
      }));
      assert(shaped.open && shaped.path === "/projects", `the reshape left the dialog: ${JSON.stringify(shaped)}`);
      assert(shaped.source === `worktree:${source}`, `the choice did not stick: ${shaped.source}`);
      assert(shaped.mode, "the branch mode select is missing, the worktree half did not arrive");
      assert(shaped.dialogs === 1, `the dialog holds ${shaped.dialogs} forms`);
      assert(shaped.name.startsWith(source), `the name suggestion is gone: ${shaped.name}`);
      return JSON.stringify(shaped);
    });

    await run("dialog: a refused create shows the message and keeps the values", async () => {
      await page.selectOption('[data-form-modal] select[name="create"]', "");
      await page.waitForFunction(() => !document.querySelector('[data-form-modal] select[name="branch_mode"]'), null, { timeout: 8000 });
      await sleep(400);
      // A name the server has to refuse: an existing directory with something in
      // it. An empty one is adopted on purpose, so the scratch project would be
      // created a second time instead of refused.
      await page.fill('[data-form-modal] input[name="project_name"]', source);
      await page.click('[data-form-modal] button[type="submit"]');
      await page.waitForSelector("[data-form-modal] [data-form-modal-error]", { timeout: 10000 });
      const state = await page.evaluate(() => ({
        path: window.location.pathname,
        open: document.querySelector("[data-form-modal]").classList.contains("show"),
        error: document.querySelector("[data-form-modal-error]").textContent.trim(),
        name: document.querySelector('[data-form-modal] input[name="project_name"]').value,
      }));
      assert(state.path === "/projects" && state.open, `thrown out of the dialog: ${JSON.stringify(state)}`);
      assert(state.error.length > 0, "no message in the dialog");
      assert(state.name === source, `the typed name is gone: ${state.name}`);
      return state.error;
    });

    await run("dialog: a create lands on the projects page with its row highlighted and no flash", async () => {
      const name = `zzdlg-${tag.slice(-6)}`;
      await page.fill('[data-form-modal] input[name="project_name"]', name);
      await page.click('[data-form-modal] button[type="submit"]');
      await page.waitForFunction((n) => document.getElementById(`project-${n}`)?.classList.contains("dc-flash"), name, { timeout: 20000, polling: "raf" });
      await page.waitForFunction(() => !document.querySelector("[data-form-modal] form"), null, { timeout: 8000 });
      const landed = await page.evaluate((n) => ({
        url: window.location.href,
        alerts: [...document.querySelectorAll(".alert")].filter((a) => a.getClientRects().length > 0).length,
        backdrops: document.querySelectorAll(".modal-backdrop").length,
        locked: document.body.classList.contains("modal-open"),
      }), name);
      await L.deleteProject(page, name).catch(() => {});
      assert(landed.url.endsWith(`#project-${name}`), `the landing does not name the new row: ${landed.url}`);
      assert(landed.alerts === 0, `a flash came with the create: ${JSON.stringify(landed)}`);
      assert(landed.backdrops === 0 && !landed.locked, `the dialog stayed behind: ${JSON.stringify(landed)}`);
      return JSON.stringify(landed);
    });

    // A dialog can open over the dialog: the git passphrase question above all,
    // which the resync inside the create form can raise at any moment. Bootstrap
    // holds the focus inside an open modal, so a popup that hangs elsewhere in
    // the document cannot be typed into; @dc/dialog opens every popup inside the
    // modal that stands, which is what this holds on to. Nothing real is
    // contacted: core.sshCommand of this one repository points at a line that
    // only asks what a passphrased key asks, the same stand-in editor-git.js
    // uses, and the answer goes nowhere.
    // Both widths: a trapped focus is worse on a phone, where there is no way
    // to tab out of it.
    const askFromDialog = async (target) => {
      await target.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(target);
      assert((await L.waitUpgraded(target, ["dc-form-modal"], 8000)).length === 0, "dc-form-modal not upgraded");
      // The create button lives in the list column, which a phone shows as a
      // sheet on demand.
      const phone = await target.locator(".dc-tabbar").isVisible();
      if (phone) {
        await target.click('.dc-tabbar button[data-ctx-area="projects"]');
        await target.waitForSelector("dc-ctx-sheet:not([hidden]) a[href='/projects/new']", { timeout: 8000 });
      }
      await target.click(`${phone ? "dc-ctx-sheet " : ""}a[href="/projects/new"]:visible`);
      await target.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(600);
      await target.selectOption('[data-form-modal] select[name="create"]', `worktree:${asker}`);
      // A branch nobody has checked out, so the form opens on the existing half
      // with its picker and the resync row in it.
      await target.waitForSelector('[data-form-modal] [data-branch-picker="branch"]', { state: "visible", timeout: 10000 });
      await sleep(400);
      await target.click("[data-form-modal] #branch");
      await target.waitForSelector('[data-form-modal] [data-branch-menu].show [data-branch-resync]', { timeout: 8000 });
      await target.click("[data-form-modal] [data-branch-resync]");
      await target.waitForSelector(".swal2-popup input.swal2-input", { state: "visible", timeout: 30000 });
      await sleep(400);
      let typed = "";
      try {
        const where = await target.evaluate(() => ({
          inModal: Boolean(document.querySelector("[data-form-modal]")?.contains(document.querySelector(".swal2-container"))),
          question: document.querySelector(".swal2-html-container")?.textContent || "",
          masked: document.querySelector(".swal2-input")?.getAttribute("type") === "password",
          active: document.activeElement?.className || "",
        }));
        assert(where.inModal, "the question hangs outside the dialog, where the focus trap cannot let it be typed into");
        assert(/Enter passphrase for key/.test(where.question), `the question does not carry ssh's line: ${where.question}`);
        assert(where.masked, "the passphrase field is not masked");
        assert(where.active.includes("swal2-input"), `the question did not take the focus: ${where.active}`);
        await target.click(".swal2-input");
        await target.keyboard.type("opensesame");
        typed = await target.inputValue(".swal2-input");
        assert(typed === "opensesame", `the field took ${JSON.stringify(typed)}`);
      } finally {
        // A question left standing would hold the repository for every check
        // after this one.
        await target.click(".swal2-cancel").catch(() => {});
        await target.waitForSelector(".swal2-container", { state: "detached", timeout: 8000 }).catch(() => {});
      }
      await sleep(500);
      const back = await target.evaluate(() => ({
        open: document.querySelector("[data-form-modal]")?.classList.contains("show"),
        inModal: Boolean(document.querySelector("[data-form-modal]")?.contains(document.activeElement)),
      }));
      assert(back.open, "the create dialog went down with the question");
      assert(back.inModal, "the focus did not come back into the dialog");
      await target.keyboard.press("Escape").catch(() => {});
      await target.waitForFunction(() => !document.querySelector("[data-form-modal] form"), null, { timeout: 8000 }).catch(() => {});
      return typed;
    };

    await run("dialog: the git question opens inside it, takes the typing, and hands the focus back", async () => {
      await L.createProject(page, asker);
      const askPath = await L.projectPath(page, asker);
      await seedRepo(askPath, ["zz-free"]);
      await git(askPath, ["config", "core.sshCommand",
        `sh -c 'case "$1" in -G) exit 0;; esac; "$SSH_ASKPASS" "Enter passphrase for key /zz/fake_ed25519:" >/dev/null 2>&1; exit 255' --`]);
      await git(askPath, ["remote", "add", "origin", "ssh://zz-fake.invalid/repo.git"]);
      const typed = await askFromDialog(page);
      return `typed ${typed}, the dialog kept standing`;
    });

    await run("dialog: the git question is typeable at 390 too", async () => {
      const typed = await askFromDialog(await mobilePage());
      return `typed ${typed} on the phone`;
    });

    // The git entries of a row's options menu. They come out of the same cheap
    // facts the branch chip does, so a plain directory has none and a worktree
    // row has no worktree entry; every destination is rendered onto a hidden
    // holder, the fetch is the one thing that runs here and answers as a toast.
    const GIT = ["New worktree", "Fetch", "Commit changes", "Compare", "Forge"];
    const holder = (name) => `#project-${name} [data-git-holder]`;
    const dots = (name) => `#project-${name} [data-project-menu]`;
    const settled = (name) => page.waitForSelector(`${holder(name)}:not([aria-busy])`, { state: "attached", timeout: 4000 });
    const gitMenu = async (name, label) => {
      await page.click(dots(name));
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      if (label) await page.click(`.dc-context-menu .dropdown-item:has-text("${label}")`);
    };
    const menuLabels = () => page.$$eval(".dc-context-menu .dropdown-item", (els) => els.map((e) => e.textContent.trim()));
    const gitLabels = async () => (await menuLabels()).filter((l) => GIT.includes(l));
    const closeMenu = async () => {
      await page.keyboard.press("Escape");
      await page.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
      // The window that makes a second click on a toggle close its menu
      // instead of reopening it.
      await sleep(400);
    };

    await run("git menu: on a repository row, not on a plain directory, no worktree entry on a worktree", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(holder(source), { state: "attached", timeout: 8000 });
      assert((await page.locator(`#project-${source} .btn-list .ti-brand-git`).count()) === 0, "the card still carries a git button");
      await openGroup(source);
      assert((await page.locator(holder(project)).count()) === 0, "a plain directory carries git facts");
      await gitMenu(project);
      assert((await gitLabels()).length === 0, "a plain directory's menu carries git entries");
      await closeMenu();
      await gitMenu(source);
      const labels = await gitLabels();
      assert(
        JSON.stringify(labels) === JSON.stringify(["New worktree", "Fetch", "Commit changes", "Compare", "Forge"]),
        `the main repository's menu reads ${JSON.stringify(labels)}`,
      );
      await closeMenu();
      await gitMenu(`${source}-wt1`);
      const worktree = await gitLabels();
      assert(
        JSON.stringify(worktree) === JSON.stringify(["Fetch", "Commit changes", "Compare", "Forge"]),
        `the worktree's menu reads ${JSON.stringify(worktree)}`,
      );
      await closeMenu();
      // The row's own facts stand untouched beside the menu: the branch chip
      // and the worktree's link to its main.
      assert(await page.isVisible(`#project-${source} .ti-git-branch`), "the branch chip is gone");
      assert(await page.isVisible(`#project-${source}-wt1 [data-project-worktree] a[href="/projects#project-${source}"]`), "the worktree's link to its main is gone");
    });

    await run("git menu: the worktree entry opens the create form with this project as the source", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(holder(source), { state: "attached", timeout: 8000 });
      await gitMenu(source, "New worktree");
      // The entry opens the create dialog over the list, with the row's project
      // as the source, so the whole worktree half stands prefilled in it.
      await page.waitForSelector("[data-form-modal].show form", { timeout: 10000 });
      await page.waitForSelector('[data-form-modal] #create', { state: "attached", timeout: 8000 });
      const picked = await page.evaluate(() => document.querySelector("[data-form-modal] #create").value);
      assert(picked === `worktree:${source}`, `the source is not preselected: ${picked}`);
      assert(page.url().endsWith("/projects"), `the page moved to ${page.url()}`);
      await page.waitForSelector('[data-form-modal] [data-branch-picker="branch"]', { state: "attached", timeout: 8000 });
      assert(await page.isVisible('[data-form-modal] input[name="project_name"]'), "the name field is missing, the form did not open on the worktree half");
      await sleep(600);
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => !document.querySelector("[data-form-modal] form"), null, { timeout: 8000 });
    });

    await run("git menu: fetch toasts the answer with the branch's distance to its upstream, the list stands", async () => {
      await git(sourcePath, ["branch", "--set-upstream-to=origin/master", "master"]);
      const gap = async (range) => Number((await git(sourcePath, ["rev-list", "--count", range])).trim());
      const ahead = await gap("origin/master..master");
      const behind = await gap("master..origin/master");
      const commits = (n) => (n === 1 ? "1 commit" : `${n} commits`);
      let distance;
      if (!ahead && !behind) distance = '"master" is up to date with "origin/master".';
      else if (!behind) distance = `"master" is ${commits(ahead)} ahead of "origin/master".`;
      else if (!ahead) distance = `"master" is ${commits(behind)} behind "origin/master".`;
      else distance = `"master" has diverged from "origin/master": ${commits(ahead)} ahead, ${commits(behind)} behind.`;

      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(holder(source), { state: "attached", timeout: 8000 });
      const before = page.url();
      // The row is held across the fetch: a toast reports, the list is never
      // re-rendered, so the node must still be the one on the page afterwards.
      const row = await page.$(`#project-${source}`);
      await page.route("**/fetch", async (route) => { await sleep(2500); await route.continue().catch(() => {}); });
      let fetches = 0;
      const count = (request) => { if (request.url().endsWith("/fetch")) fetches++; };
      page.on("request", count);
      try {
        await gitMenu(source, "Fetch");
        // The dots pulse while the fetch runs, the menu stays usable and a
        // second Fetch is refused.
        await page.waitForSelector(`${holder(source)}[aria-busy="true"]`, { state: "attached", timeout: 4000 });
        await page.waitForSelector(`${dots(source)}:not([disabled]) > .ti-dots.dc-git-working`, { timeout: 4000 });
        // Past the window in which a press on a just closed menu stays closed.
        await sleep(500);
        await gitMenu(source, "Fetch");
        await page.waitForSelector('.dc-toast:has-text("Fetched")', { state: "visible", timeout: 30000 });
      } finally {
        await page.unroute("**/fetch");
        page.off("request", count);
      }
      assert(fetches === 1, `${fetches} fetches ran`);
      const text = (await page.textContent('.dc-toast:has-text("Fetched")')).replace(/\s+/g, " ").trim();
      assert(text === `Fetched "${source}". ${distance}`, `the toast reads "${text}", want "Fetched "${source}". ${distance}"`);
      assert(page.url() === before, `the fetch navigated away: ${page.url()}`);
      assert(await row.evaluate((el) => el.isConnected), "the row was re-rendered for a toast");
      assert((await page.locator(`#project-${source} .alert`).count()) === 0, "a flash stands on the row beside the toast");
      // The dots are quiet again.
      await settled(source);
      assert((await page.locator(`#project-${source} .dc-git-working`).count()) === 0, "the icon keeps pulsing after the answer");
    });

    await run("git menu: a repository without a remote says so, a failing remote answers in git's words", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(holder(solo), { state: "attached", timeout: 8000 });
      await gitMenu(solo, "Fetch");
      await page.waitForSelector('.dc-toast:has-text("Nothing to fetch")', { state: "visible", timeout: 20000 });
      const none = (await page.textContent('.dc-toast:has-text("Nothing to fetch")')).replace(/\s+/g, " ").trim();
      assert(none === `Nothing to fetch, "${solo}" has no remote.`, `a repository without a remote reads "${none}"`);

      await git(sourcePath, ["remote", "set-url", "origin", "/nonexistent/repository.git"]);
      try {
        await sleep(400);
        await gitMenu(source, "Fetch");
        await page.waitForSelector('.dc-toast:has-text("nonexistent")', { state: "visible", timeout: 30000 });
        await settled(source);
        assert((await page.locator(`#project-${source} .dc-git-working`).count()) === 0, "the icon keeps pulsing after a refusal");
        assert((await page.locator(`#project-${source} .alert`).count()) === 0, "a refused fetch put a flash on the row");
      } finally {
        await git(sourcePath, ["remote", "set-url", "origin", remotePath]);
      }
    });

    await run("git menu: the two editor entries open the editor on the commit view and on the revision compare", async () => {
      const shown = (sel) => page.evaluate((s) => {
        const el = document.querySelector(s);
        return !!el && el.offsetParent !== null && el.getBoundingClientRect().height > 0;
      }, sel);
      for (const [label, view, panel] of [
        ["Commit changes", "commit", "[data-editor-commit]"],
        ["Compare", "compare", "[data-editor-revdiff]"],
      ]) {
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector(holder(source), { state: "attached", timeout: 8000 });
        await gitMenu(source, label);
        await page.waitForURL(new RegExp(`/projects/${source}/editor\\?.*view=${view}`), { timeout: 10000 });
        await L.dismissUpdate(page);
        await page.waitForSelector(`dc-editor[data-editor-view="${view}"][data-git-repo="1"]`, { state: "attached", timeout: 20000 });
        await page.waitForFunction((s) => {
          const el = document.querySelector(s);
          return !!el && el.offsetParent !== null;
        }, panel, { timeout: 10000 });
        assert(!(await shown("[data-editor-tree]")), `${label}: the file tree still stands beside the ${view} view`);
        const other = view === "commit" ? "[data-editor-revdiff]" : "[data-editor-commit]";
        assert(!(await shown(other)), `${label}: the other view is open as well`);
      }
    });

    await run("git menu: at 390px the open menu stands inside the viewport with every entry", async () => {
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      const button = mp.locator(dots(source));
      await button.waitFor({ state: "visible", timeout: 8000 });
      await button.scrollIntoViewIfNeeded();
      await button.click();
      await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      const fit = await mp.evaluate(() => {
        const menu = document.querySelector(".dc-context-menu").getBoundingClientRect();
        const rows = [...document.querySelectorAll(".dc-context-menu .dropdown-item")].map((row) => {
          const r = row.getBoundingClientRect();
          return { label: row.textContent.trim(), inside: r.left >= 0 && r.right <= window.innerWidth && r.top >= 0 && r.bottom <= window.innerHeight && r.height > 0 };
        });
        return {
          width: window.innerWidth,
          menu: { left: menu.left, right: menu.right, top: menu.top, bottom: menu.bottom },
          inside: menu.left >= 0 && menu.right <= window.innerWidth && menu.top >= 0 && menu.bottom <= window.innerHeight,
          rows,
          overflow: document.documentElement.scrollWidth - window.innerWidth,
        };
      });
      assert(fit.width === 390, `the mobile page is ${fit.width} wide`);
      assert(fit.inside, `the menu leaves the viewport: ${JSON.stringify(fit.menu)}`);
      assert(GIT.every((l) => fit.rows.some((r) => r.label === l)) && fit.rows.every((r) => r.inside), `an entry is cut off: ${JSON.stringify(fit.rows)}`);
      assert(fit.overflow <= 0, `the row sprang the page by ${fit.overflow}px`);
      await mp.keyboard.press("Escape");
      await mp.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
    });

    // The index rows: the list column beside the board and the phone's sheet
    // carry the project's menu behind the three dots at the row's end, on a
    // right click on the desktop and on a touch long press. The entries are
    // the board's, built out of the attributes the board's git holder and
    // compose button carry, and the delete asks the board's question with the
    // board's note. The column is swapped whole on every terminals event, so
    // the wiring has to be the row's own render: the menu is opened once, a
    // shell is started from within the page, and the fresh rows open it again.
    const indexRow = (name) => `.dc-app > .dc-ctx [data-index-project="${name}"]`;
    const indexMenu = async (name, label) => {
      await page.click(indexRow(name), { button: "right" });
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      if (label) await page.click(`.dc-context-menu .dropdown-item:has-text("${label}")`);
    };
    const sheetRow = (name) => `dc-ctx-sheet:not([hidden]) [data-index-project="${name}"]`;
    const openSheet = async (mp) => {
      await mp.click('.dc-tabbar button[data-ctx-area="projects"]');
      await mp.waitForSelector(sheetRow(project), { state: "visible", timeout: 8000 });
      await sleep(300);
    };
    const sheetMenu = async (mp, name) => {
      await mp.click(`${sheetRow(name)} [data-index-menu]`);
      await mp.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
    };
    const sheetMenuClose = async (mp) => {
      await mp.keyboard.press("Escape");
      await mp.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
      await sleep(400);
    };

    await run("index row menu: a right click on the column's row lists the project's actions in order", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(indexRow(source), { state: "visible", timeout: 8000 });
      await indexMenu(source);
      const main = await menuLabels();
      assert(
        JSON.stringify(main) === JSON.stringify(["Open project", "Open editor", "New coder", "New shell", "Edit tags", "Share", "New worktree", "Fetch", "Commit changes", "Compare", "Forge", "Delete project"]),
        `the main repository's row menu reads ${JSON.stringify(main)}`,
      );
      const hrefs = await page.$$eval(".dc-context-menu a.dropdown-item", (els) => els.map((e) => e.getAttribute("href")));
      assert(hrefs.includes(`/projects#project-${source}`), `Open project leads elsewhere: ${hrefs.join(", ")}`);
      assert(hrefs.includes(`/projects/${source}/editor`), `Open editor leads elsewhere: ${hrefs.join(", ")}`);
      assert(hrefs.includes(`/coders/new?project=${source}&return=%2Fprojects`), `New coder leads elsewhere: ${hrefs.join(", ")}`);
      // A shell needs nothing asked, so its entry acts instead of leading to
      // the form.
      assert((await page.locator('.dc-context-menu button.dropdown-item:has-text("New shell")').count()) === 1, "New shell is a link, not an action");
      assert(hrefs.includes(`/projects/new?create=worktree%3A${source}`) && hrefs.includes(`/projects/${source}/tags`) && hrefs.includes(`/settings/sharing?project=${source}`), `New worktree, Edit tags or Share leads elsewhere: ${hrefs.join(", ")}`);
      assert((await page.locator('.dc-context-menu .dropdown-item.text-danger:has-text("Delete project")').count()) === 1, "Delete project is not the danger entry");
      await closeMenu();
      await indexMenu(`${source}-wt1`);
      const worktree = await menuLabels();
      assert(
        JSON.stringify(worktree) === JSON.stringify(["Open project", "Open editor", "New coder", "New shell", "Share", "Fetch", "Commit changes", "Compare", "Forge", "Delete project"]),
        `the worktree's row menu reads ${JSON.stringify(worktree)}`,
      );
      await closeMenu();
      await indexMenu(project);
      const plain = await menuLabels();
      assert(JSON.stringify(plain) === JSON.stringify(["Open project", "Open editor", "New coder", "New shell", "Edit tags", "Share", "Delete project"]), `a plain directory's row menu reads ${JSON.stringify(plain)}`);
      await page.click('.dc-context-menu .dropdown-item:has-text("Edit tags")');
      await page.waitForSelector(`[data-form-modal].show form[action="/projects/${project}/tags?modal=1"] dc-tag-editor [data-tag-input]`, { state: "visible", timeout: 8000 });
      await page.keyboard.press("Escape");
    });

    await run("index row menu: New shell starts a shell in the project at once and lands on it", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(indexRow(project), { state: "visible", timeout: 8000 });
      await indexMenu(project, "New shell");
      await page.waitForURL(/\/shells\/(?!new)[^/]+$/, { timeout: 15000 });
      shellUrls.push(page.url());
      await page.waitForSelector(".dc-context-menu", { state: "detached", timeout: 4000 });
      assert((await page.locator("[data-form-modal].show").count()) === 0, "the create dialog opened for a shell");
    });

    await run("index row menu: the three dots open it in the sheet at 390px and the sheet stays", async () => {
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await openSheet(mp);
      const box = await mp.locator(`${sheetRow(project)} [data-index-menu]`).boundingBox();
      assert(box && box.x >= 0 && box.x + box.width <= 390, `the dots stand outside the sheet: ${JSON.stringify(box)}`);
      // The hold must reach the menu, not iOS's link preview: the callout is
      // off on the row. Neither headless engine knows the iOS property and
      // both answer "" for it, so only WebKit on a device reads "none" here.
      const hold = await mp.$eval(sheetRow(project), (el) => {
        const style = getComputedStyle(el);
        return { callout: style.getPropertyValue("-webkit-touch-callout"), select: style.getPropertyValue("user-select") || style.getPropertyValue("-webkit-user-select") };
      });
      assert(hold.callout === "none" || hold.callout === "", `the row keeps the iOS callout: ${hold.callout}`);
      assert(hold.select === "none", `the row's text is selectable on a hold: ${hold.select}`);
      await sheetMenu(mp, project);
      assert((await mp.locator("dc-ctx-sheet:not([hidden])").count()) === 1, "the dots closed the sheet");
      assert(mp.url().endsWith("/projects"), `the dots followed the row's link: ${mp.url()}`);
      const labels = (await mp.locator(".dc-context-menu .dropdown-item").allTextContents()).map((t) => t.trim());
      assert(
        JSON.stringify(labels) === JSON.stringify(["Open project", "Open editor", "New coder", "New shell", "Edit tags", "Share", "Delete project"]),
        `the sheet's row menu reads ${JSON.stringify(labels)}`,
      );
      const fit = await mp.evaluate(() => {
        const r = document.querySelector(".dc-context-menu").getBoundingClientRect();
        return r.left >= 0 && r.right <= window.innerWidth && r.top >= 0 && r.bottom <= window.innerHeight;
      });
      assert(fit, "the menu leaves the viewport");
      await sheetMenuClose(mp);
    });

    await run("index row menu: stands through the re-render a started shell brings, and opens again on the fresh rows", async () => {
      const path = await L.projectPath(page, project);
      const mp = await mobilePage();
      await mp.waitForSelector(sheetRow(project), { state: "visible", timeout: 8000 });
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(indexRow(project), { state: "visible", timeout: 8000 });
      await sheetMenu(mp, project);
      await sheetMenuClose(mp);
      await mp.$eval(sheetRow(project), (el) => { el.dataset.probe = "stands"; });
      await page.$eval(indexRow(project), (el) => { el.dataset.probe = "stands"; });
      // The column's menu is open while the list is swapped under it: it has
      // to stand, an event is no reason to lose what somebody is looking at.
      await indexMenu(project);
      // The shell starts from within the phone's page, so neither page moves
      // and the terminals event is what redraws both lists.
      const shellUrl = await mp.evaluate(async (p) => {
        const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
        const r = await fetch("/shells/new", {
          method: "POST",
          headers: { "X-CSRF-Token": token, "Content-Type": "application/x-www-form-urlencoded" },
          body: new URLSearchParams({ project: p }).toString(),
        });
        return r.ok ? r.url : `${r.status}`;
      }, path);
      assert(/\/shells\/[^/]+$/.test(shellUrl), `the shell did not start: ${shellUrl}`);
      shellUrls.push(shellUrl);
      await mp.waitForSelector(`${sheetRow(project)}:not([data-probe])`, { state: "attached", timeout: 10000 });
      await page.waitForSelector(`${indexRow(project)}:not([data-probe])`, { state: "attached", timeout: 10000 });
      await sleep(300);
      assert((await page.locator(".dc-context-menu").count()) === 1, "the re-render closed the open menu");
      await closeMenu();
      await sheetMenu(mp, project);
      assert((await mp.locator(".dc-context-menu .dropdown-item").count()) === 7, "the fresh sheet row opens a different menu");
      await sheetMenuClose(mp);
      await indexMenu(project);
      assert((await menuLabels()).length === 7, "the fresh column row opens a different menu");
      await closeMenu();
    });

    await run("index row menu: Delete project asks with the board's note, toasts, and takes the row off the board, the column and the sheet without a reload", async () => {
      const throwaway = `zzidx-${tag}`;
      await L.createProject(page, throwaway);
      await page.waitForSelector(indexRow(throwaway), { state: "visible", timeout: 8000 });
      // The note is the board's: a main repository names the worktree
      // projects that go with it.
      await indexMenu(source, "Delete project");
      await page.waitForSelector(".swal2-container", { state: "visible", timeout: 5000 });
      const title = (await page.textContent(".dc-ask-title")).trim();
      assert(title === `Delete project "${source}"?`, `the confirm asks ${title}`);
      const note = (await page.textContent(".swal2-html-container")).replace(/\s+/g, " ").trim();
      assert(note.includes(`"${source}-wt1"`), `the note does not name the worktree: ${note}`);
      await page.click(".swal2-cancel");
      await page.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 });
      await sleep(400);
      assert((await page.locator(`#project-${source}`).count()) === 1, "cancel deleted the repository");
      const before = page.url();
      await page.evaluate(() => { document.querySelector("dc-project-list").dataset.probe = "stands"; });
      await indexMenu(throwaway, "Delete project");
      await confirmSwal(page);
      await page.waitForSelector(`.dc-toast:has-text('Project "${throwaway}" deleted.')`, { state: "visible", timeout: 8000 });
      await page.waitForSelector(`#project-${throwaway}`, { state: "detached", timeout: 10000 });
      await page.waitForSelector(indexRow(throwaway), { state: "detached", timeout: 10000 });
      assert(page.url() === before, `the deletion moved the page to ${page.url()}`);
      assert(await page.evaluate(() => document.querySelector("dc-project-list").dataset.probe) === "stands", "the page reloaded");
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await openSheet(mp);
      assert((await mp.locator(`dc-ctx-sheet [data-index-project="${throwaway}"]`).count()) === 0, "the sheet still lists the deleted project");
      await mp.click('.dc-tabbar button[data-ctx-area="projects"]');
      await mp.waitForSelector("dc-ctx-sheet[hidden]", { state: "attached", timeout: 4000 });
    });

    await run("the list column remembers its width and its scroll position per area", async () => {
      const filler = [];
      for (let i = 0; i < 8; i += 1) { const name = `zzfill-${tag.slice(-4)}-${i}`; await L.createProject(page, name); filler.push(name); }
      try {
        await page.setViewportSize({ width: 1440, height: 360 });
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector("[data-ctx-resize]", { state: "attached", timeout: 8000 });
        const width = () => page.evaluate(() => Math.round(document.querySelector(".dc-app > .dc-ctx").getBoundingClientRect().width));
        const before = await width();
        const handle = await page.locator("[data-ctx-resize]").boundingBox();
        await page.mouse.move(handle.x + handle.width / 2, handle.y + 150);
        await page.mouse.down();
        await page.mouse.move(handle.x + handle.width / 2 + 120, handle.y + 150, { steps: 6 });
        await page.mouse.up();
        const wider = await width();
        assert(wider >= before + 100, `the drag did not widen the column: ${before} -> ${wider}`);
        assert(await page.evaluate(() => localStorage.getItem("dc-ctx-width:projects")) === String(wider), "the width is not stored per area");
        const scrolled = await page.evaluate(() => { const b = document.querySelector(".dc-app > .dc-ctx .dc-ctx-body"); b.scrollTop = 80; return b.scrollTop; });
        assert(scrolled === 80, `the list column does not scroll in a short window (${scrolled})`);
        await sleep(400);
        await page.goto(`${BASE}/settings/terminals`, { waitUntil: "domcontentloaded" });
        await sleep(300);
        assert((await width()) === before, "the settings column took the projects width");
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector("[data-ctx-resize]", { state: "attached", timeout: 8000 });
        await sleep(300);
        assert((await width()) === wider, `the width did not come back: ${await width()}`);
        const restored = await page.evaluate(() => document.querySelector(".dc-app > .dc-ctx .dc-ctx-body").scrollTop);
        assert(Math.abs(restored - scrolled) <= 2, `the scroll position did not come back: ${restored} vs ${scrolled}`);
        await page.dblclick("[data-ctx-resize]");
        assert((await width()) === before, "a double click did not put the default width back");
      } finally {
        await page.evaluate(() => { localStorage.removeItem("dc-ctx-width:projects"); localStorage.removeItem("dc-ctx-scroll:projects"); });
        await page.setViewportSize({ width: 1440, height: 900 });
        for (const name of filler) await L.deleteProject(page, name).catch(() => {});
      }
    });

    await require("./projects-tags").tagChecks({ page, run, mobilePage, project, source, tag });
    await require("./projects-forget").forgetChecks({ page, run, project, source, tag });

    await run("words typed into the board's filter while the page still loads stand once it did, over the remembered ones", () => require("./filter-early").typedEarly({ ctx: page.context(), bag, path: "/projects", tag: "dc-project-list", module: "project-list", key: "dc-project-filter", field: "[data-project-filter]", row: "[data-project-name]" }));

    await run("a choice made while the create form still loads stays and reshapes the form", () => require("./pick-early").pickedEarly({ page, path: "/projects/new", modules: ["project-select", "project-new"], select: "#create", option: "An existing repository", then: () => page.waitForSelector("#clone_url", { timeout: 8000 }).then(() => {}) }));

    await run("delete project from the card's options menu shows a toast and removes the card without a redirect", async () => {
      for (const u of shellUrls.splice(0)) await L.deleteShell(page, u).catch(() => {});
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await L.askCardDelete(page, project);
      await confirmSwal(page);
      await page.waitForSelector('.dc-toast:has-text("Project")', { state: "visible", timeout: 8000 });
      await page.waitForSelector(`#project-${project}`, { state: "detached", timeout: 10000 });
      assert(page.url().endsWith("/projects"), `project deletion redirected: ${page.url()}`);
    });
  } finally {
    for (const u of shellUrls) await L.deleteShell(page, u).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
    // The worktrees go before the repository they belong to: deleting the
    // source takes them with it, and a runner must leave nothing either way.
    for (const name of worktrees) await L.deleteProject(page, name).catch(() => {});
    for (const name of [source, remote, solo, asker, `zzidx-${tag}`]) await L.deleteProject(page, name).catch(() => {});
    await require("./projects-tags").removeRunTags(page, tag).catch((e) => console.log(`tags left behind: ${e.message}`));
  }
});
