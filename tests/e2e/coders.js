const L = require("./lib");
const { assert, sleep, submitBtn, confirmSwal, modalShown, BASE } = L;

// Sessions: the provider agent runtime, plus resumable sessions and session files.
// Custom elements terminal-attach, terminal-input, terminal-scroll-zone,
// terminal-direction-pad, coder-file-upload, terminal-setting-select,
// dc-project-select. The
// shared terminal interaction is in terminal.js. Routes:
// GET/POST /coders/new (the create dialog asks for the same GET with modal=1 and
// posts to the same path, dc-form-modal), GET /sessions/:id, POST /sessions/:id/{stop,input,resize},
// GET .../stream, .../files (+POST upload, /download, /delete), POST /coders/:id/{resume,delete}.
// Creates a real provider session and stops it; safe because it is our own throwaway.

L.runFeature("SESSIONS", async ({ page, run, mobilePage }) => {
  const tag = `sess-${Date.now().toString(36)}`;
  const project = `zztc-${tag}`;
  const agentId = `tcagent-${tag.slice(-5)}`;
  let sessionUrl = null;
  try {
    await L.createProject(page, project);
    // an agent so we can assert it populates the session agent select
    await page.goto(`${BASE}/agents/new`, { waitUntil: "domcontentloaded" });
    await page.fill('input[name="agent_id"]', agentId); await page.fill('input[name="agent_description"]', "test"); await page.fill('textarea[name="agent_instructions"]', "test");
    await Promise.all([page.waitForURL(/\/agents(\?coder=\w+)?$/, { timeout: 10000 }), submitBtn(page, 'input[name="agent_id"]').click()]);

    await run("new session form renders fields + agent select is populated", async () => {
      await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const has = await page.evaluate(() => ({ name: !!document.querySelector('input[name="name"]'), project: !!document.querySelector('select[name="project"]'), agent: !!document.querySelector('select[name="agent"]'), approval: !!document.querySelector('input[name="automatic_approval"]') }));
      assert(Object.values(has).every(Boolean), `missing fields: ${JSON.stringify(has)}`);
      const agentOption = await page.evaluate((id) => [...document.querySelectorAll('select[name="agent"] option')].some((o) => o.value === id || o.textContent.includes(id)), agentId);
      assert(agentOption, "created agent not in the agent select");
    });

    // The name is optional. The form asks for none, and a coder started
    // without one runs under the label the cockpit falls back to until there
    // is a prompt to name it after.
    await run("a coder starts without a name", async () => {
      await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      const field = await page.evaluate(() => ({
        required: document.querySelector('input[name="name"]').required,
        label: document.querySelector('label[for="name"]').className,
      }));
      assert(!field.required, "the name field is still required");
      assert(!/required/.test(field.label), `the label still marks the name required: ${field.label}`);
      const form = page.locator('form:has(select[name="agent"])').first();
      await Promise.all([
        page.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }),
        form.locator('button[type="submit"]').first().click(),
      ]);
      const created = page.url();
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      const label = (await page.textContent("[data-name-label]")).trim();
      assert(label.length > 0, "an unnamed coder has no label at all");
      await page.evaluate(async (id) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        await fetch(`/coders/${id}/stop`, { method: "POST", headers: { "X-CSRF-Token": token } });
        await fetch(`/coders/${id}/delete`, { method: "POST", headers: { "X-CSRF-Token": token } });
      }, new URL(created).pathname.split("/").pop());
      await sleep(800);
      return label;
    });

    // The project select stands in the order the projects page is in, out of the
    // shared "dc-project-sort" key, and the preselection follows that order,
    // unless the form was opened from a project. Same select as in shells.js.
    await run("project select follows the projects page sort order", async () => {
      await page.goto(`${BASE}/coders/new`, { waitUntil: "domcontentloaded" });
      await page.evaluate(() => localStorage.setItem("dc-project-sort", "recent"));
      try {
        await page.goto(`${BASE}/coders/new`, { waitUntil: "domcontentloaded" });
        assert((await L.waitUpgraded(page, ["dc-project-select"], 8000)).length === 0, "dc-project-select not upgraded");
        const options = await page.evaluate(() => [...document.querySelectorAll('select[name="project"] option')]
          .map((o) => ({ name: o.dataset.projectName || "", used: Number(o.dataset.projectUsed) || 0, value: o.value })));
        assert(options.length > 0, "the select carries no projects");
        for (let i = 1; i < options.length; i++) {
          const a = options[i - 1];
          const b = options[i];
          const ok = a.used > b.used || (a.used === b.used && a.name.toLowerCase() <= b.name.toLowerCase());
          assert(ok, `not in recent order: ${a.name}(${a.used}) before ${b.name}(${b.used})`);
        }
        const first = await page.$eval('select[name="project"]', (sel) => sel.value);
        assert(first === options[0].value, `preselection ${first} is not the first option ${options[0].value}`);
        await page.goto(`${BASE}/coders/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
        await L.waitUpgraded(page, ["dc-project-select"], 8000);
        const pinned = await page.$eval('select[name="project"]', (sel) => sel.value);
        assert(pinned.split("/").pop() === project, `opened from ${project}, but ${pinned} is selected`);
      } finally {
        await page.evaluate(() => localStorage.removeItem("dc-project-sort"));
      }
    });

    await run("a project picked while the form still loads stays picked", async () => {
      const early = `zzearly-${tag}`;
      await L.createProject(page, early);
      await require("./pick-early").pickedEarly({ page, path: `/coders/new?project=${encodeURIComponent(project)}`, modules: ["project-select"], select: "#project", option: early }).finally(() => L.deleteProject(page, early));
    });

    // The dialog element upgrades lazily like every custom element, and a click
    // that beats it lands on the form page, which is the fallback and not what
    // these checks are about.
    const dialogReady = async (target) => {
      assert((await L.waitUpgraded(target, ["dc-form-modal"], 8000)).length === 0, "dc-form-modal not upgraded");
    };

    // The create form opens in a dialog, from every way that used to lead to
    // the form page: the dialog fetches the same /coders/new with modal=1 and
    // posts to the same path. The page stays a page, the two checks above open
    // it directly and read its fields.
    await run("dialog: the projects chip and the sheet both open the create form", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(page);
      await page.click(`#project-${project} a[href^="/coders/new"]`);
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(600);
      const desktop = await page.evaluate(() => ({
        path: window.location.pathname,
        title: document.querySelector("[data-form-modal] .modal-title").textContent.trim(),
        action: document.querySelector("[data-form-modal] form").getAttribute("action"),
        focused: document.activeElement?.getAttribute("name") || "",
        project: document.querySelector('[data-form-modal] select[name="project"]').value,
      }));
      assert(desktop.path === "/projects", `the page moved to ${desktop.path}`);
      assert(desktop.title === "Start coder", `dialog head reads ${desktop.title}`);
      assert(desktop.action.startsWith("/coders/new"), `the form posts to ${desktop.action}`);
      assert(desktop.focused === "name", `focus sits on ${desktop.focused || "nothing"}`);
      assert(desktop.project.endsWith(`/${project}`), `the chip's project is not preselected: ${desktop.project}`);
      // Escape closes and the focus goes back to the chip that opened it. The
      // show class goes at the start of the fade, the focus travels when the
      // dialog is really hidden, so the read waits out the transition.
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => !document.querySelector("[data-form-modal] form"), null, { timeout: 8000 });
      await sleep(400);
      const closed = await page.evaluate(() => ({
        focus: document.activeElement?.getAttribute("href") || "",
        forms: document.querySelectorAll("[data-form-modal] form").length,
        backdrops: document.querySelectorAll(".modal-backdrop").length,
      }));
      assert(closed.focus.startsWith("/coders/new"), `focus did not return to the chip: ${closed.focus}`);
      assert(closed.forms === 0 && closed.backdrops === 0, `the dialog left something behind: ${JSON.stringify(closed)}`);

      // The sheet is the phone's way in, and there no field may take the
      // focus, a keyboard would cover the dialog the moment it opens.
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(mp);
      await mp.tap('.dc-tabbar button[data-ctx-area="terminals"]');
      await mp.waitForSelector("dc-ctx-sheet:not([hidden]) [data-tabs-new-menu]", { timeout: 8000 });
      await mp.click("dc-ctx-sheet [data-tabs-new-menu]");
      await mp.click('dc-ctx-sheet a[href^="/coders/new"]');
      await mp.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(600);
      const mobile = await mp.evaluate(() => {
        const submit = document.querySelector('[data-form-modal] button[type="submit"]').getBoundingClientRect();
        return {
          path: window.location.pathname,
          menu: !document.querySelector("dc-ctx-sheet").hidden,
          focused: document.activeElement?.getAttribute("name") || "",
          overflow: document.documentElement.scrollWidth > window.innerWidth,
          submitReachable: submit.width > 0 && submit.bottom <= window.innerHeight,
        };
      });
      assert(mobile.path === "/projects", `the phone left the page for ${mobile.path}`);
      assert(!mobile.menu, "the sheet stayed open behind the dialog");
      assert(mobile.focused === "", `a touch keyboard would pop up on ${mobile.focused}`);
      assert(!mobile.overflow && mobile.submitReachable, `not usable at 390: ${JSON.stringify(mobile)}`);
      // With the keyboard open a phone leaves about half the screen, and the
      // dialog scrolls, so the submit is still reachable.
      await mp.setViewportSize({ width: 390, height: 420 });
      await sleep(500);
      await mp.locator('[data-form-modal] button[type="submit"]').scrollIntoViewIfNeeded();
      await sleep(300);
      const cramped = await mp.evaluate(() => {
        const box = document.querySelector('[data-form-modal] button[type="submit"]').getBoundingClientRect();
        return { visible: box.top >= 0 && box.bottom <= window.innerHeight, scrolls: getComputedStyle(document.querySelector("[data-form-modal]")).overflowY };
      });
      await mp.setViewportSize({ width: 390, height: 844 });
      assert(cramped.visible, `the submit is out of reach with the keyboard open: ${JSON.stringify(cramped)}`);
      assert(cramped.scrolls === "auto" || cramped.scrolls === "scroll", `the dialog does not scroll: ${cramped.scrolls}`);
      await mp.keyboard.press("Escape").catch(() => {});
      return "chip and sheet, focus on the desktop and none on the phone";
    });

    // A refused create is the whole reason the dialog talks to the server
    // itself: the message belongs in the dialog and the typed values have to
    // survive it. The select only offers projects that exist, so the value the
    // server refuses is planted.
    await run("dialog: a refused create shows the message and keeps the values", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(page);
      await page.click(`#project-${project} a[href^="/coders/new"]`);
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(400);
      const typed = `tcref-${tag.slice(-4)}`;
      await page.fill('[data-form-modal] input[name="name"]', typed);
      await page.evaluate(() => {
        const select = document.querySelector('[data-form-modal] select[name="project"]');
        const option = document.createElement("option");
        option.value = "/zz-no-such-project";
        select.appendChild(option);
        select.value = option.value;
      });
      await page.click('[data-form-modal] button[type="submit"]');
      await page.waitForSelector("[data-form-modal] [data-form-modal-error]", { timeout: 8000 });
      const state = await page.evaluate(() => ({
        path: window.location.pathname,
        open: document.querySelector("[data-form-modal]").classList.contains("show"),
        error: document.querySelector("[data-form-modal-error]").textContent.trim(),
        name: document.querySelector('[data-form-modal] input[name="name"]').value,
        submitting: document.querySelector('[data-form-modal] button[type="submit"]').disabled,
      }));
      assert(state.path === "/projects" && state.open, `thrown out of the dialog: ${JSON.stringify(state)}`);
      assert(state.error.length > 0, "no message in the dialog");
      assert(state.name === typed, `the typed name is gone: ${state.name}`);
      assert(!state.submitting, "the submit button stayed disabled after the refusal");
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => !document.querySelector("[data-form-modal].show"), null, { timeout: 6000 });
      return state.error;
    });

    // The model a session starts on is picked in the dialog: one block per
    // coder right after the coder select and before the agent block, shown
    // and enabled for the picked coder alone, Default as the empty entry, the
    // coder's own list, Other… as the typed way past it, and the line under
    // it saying where the list comes from. Whether a picked model reaches the
    // command line is proven by the Go tests on the runtimes, nothing here
    // starts a session for it.
    await run("dialog: the model select stands between the coder and the agent select for the picked coder alone", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(page);
      await page.click(`#project-${project} a[href^="/coders/new"]`);
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(400);
      const shape = await page.evaluate(() => {
        const form = document.querySelector("[data-form-modal] form");
        const coderField = form.querySelector('select[name="coder"], input[name="coder"]');
        const coder = coderField.value;
        const follows = (a, b) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
        const blocks = [...form.querySelectorAll("[data-coder-models]")].map((block) => {
          const select = block.querySelector("[data-model-select]");
          const options = [...select.options].map((o) => ({ value: o.value, text: o.textContent.trim() }));
          const agents = form.querySelector(`[data-coder-agents="${block.dataset.coderModels}"]`);
          return {
            coder: block.dataset.coderModels,
            hidden: block.hidden,
            disabled: select.disabled,
            first: options[0],
            last: options[options.length - 1],
            note: block.querySelector(".form-hint")?.textContent.trim() || "",
            label: block.querySelector("label")?.textContent.trim() || "",
            afterCoder: follows(coderField, block),
            beforeAgent: !!agents && follows(block, agents),
          };
        });
        return { coder, blocks, coders: form.querySelectorAll('select[name="coder"] option').length };
      });
      const picked = shape.blocks.find((b) => b.coder === shape.coder);
      assert(picked, `no model block for the picked coder ${shape.coder}: ${JSON.stringify(shape)}`);
      assert(!picked.hidden && !picked.disabled, `the picked coder's model select is not usable: ${JSON.stringify(picked)}`);
      assert(picked.label === "Model" && picked.afterCoder && picked.beforeAgent, `the model select does not stand between the coder and the agent select: ${JSON.stringify(picked)}`);
      assert(picked.first.value === "" && picked.first.text === "Default (CLI)", `the empty entry is not Default (CLI): ${JSON.stringify(picked.first)}`);
      assert(picked.last.text === "Other…", `the list does not end in Other…: ${JSON.stringify(picked.last)}`);
      assert(picked.note.length > 0, "no line says where the list comes from");
      for (const other of shape.blocks.filter((b) => b.coder !== shape.coder)) {
        assert(other.hidden && other.disabled, `another coder's model block is live: ${JSON.stringify(other)}`);
      }
      // Switching the coder switches the block, the way the agent block
      // switches, and only where there is a second coder to switch to.
      let switched = "one coder installed, nothing to switch";
      if (shape.coders > 1) {
        const next = await page.evaluate(() => {
          const select = document.querySelector('[data-form-modal] select[name="coder"]');
          const option = [...select.options].find((o) => o.value !== select.value);
          select.value = option.value;
          select.dispatchEvent(new Event("change", { bubbles: true }));
          return option.value;
        });
        await sleep(100);
        const after = await page.evaluate(() => [...document.querySelectorAll("[data-form-modal] [data-coder-models]")].map((block) => ({
          coder: block.dataset.coderModels, hidden: block.hidden, disabled: block.querySelector("[data-model-select]").disabled,
        })));
        for (const block of after) {
          const live = block.coder === next;
          assert(block.hidden === !live && block.disabled === !live, `after the switch to ${next}: ${JSON.stringify(after)}`);
        }
        switched = `switched to ${next}`;
      }
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => !document.querySelector("[data-form-modal].show"), null, { timeout: 6000 });
      return `${shape.blocks.length} block(s), ${shape.coder} live, ${switched}`;
    });

    // Other… reveals the typed way past the list, and a name no CLI takes is
    // refused before the session exists: the dialog stays, the message names
    // what a model name may hold, and the typed value survives it.
    await run("dialog: Other… reveals the text field and a refused model keeps the dialog", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(page);
      await page.click(`#project-${project} a[href^="/coders/new"]`);
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(400);
      assert((await L.waitUpgraded(page, ["dc-model-pick"], 8000)).length === 0, "dc-model-pick not upgraded");
      const live = '[data-form-modal] [data-coder-models]:not([hidden])';
      await page.selectOption(`${live} [data-model-select]`, { label: "Other…" });
      await sleep(100);
      const revealed = await page.evaluate((live) => {
        const block = document.querySelector(live);
        const input = block.querySelector("[data-model-other-input]");
        return {
          shown: !input.hidden && !input.disabled && getComputedStyle(input).display !== "none",
          name: input.getAttribute("name"),
          selectNamed: block.querySelector("[data-model-select]").hasAttribute("name"),
          focused: document.activeElement === input,
        };
      }, live);
      assert(revealed.shown && revealed.name === "model" && !revealed.selectNamed, `Other… did not hand the field over: ${JSON.stringify(revealed)}`);
      assert(revealed.focused, "the revealed field did not take the focus");
      await page.fill(`${live} [data-model-other-input]`, "two words");
      await page.click('[data-form-modal] button[type="submit"]');
      await page.waitForSelector("[data-form-modal] [data-form-modal-error]", { timeout: 8000 });
      const state = await page.evaluate((live) => ({
        open: document.querySelector("[data-form-modal]").classList.contains("show"),
        error: document.querySelector("[data-form-modal-error]").textContent.trim(),
        typed: document.querySelector(`${live} [data-model-other-input]`).value,
        submitting: document.querySelector('[data-form-modal] button[type="submit"]').disabled,
      }), live);
      assert(state.open, `thrown out of the dialog: ${JSON.stringify(state)}`);
      assert(/letters, digits/.test(state.error), `the message does not say what a name may hold: ${state.error}`);
      assert(state.typed === "two words", `the typed model is gone: ${state.typed}`);
      assert(!state.submitting, "the submit button stayed disabled after the refusal");
      await page.keyboard.press("Escape");
      await page.waitForFunction(() => !document.querySelector("[data-form-modal].show"), null, { timeout: 6000 });
      return state.error;
    });

    // A start default stored on the coder's Models section stands in the
    // dialog's empty entry by name, so a start without a pick says what it
    // gets; the default is cleared again at the end.
    await run("dialog: the empty entry names the coder's stored start default", async () => {
      const startPick = 'select[name="start"]';
      const storeStart = async (value) => {
        await page.goto(`${BASE}/settings/coders/claude/models`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector(startPick, { timeout: 8000 });
        await page.selectOption(startPick, value);
        await page.click('#coder-models button[type="submit"]');
        await page.waitForFunction(() => document.body.innerText.includes("Settings saved."), null, { timeout: 8000 });
        const kept = await page.$eval(startPick, (s) => s.value);
        assert(kept === value, `the start default did not come back: ${JSON.stringify(kept)}`);
      };
      await storeStart("haiku");
      try {
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await dialogReady(page);
        await page.click(`#project-${project} a[href^="/coders/new"]`);
        await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
        await sleep(400);
        const first = await page.$eval('[data-form-modal] [data-coder-models="claude"] [data-model-select]', (s) => s.options[0].textContent.trim());
        assert(first === "Default (haiku)", `the empty entry does not name the start default: ${first}`);
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => !document.querySelector("[data-form-modal].show"), null, { timeout: 6000 });
      } finally {
        await storeStart("");
      }
      return "Default (haiku) in the dialog, cleared again";
    });

    // While the create runs the form gives way to a spinner and one line; the
    // create is held back so that state can be read.
    await run("dialog: a create shows the wait in place of the form, then lands on the new coder's page", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await dialogReady(page);
      await page.click(`#project-${project} a[href^="/coders/new"]`);
      await page.waitForSelector("[data-form-modal].show form", { timeout: 8000 });
      await sleep(400);
      await page.fill('[data-form-modal] input[name="name"]', `tcdlg-${tag.slice(-4)}`);
      await page.route("**/coders/new?*", async (route) => {
        if (route.request().method() !== "POST") return route.continue().catch(() => {});
        await new Promise((resolve) => setTimeout(resolve, 2000));
        await route.continue().catch(() => {});
      });
      let created;
      try {
        await page.click('[data-form-modal] button[type="submit"]');
        await page.waitForSelector("[data-form-modal] [data-form-modal-wait] .spinner-border", { state: "visible", timeout: 5000 });
        const waiting = await page.evaluate(() => ({
          formHidden: document.querySelector("[data-form-modal] form").hidden,
          line: document.querySelector("[data-form-modal] [data-form-modal-wait]").textContent.trim(),
          centered: getComputedStyle(document.querySelector("[data-form-modal] [data-form-modal-wait]")).textAlign,
          buttons: document.querySelectorAll("[data-form-modal] .btn-loading").length,
        }));
        assert(waiting.formHidden, "the form still shows under the wait");
        assert(/Starting the coder/.test(waiting.line), `the wait line reads ${JSON.stringify(waiting.line)}`);
        assert(waiting.centered === "center" && waiting.buttons === 0, `the wait is not the spinner and a line: ${JSON.stringify(waiting)}`);
        await page.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 });
        created = page.url();
      } finally {
        await page.unroute("**/coders/new?*").catch(() => {});
      }
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      // The dialog takes its fade to close, so the landing is what is waited
      // for and the empty dialog is read after it.
      await page.waitForFunction(() => !document.querySelector("[data-form-modal] form"), null, { timeout: 6000 });
      const left = await page.evaluate(() => ({
        open: document.querySelectorAll("[data-form-modal].show").length,
        backdrops: document.querySelectorAll(".modal-backdrop").length,
        locked: document.body.classList.contains("modal-open"),
      }));
      assert(left.open === 0 && left.backdrops === 0 && !left.locked, `the dialog stayed behind: ${JSON.stringify(left)}`);
      // Cleanup through the routes: stopping and deleting from the UI has its
      // own checks below, and the stored session must go with it, the runner's
      // instance shares the coder's real store.
      await page.evaluate(async (id) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        await fetch(`/coders/${id}/stop`, { method: "POST", headers: { "X-CSRF-Token": token } });
        await fetch(`/coders/${id}/delete`, { method: "POST", headers: { "X-CSRF-Token": token } });
      }, new URL(created).pathname.split("/").pop());
      await sleep(800);
      return created;
    });

    await run("create -> attach elements + canvas", async () => {
      sessionUrl = await L.createSession(page, project, `tcsess-${tag.slice(-4)}`);
      assert((await L.waitUpgraded(page, ["terminal-attach", "terminal-input", "coder-file-upload", "terminal-setting-select"], 12000)).length === 0, "not upgraded");
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(2000);
    });

    const newRows = (p) => p.evaluate(() => [...document.querySelectorAll("#coder-files-modal [data-coder-file][data-coder-file-new]")].map((row) => row.getAttribute("data-coder-file")));
    await run("files: multi upload -> Done -> list, Insert all 2, Copy path icon, download, delete", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      const f1 = `u1_${tag.slice(-4)}.txt`, f2 = `u2_${tag.slice(-4)}_${"long-name-".repeat(9)}end.txt`, content = `payload ${tag}\n`;
      // Picking sends right away, the button only opens the file chooser.
      await page.setInputFiles('#coder-files-modal input[type="file"][name="files"]', [{ name: f1, mimeType: "text/plain", buffer: Buffer.from(content) }, { name: f2, mimeType: "text/plain", buffer: Buffer.from("two\n") }]);
      await page.waitForFunction(() => document.querySelectorAll('#coder-files-modal [data-file-index]').length >= 2, null, { timeout: 8000 });
      await page.waitForFunction(() => { const s = [...document.querySelectorAll('#coder-files-modal [data-file-status]')].map((e) => e.textContent.trim()); return s.length >= 2 && s.every((x) => x === "Done"); }, null, { timeout: 15000 });
      await page.waitForFunction((ns) => { const c = document.querySelector("[data-coder-files-content]"); return c && ns.every((n) => c.textContent.includes(n)); }, [f1, f2], { timeout: 10000 });
      await page.waitForSelector("#coder-files-modal [data-insert-all-files]", { state: "visible", timeout: 8000 });
      assert((await page.textContent("#coder-files-modal [data-insert-all-files]")).trim() === "Insert all 2", "the bar does not offer Insert all 2");
      assert(JSON.stringify(await newRows(page)) === JSON.stringify([f1, f2]), `the marked rows are ${JSON.stringify(await newRows(page))}`);
      // reference + download the first file
      const copyBtn = page.locator("#coder-files-modal [data-copy-file-path]").first();
      const copyLook = await copyBtn.evaluate((b) => ({ label: b.getAttribute("aria-label"), tip: b.getAttribute("title"), text: b.textContent.trim(), icon: !!b.querySelector(".ti-copy") }));
      assert(await copyBtn.isVisible() && copyLook.label === "Copy path" && copyLook.tip === "Copy path" && !copyLook.text && copyLook.icon, `Copy path is no icon button: ${JSON.stringify(copyLook)}`);
      await copyBtn.click();
      await page.waitForFunction(() => !!document.querySelector("#coder-files-modal [data-copy-file-path] .ti-check"), null, { timeout: 3000 });
      const href = await page.locator('#coder-files-modal a[href*="/files/download"]').first().getAttribute("href");
      const dl = await page.context().request.get(BASE + href);
      assert(dl.status() === 200 && (await dl.text()).includes(content.trim()), "download mismatch");
      // delete one; wait for the delete POST (the confirm is a swal targeted into the
      // modal) then for a download link to drop. The success fragment echoes the name,
      // so count the rows, do not text-match.
      const beforeLinks = await page.locator('#coder-files-modal a[href*="/files/download"]').count();
      await page.click("#coder-files-modal form[data-coder-file-delete] button[type=\"submit\"]");
      await page.waitForSelector(".swal2-confirm", { state: "visible", timeout: 8000 });
      const respP = page.waitForResponse((r) => /\/files\/delete$/.test(r.url()) && r.request().method() === "POST", { timeout: 10000 });
      await sleep(150); await page.click(".swal2-confirm");
      assert((await respP).status() < 400, "delete POST failed");
      await page.waitForFunction((n) => document.querySelectorAll('#coder-files-modal a[href*="/files/download"]').length < n, beforeLinks, { timeout: 10000 });
      assert(!(await page.isVisible("#coder-files-modal [data-insert-all-files]")), "Insert all still stands with one file of the batch left");
      await page.keyboard.press("Escape").catch(() => {});
    });

    // Insert is one paste item, the path with a space on either side and
    // quoted where a shell would read its characters, never Enter. The dialog
    // stays with a check on the row, closing it hands the terminal the focus,
    // on a phone its cursor input, and only after an Insert there.
    const insertSent = (p) => {
      const sent = [];
      const watch = (r) => { if (/\/input$/.test(r.url()) && r.method() === "POST") sent.push(JSON.stringify({ items: r.postDataJSON().items })); };
      p.on("request", watch);
      return { sent, stop: () => p.off("request", watch) };
    };
    const xtermFocused = (p) => p.evaluate(() => document.activeElement?.matches(".xterm-helper-textarea") && !!document.activeElement.closest("#terminal"));
    const modalOpen = (p) => p.evaluate(() => { const m = document.getElementById("coder-files-modal"); return !!m && m.classList.contains("show") && getComputedStyle(m).display !== "none"; });
    await run("files: Insert pastes the quoted path, the dialog stays with a check, closing it focuses the terminal", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      const name = `in sert_${tag.slice(-4)}.txt`;
      await page.setInputFiles('#coder-files-modal input[type="file"][name="files"]', [{ name, mimeType: "text/plain", buffer: Buffer.from("insert\n") }]);
      const row = page.locator("#coder-files-modal .list-group-item", { hasText: name });
      const insert = row.locator("[data-insert-file-path]");
      await insert.waitFor({ state: "visible", timeout: 15000 });
      await page.waitForFunction((n) => document.activeElement?.closest("[data-coder-file]")?.getAttribute("data-coder-file") === n && document.activeElement.matches("[data-insert-file-path]"), name, { timeout: 6000 });
      assert(JSON.stringify(await newRows(page)) === JSON.stringify([name]), `the marked rows are ${JSON.stringify(await newRows(page))}`);
      assert(!(await page.isVisible("#coder-files-modal [data-insert-all-files]")), "a single upload offers Insert all");
      const look = await insert.evaluate((b) => ({ label: b.getAttribute("aria-label"), tip: b.getAttribute("title"), text: b.textContent.trim(), solid: b.classList.contains("btn-primary"), icon: !!b.querySelector(".ti-file-import") }));
      assert(look.label === "Insert into the prompt" && look.tip === look.label && !look.text && !look.solid && look.icon, `Insert is no outlined icon button: ${JSON.stringify(look)}`);
      const path = await row.locator("[data-copy-file-path]").getAttribute("data-copy-file-path");
      const tap = insertSent(page);
      try {
        await insert.click();
        await row.locator("[data-insert-file-path] .ti-check").waitFor({ state: "visible", timeout: 3000 });
        await sleep(1500);
        assert(JSON.stringify(tap.sent) === JSON.stringify([JSON.stringify({ items: [{ paste: ` '${path}' ` }] })]), `Insert sent ${JSON.stringify(tap.sent)}`);
        assert(await modalOpen(page), "the dialog closed on Insert");
        const screen = await page.evaluate(() => (document.querySelector("#terminal .attach-selection") || {}).textContent || "");
        assert(screen.replace(/\s+/g, "").includes(path.replace(/\s+/g, "")), "the path is not in the pane");
        await page.click("#coder-files-modal .btn-close");
        await page.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
        await sleep(400);
        assert(await xtermFocused(page), "the terminal does not have the focus after the dialog closed");
        assert(tap.sent.length === 1, `closing the dialog sent ${JSON.stringify(tap.sent.slice(1))}`);
      } finally {
        tap.stop();
      }
    });

    await run("files: Insert all pastes the batch in upload order and closes the dialog, the terminal has the focus", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      // The same name twice in one batch lands as zz and zz-2, in whichever
      // order the two saves won, so the outer words are those two either way.
      const zz = `zz_${tag.slice(-4)}.txt`, aa = `aa all_${tag.slice(-4)}.txt`;
      await page.setInputFiles('#coder-files-modal input[type="file"][name="files"]', [zz, aa, zz].map((name, i) => ({ name, mimeType: "text/plain", buffer: Buffer.from(`${name} ${i}\n`) })));
      const all = page.locator("#coder-files-modal [data-insert-all-files]");
      await all.waitFor({ state: "visible", timeout: 15000 });
      assert((await all.textContent()).trim() === "Insert all 3", `the bar reads ${JSON.stringify((await all.textContent()).trim())}`);
      const saved = [zz, zz.replace(/\.txt$/, "-2.txt"), aa];
      assert(JSON.stringify((await newRows(page)).sort()) === JSON.stringify([...saved].sort()), `the marked rows are ${JSON.stringify(await newRows(page))}`);
      await page.waitForFunction(() => document.activeElement?.matches("[data-insert-all-files]"), null, { timeout: 4000 });
      const words = await page.evaluate((ns) => ns.map((n) => document.querySelector(`#coder-files-modal [data-coder-file="${CSS.escape(n)}"] [data-insert-file-path]`).getAttribute("data-insert-file-path")), saved);
      assert(words[2].startsWith("'"), `the name with a space is not quoted: ${words[2]}`);
      const tap = insertSent(page);
      try {
        await all.click();
        await page.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
        await sleep(1500);
        const pasted = tap.sent.map((body) => JSON.parse(body).items.map((item) => item.paste));
        const want = [` ${words[0]} ${words[2]} ${words[1]} `, ` ${words[1]} ${words[2]} ${words[0]} `];
        assert(pasted.length === 1 && pasted[0].length === 1 && want.includes(pasted[0][0]), `Insert all sent ${JSON.stringify(tap.sent)}, wanted one of ${JSON.stringify(want)}`);
        assert(await xtermFocused(page), "the terminal does not have the focus after Insert all");
      } finally {
        tap.stop();
      }
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      await sleep(800);
      assert(!(await all.isVisible()) && (await newRows(page)).length === 0, "the batch outlived the dialog's close");
      await page.click("#coder-files-modal .btn-close");
      await page.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
    });

    await run("files on a phone: the row's targets are 44px on one line, Insert stays, closing focuses the cursor input", async () => {
      const mp = await mobilePage();
      await mp.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await sleep(800);
      await mp.tap(".attach-mobile .coder-files-button");
      await modalShown(mp, "coder-files-modal");
      await mp.waitForSelector("#coder-files-modal [data-insert-file-path]", { state: "visible", timeout: 10000 });
      await sleep(400);
      const rows = await mp.evaluate(() => [...document.querySelectorAll("#coder-files-modal .coder-file-row")].map((row) => {
        const box = (el) => { const b = el.getBoundingClientRect(); return { x: b.x, y: b.y, w: b.width, h: b.height }; };
        const name = row.querySelector(".coder-file-name");
        return {
          row: box(row),
          name: { ...box(name), over: name.scrollWidth > name.clientWidth + 1 },
          buttons: [...row.querySelectorAll(".coder-file-actions .btn")].map(box),
        };
      }));
      assert(rows.length > 0, "the dialog lists no file");
      for (const r of rows) {
        assert(r.buttons.length === 4 && r.buttons.every((b) => b.w >= 43.5 && b.h >= 43.5), `a row's targets are under 44px: ${JSON.stringify(r.buttons)}`);
        assert(r.buttons.every((b) => Math.abs(b.y - r.buttons[0].y) < 2 && b.x + b.w <= r.row.x + r.row.w), `a row's buttons do not stand on one line inside it: ${JSON.stringify(r)}`);
        assert(!r.name.over && r.name.x + r.name.w <= r.row.x + r.row.w, `a name runs out of its row: ${JSON.stringify(r)}`);
      }
      await mp.tap("#coder-files-modal .btn-close");
      await mp.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
      await sleep(400);
      assert(await mp.evaluate(() => document.activeElement?.id !== "terminal-cursor-input"), "closing without an Insert raised the keyboard");
      await mp.tap(".attach-mobile .coder-files-button");
      await modalShown(mp, "coder-files-modal");
      await sleep(400);
      const row = mp.locator("#coder-files-modal .list-group-item").first();
      const word = await row.locator("[data-insert-file-path]").getAttribute("data-insert-file-path");
      const tap = insertSent(mp);
      try {
        await row.locator("[data-insert-file-path]").tap();
        await row.locator("[data-insert-file-path] .ti-check").waitFor({ state: "visible", timeout: 3000 });
        await sleep(1200);
        assert(JSON.stringify(tap.sent) === JSON.stringify([JSON.stringify({ items: [{ paste: ` ${word} ` }] })]), `Insert sent ${JSON.stringify(tap.sent)}`);
        assert(await modalOpen(mp), "the dialog closed on Insert");
        await mp.tap("#coder-files-modal .btn-close");
        await mp.waitForSelector("#coder-files-modal", { state: "hidden", timeout: 6000 });
        await sleep(400);
        assert(await mp.evaluate(() => document.activeElement?.id === "terminal-cursor-input"), "the cursor input does not have the focus after Insert and close");
      } finally {
        tap.stop();
      }
    });

    // A paste into the open dialog takes the same path as a pick: it uploads,
    // the hidden input is never something the user has to submit.
    await run("files: a paste into the open dialog uploads right away", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      const f3 = `p1_${tag.slice(-4)}.txt`;
      const carried = await page.evaluate((name) => {
        const data = new DataTransfer();
        data.items.add(new File(["pasted one\n"], name, { type: "text/plain" }));
        if (!data.files.length) return false;
        document.getElementById("coder-files-modal").dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
        return true;
      }, f3);
      assert(carried, "the engine builds no file clipboard");
      await page.waitForFunction((n) => { const c = document.querySelector("[data-coder-files-content]"); return c && c.textContent.includes(n); }, f3, { timeout: 15000 });
      await page.keyboard.press("Escape").catch(() => {});
    });

    // The file input is hidden, so the button is the way to it: with nothing
    // picked it opens the file chooser instead of posting an empty form.
    await run("files: upload with nothing picked opens the file chooser", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await page.click(".attach-desktop .coder-files-button");
      await modalShown(page, "coder-files-modal");
      assert(!(await page.locator('#coder-files-modal input[type="file"][name="files"]').isVisible()), "the file input is on the page next to the button");
      const posts = [];
      const watch = (r) => { if (/\/files$/.test(r.url()) && r.method() === "POST") posts.push(r.url()); };
      page.on("request", watch);
      try {
        const chooser = page.waitForEvent("filechooser", { timeout: 6000 });
        await page.click('#coder-files-modal [data-coder-file-upload-form] button[type="submit"]');
        assert(await chooser, "no file chooser opened");
        await sleep(400);
        assert(posts.length === 0, `the empty upload still posted: ${posts.join(" ")}`);
        assert((await page.locator("#coder-files-modal .alert-danger").count()) === 0, "the empty upload answered with an error");
      } finally {
        page.off("request", watch);
      }
      await page.keyboard.press("Escape").catch(() => {});
    });

    // On the terminal a file clipboard takes the drop path, and the text part of
    // that same clipboard must never arrive in the pane as keystrokes.
    await run("files: a paste onto the terminal uploads like a drop, nothing types", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await sleep(1000);
      const f4 = `p2_${tag.slice(-4)}.txt`;
      const typed = [];
      const watch = (r) => { if (/\/input$/.test(r.url()) && r.method() === "POST") typed.push(r.postData() || ""); };
      page.on("request", watch);
      try {
        const carried = await page.evaluate((name) => {
          const data = new DataTransfer();
          data.items.add(new File(["pasted two\n"], name, { type: "text/plain" }));
          data.setData("text/plain", name);
          if (!data.files.length) return false;
          document.querySelector(".xterm-helper-textarea").dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
          return true;
        }, f4);
        assert(carried, "the engine builds no file clipboard");
        await modalShown(page, "coder-files-modal");
        await page.waitForFunction((n) => { const c = document.querySelector("[data-coder-files-content]"); return c && c.textContent.includes(n); }, f4, { timeout: 15000 });
        await sleep(500);
        assert(typed.length === 0, `the file clipboard reached the pane: ${typed.join(" ")}`);
      } finally {
        page.off("request", watch);
      }
      await page.keyboard.press("Escape").catch(() => {});
    });

    // A browser calls every clipboard image image.png, so the second pasted
    // screenshot used to replace the first on disk. A taken name counts up in
    // front of the extension, and the first file keeps its own bytes.
    await run("files: a second image.png pasted onto the terminal lands beside the first", async () => {
      await page.goto(sessionUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
      await sleep(1000);
      const pasteImage = (body) => page.evaluate((text) => {
        const data = new DataTransfer();
        data.items.add(new File([text], "image.png", { type: "image/png" }));
        if (!data.files.length) return false;
        document.querySelector(".xterm-helper-textarea").dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
        return true;
      }, body);
      const listedNames = () => page.evaluate(() => [...document.querySelectorAll('[data-coder-files-content] a[href*="/files/download"]')]
        .map((a) => new URL(a.href).searchParams.get("name")));
      const hasName = (name) => page.waitForFunction((n) => [...document.querySelectorAll('[data-coder-files-content] a[href*="/files/download"]')]
        .some((a) => new URL(a.href).searchParams.get("name") === n), name, { timeout: 15000 });
      const first = `first ${tag}`, second = `second ${tag}`;
      assert(await pasteImage(first), "the engine builds no file clipboard");
      await modalShown(page, "coder-files-modal");
      await hasName("image.png");
      assert(await pasteImage(second), "the engine builds no file clipboard");
      await hasName("image-2.png");
      const images = (await listedNames()).filter((n) => /^image(-\d+)?\.png$/.test(n));
      assert(images.length === 2, `the list holds ${images.join(", ")}`);
      const links = await page.evaluate(() => Object.fromEntries([...document.querySelectorAll('[data-coder-files-content] a[href*="/files/download"]')]
        .map((a) => [new URL(a.href).searchParams.get("name"), a.getAttribute("href")])));
      const body = async (name) => (await page.context().request.get(BASE + links[name])).text();
      assert((await body("image.png")) === first, "the first paste was replaced");
      assert((await body("image-2.png")) === second, "the second paste does not hold its own bytes");
      await page.keyboard.press("Escape").catch(() => {});
    });

    await run("legacy /sessions URLs redirect to /coders", async () => {
      await page.goto(`${BASE}/sessions/new?project=${encodeURIComponent(project)}`, { waitUntil: "domcontentloaded" });
      assert(page.url().includes("/coders/new"), `not redirected: ${page.url()}`);
    });

    await run("resumable: stop -> resumable entry -> resume -> delete", async () => {
      // Every resume/delete selector is scoped to the scratch project card:
      // /projects lists the real projects' resumables too, and an unscoped
      // .first() resumes or deletes someone else's stored session.
      const card = `#project-${project}`;
      await L.stopSession(page, sessionUrl); sessionUrl = null;
      assert((await page.locator(".dc-toast .ti-alert-circle").count()) === 0, "error toast after user stop");
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`${card} form[action^="/coders/"][action$="/resume"]`, { timeout: 8000 });
      await Promise.all([page.waitForURL(/\/coders\/(?!new)[^/]+$/, { timeout: 20000 }), page.locator(`${card} form[action$="/resume"]`).first().locator('button[type="submit"]').first().click()]);
      sessionUrl = page.url();
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await L.stopSession(page, sessionUrl); sessionUrl = null;
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const before = await page.locator(`${card} form[action^="/coders/"][action$="/delete"]`).count();
      assert(before >= 1, "no resumable to delete");
      await page.locator(`${card} form[action^="/coders/"][action$="/delete"]`).first().locator('button[type="submit"]').first().click();
      await confirmSwal(page); await sleep(800);
      assert(await page.locator(`${card} form[action^="/coders/"][action$="/delete"]`).count() < before, "resumable row not removed");
    });

    // The chip only carries stop, delete lives in its context menu and takes a
    // running coder in one request: the server stops it before it drops the
    // conversation, so it must not come back as a resumable row.
    await run("chip context menu deletes a running coder, stop first", async () => {
      const card = `#project-${project}`;
      const url = await L.createSession(page, project, `chipdel-${tag.slice(-4)}`);
      const id = url.split("/").filter(Boolean).pop();
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const chip = page.locator(`${card} [data-chip][data-chip-kind="coder"][data-chip-id="${id}"]`);
      await chip.waitFor({ state: "visible", timeout: 10000 });
      await chip.click({ button: "right" });
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      // A row's label stands in a span of its own, so the whole label is
      // matched on the row: text-is would only ever find the span.
      await page.locator(".dc-context-menu button.dropdown-item", { hasText: /^Delete$/ }).click();
      await confirmSwal(page);
      await page.waitForSelector(`${card} [data-chip][data-chip-id="${id}"]`, { state: "detached", timeout: 10000 });
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(500);
      assert((await page.locator(`${card} form[action="/coders/${id}/resume"]`).count()) === 0, "the deleted coder is still resumable");
    });

    // The input route is shared: the assistant reaches it over the local socket
    // and is told to run `coder-resume`, a browser must never read a command it
    // cannot type on a phone. Both are answered from the same classified state,
    // so this checks the browser half of it: what is wrong, and nothing offered
    // where there is nothing to offer.
    await run("input to a coder that is not running says why, in browser words", async () => {
      const probe = (target) => page.evaluate(async (t) => {
        const res = await fetch(`/coders/${t}/input`, {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            Accept: "application/json",
            "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content,
          },
          body: JSON.stringify({ items: [{ prompt: "ping" }] }),
        });
        return { status: res.status, body: await res.text() };
      }, target);

      const url = await L.createSession(page, project, `gone-${tag.slice(-4)}`);
      const id = url.split("/").filter(Boolean).pop();
      await L.stopSession(page, url);

      const stopped = await probe(id);
      assert(stopped.status === 410, `a stopped coder answered ${stopped.status}: ${stopped.body}`);
      assert(/not running/i.test(stopped.body), `the stopped coder's answer says nothing: ${stopped.body}`);
      assert(/resume/i.test(stopped.body), `the way back is not named: ${stopped.body}`);
      assert(!stopped.body.includes("coder-resume"), `browser answer carries a CLI command: ${stopped.body}`);

      const unknown = await probe(`zznone${tag.slice(-4)}`);
      assert(unknown.status === 410, `an unknown id answered ${unknown.status}: ${unknown.body}`);
      assert(/no session to resume/i.test(unknown.body), `an unknown id claims something to resume: ${unknown.body}`);
      assert(!/coder-resume/.test(unknown.body), `browser answer carries a CLI command: ${unknown.body}`);
    });
  } finally {
    if (sessionUrl) await L.stopSession(page, sessionUrl).catch(() => {});
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (let i = 0; i < 4; i++) { const d = page.locator(`#project-${project} form[action^="/coders/"][action$="/delete"]`).first(); if (await d.count() === 0) break; await d.locator("button").first().click().catch(() => {}); await confirmSwal(page).catch(() => {}); await sleep(500); await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {}); }
    await page.goto(`${BASE}/agents`, { waitUntil: "domcontentloaded" }).catch(() => {});
    const af = await page.$(`form[action$="/agents/${agentId}/delete"], form[action$="/agents/${encodeURIComponent(agentId)}/delete"]`).catch(() => null);
    if (af) { await (await af.$("button")).click().catch(() => {}); await confirmSwal(page).catch(() => {}); await sleep(400); }
    await L.deleteProject(page, project).catch(() => {});
  }
});
