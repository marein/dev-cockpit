const fs = require("fs");
const path = require("path");
const http = require("http");
const L = require("./lib");
const X = require("./browser-extension-fixture");
const C = require("./browser-extension-control-fixture");
const { assert, sleep } = L;
const { NOT_ON, atCockpit, asAssistant, open, readTab, done, failed, openedTab, tabsOf, tabOf, switchControl, makeControlToken, setUpControl } = C;

// Waits, the console, scrolling and the control's tabs under Control
// (internal/web assistantextensiontabwait.go and assistantextensiontab.go,
// internal/assistant extensiontabwait.go, the addon's control.js and
// control-page.js), Chromium only, every page granted, at a device pixel
// ratio of 2. Commands are posted over the local API socket as
// `extension-tab-wait`, `-console`, `-scroll`, `-list` and `-close` do
// (APISOCK, -v <state-dir>/api:/apisock), most without a tab, so the tab the
// assistant opened last acts. A picture lands in the assistant's workspace,
// read through the state directory (STATE_DIR, -v <state-dir>:/state:ro).
// Site G, the pages an assistant drives, runs in the runner on EXT_PORT_G
// (default 3319). Instance and sites A and B as for browser-extension.js.

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
const { TAG, ORIGIN, SITE_A } = X;
const STATE_DIR = process.env.STATE_DIR || "";
const PORT_G = Number(process.env.EXT_PORT_G || 3319);
const SITE_G = `http://localhost:${PORT_G}`;
const SEND_NAME = `Flow send ${TAG}`;
const CONTROL_NAME = `Flow ${TAG}`;
const FAR = [220, 0, 120];
const noTab = (tab) => C.noTab(CONTROL_NAME, tab);

const wait = (id, form) => asAssistant(id, "/assistants/extension-tabs/wait", form);
const consoleOf = (id, form = {}) => asAssistant(id, "/assistants/extension-tabs/console", form);
const scroll = (id, form = {}) => asAssistant(id, "/assistants/extension-tabs/scroll", form);
const list = (id) => asAssistant(id, "/assistants/extension-tabs/list", {});
const close = (id, form = {}) => asAssistant(id, "/assistants/extension-tabs/close", form);
const click = (id, form) => asAssistant(id, "/assistants/extension-tabs/click", form);
const shoot = (id, form = {}) => asAssistant(id, "/assistants/extension-tabs/screenshot", form);

