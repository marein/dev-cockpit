const L = require("./lib");
const { BASE, assert, sleep } = L;

// Alt on a phone: the Alt toggle beside Ctrl in the coder and shell footers
// (`[data-shell-alt]`, terminal_footer.gohtml, terminal-input.js). It runs from
// terminal.js and nowhere on its own, on a 375px touch phone. The first row of
// every footer stays whole with Alt in it (boxes measured: no sideways scroll,
// one line, every label inside its button) on a shell, a coder, a split pane and
// an editor terminal tab. Alt sends the escape byte before the next character as
// `raw`, so `cat -v` in the shell reads ^[ before a letter, an uppercase letter,
// a digit and punctuation, Ctrl and Alt together read ^[^A, a second tap
// disarms, a paste goes in as a paste and disarms, and the input a phone
// keyboard sends without a key (an Unidentified keydown, a composition) takes
// Alt too. A named key takes the toggles as well, with `cat -v` under
// `stty -icanon` reading its bytes: Alt with Enter and Backspace from the
// keyboard, with the bar's Backspace, Esc and Enter and the arrow pad, Ctrl
// only with the arrows, so armed Ctrl and Enter or Backspace send the plain
// key. The toggle shows armed by aria-pressed and its green look and drops
// both after the key. In a split the toggle arms its own pane alone. Needs a
// coder CLI for the coder footer, like editor-terminal.js.

const ESC = "\u001b";
const PHONE = { width: 375, height: 812 };

const rowFits = (p, footer) => p.evaluate((sel) => {
  const scope = [...document.querySelectorAll(sel)].find((el) => el.offsetParent !== null);
  if (!scope) return { missing: sel };
  return [...scope.querySelectorAll(".attach-mobile .attach-controls")].map((row) => {
    const r = row.getBoundingClientRect();
    const items = [...row.querySelectorAll("button")].filter((b) => b.getBoundingClientRect().width > 0).map((b) => {
      const box = b.getBoundingClientRect();
      const label = b.querySelector("span, i")?.getBoundingClientRect();
      return {
        name: b.getAttribute("aria-label"),
        left: box.left, right: box.right, top: Math.round(box.top), width: box.width,
        inside: !label || (label.left >= box.left && label.right <= box.right && label.top >= box.top && label.bottom <= box.bottom),
      };
    });
    return { scroll: row.scrollWidth, client: row.clientWidth, left: r.left, right: r.right, items };
  });
}, footer);

const assertFits = (rows, where) => {
  assert(Array.isArray(rows) && rows.length === 2, `${where}: no footer rows ${JSON.stringify(rows)}`);
  for (const row of rows) {
    const off = row.items.filter((i) => i.left < row.left - 0.5 || i.right > row.right + 0.5 || !i.inside);
    const tops = new Set(row.items.map((i) => i.top));
    assert(row.scroll <= row.client && off.length === 0 && tops.size === 1, `${where}: a row overflows, wraps or cuts ${JSON.stringify(row)}`);
  }
  return rows[0].items.length;
};

const toggle = (p, scope, kind) => p.evaluate(({ scope, kind }) => {
  const b = [...document.querySelectorAll(`${scope} [data-shell-${kind}]`)].find((el) => el.offsetParent !== null);
  if (!b) return null;
  return { pressed: b.getAttribute("aria-pressed"), active: b.classList.contains("active"), bg: getComputedStyle(b).backgroundColor };
}, { scope, kind });

const tapToggle = async (p, scope, kind) => {
  await p.locator(`${scope} [data-shell-${kind}]:visible`).first().tap();
  await sleep(60);
};

const settled = async (p, scope, kind, bg) => {
  let t = null;
  for (let i = 0; i < 20; i++) {
    t = await toggle(p, scope, kind);
    if (t.bg === bg) break;
    await sleep(100);
  }
  return t;
};

const watchInput = (p) => {
  const posts = [];
  p.on("request", (r) => {
    if (/\/input$/.test(r.url()) && r.method() === "POST") {
      try { posts.push({ url: new URL(r.url()).pathname, items: JSON.parse(r.postData() || "{}").items || [] }); } catch { /* not JSON */ }
    }
  });
  return posts;
};

