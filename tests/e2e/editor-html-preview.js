const fs = require("fs");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// The preview of an HTML file in the editor (GET .../editor/html-preview, the
// page and the files beside it under /html-preview/<key>/, @dc/html-preview,
// js/html-preview-page.js), chromium, on a 390px phone with touch and once on
// the desktop: a project, an assistant, a global trigger and a guest of a link.
//
// Instance of assistant.js (tests/e2e/fakes first on PATH, a scratch HOME) with
// HTTPS and its state directory mounted at STATE_DIR, where trust.json is read.
// The runner makes and deletes what it uses.
//
// Gotcha: the page has an origin of its own, so its frame is read through
// Playwright's frames, never through contentDocument. Playwright's Chromium
// runs the frame in the tab's own process, so a frozen page freezes the tab.

const ALLOW = "focus-without-user-activation 'none'";
const TAG = Math.random().toString(36).slice(2, 7);
const PROJECT = `htmlprev${TAG}`;
const ASKED = `htmltrust${TAG}`;
const PANE = "[data-editor-preview-pane]";
const PIXEL = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==";
const rows = '<script>for (let i = 0; i < 120; i += 1) document.write(`<p>row ${i}</p>`)</script>';

const REPORT = `<!doctype html>
<html><head><title>Report</title>
<script src="https://cdn.jsdelivr.net/npm/chart.js@4.4.4/dist/chart.umd.min.js"></script>
</head><body>
<h1>Report</h1>
<a id="down" href="#end">down</a> <a id="out" href="${BASE}/health">out</a> <a id="next" href="docs/next.html#here">next</a> <a id="climb" href="../../../x.html">climb</a>
<div style="height:120px"><canvas id="chart"></canvas></div><svg id="bars" width="90" height="40"></svg>
<form id="sum" onsubmit="document.getElementById('total').textContent = 1 + 1; return false"><button>Add</button></form><p id="total"></p>
<input id="field"><script>document.getElementById("field").focus()</script>
${rows}
<h2 id="end">End</h2>
<script>
for (const i of [0, 1, 2]) document.getElementById("bars").innerHTML += \`<rect x="\${i * 30}" width="20" height="40"/>\`;
new Chart(document.getElementById("chart"), { type: "bar", data: { labels: ["a"], datasets: [{ data: [1] }] }, options: { maintainAspectRatio: false, animation: false } });
document.getElementById("field").focus();
</script>
</body></html>
`;
const NEXT = `<!doctype html><link rel="stylesheet" href="../site.css"><h1>Next</h1><img id="pic" src="../img/a%20b.png">
<script type="module" src="../app.js"></script><script src="../data.json"></script><p id="said">nothing</p>${rows}<h2 id="here">Here</h2>`;
const HOSTILE = `<!doctype html><h1>Hostile</h1><script>
const tries = {
  cookie: () => document.cookie,
  storage: () => localStorage.length,
  dom: () => parent.document.title,
  address: () => parent.location.href,
  tab: () => { top.location.href = "about:blank"; },
  read: async () => (await fetch("/projects", { credentials: "include" })).status,
  file: async () => (await fetch("/projects/${PROJECT}/editor/raw?path=.env", { credentials: "include" })).text(),
  hidden: async () => (await fetch(".env")).text(),
  data: async () => (await fetch("data.json")).text(),
};
(async () => {
  const got = {};
  for (const [name, attempt] of Object.entries(tries)) {
    try { got[name] = "WORKED " + await attempt(); } catch (e) { got[name] = e.name; }
  }
  for (const target of ["_self", "_top", "_blank"]) {
    const form = Object.assign(document.createElement("form"), { method: "POST", action: "/logout", target });
    document.body.append(form);
    form.submit();
  }
  got.referrer = document.referrer;
  for (const said of [null, 5, { type: "dc-page-link", href: 5 }, { type: "dc-page-link", href: "site.css" }, { type: "dc-page-place", place: {} }, { type: "dc-page-shown" }]) parent.postMessage(said, "*");
  window.got = got;
})();
</script>`;

