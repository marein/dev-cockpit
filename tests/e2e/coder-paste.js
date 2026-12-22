const L = require("./lib");
const { assert, BASE, sleep, modalShown } = L;

// A long paste into a coder becomes a file through its files dialog
// (`@dc/paste-file`, `coder-file-upload` taking the `terminal-paste` offer of
// `terminal-input`, `data-paste-file-chars` and `data-paste-file-bytes`),
// chromium. Settings › General: the coders' field beside the assistants',
// bounds and default named (500 to 16000, 7500), values outside refused by
// the field and by the server (422 at the field), a save holds. Over the
// threshold a real paste on the terminal (Ctrl+Shift+V, Ctrl+V is ^V in a
// Linux terminal) uploads one pasted-text-<date>-<time>.txt holding exactly
// the pasted bytes, its path goes in as one paste item and none of the text,
// the dialog closes with a hint and the terminal has the focus. A paste at
// the threshold (in code points) goes in as text, under it one over 16000
// bytes becomes a file. Typed text stays text, two pastes are two files. A
// claude coder before its first message and a text past the upload limit get
// the upload error, nothing reaches the terminal. A file beside a long text
// uploads alone. A split's pane and an editor tab paste into their own coder.
// On a 390px phone the Paste button does the same, a short paste goes in as
// text and the cursor input has the focus after. A shell keeps a long paste
// as text, and so does switched off, where the dialog carries no threshold.
// The run puts the setting back to its default and deletes its coders, shell
// and project.
//
// Instance: like coders.js's (a coder CLI on the host, a scratch HOME).

const FIELD = "#settings-paste-coder-chars";
const SWITCH = '#settings-paste-file input[type="checkbox"][name="paste_coder"]';
const NAME = /^pasted-text-\d{8}-\d{6}(-\d+)?\.txt$/;
const HINT = "Pasted as a file.";
const TEXT = "Grüße aus Köln 😀 漢字\nzweite Zeile mit Tab\tund Ende\n";

const codePoints = (head, n) => head + "a".repeat(n - [...head].length);

