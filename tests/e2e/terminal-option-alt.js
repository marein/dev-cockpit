const L = require("./lib");
const { BASE, assert, sleep } = L;

// Option as Alt: the terminal setting that makes a Mac's Option key send Alt
// (`terminal-setting-select[setting="option-alt"]`, localStorage
// dc-terminal-option-alt, @dc/terminal-keys). Chromium only, it drives the keys
// over CDP: a Mac is a page whose navigator.platform is MacIntel, and a key is
// what a Mac sends, the keydown of the Option key with its code (AltLeft,
// AltRight), then the composed character with Alt held (µ for Option+m, @ for
// the right Option+l of a German layout, a Dead key for Option+u). What the
// terminal sends is read from the POST /input bodies, and once through `cat -v`
// from the pane. Covers off, left (the right key still composing), both, a
// blur and a terminal switch with the left key held, Shift, Ctrl and Cmd,
// a change reaching the open terminal, the choice across a reload, a split
// pane and an editor terminal tab, Linux, where the setting stays hidden and
// Alt works as before, and a Mac platform with touch alone (an iPad), where it
// stays hidden too. Needs a throwaway instance for shells only.

const MAC_UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36";
const ALT = 1;
const CTRL = 2;
const META = 4;
const SHIFT = 8;
const ESC = "\u001b";
const OPTION = { left: { code: "AltLeft", location: 1 }, right: { code: "AltRight", location: 2 } };

const keys = (cdp) => {
  const send = (params) => cdp.send("Input.dispatchKeyEvent", params);
  return {
    optionDown: (side) => send({ type: "rawKeyDown", key: "Alt", code: OPTION[side].code, windowsVirtualKeyCode: 18, location: OPTION[side].location, modifiers: ALT }),
    optionUp: (side) => send({ type: "keyUp", key: "Alt", code: OPTION[side].code, windowsVirtualKeyCode: 18, location: OPTION[side].location, modifiers: 0 }),
    press: async ({ key, code, keyCode, text, modifiers = 0 }) => {
      await send({ type: text ? "keyDown" : "rawKeyDown", key, code, windowsVirtualKeyCode: keyCode, modifiers, text, unmodifiedText: text });
      await send({ type: "keyUp", key, code, windowsVirtualKeyCode: keyCode, modifiers });
    },
  };
};

const K = {
  m: { key: "m", code: "KeyM", keyCode: 77, text: "m" },
  optM: { key: "µ", code: "KeyM", keyCode: 77, text: "µ", modifiers: ALT },
  optShiftM: { key: "Â", code: "KeyM", keyCode: 77, text: "Â", modifiers: ALT | SHIFT },
  optZ: { key: "Ω", code: "KeyY", keyCode: 90, text: "Ω", modifiers: ALT },
  optL: { key: "@", code: "KeyL", keyCode: 76, text: "@", modifiers: ALT },
  optDeadU: { key: "Dead", code: "KeyU", keyCode: 85, modifiers: ALT },
  ctrlC: { key: "c", code: "KeyC", keyCode: 67, modifiers: CTRL },
  cmdC: { key: "c", code: "KeyC", keyCode: 67, modifiers: META },
  cmdV: { key: "v", code: "KeyV", keyCode: 86, modifiers: META },
  altM: { key: "m", code: "KeyM", keyCode: 77, text: "m", modifiers: ALT },
  altShiftM: { key: "M", code: "KeyM", keyCode: 77, text: "M", modifiers: ALT | SHIFT },
};

// tap records what the page posts to a terminal's /input, item by item.
function tap(page) {
  const items = [];
  page.on("request", (r) => {
    if (r.method() !== "POST" || !/\/input$/.test(new URL(r.url()).pathname)) return;
    let body = {};
    try { body = JSON.parse(r.postData() || "{}"); } catch {}
    for (const item of body.items || []) items.push({ ...item, url: new URL(r.url()).pathname });
  });
  return items;
}

// sent runs act and answers what the terminal posted for it, once the posts
// stood still for half a second.
async function sent(items, act, url) {
  items.splice(0);
  await act();
  let seen = -1;
  for (let i = 0; i < 20; i++) {
    await sleep(250);
    if (items.length === seen && i >= 2) break;
    seen = items.length;
  }
  const mine = url ? items.filter((item) => item.url === url) : items;
  return mine.map((item) => item.raw ?? item.text ?? (item.paste !== undefined ? `<paste:${item.paste}>` : `<${item.control}>`)).join("");
}

const show = (s) => JSON.stringify(s);

