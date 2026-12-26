const L = require("./lib");
const { assert, BASE, sleep } = L;

// A long paste into an assistant's message box becomes a file
// (`@dc/paste-file`, `@dc/assistant-attach`, `paste-file-chars` on
// dc-assistant), chromium. Settings › Assistants › Thread: bounds and default
// named (500 to 32768, 7500), values outside refused by the field and by the
// server (422 at the field), a save holds. Over the threshold a real paste (clipboard,
// Ctrl+V) leaves the box as it was and puts one pasted-text-<date>-<time>.txt
// into the tray with a hint. A paste at the threshold (in code points, an
// emoji is one) and typed text land in the box. Two pastes are two files, the
// cross removes one, the draft keeps the other through a reload. Sent, the
// fake claude gets the path (ECHO_ANSWER) and the file serves exactly the
// pasted bytes. A paste that would push the message past 32 KiB becomes a
// file, one past the upload limit gets the upload error and lands nowhere, a
// picture beside its text attaches alone. An editor tab does it in its own
// tray, a 390px phone with a tap, a paste and a tap on send. Switched off, a
// long paste lands in the box and the composer carries no threshold. The run
// puts the setting back to its default and deletes its assistants and project.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH for the fake
// claude, a scratch HOME).

const INPUT = "[data-assistant-input]";
const CHIPS = "[data-assistant-attachments] [data-assistant-attachment]";
const FIELD = "#settings-paste-assistant-chars";
const SWITCH = '#settings-paste-file input[type="checkbox"][name="paste_assistant"]';
const NAME = /^pasted-text-\d{8}-\d{6}(-\d+)?\.txt$/;
const HINT = "Pasted as a file.";
const TEXT = "Grüße aus Köln 😀 漢字\nzweite Zeile mit Tab\tund Ende\n";

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64",
);

const codePoints = (head, n) => head + "a".repeat(n - [...head].length);

