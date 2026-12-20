// Complete self update coverage. Point BASE_URL at a throwaway started with
// DEV_COCKPIT_UPDATE_API_URL. MODE=available (default) expects a stub advertising
// v999.0.0 whose asset is this tree built with -X main.version=999.0.0 (see the
// README), and drives check -> daily auto modal -> badge -> changelog dialog ->
// version pin (superseded version -> 409 + fresh status) -> real apply through
// the dialog, proven by current flipping to the stub version after the re-exec.
// MODE=uptodate expects a stub returning [] and checks the no-update state plus
// the 409 on apply. MODE=gitlab runs the same checks as available against an
// instance built with -X main.updateFeedFormat=gitlab and a stub speaking the GitLab
// releases JSON, so the whole flow is proven per feed dialect while the page
// side stays identical. The page is parked on about:blank right after the apply
// is on the wire (the handler runs on a background context, the disconnect does
// not cancel it) so the restart gap does not gate the run with console noise.
const { chromium } = require("playwright-core");
const L = require("./lib");
const { assert, sleep } = L;
const MODE = process.env.MODE || "available";

(async () => {
  const browser = await chromium.launch({ args: ["--no-sandbox"] });
  const bag = { consoleErrors: [], pageErrors: [] };
  const { results, run } = L.makeRunner();
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 } });
  const page = await ctx.newPage();
  L.wirePage(page, bag);

  try {
    await L.login(page);
    await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });

    await run("update: check endpoint returns the status shape", async () => {
      const res = await ctx.request.get(`${L.BASE}/update/check?force=1`);
      assert(res.status() === 200, `status ${res.status()}`);
      const j = await res.json();
      for (const k of ["supported", "current", "latest", "available", "writable", "releases"]) assert(k in j, `missing key ${k}`);
      if (MODE === "uptodate") assert(j.available === false, `expected no update, got available=${j.available}`);
      else assert(j.available === true && j.latest, `expected available update, got ${JSON.stringify(j)}`);
      return `available=${j.available} latest=${j.latest} writable=${j.writable}`;
    });

    // The footer link is always present (it is the "Up to date" / "Update to X"
    // indicator); the header .js-update-flag badge is what toggles on availability.
    const footerState = () => page.evaluate(() => ({
      badge: [...document.querySelectorAll(".js-update-flag")].some((f) => !f.classList.contains("d-none")),
      text: (document.querySelector("dc-update-check a[data-update-open]") || {}).textContent || "",
    }));
    const csrf = () => page.evaluate(() => {
      const m = document.querySelector('meta[name="csrf-token"]');
      return m ? m.content : "";
    });

    if (MODE === "uptodate") {
      await run("update: no update -> badge hidden + footer 'Up to date'", async () => {
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        let st = { badge: true, text: "" };
        for (let i = 0; i < 20; i++) { st = await footerState(); if (!st.badge && /up to date/i.test(st.text)) break; await sleep(400); }
        assert(!st.badge, "badge visible with no update");
        assert(/up to date/i.test(st.text), `footer link text: '${st.text}'`);
        const open = await page.evaluate(() => Boolean(document.querySelector(".swal2-container")));
        assert(!open, "unexpected auto modal with no update");
      });

      await run("update: apply with no update -> 409 + status.available=false", async () => {
        const token = await csrf();
        assert(token, "no csrf token");
        const res = await ctx.request.post(`${L.BASE}/update/apply`, {
          headers: { "X-CSRF-Token": token, "Content-Type": "application/json", Accept: "application/json" },
          data: { version: "1.0.0" },
          failOnStatusCode: false,
        });
        assert(res.status() === 409, `expected 409, got ${res.status()}`);
        const j = await res.json();
        assert(j.error, "no error text in 409 body");
        assert(j.status && j.status.available === false, `expected available=false status: ${JSON.stringify(j)}`);
      });

      await run("update: apply with an empty body (released clients) stays supported", async () => {
        const token = await csrf();
        const res = await ctx.request.post(`${L.BASE}/update/apply`, {
          headers: { "X-CSRF-Token": token, Accept: "application/json" },
          failOnStatusCode: false,
        });
        assert(res.status() === 409, `expected 409, got ${res.status()}`);
        const j = await res.json();
        assert(/up to date/i.test(j.error || ""), `unexpected error text: ${j.error}`);
        assert(j.status && j.status.available === false, `expected available=false status: ${JSON.stringify(j)}`);
      });
    } else {
      await run("update: available -> daily modal auto-opens once, not again within a day", async () => {
        await page.evaluate(() => localStorage.removeItem("dc-update"));
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector(".dc-ask-title", { state: "visible", timeout: 10000 });
        const title = await page.textContent(".dc-ask-title");
        assert(/Update to/i.test(title), `auto modal title: ${title}`);
        const st = await page.evaluate(() => JSON.parse(localStorage.getItem("dc-update") || "{}"));
        assert((st.prompted || 0) > 0, "prompted timestamp not saved");
        assert(st.promptedVersion, "promptedVersion not saved");
        await page.click(".swal2-cancel").catch(() => page.keyboard.press("Escape"));
        await sleep(400);
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        await sleep(2500);
        const reopened = await page.evaluate(() => Boolean(document.querySelector(".swal2-container")));
        assert(!reopened, "modal reopened within a day");
        return `title='${title}' promptedVersion=${st.promptedVersion}`;
      });

      await run("update: newer version than last prompted -> modal reopens despite daily gate", async () => {
        await page.evaluate(() => {
          const st = JSON.parse(localStorage.getItem("dc-update") || "{}");
          st.promptedVersion = "998.0.0";
          localStorage.setItem("dc-update", JSON.stringify(st));
        });
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.waitForSelector(".dc-ask-title", { state: "visible", timeout: 10000 });
        const title = await page.textContent(".dc-ask-title");
        assert(/Update to/i.test(title), `modal title: ${title}`);
        const version = await page.evaluate(() => (JSON.parse(localStorage.getItem("dc-update") || "{}").promptedVersion || ""));
        assert(version && version !== "998.0.0", `promptedVersion not advanced: ${version}`);
        await page.click(".swal2-cancel").catch(() => page.keyboard.press("Escape"));
        await sleep(400);
      });

      await run("update: higher version -> badge shown + footer 'Update to' link", async () => {
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        let st = { badge: false, text: "" };
        for (let i = 0; i < 25; i++) { st = await footerState(); if (st.badge && /update to/i.test(st.text)) break; await sleep(400); }
        assert(st.badge, "badge stayed hidden");
        assert(/update to/i.test(st.text), `footer link text: '${st.text}'`);
      });

      await run("update: changelog dialog shows version + notes in their box, links in a new tab + apply button", async () => {
        await page.locator("dc-update-check a[data-update-open]").first().click();
        await page.waitForFunction(
          () => /update to/i.test((document.querySelector(".dc-ask-title") || {}).textContent || ""),
          null,
          { timeout: 8000 },
        );
        const title = await page.textContent(".dc-ask-title");
        assert(/Update to/i.test(title), `dialog title: ${title}`);
        const look = await page.evaluate(() => {
          const box = document.querySelector(".swal2-popup .dc-ask-md");
          return {
            sign: Boolean(document.querySelector(".swal2-popup .dc-ask-icon .ti-arrow-up-circle")),
            notes: box ? box.textContent : "",
            links: box ? [...box.querySelectorAll("a")].map((a) => ({ href: a.getAttribute("href"), target: a.target })) : [],
          };
        });
        assert(look.sign, "the dialog does not wear the update sign");
        assert(/Stub release/i.test(look.notes), `changelog notes missing from their box: ${look.notes.slice(0, 80)}`);
        assert(look.links.every((l) => /^https?:\/\//.test(l.href) && l.target === "_blank"), `a link of the notes stays in the tab or is no web address: ${JSON.stringify(look.links)}`);
        const confirm = await page.textContent(".swal2-confirm");
        assert(/Update & restart|Update/i.test(confirm), `confirm label: ${confirm}`);
        await page.click(".swal2-cancel").catch(() => page.keyboard.press("Escape"));
        await sleep(400);
      });

      await run("update: apply pins the version, superseded request -> 409 + fresh status", async () => {
        const token = await csrf();
        assert(token, "no csrf token");
        const res = await ctx.request.post(`${L.BASE}/update/apply`, {
          headers: { "X-CSRF-Token": token, "Content-Type": "application/json", Accept: "application/json" },
          data: { version: "1.0.0" },
          failOnStatusCode: false,
        });
        assert(res.status() === 409, `expected 409, got ${res.status()}`);
        const j = await res.json();
        assert(j.error, "no error text in 409 body");
        assert(j.status && j.status.available === true && j.status.latest, `no fresh status in 409 body: ${JSON.stringify(j)}`);
        return `error='${j.error}' latest=${j.status.latest}`;
      });

      let applies = 0;
      const countApply = (request) => {
        if (request.method() === "POST" && new URL(request.url()).pathname === "/update/apply") applies++;
      };
      const noApply = () => assert(applies === 0, `unexpected apply requests: ${applies}`);
      const autoPrompt = () => page.evaluate(() => {
        const state = JSON.parse(localStorage.getItem("dc-update"));
        delete state.prompted;
        delete state.promptedVersion;
        localStorage.setItem("dc-update", JSON.stringify(state));
        return document.querySelector("dc-update-check").doCheck(false);
      });
      const waitForUpdate = (p) => p.locator(".swal2-popup .dc-ask-title", { hasText: /Update to/i }).waitFor({ timeout: 8000 });
      const popupFocused = (p) => p.evaluate(() => document.activeElement === document.querySelector(".swal2-popup"));
      const checkDeferred = async (p) => {
        const confirm = p.locator(".swal2-confirm");
        const cancel = p.locator(".swal2-cancel");
        assert((await confirm.boundingBox())?.width > 0 && await confirm.isDisabled(), "confirm must be visible and disabled");
        assert((await cancel.boundingBox())?.width > 0 && await cancel.isEnabled(), "Cancel must be visible and enabled");
        assert(await popupFocused(p), "popup did not take focus");
      };
      const waitEnabled = (p) => p.waitForFunction(() => document.querySelector(".swal2-confirm")?.disabled === false, null, { timeout: 5000 });
      const waitClosed = async (p) => {
        await p.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 });
        noApply();
      };
      const stillOpen = async () => {
        assert(await page.isVisible(".swal2-popup") && /Update to/i.test(await page.textContent(".dc-ask-title")), "update dialog changed");
        noApply();
      };
      const pressEnter = async () => {
        await page.keyboard.press("Enter");
        await sleep(40);
        await stillOpen();
      };
      page.on("request", countApply);

      await run("update: auto prompt defers confirm, keeps focus on popup, blocks Enter, Escape restores focus", async () => {
        const status = await (await ctx.request.get(`${L.BASE}/update/check`)).json();
        await page.evaluate((status) => {
          localStorage.setItem("dc-update", JSON.stringify({ status, promptedVersion: status.latest, prompted: Date.now() }));
        }, status);
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        const filter = page.locator("[data-project-filter]");
        const scratch = await filter.count() ? null : `update${Date.now()}`;
        if (scratch) await L.createProject(page, scratch);
        try {
          await page.waitForSelector("dc-update-check:defined");
          await filter.focus();
          assert(await filter.evaluate((el) => document.activeElement === el), "project filter did not take focus");
          await autoPrompt();
          await waitForUpdate(page);
          await checkDeferred(page);
          const label = await page.locator(".swal2-popup").evaluate((popup) => document.getElementById(popup.getAttribute("aria-labelledby"))?.textContent);
          assert(/Update to/i.test(label), `popup label: ${label}`);
          await pressEnter();
          await page.locator(".swal2-confirm:disabled").evaluate((button) => button.click());
          await sleep(40);
          await stillOpen();
          for (let i = 0; i < 3; i++) {
            await page.keyboard.press("Tab");
            assert(await page.evaluate(() => {
              const button = document.querySelector(".swal2-confirm");
              return button.disabled && document.activeElement !== button && document.querySelector(".swal2-popup").contains(document.activeElement);
            }), `Tab ${i + 1} left the popup or reached confirm`);
          }
          await page.keyboard.press("Escape");
          await waitClosed(page);
          await page.waitForSelector("[data-project-filter]:focus", { timeout: 500 });
        } finally {
          if (scratch) await L.deleteProject(page, scratch);
        }
      });

      await run("update: deferred confirm focuses main button after delay without stealing user focus", async () => {
        await autoPrompt();
        await waitForUpdate(page);
        const openedAt = Date.now();
        await checkDeferred(page);
        await waitEnabled(page);
        const elapsed = Date.now() - openedAt;
        assert(elapsed >= 300 && elapsed < 2500, `confirm enabled after ${elapsed} ms`);
        assert(await page.evaluate(() => document.activeElement === document.querySelector(".swal2-confirm")), "confirm did not take focus after unlock");
        await page.click(".swal2-cancel");
        await waitClosed(page);

        await autoPrompt();
        await waitForUpdate(page);
        await checkDeferred(page);
        let cancelFocused = false;
        for (let i = 0; i < 10; i++) {
          await page.keyboard.press("Tab");
          if (await page.evaluate(() => document.activeElement === document.querySelector(".swal2-cancel"))) {
            cancelFocused = true;
            break;
          }
        }
        assert(cancelFocused, "Tab did not reach Cancel before unlock");
        assert(await page.isDisabled(".swal2-confirm"), "confirm unlocked before Tab reached Cancel");
        await waitEnabled(page);
        assert(await page.evaluate(() => document.activeElement === document.querySelector(".swal2-cancel")), "unlocking confirm stole focus from Cancel");
        await page.click(".swal2-cancel");
        await waitClosed(page);
        return `enabled after ${elapsed} ms`;
      });

      await run("update: manual open and 390px phone viewport defer confirm cleanly", async () => {
        await page.click("dc-update-check a[data-update-open]");
        await waitForUpdate(page);
        await checkDeferred(page);
        await pressEnter();
        assert(await page.isDisabled(".swal2-confirm"), "confirm enabled before Cancel");
        await page.click(".swal2-cancel");
        await waitClosed(page);

        const mobile = await L.newMobile(browser);
        try {
          const mp = await mobile.newPage();
          L.wirePage(mp, bag);
          mp.on("request", countApply);
          await L.login(mp);
          await mp.addInitScript(() => localStorage.removeItem("dc-update"));
          await mp.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
          await waitForUpdate(mp);
          await checkDeferred(mp);
          await mp.locator(".swal2-popup").evaluate((popup) => Promise.all(popup.getAnimations().map((a) => a.finished)));
          const popup = await mp.locator(".swal2-popup").boundingBox();
          const confirm = await mp.locator(".swal2-confirm").boundingBox();
          const cancel = await mp.locator(".swal2-cancel").boundingBox();
          assert(await mp.evaluate(() => document.documentElement.scrollWidth <= 390), "page overflows");
          assert(popup.x >= 0 && popup.x + popup.width <= 390, "popup overflows");
          for (const box of [confirm, cancel]) {
            assert(box.x >= popup.x && box.x + box.width <= popup.x + popup.width &&
              box.y >= popup.y && box.y + box.height <= popup.y + popup.height, "button outside popup");
          }
          assert(cancel.x + cancel.width <= confirm.x || confirm.x + confirm.width <= cancel.x, "buttons overlap");
          await waitEnabled(mp);
          const after = await mp.locator(".swal2-confirm").boundingBox();
          assert(Math.abs(after.width - confirm.width) <= 1, `confirm width changed from ${confirm.width} to ${after.width}`);
          await mp.tap(".swal2-cancel");
          await waitClosed(mp);

          await mp.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
          await mp.tap("dc-ctx-sheet:not([hidden]) [data-cockpit-update]");
          await waitForUpdate(mp);
          await checkDeferred(mp);
          await mp.tap(".swal2-cancel");
          await waitClosed(mp);
          return `confirm width ${confirm.width} then ${after.width} px, ${applies} apply requests`;
        } finally {
          await mobile.close();
        }
      });

      page.off("request", countApply);
      await run("update: apply through the dialog pins the version, swaps, re-execs as the new version", async () => {
        const before = await (await ctx.request.get(`${L.BASE}/update/check?force=1`)).json();
        assert(before.available && before.latest, `no pending update before apply: ${JSON.stringify(before)}`);
        await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
        await page.locator("dc-update-check a[data-update-open]").first().click();
        await page.waitForFunction(
          () => /update to/i.test((document.querySelector(".dc-ask-title") || {}).textContent || ""),
          null,
          { timeout: 8000 },
        );
        await page.waitForSelector(".swal2-confirm:focus", { timeout: 5000 });
        await page.keyboard.press("Enter");
        await page.waitForFunction(
          () => /^updating/i.test((document.querySelector(".dc-ask-title") || {}).textContent || ""),
          null,
          { timeout: 8000 },
        );
        await page.goto("about:blank");
        const deadline = Date.now() + 60000;
        let current = "";
        while (Date.now() < deadline && current !== before.latest) {
          try {
            const r = await ctx.request.get(`${L.BASE}/update/check`, { timeout: 3000 });
            if (r.status() === 200) current = (await r.json()).current;
          } catch {}
          await sleep(1000);
        }
        assert(current === before.latest, `instance did not come back as ${before.latest} (current=${current})`);
        return `re-execed as ${current}`;
      });
    }
  } finally { /* no app resources created */ }

  const anyFail = L.report(`UPDATE-${MODE.toUpperCase()}`, results, bag);
  await ctx.close();
  await browser.close();
  process.exit(anyFail ? 1 : 0);
})();