async function focusTerminal(page, scope = "#terminal") {
  await page.click(`${scope} .xterm-screen`);
  await page.waitForFunction((s) => document.activeElement === document.querySelector(`${s} .xterm-helper-textarea`), scope, { timeout: 5000 });
}

async function openSettings(page) {
  if (await page.locator(".attach-settings .dropdown-menu.show").count()) return;
  await page.click(".attach-settings > button");
  await page.waitForSelector(".attach-settings .dropdown-menu.show", { state: "visible", timeout: 4000 });
}

async function pickMode(page, value) {
  await openSettings(page);
  await page.selectOption('.attach-settings terminal-setting-select[setting="option-alt"] select', value);
  await page.keyboard.press("Escape");
  await sleep(200);
}

async function mirror(page, needle) {
  let text = "";
  for (let i = 0; i < 20; i++) {
    text = await page.evaluate(() => document.querySelector(".attach-selection")?.textContent || "");
    if (text.includes(needle)) return text;
    await sleep(300);
  }
  return text;
}

L.runFeature("TERMINAL OPTION AS ALT", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  const tag = `opt-${Date.now().toString(36)}`;
  const project = `zzoa-${tag}`;
  const shells = [];
  let mac = null;
  try {
    await L.createProject(page, project);
    shells.push(await L.createShell(page, project));
    shells.push(await L.createShell(page, project));
    const ids = shells.map((u) => new URL(u).pathname.split("/").pop());
    const inputOf = (i) => `/shells/${ids[i]}/input`;

    await run("linux: the setting stays hidden and Alt keys send what they sent before", async () => {
      const linux = tap(page);
      const cdp = await page.context().newCDPSession(page);
      const k = keys(cdp);
      const read = async () => {
        await page.goto(shells[0], { waitUntil: "domcontentloaded" });
        await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
        await sleep(800);
        await focusTerminal(page);
        return sent(linux, async () => {
          await k.press(K.altM);
          await k.press(K.altShiftM);
          await k.press(K.m);
        }, inputOf(0));
      };
      const before = await read();
      await page.evaluate(() => localStorage.setItem("dc-terminal-option-alt", "both"));
      const after = await read();
      await page.evaluate(() => localStorage.removeItem("dc-terminal-option-alt"));
      assert(before === `${ESC}m${ESC}Mm`, `Alt on Linux sent ${show(before)}`);
      assert(after === before, `with the setting stored Alt sent ${show(after)}, before ${show(before)}`);
      await openSettings(page);
      const box = await page.$eval('.attach-settings terminal-setting-select[setting="option-alt"]', (el) => ({ display: getComputedStyle(el).display, height: el.getBoundingClientRect().height }));
      assert(box.display === "none" && box.height === 0, `the setting shows on Linux: ${show(box)}`);
      assert(await page.locator('.attach-settings terminal-setting-select[setting="font-size"] select').isVisible(), "the font size is gone");
      await page.keyboard.press("Escape");
      await cdp.detach();
    });

    await run("ipad: a Mac platform with touch alone hides the setting", async () => {
      const touch = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 375, height: 812 }, userAgent: MAC_UA });
      try {
        const tp = await touch.newPage();
        L.wirePage(tp, bag);
        const tcdp = await touch.newCDPSession(tp);
        await tcdp.send("Emulation.setUserAgentOverride", { userAgent: MAC_UA, platform: "MacIntel" });
        await L.login(tp);
        await tp.goto(shells[0], { waitUntil: "domcontentloaded" });
        await tp.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
        await tp.tap(".attach-settings > button");
        await tp.waitForSelector(".attach-settings .dropdown-menu.show", { state: "visible", timeout: 4000 });
        const seen = await tp.evaluate(() => ({
          platform: navigator.platform,
          display: getComputedStyle(document.querySelector('.attach-settings terminal-setting-select[setting="option-alt"]')).display,
          theme: document.querySelector('.attach-settings terminal-setting-select[setting="theme"] select')?.getBoundingClientRect().height,
        }));
        assert(seen.platform === "MacIntel", `the page is no Mac: ${seen.platform}`);
        assert(seen.display === "none", "the setting shows on a touch Mac");
        assert(seen.theme > 0, "the theme is gone");
      } finally {
        await touch.close().catch(() => {});
      }
    });

    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 }, userAgent: MAC_UA });
    const mp = await ctx.newPage();
    mac = ctx;
    L.wirePage(mp, bag);
    const cdp = await ctx.newCDPSession(mp);
    await cdp.send("Emulation.setUserAgentOverride", { userAgent: MAC_UA, platform: "MacIntel" });
    const k = keys(cdp);
    const items = tap(mp);
    await L.login(mp);
    const attach = async (i) => {
      await mp.goto(shells[i], { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(800);
      await focusTerminal(mp);
    };
    const option = (side, key) => async () => {
      await k.optionDown(side);
      await k.press(key);
      await k.optionUp(side);
    };

    await run("mac: the setting shows under the gear, Off by default", async () => {
      await attach(0);
      assert(await mp.evaluate(() => navigator.platform) === "MacIntel", "the page is no Mac");
      await openSettings(mp);
      const sel = '.attach-settings terminal-setting-select[setting="option-alt"] select';
      assert(await mp.locator(sel).isVisible(), "the setting is not visible on a Mac");
      const seen = await mp.$eval(sel, (el) => ({ value: el.value, options: [...el.options].map((o) => `${o.value}:${o.textContent}`), label: el.closest("label").textContent.trim() }));
      assert(seen.value === "off", `the setting stands on ${seen.value}`);
      assert(show(seen.options) === show(["off:Off", "left:Left key", "both:Both keys"]), `options ${show(seen.options)}`);
      assert(seen.label.startsWith("Option as Alt"), `label ${seen.label}`);
      const fits = await mp.$eval(".attach-settings .dropdown-menu.show", (menu) => {
        const m = menu.getBoundingClientRect();
        return [...menu.querySelectorAll("terminal-setting-select select")].every((s) => { const r = s.getBoundingClientRect(); return r.right <= m.right && r.left >= m.left; });
      });
      assert(fits, "a select stands outside the menu");
      await mp.keyboard.press("Escape");
    });

    await run("mac: off leaves Option composing, left Option+m types µ", async () => {
      await focusTerminal(mp);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("right", K.optL)();
      }, inputOf(0));
      assert(got === "µ@", `off sent ${show(got)}`);
    });

    await run("mac: left reaches the open terminal at once, left Option sends ESC with the key printed on it", async () => {
      await pickMode(mp, "left");
      assert(await mp.evaluate(() => localStorage.getItem("dc-terminal-option-alt")) === "left", "left not stored");
      await focusTerminal(mp);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("left", K.optShiftM)();
        await option("left", K.optZ)();
      }, inputOf(0));
      assert(got === `${ESC}m${ESC}M${ESC}z`, `left sent ${show(got)}`);
      const area = await mp.$eval("#terminal .xterm-helper-textarea", (el) => el.value);
      assert(!/[µÂΩ]/.test(area), `the composed character reached the textarea: ${show(area)}`);
    });

    await run("mac: left keeps the right Option composing @, holding it sends no ESC", async () => {
      const got = await sent(items, async () => {
        await option("right", K.optL)();
        await k.optionDown("right");
        await k.press(K.optL);
        await k.press(K.optL);
        await k.optionUp("right");
      }, inputOf(0));
      assert(got === "@@@", `right Option sent ${show(got)}`);
    });

    await run("mac: left cancels a dead key of the left Option and sends ESC u", async () => {
      await mp.evaluate(() => {
        window.dcDead = [];
        window.addEventListener("keydown", (e) => { if (e.key === "Dead") setTimeout(() => window.dcDead.push(e.defaultPrevented)); }, { capture: true });
      });
      const got = await sent(items, option("left", K.optDeadU), inputOf(0));
      assert(got === `${ESC}u`, `dead key sent ${show(got)}`);
      const prevented = await mp.evaluate(() => window.dcDead);
      assert(show(prevented) === "[true]", `the dead key's keydown was not cancelled: ${show(prevented)}`);
    });

    await run("mac: left keeps Ctrl and Cmd, Ctrl+C interrupts, Cmd+C and Cmd+V send nothing, a paste still pastes", async () => {
      const ctrl = await sent(items, () => k.press(K.ctrlC), inputOf(0));
      assert(ctrl === "\u0003", `Ctrl+C sent ${show(ctrl)}`);
      const cmd = await sent(items, async () => {
        await k.press(K.cmdC);
        await k.press(K.cmdV);
      }, inputOf(0));
      assert(cmd === "", `Cmd+C and Cmd+V sent ${show(cmd)}`);
      const pasted = await sent(items, () => mp.evaluate(() => {
        const data = new DataTransfer();
        data.setData("text/plain", "dcopt");
        document.querySelector("#terminal .xterm-helper-textarea").dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
      }), inputOf(0));
      assert(pasted === "<paste:dcopt>", `the paste sent ${show(pasted)}`);
      await sent(items, () => k.press(K.ctrlC), inputOf(0));
    });

    await run("mac: left through cat -v, the pane gets ESC m, ESC M, @ and m, no µ", async () => {
      await mp.keyboard.type("cat -v");
      await mp.keyboard.press("Enter");
      await sleep(600);
      await option("left", K.optM)();
      await option("left", K.optShiftM)();
      await option("right", K.optL)();
      await k.press(K.m);
      await mp.keyboard.press("Enter");
      const text = await mirror(mp, "^[m^[M@m");
      assert(text.includes("^[m^[M@m"), `the pane shows no ^[m^[M@m: ${show(text.slice(-200))}`);
      assert(!text.includes("M-BM-5"), "a µ reached the pane");
      await sent(items, () => k.press(K.ctrlC), inputOf(0));
    });

    await run("mac: a blur while the left Option is down drops it, the next keys type plain and right Option composes", async () => {
      const got = await sent(items, async () => {
        await k.optionDown("left");
        await mp.evaluate(() => window.dispatchEvent(new Event("blur")));
        await k.optionDown("right");
        await k.press(K.optL);
        await k.optionUp("right");
        await k.press(K.m);
      }, inputOf(0));
      assert(got === "@m", `after the blur ${show(got)}`);
    });

    await run("mac: a terminal switch while the left Option is down leaves nothing held", async () => {
      await k.optionDown("left");
      await mp.evaluate((u) => window.pe.navigate(u), shells[1]);
      await mp.waitForFunction((id) => document.querySelector(`#terminal[terminal-id="${id}"] .xterm-screen canvas`), ids[1], { timeout: 15000 });
      await sleep(800);
      await focusTerminal(mp);
      const got = await sent(items, async () => {
        await option("right", K.optL)();
        await k.press(K.m);
        await option("left", K.optM)();
      }, inputOf(1));
      assert(got === `@m${ESC}m`, `after the switch ${show(got)}`);
    });

    await run("mac: both sends ESC for either Option key", async () => {
      await pickMode(mp, "both");
      await focusTerminal(mp);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("right", K.optL)();
        await k.press(K.m);
      }, inputOf(1));
      assert(got === `${ESC}m${ESC}lm`, `both sent ${show(got)}`);
    });

    await run("mac: the choice stands after a reload", async () => {
      await pickMode(mp, "left");
      await attach(1);
      await openSettings(mp);
      const value = await mp.$eval('.attach-settings terminal-setting-select[setting="option-alt"] select', (el) => el.value);
      await mp.keyboard.press("Escape");
      assert(value === "left", `after a reload the setting stands on ${value}`);
      await focusTerminal(mp);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("right", K.optL)();
      }, inputOf(1));
      assert(got === `${ESC}m@`, `after a reload ${show(got)}`);
    });

    await run("mac: left reaches a split pane", async () => {
      const group = await mp.evaluate(async (list) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        const r = await fetch("/terminal-tabs/group", { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ ids: list }) });
        return r.json();
      }, ids);
      await mp.goto(`${BASE}${group.url}`, { waitUntil: "domcontentloaded" });
      const scope = `terminal-attach[terminal-id="${ids[1]}"]`;
      await mp.waitForSelector(`${scope} .xterm-screen canvas`, { timeout: 15000 });
      await sleep(800);
      await focusTerminal(mp, scope);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("right", K.optL)();
      });
      assert(got === `${ESC}m@`, `the split pane sent ${show(got)}`);
      assert(items.every((item) => item.url === inputOf(1)), `input went elsewhere: ${show(items.map((i) => i.url))}`);
      await mp.evaluate(async (list) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        await fetch("/terminal-tabs/ungroup", { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ ids: list }) });
      }, ids);
    });

    await run("mac: left reaches an editor terminal tab", async () => {
      await mp.goto(`${BASE}/projects/${project}/editor?terminal=${ids[0]}`, { waitUntil: "domcontentloaded" });
      const scope = `terminal-attach[embedded][terminal-id="${ids[0]}"]`;
      await mp.waitForSelector(`${scope} .xterm-screen canvas`, { timeout: 20000 });
      await sleep(1200);
      await focusTerminal(mp, scope);
      const got = await sent(items, async () => {
        await option("left", K.optM)();
        await option("right", K.optL)();
      }, inputOf(0));
      assert(got === `${ESC}m@`, `the editor terminal sent ${show(got)}`);
      await mp.evaluate(() => localStorage.removeItem("dc-terminal-option-alt"));
    });
  } finally {
    if (mac) await mac.close().catch(() => {});
    for (const url of shells.reverse()) await L.deleteShell(page, url).catch(() => {});
    await L.deleteProject(page, project).catch(() => {});
  }
});
