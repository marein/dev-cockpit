const L = require("./lib");
const { assert, BASE, sleep } = L;

// The fold of a message's head in a narrow thread (`chat_head_tools` in
// chat_message.gohtml, `dc-head-fold`, chat-head.css): where the thread is
// narrower than 30rem the head holds only the dots, a copy of the "..." of an
// Assistants row, and they open the cockpit's row menu (@dc/contextmenu) with
// Pin or Unpin, Quote and Speak by name. An orange dot on them marks a pinned
// message. Speak keeps the menu open, its row shows the loading and then
// Stop, a tap on Stop ends it and the row reads Speak again; a tap
// outside, Escape and the dots close the menu. Who, when and the model stay
// whole. The thread's width decides:
// a window drawn narrow and wide again and a wide aside folded away switch
// live, the head keeps its height and a thread at its end stays there. A wide
// thread keeps the head of step 2. The phone folds in portrait and not in
// landscape, the editor's assistant tab folds with its own width, and a
// guest's head, which holds no control, has no fold. The speaker of a wide
// head names itself Stop in its title and aria label while it plays and Speak
// otherwise.
//
// Chromium, the desktop of lib (1360x900) and a phone (390x844, touch).
// SHOTS_DIR, when set and mounted, takes screenshots.
//
// Instance: the assistant shape of the README (tests/e2e/fakes ahead of the
// real CLIs on PATH, a scratch HOME). The run makes one assistant, one
// project and one link and deletes them.

const TAG = Date.now().toString(36).slice(-5);
const PROJECT = `zzfold-${TAG}`;
const PHONE = { ignoreHTTPSErrors: true, hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };

// wav is seconds of silence the runner answers Speak with, so no speech
// engine starts.
function wav(seconds) {
  const rate = 8000;
  const n = rate * seconds;
  const b = Buffer.alloc(44 + n * 2);
  b.write("RIFF", 0);
  b.writeUInt32LE(36 + n * 2, 4);
  b.write("WAVEfmt ", 8);
  b.writeUInt32LE(16, 16);
  b.writeUInt16LE(1, 20);
  b.writeUInt16LE(1, 22);
  b.writeUInt32LE(rate, 24);
  b.writeUInt32LE(rate * 2, 28);
  b.writeUInt16LE(2, 32);
  b.writeUInt16LE(16, 34);
  b.write("data", 36);
  b.writeUInt32LE(n * 2, 40);
  return b;
}

async function postAs(page, url, body) {
  const res = await page.evaluate(async ({ url, body }) => {
    const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
    const r = await fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
    return { ok: r.ok, status: r.status, text: await r.text() };
  }, { url, body });
  assert(res.ok, `POST ${url} answered ${res.status}: ${res.text.slice(0, 200)}`);
  return res.text;
}

async function openThread(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-assistant[ready], dc-share-chat [data-share-log]", { timeout: 15000 });
  await sleep(700);
}

async function shot(page, name) {
  if (process.env.SHOTS_DIR) await page.screenshot({ path: `${process.env.SHOTS_DIR}/pm-s2-build-fold-${name}.png` });
}

// head reads the head of a message in scope as the reader sees it: whether
// the dots, the pin, Speak and the head's mark show, its height, the
// thread's width, whether who, when or the model are cut, whether every one
// of them and every button stands inside the head (a button's touch target
// reaches past its box on purpose) and whether the thread stands at its end.
function head(page, id, scope = "body") {
  return page.evaluate(({ id, scope }) => {
    const bubble = document.querySelector(`${scope} [data-message-id="${id}"]`);
    const line = bubble.querySelector(":scope > div");
    const scroller = bubble.closest("[data-assistant-scroll], [data-share-scroll]");
    const shown = (el) => !!el && el.checkVisibility({ visibilityProperty: true }) && el.getBoundingClientRect().width > 0;
    const cut = (el) => !!el && el.scrollWidth > el.clientWidth + 1;
    return {
      width: Math.round(scroller.clientWidth),
      dots: shown(line.querySelector("dc-head-fold")),
      quote: shown(line.querySelector("[data-assistant-quote-msg]")),
      pin: shown(line.querySelector("[data-assistant-pin]")),
      speak: shown(line.querySelector("[data-assistant-speak]")),
      mark: shown(line.querySelector("dc-head-fold [data-pin-on]")),
      height: Math.round(line.getBoundingClientRect().height),
      cut: [line.querySelector("span.fw-medium"), line.querySelector("dc-time"), line.querySelector("[data-assistant-model]")].some(cut),
      inside: [...line.querySelectorAll("span.fw-medium, dc-time, [data-assistant-model], .btn")].filter(shown).every((el) => el.getBoundingClientRect().right <= line.getBoundingClientRect().right + 0.5),
      end: scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 2,
    };
  }, { id, scope });
}

