const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// The share mark of an assistant a standing link opens (assistant_ctx_row.gohtml
// on its row, dc-share-mark in its head, GET /assistants/<id>/share-mark),
// chromium. Pages opened before the link and never reloaded show it: the
// assistant's on a desktop and a phone, its editor tab and the phone's sheet of
// the list. It comes once a link is made, read only or with Write, also while a
// turn runs, stays while another link opens the assistant, and goes when the
// entry is taken off, the link is revoked or it expires. The row's mark has a
// title and a label and stands in front of the coder's name, the head's leads
// to Settings > Sharing, and both fit a phone's screen. A guest never gets one.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME). It removes what it makes. It waits for a link of one minute to end, a
// run takes about 80 seconds.

const TAG = Date.now().toString(36).slice(-5);
const PROJECT = `mark${TAG}`;
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };

const postAs = (page, target, body) => page.evaluate(async ({ target, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(target, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { target, body });

const seen = (p, sel) => p.evaluate((s) => [...document.querySelectorAll(s)].some((el) => el.getClientRects().length > 0), sel);

L.runFeature("assistant-share-mark", async ({ browser, page, run, bag }) => {
  const fx = { links: [] };
  const row = (id) => `[data-assistant-instance="${id}"] [data-assistant-share-mark]`;
  const HEAD = "dc-share-mark [data-assistant-share]";
  const open = async (options, target) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...options });
    const p = await ctx.newPage();
    L.wirePage(p, bag);
    await L.login(p);
    await p.goto(`${BASE}${target}`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(p);
    await p.evaluate(() => { window.unreloaded = true; });
    return p;
  };
  const share = async (name, amount, resources) => {
    const res = await postAs(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", amount], ["unit", "minutes"], ...resources]);
    const at = res.text.match(/https:\/\/[^"<\s]+(\/share\/[\w-]+)/)?.[1];
    assert(at, `making ${name} answered ${res.status}`);
    const id = await page.evaluate(async (n) => {
      const html = await (await fetch("/settings/sharing")).text();
      return [...new DOMParser().parseFromString(html, "text/html").querySelectorAll("[data-share-row]")].find((el) => el.textContent.includes(n)).dataset.shareRow;
    }, `${name} ${TAG}`);
    const link = { id, at };
    fx.links.push(link);
    return link;
  };
  // marks waits until every open page shows the mark of the first assistant or
  // none of them does, the other assistant's never.
  const marks = async (want, when, ms = 8000) => {
    const surfaces = { "the desktop's head": [page, HEAD], "the desktop's row": [page, row(fx.a)], "the phone's head": [fx.phone, HEAD], "the phone's sheet": [fx.sheet, row(fx.a)], "the editor tab's head": [fx.tab, `dc-assistant[assistant-id="${fx.a}"] ${HEAD}`] };
    const end = Date.now() + ms;
    for (const [name, [p, sel]] of Object.entries(surfaces)) {
      while ((await seen(p, sel)) !== want) {
        assert(Date.now() < end, `${when}, ${name} ${want ? "shows no mark" : "still shows the mark"}`);
        await sleep(80);
      }
    }
    assert(!(await seen(page, row(fx.b))), `${when}, the other assistant is marked`);
    for (const p of [page, fx.phone, fx.sheet, fx.tab]) assert(await p.evaluate(() => window.unreloaded === true), `${when}, a page was loaded again`);
  };
  try {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    await L.createProject(page, PROJECT);
    for (const [key, title] of [["a", `shared helper with a rather long name ${TAG}`], ["b", `private ${TAG}`]]) {
      fx[key] = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await postAs(page, `/assistants/${fx[key]}`, { form: "rename", title });
    }
    await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
    await page.waitForSelector("dc-assistant[ready]", { timeout: 10000 });
    await page.evaluate(() => { window.unreloaded = true; });
    fx.phone = await open(PHONE, `/assistants/${fx.a}`);
    fx.sheet = await open(PHONE, `/assistants/${fx.a}`);
    await fx.sheet.tap('.dc-tabbar [data-ctx-area="assistants"]');
    await fx.sheet.waitForSelector(`dc-ctx-sheet [data-assistant-instance="${fx.a}"]`, { state: "visible", timeout: 10000 });
    fx.tab = await open({ viewport: { width: 1360, height: 900 } }, `/projects/${PROJECT}/editor`);

    await run("no link, no mark", async () => {
      await fx.tab.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      await fx.tab.keyboard.press("Control+i");
      await fx.tab.waitForSelector(`[data-editor-sheet-body] [data-asst-pick="${fx.a}"]`, { timeout: 10000 });
      await sleep(150);
      await L.openPicked(fx.tab, `[data-asst-pick="${fx.a}"]`);
      await fx.tab.waitForSelector(`dc-assistant[assistant-id="${fx.a}"]`, { state: "visible", timeout: 10000 });
      await sleep(600);
      await marks(false, "before a link");
    });

    await run("a read only link marks the assistant on every open page", async () => {
      fx.read = await share("Reader", "1", [["assistant", fx.a], ["project", PROJECT]]);
      fx.ends = Date.now() + 60000;
      await marks(true, "after a read only link");
    });

    await run("the row's mark has a title and a label in front of the coder's name, the head's leads to Sharing, and a phone's row fits", async () => {
      const read = await fx.sheet.evaluate((s) => {
        const mark = [...document.querySelectorAll(s)].find((el) => el.getClientRects().length);
        const line = mark.parentElement;
        const box = mark.closest("[data-assistant-instance]").getBoundingClientRect();
        return { icon: mark.classList.contains("ti-share"), title: mark.title, label: mark.getAttribute("aria-label"), words: line.textContent.trim(), first: line.firstElementChild === mark, right: box.right, tall: line.getClientRects().length === 1, over: document.documentElement.scrollWidth > innerWidth };
      }, row(fx.a));
      assert(read.icon && read.title === "On a shared link" && read.label === "Shared link" && read.first && read.words.startsWith("Claude ·"), `the row's mark reads ${JSON.stringify(read)}`);
      assert(read.right <= 390 && read.tall && !read.over, `the phone's row runs over: ${JSON.stringify(read)}`);
      const head = await fx.phone.locator(HEAD).evaluate((el) => ({ href: el.getAttribute("href"), title: el.title, label: el.getAttribute("aria-label"), right: el.closest(".dc-work-head").lastElementChild.getBoundingClientRect().right }));
      assert(head.href === "/settings/sharing" && head.title === "On a shared link" && head.label === "Open Sharing" && head.right <= 390, `the head's mark reads ${JSON.stringify(head)}`);
    });

    await run("a guest gets no mark, not on the page, the list or by hand", async () => {
      const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE });
      const gp = await ctx.newPage();
      L.wirePage(gp, bag);
      await gp.goto(`${BASE}${fx.read.at}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await gp.waitForSelector("[data-share-log]", { state: "attached", timeout: 10000 });
      await sleep(400);
      assert(!(await gp.$("dc-share-mark, [data-assistant-share], [data-assistant-share-mark]")), "the guest's page carries a mark");
      const list = await gp.evaluate(async (at) => (await fetch(at)).text(), `${fx.read.at}/ctx/assistants?path=/assistants/${fx.a}`);
      const hand = await gp.evaluate(async (at) => (await fetch(at)).status, `${fx.read.at}/assistants/${fx.a}/share-mark`);
      assert(list.includes(fx.a) && !list.includes("share-mark") && hand === 404, `the guest's list or a request by hand (${hand}) names the mark`);
      await ctx.close();
    });

    await run("with a second link the mark outlasts the end of the first, which writes nothing, and goes with the entry taken off, also while a turn runs", async () => {
      await postAs(page, `/assistants/${fx.a}`, { form: "message", message: "SLOW" });
      await page.waitForFunction(() => document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 10000 });
      fx.write = await share("Writer", "30", [["assistant", fx.a], ["grant:write", fx.a], ["project", PROJECT]]);
      const dropped = await postAs(page, `/settings/sharing/${fx.write.id}?modal=1`, [["form", "save"], ["resource", `project:${PROJECT}`], ["resource", `assistant:${fx.a}`], ["drop", `assistant:${fx.a}`]]);
      assert(dropped.status < 400, `the save answered ${dropped.status}`);
      await sleep(500);
      await marks(true, "with the first link still standing");
      assert(Date.now() < fx.ends, "the first link ended before the check");
      await marks(false, "after the first link expired", fx.ends + 5000 - Date.now());
      const added = await postAs(page, `/settings/sharing/${fx.write.id}?modal=1`, [["form", "save"], ["resource", `project:${PROJECT}`], ["assistant", fx.a], ["grant:write", fx.a]]);
      assert(added.status < 400, `the save answered ${added.status}`);
      await marks(true, "after the assistant joined a link with Write, a turn running");
      await postAs(page, `/settings/sharing/${fx.write.id}`, { form: "revoke" });
      await marks(false, "after the revoke, a turn running");
      assert(await page.evaluate(() => document.querySelector("dc-assistant").hasAttribute("running")), "the turn ended before the checks");
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const link of fx.links) await postAs(page, `/settings/sharing/${link.id}`, { form: "revoke" }).catch(() => {});
    for (const id of [fx.a, fx.b].filter(Boolean)) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    await L.deleteProject(page, PROJECT).catch(() => {});
  }
});