const frames = (page) => page.frames().filter((f) => f.url().includes("/html-preview/"));
async function shown(page, file) {
  for (let i = 0; i < 100; i += 1) {
    const [frame, ...more] = frames(page);
    if (frame && !more.length && (!file || new URL(frame.url()).pathname.endsWith(`/${file}`)) &&
      await frame.evaluate(() => document.readyState === "complete" && !!document.body?.firstElementChild).catch(() => false)) return frame;
    await sleep(100);
  }
  throw new Error(`the page ${file || ""} never stood alone in the preview, ${frames(page).length} frames`);
}
const until = async (what, test) => {
  for (let i = 0; i < 60; i += 1) {
    if (await test()) return;
    await sleep(100);
  }
  throw new Error(`waited in vain for ${what}`);
};
async function trust(page, base) {
  const { status } = await act(page, `${base}/trust`, {});
  assert(status === 200, `the trust answered ${status}`);
}
async function question(page, words) {
  const pane = page.locator(PANE).first();
  await pane.getByText(words).waitFor({ state: "visible", timeout: 10000 });
  assert(!frames(page).length && !await page.locator(`${PANE} iframe`).count(), "a page stands beside the question");
  return pane.getByRole("button");
}
const paneShown = (page) => page.locator(PANE).first().isVisible();
const activeFile = (page) => page.$eval(".editor-tab.active", (tab) => tab.dataset.path);

async function act(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams({ ...values, csrf_token: document.querySelector('meta[name="csrf-token"]').content });
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    const text = await res.text();
    let answer = {};
    try { answer = JSON.parse(text); } catch {}
    return { status: res.status, body: answer, text };
  }, [url, fields]);
}

async function put(page, base, path, content) {
  const dir = path.split("/").slice(0, -1).join("/");
  if (dir) await act(page, `${base}/mkdir`, { path: dir });
  const res = await act(page, `${base}/file`, { path, content });
  assert(res.status === 200, `${path} is not written: ${JSON.stringify(res)}`);
}

