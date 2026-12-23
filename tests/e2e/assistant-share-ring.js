const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// The context ring beside the message box of a guest whose link grants Write
// (dc-assistant-picks and @dc/assistant-ring on dc-share-chat, POST
// /share/<token>/assistants/<id> with form=model and form=compact), chromium,
// the owner on a desktop, a guest and a second link's guest on phones. The
// ring wears the coder's icon and the owner's colors and moves after each
// answer on every page. Its menu picks the Chat, Checks and Triggers models and
// their efforts, each change shows on the other pages without a reload and two
// changed at once both hold, a name the guest types stays out of the list of
// every other assistant, also after the owner's next save, and a level the
// coder refuses is refused at the pick. Compact asks, runs, waits its turn and
// is off before the first answer and while one runs, only the guest who
// started it and the owner may stop it, and nobody reads You for a stop of
// somebody else. Without Write no ring, no pick and no frame of one reaches
// the page, and a hand built request is refused. With Write taken away or the
// link revoked a change is refused in a sentence and the menu goes back to the
// picks it showed before. The box fits a phone of 390px with the ring and the
// stop beside it.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME). It removes what it makes. Under a minute.

const TAG = Date.now().toString(36).slice(-5);
const GUEST = `Anna with a long name ${TAG}`;
const OWN = `typed-${TAG}`;
const DENIED = "The link does not let you write to this assistant.";
const GONE = "This conversation is no longer shared.";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const TOGGLE = "dc-assistant-picks > button";
const MENU = "dc-assistant-picks .dc-model-menu.show";

