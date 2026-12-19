const fs = require("fs");
const L = require("./lib");
const X = require("./browser-extension-fixture");
const { assert, BASE, sleep } = L;

// A note sent from the extension's panel with nothing picked
// (internal/browserextension/addon panel.js and background.js, the page form
// of @dc/browser-context, internal/assistant picked.go, chat_picked.gohtml),
// Chromium only. The tab's page goes along as a pick reads it: Send and Copy
// follow the note, the Markdown and the card name the page alone, on a page
// the extension cannot read and against a cockpit that offers an extension
// before 1.1.0 the panel says why Send stays off. Instance and sites as for
// browser-extension.js.

process.env.NODE_TLS_REJECT_UNAUTHORIZED = "0";
const { TAG, PROJECT, ORIGIN, SITE_A, SHOTS } = X;
const TOKEN_NAME = `Note ${TAG}`;
const HEADING = "## Picked with the browser extension";
const UNREAD_CLOSED = "The extension cannot read this page, browser pages and the extension stores stay closed to it.";
const UNREAD_CLICK = "The extension cannot read this page until you click its button in the toolbar or press its key.";
const OLD_COCKPIT = "Update the cockpit to send a note without a pick.";

const shownText = (selector) => `((el) => { if (!el) return ""; const st = getComputedStyle(el); const b = el.getBoundingClientRect(); return st.display !== "none" && st.visibility !== "hidden" && b.width > 0 && b.height > 0 ? el.innerText.trim() : ""; })(document.querySelector(${JSON.stringify(selector)}))`;
const shownButton = (selector) => `((el) => { const st = getComputedStyle(el); const b = el.getBoundingClientRect(); return { seen: st.display !== "none" && st.visibility !== "hidden" && b.width > 0 && b.height > 0, off: el.disabled }; })(document.querySelector(${JSON.stringify(selector)}))`;

const actions = (panel) => panel.eval(`({
  send: ${shownButton("[data-send]")},
  copy: ${shownButton("[data-copy]")},
  hint: ${shownText("[data-hint]")},
  menu: ${shownText("[data-menu]")},
  note: document.querySelector("[data-note]").value,
})`);

const on = (a) => a.send.seen && !a.send.off && a.copy.seen && !a.copy.off;
const off = (a) => a.send.seen && a.send.off && a.copy.seen && a.copy.off;

function pageMarkdown(note, url, title, viewport) {
  return `${note}\n\n${HEADING}\n\nNothing picked, sent from \`${url}\` (\`${title}\`), viewport ${viewport}.`;
}

async function viewportOf(site) {
  return site.evaluate(() => `${innerWidth}×${innerHeight}`);
}

async function lastMessage(page, id) {
  return page.evaluate(async (one) => {
    const got = await (await fetch(`/assistants/instances/${one}?full=true`, { headers: { Accept: "application/json" } })).json();
    return { title: got.title, coder: got.coderId, message: got.messages.filter((m) => m.role === "user").pop() || null };
  }, id);
}

async function typeNote(panel, text) {
  await panel.click("[data-note]");
  await panel.eval(() => { const box = document.querySelector("[data-note]"); box.select(); });
  await panel.key("Backspace", "Backspace", 8);
  if (text) await panel.type(text);
}

async function sendTo(panel, row) {
  await panel.click("[data-send]");
  await panel.waitFor("document.querySelectorAll('[data-menu] [role=menuitem]').length > 1", 8000, "the send menu");
  await panel.clickText("[data-menu] [role=menuitem]", row);
  return X.until(() => X.panelState(panel), (p) => p.status && !p.sending, "the send never ended", 15000);
}

const cardOf = (page, note) => page.evaluate((text) => {
  const vis = (n) => { if (!n) return false; const st = getComputedStyle(n); const b = n.getBoundingClientRect(); return st.display !== "none" && st.visibility !== "hidden" && b.width > 0 && b.height > 0; };
  const message = [...document.querySelectorAll("[data-assistant-message]")].find((one) => one.querySelector("[data-assistant-text]")?.innerText.trim() === text);
  const card = message?.querySelector("[data-picked]");
  if (!card) return null;
  const box = card.getBoundingClientRect();
  return {
    note: vis(message.querySelector("[data-assistant-text]")),
    seen: vis(card),
    head: card.querySelector("[data-picked-fold] .fw-medium")?.innerText.trim() || "",
    via: card.querySelector("[data-picked-via]")?.textContent.trim() || "",
    page: vis(card.querySelector("[data-picked-page]")) ? card.querySelector("[data-picked-page]").innerText.trim() : "",
    chips: card.querySelectorAll("[data-picked-chip]").length,
    chipRow: Boolean(card.querySelector("[data-picked-chips]")),
    open: vis(card.querySelector("[data-picked-body]")),
    sections: card.querySelectorAll("[data-picked-section]").length,
    copy: vis(card.querySelector("[data-picked-body] [data-copy]")),
    inside: box.left >= 0 && box.right <= document.documentElement.clientWidth + 0.5,
  };
}, note);