// A restored file takes the focus once it is loaded, a key before that is lost.
async function open(page, base, file) {
  await page.goto(`${BASE}${base}?file=${encodeURIComponent(file)}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector(`.editor-tab.active[data-path="${file}"]`, { timeout: 15000 });
  await page.waitForSelector(".cm-editor", { state: "attached" });
  if (await page.evaluate(() => matchMedia("(pointer: fine)").matches)) await page.waitForFunction(() => document.activeElement?.closest(".cm-editor, .dc-html-page"), null, { timeout: 5000 }).catch(() => {});
}

async function pick(page, label) {
  await page.locator(".dc-context-menu .dropdown-item:visible", { hasText: label }).first().tap();
  await page.waitForSelector(".dc-context-menu", { state: "detached" });
  await sleep(400);
}

async function fromTab(page, label) {
  await L.longPress(page, page.locator(".editor-tab.active"));
  await pick(page, label);
}

async function swipe(page, from, to) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: y === null ? [] : [{ x: 190, y }] });
  await touch("touchStart", from);
  for (let i = 1; i <= 8; i += 1) {
    await touch("touchMove", from + ((to - from) * i) / 8);
    await sleep(16);
  }
  await touch("touchEnd", null);
  await cdp.detach();
}

L.runFeature("editor HTML preview", async ({ browser, page, run, mobilePage, bag }) => {
  await L.createProject(page, PROJECT);
  const project = `/projects/${PROJECT}/editor`;
  const phone = await mobilePage();
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  await trust(page, project);
  const files = {
    "report.html": REPORT, "docs/next.html": NEXT, "hostile.html": HOSTILE, "plain.htm": "<h1>Plain</h1>",
    "loop.html": "<h1>Loop</h1><script>setTimeout(() => { for (;;); }, 400)</script>",
    "site.css": "h1 { color: rgb(200, 0, 100) }", "app.js": 'import { said } from "./lib.mjs"; document.getElementById("said").textContent = said;',
    "lib.mjs": 'export const said = "module";', "data.json": '{"a":1}', ".env": "SECRET=1", "note.md": "# Note\n\n[page](report.html)\n",
    "pic.svg": '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" onload="window.__ran = 1"><rect width="40" height="40"/></svg>',
  };
  for (const [path, content] of Object.entries(files)) await put(page, project, path, content);
  await page.evaluate(async ([url, pixel]) => {
    const form = new FormData();
    form.append("dir", "img");
    form.append("dirs", "1");
    form.append("files", new Blob([Uint8Array.from(atob(pixel), (c) => c.charCodeAt(0))]), "a b.png");
    await fetch(url, { method: "POST", headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" }, body: form });
  }, [`${project}/upload`, PIXEL]);
  const made = [];
  let key = "";

  try {
    await run("phone: the tab's menu shows the page, its inline and its CDN script ran", async () => {
      await open(phone, project, "report.html");
      await fromTab(phone, "Show preview");
      const frame = await shown(phone, "report.html");
      const got = await frame.evaluate(() => ({ bars: document.querySelectorAll("rect").length, chart: document.getElementById("chart").width > 0 && typeof Chart, mode: document.compatMode }));
      assert(got.bars === 3 && got.chart === "function" && got.mode === "CSS1Compat", JSON.stringify(got));
      const box = await phone.locator(".dc-html-page").boundingBox();
      assert(box.width === 390 && box.height > 500, `the page has ${JSON.stringify(box)}`);
    });

    await run("phone: a finger scrolls the page and the menu leads back to the source", async () => {
      const frame = await shown(phone, "report.html");
      await swipe(phone, 600, 250);
      await until("the page to scroll", async () => await frame.evaluate(() => scrollY) > 200);
      await fromTab(phone, "Hide preview");
      assert(!await paneShown(phone) && !frames(phone).length, "the page is still there");
      assert(await phone.locator(".cm-line").first().isVisible(), "the source is not in sight");
    });

    await run("phone: the tree shows it too, per file and again after a reload", async () => {
      // Without a file in the address a reload opens the tab that was in front.
      await phone.goto(`${BASE}${project}`, { waitUntil: "domcontentloaded" });
      await phone.waitForSelector(".editor-tab.active");
      await phone.waitForSelector('.editor-item[data-path="plain.htm"]', { state: "attached" });
      await phone.tap("[data-editor-drawer-toggle]");
      await sleep(300);
      await L.longPress(phone, phone.locator('.editor-item[data-path="plain.htm"]'));
      await pick(phone, "Show preview");
      await shown(phone, "plain.htm");
      await phone.reload({ waitUntil: "domcontentloaded" });
      await shown(phone, "plain.htm");
      await phone.locator('.editor-tab[data-path="report.html"]').tap();
      await until("the source of the other file", async () => !await paneShown(phone) && !frames(phone).length);
      await phone.locator('.editor-tab[data-path="plain.htm"]').tap();
      await shown(phone, "plain.htm");
    });

    await run("phone: a page without colors is black on white in both themes", async () => {
      for (const theme of ["light", "dark"]) {
        await phone.emulateMedia({ colorScheme: theme });
        await sleep(400);
        const frame = await shown(phone, "plain.htm");
        const color = await frame.evaluate(() => getComputedStyle(document.querySelector("h1")).color);
        const shot = await phone.locator(".dc-html-page").screenshot();
        const corner = await phone.evaluate(async (data) => {
          const img = new Image();
          img.src = `data:image/png;base64,${data}`;
          await img.decode();
          const canvas = Object.assign(document.createElement("canvas"), { width: img.width, height: img.height });
          const g = canvas.getContext("2d");
          g.drawImage(img, 0, 0);
          return [...g.getImageData(img.width - 5, img.height - 5, 1, 1).data].slice(0, 3).join();
        }, shot.toString("base64"));
        assert(color === "rgb(0, 0, 0)" && corner === "255,255,255", `${theme}: ${color} on ${corner}`);
      }
      await phone.emulateMedia({ colorScheme: "light" });
    });

    await run("phone: a page that froze the tab waits for a press, in a new tab beside the frozen one and once that one is closed", async () => {
      const context = phone.context();
      const first = await context.newPage();
      await open(first, project, "loop.html");
      await first.keyboard.press("Control+Alt+KeyP");
      await sleep(1500);
      const answer = await Promise.race([first.evaluate(() => "alive"), sleep(1200).then(() => "frozen")]);
      const tab = await context.newPage();
      L.wirePage(tab, bag);
      const waits = async (what) => {
        if (answer !== "frozen") return;
        await tab.getByRole("button", { name: "Run page" }).waitFor({ state: "visible", timeout: 10000 });
        assert(!frames(tab).length, `${what}: the page runs again`);
      };
      await tab.goto(`${BASE}${project}`, { waitUntil: "domcontentloaded" });
      await waits("beside the frozen tab");
      first.close().catch(() => {});
      await sleep(500);
      await tab.reload({ waitUntil: "domcontentloaded" });
      await waits("after the frozen tab closed");
      await fromTab(tab, "Hide preview");
      assert(await tab.locator(".cm-line").first().isVisible(), "the source is out of reach");
      await tab.close();
      return answer;
    });

    await run("a page that runs well in one window starts at once in the next, also when another window closed or was hidden since", async () => {
      const context = page.context();
      const windows = [];
      const another = async () => {
        const next = await context.newPage();
        windows.push(next);
        L.wirePage(next, bag);
        await next.addInitScript(() => {
          const hidden = Object.getOwnPropertyDescriptor(Document.prototype, "hidden");
          Object.defineProperty(document, "hidden", { get: () => window.__hidden ?? hidden.get.call(document) });
          window.__seen = {};
          const look = () => {
            const pane = document.querySelector("[data-editor-preview-pane]");
            if (pane && !pane.hidden) window.__seen.pane ??= performance.now();
            if (pane?.querySelector("button")) window.__seen.asked = true;
            if (pane?.querySelector("iframe")) window.__seen.page ??= performance.now();
            if (!window.__seen.pane || !window.__seen.page) requestAnimationFrame(look);
          };
          requestAnimationFrame(look);
        });
        return next;
      };
      const atOnce = async (what, tab) => {
        await shown(tab, "plain.htm");
        await until("the time of the page", () => tab.evaluate(() => !!window.__seen.pane && !!window.__seen.page));
        const seen = await tab.evaluate(() => window.__seen);
        assert(!seen.asked, `${what}: it asked first`);
        assert(seen.page - seen.pane < 1000, `${what}: the page came after ${Math.round(seen.page - seen.pane)}ms`);
      };
      const visit = async (what) => {
        const tab = await another();
        await tab.goto(`${BASE}${project}`, { waitUntil: "domcontentloaded" });
        await atOnce(what, tab);
        return tab;
      };
      const hide = (tab, on) => tab.evaluate((value) => {
        window.__hidden = value;
        document.dispatchEvent(new Event("visibilitychange"));
      }, on);

      const first = await another();
      await open(first, project, "plain.htm");
      await first.keyboard.press("Control+Alt+KeyP");
      await atOnce("the first window", first);
      const born = await frames(first)[0].evaluate(() => performance.timeOrigin);
      const second = await visit("the second window");
      await hide(first, true);
      await visit("a window after the first was hidden");
      await hide(first, null);
      await second.reload({ waitUntil: "domcontentloaded" });
      await atOnce("the second window reloaded", second);
      assert(await frames(first)[0].evaluate(() => performance.timeOrigin) === born, "the first window loaded its page again");
      await first.close();
      await second.reload({ waitUntil: "domcontentloaded" });
      await atOnce("the second window after the first closed", second);
      await visit("a window after the first closed");
      await second.keyboard.press("Control+Alt+KeyP");
      for (const tab of windows) await tab.close();
    });

    await run("typing runs the page again at its place, never blank and without the focus", async () => {
      await open(page, project, "report.html");
      await page.click(".cm-line >> nth=4");
      await page.keyboard.press("Control+Alt+KeyP");
      const frame = await shown(page, "report.html");
      await sleep(300);
      await frame.evaluate(() => scrollTo(0, 1500));
      await sleep(300);
      await page.evaluate((s) => {
        const pane = document.querySelector(s);
        window.__fewest = 9;
        const tick = () => {
          window.__fewest = Math.min(window.__fewest, pane.querySelectorAll("iframe").length);
          if (window.__fewest !== -1) requestAnimationFrame(tick);
        };
        tick();
      }, PANE);
      await page.keyboard.press("End");
      await page.keyboard.type("<i>unsaved</i>", { delay: 90 });
      await until("the typed text", async () => {
        const [now, ...more] = frames(page);
        return now && !more.length && await now.evaluate(() => document.querySelector("i")?.textContent === "unsaved").catch(() => false);
      });
      const again = await shown(page, "report.html");
      await until("the scroll position", async () => Math.abs(await again.evaluate(() => scrollY) - 1500) < 60);
      assert(await page.locator(".dc-html-page").getAttribute("allow") === ALLOW, "the browser is not told to refuse a grab");
      assert(await page.evaluate(() => window.__fewest) === 1, "the pane stood empty while the page ran again");
      assert(await page.evaluate(() => document.activeElement.classList.contains("cm-content")), "the page took the focus");
      assert(await page.locator(".cm-line", { hasText: "unsaved</i>" }).count() === 1, "the typed text went elsewhere");
    });

    await run("an anchor scrolls, a full address opens a tab, a form runs its script", async () => {
      const frame = await shown(page, "report.html");
      await frame.evaluate(() => scrollTo(0, 0));
      await frame.click("#down");
      await until("the anchor", async () => await frame.evaluate(() => scrollY) > 2000);
      await frame.evaluate(() => scrollTo(0, 0));
      const [popup] = await Promise.all([page.context().waitForEvent("page"), frame.click("#out")]);
      await popup.waitForURL(`${BASE}/health`);
      await popup.close();
      await frame.click("#sum button");
      assert(await frame.evaluate(() => document.getElementById("total").textContent) === "2", "the form's script did not run");
      assert(page.url().includes(`${project}?file=report.html`) && frame.url().includes("/report.html"), `${page.url()} ${frame.url()}`);
    });

    await run("a relative link opens the page it names with the files beside it", async () => {
      await (await shown(page, "report.html")).click("#climb");
      await page.getByText("That link leads out of the project.").first().waitFor({ state: "visible" });
      await (await shown(page, "report.html")).click("#next");
      const frame = await shown(page, "docs/next.html");
      assert(await activeFile(page) === "docs/next.html", await activeFile(page));
      await until("the module", async () => await frame.evaluate(() => document.getElementById("said").textContent) === "module");
      const got = await frame.evaluate(() => [getComputedStyle(document.querySelector("h1")).color, document.getElementById("pic").naturalWidth]);
      assert(got.join() === "rgb(200, 0, 100),1", got.join());
      await until("the link's anchor", async () => await frame.evaluate(() => scrollY) > 2000);
    });

    await run("the shortcut works inside the page, the tab's place stays", async () => {
      await page.click('.editor-tab[data-path="report.html"]');
      const frame = await shown(page, "report.html");
      await frame.click("h1");
      await frame.evaluate(() => scrollTo(0, 900));
      await sleep(300);
      await page.click('.editor-tab[data-path="docs/next.html"]');
      await shown(page, "docs/next.html");
      await page.click('.editor-tab[data-path="report.html"]');
      const back = await shown(page, "report.html");
      await until("the place", async () => Math.abs(await back.evaluate(() => scrollY) - 900) < 5);
      await back.click("p >> nth=40");
      await page.keyboard.press("Control+Alt+KeyP");
      await until("the preview to go", async () => !await paneShown(page) && !frames(page).length);
      await page.keyboard.press("Control+Alt+KeyP");
      await shown(page, "report.html");
    });

    await run("a late answer for a Markdown tab never lands in the page of the next tab", async () => {
      await open(page, project, "note.md");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector(`${PANE} a`);
      await page.click('.editor-tab[data-path="report.html"]');
      await shown(page, "report.html");
      let held = 0;
      let landed = 0;
      await page.route(`**${project}/preview`, async (route) => {
        held += 1;
        await sleep(600);
        await route.continue();
        landed += 1;
      });
      await page.click('.editor-tab[data-path="note.md"]');
      await until("the Markdown request", () => held === 1);
      await page.click('.editor-tab[data-path="report.html"]');
      await until("the late answer", () => landed === 1);
      await sleep(500);
      const frame = await shown(page, "report.html");
      assert(await frame.locator("h1").textContent() === "Report" && !await page.locator(`${PANE} a`).count(), "the pane shows the Markdown");
      await page.click('.editor-tab[data-path="note.md"]');
      await page.waitForSelector(`${PANE} a`);
      await page.unroute(`**${project}/preview`);
      assert(!frames(page).length, "a page stands behind the Markdown");
      await page.keyboard.press("Control+Alt+KeyP");
    });

    await run("an address the cockpit forgot is asked for again, one that does not answer too", async () => {
      const address = `**${project}/html-preview`;
      await page.route(address, (route) => route.fulfill({ json: { address: "/html-preview/forgotten/" } }));
      await open(page, project, "docs/next.html");
      const styled = async () => await (await shown(page, "docs/next.html")).evaluate(() => getComputedStyle(document.querySelector("h1")).color) === "rgb(200, 0, 100)";
      const quiet = bag.consoleErrors.length;
      if (!await paneShown(page)) await page.keyboard.press("Control+Alt+KeyP");
      assert(!await styled(), "the forgotten address opens a file");
      await page.unroute(address);
      await page.click(".cm-line >> nth=0");
      await page.keyboard.press("End");
      await page.keyboard.type(" ");
      await until("the files after the typed letter", styled);
      let refused = 0;
      await page.route(address, (route) => {
        refused += 1;
        return refused === 1 ? route.abort() : route.continue();
      });
      await page.keyboard.type("<b>later</b>");
      await until("the page once the cockpit answers", async () => await (await shown(page, "docs/next.html")).locator("b").count() === 1);
      await page.unroute(address);
      assert(refused > 1 && await styled(), `asked ${refused} times`);
      bag.consoleErrors.length = quiet;
      await page.keyboard.press("Control+Alt+KeyP");
    });

    await run("an error of a proxy or an expired session is no answer about the trust, the page stays and follows again", async () => {
      const quiet = bag.consoleErrors.length;
      await open(page, project, "docs/next.html");
      if (!await paneShown(page)) await page.keyboard.press("Control+Alt+KeyP");
      await shown(page, "docs/next.html");
      await page.click(".cm-line >> nth=0");
      await page.keyboard.press("End");
      const refusals = [
        ["proxy", { status: 502, contentType: "text/html", body: "<h1>Bad gateway</h1>" }],
        ["session", { status: 401, json: { error: "Your session has expired." } }],
      ];
      const addresses = [`**${project}/html-preview`, `**${project}/trust`];
      for (const [word, answer] of refusals) {
        let asked = 0;
        for (const address of addresses) await page.route(address, (route) => { asked += 1; return route.fulfill(answer); });
        await page.keyboard.type(`<b>${word}</b>`);
        await until(`the second ask after the ${word}'s error`, () => asked > 1);
        await sleep(300);
        assert(frames(page).length === 1 && !await page.locator(`${PANE} button`).count(), `the ${word}'s error took the page away`);
        assert(await page.getByText("Your session has expired.").first().isVisible().catch(() => false) === (word === "session"), `the ${word}'s error is worded wrong`);
        for (const address of addresses) await page.unroute(address);
        await until(`the page after the ${word}'s error`, async () => await (await shown(page, "docs/next.html")).locator("b", { hasText: word }).count() === 1);
        const color = await frames(page)[0].evaluate(() => getComputedStyle(document.querySelector("h1")).color);
        assert(color === "rgb(200, 0, 100)", `the page came back without its files: ${color}`);
      }
      bag.consoleErrors.length = quiet;
      await page.keyboard.press("Control+Alt+KeyP");
    });

    await run("a hostile page reaches nothing of the cockpit", async () => {
      const seen = [];
      const watch = (r) => { if (/\/(projects|login|logout)$|raw\?/.test(new URL(r.url()).pathname + new URL(r.url()).search)) seen.push([r.url(), r.headers().cookie || ""]); };
      const quiet = { consoleErrors: bag.consoleErrors.length, pageErrors: bag.pageErrors.length };
      await open(page, project, "hostile.html");
      page.on("request", watch);
      await page.keyboard.press("Control+Alt+KeyP");
      const frame = await shown(page, "hostile.html");
      await until("the attempts", () => frame.evaluate(() => !!window.got));
      await sleep(500);
      page.off("request", watch);
      const { referrer, ...got } = await frame.evaluate(() => window.got);
      assert(Object.values(got).every((one) => !one.startsWith("WORKED")), JSON.stringify(got));
      assert(referrer === "", `the page knows ${referrer}`);
      assert(!seen.some(([url]) => url.endsWith("/logout")), "a form left the page");
      assert(seen.every(([, cookie]) => !cookie), `a request carried the session: ${JSON.stringify(seen)}`);
      assert(await activeFile(page) === "hostile.html" && page.url().includes("hostile.html"), page.url());
      await page.reload({ waitUntil: "domcontentloaded" });
      const again = await shown(page, "hostile.html");
      key = new URL(again.url()).pathname.split("/")[2];
      await until("the attempts", () => again.evaluate(() => !!window.got));
      await page.keyboard.press("Control+Alt+KeyP");
      await sleep(500);
      // The browser reports each refused attempt.
      for (const [list, length] of Object.entries(quiet)) bag[list].length = length;
      return JSON.stringify(got);
    });

    await run("the addresses open nothing by themselves", async () => {
      const page2 = await browser.newContext({ ignoreHTTPSErrors: true });
      const get = async (path) => {
        const res = await page2.request.get(`${BASE}${path}`);
        return { status: res.status(), policy: res.headers()["content-security-policy"] || "", body: await res.text(), url: res.url() };
      };
      const html = await get(`/html-preview/${key}/hostile.html`);
      assert(html.status === 200 && !html.body.includes("Hostile") && html.policy.includes("sandbox allow-scripts") && !html.policy.includes("same-origin"), JSON.stringify(html));
      for (const [path, status] of [["site.css", 200], [".env", 404], ["data.json", 404], ["note.md", 404], ["..%2f..%2fx.js", 404]]) {
        const got = await get(`/html-preview/${key}/${path}`);
        assert(got.status === status && got.policy.includes("sandbox"), `${path}: ${JSON.stringify(got)}`);
      }
      assert((await get("/html-preview/none/site.css")).status === 404, "a file opens without a key");
      assert((await get(`${project}/html-preview`)).url.includes("/login"), "a key is given without a session");
      await page2.close();
      const raw = await page.request.get(`${BASE}${project}/raw?path=report.html`);
      assert((raw.headers()["content-disposition"] || "").startsWith("attachment"), "the raw file opens as a page");
    });

    await run("markdown and SVG stay as they were", async () => {
      await open(page, project, "note.md");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector(`${PANE} h1`);
      assert(await page.$eval(PANE, (pane) => getComputedStyle(pane).padding) === "16px 20px", "the markdown lost its padding");
      await page.click(`${PANE} a`);
      await page.waitForSelector('.editor-tab.active[data-path="report.html"]');
      await open(page, project, "pic.svg");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector(`${PANE} img`);
      assert(await page.evaluate(() => !window.__ran), "the SVG ran its script");
      assert(!frames(page).length, "a page stands behind it");
    });

    const asked = `/projects/${ASKED}/editor`;
    const words = "Trust this project?";
    const fill = async () => {
      await L.createProject(page, ASKED);
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await put(page, asked, "one.html", '<!doctype html><link rel="stylesheet" href="one.css"><h1>One</h1><script>document.querySelector("h1").textContent = "ran"</script>');
      await put(page, asked, "one.css", "h1 { color: rgb(1, 2, 3) }");
      await put(page, asked, "two.html", "<h1>Two</h1>");
      await put(page, asked, "note.md", "# Note\n");
    };
    const ran = async (target) => {
      const frame = await shown(target, "one.html");
      await until("the page with its style", async () => await frame.evaluate(() => { const h1 = document.querySelector("h1"); return h1.textContent + getComputedStyle(h1).color; }) === "ranrgb(1, 2, 3)");
      return frame;
    };

    await run("phone: the first page asks, nothing of it runs or loads before the yes, then none asks again", async () => {
      await fill();
      const loads = [];
      const watch = (r) => { if (r.url().includes("/html-preview/") || r.url().includes("one.css")) loads.push(r.url()); };
      phone.on("request", watch);
      await open(phone, asked, "note.md");
      await phone.keyboard.press("Control+Alt+KeyP");
      await phone.waitForSelector(`${PANE} h1`);
      assert(await phone.locator(`${PANE} button`).count() === 0, "Markdown asks");
      await open(phone, asked, "one.html");
      await open(page, asked, "one.html");
      await page.keyboard.press("Control+Alt+KeyP");
      await question(page, words);
      await fromTab(phone, "Show preview");
      const yes = await question(phone, words);
      assert(await phone.getByText("Its HTML files then run their scripts.").isVisible(), "nothing says what it allows");
      const look = (target) => target.evaluate((s) => {
        const pane = document.querySelector(s);
        const at = (node) => { const r = node.getBoundingClientRect(); return { x: r.x + r.width / 2, top: r.top, bottom: r.bottom }; };
        const parts = [...pane.querySelectorAll(".dc-term-icon, .fw-medium, .text-secondary.small, button")];
        const whole = at(pane);
        return {
          middle: parts.every((part) => Math.abs(at(part).x - whole.x) < 2) && Math.abs(at(parts[0]).top - whole.top - (whole.bottom - at(parts[3]).bottom)) < 4,
          order: parts.every((part, i) => !i || at(part).top >= at(parts[i - 1]).bottom),
          icons: [parts[0].firstElementChild.className, parts[3].firstElementChild.className].join(),
          name: parts[1].textContent,
        };
      }, PANE);
      for (const target of [phone, page]) {
        const got = JSON.stringify(await look(target));
        assert(got === JSON.stringify({ middle: true, order: true, icons: "ti ti-folder,ti ti-rosette-discount-check me-1", name: ASKED }), got);
      }
      await sleep(500);
      const answer = await phone.evaluate(async (url) => (await fetch(url)).json(), `${asked}/trust`);
      assert(!loads.length && JSON.stringify(answer) === '{"trusted":false}', `${loads.join()} ${JSON.stringify(answer)}`);
      const box = await yes.boundingBox();
      assert(box.x >= 0 && box.x + box.width <= 390 && box.height >= 32, JSON.stringify(box));
      await phone.reload({ waitUntil: "domcontentloaded" });
      await question(phone, words);
      await fromTab(phone, "Hide preview");
      assert(await phone.locator(".cm-line").first().isVisible(), "the source is out of reach");
      await page.click(".cm-line >> nth=0", { position: { x: 5, y: 5 } });
      await page.keyboard.press("End");
      await page.keyboard.type("<!-- typed -->");
      assert(await page.locator(".cm-line", { hasText: "<!-- typed -->" }).count() === 1, "the source beside the question takes no text");
      await question(page, words);
      await fromTab(phone, "Show preview");
      await (await question(phone, words)).tap();
      await ran(phone);
      await ran(page);
      phone.off("request", watch);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await ran(phone);
      await open(phone, asked, "two.html");
      await phone.keyboard.press("Control+Alt+KeyP");
      await shown(phone, "two.html");
      assert(!await phone.getByText(words).count(), "the second file asks");
    });

    await run("a project made again under its name asks again", async () => {
      await ran(page);
      await L.deleteProject(page, ASKED);
      await fill();
      await open(page, asked, "one.html");
      if (!await paneShown(page)) await page.keyboard.press("Control+Alt+KeyP");
      await question(page, words);
    });

    await run("phone: every link answers for itself, never the owner for a guest or a guest for the owner", async () => {
      const share = async (name) => {
        const made = await act(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `${name}${TAG}`, project: ASKED });
        const token = (made.text.match(/\/share\/([\w-]+)"/) || [])[1];
        assert(token, `no link: ${made.status}`);
        const context = await L.newMobile(browser);
        const guest = await context.newPage();
        L.wirePage(guest, bag);
        await open(guest, `/share/${token}${asked}`, "one.html");
        await guest.keyboard.press("Control+Alt+KeyP");
        return { guest, context };
      };
      const first = await share("one");
      await (await question(first.guest, words)).tap();
      await ran(first.guest);
      await first.guest.reload({ waitUntil: "domcontentloaded" });
      await ran(first.guest);
      await sleep(500);
      await question(page, words);
      await page.reload({ waitUntil: "domcontentloaded" });
      await (await question(page, words)).click();
      await ran(page);
      const second = await share("two");
      await question(second.guest, words);
      const style = new URL("one.css", frames(first.guest)[0].url()).href;
      assert((await page.request.get(style)).status() === 200, "the guest's file is not there");
      await (await question(second.guest, words)).tap();
      await ran(second.guest);
      const kept = () => JSON.parse(fs.readFileSync(`${process.env.STATE_DIR}/trust.json`, "utf8"));
      const guests = Object.keys(kept().guests);
      assert(guests.length === 2 && guests.every((id) => Object.keys(kept().guests[id]).join() === ASKED) && !!kept().owner[ASKED], JSON.stringify(kept()));
      for (const id of guests) await act(page, `/settings/sharing/${id}`, { form: "revoke" });
      assert((await page.request.get(style)).status() === 404, "the revoked link still opens files");
      await first.context.close();
      await second.context.close();
    });

    const elsewhere = async (target, base, dir, kind) => {
      await open(target, base, `${dir}page.html`);
      await target.keyboard.press("Control+Alt+KeyP");
      if (kind) await (await question(target, `Trust this ${kind}?`)).tap();
      const frame = await shown(target, `${dir}page.html`);
      await until("the style beside it", async () => await frame.evaluate(() => getComputedStyle(document.querySelector("h1")).color) === "rgb(1, 2, 3)");
      await target.reload({ waitUntil: "domcontentloaded" });
      await shown(target, `${dir}page.html`);
    };
    const PAGE = '<!doctype html><link rel="stylesheet" href="page.css"><h1>Here</h1>';

    await run("phone: an assistant's and a global trigger's files run the same way", async () => {
      await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
      const assistant = await act(page, "/assistants/new", { form: "new", coder: "claude" });
      assert(assistant.body.id, JSON.stringify(assistant));
      made.push([`/assistants/${assistant.body.id}`, { form: "delete" }]);
      const trigger = await act(page, "/triggers", { form: "new", name: `Html ${TAG}`, event: "cron", spec: "0 5 * * *", timezone: "UTC", task: "Say hello", coder: "claude", model: "cli" });
      assert(trigger.body.id, JSON.stringify(trigger));
      made.push(["/triggers", { form: "remove", id: trigger.body.id }]);
      for (const [base, dir, kind] of [[`/assistants/${assistant.body.id}/editor`, "assistant-files/", "assistant"], [`/triggers/${trigger.body.id}/editor`, "trigger-files/", "global trigger"]]) {
        await put(page, base, `${dir}page.html`, PAGE);
        await put(page, base, `${dir}page.css`, "h1 { color: rgb(1, 2, 3) }");
        await elsewhere(phone, base, dir, kind);
      }
    });

    await run("phone: a guest sees the page and its scripts never learn the link", async () => {
      await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
      await put(page, project, "page.html", PAGE);
      await put(page, project, "page.css", "h1 { color: rgb(1, 2, 3) }");
      const link = await act(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `html${TAG}`, project: PROJECT });
      const token = (link.text.match(/\/share\/([\w-]+)"/) || [])[1];
      assert(token, `no link: ${link.status}`);
      const context = await L.newMobile(browser);
      const guest = await context.newPage();
      L.wirePage(guest, bag);
      await elsewhere(guest, `/share/${token}${project}`, "", "project");
      const known = await frames(guest)[0].evaluate(() => [location.href, document.baseURI, document.referrer].join(" "));
      assert(!known.includes(token), "the page knows the link's token");
      await context.close();
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    for (const [url, fields] of made) await act(page, url, fields).catch(() => {});
    await L.deleteProject(page, ASKED).catch(() => {});
    await L.deleteProject(page, PROJECT);
  }
});
