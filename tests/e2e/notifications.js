const fs = require("fs");
const http = require("http");
const path = require("path");
const L = require("./lib");
const { assert, sleep, BASE } = L;
const { hideSetup, showSetup } = require("./setup-page");

// Notification center: custom element dc-notifications (the rail's bell, and
// inline lists in the phone's Cockpit sheet, one shared SSE channel in the
// module; a phone has no bell, its Cockpit tab wears a dot while anything is
// unread). Routes: GET /notifications
// (JSON list), GET /events (SSE unread count + added events),
// POST /notifications/read (id or all). Events are ingested server side from
// coder signals; this test injects fake events into the copilot notification
// inbox (the generic per-coder ingestion seam), which needs the instance's
// notification-inbox dir mounted into the runner:
//   docker run ... -v <state-dir>/notification-inbox:/inbox -e NOTIFY_DIR=/inbox ...
// Without NOTIFY_DIR the injection checks are skipped (soft), the UI checks
// still run. Opening a target's attach page marks its notifications read, so
// the badge assertions navigate around that.

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";

function injectCopilot(targetId, hook) {
  const dir = path.join(NOTIFY_DIR, "copilot");
  fs.mkdirSync(dir, { recursive: true });
  const file = path.join(dir, `${Date.now()}-${Math.random().toString(36).slice(2)}`);
  fs.writeFileSync(`${file}.tmp`, JSON.stringify({ session_id: targetId, hook_event_name: hook }));
  fs.renameSync(`${file}.tmp`, `${file}.json`);
}

function injectCopilotDone(targetId) {
  injectCopilot(targetId, "Stop");
}

