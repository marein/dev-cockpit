const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;
const { guestPage } = require("./project-share-guest");

// Not a runner of its own: assistant-quotes-ux.js runs these checks over its
// scratch assistant and project for a 390px touch phone, an editor assistant
// tab and a read only guest share link.

const PREVIEW = "dc-assistant [data-assistant-quote-preview]";
const ORIGIN = new URL(BASE).origin;

async function surfaceChecks({ browser, page, run, mobilePage, bag, fx, helpers }) {
  const { TAG, BOX, POP, QUOTE, fetchRaw, postAs, postJSON, openAssistant, waitIdle, snapshotTurn, waitTurnSettled, sendEcho, visibleBox, pickInScope, readTray, readEntries, readLastPromptFile, readFollowState, verifySpotlight } = helpers;

  await run("voice dictation, leading slash skill, manual quotes and Markdown blockquotes stay compatible", async () => {
    await openAssistant(page, fx.id);
    await L.stubMicrophone(page);
    await page.route("**/stt", L.answerSTT);
    try {
      const sttUrl = await page.getAttribute("dc-assistant", "stt-url");
      await page.locator('[data-assistant-log] [data-role="assistant"]').last().locator("[data-assistant-quote-msg]").click();
      if (sttUrl) {
        const micState = await page.evaluate(() => {
          const btn = document.querySelector("dc-assistant [data-assistant-send]");
          return { icon: btn?.querySelector("i")?.className || "", label: btn?.getAttribute("aria-label") || "" };
        });
        assert(micState.icon.includes("ti-microphone") && micState.label === "Hold to record", `voice mic not ready with quote in tray: ${JSON.stringify(micState)}`);
        const beforeVoice = await snapshotTurn(page);
        const beforeUsers = await page.locator('[data-assistant-log] [data-role="user"]').count();
        await page.click("dc-assistant [data-assistant-send]");
        await page.waitForSelector("dc-assistant [data-assistant-talk-discard]:not(.d-none)", { timeout: 5000 });
        await sleep(500);
        await page.click("dc-assistant [data-assistant-send]");
        await page.waitForFunction((n) => document.querySelectorAll('[data-assistant-log] [data-role="user"]').length > n, beforeUsers, { timeout: 15000 });
        await waitTurnSettled(page, beforeVoice);
        const spoken = await readEntries(page, '[data-assistant-log] [data-role="user"]');
        assert(spoken.entries.length === 1 && spoken.text === "MAGIC spoken words", `voice send with quote failed: ${JSON.stringify(spoken)}`);
      } else {
        await page.click("dc-assistant [data-quote-tray-remove]");
      }
    } finally {
      await page.unroute("**/stt", L.answerSTT);
    }

    await page.locator('[data-assistant-log] [data-role="assistant"]').last().locator("[data-assistant-quote-msg]").click();
    const beforeSkill = await snapshotTurn(page);
    await page.fill(BOX, "/my-skill SHOW_PROMPT");
    await page.click("dc-assistant [data-assistant-send]");
    await waitTurnSettled(page, beforeSkill);
    const skillPrompt = await readLastPromptFile(page);
    assert(skillPrompt.startsWith("/my-skill SHOW_PROMPT"), `slash skill not at byte 0:\n${skillPrompt}`);
    assert(skillPrompt.includes("Quoted from your earlier answer:"), `slash skill prompt missed quote block:\n${skillPrompt}`);

    const beforeManual = await snapshotTurn(page);
    await page.fill(BOX, "> manual line one\n> manual line two\n\nManual reply body");
    await page.keyboard.press("Enter");
    await waitTurnSettled(page, beforeManual);
    await sendEcho(page, fx.id, ["> assistant markdown blockquote line", "", "Normal line."]);
    await openAssistant(page, fx.id);
    const quoteStyles = await page.evaluate(() => {
      const manualBubble = [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].find((b) => b.textContent.includes("Manual reply body"));
      const uq = manualBubble?.querySelector("blockquote.dc-user-quote");
      const mq = [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"] .markdown blockquote')].pop();
      const read = (el) => {
        if (!el) return null;
        const cs = getComputedStyle(el);
        return { borderLeftWidth: parseFloat(cs.borderLeftWidth), borderLeftColor: cs.borderLeftColor, bg: cs.backgroundColor, text: el.textContent.trim() };
      };
      return { user: read(uq), md: read(mq) };
    });
    assert(quoteStyles.user && quoteStyles.user.borderLeftWidth >= 3 && quoteStyles.user.text.includes("manual line one"), `manual quote style: ${JSON.stringify(quoteStyles.user)}`);
    assert(quoteStyles.md && quoteStyles.md.borderLeftWidth >= 3 && quoteStyles.md.bg !== "rgba(0, 0, 0, 0)" && quoteStyles.md.text.includes("assistant markdown blockquote line"), `markdown blockquote style: ${JSON.stringify(quoteStyles.md)}`);
    return "voice, /my-skill byte 0, manual quote and Markdown blockquote verified";
  });

  await run("light and dark themes paint distinct speaker borders, tinted surfaces and readable contrast", async () => {
    await postJSON(page, `/assistants/${fx.id}`, {
      form: "message",
      message: "Theme check bubble",
      quotes: JSON.stringify([
        { messageId: fx.earlyUserId, text: "Opening paragraph", comment: "", whole: false },
        { messageId: fx.earlyAnswerId, text: "distinct early target phrase", comment: "", whole: false },
      ]),
    });
    await waitIdle(page, fx.id);
    await postJSON(page, `/assistants/${fx.id}`, {
      form: "draft",
      message: "",
      quotes: JSON.stringify([{ messageId: fx.earlyAnswerId, text: "distinct early target phrase", comment: "", whole: false }]),
    });

    try {
      for (const theme of ["light", "dark"]) {
        await page.evaluate((t) => localStorage.setItem("dc-theme", t), theme);
        await openAssistant(page, fx.id);
        await page.evaluate(() => document.activeElement?.blur());
        await pickInScope(page, "Normal line", "Normal line", { role: "assistant" });
        await sleep(150);
        const painted = await page.evaluate((wantTheme) => {
          const canvas = document.createElement("canvas");
          canvas.width = 1;
          canvas.height = 1;
          const c2d = canvas.getContext("2d");
          const rgba = (css) => {
            c2d.clearRect(0, 0, 1, 1);
            c2d.fillStyle = css;
            c2d.fillRect(0, 0, 1, 1);
            const [r, g, b, a] = c2d.getImageData(0, 0, 1, 1).data;
            return { r, g, b, a };
          };
          const lum = ({ r, g, b }) => {
            const lin = [r, g, b].map((v) => {
              const s = v / 255;
              return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
            });
            return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2];
          };
          const contrast = (fg, bg) => {
            const l1 = Math.max(lum(fg), lum(bg));
            const l2 = Math.min(lum(fg), lum(bg));
            return (l1 + 0.05) / (l2 + 0.05);
          };
          const read = (el) => {
            if (!el) return null;
            const cs = getComputedStyle(el);
            const fg = rgba(cs.color);
            const bg = rgba(cs.backgroundColor);
            const border = rgba(cs.borderLeftColor);
            return {
              bw: parseFloat(cs.borderLeftWidth),
              border: `${border.r},${border.g},${border.b},${border.a}`,
              bgA: bg.a,
              contrast: Number(contrast(fg, bg).toFixed(2)),
            };
          };
          const lastUser = [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].pop();
          return {
            scheme: document.documentElement.getAttribute("data-bs-theme"),
            userCard: read(lastUser?.querySelector('[data-quote-card][data-quote-tone="user"]')),
            asstCard: read(lastUser?.querySelector('[data-quote-card][data-quote-tone="assistant"]')),
            trayCard: read(document.querySelector("dc-assistant [data-quote-tray-card]")),
            pop: read(document.querySelector("dc-assistant [data-assistant-quote-pop]")),
            userQuote: read([...document.querySelectorAll("blockquote.dc-user-quote")].pop()),
            mdQuote: read([...document.querySelectorAll(".dc-msg .markdown blockquote")].pop()),
            wantTheme,
          };
        }, theme);
        assert(painted.scheme === theme, `expected theme ${theme}, got ${painted.scheme}`);
        assert(painted.userCard && painted.asstCard && painted.userCard.bw >= 3 && painted.asstCard.bw >= 3, `${theme} cards: ${JSON.stringify(painted)}`);
        assert(painted.userCard.border !== painted.asstCard.border, `${theme} user and assistant borders matched: ${painted.userCard.border}`);
        for (const [name, sample] of [["userCard", painted.userCard], ["asstCard", painted.asstCard], ["trayCard", painted.trayCard], ["pop", painted.pop], ["userQuote", painted.userQuote], ["mdQuote", painted.mdQuote]]) {
          assert(sample && sample.bgA > 0 && sample.contrast >= 4.5, `${theme} ${name} contrast failed: ${JSON.stringify(sample)}`);
        }
      }
    } finally {
      await page.evaluate(() => localStorage.removeItem("dc-theme")).catch(() => {});
      await postJSON(page, `/assistants/${fx.id}`, { form: "draft", message: "" }).catch(() => {});
    }
    return "light and dark contrast and speaker borders verified";
  });

  await run("390px touch phone shows preview pill clear of selection and jump to end, compact tray buttons, head fold Quote and jump spotlight", async () => {
    const mp = await mobilePage();
    try {
      await openAssistant(mp, fx.id);
      const target = await mp.evaluate(() => {
        const s = document.querySelector("dc-assistant [data-assistant-scroll]");
        const minRest = 180;
        const maxTop = Math.max(0, s.scrollHeight - s.clientHeight - minRest);
        s.scrollTop = Math.max(0, s.scrollHeight - s.clientHeight - 450);
        const sb = s.getBoundingClientRect();
        const msgs = [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"][data-message-id]')].slice(0, -1);
        let picked = null;
        for (const msg of msgs.reverse()) {
          const textRoot = msg.querySelector("[data-assistant-text]");
          if (!textRoot) continue;
          const walk = document.createTreeWalker(textRoot, NodeFilter.SHOW_TEXT);
          for (let n = walk.nextNode(); n; n = walk.nextNode()) {
            if (n.parentElement?.closest("a, button, .dc-quote-stack")) continue;
            const phrase = n.data.trim().split("\n")[0].trim();
            if (phrase.length < 4) continue;
            const i = n.data.indexOf(phrase);
            if (i < 0) continue;
            const r = document.createRange();
            r.setStart(n, i);
            r.setEnd(n, i + phrase.length);
            const rect = r.getBoundingClientRect();
            if (rect.width === 0 || rect.height === 0) continue;
            const contentTop = rect.top - sb.top + s.scrollTop;
            const contentBottom = rect.bottom - sb.top + s.scrollTop;
            const wantTop = Math.min(maxTop, Math.max(0, Math.round(contentTop - 120)));
            const rest = s.scrollHeight - wantTop - s.clientHeight;
            if (rest < minRest) continue;
            if (contentTop < wantTop + 20 || contentBottom > wantTop + s.clientHeight - 100) continue;
            picked = { id: msg.getAttribute("data-message-id") || "", phrase, wantTop };
            break;
          }
          if (picked) break;
        }
        if (picked) s.scrollTop = picked.wantTop;
        return picked;
      });
      assert(target && target.id && target.phrase, `no earlier assistant message available above chat end: ${JSON.stringify(target)}`);

      await mp.waitForFunction(() => {
        const end = document.querySelector("dc-assistant [data-chat-end]");
        if (!end || end.hidden) return false;
        const r = end.getBoundingClientRect();
        return r.width > 0 && r.height > 0 && getComputedStyle(end).display !== "none" && getComputedStyle(end).visibility !== "hidden";
      }, null, { timeout: 5000 });
      await sleep(150);

      const tapAt = await mp.evaluate(({ id, phrase }) => {
        const s = document.querySelector("dc-assistant [data-assistant-scroll]");
        const sb = s.getBoundingClientRect();
        const msg = document.querySelector(`[data-message-id="${CSS.escape(id)}"]`);
        const textRoot = msg?.querySelector("[data-assistant-text]");
        if (!textRoot) return null;
        const walk = document.createTreeWalker(textRoot, NodeFilter.SHOW_TEXT);
        for (let n = walk.nextNode(); n; n = walk.nextNode()) {
          if (n.parentElement?.closest("a, button, .dc-quote-stack")) continue;
          const i = n.data.indexOf(phrase);
          if (i < 0) continue;
          const r = document.createRange();
          r.setStart(n, i);
          r.setEnd(n, i + phrase.length);
          const rect = r.getBoundingClientRect();
          if (rect.top >= sb.top + 10 && rect.bottom <= sb.bottom - 60) {
            return { x: rect.left + Math.min(16, rect.width / 2), y: rect.top + rect.height / 2 };
          }
        }
        return null;
      }, target);
      assert(tapAt, `target earlier message ${target.id} did not stay visible inside phone scroller`);

      await mp.touchscreen.tap(tapAt.x, tapAt.y);
      const picked = await pickInScope(mp, target.phrase, target.phrase, { msgId: target.id, scroll: false });
      const wantText = target.phrase.replace(/[\s\u00a0]+/g, " ").trim();
      assert(picked.includes(target.phrase), `phone selection read ${JSON.stringify(picked)}`);
      await mp.waitForFunction((sel) => {
        const pop = document.querySelector(sel);
        return Boolean(pop && !pop.hidden && getComputedStyle(pop).display !== "none" && pop.getBoundingClientRect().height > 0);
      }, POP, { timeout: 5000 });

      const geo = await mp.evaluate(({ popSel, prevSel }) => {
        const pop = document.querySelector(popSel);
        const prev = document.querySelector(prevSel);
        const end = document.querySelector("dc-assistant [data-chat-end]");
        const foot = document.querySelector("dc-assistant [data-assistant-footer]");
        const pr = pop.getBoundingClientRect();
        const sr = getSelection().getRangeAt(0).getBoundingClientRect();
        const fr = foot.getBoundingClientRect();
        const er = end ? end.getBoundingClientRect() : null;
        const endShown = Boolean(end && !end.hidden && er.width > 0 && er.height > 0 && getComputedStyle(end).display !== "none" && getComputedStyle(end).visibility !== "hidden");
        return {
          shown: !pop.hidden && getComputedStyle(pop).display !== "none" && pr.height > 0,
          pop: { left: pr.left, right: pr.right, top: pr.top, bottom: pr.bottom, height: pr.height },
          sel: { top: sr.top, bottom: sr.bottom },
          footTop: fr.top,
          endShown,
          end: er ? { left: er.left, right: er.right, top: er.top, bottom: er.bottom } : null,
          preview: prev && !prev.hidden ? prev.textContent.trim() : "",
          overflow: document.documentElement.scrollWidth > window.innerWidth + 1,
        };
      }, { popSel: POP, prevSel: PREVIEW });
      assert(geo.shown && geo.pop.height >= 44 && geo.preview.includes(wantText), `phone pill geometry: ${JSON.stringify(geo)}`);
      assert(geo.pop.bottom <= geo.footTop + 1, `phone pill below composer: ${JSON.stringify(geo)}`);
      assert(geo.pop.top > geo.sel.bottom || geo.pop.bottom < geo.sel.top, `phone pill overlaps selection: ${JSON.stringify(geo)}`);
      assert(geo.endShown, `chat end button was hidden during phone pill check: ${JSON.stringify(geo)}`);
      const clearOfEnd = geo.pop.right < geo.end.left || geo.pop.left > geo.end.right || geo.pop.bottom < geo.end.top || geo.pop.top > geo.end.bottom;
      assert(clearOfEnd, `phone pill overlaps chat end button: ${JSON.stringify(geo)}`);
      assert(!geo.overflow, "phone page overflowed horizontally with pill open");

      const qBtn = await mp.locator(QUOTE).boundingBox();
      await mp.touchscreen.tap(qBtn.x + qBtn.width / 2, qBtn.y + qBtn.height / 2);
      await sleep(250);
      const trayCheck = await mp.evaluate(() => {
        const btns = [...document.querySelectorAll("dc-assistant .dc-quote-tray-btn")].filter((el) => !el.hidden && el.getBoundingClientRect().width > 0);
        return {
          cards: document.querySelectorAll("dc-assistant [data-quote-tray-card]").length,
          maxBtn: btns.reduce((acc, el) => {
            const r = el.getBoundingClientRect();
            return { w: Math.max(acc.w, r.width), h: Math.max(acc.h, r.height) };
          }, { w: 0, h: 0 }),
          overflow: document.documentElement.scrollWidth > window.innerWidth + 1,
        };
      });
      assert(trayCheck.cards === 1 && trayCheck.maxBtn.w <= 28 && trayCheck.maxBtn.h <= 28 && !trayCheck.overflow, `phone tray layout: ${JSON.stringify(trayCheck)}`);

      const fold = mp.locator('[data-assistant-log] [data-role="user"]').last().locator("dc-head-fold");
      await fold.scrollIntoViewIfNeeded();
      await fold.tap();
      const quoteItem = mp.locator(".dc-context-menu .dropdown-item", { hasText: /^Quote$/ }).first();
      await quoteItem.waitFor({ state: "visible", timeout: 4000 });
      await quoteItem.tap();
      await sleep(250);
      assert((await readTray(mp)).length === 2, "phone head fold Quote did not queue whole message");

      await mp.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-comment]").tap();
      await mp.locator("dc-assistant [data-quote-tray-card]").first().locator("[data-quote-tray-reply-input]").fill("Phone paired reply");
      const beforePhone = await snapshotTurn(mp);
      await mp.fill(BOX, "MAGIC phone send");
      const sendBtn = await mp.locator("dc-assistant [data-assistant-send]").boundingBox();
      await mp.touchscreen.tap(sendBtn.x + sendBtn.width / 2, sendBtn.y + sendBtn.height / 2);
      await waitTurnSettled(mp, beforePhone);

      const phoneBubble = await readEntries(mp, '[data-assistant-log] [data-role="user"]');
      assert(phoneBubble.entries.length === 2 && phoneBubble.entries[0].reply === "Phone paired reply", `phone sent bubble: ${JSON.stringify(phoneBubble)}`);
      assert(await mp.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "phone overflowed after send");

      const jumpCard = mp.locator('[data-assistant-log] [data-role="user"]').last().locator("[data-quote-card]").first();
      const targetId = await jumpCard.getAttribute("data-quote-id");
      assert(targetId === target.id, `phone quote card id ${targetId} did not match quoted message ${target.id}`);
      await jumpCard.tap();
      await verifySpotlight(mp, targetId, wantText);
      return "phone pill, chat end clearance, compact tray, head fold Quote and spotlight verified";
    } finally {
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    }
  });

  await run("editor assistant tab supports selection popover, whole message Quote, paired send, jump spotlight and keeps Q out of code tabs", async () => {
    await page.goto(`${BASE}/projects/${fx.project}/editor`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    await page.waitForSelector('.editor-file[data-path="notes.txt"]', { timeout: 15000 });
    await page.click('.editor-file[data-path="notes.txt"]');
    await page.waitForSelector(".cm-content", { timeout: 10000 });

    await page.keyboard.press("Control+i");
    await page.waitForSelector(`[data-editor-sheet]:not([hidden]) [data-asst-pick="${fx.id}"]`, { timeout: 10000 });
    await L.openPicked(page, `[data-asst-pick="${fx.id}"]`);
    const hostSel = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
    await page.waitForSelector(`${hostSel}[ready]`, { timeout: 15000 });
    await sleep(300);

    await page.evaluate(() => document.activeElement?.blur());
    const tabPick = await pickInScope(page, "Normal line", "Normal line", { scope: hostSel, role: "assistant" });
    assert(tabPick.includes("Normal line"), `editor tab selection read ${JSON.stringify(tabPick)}`);
    await sleep(200);
    assert((await visibleBox(page, `${hostSel} [data-assistant-quote-pop]`)).shown, "editor tab selection popover did not appear");
    await page.click(`${hostSel} [data-assistant-quote]`);
    await page.locator(`${hostSel} [data-assistant-log] [data-role="user"]`).last().locator("[data-assistant-quote-msg]").click();
    const tabTray = await readTray(page, hostSel);
    assert(tabTray.length === 2, `editor tab tray count: ${JSON.stringify(tabTray)}`);

    await page.locator(`${hostSel} [data-quote-tray-card]`).first().locator("[data-quote-tray-comment]").click();
    await page.locator(`${hostSel} [data-quote-tray-card]`).first().locator("[data-quote-tray-reply-input]").fill("Editor tab paired reply");
    const beforeTab = await snapshotTurn(page, hostSel);
    await page.fill(`${hostSel} [data-assistant-input]`, "MAGIC editor tab send");
    await page.click(`${hostSel} [data-assistant-send]`);
    await waitTurnSettled(page, beforeTab, hostSel);

    const tabBubble = await readEntries(page, `${hostSel} [data-assistant-log] [data-role="user"]`);
    assert(tabBubble.entries.length === 2 && tabBubble.entries[0].reply === "Editor tab paired reply", `editor tab bubble: ${JSON.stringify(tabBubble)}`);
    const tabCard = page.locator(`${hostSel} [data-assistant-log] [data-role="user"]`).last().locator("[data-quote-card]").first();
    const tabTargetId = await tabCard.getAttribute("data-quote-id");
    await tabCard.click();
    await verifySpotlight(page, tabTargetId, "Normal line", `${hostSel} [data-assistant-scroll]`);

    await page.click('.editor-tab[data-path="notes.txt"]');
    await page.waitForSelector(".cm-content", { state: "visible", timeout: 8000 });
    await page.click(".cm-content");
    await page.keyboard.type("hello");
    await page.keyboard.press("q");
    await sleep(150);
    const codeText = await page.textContent(".cm-content");
    assert(codeText.includes("helloq"), `Q in code editor tab did not type into CodeMirror: ${JSON.stringify(codeText)}`);
    assert(!(await visibleBox(page, `${hostSel} [data-assistant-quote-pop]`)).shown, "Q in code tab opened quote popover");
    assert((await readTray(page, hostSel)).length === 0, "Q in code tab added a quote to assistant tray");
    return "editor assistant tab parity and code tab Q isolation verified";
  });

  await run("guest share link renders structured quote cards read only across desktop and 390px phone with paginated spotlight and refuses POSTs", async () => {
    const shareName = `quotes-ux-${TAG}`;
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    const made = await postAs(page, "/settings/sharing/new", [["amount", "1"], ["unit", "hours"], ["name", shareName], ["assistant", fx.id]]);
    const link = (made.text.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1];
    assert(made.ok && link, `failed creating assistant share link: ${made.status}`);
    const listHtml = await page.evaluate(async () => (await fetch("/settings/sharing")).text());
    for (const match of listHtml.matchAll(/data-share-row="([^"]+)"[\s\S]*?(?=data-share-row="|$)/g)) {
      if (match[0].includes(shareName)) {
        fx.linkId = match[1];
        break;
      }
    }
    assert(fx.linkId, "could not locate created share link id for cleanup");

    const guestFx = { requests: [] };
    const guest = await guestPage(browser, bag, guestFx, ORIGIN);
    const phoneGuest = await guestPage(browser, bag, guestFx, ORIGIN, { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
    try {
      const gp = guest.page;
      await gp.goto(`${link}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector("dc-share-chat [data-share-log]", { state: "attached", timeout: 15000 });
      await sleep(400);

      const guestRead = await gp.evaluate(() => {
        const cards = [...document.querySelectorAll("[data-share-log] [data-quote-card]")];
        const replies = [...document.querySelectorAll("[data-share-log] [data-quote-reply]")];
        const controls = document.querySelectorAll("[data-assistant-quote], [data-assistant-quote-msg], [data-assistant-quotes], [data-assistant-quote-pop]").length;
        return {
          cards: cards.length,
          tones: [...new Set(cards.map((c) => c.getAttribute("data-quote-tone")))],
          replies: replies.map((r) => r.textContent.trim()),
          controls,
        };
      });
      assert(guestRead.cards >= 4 && guestRead.tones.includes("user") && guestRead.tones.includes("assistant"), `guest quote cards: ${JSON.stringify(guestRead)}`);
      assert(guestRead.replies.includes("Back to early message") && guestRead.replies.includes("Editor tab paired reply"), `guest paired replies: ${JSON.stringify(guestRead.replies)}`);
      assert(guestRead.controls === 0, `guest exposed ${guestRead.controls} owner quote controls`);

      const guestAnchorBubble = gp.locator('[data-share-log] [data-role="user"]').filter({ hasText: "overflow and paginated anchor check" }).first();
      const guestLongToggle = guestAnchorBubble.locator("[data-quote-card]").nth(1).locator("[data-quote-toggle]");
      const guestShortToggle = guestAnchorBubble.locator("[data-quote-card]").first().locator("[data-quote-toggle]");
      assert(!(await guestShortToggle.isVisible()) && (await guestLongToggle.isVisible()) && (await guestLongToggle.textContent()).trim() === "Show more", "guest overflow toggle mismatch");
      await guestLongToggle.click();
      assert((await guestLongToggle.textContent()).trim() === "Show less", "guest Show more did not toggle to Show less");

      await gp.evaluate(() => {
        const s = document.querySelector("dc-share-chat [data-share-scroll]");
        s.scrollTop = s.scrollHeight;
      });
      await sleep(200);
      for (const width of [1280, 1360]) {
        await gp.setViewportSize({ width, height: 900 });
        await sleep(300);
        const follow = await readFollowState(gp, "dc-share-chat [data-share-scroll]", "dc-share-chat [data-chat-end]");
        assert(follow.gap <= 1.5 && !follow.endShown, `guest ChatFollow unpinned at width ${width}: ${JSON.stringify(follow)}`);
      }
      await gp.setViewportSize({ width: 390, height: 900 });
      await sleep(350);
      const guestMedToggle = guestAnchorBubble.locator("[data-quote-card]").nth(2).locator("[data-quote-toggle]");
      assert(await guestMedToggle.isVisible(), "guest medium quote did not overflow at 390px");
      await guestMedToggle.click();
      await gp.evaluate(() => {
        const s = document.querySelector("dc-share-chat [data-share-scroll]");
        s.scrollTop = s.scrollHeight;
      });
      await sleep(250);
      await gp.setViewportSize({ width: 1360, height: 900 });
      await sleep(400);
      const guestFollow = await readFollowState(gp, "dc-share-chat [data-share-scroll]", "dc-share-chat [data-chat-end]");
      assert(!(await guestMedToggle.isVisible()) && guestFollow.gap <= 1.5 && !guestFollow.endShown, `guest auto collapse failed: ${JSON.stringify(guestFollow)}`);

      await gp.reload({ waitUntil: "domcontentloaded" });
      await gp.waitForSelector("dc-share-chat [data-share-log]", { state: "attached", timeout: 15000 });
      await sleep(300);
      assert(await gp.evaluate((id) => !document.querySelector(`[data-message-id="${CSS.escape(id)}"]`), fx.earlyAnswerId), "guest already had early message in DOM");
      await gp.locator('[data-share-log] [data-role="user"]').filter({ hasText: "overflow and paginated anchor check" }).first().locator("[data-quote-card]").first().click();
      await verifySpotlight(gp, fx.earlyAnswerId, "distinct early target phrase", "dc-share-chat [data-share-scroll]");

      const mp = phoneGuest.page;
      await mp.goto(`${link}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
      await mp.waitForSelector("dc-share-chat [data-share-log] [data-quote-card]", { timeout: 15000 });
      await sleep(300);
      const phoneGuestRead = await mp.evaluate(() => ({
        cards: document.querySelectorAll("[data-share-log] [data-quote-card]").length,
        replies: document.querySelectorAll("[data-share-log] [data-quote-reply]").length,
        controls: document.querySelectorAll("[data-assistant-quote], [data-assistant-quote-msg], [data-assistant-quotes], [data-assistant-quote-pop]").length,
        overflow: document.documentElement.scrollWidth > window.innerWidth + 1,
      }));
      assert(phoneGuestRead.cards >= 4 && phoneGuestRead.replies >= 2 && phoneGuestRead.controls === 0 && !phoneGuestRead.overflow, `phone guest parity: ${JSON.stringify(phoneGuestRead)}`);

      const guestCsrf = await gp.evaluate(() => document.querySelector('meta[name="csrf-token"]')?.content || "");
      const headers = { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": guestCsrf, Accept: "application/json" };
      const beforeCount = await page.evaluate(async (id) => (await (await fetch(`/assistants/instances/${id}?entries=200`, { headers: { Accept: "application/json" } })).json()).messages.length, fx.id);
      const rMsg = await fetchRaw(`${link}/assistants/${fx.id}`, { method: "POST", body: "form=message&message=guest-forged", headers });
      const rDraft = await fetchRaw(`${link}/assistants/${fx.id}/draft`, { method: "POST", body: "form=draft&message=guest-draft", headers });
      assert(rMsg.status >= 400 && rMsg.status < 500, `guest message POST answered ${rMsg.status}`);
      assert(rDraft.status >= 400 && rDraft.status < 500, `guest draft POST answered ${rDraft.status}`);
      const afterCount = await page.evaluate(async (id) => (await (await fetch(`/assistants/instances/${id}?entries=200`, { headers: { Accept: "application/json" } })).json()).messages.length, fx.id);
      const draftAfter = await page.evaluate(async (id) => (await fetch(`/assistants/${id}/draft`, { headers: { Accept: "application/json" } })).json(), fx.id);
      assert(afterCount === beforeCount && !(draftAfter.text || "").includes("guest-draft"), "guest POST mutated assistant state");
      return "guest desktop and phone quote parity, paginated spotlight and POST refusal verified";
    } finally {
      await guest.ctx.close().catch(() => {});
      await phoneGuest.ctx.close().catch(() => {});
    }
  });
}

module.exports = { surfaceChecks };
