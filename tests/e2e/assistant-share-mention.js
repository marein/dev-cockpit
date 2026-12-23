const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// @ and / in the message box of a guest whose link grants Write
// (dc-file-mention and dc-skill-mention in share_composer.gohtml, the GETs
// /share/<token>/mention/projects, /mention/files and
// /assistants/<id>/skills), chromium, the guest on a phone and once on a
// desktop. @ lists only the link's projects, a picked one its folders and
// files, tapped and inserted as on the owner's page. A hand built request
// reaches no other project. / lists what the owner's box lists on that
// assistant. A sent skill is the first thing the assistant reads, the coder's
// own /clear stays text after the line that names the link. A project taken off
// the link is gone at the next @, one put on it shows without a reload. On a
// link without a project no popup opens and every key stays the box's. Without
// Write, once it is taken away and once the link ended neither answers.
// Templates, model picks and speech stay the owner's.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME), its scratch directory mounted at its own host path (AUX_DIR, with
// home/ and projects/ below), where the runner puts files and a skill. It
// removes what it makes. Under a minute.

const AUX = process.env.AUX_DIR || "/tmp/dcsmn";
const TAG = Date.now().toString(36).slice(-5);
const [SHOP, BLOG, HIDDEN] = ["shop", "blog", "hidden"].map((name) => `${name}${TAG}`);
const SKILL = `review-${TAG}`;
const DENIED = "The link does not let you write to this assistant.";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const BOX = "[data-share-input]";