async function waitFolded(page, id, folded, scope = "body") {
  await page.waitForFunction(({ id, folded, scope }) => {
    const toggle = document.querySelector(`${scope} [data-message-id="${id}"] dc-head-fold`);
    return !!toggle && toggle.checkVisibility() === folded;
  }, { id, folded, scope }, { timeout: 5000 }).catch(async (e) => {
    throw new Error(`the head reads ${JSON.stringify(await head(page, id, scope))}, want ${folded ? "folded" : "open"}: ${e.message}`);
  });
}

const fx = {};

L.runFeature("assistant-head-fold", async ({ engine, browser, page, run, bag }) => {
  if (engine !== "chromium") return;
  const thread = () => `${BASE}/assistants/${fx.id}`;

  await run("the owner makes an assistant with an answer", async () => {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    fx.id = JSON.parse(await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).id;
    await openThread(page, thread());
    await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "MODEL" });
    await page.waitForFunction(() => document.querySelector('[data-assistant-log] [data-role="assistant"][data-state="complete"] [data-assistant-speak]'), null, { timeout: 30000 });
    await openThread(page, thread());
    fx.user = await page.evaluate(() => [...document.querySelectorAll('[data-assistant-log] [data-role="user"]')].at(-1).dataset.messageId);
    fx.answer = await page.evaluate(() => [...document.querySelectorAll('[data-assistant-log] [data-role="assistant"]')].at(-1).dataset.messageId);
    assert(fx.user && fx.answer, "no user message or answer");
  });
  if (!fx.answer) return;

  try {
    await run("desktop: a wide thread keeps Quote, Pin and Speak in the head, no dots, and Quote works", async () => {
      const seen = await head(page, fx.answer);
      const user = await head(page, fx.user);
      assert(!seen.dots && seen.quote && seen.pin && seen.speak && !seen.mark && !seen.cut && seen.inside, `the wide answer head reads ${JSON.stringify(seen)}`);
      assert(!user.dots && user.quote && user.pin && !user.speak && !user.mark && !user.cut && user.inside, `the wide user head reads ${JSON.stringify(user)}`);
      fx.height = seen.height;
      fx.userHeight = user.height;
      await page.locator(`[data-message-id="${fx.user}"] [data-assistant-quote-msg]`).click();
      const quoted = await page.evaluate(() => {
        const input = document.querySelector("dc-assistant [data-assistant-input]");
        const card = document.querySelector("dc-assistant [data-quote-tray-card]");
        return {
          id: card?.getAttribute("data-quote-id") || "",
          text: card?.querySelector("[data-quote-tray-body]")?.textContent || "",
          value: input.value,
          focused: document.activeElement === input,
        };
      });
      assert(quoted.id === fx.user && quoted.text === "MODEL" && quoted.value === "" && quoted.focused, `wide Quote produced ${JSON.stringify(quoted)}`);
      await page.locator("dc-assistant [data-quote-tray-remove]").click();
      await page.waitForFunction(() => !document.querySelector("dc-assistant [data-quote-tray-card]"), null, { timeout: 5000 });
      await page.evaluate(() => document.activeElement?.blur());
      return `${seen.width}px wide`;
    });

    await run("desktop: the wide speaker's title and aria label read Speak while it loads, Stop while it plays and Speak after", async () => {
      const read = () => page.evaluate((id) => {
        const button = document.querySelector(`[data-message-id="${id}"] [data-assistant-speak]`);
        return `${button.title}|${button.getAttribute("aria-label")}|${button.querySelector("i").className}`;
      }, fx.answer);
      const until = (icon) => page.waitForFunction(({ id, icon }) => document.querySelector(`[data-message-id="${id}"] [data-assistant-speak] i`).className === icon, { id: fx.answer, icon }, { timeout: 8000 });
      await page.route("**/messages/*/audio", async (route) => {
        await sleep(900);
        await route.fulfill({ status: 200, contentType: "audio/wav", body: wav(4) });
      });
      try {
        const idle = await read();
        await page.locator(`[data-message-id="${fx.answer}"] [data-assistant-speak]`).click();
        await until("ti ti-volume dc-icon-spinner");
        const loading = await read();
        await until("ti ti-player-stop");
        const playing = await read();
        await page.locator(`[data-message-id="${fx.answer}"] [data-assistant-speak]`).click();
        await until("ti ti-volume");
        const after = await read();
        const want = ["Speak|Speak|ti ti-volume", "Speak|Speak|ti ti-volume dc-icon-spinner", "Stop|Stop|ti ti-player-stop", "Speak|Speak|ti ti-volume"];
        assert(JSON.stringify([idle, loading, playing, after]) === JSON.stringify(want), `the speaker reads ${JSON.stringify([idle, loading, playing, after])}`);
      } finally {
        await page.unroute("**/messages/*/audio");
      }
    });

    await run("desktop: a window drawn narrow folds them live and wide again unfolds them, the head keeps its height and the thread its end", async () => {
      await page.evaluate(() => { window.__stayed = true; });
      await page.setViewportSize({ width: 460, height: 900 });
      await waitFolded(page, fx.answer, true);
      await waitFolded(page, fx.user, true);
      const narrow = await head(page, fx.answer);
      const userNarrow = await head(page, fx.user);
      await shot(page, "narrow");
      await page.setViewportSize({ width: 1360, height: 900 });
      await waitFolded(page, fx.answer, false);
      await waitFolded(page, fx.user, false);
      const wide = await head(page, fx.answer);
      const userWide = await head(page, fx.user);
      assert(narrow.dots && !narrow.quote && !narrow.pin && !narrow.speak && !narrow.cut && narrow.inside && narrow.height === fx.height && narrow.end, `narrow reads ${JSON.stringify(narrow)}`);
      assert(userNarrow.dots && !userNarrow.quote && !userNarrow.pin && !userNarrow.speak && !userNarrow.cut && userNarrow.inside && userNarrow.height === fx.userHeight, `narrow user reads ${JSON.stringify(userNarrow)}`);
      assert(!wide.dots && wide.quote && wide.pin && wide.speak && wide.height === fx.height && wide.end, `wide again reads ${JSON.stringify(wide)}`);
      assert(!userWide.dots && userWide.quote && userWide.pin && !userWide.speak && userWide.height === fx.userHeight, `wide user again reads ${JSON.stringify(userWide)}`);
      assert(await page.evaluate(() => window.__stayed === true), "the page loaded again");
      return `${narrow.width}px and ${wide.width}px`;
    });

    await run("desktop: a wide aside folds them, folding the aside away unfolds them live", async () => {
      await page.evaluate(() => document.querySelector(".dc-app").style.setProperty("--dc-aside-w", "760px"));
      await waitFolded(page, fx.answer, true);
      const beside = await head(page, fx.answer);
      await page.locator("[data-fold-aside]").click();
      await waitFolded(page, fx.answer, false);
      await page.locator("[data-fold-aside]").click();
      await waitFolded(page, fx.answer, true);
      await page.evaluate(() => document.querySelector(".dc-app").style.removeProperty("--dc-aside-w"));
      await waitFolded(page, fx.answer, false);
      return `${beside.width}px beside the aside`;
    });

    await run("phone: the dots alone in the head open the row menu, Pin pins and the dot marks it, Speak keeps the menu open with its loading and Stop, a tap outside, Escape and the dots close it, landscape unfolds", async () => {
      const ctx = await browser.newContext(PHONE);
      try {
        const phone = await ctx.newPage();
        L.wirePage(phone, bag);
        await L.login(phone);
        await phone.route("**/messages/*/audio", async (route) => {
          await sleep(900);
          await route.fulfill({ status: 200, contentType: "audio/wav", body: wav(4) });
        });
        await openThread(phone, thread());
        const dots = phone.locator(`[data-message-id="${fx.answer}"] dc-head-fold`);
        const menu = () => phone.evaluate(() => {
          const node = document.querySelector(".dc-context-menu");
          return node ? [...node.querySelectorAll(".dropdown-item")].map((row) => `${row.textContent.trim()}|${row.querySelector("i").className}`) : null;
        });
        const before = await head(phone, fx.answer);
        const userBefore = await head(phone, fx.user);
        assert(before.dots && !before.quote && !before.pin && !before.speak && !before.mark && !before.cut && before.inside, `the phone's head reads ${JSON.stringify(before)}`);
        assert(userBefore.dots && !userBefore.quote && !userBefore.pin && !userBefore.speak && !userBefore.mark && !userBefore.cut && userBefore.inside, `the phone's user head reads ${JSON.stringify(userBefore)}`);
        await dots.tap();
        await phone.waitForSelector(".dc-context-menu", { timeout: 5000 });
        const items = await menu();
        assert(items.length === 3 && items[0].startsWith("Pin|") && items[1].startsWith("Quote|") && items[2].startsWith("Speak|"), `the menu reads ${JSON.stringify(items)}`);
        await shot(phone, "phone-menu");
        await phone.locator(".dc-context-menu .dropdown-item", { hasText: "Pin" }).tap();
        await phone.waitForFunction((id) => document.querySelector(`[data-message-id="${id}"]`).hasAttribute("data-pinned"), fx.answer, { timeout: 8000 });
        await sleep(300);
        const pinned = await head(phone, fx.answer);
        assert(pinned.mark && pinned.dots && !pinned.quote && !pinned.pin && !pinned.speak && !pinned.cut && pinned.inside && pinned.height === before.height && !(await menu()), `the pinned head reads ${JSON.stringify(pinned)}`);
        await shot(phone, "phone-pinned");
        await dots.tap();
        await phone.waitForSelector(".dc-context-menu", { timeout: 5000 });
        assert((await menu())[0].startsWith("Unpin|"), "the menu does not offer Unpin");
        await phone.locator(".dc-context-menu .dropdown-item", { hasText: "Speak" }).tap();
        await phone.waitForFunction(() => /Speak\|.*dc-icon-spinner/.test([...document.querySelectorAll(".dc-context-menu .dropdown-item")].map((r) => `${r.textContent.trim()}|${r.querySelector("i").className}`).join(" ")), null, { timeout: 5000 });
        await shot(phone, "phone-loading");
        await phone.waitForFunction(() => [...document.querySelectorAll(".dc-context-menu .dropdown-item")].some((r) => r.textContent.trim() === "Stop" && r.querySelector("i").classList.contains("ti-player-stop")), null, { timeout: 8000 });
        const playing = await head(phone, fx.answer);
        await shot(phone, "phone-stop");
        await phone.locator(".dc-context-menu .dropdown-item", { hasText: "Stop" }).tap();
        await phone.waitForFunction(() => [...document.querySelectorAll(".dc-context-menu .dropdown-item")].some((r) => r.textContent.trim() === "Speak" && r.querySelector("i").className.includes("ti-volume") && !r.querySelector("i").className.includes("spinner")), null, { timeout: 5000 });
        assert(!playing.speak && playing.height === before.height, `the head while it plays reads ${JSON.stringify(playing)}`);
        await phone.touchscreen.tap(195, 700);
        await phone.waitForFunction(() => !document.querySelector(".dc-context-menu"), null, { timeout: 5000 });
        await dots.tap();
        await phone.waitForSelector(".dc-context-menu", { timeout: 5000 });
        await dots.tap();
        await phone.waitForFunction(() => !document.querySelector(".dc-context-menu"), null, { timeout: 5000 });
        await sleep(400);
        assert(!(await menu()), "a tap on the dots opened the menu again");
        const userDots = phone.locator(`[data-message-id="${fx.user}"] dc-head-fold`);
        await userDots.tap();
        await phone.waitForSelector(".dc-context-menu", { timeout: 5000 });
        const userItems = await menu();
        assert(userItems.length === 2 && userItems[0].startsWith("Pin|") && userItems[1].startsWith("Quote|"), `the user menu reads ${JSON.stringify(userItems)}`);
        await phone.locator(".dc-context-menu .dropdown-item", { hasText: "Quote" }).tap();
        await phone.waitForFunction(() => !document.querySelector(".dc-context-menu"), null, { timeout: 5000 });
        const quoted = await phone.evaluate(() => {
          const input = document.querySelector("dc-assistant [data-assistant-input]");
          const card = document.querySelector("dc-assistant [data-quote-tray-card]");
          return {
            id: card?.getAttribute("data-quote-id") || "",
            text: card?.querySelector("[data-quote-tray-body]")?.textContent || "",
            value: input.value,
            focused: document.activeElement === input,
          };
        });
        assert(quoted.id === fx.user && quoted.text === "MODEL" && quoted.value === "" && quoted.focused, `phone Quote produced ${JSON.stringify(quoted)}`);
        await phone.locator("dc-assistant [data-quote-tray-remove]").tap();
        await phone.waitForFunction(() => !document.querySelector("dc-assistant [data-quote-tray-card]"), null, { timeout: 5000 });
        await phone.evaluate(() => document.activeElement?.blur());
        await phone.setViewportSize({ width: 844, height: 390 });
        await waitFolded(phone, fx.answer, false);
        await waitFolded(phone, fx.user, false);
        const wide = await head(phone, fx.answer);
        const userWide = await head(phone, fx.user);
        assert(wide.quote && wide.pin && wide.speak && !wide.mark && !wide.dots, `landscape reads ${JSON.stringify(wide)}`);
        assert(userWide.quote && userWide.pin && !userWide.speak && !userWide.dots && userWide.height === userBefore.height, `landscape user reads ${JSON.stringify(userWide)}`);
        await shot(phone, "phone-landscape");
      } finally {
        await ctx.close().catch(() => {});
      }
    });

    await run("desktop: Escape closes the row menu of the dots", async () => {
      await page.setViewportSize({ width: 460, height: 900 });
      try {
        await openThread(page, thread());
        await page.locator(`[data-message-id="${fx.answer}"] dc-head-fold`).click();
        await page.waitForSelector(".dc-context-menu", { timeout: 5000 });
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => !document.querySelector(".dc-context-menu"), null, { timeout: 5000 });
      } finally {
        await page.setViewportSize({ width: 1360, height: 900 });
      }
    });

    await run("editor tab: the tab's heads fold with the tab's own width", async () => {
      await L.createProject(page, PROJECT);
      fx.project = true;
      await page.goto(`${BASE}/projects/${PROJECT}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector("[data-editor-group]", { state: "attached", timeout: 20000 });
      await sleep(1500);
      await page.keyboard.press("Control+i");
      await page.waitForFunction((id) => !document.querySelector("[data-editor-sheet]").hidden && !!document.querySelector(`[data-editor-sheet-body] [data-asst-pick="${id}"]`), fx.id, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(page, `[data-asst-pick="${fx.id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${fx.id}"]`;
      await page.waitForSelector(`${host}[ready]`, { timeout: 15000 });
      await sleep(800);
      const wide = await head(page, fx.answer, host);
      await page.setViewportSize({ width: 460, height: 900 });
      await waitFolded(page, fx.answer, true, host);
      const narrow = await head(page, fx.answer, host);
      await page.setViewportSize({ width: 1360, height: 900 });
      await waitFolded(page, fx.answer, false, host);
      assert(!wide.dots && wide.quote && wide.mark === false && narrow.dots && !narrow.quote && narrow.mark && !narrow.cut, `the tab reads ${JSON.stringify({ wide, narrow })}`);
      return `${wide.width}px and ${narrow.width}px`;
    });

    await run("guest: a guest's head holds no control and no dots, the mark stands in it", async () => {
      await openThread(page, thread());
      const made = await postAs(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `fold-${TAG}`, assistant: fx.id });
      const link = new URL((made.match(/value="([^"]*\/share\/[^"]+)"/) || [])[1]);
      const ctx = await browser.newContext(PHONE);
      try {
        const guest = await ctx.newPage();
        L.wirePage(guest, bag);
        await openThread(guest, `${BASE}${link.pathname}/assistants/${fx.id}`);
        const seen = await guest.evaluate(({ answer, user }) => {
          const line = document.querySelector(`[data-share-log] [data-message-id="${answer}"] > div`);
          const userLine = document.querySelector(`[data-share-log] [data-message-id="${user}"] > div`);
          const mark = line.querySelector("[data-pin-on]");
          return {
            dots: !!line.querySelector("dc-head-fold") || !!userLine.querySelector("dc-head-fold"),
            quote: !!document.querySelector("[data-share-log] [data-assistant-quote-msg]"),
            mark: !!mark && mark.checkVisibility(),
            cut: [...line.querySelectorAll("span.fw-medium, dc-time")].some((el) => el.scrollWidth > el.clientWidth + 1),
          };
        }, { answer: fx.answer, user: fx.user });
        assert(!seen.dots && !seen.quote && seen.mark && !seen.cut, `the guest's head reads ${JSON.stringify(seen)}`);
        await shot(guest, "guest");
      } finally {
        await ctx.close().catch(() => {});
      }
    });
  } finally {
    await run("the run deletes its link, project and assistant", async () => {
      await page.goto(`${BASE}/settings/sharing`, { waitUntil: "domcontentloaded" });
      const row = await page.evaluate((a) => document.querySelector(`[data-share-assistant="${a}"]`)?.closest("[data-share-row]")?.dataset.shareRow || "", fx.id);
      if (row) await postAs(page, `/settings/sharing/${row}`, { form: "revoke" });
      if (fx.project) await L.deleteProject(page, PROJECT);
      await postAs(page, `/assistants/${fx.id}`, { form: "delete" });
    });
  }
});
