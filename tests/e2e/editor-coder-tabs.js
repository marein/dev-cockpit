#!/usr/bin/env node
// The editor tab of a coder whose session id changes while it runs, chromium,
// desktop and a 390px phone, against the fake codex and the fake agy of
// tests/e2e/fakes (the instance of coder-antigravity.js).
//
// A coder started without a prompt runs under the cockpit's key and takes its
// CLI's id with the first message. agy takes another one with /clear and
// /resume. The tab holds the launch of the terminal (data-term-launch), so the
// terminal element, its stream, the focus and the tab's place have to stay. The
// runner marks the element, one that was built again has no mark. The coder's
// page and its split pane hold the launch too.
const L = require("./lib");
const { assert, BASE, sleep } = L;

L.runFeature("EDITOR-CODER-TABS", async ({ engine, browser, page, run, mobilePage, bag }) => {
  const tag = `ect-${Date.now().toString(36)}`;
  const project = `zz${tag}`;
  const editorURL = `${BASE}/projects/${project}/editor`;
  const uuid = /^[0-9a-f-]{36}$/;
  let dir = "";

  const post = (p, path, body) => p.evaluate(async ([path, body]) => {
    const res = await fetch(path, {
      method: "POST",
      headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" },
      body: new URLSearchParams(body),
    });
    const text = await res.text();
    let json = {};
    try { json = JSON.parse(text); } catch { json = {}; }
    return { status: res.status, text, json };
  }, [path, body]);
  // send posts a line to a coder's input route, past the page's terminal.
  const send = (p, address, text) => p.evaluate(async ([address, text]) => (await fetch(`/coders/${address}/input`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
    body: JSON.stringify({ items: [{ prompt: text }] }),
  })).status, [address, text]);
  const until = async (probe, what, ms = 15000) => {
    const end = Date.now() + ms;
    for (;;) {
      const got = await probe();
      if (got) return got;
      if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
      await sleep(100);
    }
  };
  const openEditor = async (p, url = editorURL) => {
    await p.goto(url, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    await L.editorReady(p);
  };
  // tabs reads every terminal tab: its id, its launch, whether it is in front
  // and its group.
  const tabs = (p) => p.evaluate((k) => {
    const saved = JSON.parse(localStorage.getItem(k) || "null");
    return [...document.querySelectorAll(".editor-tab-terminal")].map((el) => {
      const id = el.dataset.path.replace("//terminal/", "");
      const entry = (saved?.open || []).find((e) => e.id === id) || {};
      return { id, launch: entry.launch || "", front: el.classList.contains("active"), name: el.querySelector(".editor-tab-name").textContent, group: [...document.querySelectorAll("[data-editor-group]")].indexOf(el.closest("[data-editor-group]")) };
    });
  }, `dc-editor-tabs:${project}`);
  const front = async (p) => (await tabs(p)).find((t) => t.front);
  const viewOf = (launch) => `[data-terminal-view="${launch}"]`;
  const mounted = (p, launch) => p.waitForFunction((s) => !!document.querySelector(`${s} .xterm-screen canvas`) && !!document.querySelector(`${s} .attach-selection`)?.textContent.trim(), viewOf(launch), { timeout: 20000 });
  const screen = (p, launch) => p.evaluate((s) => (document.querySelector(`${s} .attach-selection`)?.textContent || "").replace(/\s+/g, ""), viewOf(launch));
  const shows = (p, launch, text) => until(async () => (await screen(p, launch)).includes(text.replace(/\s+/g, "")), `the terminal ${launch} showing ${text}`);
  const mark = (p, launch) => p.evaluate((s) => { document.querySelector(`${s} terminal-attach`).dcRunnerMark = true; }, viewOf(launch));
  const marked = (p, launch) => p.evaluate((s) => document.querySelector(`${s} terminal-attach`)?.dcRunnerMark === true, viewOf(launch));
  const focused = (p, launch) => p.evaluate((s) => !!document.querySelector(s)?.contains(document.activeElement), viewOf(launch));
  const focusTerminal = async (p, launch) => {
    if (await p.evaluate(() => matchMedia("(pointer: coarse)").matches)) await p.evaluate((s) => document.querySelector(`${s} #terminal-cursor-input`).focus(), viewOf(launch));
    else await p.click(`${viewOf(launch)} terminal-attach`);
  };
  const type = async (p, launch, text) => {
    await focusTerminal(p, launch);
    await p.keyboard.type(text, { delay: 15 });
    await p.keyboard.press("Enter");
  };
  const movedFrom = (p, launch, before) => until(async () => (await tabs(p)).find((t) => t.launch === launch && t.id !== before), `the tab of ${launch} leaving the id ${before}`);
  const openPicker = async (p) => {
    const tap = await p.evaluate(() => matchMedia("(pointer: coarse)").matches);
    await (tap ? p.tap("[data-editor-menu]") : p.click("[data-editor-menu]"));
    await p.waitForSelector("[data-editor-menu-list].show", { timeout: 5000 });
    const read = p.waitForResponse((r) => new URL(r.url()).pathname.endsWith("/editor/terminals"), { timeout: 10000 });
    await (tap ? p.tap("[data-editor-term-open-item]") : p.click("[data-editor-term-open-item]"));
    await read;
    await sleep(200);
  };
  const closeDrawer = (p) => p.evaluate(() => {
    const el = document.querySelector("[data-editor-backdrop]");
    if (el && el.getClientRects().length) el.click();
  });
  const newCoder = async (p, coder) => {
    const known = (await tabs(p)).map((t) => t.launch);
    await openPicker(p);
    await p.click("[data-editor-sheet-body] .dropdown-item:has-text('New coder')");
    const form = p.locator('form:has(select[name="agent"])').first();
    await form.locator('select[name="coder"]').selectOption(coder);
    await form.locator('button[type="submit"]').first().click();
    const tab = await until(async () => (await tabs(p)).find((t) => t.front && t.launch && !known.includes(t.launch)), `the tab of the new ${coder}`, 25000);
    assert(tab.launch.startsWith(tab.id), `the new coder runs under ${JSON.stringify(tab)}`);
    await mounted(p, tab.launch);
    await until(async () => /BELL|STATUSLINE/.test(await screen(p, tab.launch)), `the ${coder} coming up`);
    await mark(p, tab.launch);
    return tab;
  };
  // startCoder starts a coder by request, the page lists it on its signal.
  const startCoder = async (p, coder, values = {}) => {
    const res = await post(p, "/coders/new", { project: dir, coder, automatic_approval: "on", ...values });
    assert(res.status === 200 && res.json.id, `the start answered ${res.status} ${res.text.slice(0, 200)}`);
    return res.json.id;
  };
  const grouped = (p, ids) => p.evaluate(async (ids) => (await fetch("/terminal-tabs/group", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
    body: JSON.stringify({ ids }),
  })).json(), ids);
  // tabOf opens another browser page and waits until its terminal is drawn.
  const tabOf = async (path, scope) => {
    const p = await page.context().newPage();
    L.wirePage(p, bag);
    await p.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
    await p.waitForSelector(`${scope} .xterm-screen canvas`, { timeout: 15000 });
    await sleep(500);
    return p;
  };
  const openPicked = async (p, id) => {
    await openPicker(p);
    await L.openPicked(p, `[data-editor-sheet-body] [data-term-pick="${id}"]`);
    const tab = await until(async () => { const t = await front(p); return t?.id === id && t.launch ? t : null; }, `the picker opening ${id}`);
    await mounted(p, tab.launch);
    await mark(p, tab.launch);
    return tab;
  };
  const tabMenu = async (p, id, label) => {
    await p.click(`.editor-tab[data-path="//terminal/${id}"]`, { button: "right" });
    await p.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
    await p.evaluate((l) => [...document.querySelectorAll(".dc-context-menu .dropdown-item")].find((el) => (el.querySelector(".dc-menu-label-head") || el).textContent.trim() === l).click(), label);
  };
  const listed = async (p) => {
    const html = await (await p.request.get(`${editorURL}/terminals`)).text();
    return {
      running: [...html.matchAll(/data-term-session="([^"]+)"/g)].map((m) => m[1]),
      stopped: [...html.matchAll(/data-term-stopped="([^"]+)"/g)].map((m) => m[1]),
    };
  };

  try {
    await L.createProject(page, project);
    dir = await L.projectPath(page, project);
    await openEditor(page);
    let codex = null;
    let agy = null;

    for (const coder of ["codex", "antigravity"]) {
      await run(`desktop: a new ${coder} keeps its tab, its terminal, the focus and every key through its first message`, async () => {
        const tab = await newCoder(page, coder);
        const place = (await tabs(page)).findIndex((t) => t.launch === tab.launch);
        await focusTerminal(page, tab.launch);
        await page.keyboard.type("first words", { delay: 15 });
        await page.keyboard.press("Enter");
        // The id changes while these keys are typed.
        const words = "abcdefghijklmnopqrstuvwxyz0123456789".repeat(2);
        await page.keyboard.type(words, { delay: 45 });
        const now = await movedFrom(page, tab.launch, tab.id);
        await page.keyboard.press("Enter");
        await shows(page, tab.launch, words);
        const all = await tabs(page);
        assert(uuid.test(now.id) && now.front && all.findIndex((t) => t.launch === tab.launch) === place && now.group === tab.group, `the tabs read ${JSON.stringify(all)}`);
        assert(await marked(page, tab.launch), "the terminal was built again");
        assert(await focused(page, tab.launch), "the terminal lost the focus");
        if (coder === "codex") codex = now; else agy = now;
        return `${tab.id.slice(0, 8)} to ${now.id.slice(0, 8)}`;
      });
    }

    await run("desktop: agy's /clear twice and /resume back to the first conversation keep the tab", async () => {
      const first = agy.id;
      for (const line of ["/clear", "/clear", `/resume ${first}`]) {
        const before = agy.id;
        await type(page, agy.launch, line);
        agy = await movedFrom(page, agy.launch, before);
        assert(agy.front && await marked(page, agy.launch) && await focused(page, agy.launch), `after ${line} the tab reads ${JSON.stringify(agy)}`);
      }
      assert(agy.id === first, `the coder is back on ${agy.id}, not on ${first}`);
      assert((await tabs(page)).length === 2, `the tabs read ${JSON.stringify(await tabs(page))}`);
      await type(page, agy.launch, "back again");
      await shows(page, agy.launch, 'PROMPT "back again"');
    });

    await run("desktop: the tab keeps its place behind another one and in another group", async () => {
      await page.click(`.editor-tab[data-path="//terminal/${codex.id}"]`);
      const before = await tabs(page);
      let was = agy.id;
      assert(await send(page, was, "/clear") === 200, "the input was refused");
      agy = await movedFrom(page, agy.launch, was);
      let now = await tabs(page);
      assert(!agy.front && now.map((t) => t.launch).join() === before.map((t) => t.launch).join() && now.find((t) => t.front).id === codex.id, `behind: ${JSON.stringify(now)}`);
      await tabMenu(page, agy.id, "Split right");
      await until(async () => (await page.$$("[data-editor-group]")).length === 2, "the second group");
      await mounted(page, agy.launch);
      await mark(page, agy.launch);
      await page.click(`.editor-tab[data-path="//terminal/${codex.id}"]`);
      const groups = (await tabs(page)).map((t) => `${t.launch}@${t.group}${t.front}`).join();
      was = agy.id;
      assert(await send(page, was, "/clear") === 200, "the input was refused");
      agy = await movedFrom(page, agy.launch, was);
      now = await tabs(page);
      assert(now.map((t) => `${t.launch}@${t.group}${t.front}`).join() === groups, `the groups went from ${groups} to ${JSON.stringify(now)}`);
      assert(await marked(page, agy.launch), "the terminal in the other group was built again");
    });

    await run("desktop: a reload and a page that was away during the move bring each tab back once, on its coder", async () => {
      const kept = (await tabs(page)).map((t) => `${t.launch}@${t.group}`).join();
      await openEditor(page);
      await until(async () => (await tabs(page)).length === 2, "both tabs");
      assert((await tabs(page)).map((t) => `${t.launch}@${t.group}`).join() === kept, `after the reload ${JSON.stringify(await tabs(page))}`);
      await page.goto(`${BASE}/coders/${agy.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await page.click("#terminal");
      for (const line of ["/clear", "/clear"]) { await page.keyboard.type(line, { delay: 15 }); await page.keyboard.press("Enter"); await sleep(1500); }
      const was = agy.id;
      await until(async () => (await listed(page)).stopped.includes(was), "the coder leaving its conversation");
      await openEditor(page);
      await until(async () => (await tabs(page)).length === 2, "both tabs");
      const now = await tabs(page);
      assert(now.map((t) => `${t.launch}@${t.group}`).join() === kept, `after the move away from the page ${JSON.stringify(now)}`);
      agy = now.find((t) => t.launch === agy.launch);
      assert(agy.id !== was, "the tab came back under the conversation the coder left");
      await mounted(page, agy.launch);
      await type(page, agy.launch, "after the reload");
      await shows(page, agy.launch, 'PROMPT "after the reload"');
    });

    await run("desktop: a state saved without a launch finds the coder under the id it had", async () => {
      const key = agy.launch.replace(/-\d+$/, "");
      await page.evaluate(([k, id]) => localStorage.setItem(k, JSON.stringify({ open: [{ type: "terminal", id }], active: `//terminal/${id}` })), [`dc-editor-tabs:${project}`, key]);
      await openEditor(page);
      const [tab, ...rest] = await until(async () => { const t = await tabs(page); return t.length ? t : null; }, "the tab");
      assert(tab.id === agy.id && tab.launch === agy.launch && tab.front && !rest.length, `the old state reads ${JSON.stringify([tab, ...rest])}`);
    });

    await run("desktop: the picker and links under every id of the coder lead to its one tab", async () => {
      await openPicked(page, codex.id);
      const key = agy.launch.replace(/-\d+$/, "");
      await openPicked(page, agy.id);
      for (const id of [key, agy.id]) {
        await page.click(`.editor-tab[data-path="//terminal/${codex.id}"]`);
        await openEditor(page, `${editorURL}?terminal=${id}`);
        await until(async () => (await front(page))?.launch === agy.launch, `the link under ${id} bringing the tab to the front`);
        assert((await tabs(page)).length === 2, `the link under ${id} left ${JSON.stringify(await tabs(page))}`);
      }
    });

    await run("desktop: three coders started together each keep their own tab, terminal and conversation", async () => {
      const ids = await Promise.all([startCoder(page, "codex"), startCoder(page, "antigravity"), startCoder(page, "codex")]);
      const made = [];
      for (const id of ids) made.push(await openPicked(page, id));
      const words = made.map((_, i) => `only-for-${i}-${tag}`);
      assert((await Promise.all(made.map((one, i) => send(page, one.launch, words[i])))).every((s) => s === 200), "an input was refused");
      const now = await Promise.all(made.map((one) => movedFrom(page, one.launch, one.id)));
      assert(new Set(now.map((t) => t.id)).size === 3, `the coders read ${JSON.stringify(now)}`);
      for (let i = 0; i < made.length; i += 1) {
        await page.click(`.editor-tab[data-path="//terminal/${now[i].id}"]`);
        await shows(page, made[i].launch, words[i]);
        const text = await screen(page, made[i].launch);
        assert(words.every((w, j) => i === j || !text.includes(w)), `the terminal of coder ${i} shows another one's words`);
        assert(await marked(page, made[i].launch), `the terminal of coder ${i} was built again`);
        const talk = await (await page.request.get(`${BASE}/coders/${now[i].id}/conversation`)).text();
        assert(talk.includes(words[i]), `the tab of coder ${i} stands on another conversation`);
        await tabMenu(page, now[i].id, "Stop");
        await page.click(".swal2-confirm");
        await until(async () => !(await listed(page)).running.includes(now[i].id), `coder ${i} stopping`);
        await until(async () => { const t = (await tabs(page)).find((one) => one.id === now[i].id); return !t || !t.launch; }, `the tab of coder ${i} leaving its terminal`);
      }
      const left = await listed(page);
      assert(left.running.includes(codex.id) && left.running.includes(agy.id), `a stop reached another coder: ${JSON.stringify(left)}`);
      for (const t of (await tabs(page)).filter((t) => !t.launch)) await page.click(`.editor-tab[data-path="//terminal/${t.id}"] .editor-tab-state`);
    });

    await run("desktop: the tab's actions reach the coder that moved while their dialog stood", async () => {
      const id = await startCoder(page, "antigravity", { prompt: "begin here" });
      const tab = await openPicked(page, id);
      await tabMenu(page, id, "Rename");
      await page.waitForSelector(".swal2-input", { state: "visible", timeout: 5000 });
      await send(page, tab.launch, "/clear");
      const now = await movedFrom(page, tab.launch, id);
      await page.fill(".swal2-input", `named-${tag}`);
      await page.click(".swal2-confirm");
      await until(async () => (await tabs(page)).find((t) => t.launch === tab.launch)?.name === `named-${tag}`, "the tab taking the name");
      await tabMenu(page, now.id, "Delete");
      await page.click(".swal2-confirm");
      await until(async () => !(await tabs(page)).some((t) => t.launch === tab.launch || t.id === now.id), "the deleted coder's tab closing");
      const left = await listed(page);
      assert(!left.running.includes(now.id) && !left.stopped.includes(now.id), "the deleted coder is still listed");
      assert(left.stopped.includes(id), "the delete took the conversation the coder had left");
    });

    await run("desktop: a conversation a coder left, resumed beside it, is a coder with a tab and a terminal of its own", async () => {
      const began = await startCoder(page, "antigravity", { prompt: "the first talk" });
      const leaving = await openPicked(page, began);
      assert(leaving.launch.startsWith(began), `the terminal is not named after the conversation: ${leaving.launch}`);
      await type(page, leaving.launch, "/clear");
      const now = await movedFrom(page, leaving.launch, began);
      await openPicker(page);
      await page.click(`[data-editor-sheet-body] [data-term-pick="${began}"]`);
      await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
      await page.click(".dc-context-menu .dropdown-item:has-text('Resume')");
      const beside = await until(async () => { const t = await front(page); return t?.id === began && t.launch ? t : null; }, "the resumed conversation's tab");
      assert(beside.launch !== leaving.launch, "the resume led to the coder that left the conversation");
      await mounted(page, beside.launch);
      await shows(page, beside.launch, `RESUMED ${began}`);
      await type(page, beside.launch, "for the resumed one");
      await shows(page, beside.launch, 'PROMPT "for the resumed one"');
      await page.click(`.editor-tab[data-path="//terminal/${now.id}"]`);
      assert(await marked(page, leaving.launch), "the terminal of the coder that left was built again");
      await type(page, leaving.launch, "for the one that left");
      await shows(page, leaving.launch, 'PROMPT "for the one that left"');
      assert(!(await screen(page, leaving.launch)).includes("fortheresumedone"), "the resumed conversation's words went to the coder that left it");
      const alone = await page.context().newPage();
      L.wirePage(alone, bag);
      await alone.goto(`${BASE}/coders/${began}`, { waitUntil: "domcontentloaded" });
      await alone.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(500);
      await alone.click("#terminal");
      await alone.keyboard.type("on its own page", { delay: 15 });
      await alone.keyboard.press("Enter");
      await until(() => alone.evaluate(() => (document.querySelector(".attach-selection")?.textContent || "").includes('PROMPT "on its own page"')), "the coder's page typing into its own terminal");
      await alone.close();
      for (const id of [began, now.id]) await post(page, `/coders/${id}/stop`, {});
      await until(async () => (await tabs(page)).filter((t) => [began, now.id].includes(t.id)).every((t) => !t.launch), "both tabs leaving their terminals");
      for (const t of (await tabs(page)).filter((t) => !t.launch)) await page.click(`.editor-tab[data-path="//terminal/${t.id}"] .editor-tab-state`);
    });

    await run("a coder's open page and its split pane type into the terminal they show, also once the conversation they were opened on runs beside it", async () => {
      const words = (p, scope) => p.evaluate((s) => (document.querySelector(`${s} .attach-selection`)?.textContent || "").replace(/\s+/g, ""), scope);
      const says = (p, scope, text) => until(async () => (await words(p, scope)).includes(text.replace(/\s+/g, "")), `${scope} showing ${text}`);
      const line = async (p, scope, text) => {
        await p.click(scope);
        await p.keyboard.type(text, { delay: 15 });
        await p.keyboard.press("Enter");
      };
      const SOLO = "#terminal";
      for (const values of [{ prompt: "the first talk" }, {}]) {
        const how = values.prompt ? "with" : "without";
        let began = await startCoder(page, "antigravity", values);
        if (!values.prompt) {
          const key = began;
          await send(page, key, "the first talk");
          began = await until(async () => (await page.request.get(`${BASE}/coders/${key}`)).url().split("/").pop().replace(key, ""), "the coder taking its conversation");
        }
        const alone = await tabOf(`/coders/${began}`, SOLO);
        await line(alone, SOLO, "/clear");
        await says(alone, SOLO, "CLEARED");
        await until(async () => (await listed(page)).stopped.includes(began), "the coder leaving its conversation");
        const now = (await alone.request.get(BASE + await alone.evaluate(() => document.querySelector("dc-live-name").getAttribute("name-url").replace(/\/name$/, "")))).url().split("/").pop();
        assert(uuid.test(now) && now !== began, `the page's coder runs ${now}`);
        assert((await post(page, `/coders/${began}/resume`, {})).json.id === began, "the resume led to another coder");
        const beside = await tabOf(`/coders/${began}`, SOLO);
        await says(beside, SOLO, `RESUMED ${began}`);
        await line(alone, SOLO, `for the one shown ${how}`);
        await says(alone, SOLO, `PROMPT "for the one shown ${how}"`);
        await line(beside, SOLO, `for the one beside ${how}`);
        await says(beside, SOLO, `PROMPT "for the one beside ${how}"`);
        assert(!(await words(beside, SOLO)).includes("fortheoneshown") && !(await words(alone, SOLO)).includes("fortheonebeside"), "the words went to the other coder");

        await post(page, `/coders/${now}/stop`, {});
        await until(async () => !(await listed(page)).running.includes(now), "the coder stopping");
        await sleep(500);
        const refused = alone.waitForResponse((r) => /\/input$/.test(r.url()), { timeout: 10000 });
        await line(alone, SOLO, "x");
        const answer = await refused;
        assert(answer.status() === 410 && /Refresh the stream/.test(await answer.text()), `typing into the ended terminal answered ${answer.status()}`);
        await alone.locator("[data-terminal-refresh]:visible").first().click();
        await says(alone, SOLO, `PROMPT "for the one beside ${how}"`);
        await line(alone, SOLO, `after the refresh ${how}`);
        await says(beside, SOLO, `PROMPT "after the refresh ${how}"`);
        await alone.close();
        await beside.close();
        await post(page, `/coders/${began}/stop`, {});
      }

      const pair = [await startCoder(page, "antigravity", { prompt: "in the split" }), await startCoder(page, "codex")];
      const group = await grouped(page, pair);
      const pane = `terminal-attach[terminal-id="${pair[0]}"]`;
      const split = await tabOf(group.url, pane);
      // Without the strip's lists the pane keeps the id it was opened with.
      await split.route(/\/terminal-tabs\?/, (route) => route.abort());
      await line(split, pane, "/clear");
      await says(split, pane, "CLEARED");
      await until(async () => (await listed(page)).stopped.includes(pair[0]), "the pane's coder leaving its conversation");
      assert((await post(page, `/coders/${pair[0]}/resume`, {})).json.id === pair[0], "the resume led to the pane's coder");
      await line(split, pane, "for the pane");
      await says(split, pane, 'PROMPT "for the pane"');
      await split.close();
      const { running } = await listed(page);
      for (const id of running.filter((id) => ![codex?.id, agy?.id].includes(id))) await post(page, `/coders/${id}/stop`, {});
    });

    await run("a split pane and an editor tab whose coder ended say that its session can be resumed", async () => {
      const refusal = async (p, scope) => {
        const refused = p.waitForResponse((r) => /\/input$/.test(new URL(r.url()).pathname), { timeout: 10000 });
        await p.click(scope);
        await p.keyboard.type("x");
        const answer = await refused;
        const said = await answer.text();
        assert(answer.status() === 410 && /Resume it from the projects page/.test(said), `${scope}: typing after the end answered ${answer.status()} ${said}`);
        await p.waitForSelector(".toast:has-text('Resume it from the projects page')", { state: "visible", timeout: 5000 });
      };
      const ended = async (id) => {
        assert((await post(page, `/coders/${id}/stop`, {})).status < 400, `the stop of ${id} was refused`);
        await until(async () => (await listed(page)).stopped.includes(id), `${id} listed as stopped`);
      };

      const pair = [await startCoder(page, "antigravity", { prompt: "ends in the split" }), await startCoder(page, "antigravity", { prompt: "stays in the split" })];
      const group = await grouped(page, pair);
      const pane = `terminal-attach[terminal-id="${pair[0]}"]`;
      const split = await tabOf(group.url, pane);
      // Without the lists the pane and the tab stay after the coder ended.
      await split.route(/\/terminal-tabs\?/, (route) => route.abort());
      await ended(pair[0]);
      await refusal(split, pane);
      await split.close();

      const tab = await tabOf(`/projects/${project}/editor?terminal=${pair[1]}`, "[data-terminal-view] terminal-attach[active]");
      const { launch } = await until(() => front(tab), "the coder's tab");
      await type(tab, launch, "/clear");
      const moved = await movedFrom(tab, launch, pair[1]);
      await tab.route(/\/editor\/terminals/, (route) => route.abort());
      await post(page, `/coders/${pair[1]}/delete`, {});
      await ended(moved.id);
      await refusal(tab, `${viewOf(launch)} terminal-attach`);
      await tab.close();
    });

    await run("desktop: a coder nobody knows, whose id changes with every list, keeps its tab", async () => {
      let turn = 0;
      const url = `${editorURL}/terminals`;
      await page.route(url, async (route) => {
        const res = await route.fetch();
        turn += 1;
        const html = (await res.text()).replaceAll(`data-term-session="${codex.id}"`, `data-term-session="wanderer-${turn}"`);
        await route.fulfill({ response: res, body: html });
      });
      try {
        await openPicker(page);
        await page.keyboard.press("Escape");
        const seen = new Set();
        for (let i = 0; i < 4; i += 1) {
          await post(page, `/shells/new`, { project: dir });
          await sleep(600);
          const tab = (await tabs(page)).find((t) => t.launch === codex.launch);
          assert(tab && /^wanderer-/.test(tab.id), `the tabs read ${JSON.stringify(await tabs(page))}`);
          seen.add(tab.id);
        }
        assert(seen.size > 1, "the id never moved");
      } finally {
        await page.unroute(url);
      }
      await openPicker(page);
      await page.keyboard.press("Escape");
      await until(async () => (await tabs(page)).some((t) => t.id === codex.id && t.launch === codex.launch), "the tab back under its id");
    });

    await run("a guest of the shared project keeps the tab too, and an address of a coder outside the link stays shut", async () => {
      const made = await post(page, "/settings/sharing/new", { project, amount: "1", unit: "hours", name: tag });
      const link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
      assert(link, `the link answered ${made.status}`);
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
      const guest = await ctx.newPage();
      L.wirePage(guest, bag);
      const own = await startCoder(page, "antigravity");
      await guest.goto(link, { waitUntil: "domcontentloaded" });
      await L.editorReady(guest);
      await openPicker(guest);
      await L.openPicked(guest, `[data-editor-sheet-body] [data-term-pick="${own}"]`);
      const read = () => guest.evaluate(() => ({ tabs: [...document.querySelectorAll(".editor-tab-terminal")].map((el) => el.dataset.path.replace("//terminal/", "")), mark: document.querySelector("terminal-attach[embedded]")?.dcRunnerMark === true, stream: document.querySelector("terminal-attach[embedded]")?.getAttribute("stream-url") || "" }));
      await guest.waitForSelector("terminal-attach[embedded] .xterm-screen canvas", { timeout: 20000 });
      await guest.evaluate(() => { document.querySelector("terminal-attach[embedded]").dcRunnerMark = true; });
      const before = await read();
      const launch = before.stream.match(/\/coders\/([^/]+)\/stream$/)[1];
      await send(page, own, "hello guest");
      const now = await until(async () => { const r = await read(); return r.tabs[0] && r.tabs[0] !== own ? r : null; }, "the guest's tab following the coder");
      assert(now.tabs.length === 1 && now.mark, `the guest's tab reads ${JSON.stringify(now)}`);
      const other = `zzo${tag}`;
      await L.createProject(page, other);
      const foreign = (await post(page, "/coders/new", { project: await L.projectPath(page, other), coder: "codex", automatic_approval: "on" })).json.id;
      const html = await (await page.request.get(`${BASE}/projects/${other}/editor/terminals`)).text();
      const shut = html.match(/data-term-launch="([^"]+)"/)[1];
      const base = new URL(link).pathname;
      const status = async (path) => (await guest.request.get(`${BASE}${base}${path}`, { maxRedirects: 0 })).status();
      assert(await status(`/coders/${launch}/copy`) === 200, "the guest does not reach the link's own coder");
      for (const path of [`/coders/${shut}`, `/coders/${shut}/copy`, `/coders/${shut}/stream`, `/coders/${foreign}/copy`]) {
        const got = await status(path);
        assert(got === 404 || (path === `/coders/${shut}` && got === 303), `${path} answered ${got}`);
      }
      await ctx.close();
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await post(page, `/coders/${shut}/stop`, {});
      await L.deleteProject(page, other);
    });

    await run("phone: a new codex and a new agy keep their tabs, terminals and the keyboard through first messages, /clear and a paste", async () => {
      const mp = await mobilePage();
      try {
        await openEditor(mp);
        await closeDrawer(mp);
        for (const coder of ["codex", "antigravity"]) {
          let tab = await newCoder(mp, coder);
          await type(mp, tab.launch, "from the phone");
          tab = await movedFrom(mp, tab.launch, tab.id);
          assert(tab.front && await marked(mp, tab.launch) && await focused(mp, tab.launch), `the ${coder} tab reads ${JSON.stringify(tab)}`);
          if (coder === "antigravity") {
            await type(mp, tab.launch, "/clear");
            tab = await movedFrom(mp, tab.launch, tab.id);
          }
          await mp.evaluate((s) => {
            const data = new DataTransfer();
            data.setData("text/plain", "pasted on the phone");
            document.querySelector(`${s} #terminal-cursor-input`).dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
          }, viewOf(tab.launch));
          await mp.keyboard.press("Enter");
          await shows(mp, tab.launch, `${coder === "codex" ? "USER" : "PROMPT"} "pasted on the phone"`);
          assert(await marked(mp, tab.launch) && await focused(mp, tab.launch), `the ${coder} terminal did not stay`);
        }
      } finally {
        await mp.context().close();
      }
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