L.runFeature("CODER-PASTE", async ({ browser, page, run, bag }) => {
  const tag = Date.now().toString(36);
  const project = `zzcpaste-${tag}`;
  const coders = [];
  let shellUrl = "";

  const traffic = (p) => {
    const inputs = [];
    const uploads = [];
    const watch = (r) => {
      if (r.method() !== "POST") return;
      const path = new URL(r.url()).pathname;
      if (/\/input$/.test(path)) inputs.push({ path, body: JSON.parse(r.postData() || "{}") });
      if (/^\/coders\/[^/]+\/files$/.test(path)) uploads.push(path);
    };
    p.on("request", watch);
    return { inputs, uploads, stop: () => p.off("request", watch) };
  };
  const pasted = (t) => t.inputs.flatMap((i) => (i.body.items || []).map((item) => item.paste).filter((v) => v !== undefined));

  const toast = (p, text) => p.waitForFunction((t) => [...document.querySelectorAll("[data-dc-toasts] .toast")].some((n) => {
    const r = n.getBoundingClientRect();
    return n.textContent.includes(t) && r.width > 0 && r.height > 0 && getComputedStyle(n).visibility !== "hidden";
  }), text, { timeout: 10000 });
  const dialogGone = (p, id) => p.waitForFunction((i) => {
    const m = document.getElementById(i);
    return m && !m.classList.contains("show") && getComputedStyle(m).display === "none";
  }, id, { timeout: 10000 });

  const openCoder = async (p, id) => {
    await p.goto(`${BASE}/coders/${id}`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    await p.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
    await p.waitForFunction(() => customElements.get("coder-file-upload") && customElements.get("terminal-input"), null, { timeout: 15000 });
    await sleep(800);
  };
  const clip = async (p, text) => assert(await p.evaluate((t) => navigator.clipboard.writeText(t).then(() => true, () => false), text), "the clipboard took no text");
  const pasteKeys = async (p, text, scope = "#terminal") => {
    await clip(p, text);
    await p.click(`${scope} .xterm-screen`);
    await p.waitForFunction((s) => document.activeElement?.matches(".xterm-helper-textarea") && !!document.activeElement.closest(s), scope, { timeout: 4000 });
    await p.keyboard.press(process.platform === "darwin" ? "Meta+V" : "Control+Shift+V");
  };
  // The word a row's Insert puts in, read off the dialog that listed the file.
  const word = (p, dialog, name) => p.getAttribute(`#${dialog} [data-coder-file="${name}"] [data-insert-file-path]`, "data-insert-file-path");
  const newest = (p, dialog) => p.evaluate((d) => [...document.querySelectorAll(`#${d} [data-coder-file]`)].map((n) => n.getAttribute("data-coder-file")), dialog);
  const body = (p, id, name) => p.evaluate(async ([i, n]) => {
    const res = await fetch(`/coders/${i}/files/download?name=${encodeURIComponent(n)}`);
    return new TextDecoder().decode(await res.arrayBuffer());
  }, [id, name]);

  // landsAsFile waits for one pasted text to have gone up and its path in:
  // the dialog stands, lists the new file and closes with the hint.
  const landsAsFile = async (p, t, { id, dialog = "coder-files-modal", before = [] }) => {
    await modalShown(p, dialog);
    await p.waitForFunction(([d, b]) => [...document.querySelectorAll(`#${d} [data-coder-file]`)].some((n) => /^pasted-text-/.test(n.getAttribute("data-coder-file")) && !b.includes(n.getAttribute("data-coder-file"))), [dialog, before], { timeout: 15000 });
    await dialogGone(p, dialog);
    await toast(p, HINT);
    const name = (await newest(p, dialog)).find((n) => NAME.test(n) && !before.includes(n));
    assert(name, `no pasted-text file was listed: ${JSON.stringify(await newest(p, dialog))}`);
    const w = await word(p, dialog, name);
    const launch = await L.launchOf(page, id);
    await sleep(500);
    assert(JSON.stringify(t.uploads) === JSON.stringify([`/coders/${launch}/files`]), `the uploads went to ${JSON.stringify(t.uploads)}`);
    assert(JSON.stringify(t.inputs.map((i) => i.path)) === JSON.stringify([`/coders/${launch}/input`]) && JSON.stringify(pasted(t)) === JSON.stringify([` ${w} `]), `the coder got ${JSON.stringify(t.inputs)}, wanted the path ${w}`);
    return name;
  };

  const saveGeneral = async (p) => {
    await Promise.all([
      p.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/settings/general", { timeout: 10000 }),
      p.click('#settings-general button[type="submit"]'),
    ]);
    await sleep(400);
  };
  const setThreshold = async (p, { on, chars }) => {
    await p.goto(`${BASE}/settings/general`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(p);
    if ((await p.isChecked(SWITCH)) !== on) await p.click(SWITCH);
    await p.fill(FIELD, String(chars));
    await saveGeneral(p);
    await p.goto(`${BASE}/settings/general`, { waitUntil: "domcontentloaded" });
    assert(await p.isChecked(SWITCH) === on && await p.inputValue(FIELD) === String(chars), `the setting reads ${await p.isChecked(SWITCH)} ${await p.inputValue(FIELD)}`);
  };
  const newCoder = async (name) => {
    const url = await L.createSession(page, project, name);
    const id = new URL(url).pathname.split("/").pop();
    coders.push(id);
    return id;
  };

  try {
    await L.createProject(page, project);

    await run("Settings › General: the coders' threshold stands beside the assistants', names its bounds and default, the field and the server refuse what lies outside, a save holds", async () => {
      await page.goto(`${BASE}/settings/general`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      const field = await page.$eval(FIELD, (f) => ({ value: f.value, min: f.min, max: f.max, required: f.required }));
      assert(JSON.stringify(field) === JSON.stringify({ value: "7500", min: "500", max: "16000", required: true }), `the field reads ${JSON.stringify(field)}`);
      assert(await page.isChecked(SWITCH), "the switch is off by default");
      const hint = (await page.textContent(`#settings-paste-file .col-lg-6:has(${FIELD}) .form-text`)).replace(/\s+/g, " ");
      assert(hint.includes("Between 500 and 16000, 7500 by default.") && hint.includes("over 16000 bytes"), `the bounds are not named: ${hint}`);
      const boxes = await page.evaluate(() => ["#settings-paste-assistant-chars", "#settings-paste-coder-chars"].map((s) => { const r = document.querySelector(s).getBoundingClientRect(); return { top: Math.round(r.top), left: r.left, right: r.right }; }));
      assert(Math.abs(boxes[0].top - boxes[1].top) <= 2 && boxes[1].left > boxes[0].right, `the two thresholds do not stand side by side: ${JSON.stringify(boxes)}`);

      let posts = 0;
      const count = (r) => { if (r.method() === "POST" && new URL(r.url()).pathname === "/settings/general") posts += 1; };
      page.on("request", count);
      for (const value of ["499", "16001"]) {
        await page.fill(FIELD, value);
        await page.click('#settings-general button[type="submit"]');
        await sleep(400);
        assert(!(await page.$eval(FIELD, (f) => f.validity.valid)), `the field let ${value} through`);
      }
      page.off("request", count);
      assert(posts === 0, `the browser posted ${posts} refused values`);

      await page.$eval("#settings-general", (f) => { f.noValidate = true; });
      await page.fill(FIELD, "16001");
      const [res] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/settings/general", { timeout: 10000 }),
        page.click('#settings-general button[type="submit"]'),
      ]);
      assert(res.status() === 422, `the server answered ${res.status()}`);
      await page.waitForSelector(`${FIELD}.is-invalid`, { timeout: 8000 });
      assert(await page.inputValue(FIELD) === "16001", "the refused value is gone from the field");
      const error = (await page.textContent(`${FIELD} ~ .invalid-feedback`)).trim();
      assert(error === "Between 500 and 16000 characters.", `the error reads ${error}`);
      assert(!(await page.$("#settings-paste-assistant-chars.is-invalid")), "the assistants' field is marked too");
      await setThreshold(page, { on: true, chars: 600 });
    });

    const id = await newCoder(`paste-${tag.slice(-4)}`);

    await run("desktop: a paste over the threshold on the terminal goes up as one file, its path goes in, never the text, the terminal has the focus", async () => {
      await openCoder(page, id);
      assert(await page.getAttribute("#coder-files-modal [data-coder-file-upload-form]", "data-paste-file-chars") === "600", "the dialog did not get the threshold");
      const text = codePoints(TEXT, 601);
      const t = traffic(page);
      try {
        await pasteKeys(page, text);
        const name = await landsAsFile(page, t, { id });
        assert(await body(page, id, name) === text, "the file does not hold exactly the pasted text");
        await page.waitForFunction(() => document.activeElement?.matches(".xterm-helper-textarea"), null, { timeout: 4000 });
        return name;
      } finally {
        t.stop();
      }
    });

    await run("desktop: a paste at the threshold, counted in code points, goes in as one paste", async () => {
      const text = codePoints(TEXT, 600);
      const t = traffic(page);
      try {
        await pasteKeys(page, text);
        for (let i = 0; i < 30 && pasted(t).length === 0; i += 1) await sleep(100);
        await sleep(600);
        assert(JSON.stringify(pasted(t)) === JSON.stringify([text]) && t.uploads.length === 0, `the coder got ${JSON.stringify(t.inputs).slice(0, 200)} and ${t.uploads.length} uploads`);
      } finally {
        t.stop();
      }
    });

    await run("desktop: text put in without a paste stays text however long", async () => {
      const t = traffic(page);
      try {
        await page.click("#terminal .xterm-screen");
        await page.keyboard.insertText("x".repeat(700));
        await page.keyboard.type("typed");
        await sleep(1200);
        const raw = t.inputs.flatMap((i) => (i.body.items || []).map((item) => item.raw || "")).join("");
        assert(raw === `${"x".repeat(700)}typed`, `the coder got ${raw.length} raw characters`);
        assert(pasted(t).length === 0 && t.uploads.length === 0, "typed text went up as a file");
      } finally {
        t.stop();
      }
    });

    await run("desktop: two pastes in a row are two files", async () => {
      const names = [];
      for (const n of [700, 701]) {
        const t = traffic(page);
        try {
          const before = await newest(page, "coder-files-modal");
          await pasteKeys(page, codePoints(TEXT, n));
          names.push(await landsAsFile(page, t, { id, before }));
        } finally {
          t.stop();
        }
      }
      assert(names[0] !== names[1], `both pastes wrote ${names[0]}`);
      assert(await body(page, id, names[0]) === codePoints(TEXT, 700) && await body(page, id, names[1]) === codePoints(TEXT, 701), "a paste lost its text");
      return names.join(", ");
    });

    await run("desktop: a claude coder before its first message keeps no files, a long paste gets the upload error and nothing reaches the terminal", async () => {
      const url = await L.createSession(page, project, `pastecl-${tag.slice(-4)}`, "claude");
      const fresh = new URL(url).pathname.split("/").pop();
      coders.push(fresh);
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await page.waitForFunction(() => customElements.get("coder-file-upload"), null, { timeout: 15000 });
      await sleep(1500);
      const text = codePoints(TEXT, 900);
      const t = traffic(page);
      try {
        await pasteKeys(page, text);
        await modalShown(page, "coder-files-modal");
        await page.waitForSelector('#coder-files-modal .coder-file-upload-item[data-error="true"]', { state: "visible", timeout: 15000 });
        await page.waitForFunction(() => [...document.querySelectorAll("#coder-files-modal .alert")].some((n) => n.textContent.includes("Session files will be available after the first message.") && n.getBoundingClientRect().height > 0), null, { timeout: 10000 });
        await sleep(800);
        assert(JSON.stringify(t.uploads) === JSON.stringify([`/coders/${await L.launchOf(page, fresh)}/files`]), `the uploads went to ${JSON.stringify(t.uploads)}`);
        assert(t.inputs.length === 0, `the terminal got ${JSON.stringify(t.inputs).slice(0, 200)}`);
        assert(await page.isVisible("#coder-files-modal .modal-content"), "the dialog closed over the error");
      } finally {
        t.stop();
      }
      await page.keyboard.press("Escape");
      await dialogGone(page, "coder-files-modal");
    });

    await run("desktop: a clipboard holding a file beside a long text uploads the file alone", async () => {
      await openCoder(page, id);
      const before = await newest(page, "coder-files-modal");
      const t = traffic(page);
      const file = `beside-${tag.slice(-4)}.txt`;
      try {
        await page.evaluate(([n, text]) => {
          const dt = new DataTransfer();
          dt.items.add(new File(["the file\n"], n, { type: "text/plain" }));
          dt.setData("text/plain", text);
          document.querySelector("#terminal .xterm-helper-textarea").dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
        }, [file, codePoints(TEXT, 3000)]);
        await modalShown(page, "coder-files-modal");
        await page.waitForSelector(`#coder-files-modal [data-coder-file="${file}"]`, { timeout: 15000 });
        await sleep(800);
        assert(t.uploads.length === 1 && t.inputs.length === 0, `the clipboard sent ${t.uploads.length} uploads and ${t.inputs.length} inputs`);
        const made = (await newest(page, "coder-files-modal")).filter((n) => !before.includes(n));
        assert(JSON.stringify(made) === JSON.stringify([file]), `the clipboard made ${JSON.stringify(made)}`);
      } finally {
        t.stop();
      }
      await page.keyboard.press("Escape");
      await dialogGone(page, "coder-files-modal");
    });

    await run("desktop: a text past the upload limit gets the upload error and nothing reaches the terminal", async () => {
      const mib = Number((await page.textContent("#coder-files-modal [data-coder-file-upload-form]")).match(/Up to (\d+) MiB/)?.[1]);
      assert(mib > 0, "the dialog names no upload limit");
      const t = traffic(page);
      try {
        await page.click("#terminal .xterm-screen");
        await page.evaluate((n) => {
          const dt = new DataTransfer();
          dt.setData("text/plain", "z".repeat(n));
          document.querySelector("#terminal .xterm-helper-textarea").dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
        }, mib * 1024 * 1024 + 1);
        await modalShown(page, "coder-files-modal");
        await page.waitForSelector('#coder-files-modal .coder-file-upload-item[data-error="true"]', { state: "visible", timeout: 30000 });
        await toast(page, "exceeds the maximum allowed size");
        await sleep(800);
        assert(t.inputs.length === 0, `the terminal got ${JSON.stringify(t.inputs).slice(0, 200)}`);
        assert(await page.isVisible("#coder-files-modal .modal-content"), "the dialog closed over the error");
      } finally {
        t.stop();
      }
      await page.keyboard.press("Escape");
      await dialogGone(page, "coder-files-modal");
      return `${mib} MiB + 1 byte`;
    });

    await run("split: the coder of the pane pasted into gets the file and the path, its neighbour nothing", async () => {
      const other = await newCoder(`pastenb-${tag.slice(-4)}`);
      const id = await newCoder(`pastesp-${tag.slice(-4)}`);
      const group = await page.evaluate(async (ids) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        const r = await fetch("/terminal-tabs/group", { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ ids }) });
        return r.json();
      }, [other, id]);
      await page.goto(`${BASE}${group.url}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`terminal-attach[terminal-id="${id}"] .xterm-screen canvas`, { timeout: 15000 });
      await page.waitForFunction(() => customElements.get("coder-file-upload"), null, { timeout: 15000 });
      await sleep(1000);
      const scope = `terminal-attach[terminal-id="${id}"]`;
      const t = traffic(page);
      try {
        const before = await newest(page, `coder-files-modal-${id}`);
        await pasteKeys(page, codePoints(TEXT, 900), scope);
        const name = await landsAsFile(page, t, { id, dialog: `coder-files-modal-${id}`, before });
        assert(!(await newest(page, `coder-files-modal-${other}`)).includes(name), "the neighbour lists the file");
        return name;
      } finally {
        t.stop();
      }
    });

    await run("editor: a coder's terminal tab takes a long paste as a file into its own coder", async () => {
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-menu]", { state: "visible", timeout: 20000 });
      await sleep(600);
      await page.click("[data-editor-menu]");
      await page.waitForSelector("[data-editor-menu-list].show", { timeout: 5000 });
      await page.click("[data-editor-term-open-item]");
      await page.waitForSelector(`[data-editor-sheet-body] [data-term-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-editor-sheet-body] [data-term-pick="${id}"]`);
      const scope = `.editor-term-box:has([data-terminal-view^="${id}-"]) terminal-attach[embedded]`;
      await page.waitForSelector(`${scope} .xterm-screen canvas`, { timeout: 20000 });
      const launch = await L.launchOf(page, id);
      await sleep(1000);
      const dialog = `coder-files-modal-${launch}`;
      const t = traffic(page);
      try {
        const before = await newest(page, dialog);
        await pasteKeys(page, codePoints(TEXT, 1200), scope);
        const name = await landsAsFile(page, t, { id, dialog, before });
        assert(await body(page, id, name) === codePoints(TEXT, 1200), "the tab's file does not hold the text");
        return name;
      } finally {
        t.stop();
      }
    });

    await run("phone: the Paste button's long paste goes up as a file, a short one goes in, the input has the focus", async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
      await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: BASE }).catch(() => {});
      const mp = await ctx.newPage();
      L.wirePage(mp, bag);
      try {
        await L.login(mp);
        await openCoder(mp, id);
        const button = ".attach-mobile [data-terminal-paste]";
        let t = traffic(mp);
        try {
          const before = await newest(mp, "coder-files-modal");
          await clip(mp, codePoints(TEXT, 1500));
          await mp.tap(button);
          const name = await landsAsFile(mp, t, { id, before });
          assert(await body(mp, id, name) === codePoints(TEXT, 1500), "the button's file does not hold the text");
          await mp.waitForFunction(() => document.activeElement?.id === "terminal-cursor-input", null, { timeout: 4000 });
        } finally {
          t.stop();
        }
        t = traffic(mp);
        try {
          await clip(mp, "short phone paste");
          await mp.tap(button);
          for (let i = 0; i < 30 && pasted(t).length === 0; i += 1) await sleep(100);
          await sleep(500);
          assert(JSON.stringify(pasted(t)) === JSON.stringify(["short phone paste"]) && t.uploads.length === 0, `the short paste went as ${JSON.stringify(t.inputs)}`);
        } finally {
          t.stop();
        }
        await mp.goto(`${BASE}/settings/general`, { waitUntil: "domcontentloaded" });
        await L.dismissUpdate(mp);
        const fit = await mp.evaluate(() => ["#settings-paste-assistant-chars", "#settings-paste-coder-chars"].map((s) => document.querySelector(s).getBoundingClientRect()).every((r) => r.left >= 0 && r.right <= 390) && document.documentElement.scrollWidth <= 390);
        assert(fit, "the thresholds do not fit the phone");
      } catch (e) {
        if (process.env.SHOTS_DIR) await mp.screenshot({ path: `${process.env.SHOTS_DIR}/coder-paste-phone.png` }).catch(() => {});
        throw e;
      } finally {
        await ctx.close();
      }
    });

    await run("a shell has no threshold, a long paste stays text", async () => {
      shellUrl = await L.createShell(page, project);
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(1000);
      assert(!(await page.$("coder-file-upload")), "a shell carries an uploader");
      const text = `echo ${"s".repeat(2500)}`;
      const t = traffic(page);
      try {
        await pasteKeys(page, text);
        for (let i = 0; i < 30 && pasted(t).length === 0; i += 1) await sleep(100);
        await sleep(400);
        assert(JSON.stringify(pasted(t)) === JSON.stringify([text]), `the shell got ${JSON.stringify(t.inputs).slice(0, 200)}`);
      } finally {
        t.stop();
      }
    });

    await run("desktop: a paste under the threshold with more bytes than the terminal takes in one paste goes up as a file", async () => {
      await setThreshold(page, { on: true, chars: 8000 });
      await openCoder(page, id);
      const text = "😀".repeat(4001);
      const t = traffic(page);
      try {
        const before = await newest(page, "coder-files-modal");
        await pasteKeys(page, text);
        const name = await landsAsFile(page, t, { id, before });
        assert(await body(page, id, name) === text, "the file does not hold the emoji");
        return `${[...text].length} characters, ${new TextEncoder().encode(text).length} bytes`;
      } finally {
        t.stop();
      }
    });

    await run("switched off, a long paste goes in as text and the dialog carries no threshold", async () => {
      await setThreshold(page, { on: false, chars: 600 });
      await openCoder(page, id);
      assert(!(await page.$("[data-coder-file-upload-form][data-paste-file-chars]")), "the dialog still carries a threshold");
      const text = codePoints(TEXT, 3000);
      const t = traffic(page);
      try {
        await pasteKeys(page, text);
        for (let i = 0; i < 30 && pasted(t).length === 0; i += 1) await sleep(100);
        await sleep(600);
        assert(JSON.stringify(pasted(t)) === JSON.stringify([text]) && t.uploads.length === 0, `switched off the coder got ${JSON.stringify(t.inputs).slice(0, 200)} and ${t.uploads.length} uploads`);
      } finally {
        t.stop();
      }
    });
  } finally {
    await setThreshold(page, { on: true, chars: 7500 }).catch(() => {});
    for (const id of coders) {
      await page.evaluate(async (i) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        await fetch(`/coders/${i}/stop`, { method: "POST", headers: { "X-CSRF-Token": token } });
        await fetch(`/coders/${i}/delete`, { method: "POST", headers: { "X-CSRF-Token": token } });
      }, id).catch(() => {});
    }
    if (shellUrl) await L.deleteShell(page, shellUrl).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