async function main() {
  const results = [];
  const bag = { consoleErrors: [], pageErrors: [], cdnNoise: [] };
  const run = async (name, fn) => {
    if (!(process.env.CHECK ? process.env.CHECK.split(",").some((t) => name.toLowerCase().includes(t.trim().toLowerCase())) : true)) return;
    const t0 = Date.now();
    try { const d = await fn(); results.push({ name: `[chromium] ${name}`, status: "PASS", detail: d || "", ms: Date.now() - t0 }); }
    catch (e) { results.push({ name: `[chromium] ${name}`, status: "FAIL", detail: e.message.split("\n")[0], ms: Date.now() - t0 }); }
  };
  const sites = await X.start(ORIGIN);
  const browser = await L.launch("chromium");
  const ctx = await L.newDesktop(browser, "chromium");
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  const s = { made: [], dirs: [], exts: [] };
  try {
    await L.login(page);
    await L.dismissUpdate(page);
    await L.createProject(page, PROJECT);
    s.coder = new URL(await L.createSession(page, PROJECT, `extn-${TAG}`, "claude")).pathname.split("/").pop();
    s.assistant = JSON.parse((await X.postAs(page, "/assistants/new", { coder: "claude" })).text).id;
    s.made.push(s.assistant);
    s.title = `Notes ${TAG}`;
    await X.postAs(page, `/assistants/${s.assistant}`, { form: "rename", title: s.title });
    s.token = await X.makeToken(page, TOKEN_NAME);
    const targets = (await X.request("GET", "/api/browser-extension/targets", { token: s.token })).json;
    s.coderName = targets.coders.find((one) => one.id === s.coder).name;
    s.newWith = targets.assistantCoders;
    s.files = X.unzip((await X.download(page, "chrome")).bytes);

    const dir = X.unpack(s.files, X.EVERY_PAGE);
    s.dirs.push(dir);
    s.ext = await X.launchWith(dir);
    s.exts.push(s.ext);
    const ok = await X.setUp(s.ext, ORIGIN, s.token);
    assert(!ok.error, ok.said);
    await ok.page.close();
    s.site = await s.ext.context.newPage();
    await s.site.goto(`${SITE_A}/plain`);
    await X.press(s.ext, s.site);
    s.panel = await X.panelOf(s.ext, s.site);
    await X.until(() => X.panelState(s.panel), (p) => p.picking, "the button did not pick");
    await s.site.keyboard.press("Escape");
    await X.until(() => X.panelState(s.panel), (p) => !p.picking, "Escape did not end picking");

    await run("with an empty tray Send and Copy stay off without a note and with spaces alone, and come on once the note has text", async () => {
      const empty = await actions(s.panel);
      assert(off(empty) && empty.note === "" && (await X.chips(s.panel)).length === 0 && /then click an element in the page\.$/.test(empty.hint), JSON.stringify(empty));
      await typeNote(s.panel, "   ");
      const spaces = await actions(s.panel);
      assert(off(spaces), `spaces alone: ${JSON.stringify(spaces)}`);
      await s.panel.key("Enter", "Enter", 13, 2);
      await sleep(300);
      assert((await actions(s.panel)).menu === "", "Ctrl+Enter opened the menu without a note");
      await typeNote(s.panel, `Wider ${TAG}`);
      const typed = await actions(s.panel);
      assert(on(typed) && /then click an element in the page\.$/.test(typed.hint), JSON.stringify(typed));
      await typeNote(s.panel, "");
      assert(off(await actions(s.panel)), "Send and Copy stayed on after the note was emptied");
    });

    await run("Copy with a note alone writes the note and the page of the tab, its address, title and viewport as a pick reads them", async () => {
      s.note = `Make the header ${TAG} calmer.`;
      await typeNote(s.panel, s.note);
      await s.panel.eval(() => {
        window.copied = "";
        Object.defineProperty(navigator.clipboard, "writeText", { configurable: true, value: async (text) => { window.copied = text; } });
      });
      await s.panel.click("[data-copy]");
      s.copied = await X.until(() => s.panel.eval(() => window.copied), (t) => t, "Copy wrote nothing");
      s.viewport = await viewportOf(s.site);
      const want = pageMarkdown(s.note, `${SITE_A}/plain`, "Plain page", s.viewport);
      assert(s.copied === want, `copied ${JSON.stringify(s.copied)}, want ${JSON.stringify(want)}`);
      assert((await X.panelState(s.panel)).status === "Copied as Markdown.", "Copy says nothing");
    });

    await run("a note alone to an assistant: the assistant reads the copied Markdown, the status line names it, the note clears and Send and Copy go off", async () => {
      const done = await sendTo(s.panel, s.title);
      const link = await s.panel.eval(() => document.querySelector("[data-status] [data-open]")?.href || "");
      assert(done.status === `Sent to ${s.title}. Open the assistant` && link === `${ORIGIN}/assistants/${s.assistant}`, `${done.status} ${link}`);
      const after = await actions(s.panel);
      assert(after.note === "" && off(after), JSON.stringify(after));
      const got = await X.until(() => lastMessage(page, s.assistant), (m) => m.message, "the assistant got nothing");
      assert(got.message.content === s.copied, `the assistant read ${JSON.stringify(got.message.content.slice(0, 300))}`);
      await s.site.reload();
      await sleep(500);
      assert((await X.panelState(s.panel)).note === "", "the sent note came back after a reload");
    });

    for (const [kind, size] of [["desktop", null], ["phone 390x844", { width: 390, height: 844 }]]) {
      await run(`${kind}: the thread shows the note with a folded card of the page alone, no chip, a tap unfolds Copy as Markdown and folds it again`, async () => {
        const context = size ? await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: size }) : ctx;
        const view = size ? await context.newPage() : page;
        try {
          if (size) {
            L.wirePage(view, bag);
            await L.login(view);
            await L.dismissUpdate(view);
          }
          await view.goto(`${BASE}/assistants/${s.assistant}`, { waitUntil: "domcontentloaded" });
          await view.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
          const folded = await X.until(() => cardOf(view, s.note), (c) => c && c.seen, "the thread shows no card");
          const address = `${new URL(SITE_A).host}/plain`;
          assert(folded.note && folded.head.startsWith("From the extension") && folded.via === `via ${TOKEN_NAME}` && folded.page === `Plain page · ${address} · ${s.viewport}` && folded.chips === 0 && !folded.chipRow && !folded.open && folded.inside, JSON.stringify(folded));
          const fold = await view.evaluateHandle((text) => [...document.querySelectorAll("[data-assistant-message]")].find((one) => one.querySelector("[data-assistant-text]")?.innerText.trim() === text).querySelector("[data-picked-fold]"), s.note);
          if (size) await fold.tap();
          else await fold.click();
          const open = await X.until(() => cardOf(view, s.note), (c) => c.open, "the card did not unfold");
          assert(open.sections === 0 && open.copy && open.page === folded.page && open.inside, JSON.stringify(open));
          if (SHOTS) await view.screenshot({ path: `${SHOTS}/note-card-${size ? "phone" : "desktop"}.png` });
          if (size) await fold.tap();
          else await fold.click();
          await X.until(() => cardOf(view, s.note), (c) => !c.open, "the card did not fold again");
        } finally {
          if (size) await context.close();
        }
      });
    }

    await run("a note alone to a new assistant starts it named after the note's first line", async () => {
      const first = `Fresh look ${TAG}`;
      await typeNote(s.panel, `${first}\nsecond line ${TAG}`);
      const row = s.newWith.length === 1 ? "New assistant" : `New with ${s.newWith[0].name}`;
      const done = await sendTo(s.panel, row);
      const link = await s.panel.eval(() => document.querySelector("[data-status] [data-open]")?.href || "");
      const id = link.split("/assistants/")[1] || "";
      if (id) s.made.push(id);
      assert(done.status === `Sent to ${first}. Open the assistant` && id && id !== s.assistant, `${done.status} ${link}`);
      const made = await X.until(() => lastMessage(page, id), (m) => m.message, "the new assistant got nothing");
      assert(made.title === first && made.message.content === pageMarkdown(`${first}\nsecond line ${TAG}`, `${SITE_A}/plain`, "Plain page", await viewportOf(s.site)), JSON.stringify({ title: made.title, content: made.message.content }));
    });

    await run("a note alone to a running coder types the same Markdown in", async () => {
      const note = `Coder note ${TAG}`;
      await typeNote(s.panel, note);
      const done = await sendTo(s.panel, s.coderName);
      assert(done.status === `Sent to ${s.coderName}. Open the coder` && done.note === "", JSON.stringify(done));
      await X.until(() => page.evaluate(async (id) => (await (await fetch(`/coders/${id}/copy?lines=300`)).json()).text || "", s.coder), (t) => t.includes(note) && t.includes("Nothing picked, sent from") && t.includes(`${SITE_A}/plain`), "the coder never showed the message", 15000);
    });

    await run("the page is the panel's tab's: a note in a second tab's panel sends that tab's page, the first tab keeps its own note", async () => {
      const noteA = `Kept in A ${TAG}`;
      await s.site.bringToFront();
      await typeNote(s.panel, noteA);
      await sleep(500);
      const other = await s.ext.context.newPage();
      let otherPanel = null;
      try {
        await other.goto(`${SITE_A}/second`);
        otherPanel = await X.openPanel(s.ext, other);
        await X.until(() => actions(otherPanel), (a) => a.note === "" && off(a), "the second tab's panel shows a note");
        const noteB = `From B ${TAG}`;
        await typeNote(otherPanel, noteB);
        const done = await sendTo(otherPanel, s.title);
        assert(done.status === `Sent to ${s.title}. Open the assistant`, done.status);
        const got = await X.until(() => lastMessage(page, s.assistant), (m) => m.message && m.message.content.startsWith(noteB), "the second tab's note never arrived");
        assert(got.message.content === pageMarkdown(noteB, `${SITE_A}/second`, "Second page", await viewportOf(other)), got.message.content);
        await s.site.bringToFront();
        await X.until(() => actions(s.panel), (a) => a.note === noteA && on(a), "the first tab lost its note");
      } finally {
        await otherPanel?.close();
        await other.close();
      }
      await typeNote(s.panel, "");
    });

    await run("a browser page keeps Send and Copy off with a note and says the extension cannot read it, Ctrl+Enter opens no menu", async () => {
      const closed = await s.ext.context.newPage();
      let closedPanel = null;
      try {
        await closed.goto("chrome://version");
        await X.press(s.ext, closed);
        closedPanel = await X.panelOf(s.ext, closed);
        await X.until(() => actions(closedPanel), (a) => a.note === "", "the browser page's panel shows a note");
        await typeNote(closedPanel, `Closed ${TAG}`);
        const state = await X.until(() => actions(closedPanel), (a) => a.hint === UNREAD_CLOSED, "the panel does not say it cannot read the page");
        assert(off(state), JSON.stringify(state));
        await closedPanel.key("Enter", "Enter", 13, 2);
        await closedPanel.click("[data-send]");
        await sleep(400);
        const after = await actions(closedPanel);
        assert(after.menu === "" && off(after) && (await X.panelState(closedPanel)).status === "", JSON.stringify(after));
      } finally {
        await closedPanel?.close();
        await closed.close();
      }
    });

    await run("against a cockpit that offers an extension before 1.1.0 a note alone keeps Send off with one sentence, Copy works and a pick still sends", async () => {
      const panelTarget = s.panel.sessionId;
      const fake = Buffer.from(JSON.stringify({ extension: "1.0.0", api: [1] })).toString("base64");
      let asked = 0;
      const onPaused = (event) => {
        if (event.sessionId !== panelTarget) return;
        const message = JSON.parse(event.message);
        if (message.method !== "Fetch.requestPaused") return;
        asked += 1;
        void s.panel.send("Fetch.fulfillRequest", { requestId: message.params.requestId, responseCode: 200, responseHeaders: [{ name: "Content-Type", value: "application/json" }], body: fake });
      };
      s.ext.session.on("Target.receivedMessageFromTarget", onPaused);
      try {
        await s.panel.send("Fetch.enable", { patterns: [{ urlPattern: `${ORIGIN}/api/browser-extension/version` }] });
        await s.site.bringToFront();
        // A focus right after the save, as a click into the panel brings, must
        // not cancel the question the save asks the cockpit.
        await s.panel.eval(() => new Promise((heard) => {
          const behind = new BroadcastChannel("dc-extension-setup");
          behind.onmessage = () => {
            behind.close();
            window.dispatchEvent(new Event("focus"));
            heard();
          };
          new BroadcastChannel("dc-extension-setup").postMessage("saved");
        }));
        await typeNote(s.panel, `Old cockpit ${TAG}`);
        const state = await X.until(() => actions(s.panel), (a) => a.hint === OLD_COCKPIT, "the panel does not say the cockpit is too old");
        assert(state.send.seen && state.send.off && !state.copy.off && (await X.panelState(s.panel)).alert === "", JSON.stringify(state));
        await s.panel.eval(() => window.dispatchEvent(new Event("focus")));
        await s.panel.click("[data-send]");
        await sleep(400);
        assert((await actions(s.panel)).menu === "", "Send opened the menu");
        assert(asked === 1, `a focus within 30 seconds of the last question asked the cockpit again, ${asked} questions`);
        await X.press(s.ext, s.site);
        await X.until(() => X.panelState(s.panel), (p) => p.picking, "no picking");
        await X.pickAt(s.site, "#buy");
        await X.until(() => X.chips(s.panel), (c) => c.length === 1, "no pick");
        const picked = await actions(s.panel);
        assert(on(picked), JSON.stringify(picked));
        const done = await sendTo(s.panel, s.title);
        assert(done.status === `Sent to ${s.title}. Open the assistant`, done.status);
        const got = await X.until(() => lastMessage(page, s.assistant), (m) => m.message && m.message.content.startsWith(`Old cockpit ${TAG}`), "the pick never arrived");
        assert(got.message.content.includes("- Selector: `#buy`"), got.message.content.slice(0, 300));
      } finally {
        await s.panel.send("Fetch.disable").catch(() => {});
        s.ext.session.off("Target.receivedMessageFromTarget", onPaused);
        await s.panel.eval(() => new BroadcastChannel("dc-extension-setup").postMessage("saved")).catch(() => {});
      }
    });

    await run("without access to every page a tab that opened another site keeps Send off and says to click the button, a press lets the note go with that tab's page", async () => {
      const own = X.unpack(s.files, [ORIGIN]);
      s.dirs.push(own);
      const ext = await X.launchWith(own);
      s.exts.push(ext);
      const setup = await X.setUp(ext, ORIGIN, s.token, { every: false });
      assert(!setup.error, setup.said);
      await setup.page.close();
      const first = await ext.context.newPage();
      await first.goto(`${SITE_A}/plain`);
      const panel = await X.openPanel(ext, first);
      await first.goto(`${X.SITE_A_AGAIN}/second`);
      const note = `Unclicked ${TAG}`;
      await typeNote(panel, note);
      const state = await X.until(() => actions(panel), (a) => a.hint === UNREAD_CLICK, "the panel does not say to click the button");
      assert(off(state), JSON.stringify(state));
      await X.press(ext, first);
      await X.until(() => X.panelState(panel), (p) => p.picking, "the press did not pick");
      await first.keyboard.press("Escape");
      await X.until(() => X.panelState(panel), (p) => !p.picking, "Escape did not end picking");
      const now = await X.until(() => actions(panel), (a) => on(a), "the press did not let the note go");
      assert(/then click an element in the page\.$/.test(now.hint), JSON.stringify(now));
      const done = await sendTo(panel, s.title);
      assert(done.status === `Sent to ${s.title}. Open the assistant`, done.status);
      const got = await X.until(() => lastMessage(page, s.assistant), (m) => m.message && m.message.content.startsWith(note), "the note never arrived");
      assert(got.message.content === pageMarkdown(note, `${X.SITE_A_AGAIN}/second`, "Second page", await viewportOf(first)), got.message.content);
      await panel.close();
    });
  } catch (e) {
    results.push({ name: "[chromium] FATAL", status: "FAIL", detail: e.stack || e.message });
  } finally {
    try {
      await s.panel?.close();
      for (const ext of s.exts) await ext.close();
      for (const dir of s.dirs) fs.rmSync(dir, { recursive: true, force: true });
      await X.revokeToken(page, TOKEN_NAME);
      for (const one of s.made) await X.postAs(page, `/assistants/${one}`, { form: "delete" });
      if (s.coder) await X.postAs(page, `/coders/${s.coder}/delete`, {});
      await L.deleteProject(page, PROJECT);
    } catch (e) {
      results.push({ name: "[chromium] cleanup", status: "FAIL", detail: e.message });
    }
    sites.close();
    await ctx.close().catch(() => {});
    await browser.close().catch(() => {});
  }
  process.exit(L.report("BROWSER EXTENSION NOTE", results, bag) ? 1 : 0);
}

main();
