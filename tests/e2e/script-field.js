const L = require("./lib");
const { editorOf, writeScript, scriptLook } = require("./script-editor");
const { assert, BASE, sleep } = L;

// The code editor in a script's field (script_field.gohtml, dc-script-field over
// codeView), in the condition of a trigger and in the worktree post script. What
// it covers stands in the README's row. The keyboard of the phone is played
// through the size of the visual viewport, a real one needs a phone.
//
// It runs on the instance of trigger-conditions.js, with nothing mounted. It
// removes its triggers and the post script.

const MODAL = "dc-form-modal .modal.show";
const KIND = "#assistant-trigger-condition";
const SCRIPT = "#assistant-trigger-script";
const POST = "#post-script";
const SETTINGS = `${BASE}/settings/projects/worktrees`;
const CDN = /cdn\.jsdelivr\.net\/npm\/(@codemirror|@lezer)/;
const LONG = ["#!/usr/bin/env bash", "set -eu", ...Array.from({ length: 58 }, (_, i) => `\techo "line ${i} “quoted” -- $HOME"`), ""].join("\n");

L.runFeature("script-field", async ({ browser, page, run, mobilePage, bag }) => {
  const phone = await mobilePage();
  for (const p of [page, phone]) p.setDefaultTimeout(10000);
  const cdp = await phone.context().newCDPSession(phone);
  const made = [];
  const contexts = [];
  const other = async (setup, options = {}) => {
    const context = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 }, storageState: await page.context().storageState(), ...options });
    contexts.push(context);
    const p = await context.newPage();
    p.setDefaultTimeout(10000);
    await setup?.(p);
    return p;
  };

  const form = async (p, address = "/triggers?form=new") => {
    await p.goto(`${BASE}${address}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(p, ["dc-assistant-trigger", "dc-script-field"]);
  };
  const dialog = async (p) => {
    const seed = made[0];
    await p.goto(`${BASE}/triggers/${seed}`, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(p, ["dc-form-modal"]);
    await p.locator("dc-trigger-history [data-trigger-change]").click();
    await p.locator(`${MODAL} ${KIND}`).waitFor();
    await sleep(400);
  };
  const fields = async (p) => {
    await p.fill("#assistant-trigger-spec", "0 9 1 1 *");
    await p.fill("#assistant-trigger-task", "x");
    await p.selectOption(KIND, "script");
  };
  const stored = (id) => page.evaluate(async (at) => (await (await fetch(at, { headers: { Accept: "application/json" } })).json()).script, `/assistants/triggers/${id}/condition`);
  const added = async (p) => {
    await p.click(".card-footer [type=submit]");
    await p.waitForURL(/\/triggers\/[0-9a-f-]{36}$/);
    made.push(p.url().split("/").pop());
    return stored(made.at(-1));
  };
  const savePost = async (p, says) => {
    await p.click("#settings-projects-worktrees [type=submit]");
    await p.locator(".alert", { hasText: says }).waitFor();
  };

  await run("a form without a script loads nothing of the editor, Script brings it, what is typed is stored", async () => {
    const asked = [];
    const p = await other((fresh) => fresh.on("request", (r) => { if (CDN.test(r.url()) || /code-view/.test(r.url())) asked.push(r.url()); }));
    L.wirePage(p, bag);
    await form(p);
    await sleep(1000);
    assert(!asked.length, `the form loaded ${asked.slice(0, 3)}`);
    await fields(p);
    const start = await p.inputValue(SCRIPT);
    await p.locator(editorOf(SCRIPT)).waitFor();
    assert(asked.length > 5 && !asked.some((url) => url.includes("/lang-")), `it loaded ${asked}`);
    const look = await scriptLook(p, SCRIPT);
    assert(look.editor && !look.field && await p.inputValue(SCRIPT) === start && start.startsWith("#!/usr/bin/env bash\n"), `it starts as ${JSON.stringify(look)}`);
    await p.locator(editorOf(SCRIPT)).click();
    await p.keyboard.press("Control+A");
    await p.keyboard.type("#!/bin/sh\nif true; then\n\techo \"it's (one)\"\nfi\n");
    const typed = "#!/bin/sh\nif true; then\n\techo \"it's (one)\"\n\tfi\n\t";
    assert(await p.inputValue(SCRIPT) === typed, `typed ${JSON.stringify(await p.inputValue(SCRIPT))}`);
    assert(await p.locator(".cm-tooltip").count() === 0, "a completion pops up");
    assert(await added(p) === `${typed}\n`, "another script is stored");
  });
  assert(made.length, "no trigger to go on with");

  await run("a slow load keeps what was typed meanwhile, with the caret and the focus", async () => {
    const p = await other((slow) => slow.route(CDN, async (route) => { await sleep(1200); await route.continue().catch(() => {}); }));
    await form(p);
    await fields(p);
    await p.fill(SCRIPT, "#!/bin/sh\necho ac\n");
    await p.evaluate((sel) => document.querySelector(sel).setSelectionRange(16, 16), SCRIPT);
    await p.keyboard.type("b");
    assert((await scriptLook(p, SCRIPT)).field, "the editor was there before the typing");
    await p.locator(editorOf(SCRIPT)).waitFor({ timeout: 40000 });
    await p.keyboard.type("!");
    assert(await p.inputValue(SCRIPT) === "#!/bin/sh\necho ab!c\n", `it holds ${JSON.stringify(await p.inputValue(SCRIPT))}`);
    await p.keyboard.press("Escape");
    await p.keyboard.press("Shift+Tab");
    assert(await p.evaluate(() => document.activeElement.id) === "assistant-trigger-condition", "the focus was not in the editor");
  });

  await run("without the CDN the text field stands and works in both places, refusal included", async () => {
    const p = await other((off) => off.route(CDN, (route) => route.abort()));
    await form(p);
    await fields(p);
    await sleep(800);
    let look = await scriptLook(p, SCRIPT);
    assert(!look.editor && look.field, `without the CDN it is ${JSON.stringify(look)}`);
    await p.fill(SCRIPT, "echo hi");
    await p.click(".card-footer [type=submit]");
    await p.locator("[data-field-error=conditionScript]", { hasText: "must name its interpreter" }).waitFor();
    look = await scriptLook(p, SCRIPT);
    assert(look.field && look.red && look.invalid && await p.inputValue(SCRIPT) === "echo hi", `refused it is ${JSON.stringify(look)}`);
    await p.fill(SCRIPT, "#!/bin/sh\necho hi\n");
    assert(!(await scriptLook(p, SCRIPT)).red, "the error stays while it is fixed");
    assert(await added(p) === "#!/bin/sh\necho hi\n", "another script is stored");
    await p.goto(SETTINGS, { waitUntil: "domcontentloaded" });
    await L.waitUpgraded(p, ["dc-script-field"]);
    await p.fill(POST, "echo hi");
    await savePost(p, "not saved");
    assert((await scriptLook(p, POST)).field && await p.inputValue(POST) === "echo hi", "the post script was lost");
    await p.fill(POST, "#!/bin/sh\necho fallback\n");
    await savePost(p, "Settings saved.");
    const plain = await other(null, { javaScriptEnabled: false });
    await plain.goto(SETTINGS, { waitUntil: "domcontentloaded" });
    assert(await plain.locator(POST).isVisible() && await plain.locator(POST).inputValue() === "#!/bin/sh\necho fallback\n" && !await plain.locator("[data-script-keys]").isVisible(), "without JavaScript the text field does not stand");
  });

  await run("a refusal in the dialog is red at the editor and in view, it goes with the next key", async () => {
    await dialog(page);
    await writeScript(page, SCRIPT, `echo no\n${LONG}`);
    await page.locator(`${MODAL} .modal-footer [type=submit]`).click();
    await page.locator(`${SCRIPT}.is-invalid`).waitFor({ state: "attached" });
    await sleep(300);
    const look = await scriptLook(page, SCRIPT);
    const seen = await page.evaluate(() => {
      const says = document.querySelector("[data-field-error=conditionScript]").getBoundingClientRect();
      const body = document.querySelector(".modal.show .modal-body").getBoundingClientRect();
      return { inView: says.height > 0 && says.top >= body.top && says.bottom <= body.bottom, focus: document.activeElement.classList.contains("cm-content") };
    });
    assert(look.editor && look.red && look.invalid && seen.inView && seen.focus, `the refusal is ${JSON.stringify({ ...look, ...seen })}`);
    assert(await page.inputValue(SCRIPT) === `echo no\n${LONG}`, "the script was lost");
    await page.keyboard.type("x");
    const after = await scriptLook(page, SCRIPT);
    assert(!after.red && !after.invalid && !await page.locator("[data-field-error=conditionScript]").isVisible(), "the error stays while it is fixed");
    await writeScript(page, SCRIPT, LONG);
    await page.selectOption(KIND, "none");
    await page.selectOption(KIND, "script");
    await page.waitForFunction((sel) => document.querySelector(sel)?.getClientRects().length, editorOf(SCRIPT));
    assert(await page.inputValue(SCRIPT) === LONG, "the switch lost the script");
    await page.locator(`${MODAL} .modal-footer [type=submit]`).click();
    await page.locator(MODAL).waitFor({ state: "hidden" });
    assert(await stored(made[0]) === LONG, "another script is stored");
  });

  await run("the colors follow the first line, an unknown one is plain", async () => {
    await form(page);
    await fields(page);
    await page.locator(editorOf(SCRIPT)).waitFor();
    const body = "\nif (1) { print(\"a\"); } # b\n";
    const wrong = [];
    for (const [first, colored] of [["#!/bin/zsh", true], ["#!/usr/bin/awk -f", false], ["#!/usr/bin/env python3.12", true], ["echo", false], ["#!/usr/bin/env -S node --no-warnings", true], ["", false], ["#!/usr/bin/php\n<?php", true], ["#! nothing", false], ["#!/usr/bin/env ruby", true], ["#!/usr/bin/env", false], ["#!/usr/bin/perl -w", true]]) {
      await writeScript(page, SCRIPT, first + body);
      const ok = await page.waitForFunction(([sel, want]) => {
        const found = new Set([...document.querySelectorAll(`${sel} .cm-line span`)].filter((el) => !el.className.includes("cm-matchingBracket")).map((el) => getComputedStyle(el).color)).size;
        return want ? found > 1 : found === 0;
      }, [editorOf(SCRIPT), colored], { timeout: 5000 }).catch(() => false);
      if (!ok) wrong.push(first);
    }
    assert(!wrong.length, `wrong colors for ${wrong.join(", ")}`);
    await writeScript(page, SCRIPT, `#!/usr/bin/env bash${body}`);
    await page.keyboard.press("Control+Home");
    await page.keyboard.press("End");
    await page.keyboard.type("ful");
    await page.waitForFunction((sel) => !document.querySelector(`${sel} .cm-line span:not(.cm-matchingBracket)`), editorOf(SCRIPT));
  });

  await run("by keyboard Tab indents, Escape keeps the dialog, Escape and Tab leave, a screen reader is told", async () => {
    await dialog(page);
    await page.locator(`label[for=${SCRIPT.slice(1)}]`).click();
    await page.locator(editorOf(SCRIPT)).waitFor();
    const focus = () => page.evaluate(() => document.activeElement.id || document.activeElement.className);
    assert((await focus()).includes("cm-content"), `the label leads to ${await focus()}`);
    await writeScript(page, SCRIPT, "#!/bin/sh\necho a");
    await page.keyboard.press("Tab");
    assert(await page.inputValue(SCRIPT) === "#!/bin/sh\n\techo a", "Tab does not indent");
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Control+Enter");
    await page.keyboard.press("Control+m");
    assert(await page.inputValue(SCRIPT) === "#!/bin/sh\necho a", `the keys wrote ${JSON.stringify(await page.inputValue(SCRIPT))}`);
    await page.keyboard.type("b");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await sleep(2300);
    assert(await page.locator(MODAL).isVisible() && await page.inputValue(SCRIPT) === "#!/bin/sh\necho ab", "Escape closed the dialog");
    await page.keyboard.press("Tab");
    assert(!(await focus()).includes("cm-content"), "Escape and Tab stay in the editor");
    await page.keyboard.press("Shift+Tab");
    assert((await focus()).includes("cm-content"), `Shift and Tab lead to ${await focus()}`);
    const told = await page.locator(editorOf(SCRIPT)).evaluate((el) => ({
      role: el.getAttribute("role"),
      name: document.getElementById(el.getAttribute("aria-labelledby")).textContent,
      about: el.getAttribute("aria-describedby").split(" ").map((id) => document.getElementById(id).textContent).join(" "),
    }));
    assert(told.role === "textbox" && told.name === "Script" && told.about.includes("Text on stdout starts the task") && told.about.includes("Escape, then Tab leaves the field."), `told ${JSON.stringify(told)}`);
    assert(await page.locator("[data-script-keys]").isVisible(), "the way out is not shown");
  });

  await run("it follows the theme and the editor's settings, and ends with the dialog", async () => {
    const ground = () => page.locator(`${SCRIPT} + dc-script-field .cm-editor`).evaluate((el) => getComputedStyle(el).backgroundColor);
    const light = await ground();
    await page.emulateMedia({ colorScheme: "dark" });
    await page.waitForFunction(([sel, was]) => getComputedStyle(document.querySelector(sel)).backgroundColor !== was, [`${SCRIPT} + dc-script-field .cm-editor`, light]);
    await page.evaluate((sel) => { window.scriptField = document.querySelector(sel); window.scriptCode = window.scriptField.code; }, `${SCRIPT} + dc-script-field`);
    await page.locator(`${MODAL} [data-bs-dismiss=modal]`).first().click();
    await page.waitForFunction(() => !window.scriptField.isConnected);
    const left = await page.evaluate(() => ({ code: window.scriptField.code, dom: window.scriptCode.dom.isConnected, editors: document.querySelectorAll(".cm-editor").length }));
    await page.emulateMedia({ colorScheme: null });
    assert(left.code === null && !left.dom && !left.editors, `the dialog left ${JSON.stringify(left)}`);
    const was = await page.evaluate(() => localStorage.getItem("dc-editor-settings"));
    await page.evaluate(() => localStorage.setItem("dc-editor-settings", JSON.stringify({ font_size: 20, indent: "2spaces" })));
    await page.goto(SETTINGS, { waitUntil: "domcontentloaded" });
    await writeScript(page, POST, "#!/bin/sh");
    await page.keyboard.press("Tab");
    const size = await page.locator(editorOf(POST)).evaluate((el) => getComputedStyle(el).fontSize);
    await page.evaluate((value) => (value === null ? localStorage.removeItem("dc-editor-settings") : localStorage.setItem("dc-editor-settings", value)), was);
    assert(size === "20px" && await page.inputValue(POST) === "  #!/bin/sh", `it stands at ${size} with ${JSON.stringify(await page.inputValue(POST))}`);
  });

  await run("the post script is written, refused and stored through the editor", async () => {
    await page.goto(SETTINGS, { waitUntil: "domcontentloaded" });
    await writeScript(page, POST, "echo no");
    await savePost(page, "not saved");
    await page.locator(editorOf(POST)).waitFor();
    assert(await page.inputValue(POST) === "echo no" && await page.locator(editorOf(POST)).innerText() === "echo no", "the refused script was lost");
    await writeScript(page, POST, LONG);
    await savePost(page, "Settings saved.");
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.locator(editorOf(POST)).waitFor();
    assert(await page.inputValue(POST) === LONG, "another script is stored");
    await writeScript(page, POST, "");
    await savePost(page, "Settings saved.");
    await page.locator(editorOf(POST)).waitFor();
    assert(await page.inputValue(POST) === "" && await page.locator(`${editorOf(POST)} .cm-placeholder`).innerText() === "#!/usr/bin/env bash\nset -euo pipefail", "an empty save does not delete it");
  });

  const swipe = async (x, y, dy) => {
    const touch = (type, at) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y: at }] });
    await touch("touchStart", y);
    for (let i = 1; i <= 12; i++) {
      await touch("touchMove", y + (dy * i) / 12);
      await sleep(16);
    }
    await touch("touchEnd");
    await sleep(600);
  };

  await run("on the phone it grows to a limit, scrolls inside, then hands the swipe to the dialog", async () => {
    await dialog(phone);
    await writeScript(phone, SCRIPT, "#!/bin/sh\n", { touch: true });
    const low = (await scriptLook(phone, SCRIPT)).height;
    await writeScript(phone, SCRIPT, LONG, { touch: true });
    const high = (await scriptLook(phone, SCRIPT)).height;
    assert(low > 140 && low < 200 && high > 400 && high <= 507, `it stands ${low}px and ${high}px high`);
    assert(!await phone.locator("[data-script-keys]").isVisible(), "a phone is told about Tab");
    const attrs = await phone.locator(editorOf(SCRIPT)).evaluate((el) => ["autocorrect", "autocapitalize", "spellcheck", "writingsuggestions"].map((name) => el.getAttribute(name)).join());
    assert(attrs === "off,off,false,false", `the phone may correct: ${attrs}`);
    await phone.keyboard.press("Control+Home");
    // The editor follows the caret in a later frame. Read before that, the script still stands at its end.
    await phone.waitForFunction((sel) => document.querySelector(`${sel} + dc-script-field .cm-scroller`).scrollTop === 0, SCRIPT);
    const places = () => phone.evaluate((sel) => {
      const scroller = document.querySelector(`${sel} + dc-script-field .cm-scroller`);
      return { inner: Math.round(scroller.scrollTop), end: scroller.scrollHeight - scroller.clientHeight, form: Math.round(document.querySelector(".modal.show .modal-body").scrollTop), wide: document.querySelector(".modal.show .modal-body").scrollWidth };
    }, SCRIPT);
    await phone.locator(`${SCRIPT} + dc-script-field`).evaluate((el) => el.scrollIntoView({ block: "center" }));
    const before = await places();
    assert(before.wide <= 390, `the form is ${before.wide}px wide`);
    await swipe(200, 560, -250);
    const inside = await places();
    assert(inside.inner > before.inner + 100 && inside.form === before.form, `inside ${JSON.stringify([before, inside])}`);
    // A swipe that still scrolls inside stays there to its end, the next one goes on.
    let past = inside;
    for (let i = 0; i < 8 && past.inner < past.end; i++) {
      await swipe(200, 560, -250);
      past = await places();
    }
    assert(past.form === before.form, "the form moved before the script's end");
    await swipe(200, 560, -250);
    past = await places();
    assert(past.form > inside.form + 100, `past the end ${JSON.stringify([inside, past])}`);
  });

  await run("over a played keyboard the line typed in stays visible in both places", async () => {
    const seen = async (field, where) => {
      await phone.evaluate(() => {
        Object.defineProperty(window.visualViewport, "height", { configurable: true, get: () => 508 });
        window.visualViewport.dispatchEvent(new Event("resize"));
      });
      for (const [keys, text] of [["Control+Home", "#"], ["Control+End", "\n\n\necho end"]]) {
        await phone.keyboard.press(keys);
        await phone.keyboard.type(text);
        await sleep(300);
        const caret = await phone.locator(`${field} + dc-script-field .cm-cursor-primary`).evaluate((el) => {
          const box = el.getBoundingClientRect();
          const middle = document.elementFromPoint(box.left + 1, (box.top + box.bottom) / 2);
          return { top: Math.round(box.top), bottom: Math.round(box.bottom), shown: !!middle?.closest(".cm-editor") };
        });
        assert(caret.bottom <= 508 && caret.top >= 0 && caret.shown, `${where}, ${keys}: the caret is at ${JSON.stringify(caret)}`);
      }
      await phone.evaluate(() => { delete window.visualViewport.height; window.visualViewport.dispatchEvent(new Event("resize")); });
    };
    await phone.locator(editorOf(SCRIPT)).tap();
    await seen(SCRIPT, "the dialog");
    await phone.goto(SETTINGS, { waitUntil: "domcontentloaded" });
    await writeScript(phone, POST, LONG, { touch: true });
    await seen(POST, "the settings");
  });

  for (const context of contexts) await context.close();
  await page.goto(SETTINGS, { waitUntil: "domcontentloaded" });
  await page.evaluate(async (ids) => {
    const send = (url, fields) => fetch(url, { method: "POST", body: new URLSearchParams({ csrf_token: document.querySelector('meta[name="csrf-token"]').content, ...fields }), headers: { Accept: "application/json" } });
    await send("/settings/projects/worktrees", { post_script: "" });
    for (const id of ids) await send("/triggers", { form: "remove", id });
  }, made);
});