const postAs = (page, target, body) => page.evaluate(async ({ target, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(target, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { target, body });

const ask = (page, target) => page.evaluate(async (at) => {
  const res = await fetch(at, { headers: { Accept: "application/json" } });
  return { status: res.status, text: await res.text() };
}, target);

const popup = (p, kind) => p.evaluate((k) => {
  const panel = document.querySelector(`[data-${k}-panel]`);
  const shown = !!panel && panel.getClientRects().length > 0;
  const text = (row, sel) => row.querySelector(sel)?.textContent.trim() || "";
  return {
    shown,
    rows: shown ? [...panel.querySelectorAll('[role="option"]')].map((row) => row.dataset.projectName || text(row, "[data-mention-name]") || text(row, "[data-skill-name]")) : [],
    note: shown ? panel.querySelector("[data-mention-note], [data-skill-note]")?.textContent || "" : "",
    count: shown ? panel.querySelector("[data-mention-count], [data-skill-count]").textContent : "",
    value: document.querySelector("[data-share-input], [data-assistant-input]")?.value,
  };
}, kind);

async function until(p, kind, holds, what) {
  const end = Date.now() + 8000;
  let seen;
  do {
    seen = await popup(p, kind);
    if (holds(seen)) return seen;
    await sleep(60);
  } while (Date.now() < end);
  throw new Error(`${what}: ${JSON.stringify(seen)}`);
}

L.runFeature("assistant-share-mention", async ({ browser, page, run, bag }) => {
  const fx = { links: [] };
  const guest = async (link, id, options = PHONE) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1360, height: 900 }, ...options });
    const p = await ctx.newPage();
    L.wirePage(p, bag);
    await p.goto(`${link.url}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await p.waitForSelector(BOX, { state: "visible", timeout: 10000 });
    await p.waitForFunction(() => document.querySelector("dc-file-mention")?.ac && document.querySelector("dc-skill-mention")?.ac, null, { timeout: 10000 });
    return p;
  };
  const share = async (name, resources) => {
    const res = await postAs(page, "/settings/sharing/new?modal=1", [["name", `${name} ${TAG}`], ["amount", "1"], ["unit", "hours"], ...resources]);
    const url = res.text.match(/https:\/\/[^"<\s]+(\/share\/[\w-]+)/)?.[1];
    assert(url, `making ${name} answered ${res.status}`);
    const rows = await page.evaluate(async () => (await fetch("/settings/sharing")).text());
    const id = await page.evaluate(([html, n]) => [...new DOMParser().parseFromString(html, "text/html").querySelectorAll("[data-share-row]")].find((row) => row.textContent.includes(n)).dataset.shareRow, [rows, `${name} ${TAG}`]);
    const link = { id, url: BASE + url, at: url };
    fx.links.push(link);
    return link;
  };
  const save = async (link, fields) => {
    const res = await postAs(page, `/settings/sharing/${link.id}?modal=1`, [["form", "save"], ...fields]);
    assert(res.status < 400, `the save answered ${res.status} ${res.text.slice(0, 200)}`);
  };
  const clear = async (p) => {
    await p.keyboard.press("Escape");
    await p.fill(BOX, "");
  };
  try {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await dismissUpdate(page);
    for (const name of [SHOP, BLOG, HIDDEN]) {
      fs.mkdirSync(path.join(AUX, "projects", name, "docs", "deep"), { recursive: true });
      fs.writeFileSync(path.join(AUX, "projects", name, "README.md"), "x\n");
      fs.writeFileSync(path.join(AUX, "projects", name, "docs", "plan.md"), "x\n");
    }
    const skill = path.join(AUX, "home", ".claude", "skills", SKILL);
    fs.mkdirSync(skill, { recursive: true });
    fs.writeFileSync(path.join(skill, "SKILL.md"), `---\nname: ${SKILL}\ndescription: Reads the diff\n---\nbody\n`);
    for (const key of ["a", "b"]) {
      const made = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text);
      fx[key] = made.id;
      await postAs(page, `/assistants/${made.id}`, { form: "rename", title: `${key} ${TAG}` });
    }
    fx.link = await share("Anna", [["project", SHOP], ["project", BLOG], ["assistant", fx.a], ["assistant", fx.b], ["grant:write", fx.a]]);
    fx.gp = await guest(fx.link, fx.a);

    await run("@ on the guest's phone lists the link's projects alone, taps walk to a file and its path lands in the box", async () => {
      const gp = fx.gp;
      await gp.tap(BOX);
      await gp.keyboard.type("see @");
      const first = await until(gp, "mention", (s) => s.rows.length, "@ lists nothing");
      assert(first.rows.join() === [BLOG, SHOP].join(), `@ lists ${first.rows}`);
      const box = await gp.locator("[data-mention-panel]").boundingBox();
      const form = await gp.locator("[data-share-composer]").boundingBox();
      assert(box.x >= 0 && box.x + box.width <= 390 && box.y >= 0 && box.y + box.height <= form.y + 1, `the popup stands at ${JSON.stringify(box)} over ${JSON.stringify(form)}`);
      await gp.tap(`[data-mention-list] [data-project-name="${SHOP}"]`);
      await until(gp, "mention", (s) => s.rows.includes("README.md") && s.rows.includes("docs/") && s.value === `see @${SHOP}/`, "the project's files");
      await gp.tap('[data-mention-list] [data-mention-walk="docs"]');
      await until(gp, "mention", (s) => s.rows.includes("plan.md") && s.value === `see @${SHOP}/docs/`, "the folder's files");
      await gp.tap('[data-mention-list] [data-mention-ref$="/docs/plan.md"]');
      const done = await until(gp, "mention", (s) => !s.shown, "the popup stays after a pick");
      assert(done.value === `see ${path.join(AUX, "projects", SHOP, "docs", "plan.md")} `, `the box reads ${done.value}`);
      await gp.tap("[data-share-send]");
      await gp.waitForFunction((name) => [...document.querySelectorAll('[data-role="user"] a')].some((a) => a.getAttribute("href").includes(`/projects/${name}/editor?file=docs`)), SHOP, { timeout: 10000 });
    });

    await run("a filter names no other project, and neither does a request built by hand", async () => {
      const gp = fx.gp;
      await gp.tap(BOX);
      await gp.keyboard.type(`@${HIDDEN}`);
      const seen = await until(gp, "mention", (s) => s.note.startsWith("No project matches"), "a foreign project's name");
      assert(!seen.rows.length, `it offers ${seen.rows}`);
      await clear(gp);
      const at = `${fx.link.at}/mention`;
      const rows = await ask(gp, `${at}/projects?assistant=${fx.a}`);
      assert(rows.status === 200 && !rows.text.includes(HIDDEN), "the rows name a foreign project");
      const missing = await ask(gp, `${at}/files?assistant=${fx.a}&q=&project=nothing${TAG}`);
      for (const name of [HIDDEN, `../${HIDDEN}`, `${SHOP}/../${HIDDEN}`]) {
        const res = await ask(gp, `${at}/files?assistant=${fx.a}&q=&project=${encodeURIComponent(name)}`);
        assert(res.status === 404 && res.text === missing.text, `${name} answered ${res.status} ${res.text}`);
      }
    });

    await run("/ lists what the owner's box lists, and a tap puts the skill in", async () => {
      const gp = fx.gp;
      await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await page.waitForSelector("dc-assistant[ready]", { timeout: 10000 });
      await page.focus("[data-assistant-input]");
      await page.keyboard.type("/");
      const owner = await until(page, "skill", (s) => s.rows.length, "the owner's list");
      await page.keyboard.press("Escape");
      await page.keyboard.press("Backspace");
      await gp.tap(BOX);
      await gp.keyboard.type("/");
      const seen = await until(gp, "skill", (s) => s.rows.length, "the guest's list");
      assert(seen.rows.join() === owner.rows.join() && seen.rows.includes(`/${SKILL}`), `the guest reads ${seen.rows}, the owner ${owner.rows}`);
      await gp.tap(`[data-skill-list] [data-skill-name="${SKILL}"]`);
      const done = await until(gp, "skill", (s) => !s.shown, "the list stays after a pick");
      assert(done.value === `/${SKILL} `, `the box reads ${done.value}`);
      assert(!(await gp.$("[data-template-open], [data-assistant-talk-hint], dc-template-picker")), "an owner's control stands at the guest's box");
    });

    await run("a sent skill is the first thing the assistant reads, the coder's own /clear stays text after the line that names the link", async () => {
      const gp = fx.gp;
      const prompt = async (send, start) => {
        await send();
        await gp.waitForFunction((s) => { const m = [...document.querySelectorAll("[data-assistant-message]")]; return m.at(-1)?.dataset.state === "complete" && m.at(-2)?.textContent.includes(s); }, start, { timeout: 15000 });
        return page.evaluate(async (id) => (await fetch(`/assistants/${id}/media/assistant-files/prompt.txt`, { cache: "no-store" })).text(), fx.a);
      };
      const from = `From a shared link, by "Anna ${TAG}", who speaks as the user.`;
      const skilled = await prompt(async () => { await gp.keyboard.type("SHOW_PROMPT it"); await gp.tap("[data-share-send]"); }, `/${SKILL} SHOW_PROMPT it`);
      assert(skilled.startsWith(`/${SKILL} SHOW_PROMPT it\n\n${from}`), `the skill's prompt reads ${JSON.stringify(skilled.slice(0, 300))}`);
      const plain = await prompt(async () => { await gp.fill(BOX, "/clear SHOW_PROMPT"); await gp.tap("[data-share-send]"); }, "/clear SHOW_PROMPT");
      assert(plain.startsWith(from) && plain.includes("\n\n/clear SHOW_PROMPT"), `a command's prompt reads ${JSON.stringify(plain.slice(0, 300))}`);
    });

    await run("on a desktop the arrows and Enter pick, and Enter sends only once the popup is gone", async () => {
      const dp = await guest(fx.link, fx.a, {});
      await dp.focus(BOX);
      await dp.keyboard.type("@");
      await until(dp, "mention", (s) => s.rows.length === 2, "@ on the desktop");
      await dp.keyboard.press("ArrowDown");
      await dp.keyboard.press("Enter");
      await until(dp, "mention", (s) => s.value === `@${SHOP}/` && s.rows.includes("README.md"), "Enter on a project");
      await dp.keyboard.type("plan");
      await until(dp, "mention", (s) => s.rows.join() === "plan.md", "the filter");
      await dp.keyboard.press("Tab");
      const file = `${path.join(AUX, "projects", SHOP, "docs", "plan.md")} `;
      await until(dp, "mention", (s) => !s.shown && s.value === file, "Tab on a file");
      await dp.keyboard.type("MAGIC");
      await dp.keyboard.press("Enter");
      await dp.waitForFunction((s) => !document.querySelector(s).value, BOX, { timeout: 8000 });
      await dp.context().close();
    });

    await run("a project taken off the link is gone at the next @, one put on it shows, both without a reload", async () => {
      const gp = fx.gp;
      const keep = [["resource", `assistant:${fx.a}`], ["resource", `assistant:${fx.b}`], ["grant:write", fx.a]];
      await save(fx.link, [["resource", `project:${SHOP}`], ["drop", `project:${SHOP}`], ["resource", `project:${BLOG}`], ...keep]);
      await gp.tap(BOX);
      await gp.keyboard.type("@");
      await until(gp, "mention", (s) => s.rows.join() === BLOG, "after the project left");
      await clear(gp);
      const res = await ask(gp, `${fx.link.at}/mention/files?assistant=${fx.a}&q=&project=${SHOP}`);
      assert(res.status === 404, `the project off the link answered ${res.status}`);
      await save(fx.link, [["project", SHOP], ["resource", `project:${BLOG}`], ...keep]);
      await gp.keyboard.type("@");
      await until(gp, "mention", (s) => s.rows.join() === [BLOG, SHOP].join(), "after the project came back");
      await clear(gp);
    });

    await run("on a link without projects @ shows nothing and every key stays the box's, until a project joins", async () => {
      const link = await share("Bare", [["assistant", fx.a], ["grant:write", fx.a]]);
      const gp = await guest(link, fx.a);
      await gp.evaluate(() => {
        window.popups = 0;
        const panel = document.querySelector("[data-mention-panel]");
        new MutationObserver(() => { if (!panel.hidden) window.popups += 1; }).observe(panel, { attributes: true });
      });
      await gp.tap(BOX);
      await gp.keyboard.type("@");
      await gp.keyboard.press("Enter");
      await gp.keyboard.type("mail @anna now");
      await sleep(500);
      assert(await gp.inputValue(BOX) === "@\nmail @anna now", `the box reads ${JSON.stringify(await gp.inputValue(BOX))}`);
      assert(await gp.evaluate(() => window.popups) === 0, "a popup opened with nothing to offer");
      await save(link, [["project", SHOP], ["resource", `assistant:${fx.a}`], ["grant:write", fx.a]]);
      await gp.waitForFunction((name) => !!document.querySelector(`[data-mention-projects] [data-project-name="${name}"]`), SHOP, { timeout: 8000 });
      await gp.fill(BOX, "");
      await gp.keyboard.type("@");
      await until(gp, "mention", (s) => s.rows.join() === SHOP, "after a project joined");
      await gp.context().close();
    });

    await run("without Write neither answers, on the other assistant, on an open page after the grant went and after the link ended", async () => {
      const gp = fx.gp;
      const paths = (id) => [`/mention/projects?assistant=${id}`, `/mention/files?assistant=${id}&q=&project=${SHOP}`, `/assistants/${id}/skills`];
      for (const target of paths(fx.b)) {
        const res = await ask(gp, fx.link.at + target);
        assert(res.status === 403 && res.text.includes(DENIED), `${target} answered ${res.status} ${res.text}`);
      }
      await save(fx.link, [["resource", `project:${SHOP}`], ["resource", `project:${BLOG}`], ["resource", `assistant:${fx.a}`], ["resource", `assistant:${fx.b}`]]);
      for (const target of paths(fx.a)) {
        const res = await ask(gp, fx.link.at + target);
        assert(res.status === 403 && res.text.includes(DENIED), `${target} answered ${res.status} after the grant went`);
      }
      for (const [key, kind] of [["@", "mention"], ["/", "skill"]]) {
        await gp.fill(BOX, "");
        await gp.tap(BOX);
        await gp.keyboard.type(key);
        const seen = await until(gp, kind, (s) => s.note === DENIED, `${key} after the grant went`);
        assert(!seen.rows.length && !seen.count, `${key} still offers ${seen.rows} and counts ${seen.count}`);
        await gp.keyboard.press("Enter");
        assert((await gp.inputValue(BOX)) === `${key}\n`, `Enter after ${key} is swallowed`);
      }
      const ended = await guest(await share("Ends", [["project", SHOP], ["assistant", fx.a], ["grant:write", fx.a]]), fx.a);
      await postAs(page, `/settings/sharing/${fx.links.at(-1).id}`, { form: "revoke" });
      for (const [key, kind, words] of [["@", "mention", "The projects could not be loaded."], ["/", "skill", "The skills could not be loaded."]]) {
        await ended.fill(BOX, "");
        await ended.tap(BOX);
        await ended.keyboard.type(key);
        await until(ended, kind, (s) => s.note === words && !s.rows.length, `${key} after the link ended`);
      }
      await ended.context().close();
      await gp.reload({ waitUntil: "domcontentloaded" });
      assert(!(await gp.$("dc-file-mention, dc-skill-mention")), "a read only page carries the popups");
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" }).catch(() => {});
    for (const link of fx.links) await postAs(page, `/settings/sharing/${link.id}`, { form: "revoke" }).catch(() => {});
    for (const id of [fx.a, fx.b].filter(Boolean)) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
    for (const name of [SHOP, BLOG, HIDDEN]) fs.rmSync(path.join(AUX, "projects", name), { recursive: true, force: true });
    fs.rmSync(path.join(AUX, "home", ".claude", "skills", SKILL), { recursive: true, force: true });
  }
});