const settle = async (posts, done) => {
  for (let i = 0; i < 50 && !done(posts.flatMap((p) => p.items)); i++) await sleep(100);
};

const focusInput = (p, id) => p.evaluate((tid) => {
  const el = (tid && document.querySelector(`terminal-attach[terminal-id="${tid}"] #terminal-cursor-input`)) || document.getElementById("terminal-cursor-input");
  el.focus();
}, id);

const mirror = (p, id) => p.evaluate((tid) => {
  const scope = tid ? document.querySelector(`terminal-attach[terminal-id="${tid}"]`) : document;
  return scope?.querySelector(".attach-selection")?.textContent || "";
}, id);

const waitMirror = async (p, id, needle, times = 1) => {
  let text = "";
  for (let i = 0; i < 30; i++) {
    text = await mirror(p, id);
    if (text.split(needle).length - 1 >= times) return text;
    await sleep(300);
  }
  throw new Error(`the pane never read ${JSON.stringify(needle)} ${times}x: ${JSON.stringify(text.slice(-300))}`);
};

const catV = async (p, id) => {
  await focusInput(p, id);
  await p.keyboard.type("cat -v", { delay: 30 });
  await p.keyboard.press("Enter");
  await sleep(700);
};

const endCat = async (p, scope, id) => {
  await focusInput(p, id);
  await tapToggle(p, scope, "ctrl");
  await p.keyboard.type("c");
  await sleep(500);
};

const ready = async (p, id) => {
  const sel = id ? `terminal-attach[terminal-id="${id}"] .xterm-screen canvas` : "#terminal .xterm-screen canvas";
  await p.waitForSelector(sel, { timeout: 15000 });
  await p.waitForSelector(id ? `terminal-attach[terminal-id="${id}"] #terminal-cursor-input` : "#terminal-cursor-input", { state: "attached", timeout: 10000 });
  await sleep(1000);
};