L.runFeature("ASSISTANT-PASTE", async ({ engine, browser, page, run, bag }) => {
  const made = [];
  let project = "";

  const postJSON = (p, path, body) => p.evaluate(async ({ path, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    const text = await res.text();
    if (!res.ok) throw new Error(`${path} answered ${res.status}: ${text.slice(0, 160)}`);
    return JSON.parse(text || "{}");
  }, { path, body });

  const newAssistant = async (p) => {
    const { id } = await postJSON(p, "/assistants/new", { form: "new", coder: "claude" });
    made.push(id);
    return id;
  };

  const open = async (p, id) => {
    await p.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    await p.waitForSelector(`dc-assistant[assistant-id="${id}"] ${INPUT}`, { state: "visible", timeout: 15000 });
    await p.waitForFunction(() => customElements.get("dc-assistant"), null, { timeout: 15000 });
    await sleep(300);
  };

  const paste = async (p, text, input = INPUT) => {
    assert(await p.evaluate((t) => navigator.clipboard.writeText(t).then(() => true, () => false), text), "the clipboard took no text");
    await p.focus(input);
    await p.keyboard.press("ControlOrMeta+V");
  };

  const pasteEvent = (p, { text, file }) => p.evaluate(({ text, file }) => {
    const dt = new DataTransfer();
    if (file) dt.items.add(new File([Uint8Array.from(atob(file.base64), (c) => c.charCodeAt(0))], file.name, { type: file.type }));
    if (text) dt.setData("text/plain", text);
    const box = document.querySelector("[data-assistant-input]");
    box.focus();
    return box.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, { text, file });

  const chips = (p, host = "") => p.$$eval(`${host} ${CHIPS}`, (nodes) => nodes.map((n) => ({ name: n.getAttribute("data-assistant-attachment"), done: !!n.querySelector("[data-assistant-attachment-remove]") })));
  const waitChips = async (p, count, host = "") => {
    await p.waitForFunction(({ sel, count }) => {
      const nodes = [...document.querySelectorAll(sel)];
      return nodes.length === count && nodes.every((n) => n.querySelector("[data-assistant-attachment-remove]"));
    }, { sel: `${host} ${CHIPS}`, count }, { timeout: 20000 });
    return chips(p, host);
  };
  const clearTray = async (p) => {
    for (const chip of await chips(p)) await p.click(`[data-assistant-attachment-remove="${chip.name}"]`);
    await waitChips(p, 0);
  };
  const toast = (p, text) => p.waitForFunction((t) => [...document.querySelectorAll("[data-dc-toasts] .toast")].some((n) => {
    const r = n.getBoundingClientRect();
    return n.textContent.includes(t) && r.width > 0 && r.height > 0 && getComputedStyle(n).visibility !== "hidden";
  }), text, { timeout: 8000 });
  const box = (p) => p.inputValue(INPUT);

  const saveSettings = async (p) => {
    await Promise.all([
      p.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/settings/assistant/thread", { timeout: 10000 }),
      p.click('#settings-assistant-thread button[type="submit"]'),
    ]);
    await sleep(400);
  };
  const setThreshold = async (p, { on, chars }) => {
    await p.goto(`${BASE}/settings/assistant/thread`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    if ((await p.isChecked(SWITCH)) !== on) await p.click(SWITCH);
    await p.fill(FIELD, String(chars));
    await saveSettings(p);
    await p.goto(`${BASE}/settings/assistant/thread`, { waitUntil: "domcontentloaded" });
    assert(await p.isChecked(SWITCH) === on && await p.inputValue(FIELD) === String(chars), `the setting reads ${await p.isChecked(SWITCH)} ${await p.inputValue(FIELD)}`);
  };

  try {
    await run("Settings › Assistants › Thread: the threshold names its bounds and default, the field and the server refuse what lies outside, a save holds", async () => {
      await page.goto(`${BASE}/settings/assistant/thread`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      const field = await page.$eval(FIELD, (f) => ({ value: f.value, min: f.min, max: f.max, required: f.required }));
      assert(JSON.stringify(field) === JSON.stringify({ value: "7500", min: "500", max: "32768", required: true }), `the field reads ${JSON.stringify(field)}`);
      assert(await page.isChecked(SWITCH), "the switch is off by default");
      const hint = (await page.textContent("#settings-paste-file .form-text")).replace(/\s+/g, " ");
      assert(hint.includes("Between 500 and 32768, 7500 by default.") && hint.includes("32768 bytes"), `the bounds are not named: ${hint}`);

      let posts = 0;
      const count = (r) => { if (r.method() === "POST" && new URL(r.url()).pathname === "/settings/assistant/thread") posts += 1; };
      page.on("request", count);
      for (const value of ["499", "32769"]) {
        await page.fill(FIELD, value);
        await page.click('#settings-assistant-thread button[type="submit"]');
        await sleep(400);
        assert(!(await page.$eval(FIELD, (f) => f.validity.valid)), `the field let ${value} through`);
      }
      page.off("request", count);
      assert(posts === 0, `the field posted an out of range value ${posts} times`);

      await page.$eval("#settings-assistant-thread", (f) => { f.noValidate = true; });
      await page.fill(FIELD, "40000");
      const [answer] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/settings/assistant/thread", { timeout: 10000 }),
        page.click('#settings-assistant-thread button[type="submit"]'),
      ]);
      assert(answer.status() === 422, `the server took 40000 with ${answer.status()}`);
      await page.waitForSelector("#settings-paste-assistant-chars-error", { state: "visible", timeout: 8000 });
      const refused = await page.evaluate(() => {
        const f = document.querySelector("#settings-paste-assistant-chars");
        const e = document.querySelector("#settings-paste-assistant-chars-error");
        const r = e.getBoundingClientRect();
        return { value: f.value, invalid: f.classList.contains("is-invalid"), error: e.textContent.trim(), shown: r.width > 0 && r.height > 0 && getComputedStyle(e).display !== "none" };
      });
      assert(refused.value === "40000" && refused.invalid && refused.shown && refused.error === "Between 500 and 32768 characters.", `the refusal reads ${JSON.stringify(refused)}`);
      await page.goto(`${BASE}/settings/assistant/thread`, { waitUntil: "domcontentloaded" });
      assert(await page.inputValue(FIELD) === "7500", "the refused value was stored");

      await setThreshold(page, { on: true, chars: 1000 });
      return "500 to 32768, 7500 by default, 499 and 32769 kept by the field, 40000 answered 422 at the field, 1000 saved";
    });

    const id = await newAssistant(page);
    await open(page, id);

    await run("desktop: a paste over the threshold leaves the box as typed and lands as one file in the tray, with a hint", async () => {
      assert(await page.getAttribute("dc-assistant", "paste-file-chars") === "1000", "the composer did not get the threshold");
      await page.click(INPUT);
      await page.keyboard.type("keep me ");
      await paste(page, codePoints(TEXT, 1001));
      const [chip] = await waitChips(page, 1);
      assert(NAME.test(chip.name), `the file is named ${chip.name}`);
      assert(await box(page) === "keep me ", `the box reads ${JSON.stringify((await box(page)).slice(0, 40))}`);
      await toast(page, HINT);
      return chip.name;
    });

    await run("desktop: a paste at the threshold, counted in characters, lands in the box", async () => {
      const text = codePoints("😀 ä ", 1000);
      assert(text.length === 1001, `the text is ${text.length} UTF-16 units`);
      await paste(page, text);
      await sleep(600);
      assert(await box(page) === `keep me ${text}`, "the paste did not land in the box");
      assert((await chips(page)).length === 1, "a paste at the threshold became a file");
      await page.fill(INPUT, "keep me ");
    });

    await run("desktop: text put in without a paste stays text however long", async () => {
      await page.focus(INPUT);
      await page.keyboard.press("End");
      await page.keyboard.insertText("b".repeat(1500));
      await sleep(500);
      assert(await box(page) === `keep me ${"b".repeat(1500)}`, "typed text did not stay in the box");
      assert((await chips(page)).length === 1, "typed text became a file");
      await page.fill(INPUT, "keep me ");
    });

    await run("desktop: two pastes are two files, the cross takes one off, the draft keeps the other through a reload", async () => {
      await paste(page, codePoints(TEXT, 1200));
      await waitChips(page, 2);
      await paste(page, codePoints(TEXT, 1300));
      const names = (await waitChips(page, 3)).map((c) => c.name);
      assert(new Set(names).size === 3 && names.every((n) => NAME.test(n)), `the files are named ${names.join(", ")}`);
      await page.click(`[data-assistant-attachment-remove="${names[1]}"]`);
      await waitChips(page, 2);
      await sleep(800);
      await open(page, id);
      const kept = await waitChips(page, 2);
      assert(JSON.stringify(kept.map((c) => c.name)) === JSON.stringify([names[0], names[2]]), `the draft brought back ${kept.map((c) => c.name).join(", ")}`);
      assert(await box(page) === "keep me ", `the draft's box reads ${JSON.stringify(await box(page))}`);
      await clearTray(page);
      return names.join(", ");
    });

    await run("desktop: sent, the assistant gets the file's path and the file holds exactly the pasted text", async () => {
      const text = codePoints(TEXT, 1001);
      await paste(page, text);
      const [chip] = await waitChips(page, 1);
      await page.fill(INPUT, "ECHO_ANSWER");
      await page.click("[data-assistant-send]");
      await page.waitForFunction((name) => [...document.querySelectorAll('[data-assistant-message][data-role="assistant"] [data-assistant-text]')]
        .some((n) => n.textContent.includes(`/${name}`)), chip.name, { timeout: 30000 });
      const link = `[data-assistant-message][data-role="user"] a[data-assistant-file="${chip.name}"]`;
      await page.waitForSelector(link, { state: "visible", timeout: 10000 });
      const served = await page.$eval(link, async (a) => new TextDecoder("utf-8", { fatal: true }).decode(await (await fetch(a.href)).arrayBuffer()));
      assert(served === text, `the file serves ${served.length} units starting ${JSON.stringify(served.slice(0, 40))}`);
      assert((await chips(page)).length === 0, "the tray kept the sent file");
      return `${chip.name}, ${Buffer.byteLength(text)} bytes`;
    });

    await run("desktop: a paste under the threshold that would push the message past its limit becomes a file", async () => {
      const typed = "w".repeat(32700);
      await page.fill(INPUT, typed);
      await paste(page, "x".repeat(200));
      await waitChips(page, 1);
      assert(await box(page) === typed, "the box changed");
      await clearTray(page);
      await page.fill(INPUT, "");
    });

    await run("desktop: a text past the upload limit gets the upload error and lands nowhere", async () => {
      const limit = Number(await page.getAttribute("dc-assistant", "max-file-bytes"));
      assert(limit > 0, "the composer names no upload limit");
      await page.fill(INPUT, "keep me ");
      await page.evaluate((n) => {
        const dt = new DataTransfer();
        dt.setData("text/plain", "z".repeat(n));
        const area = document.querySelector("[data-assistant-input]");
        area.focus();
        area.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
      }, limit + 1);
      await toast(page, "is too large.");
      await sleep(300);
      assert((await chips(page)).length === 0, "a file past the limit stands in the tray");
      assert(await box(page) === "keep me ", "the box changed");
      await page.fill(INPUT, "");
      return `${limit + 1} bytes`;
    });

    await run("desktop: a clipboard holding a picture beside its text attaches the picture alone", async () => {
      const prevented = !(await pasteEvent(page, { text: codePoints(TEXT, 2000), file: { name: "shot.png", type: "image/png", base64: PNG.toString("base64") } }));
      const [chip] = await waitChips(page, 1);
      assert(prevented && chip.name === "shot.png", `the tray holds ${chip.name}`);
      assert(await box(page) === "", "the text landed in the box");
      await clearTray(page);
    });

    await run("phone: a tap into the box and a long paste land the file in the tray, a tap on the send sends it", async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
      await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE }).catch(() => {});
      const mp = await ctx.newPage();
      L.wirePage(mp, bag);
      try {
        await L.login(mp);
        await open(mp, id);
        await mp.tap(INPUT);
        await mp.keyboard.type("Phone ");
        await paste(mp, codePoints(TEXT, 1500));
        const [chip] = await waitChips(mp, 1);
        assert(await box(mp) === "Phone ", `the box reads ${JSON.stringify(await box(mp))}`);
        await toast(mp, HINT);
        const tray = await mp.$eval("[data-assistant-attachments]", (n) => { const r = n.getBoundingClientRect(); return { left: r.left, right: r.right, height: r.height }; });
        assert(tray.left >= 0 && tray.right <= 390 && tray.height > 0, `the tray stands outside the phone: ${JSON.stringify(tray)}`);
        await mp.tap("[data-assistant-send]");
        await mp.waitForSelector(`[data-assistant-message][data-role="user"] a[data-assistant-file="${chip.name}"]`, { state: "visible", timeout: 15000 });
        return chip.name;
      } finally {
        await ctx.close();
      }
    });

    await run("editor: an assistant tab turns a long paste into a file in its own tray", async () => {
      project = `zzpaste-${engine}-${Date.now().toString(36)}`;
      await L.createProject(page, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      const read = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/editor", { timeout: 10000 }).catch(() => null);
      await page.keyboard.press("Control+i");
      await read;
      await page.waitForSelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      const host = `.editor-assistant-box dc-assistant[tab][assistant-id="${id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      assert(await page.getAttribute(host, "paste-file-chars") === "1000", "the tab's composer did not get the threshold");
      await page.click(`${host} ${INPUT}`);
      await page.keyboard.type("tab ");
      await paste(page, codePoints(TEXT, 1001), `${host} ${INPUT}`);
      const [chip] = await waitChips(page, 1, host);
      assert(NAME.test(chip.name), `the tab's file is named ${chip.name}`);
      assert(await page.inputValue(`${host} ${INPUT}`) === "tab ", "the tab's box changed");
      await page.click(`${host} [data-assistant-attachment-remove="${chip.name}"]`);
      await waitChips(page, 0, host);
      await page.fill(`${host} ${INPUT}`, "");
      await sleep(500);
      return chip.name;
    });

    await run("switched off, a long paste lands in the box and the composer carries no threshold", async () => {
      await setThreshold(page, { on: false, chars: 1000 });
      await open(page, id);
      assert(!(await page.$("dc-assistant[paste-file-chars]")), "the composer still carries a threshold");
      const text = codePoints(TEXT, 5000);
      await page.fill(INPUT, "");
      await paste(page, text);
      await sleep(600);
      assert(await box(page) === text, "the paste did not land in the box");
      assert((await chips(page)).length === 0, "a paste became a file while switched off");
      await page.fill(INPUT, "");
    });
  } finally {
    await setThreshold(page, { on: true, chars: 7500 }).catch(() => {});
    for (const id of made) await postJSON(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    if (project) await L.deleteProject(page, project).catch(() => {});
  }
});
