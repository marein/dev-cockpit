const fs = require("fs");
const path = require("path");
const http = require("http");
const https = require("https");
const L = require("./lib");
const X = require("./browser-extension-fixture");
const C = require("./browser-extension-control-fixture");
const { assert, BASE, sleep } = L;
const { atCockpit, silent, asAssistant, open, readTab, done, failed, openedTab, tabsOf, tabOf, switchControl, makeControlToken, setUpControl, otherAddress } = C;

// Clicks, typing, keys and pictures of the browser extension under Control
// (internal/browserextension control.go and keys.go, internal/web
// assistantextensiontabact.go, the addon's control.js and control-page.js),
// Chromium only, every page granted, at a device pixel ratio of 2. Commands
// are posted over the local API socket as `extension-tab-click`, `-type`,
// `-press` and `-screenshot` do (APISOCK, -v <state-dir>/api:/apisock). The
// pictures land in the assistants' workspaces, read through the state
// directory (STATE_DIR, -v <state-dir>:/state). Site D, the pages an
// assistant drives, runs in the runner on EXT_PORT_D (default 3316), site E,
// whose server drops the extension's question whether it is a cockpit, on
// EXT_PORT_E (default 3317), site F, https with a certificate nobody trusts,
// on EXT_PORT_F (default 3318). The browser trusts the instance's certificate
// by its key alone, so a page of site F shows the browser's warning.
// Instance and sites A and B as for browser-extension.js.

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
const { TAG, ORIGIN, SITE_A } = X;
const STATE_DIR = process.env.STATE_DIR || "";
const PORT_D = Number(process.env.EXT_PORT_D || 3316);
const SITE_D = `http://localhost:${PORT_D}`;
const PORT_E = Number(process.env.EXT_PORT_E || 3317);
const SITE_E = `http://localhost:${PORT_E}`;
const PORT_F = Number(process.env.EXT_PORT_F || 3318);
const SITE_F = `https://localhost:${PORT_F}`;
const SEND_NAME = `Act send ${TAG}`;
const CONTROL_NAME = `Act ${TAG}`;
const PASSWORD = `Pa55 w0rd ${TAG}!`;
const noTab = (tab) => C.noTab(CONTROL_NAME, tab);

const click = (id, tab, by) => asAssistant(id, "/assistants/extension-tabs/click", { tab: String(tab), ...by });
const type = (id, tab, by, text, clear = false) => asAssistant(id, "/assistants/extension-tabs/type", { tab: String(tab), ...by, text, ...(clear ? { clear: "1" } : {}) });
const press = (id, tab, ...keys) => {
  const form = new URLSearchParams({ tab: String(tab) });
  for (const key of keys) form.append("key", key);
  return asAssistant(id, "/assistants/extension-tabs/press", form);
};
const shoot = (id, tab) => asAssistant(id, "/assistants/extension-tabs/screenshot", { tab: String(tab) });
const at = (n) => ({ entry: String(n) });
const css = (selector) => ({ selector });