L.runFeature("NOTIFICATIONS", async ({ page, run, mobilePage, bag }) => {
  const tag = `ntf-${Date.now().toString(36)}`;
  const project = `zztc-${tag}`;
  const coderName = `tcntf-${tag.slice(-4)}`;
  const pairName = `tcclk-${tag.slice(-4)}`;
  let coderUrl = null;
  let pairUrl = null;
  const hookHits = [];
  let hookStub = null;
  let hookUrl = null;
  await hideSetup(page);
  try {
    await run("bell renders in the header and the center opens empty", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-notifications"], 8000)).length === 0, "dc-notifications not upgraded");
      await page.locator(".dc-notify-bell:visible").first().click();
      await page.waitForSelector(".dc-notify-menu.show", { timeout: 6000 });
      assert(await page.locator(".dc-notify-menu.show .dc-notify-list").count(), "list container missing");
      await page.keyboard.press("Escape");
    });

    await run("mobile: no bell in the head, the Cockpit tab carries the dot", async () => {
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(mp, ["dc-notifications"], 8000)).length === 0, "dc-notifications not upgraded (mobile)");
      const bells = await mp.evaluate(() => ({
        head: document.querySelectorAll(".dc-work-head .dc-notify-bell, .dc-work-head dc-notifications").length,
        visible: [...document.querySelectorAll(".dc-notify-bell")].filter((el) => el.getClientRects().length > 0).length,
        dot: document.querySelectorAll('.dc-tabbar button[data-ctx-area="cockpit"] [data-cockpit-dot]').length,
      }));
      assert(bells.head === 0, "the phone's work head still carries the bell");
      assert(bells.visible === 0, `${bells.visible} bells visible on the phone`);
      assert(bells.dot === 1, "the Cockpit tab carries no dot");
    });

    await run("a failure's icon and toast read red in the center, the Cockpit sheet and Show all, every unread dot stays blue", async () => {
      const at = new Date().toISOString();
      const entry = (id, title, extra) => ({ id, targetId: `e2e-${id}`, targetName: id, title, detail: `${id} ${tag}`, project: "", url: "/projects", createdAt: at, read: false, ...extra });
      // The older entry is what a build before the failure mark stored: no
      // field at all. The read failure keeps its red icon, only the dot goes.
      const entries = [
        entry("failed", "Compose failed.", { failed: true }),
        entry("seen", "Pipeline failed.", { failed: true, read: true }),
        entry("older", "Compose finished."),
        entry("passed", "Compose finished.", { failed: false }),
      ];
      const want = { failed: ["red", "blueDot"], seen: ["red", null], older: ["blue", "blueDot"], passed: ["blue", "blueDot"] };
      const answer = (route) => (route.request().method() === "GET"
        ? route.fulfill({ contentType: "application/json", body: JSON.stringify({ notifications: entries, unread: 3 }) })
        : route.continue());
      // palette reads Tabler's own red and blue off probes, rows the icon color
      // and the unread dot of each row, null where the row shows none.
      const palette = (target) => target.evaluate(() => {
        const read = (cls, prop) => {
          const el = document.createElement("span");
          el.className = cls;
          document.body.append(el);
          const value = getComputedStyle(el)[prop];
          el.remove();
          return value;
        };
        return { red: read("text-danger", "color"), blue: read("text-primary", "color"), info: read("text-info", "color"), blueDot: read("bg-blue", "backgroundColor") };
      });
      const rows = (target, scope) => target.evaluate((scope) => Object.fromEntries([...document.querySelectorAll(`${scope} a[data-notify-id]`)].map((a) => {
        const dot = a.querySelector(".status-dot");
        return [a.dataset.notifyId, {
          icon: getComputedStyle(a.querySelector(".dc-notify-icon")).color,
          dot: dot && dot.getClientRects().length ? getComputedStyle(dot).backgroundColor : null,
        }];
      })), scope);
      const judge = async (where, target, scope, ids) => {
        const tone = await palette(target);
        const seen = await rows(target, scope);
        assert(tone.red !== tone.blue, `${where}: red and blue read alike`);
        const problems = [];
        for (const id of ids) {
          const row = seen[id];
          const [icon, dot] = want[id];
          if (!row) { problems.push(`${id}: no row`); continue; }
          if (row.icon !== tone[icon]) problems.push(`${id}: icon ${row.icon}, want ${icon} ${tone[icon]}`);
          if (row.dot !== (dot ? tone[dot] : null)) problems.push(`${id}: dot ${row.dot}, want ${dot ? tone[dot] : "none"}`);
        }
        assert(!problems.length, `${where}: ${problems.join("; ")}`);
      };

      await page.route("**/notifications", answer);
      try {
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        assert((await L.waitUpgraded(page, ["dc-notifications"], 8000)).length === 0, "dc-notifications not upgraded");
        await page.locator(".dc-notify-bell:visible").first().click();
        await page.waitForSelector('.dc-notify-menu.show a[data-notify-id="passed"]', { timeout: 6000 });
        await judge("the bell", page, ".dc-notify-menu.show", Object.keys(want));
        await page.keyboard.press("Escape");
      } finally {
        await page.unroute("**/notifications", answer);
      }

      const mp = await mobilePage();
      await mp.route("**/notifications", answer);
      try {
        await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await mp.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
        await mp.waitForSelector('dc-ctx-sheet [data-cockpit-section=news] a[data-notify-id="older"]', { timeout: 8000 });
        await judge("the Cockpit sheet", mp, "dc-ctx-sheet [data-cockpit-section=news]", ["failed", "seen", "older"]);
        await mp.tap("dc-ctx-sheet [data-cockpit-show-all]");
        await mp.waitForSelector('dc-ctx-sheet [data-cockpit-news] a[data-notify-id="passed"]', { timeout: 8000 });
        await judge("Show all", mp, "dc-ctx-sheet [data-cockpit-news]", Object.keys(want));
        await mp.keyboard.press("Escape");
      } finally {
        await mp.unroute("**/notifications", answer);
      }

      // The toast reads what the stream's added entry says. The page is loaded
      // fresh afterwards, so the fired state leaves nothing behind.
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-notifications"], 8000)).length === 0, "dc-notifications not upgraded");
      const toastTone = async (added) => {
        await page.evaluate((a) => document.dispatchEvent(new CustomEvent("dc:notifications", {
          detail: { unread: 1, targets: [a.targetId], terminals: [], assistants: [], added: a },
        })), added);
        await page.waitForFunction((text) => [...document.querySelectorAll(".dc-toast")].some((t) => t.textContent.includes(text) && t.getClientRects().length), added.detail, { timeout: 6000 });
        return page.evaluate((text) => getComputedStyle([...document.querySelectorAll(".dc-toast")]
          .find((t) => t.textContent.includes(text)).querySelector("i.ti")).color, added.detail);
      };
      const tone = await palette(page);
      assert(tone.red !== tone.info, `red and the toast's info color read alike: ${JSON.stringify(tone)}`);
      const red = await toastTone(entry("toast-failed", "Compose failed.", { failed: true }));
      assert(red === tone.red, `the failure's toast glyph reads ${red}, want ${tone.red}`);
      const plain = await toastTone(entry("toast-older", "Compose finished."));
      assert(plain === tone.info, `the older entry's toast glyph reads ${plain}, want ${tone.info}`);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    });

    await run("settings: volume bar drives the notification player's volume, the master stays at 1", async () => {
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-notify-volume"], 8000)).length === 0, "dc-notify-volume not upgraded");
      const initial = await page.evaluate(() => ({
        value: document.querySelector("dc-notify-volume input").value,
        badge: document.querySelector("[data-volume-output]").textContent,
      }));
      assert(initial.value === "1" && initial.badge === "100%", `default: ${JSON.stringify(initial)}`);
      await page.evaluate(() => {
        const range = document.querySelector("dc-notify-volume input");
        range.value = "0.3";
        range.dispatchEvent(new Event("input", { bubbles: true }));
      });
      const after = await page.evaluate(() => ({
        stored: localStorage.getItem("scriptune-player-notification-volume"),
        master: localStorage.getItem("scriptune-master-volume"),
        badge: document.querySelector("[data-volume-output]").textContent,
      }));
      assert(after.stored === "0.3" && after.badge === "30%" && after.master === "1", `after: ${JSON.stringify(after)}`);
      await page.evaluate(() => {
        const range = document.querySelector("dc-notify-volume input");
        range.value = "1";
        range.dispatchEvent(new Event("input", { bubbles: true }));
      });
    });

    await run("settings: jingle selection persists server-side and reaches the meta tag, without a reload", async () => {
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" });
      assert(await page.$('input[name="jingle"][value="arpeggio"]:checked'), "default jingle not arpeggio");
      await page.check('input[name="jingle"][value="retro"]');
      await Promise.all([
        page.waitForURL(/\/settings\/notifications(#[a-z-]+)?$/, { timeout: 10000 }),
        page.locator('form:has(dc-jingle-picker) button[type="submit"]').click(),
      ]);
      await page.waitForSelector('input[name="jingle"][value="retro"]:checked', { state: "attached", timeout: 6000 });
      // The head is never swapped, so the tab that picked the jingle would keep
      // playing the old one: app.js takes the fresh value out of the answer and
      // writes it onto the live meta, which is what @dc/jingle reads per play.
      // The waits above are no proof that the boosted submit is through: the
      // url is the one the form sits on and the radio was checked before the
      // click, so both settle before the answer arrives.
      await page.waitForFunction(
        () => document.querySelector('meta[name="dc-jingle"]')?.getAttribute("content") === "retro",
        null,
        { timeout: 8000 },
      ).catch(() => {
        throw new Error("the saving tab still carries the old jingle, no reload should be needed");
      });
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const meta = await page.getAttribute('meta[name="dc-jingle"]', "content");
      assert(meta === "retro", `meta dc-jingle: ${meta}`);
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" });
      await page.check('input[name="jingle"][value="arpeggio"]');
      // The same proof as above: a navigation of the next check would cancel
      // a put back still in flight, WebKit then keeps retro for the next run.
      await page.locator('form:has(dc-jingle-picker) button[type="submit"]').click();
      await page.waitForFunction(
        () => document.querySelector('meta[name="dc-jingle"]')?.getAttribute("content") === "arpeggio",
        null,
        { timeout: 8000 },
      );
    });

    await run("settings: push channels section renders web push state and the webhook form", async () => {
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" });
      assert((await L.waitUpgraded(page, ["dc-push-settings"], 8000)).length === 0, "dc-push-settings not upgraded");
      const vapid = await page.getAttribute("dc-push-settings", "vapid-key");
      assert(vapid && vapid.length > 20, "vapid key attribute missing");
      assert(await page.$('dc-push-settings input[name="url"]'), "webhook url input missing");
      const state = await page.evaluate(() => ({
        enable: !document.querySelector("[data-push-enable]").classList.contains("d-none"),
        status: !document.querySelector("[data-push-status]").classList.contains("d-none"),
      }));
      assert(state.enable || state.status, "neither enable button nor a status hint shown");
    });

    await run("settings: webhook registers, lists, and its test button posts to it", async () => {
      hookStub = http.createServer((req, res) => {
        let body = "";
        req.on("data", (chunk) => (body += chunk));
        req.on("end", () => {
          hookHits.push(body);
          res.end("ok");
        });
      });
      await new Promise((resolve) => hookStub.listen(0, "127.0.0.1", resolve));
      hookUrl = `http://127.0.0.1:${hookStub.address().port}/hook`;
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" });
      await page.fill('dc-push-settings input[name="url"]', hookUrl);
      await Promise.all([
        page.waitForURL(/\/settings\/notifications(#[a-z-]+)?$/, { timeout: 10000 }),
        page.locator('form:has(input[name="url"]) button[type="submit"]').click(),
      ]);
      const row = page.locator(`dc-push-settings .list-group-item:has-text("${hookUrl}")`);
      await row.waitFor({ state: "visible", timeout: 6000 });
      await row.locator("[data-webhook-test]:not(.d-none)").click();
      const deadline = Date.now() + 10000;
      while (Date.now() < deadline && !hookHits.some((h) => h.includes("Test notification"))) await sleep(250);
      assert(hookHits.some((h) => h.includes("Test notification")), `webhook payloads: ${JSON.stringify(hookHits)}`);
      // Both test buttons sit on this page, so the message says which one rang.
      const test = hookHits.map((h) => JSON.parse(h)).find((h) => h.title === "Test notification.");
      assert(test && test.body === "Webhook works.", `the test message does not name the channel: ${JSON.stringify(hookHits)}`);
    });

    await run("settings: duplicate webhook is rejected with a flash", async () => {
      await page.fill('dc-push-settings input[name="url"]', hookUrl);
      await Promise.all([
        page.waitForURL(/\/settings\/notifications(#[a-z-]+)?$/, { timeout: 10000 }),
        page.locator('form:has(input[name="url"]) button[type="submit"]').click(),
      ]);
      await page.waitForSelector(".alert-danger", { timeout: 6000 });
      const rows = await page.locator(`dc-push-settings .list-group-item:has-text("${hookUrl}")`).count();
      assert(rows === 1, `expected one webhook row, got ${rows}`);
    });

    await run("settings: base url saves and makes webhook links absolute", async () => {
      const base = "https://cockpit.example.test:9443";
      await page.fill('dc-push-settings input[name="base_url"]', base);
      await Promise.all([
        page.waitForURL(/\/settings\/notifications(#[a-z-]+)?$/, { timeout: 10000 }),
        page.locator('form:has(input[name="base_url"]) button[type="submit"]').click(),
      ]);
      assert(await page.inputValue('dc-push-settings input[name="base_url"]') === base, "base url not persisted");
      hookHits.length = 0;
      await page.locator(`dc-push-settings .list-group-item:has-text("${hookUrl}")`).locator("[data-webhook-test]").click();
      const deadline = Date.now() + 10000;
      while (Date.now() < deadline && hookHits.length === 0) await sleep(250);
      const payload = hookHits[0] || "";
      assert(payload.includes(`${base}/settings/notifications`), `payload lacks absolute link: ${payload}`);
    });

    if (!NOTIFY_DIR) {
      await run("event injection (needs NOTIFY_DIR mount)", async () => {
        throw new Error("NOTIFY_DIR not set, skipping injection checks");
      }, { soft: true });
      return;
    }

    await L.createProject(page, project);
    coderUrl = await L.createSession(page, project, coderName);
    const coderId = new URL(coderUrl).pathname.split("/").pop();

    await run("working marks hold the start of their turn under a client clock ten minutes behind and ahead, through a live update, a reload and a boosted navigation, and run apart", async () => {
      pairUrl = await L.createSession(page, project, pairName);
      const pairId = new URL(pairUrl).pathname.split("/").pop();
      const icon = (id) => `#project-${project} [data-notify-target="${id}"]`;
      const both = [icon(coderId), icon(pairId)];
      const problems = [];
      const clocks = await L.skewedClocks(page.context(), bag);
      const raised = (id) => Promise.all(clocks.map(([, p]) => p.waitForSelector(`${icon(id)}.working[data-working-since]`, { timeout: 12000 })));
      let summary = "";
      try {
        for (const [, p] of clocks) {
          await p.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
          await p.waitForSelector(icon(pairId), { timeout: 8000 });
        }
        await sleep(1500);
        injectCopilot(coderId, "TurnStart");
        await raised(coderId);
        await L.clockMarks(clocks, "a live update", [icon(coderId)], problems);

        await sleep(1200);
        injectCopilot(pairId, "TurnStart");
        await raised(pairId);
        const [first, second] = (await L.clockMarks(clocks, "two turns", both, problems)).behind;
        assert(second.since - first.since >= 1000, `two turns that started apart share a start: ${first.since} and ${second.since}`);

        for (const [, p] of clocks) {
          await p.reload({ waitUntil: "domcontentloaded" });
          await p.waitForSelector(`${icon(pairId)}.working`, { timeout: 8000 });
        }
        await sleep(1500);
        const reloaded = await L.clockMarks(clocks, "after a reload", both, problems);

        for (const [, p] of clocks) {
          await p.evaluate(() => { window.__markProbe = true; });
          await p.evaluate(() => window.app.navigate("/docs"));
          await p.waitForURL(/\/docs/, { timeout: 15000 });
          await p.evaluate(() => window.app.navigate("/projects"));
          await p.waitForSelector(`${icon(pairId)}.working`, { timeout: 8000 });
          assert(await p.evaluate(() => window.__markProbe === true), "the navigation was a full reload");
        }
        await sleep(500);
        const boosted = await L.clockMarks(clocks, "after a boosted navigation", both, problems);
        for (const [name] of clocks) {
          for (const [when, read] of [["a reload", reloaded], ["a boosted navigation", boosted]]) {
            assert(read[name][0]?.since === first.since && read[name][1]?.since === second.since,
              `clock ${name}: ${when} moved the start: ${JSON.stringify({ first, second, read: read[name] })}`);
          }
        }
        const pinned = [...Object.values(reloaded), ...Object.values(boosted)].flat();
        summary = `apart by ${second.since - first.since}ms, pinned within ${Math.max(...pinned.map((m) => Math.abs(m.drift)))}ms on both clocks`;
      } finally {
        for (const [, p] of clocks) await p.close().catch(() => {});
        await L.stopSession(page, pairUrl).catch(() => {});
      }
      assert(!problems.length, problems.join("; "));
      return summary;
    });

    await run("injected done event -> toast, badge, title counter", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1500);
      injectCopilotDone(coderId);
      await page.waitForFunction((name) =>
        [...document.querySelectorAll(".dc-toast")].some((t) => t.textContent.includes(name)),
        coderName, { timeout: 12000 });
      await page.waitForFunction(() => {
        const badge = document.querySelector(".dc-notify-badge:not(.d-none)");
        return badge && parseInt(badge.textContent, 10) >= 1;
      }, null, { timeout: 6000 });
      assert(/^\(\d+\+?\)\s/.test(await page.title()), "title counter missing");
    });

    await run("mobile: the Cockpit tab wears the dot while the bell counts, its sheet lists the entry", async () => {
      const bell = await page.$eval(".dc-rail .dc-notify-badge", (el) => el.textContent.trim());
      assert(Number(bell) >= 1, `the bell reads ${bell}`);
      const mp = await mobilePage();
      await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await mp.waitForFunction(() => {
        const dot = document.querySelector(".dc-tabbar [data-cockpit-dot]");
        return dot && getComputedStyle(dot).display !== "none" && /^Cockpit(, server (busy|critical))?, news$/.test(dot.closest("button").getAttribute("aria-label") || "");
      }, null, { timeout: 8000 });
      await mp.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
      await mp.waitForSelector(`dc-ctx-sheet [data-cockpit-section=news] a[data-notify-target="${coderId}"].dc-notify-unread`, { timeout: 8000 });
      await mp.keyboard.press("Escape");
    });

    await run("follow-up signal within the dedupe window is swallowed", async () => {
      const first = await page.evaluate((sid) =>
        fetch("/notifications", { headers: { Accept: "application/json" } })
          .then((r) => r.json())
          .then((d) => (d.notifications || []).find((n) => n.targetId === sid && !n.read).id), coderId);
      injectCopilotDone(coderId);
      await sleep(2500);
      const state = await page.evaluate((sid) =>
        fetch("/notifications", { headers: { Accept: "application/json" } })
          .then((r) => r.json())
          .then((d) => {
            const own = (d.notifications || []).filter((n) => n.targetId === sid && !n.read);
            return { count: own.length, id: own[0] && own[0].id };
          }), coderId);
      assert(state.count === 1 && state.id === first, `expected the same single unread entry, got ${JSON.stringify(state)}`);
    });

    await run("center lists the entry unread, the coder in the line below the title", async () => {
      await page.locator(".dc-notify-bell:visible").first().click();
      await page.waitForSelector(".dc-notify-menu.show", { timeout: 6000 });
      const item = page.locator(`.dc-notify-menu.show a[data-notify-target="${coderId}"]`).first();
      await item.waitFor({ state: "visible", timeout: 6000 });
      const text = await item.textContent();
      // The title is the kind alone, the line under it is the coder: the row
      // shows the detail where it used to show the project, so which coder
      // this is stands in the list and the project no longer does. Two rows
      // of one kind are told apart down there.
      assert(text.includes("Coder has news.") && text.includes(coderName), `item text: ${text}`);
      assert(!text.includes(project), `the project still stands in the row: ${text}`);
      assert(await item.evaluate((el) => el.classList.contains("dc-notify-unread")), "entry not marked unread");
    });

    await run("projects page and quick nav mark the coder with news", async () => {
      // The page was loaded before the injection, so this dot can only have
      // appeared through the live SSE decoration.
      await page.waitForSelector(`#project-${project} .status-dot-animated.status-blue`, { state: "attached", timeout: 6000 });
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector(`#project-${project} .status-dot-animated.status-blue`, { state: "attached", timeout: 6000 });
      await page.waitForFunction(() => {
        const dot = document.querySelector(`.dc-rail [data-notify-any="terminal"], .dc-tabbar [data-notify-any="terminal"]`);
        return dot && !dot.classList.contains("d-none");
      }, null, { timeout: 6000 });
      // The tab bar and its sheet stand below lg only.
      await page.setViewportSize({ width: 750, height: 900 });
      await page.click('.dc-tabbar button[data-ctx-area="terminals"]');
      // News is the same Tabler status dot everywhere; on a coder or shell it
      // hangs on the icon, which the news class on the icon shows.
      await page.waitForSelector(`dc-ctx-sheet [data-notify-target="${coderId}"].news`, { state: "attached", timeout: 6000 });
      await page.keyboard.press("Escape");
      await page.setViewportSize({ width: 1360, height: 900 });
    });

    // The stream opens with the first module that imports it, and its connect
    // snapshot is the only frame that says what stood before: a bell whose
    // module arrives after that frame must still count it.
    await run("a bell loaded after the stream's first frame still counts the news that stood", async () => {
      const late = await page.context().newPage();
      try {
        await late.route(/\/js\/components\/notifications\.[^/]*js$/, async (route) => {
          await sleep(1500);
          await route.continue();
        });
        await late.addInitScript(() => {
          window.__framesBeforeBell = 0;
          document.addEventListener("dc:notifications", () => {
            if (!customElements.get("dc-notifications")) window.__framesBeforeBell++;
          });
        });
        await late.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await late.waitForFunction(() => !!customElements.get("dc-notifications"), null, { timeout: 15000 });
        assert(await late.evaluate(() => window.__framesBeforeBell) > 0, "no frame arrived before the bell, so this proves nothing");
        await late.waitForFunction(() => {
          const badge = document.querySelector(".dc-notify-badge:not(.d-none)");
          return badge && parseInt(badge.textContent, 10) >= 1 && /^\(\d+/.test(document.title);
        }, null, { timeout: 4000 });
      } finally {
        await late.close();
      }
    });

    await run("the news dot and the title counter survive a boosted navigation", async () => {
      // The app-wide event stream does not reconnect on a pe.js swap, so the
      // fresh body's dot only shows because dc-notifications re-applies the
      // channel state on remount. The window marker proves the navigation was
      // a boost, not a full reload (which would restore the dot anyway).
      await page.evaluate(() => { window.__peProbe = true; });
      await Promise.all([
        page.waitForURL(/\/setup$/, { timeout: 15000 }),
        page.locator('a[href="/setup"]:visible').first().click(),
      ]);
      await sleep(600);
      assert(await page.evaluate(() => window.__peProbe === true), "navigation was a full reload, probe lost");
      await page.waitForFunction(() => {
        const dot = document.querySelector(`.dc-rail [data-notify-any="terminal"], .dc-tabbar [data-notify-any="terminal"]`);
        return dot && !dot.classList.contains("d-none");
      }, null, { timeout: 4000 });
      assert(/^\(\d+/.test(await page.title()), `title counter lost: ${await page.title()}`);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    });

    // The assertions below scope to the test's own coder instead of the
    // global badge: the instance also ingests bells from real copilot
    // coders running on the host, so background activity may keep the
    // global unread count above zero at any time.
    const ownEntriesRead = (id) =>
      page.waitForFunction((sid) =>
        fetch("/notifications", { headers: { Accept: "application/json" } })
          .then((r) => r.json())
          .then((d) => {
            const own = (d.notifications || []).filter((n) => n.targetId === sid);
            return own.length > 0 && own.every((n) => n.read);
          }), id, { timeout: 8000 });

    await run("clicking the entry opens the coder and marks it read", async () => {
      await page.locator(".dc-notify-bell:visible").first().click();
      await page.waitForSelector(".dc-notify-menu.show", { timeout: 6000 });
      await Promise.all([
        page.waitForURL(new RegExp(`/coders/${coderId}$`), { timeout: 15000 }),
        page.locator(`.dc-notify-menu.show a[data-notify-target="${coderId}"]`).first().click(),
      ]);
      await ownEntriesRead(coderId);
    });

    await run("toast on another device is dismissed live when read elsewhere", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1500);
      injectCopilotDone(coderId);
      await page.waitForSelector(".dc-toast", { timeout: 12000 });
      await page.evaluate((sid) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        return fetch("/notifications", { headers: { Accept: "application/json" } })
          .then((r) => r.json())
          .then((d) => {
            const own = (d.notifications || []).find((n) => n.targetId === sid && !n.read);
            return fetch("/notifications/read", {
              method: "POST",
              headers: { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": token },
              body: "id=" + encodeURIComponent(own.id),
            });
          });
      }, coderId);
      await page.waitForSelector(".dc-toast", { state: "detached", timeout: 4000 });
    });

    await run("second event on the visible coder page is auto-marked read", async () => {
      await page.goto(coderUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(1000);
      injectCopilotDone(coderId);
      await sleep(2500);
      await ownEntriesRead(coderId);
    });

    await run("grace window keeps the badge silent on other tabs when read within it", async () => {
      // page stays visibly on the coder's own page (auto-reads incoming news);
      // a second tab must never bump its badge, because the read lands inside
      // the 750ms grace window before the delayed render fires.
      await page.goto(coderUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      // Let the reader's SSE settle so its auto-read wins the race against the
      // other tab's 750ms grace timer reliably.
      await sleep(1500);
      const other = await page.context().newPage();
      try {
        await other.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await sleep(1500);
        // News another coder left unread stands in the badge already, so what
        // is watched is whether it rises and whether this coder shows news.
        await other.evaluate((sid) => {
          const count = () => {
            const badge = document.querySelector(".dc-notify-badge:not(.d-none)");
            return badge ? parseInt(badge.textContent, 10) || 0 : 0;
          };
          window.__grace = { before: count(), most: count(), own: false };
          new MutationObserver(() => {
            window.__grace.most = Math.max(window.__grace.most, count());
            if (document.querySelector(`[data-notify-target="${sid}"].news`)) window.__grace.own = true;
          }).observe(document.body, { subtree: true, attributes: true, childList: true, characterData: true });
        }, coderId);
        injectCopilotDone(coderId);
        await sleep(2500);
        const grace = await other.evaluate(() => window.__grace);
        assert(grace.most <= grace.before && !grace.own, `badge bumped on the other tab despite the grace read: ${JSON.stringify(grace)}`);
      } finally {
        await other.close();
      }
    });

    await run("push channels: unread news reaches the webhook, news read within the delay stays silent", async () => {
      await page.goto(coderUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await sleep(1500);
      hookHits.length = 0;
      injectCopilotDone(coderId);
      await sleep(4500);
      assert(!hookHits.some((h) => h.includes(coderName)), `auto-read news was pushed: ${JSON.stringify(hookHits)}`);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1500);
      injectCopilotDone(coderId);
      const deadline = Date.now() + 12000;
      while (Date.now() < deadline && !hookHits.some((h) => h.includes(coderName))) await sleep(250);
      assert(hookHits.some((h) => h.includes(coderName)), `no webhook hit for unread news: ${JSON.stringify(hookHits)}`);
      const payload = JSON.parse(hookHits.find((h) => h.includes(coderName)));
      // The title is what happened and nothing else, the body is which coder:
      // a lock screen gives the title one line and the body three or four, so
      // the name is read whole down there.
      assert(payload.title === "Coder has news.", `payload title: ${JSON.stringify(payload)}`);
      assert(payload.body === coderName, `payload body: ${JSON.stringify(payload)}`);
    });

    await run("a visible but unfocused coder page does not auto-read, news toasts and pushes, focus reconciles", async () => {
      // Playwright emulates focus on every page, so the away state is simulated
      // by stubbing document.hasFocus; regaining focus is a window focus event.
      await page.goto(coderUrl, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
      await ownEntriesRead(coderId);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      const away = await page.context().newPage();
      try {
        await away.addInitScript(() => { document.hasFocus = () => false; });
        await away.goto(coderUrl, { waitUntil: "domcontentloaded" });
        await away.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
        await sleep(1500);
        hookHits.length = 0;
        injectCopilotDone(coderId);
        await away.waitForFunction((name) =>
          [...document.querySelectorAll(".dc-toast")].some((t) => t.textContent.includes(name)),
          coderName, { timeout: 12000 });
        const deadline = Date.now() + 12000;
        while (Date.now() < deadline && !hookHits.some((h) => h.includes(coderName))) await sleep(250);
        assert(hookHits.some((h) => h.includes(coderName)), `no webhook hit for the unfocused window: ${JSON.stringify(hookHits)}`);
        await away.evaluate(() => {
          document.hasFocus = () => true;
          window.dispatchEvent(new Event("focus"));
        });
        await ownEntriesRead(coderId);
      } finally {
        await away.close();
      }
    });

    await run("shell: long command completion lands as notification with /shells link", async () => {
      const shellUrl = await L.createShell(page, project);
      const shellId = new URL(shellUrl).pathname.split("/").pop();
      try {
        await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 12000 });
        // The command watcher attaches on a 3s reconcile; give it time before
        // the command starts, or the start mark fires unseen.
        await sleep(4000);
        await page.evaluate((href) => {
          const token = document.querySelector('meta[name="csrf-token"]').content;
          return fetch(href + "/input", {
            method: "POST",
            headers: { "Content-Type": "application/json", "X-CSRF-Token": token },
            body: JSON.stringify({ items: [{ raw: "sleep 8\r" }] }),
          });
        }, new URL(shellUrl).pathname);
        await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        let entry = null;
        const deadline = Date.now() + 45000;
        while (Date.now() < deadline && !entry) {
          const data = await page.evaluate(() =>
            fetch("/notifications", { headers: { Accept: "application/json" } }).then((r) => r.json()));
          entry = (data.notifications || []).find((n) => n.targetId === shellId && !n.read);
          if (!entry) await sleep(2000);
        }
        assert(entry, "no shell notification after 45s");
        assert(entry.url === `/shells/${shellId}`, `url: ${entry.url}`);
        await page.waitForSelector(`#project-${project} [data-notify-target="${shellId}"].news`, { state: "attached", timeout: 6000 });
        await page.locator(".dc-notify-bell:visible").first().click();
        await page.waitForSelector(".dc-notify-menu.show", { timeout: 6000 });
        await Promise.all([
          page.waitForURL(new RegExp(`/shells/${shellId}$`), { timeout: 15000 }),
          page.locator(`.dc-notify-menu.show a[data-notify-target="${shellId}"]`).first().click(),
        ]);
        await page.waitForFunction((sid) =>
          fetch("/notifications", { headers: { Accept: "application/json" } })
            .then((r) => r.json())
            .then((d) => (d.notifications || []).filter((n) => n.targetId === sid).every((n) => n.read)),
          shellId, { timeout: 8000 });
      } finally {
        await L.deleteShell(page, shellUrl).catch(() => {});
      }
    });

    await run("mark all read clears the entry and its live dot", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await sleep(1500);
      injectCopilotDone(coderId);
      await page.waitForSelector(`#project-${project} .status-dot-animated.status-blue`, { state: "attached", timeout: 8000 });
      await page.locator(".dc-notify-bell:visible").first().click();
      await page.waitForSelector(".dc-notify-menu.show", { timeout: 6000 });
      await page.locator(".dc-notify-menu.show .dc-notify-read-all").click();
      await ownEntriesRead(coderId);
      await page.waitForFunction((sid) => {
        const icon = document.querySelector(`[data-notify-target="${sid}"]`);
        return icon && !icon.classList.contains("news");
      }, coderId, { timeout: 6000 });
    });
  } finally {
    await showSetup(page).catch(() => {});
    if (hookUrl) {
      await page.goto(`${BASE}/settings/notifications`, { waitUntil: "domcontentloaded" }).catch(() => {});
      await page.evaluate(async (stub) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        await fetch("/settings/notifications", {
          method: "POST",
          headers: { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": token },
          body: "form=base-url&base_url=",
        });
        for (const marker of document.querySelectorAll('input[name="form"][value="webhook-remove"]')) {
          const row = marker.closest(".list-group-item");
          if (!row || !row.textContent.includes(stub)) continue;
          const id = marker.parentElement.querySelector('input[name="id"]').value;
          await fetch("/settings/notifications", {
            method: "POST",
            headers: { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": token },
            body: "form=webhook-remove&id=" + encodeURIComponent(id),
          });
        }
      }, hookUrl).catch(() => {});
    }
    if (hookStub) hookStub.close();
    if (coderUrl) await L.stopSession(page, coderUrl).catch(() => {});
    if (pairUrl) await L.stopSession(page, pairUrl).catch(() => {});
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    const card = `#project-${project}`;
    for (let i = 0; i < 3; i++) {
      const d = page.locator(`${card} form[action^="/coders/"][action$="/delete"]`).first();
      if (await d.count() === 0) break;
      await d.locator("button").first().click().catch(() => {});
      await L.confirmSwal(page).catch(() => {});
      await sleep(500);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    }
    await L.deleteProject(page, project).catch(() => {});
  }
});