function page(title, body, head = "") {
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>${title}</title>${head}</head><body>${body}</body></html>`;
}

// The first script fails before anything else runs, a request fails, the
// status comes and the spinner goes a moment later, a button leaves for the
// next page after a moment.
const APP = page("Flow app", `
<h1>Flow app</h1><p id="status">Starting</p><div id="spinner">Loading data</div>
<button id="later">Go on later</button>
<script>
console.warn("careful ${TAG}");
fetch("/missing-${TAG}").catch(() => {});
setTimeout(() => {
  document.getElementById("status").innerHTML = "<strong>Ready ${TAG}</strong>";
  document.getElementById("spinner").remove();
}, 1500);
document.getElementById("later").addEventListener("click", () => setTimeout(() => { location.href = "/next"; }, 1200));
</script>`, `<script>throw new Error("Boot failed ${TAG}");</script>`);

const NEXT = page("Flow next", "<h1>Second page</h1>");

// Logs from its first script to its load event, a picture fails between.
const ERRORS = page("Flow errors", `
<h1>Errors</h1><img src="/missing-${TAG}.png" alt="">
<script>
for (let i = 0; i < 120; i += 1) console.error("Load error " + i + " ${TAG}");
addEventListener("load", () => console.error("Loaded ${TAG}"));
</script>`, `<script>throw new Error("Head failed ${TAG}");</script>`);

const LONG = page("Flow long", `
<style>body { margin: 0; } .far { position: absolute; top: 3000px; left: 0; right: 0; height: 900px; background: rgb(${FAR.join(",")}); }</style>
<h1>Long page</h1><div style="height: 5000px"></div><div class="far" id="far">Far ${TAG}</div>`);

const INNER = page("Flow inner", `
<style>body { margin: 0; } header { height: 60px; } main { position: fixed; top: 60px; bottom: 0; left: 0; right: 0; overflow-y: auto; }</style>
<header>Fixed head</header><main><div style="height: 4000px">Messages</div></main>`);

const TO_COCKPIT = page("Flow to the cockpit", `<a id="in" href="${ORIGIN}/login">Into the cockpit</a>`);

function siteG() {
  return http.createServer((req, res) => {
    const url = new URL(req.url, SITE_G);
    const html = (body) => {
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
      res.end(body);
    };
    if (url.pathname === "/app") return html(APP);
    if (url.pathname === "/next") return html(NEXT);
    if (url.pathname === "/errors") return html(ERRORS);
    if (url.pathname === "/long") return html(LONG);
    if (url.pathname === "/inner") return html(INNER);
    if (url.pathname === "/to-cockpit") return html(TO_COCKPIT);
    res.writeHead(404);
    res.end("not here");
  });
}

function savedAt(text) {
  const printed = (text.match(/ at (\/\S+\.png)\. It shows /) || [])[1] || "";
  const i = printed.indexOf("/assistant/instances/");
  return i < 0 ? "" : path.join(STATE_DIR, printed.slice(i));
}

async function pixel(page, file) {
  const data = fs.readFileSync(file).toString("base64");
  return page.evaluate(async (src) => {
    const img = new Image();
    img.src = `data:image/png;base64,${src}`;
    await img.decode();
    const canvas = new OffscreenCanvas(img.width, img.height);
    const ctx = canvas.getContext("2d");
    ctx.drawImage(img, 0, 0);
    return [...ctx.getImageData(img.width >> 1, img.height >> 1, 1, 1).data].slice(0, 3);
  }, data);
}

async function main() {
  const results = [];
  const bag = { consoleErrors: [], pageErrors: [], cdnNoise: [] };
  const run = async (name, fn) => {
    if (!(process.env.CHECK ? process.env.CHECK.split(",").some((t) => name.toLowerCase().includes(t.trim().toLowerCase())) : true)) return;
    const t0 = Date.now();
    try { const d = await fn(); results.push({ name: `[chromium] ${name}`, status: "PASS", detail: d || "", ms: Date.now() - t0 }); }
    catch (e) { results.push({ name: `[chromium] ${name}`, status: "FAIL", detail: e.message.split("\n")[0], ms: Date.now() - t0 }); }
  };
  if (!STATE_DIR) throw new Error("STATE_DIR names the instance's state directory, mounted");
  const sites = await X.start(ORIGIN);
  const g = siteG();
  await new Promise((resolve) => g.listen(PORT_G, "127.0.0.1", resolve));
  const browser = await L.launch("chromium");
  const ctx = await L.newDesktop(browser, "chromium");
  const owner = await ctx.newPage();
  L.wirePage(owner, bag);
  const s = { made: [], dirs: [], exts: [], panels: [], tokens: [SEND_NAME] };
  const tabPage = (url) => X.until(() => s.ext.context.pages().find((one) => one.url().startsWith(url)), Boolean, `no page at ${url}`);
  try {
    await L.login(owner);
    await L.dismissUpdate(owner);
    for (const key of ["a", "b"]) {
      s[key] = JSON.parse((await X.postAs(owner, "/assistants/new", { coder: "claude" })).text).id;
      s.made.push(s[key]);
    }
    s.send = await X.makeToken(owner, SEND_NAME);
    s.control = (await makeControlToken(owner, CONTROL_NAME, "1")).token;
    s.tokens.push(CONTROL_NAME);
    s.dir = X.unpack(X.unzip((await X.download(owner, "chrome")).bytes), X.EVERY_PAGE);
    s.dirs.push(s.dir);
    s.ext = await X.launchWith(s.dir, { scale: 2 });
    s.exts.push(s.ext);
    const set = await setUpControl(s.ext, s.send, s.control);
    assert(!set.error, set.said);
    await set.page.close();
    s.user = await s.ext.context.newPage();
    await s.user.goto(`${SITE_A}/plain`);
    s.userTab = await X.tabIdOf(s.ext, s.user);
    s.panel = await X.openPanel(s.ext, s.user);
    s.panels.push(s.panel);
    await switchControl(s.panel, true);

    await run("a wait for a text that shows a moment later answers where it showed, ignoring case, in the tab opened last", async () => {
      s.app = openedTab(done(await open(s.a, `${SITE_G}/app`)));
      const t0 = Date.now();
      const text = done(await wait(s.a, { text: `ready  ${TAG.toUpperCase()}`, timeout: "10" }));
      const want = new RegExp(`^"ready ${TAG.toUpperCase()}" shows in tab ${s.app} after \\d+\\.\\d seconds, in strong "Ready ${TAG}"\\. The tab shows ${SITE_G}/app, titled "Flow app"\\.$`);
      assert(want.test(text), text);
      assert(Date.now() - t0 < 6000, `the wait took ${Date.now() - t0} ms`);
    });

    await run("a wait until an element is gone answers once it is no longer shown", async () => {
      const text = done(await wait(s.a, { selector: "#spinner", gone: "1" }));
      assert(new RegExp(`^No shown element matches "#spinner" in tab ${s.app} after \\d+\\.\\d seconds\\.`).test(text), text);
      const app = await tabPage(`${SITE_G}/app`);
      assert(await app.evaluate(() => !document.getElementById("spinner")), "the spinner still stands");
    });

    await run("a wait that times out fails with what did not happen, after its time", async () => {
      const t0 = Date.now();
      failed(await wait(s.a, { text: `never ${TAG}`, timeout: "2" }), `"never ${TAG}" did not show in tab ${s.app} within 2 seconds.`);
      const took = Date.now() - t0;
      assert(took >= 2000 && took < 6000, `the wait took ${took} ms`);
      failed(await wait(s.a, { selector: "h1", gone: "1", timeout: "1" }), `"h1" still matches a shown element in tab ${s.app} after 1 second.`);
    });

    await run("a wait goes on across a load the page starts and answers on the next page", async () => {
      done(await click(s.a, { selector: "#later" }));
      const text = done(await wait(s.a, { text: "Second page" }));
      assert(new RegExp(`^"Second page" shows in tab ${s.app} after \\d+\\.\\d seconds, in h1 "Second page"\\. The tab shows ${SITE_G}/next, titled "Flow next"\\.$`).test(text), text);
    });

    await run("the console holds the first script's error, a warning and a failed request below the page content line, and where the page went", async () => {
      const text = done(await consoleOf(s.a));
      const [head, body] = text.split("\n---------------------------------------------------------------------\n");
      assert(head.startsWith(`Console of tab ${s.app}, read in the user's browser at `) && head.includes("Everything below the line was written by the page, not by the user") && head.includes(`\nAddress: ${SITE_G}/next\nTitle: Flow next\n`), head);
      const lines = body.split("\n");
      const at = (re) => lines.findIndex((one) => re.test(one));
      const boot = at(new RegExp(`^\\d\\d:\\d\\d:\\d\\d uncaught error: (Uncaught )?Error: Boot failed ${TAG}$`));
      const warned = at(new RegExp(`^\\d\\d:\\d\\d:\\d\\d warning: careful ${TAG}$`));
      const missing = at(new RegExp(`^\\d\\d:\\d\\d:\\d\\d failed request: GET ${SITE_G}/missing-${TAG} 404`));
      const went = at(new RegExp(`^\\d\\d:\\d\\d:\\d\\d went to ${SITE_G}/next$`));
      assert(boot >= 0 && warned > boot && missing > boot && went > Math.max(warned, missing), body);
      assert(!body.includes("moz-extension") && !body.includes("chrome-extension"), body);
    });

    await run("two tabs are listed in the order they opened, with address and title, and a command without a tab acts in the last one", async () => {
      s.long = openedTab(done(await open(s.a, `${SITE_G}/long`)));
      const text = done(await list(s.a));
      assert(text === `Your tabs in the browser ${CONTROL_NAME}, a command without --tab acts in the last one:\nTab ${s.app}: ${SITE_G}/next, titled "Flow next"\nTab ${s.long}: ${SITE_G}/long, titled "Flow long"`, text);
      assert(done(await readTab(s.a, "")).includes(`\nTab: ${s.long}\nAddress: ${SITE_G}/long\n`), "the read without a tab took another tab");
      const named = done(await consoleOf(s.a, { tab: String(s.app) }));
      assert(named.includes(`\nAddress: ${SITE_G}/next\n`), named);
    });

    await run("a scroll by a page and to an element below the fold, then the picture shows it", async () => {
      const long = await tabPage(`${SITE_G}/long`);
      const first = done(await scroll(s.a));
      const m = first.match(new RegExp(`^Scrolled tab ${s.long} down by (\\d+) pixels\\. It stands at (\\d+) of (\\d+) pixels with (\\d+) in view, (\\d+) more below\\. The tab shows ${SITE_G}/long, titled "Flow long"\\.$`));
      assert(m && Number(m[1]) > 300 && m[1] === m[2] && Number(m[3]) >= 5000, first);
      assert(Math.abs((await long.evaluate(() => scrollY)) - Number(m[2])) <= 1, "the page stands elsewhere than the answer says");
      const back = done(await scroll(s.a, { up: "1" }));
      assert(back.startsWith(`Scrolled tab ${s.long} up by ${m[1]} pixels. It stands at 0 of `), back);
      const top = done(await scroll(s.a, { up: "1" }));
      assert(top.startsWith(`Tab ${s.long} did not scroll up, it is at its top already. It stands at 0 of `), top);
      const to = done(await scroll(s.a, { selector: "#far" }));
      assert(to === `Scrolled div "Far ${TAG}" into view in tab ${s.long}. The tab shows ${SITE_G}/long, titled "Flow long".`, to);
      const box = await long.evaluate(() => { const r = document.getElementById("far").getBoundingClientRect(); return { top: r.top, bottom: r.bottom, h: innerHeight }; });
      assert(box.top < box.h / 2 && box.bottom > box.h / 2, JSON.stringify(box));
      const shot = done(await shoot(s.a));
      const file = savedAt(shot);
      assert(file && fs.existsSync(file), shot);
      const middle = await pixel(owner, file);
      assert(middle.every((v, i) => Math.abs(v - FAR[i]) <= 3), `the picture's middle is ${middle}`);
      await s.user.bringToFront();
    });

    await run("the wheel's scroller: a page whose main area scrolls under a fixed head scrolls that area", async () => {
      s.inner = openedTab(done(await open(s.a, `${SITE_G}/inner`)));
      const text = done(await scroll(s.a));
      assert(new RegExp(`^Scrolled tab ${s.inner} down by \\d+ pixels in main "Messages"\\. It stands at \\d+ of 4000 pixels with \\d+ in view, \\d+ more below\\.`).test(text), text);
      const inner = await tabPage(`${SITE_G}/inner`);
      assert((await inner.evaluate(() => document.querySelector("main").scrollTop)) > 300 && (await inner.evaluate(() => scrollY)) === 0, "the main area did not scroll");
    });

    await run("another assistant's tabs are refused: its list holds its own alone, wait, console, scroll and close of another's tab answer no such tab", async () => {
      assert(done(await list(s.b)) === `You have no tab open in the browser ${CONTROL_NAME}. Open one with extension-tab-open.`, "the second assistant lists a tab");
      const tab = String(s.long);
      for (const res of [await wait(s.b, { tab, text: "Long" }), await consoleOf(s.b, { tab }), await scroll(s.b, { tab }), await close(s.b, { tab })]) failed(res, noTab(s.long));
      s.bTab = openedTab(done(await open(s.b, `${SITE_G}/next`)));
      assert(done(await list(s.b)) === `Your tabs in the browser ${CONTROL_NAME}, a command without --tab acts in the last one:\nTab ${s.bTab}: ${SITE_G}/next, titled "Flow next"`, "the second assistant's list");
      assert(!done(await list(s.a)).includes(`Tab ${s.bTab}:`), "the first assistant lists the second's tab");
      failed(await close(s.a, { tab: String(s.bTab) }), noTab(s.bTab));
      assert(await tabOf(s.ext, s.bTab), "the second assistant's tab is gone");
    });

    await run("the user's own tab is never closed or scrolled", async () => {
      const tab = String(s.userTab);
      for (const res of [await close(s.a, { tab }), await scroll(s.a, { tab }), await consoleOf(s.a, { tab })]) failed(res, noTab(s.userTab));
      assert(await tabOf(s.ext, s.userTab), "the user's tab is gone");
    });

    await run("closing a tab takes it out of the browser, the next command without a tab acts in the one opened before", async () => {
      assert(done(await close(s.a)) === `Closed tab ${s.inner}. A command without --tab now acts in tab ${s.long}.`, "the close");
      await X.until(() => tabOf(s.ext, s.inner), (one) => one === null, "the closed tab still stands");
      assert(done(await readTab(s.a, "")).includes(`\nTab: ${s.long}\n`), "the read after the close took another tab");
      assert(done(await close(s.a, { tab: String(s.long) })) === `Closed tab ${s.long}. A command without --tab now acts in tab ${s.app}.`, "the second close");
      assert(!(await tabsOf(s.ext)).some((one) => one.id === s.long || one.id === s.inner), "a closed tab still stands");
    });

    await run("a console read right after the open holds everything the page logged while it loaded, the failed picture and the newest last", async () => {
      s.errors = openedTab(done(await open(s.a, `${SITE_G}/errors`)));
      let res;
      try {
        res = await consoleOf(s.a);
      } finally {
        await close(s.a, { tab: String(s.errors) });
      }
      const [head, body] = done(res).split("\n---------------------------------------------------------------------\n");
      assert(head.includes(`\nAddress: ${SITE_G}/errors\n`) && head.includes("\n23 earlier entries are not listed."), head);
      const lines = body.split("\n").filter((one) => /^\d\d:\d\d:\d\d /.test(one));
      assert(lines.length === 100, `${lines.length} entries listed:\n${body.slice(0, 400)}`);
      assert(lines.some((one) => new RegExp(`failed request: GET ${SITE_G}/missing-${TAG}\\.png 404`).test(one)), body);
      assert(lines.some((one) => one.endsWith(` error: Load error 119 ${TAG}`)) && lines.at(-1).endsWith(` error: Loaded ${TAG}`), body);
    });

    await run("a tab that went into the cockpit: wait, console and scroll refused, the list shows it without its title", async () => {
      s.into = openedTab(done(await open(s.a, `${SITE_G}/to-cockpit`)));
      done(await click(s.a, { selector: "#in" }));
      await X.until(() => tabOf(s.ext, s.into), (one) => one && one.url.startsWith(`${ORIGIN}/login`), "the tab never reached the cockpit");
      for (const res of [await wait(s.a, { text: "Sign in" }), await consoleOf(s.a), await scroll(s.a)]) failed(res, atCockpit(s.into));
      const listed = done(await list(s.a));
      assert(listed.includes(`\nTab ${s.into}: ${ORIGIN}/login`) && listed.endsWith(", a page of the cockpit") && !listed.includes("titled \"Sign in"), listed);
      assert(done(await close(s.a)) === `Closed tab ${s.into}. A command without --tab now acts in tab ${s.app}.`, "closing the cockpit's tab");
    });

    await run("Control off: wait, console, scroll, list and close fail at once in one sentence", async () => {
      await switchControl(s.panel, false);
      const t0 = Date.now();
      for (const res of [await wait(s.a, { text: "x" }), await consoleOf(s.a), await scroll(s.a), await list(s.a), await close(s.a)]) failed(res, NOT_ON);
      assert(Date.now() - t0 < 3000, `the refusals took ${Date.now() - t0} ms`);
      assert(await tabOf(s.ext, s.app), "Off closed a tab");
    });
  } catch (e) {
    results.push({ name: "[chromium] FATAL", status: "FAIL", detail: e.stack || e.message });
  } finally {
    try {
      for (const panel of s.panels) await panel.close();
      for (const ext of s.exts) await ext.close();
      for (const dir of s.dirs) fs.rmSync(dir, { recursive: true, force: true });
      for (const name of s.tokens) await X.revokeToken(owner, name);
      for (const one of s.made) await X.postAs(owner, `/assistants/${one}`, { form: "delete" });
    } catch (e) {
      results.push({ name: "[chromium] cleanup", status: "FAIL", detail: e.message });
    }
    sites.close();
    g.closeAllConnections();
    g.close();
    await ctx.close().catch(() => {});
    await browser.close().catch(() => {});
  }
  process.exit(L.report("BROWSER EXTENSION CONTROL FLOW", results, bag) ? 1 : 0);
}

main();