module.exports = async function altChecks({ engine, browser, page, run, project, tag, bag }) {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: PHONE });
  if (engine === "chromium") await ctx.grantPermissions(["clipboard-read", "clipboard-write"]);
  const mp = await ctx.newPage();
  L.wirePage(mp, bag);
  const posts = watchInput(mp);
  const made = [];
  let coderUrl = null;
  try {
    await L.login(mp);
    await L.dismissUpdate(mp);
    const shellUrl = await L.createShell(page, project);
    made.push(shellUrl);
    await mp.goto(shellUrl, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(mp);
    await ready(mp);

    await run("phone 375: the shell footer's first row holds Esc, Tab, ^C, Ctrl, Alt, the pad, Enter and Backspace without overflow, wrap or cut", async () => {
      const count = assertFits(await rowFits(mp, ".attach-footer"), "shell");
      assert(count === 8, `the shell's first row holds ${count} buttons`);
      const names = await mp.$$eval(".attach-mobile .attach-controls:first-child button", (els) => els.map((e) => e.getAttribute("aria-label")));
      assert(names.indexOf("Alt modifier") === names.indexOf("Control modifier") + 1, `Alt does not follow Ctrl: ${names}`);
    });

    await run("phone 375: Alt arms with aria-pressed and the green look of an armed Ctrl, focuses the cursor input, a second tap disarms", async () => {
      const off = await toggle(mp, "", "alt");
      assert(off && off.pressed === "false" && !off.active, `Alt starts armed: ${JSON.stringify(off)}`);
      await tapToggle(mp, "", "ctrl");
      await sleep(400);
      const ctrl = await toggle(mp, "", "ctrl");
      await tapToggle(mp, "", "ctrl");
      await tapToggle(mp, "", "alt");
      const on = await settled(mp, "", "alt", ctrl.bg);
      assert(on.pressed === "true" && on.active && on.bg === ctrl.bg && on.bg !== off.bg, `Alt does not show armed like Ctrl: ${JSON.stringify(on)} against ${JSON.stringify({ off, ctrl })}`);
      assert(await mp.evaluate(() => document.activeElement?.id === "terminal-cursor-input"), "arming Alt left the cursor input unfocused");
      await tapToggle(mp, "", "alt");
      const again = await settled(mp, "", "alt", off.bg);
      assert(again.pressed === "false" && !again.active && again.bg === off.bg, `a second tap leaves Alt armed: ${JSON.stringify(again)}`);
    });

    await run("phone 375: Alt sends ESC before a letter, an uppercase letter, a digit and punctuation, Ctrl and Alt together ^[^A, a paste goes plain and disarms, cat -v reads it", async () => {
      await catV(mp);
      const mark = `E${tag.slice(-4)}`;
      posts.length = 0;
      const alt = async (ch) => {
        await tapToggle(mp, "", "alt");
        await mp.keyboard.type(ch);
        await sleep(80);
        const t = await toggle(mp, "", "alt");
        assert(t.pressed === "false" && !t.active, `Alt stays armed after ${ch}: ${JSON.stringify(t)}`);
      };
      for (const ch of ["m", "M", "5", ".", "?"]) await alt(ch);
      await tapToggle(mp, "", "ctrl");
      await tapToggle(mp, "", "alt");
      const both = [await toggle(mp, "", "ctrl"), await toggle(mp, "", "alt")];
      assert(both.every((t) => t.pressed === "true" && t.active), `Ctrl and Alt do not stand armed together: ${JSON.stringify(both)}`);
      await mp.keyboard.type("a");
      await sleep(80);
      const after = [await toggle(mp, "", "ctrl"), await toggle(mp, "", "alt")];
      assert(after.every((t) => t.pressed === "false" && !t.active), `a key leaves a toggle armed: ${JSON.stringify(after)}`);
      await mp.keyboard.type("x");
      await tapToggle(mp, "", "alt");
      await mp.evaluate((text) => {
        const data = new DataTransfer();
        data.setData("text/plain", text);
        document.getElementById("terminal-cursor-input").dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
      }, `P${mark}`);
      await sleep(80);
      const pasted = await toggle(mp, "", "alt");
      assert(pasted.pressed === "false" && !pasted.active, `a paste leaves Alt armed: ${JSON.stringify(pasted)}`);
      if (engine === "chromium") {
        await tapToggle(mp, "", "alt");
        await mp.evaluate((text) => navigator.clipboard.writeText(text), `B${mark}`);
        await mp.locator(".attach-mobile [data-terminal-paste]:visible").first().tap();
        await sleep(300);
        const button = await toggle(mp, "", "alt");
        assert(button.pressed === "false" && !button.active, `the Paste button leaves Alt armed: ${JSON.stringify(button)}`);
        await focusInput(mp);
      }
      await mp.keyboard.press("Enter");
      await settle(posts, (items) => items.some((i) => i.control === "enter"));
      const items = posts.flatMap((p) => p.items);
      const raw = items.map((i) => i.raw || "").join("");
      assert(raw === `${ESC}m${ESC}M${ESC}5${ESC}.${ESC}?`, `Alt went out as ${JSON.stringify(items)}`);
      assert(items.some((i) => i.control === "ctrl-alt-a"), `Ctrl and Alt went out as ${JSON.stringify(items)}`);
      const tail = engine === "chromium" ? `B${mark}` : "";
      assert(items.some((i) => i.paste === `P${mark}`) && (!tail || items.some((i) => i.paste === tail)) && items.some((i) => i.text === "x"), `the plain key or a paste went out as ${JSON.stringify(items)}`);
      await waitMirror(mp, "", `^[m^[M^[5^[.^[?^[^AxP${mark}${tail}`, 2);
      await endCat(mp, "");
    });

    await run("phone 375: Alt reaches the input a phone keyboard sends without a key, an Unidentified keydown and a composition", async () => {
      await catV(mp);
      const mark = `K${tag.slice(-4)}`;
      await tapToggle(mp, "", "alt");
      await mp.evaluate(() => {
        const el = document.getElementById("terminal-cursor-input");
        el.dispatchEvent(new KeyboardEvent("keydown", { key: "Unidentified", keyCode: 229, bubbles: true, cancelable: true }));
        el.dispatchEvent(new InputEvent("beforeinput", { inputType: "insertText", data: "k", bubbles: true, cancelable: true }));
      });
      await sleep(80);
      await tapToggle(mp, "", "alt");
      await mp.evaluate(() => {
        const el = document.getElementById("terminal-cursor-input");
        el.dispatchEvent(new CompositionEvent("compositionstart", { data: "", bubbles: true }));
        el.dispatchEvent(new InputEvent("beforeinput", { inputType: "insertCompositionText", data: "w", isComposing: true, bubbles: true, cancelable: true }));
        el.dispatchEvent(new CompositionEvent("compositionend", { data: "wo", bubbles: true }));
      });
      await sleep(80);
      const t = await toggle(mp, "", "alt");
      assert(t.pressed === "false" && !t.active, `Alt stays armed after a composition: ${JSON.stringify(t)}`);
      await mp.keyboard.type(mark);
      await mp.keyboard.press("Enter");
      await waitMirror(mp, "", `^[k^[wo${mark}`, 2);
      await endCat(mp, "");
    });

    await run("phone 375: armed toggles go with Enter, Backspace, the bar's keys and the arrow pad, Ctrl only with the arrows, both disarm after the key, cat -v reads it", async () => {
      await focusInput(mp);
      await mp.keyboard.type("stty -icanon -echo; cat -v", { delay: 30 });
      await mp.keyboard.press("Enter");
      await sleep(700);
      const mark = `N${tag.slice(-2)}`;
      posts.length = 0;
      const armedThen = async (kinds, act, what) => {
        for (const kind of kinds) await tapToggle(mp, "", kind);
        await act();
        await sleep(120);
        const t = [await toggle(mp, "", "ctrl"), await toggle(mp, "", "alt")];
        assert(t.every((x) => x.pressed === "false" && !x.active), `${kinds.join("+")} then ${what} leaves a toggle armed: ${JSON.stringify(t)}`);
      };
      const key = (name) => async () => {
        await focusInput(mp);
        await mp.keyboard.press(name);
      };
      const bar = (control) => () => mp.locator(`.attach-mobile [data-terminal-control="${control}"]:visible`).first().tap();
      const padLeft = async () => {
        const box = await mp.locator(".attach-mobile terminal-direction-pad:not([up-control]) button:visible").first().boundingBox();
        const cdp = await ctx.newCDPSession(mp);
        const x = box.x + box.width / 2;
        const y = box.y + box.height / 2;
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
        await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: x - 40, y }] });
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        await cdp.detach();
      };
      const pad = engine === "chromium";
      await mp.keyboard.type(mark);
      await armedThen(["alt"], key("Backspace"), "keyboard Backspace");
      await armedThen(["alt"], bar("backspace"), "the bar's Backspace");
      await armedThen(["ctrl"], key("Backspace"), "keyboard Backspace");
      await focusInput(mp);
      await mp.keyboard.type("z");
      await armedThen(["alt"], key("Enter"), "keyboard Enter");
      await focusInput(mp);
      await mp.keyboard.type("y");
      await armedThen(["ctrl"], key("Enter"), "keyboard Enter");
      if (pad) await armedThen(["ctrl", "alt"], padLeft, "the arrow pad");
      await armedThen(["alt"], bar("escape"), "the bar's Esc");
      await focusInput(mp);
      await mp.keyboard.type("v");
      await armedThen(["ctrl", "alt"], bar("enter"), "the bar's Enter");
      const want = ["alt-backspace", "alt-backspace", "backspace", "alt-enter", "enter", ...(pad ? ["ctrl-alt-arrow-left"] : []), "alt-escape", "alt-enter"];
      await settle(posts, (items) => items.filter((i) => i.control).length >= want.length);
      const controls = posts.flatMap((p) => p.items).filter((i) => i.control).map((i) => i.control);
      assert(JSON.stringify(controls) === JSON.stringify(want), `the named keys went out as ${JSON.stringify(controls)}, want ${JSON.stringify(want)}`);
      await waitMirror(mp, "", `${mark}^[^?^[^?^?z^[\ny\n${pad ? "^[[1;7D" : ""}^[^[v^[`);
      await endCat(mp, "");
      await mp.keyboard.type("stty sane");
      await mp.keyboard.press("Enter");
      await sleep(300);
    });

    await run("phone 375: the coder footer's first row holds nine controls with Alt whole, Alt arms and goes out as ESC to the coder", async () => {
      coderUrl = await L.createSession(page, project, `alt-${tag.slice(-5)}`);
      const id = new URL(coderUrl).pathname.split("/").pop();
      await mp.goto(coderUrl, { waitUntil: "domcontentloaded" });
      await ready(mp);
      const launch = await L.launchOf(mp, id);
      const count = assertFits(await rowFits(mp, ".attach-footer"), "coder");
      assert(count === 9, `the coder's first row holds ${count} buttons`);
      posts.length = 0;
      await tapToggle(mp, "", "alt");
      await mp.keyboard.type("b");
      await settle(posts, (items) => items.some((i) => i.raw));
      assert(posts.some((p) => p.url === `/coders/${launch}/input` && p.items.some((i) => i.raw === `${ESC}b`)), `the coder got ${JSON.stringify(posts)}`);
    });

    await run("phone 375: in a split the active pane's footer fits and its Alt arms that pane alone", async () => {
      const urls = [await L.createShell(page, project), await L.createShell(page, project)];
      made.push(...urls);
      const ids = urls.map((u) => new URL(u).pathname.split("/").pop());
      const status = await page.evaluate(async (list) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        const r = await fetch("/terminal-tabs/group", { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ ids: list }) });
        return r.status;
      }, ids);
      assert(status < 300, `grouping answered ${status}`);
      await mp.goto(urls[1], { waitUntil: "domcontentloaded" });
      await mp.waitForURL(new RegExp(`/splits/[^?]+\\?focus=${ids[1]}`), { timeout: 10000 });
      await ready(mp, ids[1]);
      assertFits(await rowFits(mp, `[data-terminal-footer="${ids[1]}"]`), "split");
      await catV(mp, ids[1]);
      posts.length = 0;
      const scope = `[data-terminal-footer="${ids[1]}"]`;
      await tapToggle(mp, scope, "alt");
      const other = await mp.$eval(`[data-terminal-footer="${ids[0]}"] [data-shell-alt]`, (b) => b.getAttribute("aria-pressed"));
      assert(other === "false", "arming one pane's Alt armed the other pane's");
      const mark = `S${tag.slice(-4)}`;
      await mp.keyboard.type(`j${mark}`);
      await mp.keyboard.press("Enter");
      await waitMirror(mp, ids[1], `^[j${mark}`, 2);
      assert(posts.every((p) => p.url === `/shells/${ids[1]}/input`), `input reached another pane: ${JSON.stringify(posts.map((p) => p.url))}`);
      await endCat(mp, scope, ids[1]);
    });

    await run("phone 375: an editor terminal tab's footer fits and its Alt reaches the shell", async () => {
      const url = await L.createShell(page, project);
      made.push(url);
      const id = new URL(url).pathname.split("/").pop();
      await mp.goto(`${BASE}/projects/${project}/editor?terminal=${id}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(mp);
      await ready(mp, id);
      const backdrop = await mp.$("[data-editor-backdrop]:visible");
      if (backdrop) {
        await mp.touchscreen.tap(PHONE.width - 5, 400);
        await mp.waitForFunction(() => document.querySelector("[data-editor-backdrop]").hidden, null, { timeout: 5000 });
      }
      const scope = `[data-terminal-footer="${id}"]`;
      assertFits(await rowFits(mp, scope), "editor");
      await catV(mp, id);
      await tapToggle(mp, scope, "alt");
      const mark = `T${tag.slice(-4)}`;
      await mp.keyboard.type(`e${mark}`);
      await mp.keyboard.press("Enter");
      await waitMirror(mp, id, `^[e${mark}`, 2);
      await endCat(mp, scope, id);
    });
  } finally {
    await ctx.close().catch(() => {});
    if (coderUrl) await L.stopSession(page, coderUrl).catch(() => {});
    for (const url of made.reverse()) await L.deleteShell(page, url).catch(() => {});
  }
};