function page(title, body, script = "") {
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>${title}</title></head><body>${body}${script ? `<script>${script}</script>` : ""}</body></html>`;
}

const FIELDS = page("Act fields", `
<h1>Fields</h1>
<p><label>Controlled <input id="ctl"></label></p><p id="state">state:</p>
<p><label>Keep <input id="keep" value="old"></label></p>
<p><label>Code <input id="code"></label></p>
<p><label>Note <textarea id="note"></textarea></label></p>
<div id="edit" contenteditable="true" aria-label="Editor" style="min-height:2em;border:1px solid"></div>
<p><button id="first">First</button> <button id="second">Second</button> <button class="twin">Twin</button> <button class="twin">Twin</button></p>
<div style="position:relative;width:200px"><button id="under" style="width:200px">Under</button><div id="cover" style="position:absolute;inset:0;background:rgba(0,0,0,.2)">Cover</div></div>
<p><button id="open-dialog">Open dialog</button> <button id="ask">Ask</button> <a id="next" href="/next">Next page</a></p>
<dialog id="dlg"><p>Dialog is open</p><button>Inside</button></dialog>
<pre id="log"></pre>`, `
const log = (line) => { document.getElementById("log").textContent += line + "\\n"; };
// A field the way React keeps one: the value it last saw, a change only when
// an input event brings another, and the field set back from the state.
const ctl = document.getElementById("ctl");
const own = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value");
let seen = ctl.value;
let state = "";
Object.defineProperty(ctl, "value", { configurable: true, get() { return own.get.call(this); }, set(v) { seen = String(v); own.set.call(this, v); } });
ctl.addEventListener("input", () => {
  if (ctl.value === seen) return;
  seen = ctl.value;
  state = seen;
  document.getElementById("state").textContent = "state:" + state;
  ctl.value = state;
});
document.addEventListener("keydown", (e) => log("key " + [e.ctrlKey && "Control", e.altKey && "Alt", e.shiftKey && "Shift", e.metaKey && "Meta", e.key === " " ? "Space" : e.key].filter(Boolean).join("+") + " on " + (e.target.id || e.target.localName)), true);
document.getElementById("code").addEventListener("keydown", (e) => { if (/^[0-9]$/.test(e.key)) e.preventDefault(); });
for (const id of ["first", "second", "under", "cover"]) document.getElementById(id).addEventListener("click", () => log("click " + id));
document.getElementById("open-dialog").addEventListener("click", () => document.getElementById("dlg").showModal());
document.getElementById("ask").addEventListener("click", () => log("asked " + confirm("Sure?")));`);

const LOGIN = page("Act login", `
<h1>Sign in</h1>
<form method="post" action="/login">
<p><label>Name <input id="name" name="name" autocomplete="username"></label></p>
<p><label>Password <input id="password" type="password" name="password"></label></p>
<p><button type="submit">Sign in</button></p>
</form>`);

const SLOW = page("Act slow", '<button id="b">B</button>', 'document.getElementById("b").addEventListener("click", () => fetch("/clicked", { method: "POST" }));');

const BIG = page("Act big", `<div style="position:fixed;inset:0;background:rgb(0,128,255)"></div><p style="position:relative">Big blue</p>`);

function siteD() {
  const posted = [];
  const clicked = [];
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, SITE_D);
    const html = (body) => {
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
      res.end(body);
    };
    if (req.method === "POST" && url.pathname === "/login") {
      let body = "";
      req.on("data", (c) => { body += c; });
      req.on("end", () => {
        const form = new URLSearchParams(body);
        posted.push({ name: form.get("name"), right: form.get("password") === PASSWORD });
        res.writeHead(303, { Location: form.get("password") === PASSWORD ? `/welcome?name=${encodeURIComponent(form.get("name") || "")}` : "/login?failed=1" });
        res.end();
      });
      return;
    }
    if (req.method === "POST" && url.pathname === "/clicked") {
      clicked.push(Date.now());
      res.writeHead(204);
      return res.end();
    }
    if (url.pathname === "/slow") return setTimeout(() => html(SLOW), 4000);
    if (url.pathname === "/login") return html(LOGIN);
    if (url.pathname === "/welcome") return html(page("Act welcome", `<h1>Welcome ${String(url.searchParams.get("name") || "").replace(/[^a-z0-9 ]/gi, "")}</h1><button id="out">Sign out</button>`));
    if (url.pathname === "/fields") return html(FIELDS);
    if (url.pathname === "/next") return html(page("Act next", "<h1>Next page</h1>"));
    if (url.pathname === "/big") return html(BIG);
    res.writeHead(404);
    res.end("not here");
  });
  server.posted = posted;
  server.clicked = clicked;
  return server;
}

function siteE() {
  return http.createServer((req, res) => {
    if (req.url.startsWith("/api/")) return req.socket.destroy();
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
    res.end(page("Act silent", '<button id="go">Go</button>'));
  });
}

function siteF() {
  const clicked = [];
  const server = https.createServer(C.selfSigned(), (req, res) => {
    if (req.method === "POST" && req.url === "/clicked") {
      clicked.push(Date.now());
      res.writeHead(204);
      return res.end();
    }
    if (req.url !== "/") {
      res.writeHead(404);
      return res.end("not here");
    }
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" });
    res.end(page("Act self signed", '<h1>Self signed dev</h1><button id="go">Go</button>', 'document.getElementById("go").addEventListener("click", () => fetch("/clicked", { method: "POST" }));'));
  });
  server.clicked = clicked;
  return server;
}

// The path the cockpit printed is the host's, the state directory stands at
// STATE_DIR here.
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
    return { width: img.width, height: img.height, middle: [...ctx.getImageData(img.width >> 1, img.height >> 1, 1, 1).data] };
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
  const d = siteD();
  await new Promise((resolve) => d.listen(PORT_D, "127.0.0.1", resolve));
  const e = siteE();
  await new Promise((resolve) => e.listen(PORT_E, "127.0.0.1", resolve));
  const f = siteF();
  await new Promise((resolve) => f.listen(PORT_F, "127.0.0.1", resolve));
  const browser = await L.launch("chromium");
  const ctx = await L.newDesktop(browser, "chromium");
  const owner = await ctx.newPage();
  L.wirePage(owner, bag);
  const s = { made: [], dirs: [], exts: [], panels: [], tokens: [SEND_NAME], answers: [] };
  const said = (res) => {
    s.answers.push(res.raw);
    return done(res);
  };
  const tabPage = (url) => X.until(() => s.ext.context.pages().find((one) => one.url().startsWith(url)), Boolean, `no page at ${url}`);
  // A click on button First of a page a confirm holds, the call ended by end,
  // then the user closes the confirm: the click must not land.
  const heldClick = async (name, end, sentence) => {
    const url = `${SITE_D}/fields?n=${name}`;
    const tab = openedTab(said(await open(s.a, url)));
    const fields = await tabPage(url);
    let shown;
    const asked = new Promise((resolve) => { shown = resolve; });
    const hold = (dialog) => {
      if (dialog.message() === "Sure?") shown(dialog);
    };
    s.ext.context.on("dialog", hold);
    try {
      said(await click(s.a, tab, css("#ask")));
      const dialog = await asked;
      failed(await end(click(s.a, tab, css("#first"))), sentence(tab));
      await dialog.dismiss();
      await sleep(2000);
      const log = await fields.textContent("#log");
      assert(log.includes("asked false") && !log.includes("click first"), `the held click landed: ${log}`);
    } finally {
      s.ext.context.off("dialog", hold);
    }
    return tab;
  };
  const offAfter = (ms, off) => async (call) => {
    await sleep(ms);
    await off();
    return call;
  };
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
    s.files = X.unzip((await X.download(owner, "chrome")).bytes);
    s.dir = X.unpack(s.files, X.EVERY_PAGE);
    s.dirs.push(s.dir);
    s.ext = await X.launchWith(s.dir, { scale: 2, ...(await C.trusted()) });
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

    await run("a read lists the links, buttons and fields by number, a field with its value, a password field as filled or empty", async () => {
      s.login = openedTab(said(await open(s.a, `${SITE_D}/login`)));
      const text = said(await readTab(s.a, s.login));
      assert(text.endsWith(`Elements, by the number extension-tab-click and extension-tab-type take:\n[1] field "Name"\n[2] password field "Password" (empty)\n[3] button "Sign in"\n`), JSON.stringify(text.slice(text.indexOf("-----"))));
    });

    await run("a login: typing a name and a password, Enter sends the form, the answers name the field and the page after it and never the password", async () => {
      const name = said(await type(s.a, s.login, at(1), "Ada Lovelace"));
      assert(name === `Typed 12 characters into field "Name" in tab ${s.login}. It shows ${SITE_D}/login, titled "Act login". The focus is on field "Name".`, name);
      const secret = said(await type(s.a, s.login, css("input[type=password]"), PASSWORD));
      assert(secret === `Typed ${[...PASSWORD].length} characters into password field "Password" in tab ${s.login}. It shows ${SITE_D}/login, titled "Act login". The focus is on password field "Password".`, secret);
      const filled = said(await readTab(s.a, s.login));
      assert(filled.includes(`[1] field "Name" = "Ada Lovelace"\n[2] password field "Password" (filled)\n`), filled);
      const sent = said(await press(s.a, s.login, "Enter"));
      assert(sent === `Pressed Enter on password field "Password" in tab ${s.login}. It shows ${SITE_D}/welcome?name=Ada%20Lovelace, titled "Act welcome".`, sent);
      assert(JSON.stringify(d.posted) === '[{"name":"Ada Lovelace","right":true}]', JSON.stringify(d.posted));
      const welcome = said(await readTab(s.a, s.login));
      assert(welcome.includes("Welcome Ada Lovelace") && welcome.endsWith('[1] button "Sign out"\n'), welcome);
      const leaked = s.answers.filter((one) => one.includes(PASSWORD) || one.includes(PASSWORD.slice(0, 6)));
      assert(!leaked.length, `an answer holds the password: ${leaked[0]}`);
    });

    await run("a click by its number in the read follows a link and answers the address and title after it", async () => {
      s.fields = openedTab(said(await open(s.a, `${SITE_D}/fields`)));
      const text = said(await readTab(s.a, s.fields));
      const n = Number((text.match(/\[(\d+)\] link "Next page"/) || [])[1]);
      const first = Number((text.match(/\[(\d+)\] button "First"/) || [])[1]);
      assert(n && first && text.includes('field "Keep" = "old"') && text.includes('editable "Editor"') && text.includes('text area "Note"'), text);
      s.first = first;
      const clicked = said(await click(s.a, s.fields, at(first)));
      assert(clicked === `Clicked button "First" in tab ${s.fields}. It shows ${SITE_D}/fields, titled "Act fields". The focus is on button "First".`, clicked);
      const fields = await tabPage(`${SITE_D}/fields`);
      assert((await fields.textContent("#log")).includes("click first"), await fields.textContent("#log"));
      const next = openedTab(said(await open(s.a, `${SITE_D}/fields`)));
      said(await readTab(s.a, next));
      const went = said(await click(s.a, next, at(n)));
      assert(went === `Clicked link "Next page" in tab ${next}. It shows ${SITE_D}/next, titled "Act next".`, went);
      failed(await click(s.a, next, at(n)), "There is no read of the page the tab shows now, nothing was done. Read it again with extension-tab-read.");
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), next);
    });

    await run("a missing element does nothing and says why in one sentence: no such number, no match, several matches, a covered element is named", async () => {
      failed(await click(s.a, s.fields, at(299)), "Your last read lists no element 299, nothing was done.");
      failed(await click(s.a, s.fields, css("#nothing-here")), "No element matches the selector, nothing was done.");
      failed(await click(s.a, s.fields, css(".twin")), "2 shown elements match the selector, nothing was done. Give one that finds a single element, or a number from your read.");
      failed(await click(s.a, s.fields, css("button[")), "The selector is not valid CSS, nothing was done.");
      failed(await type(s.a, s.fields, css("#first"), "x"), "The element takes no text, nothing was typed.");
      const covered = said(await click(s.a, s.fields, css("#under")));
      assert(covered.startsWith(`Clicked div "Cover", which lies over button "Under" in tab ${s.fields}.`), covered);
      const log = await (await tabPage(`${SITE_D}/fields`)).textContent("#log");
      assert(log.includes("click cover") && !log.includes("click under"), log);
    });

    await run("typing reaches a field kept like React's, a text area with a line break and an editable element; a page that holds keys back keeps them out", async () => {
      const fields = await tabPage(`${SITE_D}/fields`);
      const ctl = said(await type(s.a, s.fields, css("#ctl"), "Hello 👋"));
      assert(ctl.startsWith(`Typed 7 characters into field "Controlled" in tab ${s.fields}.`), ctl);
      const note = said(await type(s.a, s.fields, css("#note"), "line one\nline two"));
      assert(note.startsWith(`Typed 17 characters into text area "Note" in tab ${s.fields}.`), note);
      const edit = said(await type(s.a, s.fields, css("#edit"), "Edited here"));
      assert(edit.startsWith(`Typed 11 characters into editable "Editor" in tab ${s.fields}.`), edit);
      const held = said(await type(s.a, s.fields, css("#code"), "a1b2"));
      assert(held.startsWith(`Typed 2 of 4 characters into field "Code" in tab ${s.fields}.`), held);
      const kept = said(await type(s.a, s.fields, css("#keep"), " and new"));
      assert(kept.startsWith(`Typed 8 characters into field "Keep"`), kept);
      const page = await fields.evaluate(() => ({ state: document.getElementById("state").textContent, ctl: document.getElementById("ctl").value, note: document.getElementById("note").value, edit: document.getElementById("edit").innerText.trim(), code: document.getElementById("code").value, keep: document.getElementById("keep").value }));
      assert(page.state === "state:Hello 👋" && page.ctl === "Hello 👋" && page.note === "line one\nline two" && page.edit === "Edited here" && page.code === "ab" && page.keep === "old and new", JSON.stringify(page));
      const emptied = said(await type(s.a, s.fields, css("#keep"), "", true));
      assert(emptied.startsWith(`Emptied field "Keep" in tab ${s.fields}.`) && (await fields.inputValue("#keep")) === "", emptied);
    });

    await run("keys with modifiers reach the focused element and do what the browser does: Tab and Shift+Tab move the focus, Control+a and Backspace empty, the arrows move the caret, Escape closes a dialog", async () => {
      const fields = await tabPage(`${SITE_D}/fields`);
      said(await click(s.a, s.fields, at(s.first)));
      const tabbed = said(await press(s.a, s.fields, "Tab"));
      assert(tabbed.startsWith(`Pressed Tab on button "First" in tab ${s.fields}.`) && tabbed.endsWith(`The focus is on button "Second".`), tabbed);
      const back = said(await press(s.a, s.fields, "Shift+Tab", "Shift+Tab"));
      assert(back.endsWith(`The focus is on editable "Editor".`), back);
      said(await type(s.a, s.fields, css("#keep"), "ac", true));
      said(await press(s.a, s.fields, "ArrowLeft", "b", "End", "Shift+ArrowLeft", "Shift+ArrowLeft", "x"));
      assert((await fields.inputValue("#keep")) === "ax", await fields.inputValue("#keep"));
      said(await press(s.a, s.fields, "Control+a", "Backspace"));
      assert((await fields.inputValue("#keep")) === "", await fields.inputValue("#keep"));
      said(await press(s.a, s.fields, "Alt+ArrowDown", "Meta+Enter", "Control+Alt+Shift+Delete"));
      const log = await fields.textContent("#log");
      for (const line of ["key Shift+Tab on first", "key Control+a on keep", "key Alt+ArrowDown on keep", "key Meta+Enter on keep", "key Control+Alt+Shift+Delete on keep"]) assert(log.includes(line), `the page saw no ${line}: ${log}`);
      said(await click(s.a, s.fields, css("#open-dialog")));
      assert(await fields.evaluate(() => document.getElementById("dlg").open), "the dialog never opened");
      const closed = said(await press(s.a, s.fields, "Escape"));
      assert(closed.startsWith(`Pressed Escape on button "Inside" in tab ${s.fields}.`) && !(await fields.evaluate(() => document.getElementById("dlg").open)), closed);
    });

    await run("a click that opens a dialog answers at once and says the page does not answer", async () => {
      let asked;
      const shown = new Promise((resolve) => { asked = resolve; });
      const hold = (dialog) => {
        if (dialog.message() === "Sure?") asked(dialog);
      };
      s.ext.context.on("dialog", hold);
      try {
        const t0 = Date.now();
        const text = said(await click(s.a, s.fields, css("#ask")));
        const took = (Date.now() - t0) / 1000;
        assert(took < 10 && text.endsWith("The page does not answer, a dialog may hold it, which only the user closes."), `${took} s: ${text}`);
        await (await shown).dismiss();
      } finally {
        s.ext.context.off("dialog", hold);
      }
    });

    await run("a picture of a tab in the background comes as PNG at the device's pixel ratio into the asking assistant's files, and the user's tab stays in front", async () => {
      s.big = openedTab(said(await open(s.a, `${SITE_D}/big`)));
      const big = await tabPage(`${SITE_D}/big`);
      const view = await big.evaluate(() => ({ w: innerWidth, h: innerHeight, dpr: devicePixelRatio }));
      const text = said(await shoot(s.a, s.big));
      const file = savedAt(text);
      const size = (text.match(/, (\d+)x(\d+) pixels, /) || []).slice(1).map(Number);
      assert(size[1] === view.h * 2 && size[0] >= view.w * 2 && new RegExp(`^Saved a picture of tab ${s.big}, ${size[0]}x${size[1]} pixels, at /\\S+/assistant/instances/${s.a}/workspace/assistant-files/browser-tab-${s.big}\\.png\\. It shows ${SITE_D}/big, titled "Act big"\\.$`).test(text) && view.dpr === 2, `${JSON.stringify(view)} ${text}`);
      const png = await pixel(owner, file);
      assert(png.width === size[0] && png.height === size[1] && JSON.stringify(png.middle.slice(0, 3)) === "[0,128,255]", JSON.stringify(png));
      const user = await tabOf(s.ext, s.userTab);
      const shot = await tabOf(s.ext, s.big);
      assert(user.active && !shot.active, JSON.stringify({ user, shot }));
      failed(await shoot(s.b, s.big), noTab(s.big));
      const others = path.join(STATE_DIR, "assistant", "instances", s.b, "workspace", "assistant-files");
      assert(!fs.existsSync(others) || !fs.readdirSync(others).some((one) => one.endsWith(".png")), "a picture landed with the other assistant");
    });

    await run("only tabs the control opened for the asking assistant: the user's tab, another assistant's and a browser page stay untouched", async () => {
      failed(await click(s.a, s.userTab, css("body")), noTab(s.userTab));
      failed(await press(s.b, s.fields, "Enter"), noTab(s.fields));
      failed(await type(s.b, s.fields, css("#keep"), "x"), noTab(s.fields));
      const inner = openedTab(said(await open(s.a, `${SITE_D}/next`)));
      await s.ext.worker.evaluate(({ id }) => chrome.tabs.update(id, { url: "about:blank" }), { id: inner });
      await X.until(() => tabOf(s.ext, inner), (t) => t && !t.url.startsWith(SITE_D), "the tab never showed the browser's page");
      for (const res of [await click(s.a, inner, css("body")), await press(s.a, inner, "Enter"), await shoot(s.a, inner)]) failed(res, `Tab ${inner} shows a page the extension cannot read.`);
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), inner);
    });

    await run("the cockpit stays closed to click, type, keys and pictures: a ?modal=1 form at a second address with a session and no mark, and the setup's address", async () => {
      const other = await otherAddress();
      const login = await s.ext.context.newPage();
      await login.goto(`${other}/login`, { waitUntil: "domcontentloaded" });
      await login.fill('input[name="username"]', "admin");
      await login.fill('input[name="password"]', "password");
      await Promise.all([login.waitForURL(/\/projects/, { timeout: 15000 }), login.click('button[type="submit"]')]);
      await login.goto(`${other}/api/browser-extension/version`, { waitUntil: "domcontentloaded" });
      await login.evaluate(() => localStorage.removeItem("dc-cockpit"));
      await login.close();
      const tab = openedTab(said(await open(s.a, `${SITE_D}/next`)));
      const posts = [];
      const moved = await tabPage(`${SITE_D}/next`);
      moved.on("request", (req) => { if (req.method() === "POST") posts.push(req.url()); });
      await s.ext.worker.evaluate(({ id, url }) => chrome.tabs.update(id, { url }), { id: tab, url: `${other}/projects/new?modal=1` });
      await X.until(() => moved.url(), (u) => u.startsWith(other), "the tab never moved into the cockpit");
      await moved.waitForLoadState("domcontentloaded");
      const shape = await moved.evaluate(() => ({ meta: Boolean(document.querySelector('meta[name="dc-cockpit"]')), mark: localStorage.getItem("dc-cockpit"), form: Boolean(document.querySelector("form button, form [type=submit]")) }));
      assert(!shape.meta && shape.mark === null && shape.form, `the fragment is not the unmarked form the check needs: ${JSON.stringify(shape)}`);
      for (const res of [await readTab(s.a, tab), await click(s.a, tab, css("form [type=submit], form button")), await type(s.a, tab, css("input"), "x"), await press(s.a, tab, "Enter"), await shoot(s.a, tab)]) failed(res, atCockpit(tab));
      await s.ext.worker.evaluate(({ id, url }) => chrome.tabs.update(id, { url }), { id: tab, url: `${BASE}/projects` });
      await X.until(() => tabOf(s.ext, tab), (t) => t && t.url.startsWith(BASE), "the tab never moved to the setup's address");
      await sleep(1000);
      for (const res of [await click(s.a, tab, css("body")), await press(s.a, tab, "Tab"), await shoot(s.a, tab)]) failed(res, atCockpit(tab));
      assert(!posts.length, `the cockpit got a post: ${posts.join(", ")}`);
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), tab);
    });

    await run("a page whose server leaves the cockpit check unanswered is left alone", async () => {
      const tab = openedTab(said(await open(s.a, `${SITE_E}/`)));
      for (const res of [await readTab(s.a, tab), await click(s.a, tab, css("#go")), await press(s.a, tab, "Enter"), await shoot(s.a, tab)]) failed(res, silent(tab));
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), tab);
    });

    await run("a page whose certificate the user accepted in its tab is read and clicked, the tab asks its server whether it is the cockpit", async () => {
      if (!ORIGIN.startsWith("https:")) return "the cockpit runs without TLS, the browser trusts every certificate";
      const before = new Set(s.ext.context.pages());
      const tab = openedTab(said(await open(s.a, `${SITE_F}/`)));
      const warned = await X.until(() => s.ext.context.pages().find((one) => !before.has(one)), Boolean, "the tab of site F never showed");
      await warned.bringToFront();
      await warned.click("#details-button");
      await Promise.all([warned.waitForSelector("#go", { timeout: 15000 }), warned.click("#proceed-link")]);
      await s.user.bringToFront();
      const text = said(await readTab(s.a, tab));
      assert(text.includes("Self signed dev") && text.includes('[1] button "Go"'), text);
      const went = said(await click(s.a, tab, at(1)));
      assert(went.startsWith(`Clicked button "Go" in tab ${tab}. It shows ${SITE_F}/, titled "Act self signed".`), went);
      await X.until(() => f.clicked.length, (n) => n === 1, "the click never reached site F");
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), tab);
    });

    await run("a click sent while its tab loads does nothing once Control went off, and the tab stays out of the group", async () => {
      const tab = openedTab(said(await open(s.a, `${SITE_D}/next`)));
      await s.ext.worker.evaluate(({ id, url }) => chrome.tabs.update(id, { url }), { id: tab, url: `${SITE_D}/slow` });
      await X.until(() => s.ext.worker.evaluate((id) => chrome.tabs.get(id).then((t) => `${t.status} ${t.pendingUrl || ""}`), tab), (t) => t.startsWith(`loading ${SITE_D}/slow`), "the tab never loaded the slow page");
      const t0 = Date.now();
      failed(await offAfter(1000, () => switchControl(s.panel, false))(click(s.a, tab, css("#b"))), `The browser ${CONTROL_NAME} switched Control off before it answered.`);
      await X.until(() => s.ext.worker.evaluate((id) => chrome.tabs.get(id).then((t) => t.status), tab), (status) => status === "complete", "the slow page never loaded", 15000);
      await sleep(Math.max(0, 7000 - (Date.now() - t0)));
      const now = await tabOf(s.ext, tab);
      assert(!d.clicked.length && now && now.group === "", `after Off: ${d.clicked.length} clicks, ${JSON.stringify(now)}`);
      await s.ext.worker.evaluate((id) => chrome.tabs.remove(id), tab);
      await switchControl(s.panel, true);
    });

    await run("a click a dialog holds does nothing when the dialog closes after its answer was given up", async () => {
      await heldClick("late", (call) => call, (tab) => `Tab ${tab} did not answer within 30 seconds. A dialog or a load that never ends keeps a page from answering.`);
    });

    await run("Control off: click, type, keys and pictures fail at once in one sentence", async () => {
      await switchControl(s.panel, false);
      for (const res of [await click(s.a, s.fields, at(1)), await type(s.a, s.fields, css("#keep"), "x"), await press(s.a, s.fields, "Enter"), await shoot(s.a, s.fields)]) failed(res, C.NOT_ON);
    });

    await run("a click a dialog holds does nothing when the dialog closes after Control went off", async () => {
      await switchControl(s.panel, true);
      await heldClick("off", offAfter(1000, () => switchControl(s.panel, false)), () => `The browser ${CONTROL_NAME} switched Control off before it answered.`);
    });

    await run("a click a dialog holds does nothing when the dialog closes after the token was revoked", async () => {
      await switchControl(s.panel, true);
      await heldClick("revoked", offAfter(1000, () => X.revokeToken(owner, CONTROL_NAME)), () => `The control token of the browser ${CONTROL_NAME} was revoked. Ask the user to make a new one in Settings › Browser.`);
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
    d.closeAllConnections();
    d.close();
    e.closeAllConnections();
    e.close();
    f.closeAllConnections();
    f.close();
    await ctx.close().catch(() => {});
    await browser.close().catch(() => {});
  }
  process.exit(L.report("BROWSER EXTENSION CONTROL ACT", results, bag) ? 1 : 0);
}

main();