const postAs = (page, path, body) => page.evaluate(async ({ path, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { path, body });

async function until(read, holds, what, ms = 15000) {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await read();
    if (holds(seen)) return seen;
    await sleep(100);
  } while (Date.now() < end);
  throw new Error(`${what}: ${JSON.stringify(Array.isArray(seen) ? seen.slice(-4) : seen)}`);
}

const thread = (p) => p.$$eval("[data-assistant-message]", (els) => els.map((el) => ({
  id: el.dataset.messageId, role: el.dataset.role, state: el.dataset.state,
  line: el.querySelector("[data-assistant-compact-line]")?.textContent.trim() || "",
  text: el.querySelector("[data-assistant-text]")?.innerText.trim() || "",
})));

// ring reads the ring and its menu by what shows.
const ring = (p) => p.evaluate(() => {
  const seen = (node) => Boolean(node?.getClientRects().length);
  const texts = (sel) => [...document.querySelectorAll(sel)].filter(seen).map((n) => n.textContent.trim()).join(" ");
  const svg = document.querySelector("[data-assistant-ring]");
  const compact = document.querySelector("button[data-assistant-compact]");
  return svg && {
    fill: parseInt(svg.querySelector("[data-assistant-ring-fill]").getAttribute("stroke-dasharray"), 10),
    color: getComputedStyle(svg.querySelector("[data-assistant-ring-fill]")).stroke,
    dashed: svg.hasAttribute("data-assistant-ring-pending"),
    icon: seen(document.querySelector("[data-assistant-ring-icon]")),
    label: svg.closest("button").getAttribute("aria-label"),
    context: texts("[data-assistant-context-line] > span"),
    compact: Boolean(compact) && !compact.disabled,
    hint: texts("[data-assistant-compact-hint] > span"),
  };
});

const picks = (p) => p.evaluate(() => Object.fromEntries([...document.querySelectorAll("[data-assistant-models] select")].map((s) => [s.id.replace("assistant-new-", ""), s.value])));
const select = (p, name, value) => p.selectOption(`#assistant-new-${name}`, value);
const picked = (p, name, value, what) => until(() => picks(p), (seen) => seen[name] === value, what);

async function menu(p, open) {
  if (Boolean(await p.$(MENU)) !== open) await p.click(TOGGLE);
  await p.waitForSelector(MENU, { state: open ? "visible" : "detached" });
}

async function compact(p, confirm = true) {
  await menu(p, true);
  await p.tap("[data-assistant-compact]");
  const ask = p.locator(".swal2-popup:not(.swal2-toast)");
  await ask.waitFor({ state: "visible" });
  const asked = await ask.innerText();
  assert(asked.includes("Compact this conversation?") && asked.includes("It costs about one answer and cannot be undone."), `it asks ${asked}`);
  await sleep(150);
  await p.tap(confirm ? ".swal2-confirm" : ".swal2-cancel");
  await ask.waitFor({ state: "detached" });
}

const toast = (p, words) => p.locator(".toast", { hasText: words }).last().waitFor({ state: "visible" });

L.runFeature("assistant-share-ring", async ({ browser, page, run, bag }) => {
  const fx = { links: [], ids: [] };
  const make = async (coder) => {
    const id = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder })).text).id;
    fx.ids.push(id);
    return id;
  };
  const rows = () => page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow));
  const link = async (name, ids, write) => {
    const before = await rows();
    const made = await postAs(page, "/settings/sharing/new?modal=1", [["name", name], ["amount", "1"], ["unit", "hours"], ...ids.map((id) => ["assistant", id]), ...write.map((id) => ["grant:write", id])]);
    const url = made.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)?.[0];
    assert(url, `making ${name} answered ${made.status}`);
    const it = { id: (await rows()).find((id) => !before.includes(id)), at: new URL(url).pathname };
    fx.links.push(it);
    return it;
  };
  const guest = async (it, id) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE });
    const p = await ctx.newPage();
    p.setDefaultTimeout(10000);
    L.wirePage(p, bag);
    await p.goto(`${BASE}${it.at}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await p.waitForFunction(() => customElements.get("dc-share-chat"));
    return p;
  };
  const say = async (p, words) => {
    await menu(p, false);
    await p.fill("[data-share-input]", words);
    await p.tap("[data-share-send]");
    await p.waitForFunction(() => document.querySelector("[data-share-input]").value === "");
  };
  const answered = async (p, words) => {
    const count = (await thread(p)).filter((m) => m.role === "assistant").length;
    await say(p, words);
    return (await until(() => thread(p), (seen) => seen.filter((m) => m.role === "assistant").length > count && seen.at(-1).state === "complete", `the answer to ${words}`)).at(-1);
  };
  const grant = (write) => postAs(page, `/settings/sharing/${fx.anna.id}?modal=1`, [["form", "save"], ...[fx.a, fx.b, fx.codex].map((id) => ["resource", `assistant:${id}`]), ...write.map((id) => ["grant:write", id])]);
  try {
    await run("the ring stands beside the box under Write alone, empty and without a compaction before the first answer", async () => {
      await dismissUpdate(page);
      [fx.a, fx.b, fx.codex] = [await make("claude"), await make("claude"), await make("codex")];
      [fx.anna, fx.twin] = [await link(GUEST, [fx.a, fx.b, fx.codex], [fx.a, fx.codex]), await link("Bert", [fx.a], [fx.a])];
      await page.goto(`${BASE}/assistants/${fx.a}`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      [fx.gp, fx.tp, fx.rp] = [await guest(fx.anna, fx.a), await guest(fx.twin, fx.a), await guest(fx.anna, fx.b)];
      await menu(fx.gp, true);
      const got = await ring(fx.gp);
      assert(got.icon && got.fill === 0 && !got.compact && got.hint === "Possible after the first answer." && got.context === "", `the ring reads ${JSON.stringify(got)}`);
      assert(!(await fx.gp.$("dc-assistant-picks a, dc-assistant-picks [data-assistant-new]")), "the menu leads somewhere");
      assert(await ring(fx.rp) === null && !(await fx.rp.$("dc-assistant-picks, [data-assistant-models], [data-assistant-compact]")), "the ring stands without Write");
      const kinds = await fx.rp.evaluate(() => new Promise((resolve) => {
        const kinds = [];
        const source = new EventSource(document.querySelector("dc-share-chat").getAttribute("stream-url"));
        source.addEventListener("assistant", (event) => kinds.push(JSON.parse(event.data).kind));
        setTimeout(() => { source.close(); resolve(kinds); }, 1500);
      }));
      assert(kinds.includes("pins") && !kinds.includes("models"), `the stream without Write carries ${kinds}`);
      for (const form of ["model", "compact"]) {
        const res = await postAs(fx.rp, `${fx.anna.at}/assistants/${fx.b}`, { form, model: "opus" });
        assert(res.status === 403 && res.text.includes(DENIED), `form=${form} answered ${res.status} ${res.text}`);
      }
    });

    await run("the box fits 390px with the ring and the stop beside it, one line high under a long name", async () => {
      await say(fx.gp, "SLOW");
      await fx.gp.waitForSelector("[data-share-stop]", { state: "visible" });
      const got = await fx.gp.evaluate(() => {
        const form = document.querySelector("[data-share-composer]");
        const box = (sel) => form.querySelector(sel).getBoundingClientRect();
        const row = ["dc-assistant-picks", "[data-assistant-attach]", "[data-share-input]", "[data-share-send]", "[data-share-stop]"].map((sel) => box(sel));
        return { apart: row.every((r, i) => !i || r.left >= row[i - 1].right), right: row.at(-1).right, page: document.documentElement.scrollWidth, width: row[2].width, height: row[2].height, button: row[3].height };
      });
      assert(got.apart && got.right <= 390 && got.page <= 390 && got.width > 150 && got.height <= got.button + 2, `the row measures ${JSON.stringify(got)}`);
      await menu(fx.gp, true);
      assert((await ring(fx.gp)).hint === "Possible once the assistant is done.", "the compaction is not off while a turn runs");
      await menu(fx.gp, false);
      await fx.gp.tap("[data-share-stop]");
      await until(() => thread(fx.gp), (seen) => seen.at(-1).state === "cancelled", "the stop");
    });

    await run("the ring moves after each answer on every page, in the owner's colors", async () => {
      const { gp, tp } = fx;
      await answered(gp, "MAGIC");
      for (const p of [gp, tp, page]) await until(() => ring(p), (r) => r.fill === 68 && r.label === "This assistant's models. Context 68 percent" && r.compact, "68 percent");
      await answered(gp, "CONTEXT_HIGH");
      const [theirs, owners] = await Promise.all([gp, page].map((p) => until(() => ring(p), (r) => r.fill === 96, "96 percent")));
      assert(theirs.color === owners.color && theirs.color !== "rgb(0, 0, 0)", `the colors are ${theirs.color} and ${owners.color}`);
      await menu(gp, true);
      assert((await ring(gp)).context === "Context 96 percent full.", "the menu does not say how full it is");
    });

    await run("the guest's and the owner's picks show on every page without a reload, the turn runs on them", async () => {
      const { gp, tp } = fx;
      await select(gp, "model-chat", "opus");
      await toast(gp, "Chat, checks and triggers on opus.");
      await select(gp, "effort-chat", "high");
      await Promise.all([page, tp].map((p) => until(() => picks(p), (s) => s["model-chat"] === "opus" && s["effort-chat"] === "high", "the guest's pick")));
      await menu(page, true);
      await select(page, "model-check", "haiku");
      await Promise.all([gp, tp].map((p) => picked(p, "model-check", "haiku", "the owner's pick")));
      await menu(page, false);
      const turn = await answered(gp, "MODEL");
      assert(turn.text === "model: opus", `the turn answers ${turn.text}`);
    });

    await run("two picks made at once both hold", async () => {
      const { gp, tp } = fx;
      await Promise.all([menu(gp, true), menu(tp, true)]);
      const path = `**/assistants/${fx.a}`;
      for (const p of [gp, tp]) {
        await p.route(path, async (route) => {
          if (route.request().method() === "POST") await sleep(400);
          await route.continue();
        });
      }
      await Promise.all([select(gp, "effort-check", "low"), select(tp, "effort-trigger", "max")]);
      await until(() => picks(page), (s) => s["effort-check"] === "low" && s["effort-trigger"] === "max", "both picks");
      await Promise.all([gp, tp].map((p) => p.unroute(path)));
    });

    await run("a name the guest types holds for this assistant and enters no list, not by the owner's next save either", async () => {
      const { gp } = fx;
      await select(gp, "model-trigger", { label: "Other…" });
      await gp.keyboard.type(OWN);
      await gp.keyboard.press("Enter");
      await picked(page, "model-trigger", OWN, "the typed name");
      await menu(page, true);
      await select(page, "model-check", "sonnet");
      await picked(gp, "model-check", "sonnet", "the owner's save");
      await menu(page, false);
      const listed = await page.evaluate(async () => JSON.stringify(await (await fetch("/assistants/models?coder=claude", { headers: { Accept: "application/json" } })).json()));
      assert(listed.includes("opus") && !listed.includes(OWN), "the typed name is in the coder's list");
    });

    await run("a level the coder does not take is refused at the pick, the next pick completes it", async () => {
      const p = await guest(fx.anna, fx.codex);
      await menu(p, true);
      await select(p, "effort-chat", "ultra");
      await toast(p, "Chat: Codex takes an effort only with a model");
      await select(p, "model-chat", "gpt-fake-luna");
      await toast(p, "Chat: gpt-fake-luna takes the effort levels minimal, low, medium, high, xhigh, max.");
      await select(p, "model-chat", "gpt-fake-sol");
      await toast(p, "Chat, checks and triggers on gpt-fake-sol at ultra effort.");
      await p.context().close();
    });

    await run("the guest compacts after the owner's question, a message waits for it", async () => {
      const { gp, tp } = fx;
      await answered(gp, "COMPACT_LONG");
      const count = (await thread(gp)).length;
      await compact(gp, false);
      await sleep(400);
      assert((await thread(gp)).length === count, "a cancelled question compacted");
      await compact(gp);
      for (const p of [gp, tp, page]) await until(() => thread(p), (seen) => seen.at(-1).line === "Compacting the conversation…", "the running compaction");
      for (const p of [gp, page]) {
        await menu(p, true);
        const got = await ring(p);
        assert(!got.compact && got.hint === "Possible once the assistant is done.", `the menu reads ${JSON.stringify(got)}`);
        await menu(p, false);
      }
      for (const p of [gp, tp, page]) await until(() => ring(p), (r) => r.dashed && r.compact && r.label.includes("Compacted, the next answer shows how full the context is."), "the dashed ring", 20000);
      await answered(gp, "MAGIC");
      for (const p of [gp, page]) await until(() => ring(p), (r) => !r.dashed && r.fill === 68, "the ring after the next answer");
    });

    await run("only the guest who started a compaction and the owner stop it, and the owner reads who did", async () => {
      const { gp, tp } = fx;
      const start = async () => {
        await answered(gp, "COMPACT_LONG");
        await compact(gp);
        return (await until(() => thread(gp), (seen) => seen.at(-1).line === "Compacting the conversation…", "the compaction")).at(-1).id;
      };
      const reads = (p, id, words) => until(() => thread(p), (seen) => seen.find((m) => m.id === id)?.line === words, words);
      const first = await start();
      await gp.waitForSelector("[data-share-stop]", { state: "visible" });
      assert(!(await tp.isVisible("[data-share-stop]")), "the other guest may stop it");
      const forged = await postAs(tp, `${fx.twin.at}/assistants/${fx.a}`, { form: "cancel", message_id: first });
      assert(forged.status === 400 && forged.text.includes("You can only stop a compaction you started."), `the forged stop answered ${forged.status} ${forged.text}`);
      await gp.tap("[data-share-stop]");
      await Promise.all([reads(page, first, `${GUEST} stopped the compaction.`), reads(gp, first, "The compaction was stopped."), reads(tp, first, "The compaction was stopped.")]);
      const second = await start();
      await page.click("[data-assistant-cancel]");
      await Promise.all([reads(page, second, "You stopped the compaction."), reads(gp, second, "The compaction was stopped.")]);
    });

    await run("with Write taken away a pick and a compaction are refused, the menu goes back to the picks it showed and the stream carries none", async () => {
      const { gp } = fx;
      await menu(gp, true);
      const held = await picks(gp);
      assert((await grant([])).status < 400, "taking Write away failed");
      await postAs(page, `/assistants/${fx.a}`, { form: "model", check_model: "fable" });
      await picked(page, "model-check", "fable", "the owner's pick");
      await sleep(400);
      assert((await picks(gp))["model-check"] === held["model-check"], "the owner's pick reached a guest without Write");
      await select(gp, "model-chat", "haiku");
      await toast(gp, DENIED);
      assert(JSON.stringify(await picks(gp)) === JSON.stringify(held), `the menu shows ${JSON.stringify(await picks(gp))}`);
      const count = (await thread(gp)).length;
      await compact(gp);
      await sleep(500);
      assert((await thread(gp)).length === count && (await ring(gp)).compact, "a refused compaction left something");
      await gp.reload({ waitUntil: "domcontentloaded" });
      assert(await ring(gp) === null, "the ring stands after a reload without Write");
      assert(await gp.locator('[data-assistant-model="opus"]:visible').count(), "the answer does not name its model");
    });

    await run("with the link revoked a pick and a compaction say so and the menu goes back to the picks it showed", async () => {
      const { tp } = fx;
      await menu(tp, true);
      const held = await picks(tp);
      assert(held["model-check"] === "fable", "the guest with Write missed the owner's pick");
      await postAs(page, `/settings/sharing/${fx.twin.id}`, { form: "revoke" });
      await select(tp, "model-chat", "haiku");
      await toast(tp, GONE);
      assert(JSON.stringify(await picks(tp)) === JSON.stringify(held), `the menu shows ${JSON.stringify(await picks(tp))}`);
      const count = await tp.locator(".toast").count();
      await compact(tp);
      await until(() => tp.locator(".toast", { hasText: GONE }).count(), (n) => n >= 1, `the refusal of ${count}`);
      assert((await picks(page))["model-chat"] === "opus", "a refused pick was stored");
    });
  } finally {
    for (const it of fx.links) await postAs(page, `/settings/sharing/${it.id}`, { form: "revoke" }).catch(() => {});
    for (const id of fx.ids) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
  }
});
