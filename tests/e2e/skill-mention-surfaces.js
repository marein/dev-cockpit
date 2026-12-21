const L = require("./lib");
const { assert, BASE, dismissUpdate } = L;

// Helper for skill-mention.js: side by side editor assistant tabs, guest
// share refusal, XSS safety and desktop plus 390px touch layout, themes
// and parity with @.

async function waitPanelSettled(page, panelSel) {
  await page.waitForFunction((sel) => {
    const panel = document.querySelector(sel);
    return !!panel && !panel.hidden && panel.getBoundingClientRect().height > 0
      && panel.getAnimations({ subtree: true }).every((a) => a.playState !== "running");
  }, panelSel, { timeout: 6000 });
}

function measurePopup(page, panelSel, rowSel) {
  return page.evaluate(({ pSel, rSel }) => {
    const panel = document.querySelector(pSel);
    const head = panel.querySelector(".dc-mention-head");
    const list = panel.querySelector(".dc-mention-list");
    const foot = panel.querySelector(".dc-mention-foot");
    const input = document.querySelector("dc-assistant [data-assistant-input]");
    const rows = [...panel.querySelectorAll(rSel)];
    const pStyle = getComputedStyle(panel);
    const rStyle = rows.length ? getComputedStyle(rows[0]) : null;
    const pBox = panel.getBoundingClientRect();
    const iBox = input.getBoundingClientRect();
    return {
      panel: { top: pBox.top, bottom: pBox.bottom, left: pBox.left, right: pBox.right, height: pBox.height },
      input: { top: iBox.top, bottom: iBox.bottom },
      view: { width: window.innerWidth, height: window.innerHeight },
      overflow: document.scrollingElement.scrollWidth - window.innerWidth,
      footDisplay: getComputedStyle(foot).display,
      headHeight: Math.round(head.getBoundingClientRect().height),
      rowHeights: rows.map((row) => row.getBoundingClientRect().height),
      list: { scroll: list.scrollHeight, client: list.clientHeight },
      style: {
        bg: pStyle.backgroundColor,
        borderTop: pStyle.borderTopColor,
        radius: pStyle.borderRadius,
        shadow: pStyle.boxShadow,
        rowPad: rStyle ? `${rStyle.paddingTop} ${rStyle.paddingRight} ${rStyle.paddingBottom} ${rStyle.paddingLeft}` : "",
      },
    };
  }, { pSel: panelSel, rSel: rowSel });
}

module.exports = async function surfaceChecks(ctx) {
  const {
    browser, page, run, bag, ids, TAG, SCRATCH_PROJECT, BOX, XSS_DESC,
    csrf, postForm, openAssistant, waitSkill, resetBox,
  } = ctx;

  await run("side by side editor assistant tabs keep unique DOM IDs and show each tab coder skills", async () => {
    const editorURL = `${BASE}/projects/${SCRATCH_PROJECT}/editor?file=sample.txt`;
    await page.goto(editorURL, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    await page.waitForSelector('.editor-tab.active[data-path="sample.txt"]', { timeout: 20000 });
    await L.editorReady(page);

    const openPickerAndPick = async (assistantID) => {
      const listed = page.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/editor", { timeout: 10000 }).catch(() => null);
      await page.keyboard.press("Control+i");
      await listed;
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]")?.hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), assistantID, { timeout: 10000 });
      await L.openPicked(page, `[data-asst-pick="${assistantID}"]`);
      await page.waitForSelector(`.editor-assistant-box dc-assistant[assistant-id="${assistantID}"][ready]`, { timeout: 15000 });
    };

    await openPickerAndPick(ids.claude);
    const claudeTab = `.editor-tab[data-path="//assistant/${ids.claude}"]`;
    await page.click(claudeTab, { button: "right" });
    await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 5000 });
    await page.evaluate(() => [...document.querySelectorAll(".dc-context-menu .dropdown-item")].find((el) => el.textContent.trim() === "Split right").click());
    await page.waitForFunction(() => document.querySelectorAll("[data-editor-group]").length === 2, null, { timeout: 8000 });

    await page.click('.editor-tab[data-path="sample.txt"]');
    await openPickerAndPick(ids.codex);
    const missing = await L.waitUpgraded(page, ["dc-skill-mention"]);
    assert(!missing.length, "dc-skill-mention did not upgrade in editor tabs");

    const domCheck = await page.evaluate(([claudeID, codexID]) => {
      const seen = new Map();
      const dups = [];
      for (const el of document.querySelectorAll("[id]")) {
        seen.set(el.id, (seen.get(el.id) || 0) + 1);
        if (seen.get(el.id) === 2) dups.push(el.id);
      }
      return {
        dups,
        claudeList: !!document.getElementById(`assistant-${claudeID}-skill-list`),
        codexList: !!document.getElementById(`assistant-${codexID}-skill-list`),
      };
    }, [ids.claude, ids.codex]);
    assert(domCheck.dups.length === 0, `duplicate DOM IDs found: ${JSON.stringify(domCheck.dups)}`);
    assert(domCheck.claudeList && domCheck.codexList, `tab skill list IDs missing: ${JSON.stringify(domCheck)}`);

    const claudeHost = `.editor-assistant-box dc-assistant[assistant-id="${ids.claude}"]`;
    const codexHost = `.editor-assistant-box dc-assistant[assistant-id="${ids.codex}"]`;
    await page.click(`${claudeHost} [data-assistant-input]`);
    await page.keyboard.type("/");
    const claudePopup = await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("deploy"), {}, { rootSel: claudeHost });
    assert(!claudePopup.names.includes("codex-review"), `claude editor tab leaked codex skills: ${JSON.stringify(claudePopup.names)}`);
    await page.keyboard.press("Escape");

    await page.click(`${codexHost} [data-assistant-input]`);
    await page.keyboard.type("/");
    const codexPopup = await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("codex-review"), {}, { rootSel: codexHost });
    assert(!codexPopup.names.includes("deploy"), `codex editor tab leaked claude skills: ${JSON.stringify(codexPopup.names)}`);
    await page.keyboard.press("Escape");
    return "unique DOM IDs and per tab coder skills verified";
  });

  await run("guest share link hides skill mention completely and returns 404 on /skills", async () => {
    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    const created = await page.request.post(`${BASE}/settings/sharing/new`, {
      form: { csrf_token: await csrf(page), amount: "1", unit: "hours", name: `smshare-${TAG}`, assistant: ids.claude },
      headers: { Accept: "text/html" },
    });
    const html = await created.text();
    const match = html.match(/value="([^"]*\/share\/[^"]+)"/);
    assert(created.ok() && match, `creating share link answered ${created.status()}`);
    const shareBase = match[1].replace(/\/$/, "");
    const shareURL = shareBase.startsWith("http") ? shareBase : `${BASE}${shareBase}`;

    await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
    const linkID = await page.evaluate((name) => {
      const row = [...document.querySelectorAll("[data-share-row]")].find((el) => el.textContent.includes(name));
      return row?.dataset.shareRow || "";
    }, `smshare-${TAG}`);

    const guestCtx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 800 } });
    const gp = await guestCtx.newPage();
    L.wirePage(gp, bag);
    try {
      await gp.goto(`${shareURL}/assistants/${ids.claude}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector("dc-share-chat", { timeout: 15000 });
      const leaked = await gp.evaluate(() => ({
        tag: document.querySelectorAll("dc-skill-mention").length,
        panel: document.querySelectorAll("[data-skill-panel]").length,
        attr: document.querySelectorAll("[skills-url]").length,
      }));
      assert(leaked.tag === 0 && leaked.panel === 0 && leaked.attr === 0, `guest page exposed skill mention: ${JSON.stringify(leaked)}`);
      const apiRes = await gp.request.get(`${shareURL}/assistants/${ids.claude}/skills`);
      assert(apiRes.status() === 404, `guest skills route answered ${apiRes.status()}, want 404`);
      return "guest DOM clean and /skills answered 404";
    } finally {
      await guestCtx.close().catch(() => {});
      if (linkID) {
        await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" }).catch(() => {});
        await postForm(page, `/settings/sharing/${linkID}`, { form: "revoke" }).catch(() => {});
      }
    }
  });

  await run("hostile skill description stays escaped text even when <mark> highlights over it", async () => {
    await openAssistant(page, ids.claude);
    await resetBox(page);
    await page.keyboard.type("/img");
    const s = await waitSkill(page, (x) => x.shown && !x.busy && x.names.includes("claude-xss"));
    const safety = await page.evaluate(() => {
      const panel = document.querySelector("[data-skill-panel]");
      const row = panel.querySelector('[data-skill-name="claude-xss"]');
      const desc = row?.querySelector("[data-skill-desc]");
      return {
        xss: window.__skillXSS,
        imgs: panel.querySelectorAll("img").length,
        text: desc?.textContent || "",
        marks: [...(desc?.querySelectorAll("mark") || [])].map((m) => m.textContent),
      };
    });
    assert(safety.xss === undefined && safety.imgs === 0, `XSS executed or img parsed: ${JSON.stringify(safety)}`);
    assert(safety.text === XSS_DESC && safety.marks.join("") === "img", `escaped text or mark wrong: ${JSON.stringify(safety)} / ${JSON.stringify(s.names)}`);
    await page.keyboard.press("Escape");
    return "0 img nodes, literal <img text with <mark> highlight";
  });

  await run("desktop 1280x800 light and dark themes match @ visual styles and stay within viewport", async () => {
    for (const theme of ["light", "dark"]) {
      const ctxDesk = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 800 }, colorScheme: theme });
      await ctxDesk.addInitScript((t) => { try { window.localStorage.setItem("dc-theme", t); } catch {} }, theme);
      const dp = await ctxDesk.newPage();
      L.wirePage(dp, bag);
      try {
        await L.login(dp);
        await openAssistant(dp, ids.claude);
        await resetBox(dp);
        await dp.keyboard.type("/");
        await waitSkill(dp, (x) => x.shown && !x.busy && x.names.length > 0);
        await waitPanelSettled(dp, "[data-skill-panel]");
        const skillLook = await measurePopup(dp, "[data-skill-panel]", '[data-skill-list] [role="option"]');
        assert(skillLook.footDisplay !== "none", `${theme} desktop hid footer hints: ${skillLook.footDisplay}`);
        assert(skillLook.panel.bottom <= skillLook.input.top + 2, `${theme} desktop popup covered input: ${JSON.stringify(skillLook)}`);
        assert(skillLook.panel.top >= 0 && skillLook.panel.left >= 0 && skillLook.panel.right <= skillLook.view.width && skillLook.overflow <= 0,
          `${theme} desktop popup left viewport: ${JSON.stringify(skillLook)}`);

        await resetBox(dp);
        await dp.keyboard.type("@");
        await dp.waitForFunction(() => {
          const panel = document.querySelector("[data-mention-panel]");
          return panel && !panel.hidden && panel.querySelectorAll('[data-mention-list] [role="option"]').length > 0;
        }, null, { timeout: 8000 });
        await waitPanelSettled(dp, "[data-mention-panel]");
        const mentionLook = await measurePopup(dp, "[data-mention-panel]", '[data-mention-list] [role="option"]:not(.editor-palette-member)');
        assert(skillLook.style.bg === mentionLook.style.bg, `${theme} bg mismatch: ${skillLook.style.bg} vs ${mentionLook.style.bg}`);
        assert(skillLook.style.borderTop === mentionLook.style.borderTop, `${theme} border mismatch: ${skillLook.style.borderTop} vs ${mentionLook.style.borderTop}`);
        assert(skillLook.style.radius === mentionLook.style.radius, `${theme} radius mismatch: ${skillLook.style.radius} vs ${mentionLook.style.radius}`);
        assert(skillLook.style.shadow === mentionLook.style.shadow, `${theme} shadow mismatch: ${skillLook.style.shadow} vs ${mentionLook.style.shadow}`);
        assert(Math.abs(skillLook.headHeight - mentionLook.headHeight) <= 1, `${theme} head height mismatch: ${skillLook.headHeight} vs ${mentionLook.headHeight}`);
        assert(skillLook.style.rowPad === mentionLook.style.rowPad, `${theme} row padding mismatch: ${skillLook.style.rowPad} vs ${mentionLook.style.rowPad}`);
      } finally {
        await ctxDesk.close().catch(() => {});
      }
    }
    return "light and dark desktop parity with @ verified";
  });

  await run("390px mobile touch light and dark themes keep focus, 44px rows, hidden hints, and scroll at 390x450", async () => {
    for (const theme of ["light", "dark"]) {
      const ctxMob = await browser.newContext({ ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 }, colorScheme: theme });
      await ctxMob.addInitScript((t) => { try { window.localStorage.setItem("dc-theme", t); } catch {} }, theme);
      const mp = await ctxMob.newPage();
      L.wirePage(mp, bag);
      try {
        await L.login(mp);
        await openAssistant(mp, ids.claude);
        await resetBox(mp);
        await mp.evaluate((sel) => {
          window.__mobBlurs = 0;
          document.querySelector(sel).addEventListener("blur", () => { window.__mobBlurs += 1; });
        }, BOX);

        await mp.tap(BOX);
        await mp.keyboard.type("/");
        await waitSkill(mp, (x) => x.shown && !x.busy && x.names.length > 0);
        await waitPanelSettled(mp, "[data-skill-panel]");
        const tall = await measurePopup(mp, "[data-skill-panel]", '[data-skill-list] [role="option"]');
        assert(tall.footDisplay === "none", `${theme} mobile showed footer hints: ${tall.footDisplay}`);
        assert(Math.min(...tall.rowHeights) >= 43.5, `${theme} mobile row shorter than 44px: ${JSON.stringify(tall.rowHeights)}`);
        assert(tall.panel.bottom <= tall.input.top + 2 && tall.panel.top >= 0 && tall.panel.left >= 0 && tall.panel.right <= tall.view.width && tall.overflow <= 0,
          `${theme} mobile 390x844 geometry off: ${JSON.stringify(tall)}`);

        await mp.tap('[data-skill-list] [role="option"][data-skill-name="deploy"]');
        const picked = await waitSkill(mp, (x) => !x.shown && x.value === "/deploy ");
        assert(picked.focused && (await mp.evaluate(() => window.__mobBlurs)) === 0, `${theme} mobile tap blurred input: ${JSON.stringify(picked)}`);

        await mp.setViewportSize({ width: 390, height: 450 });
        await resetBox(mp);
        await mp.tap(BOX);
        await mp.keyboard.type("/");
        await waitSkill(mp, (x) => x.shown && !x.busy && x.names.length >= 8);
        await waitPanelSettled(mp, "[data-skill-panel]");
        const short = await measurePopup(mp, "[data-skill-panel]", '[data-skill-list] [role="option"]');
        assert(short.panel.bottom <= short.input.top + 2 && short.panel.top >= 0 && short.panel.left >= 0 && short.panel.right <= short.view.width && short.overflow <= 0,
          `${theme} mobile 390x450 geometry off: ${JSON.stringify(short)}`);
        assert(short.list.scroll > short.list.client, `${theme} mobile 390x450 list did not scroll: ${JSON.stringify(short.list)}`);

        await mp.keyboard.press("ArrowUp");
        const inView = await mp.evaluate(() => {
          const list = document.querySelector("[data-skill-list]");
          const active = list.querySelector('[role="option"].active');
          const a = active.getBoundingClientRect();
          const b = list.getBoundingClientRect();
          return a.top >= b.top - 1 && a.bottom <= b.bottom + 1 && list.scrollTop > 0;
        });
        assert(inView, `${theme} mobile 390x450 ArrowUp did not scroll active row into view`);
      } finally {
        await ctxMob.close().catch(() => {});
      }
    }
    return "390x844 and 390x450 light and dark touch verified";
  });
};
