const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// What a guest whose link grants Write does in the conversation beside
// sending text (POST /share/<token>/assistants/<id> with form=answers,
// message with quotes, discard and cancel), chromium, the owner on a desktop,
// two links of one name and a link without Write on phones. The guest answers
// the open question with options and their own words under the link's name,
// the owner's half finished picks never show there and stay as they are, the
// guest's outlast a reload in their browser, a pull of the thread takes
// neither the focus nor a key from the field being written nor the selection,
// and of two who answer at once one goes in, the other reads so. The guest
// quotes a message by its head and a selected passage, replies to each in a
// tray of their own that outlasts a reload and leaves the owner's alone, and
// the cards jump. The send button is Quote while a finger's selection stands.
// A waiting message is taken back only through the link it
// came through, and an answer is stopped only while every message it answers
// came through the guest's link, also by hand built requests. The owner reads
// who stopped it. Without Write nothing of it stands. With Write taken away
// quotes, picks and words stay where they were.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME). It removes what it makes. Under a minute.

const TAG = Date.now().toString(36).slice(-5);
const GUEST = `Anna ${TAG}`;
const DENIED = "The link does not let you write to this assistant.";
const FOREIGN = "You can only take back your own messages.";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const ASK = ["ECHO_ANSWER", "Two things first.", "", "```ask", "Which database?", "- PostgreSQL", "- SQLite", "Which checks?", "- [ ] Unit", "- [ ] Browser", "```", ""].join("\n");

const postAs = (page, path, body) => page.evaluate(async ({ path, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { path, body });

const thread = (p) => p.$$eval("[data-assistant-message]", (els) => els.map((el) => ({
  id: el.dataset.messageId, role: el.dataset.role, state: el.dataset.state,
  from: el.querySelector("dc-message-from")?.textContent.trim() || "",
  answered: Boolean(el.querySelector("[data-assistant-answered]") || el.matches("[data-assistant-answered]")),
  discard: Boolean(el.querySelector("[data-assistant-discard]")?.getClientRects().length),
  error: el.querySelector("[data-assistant-error]")?.textContent.trim() || "",
  text: [...el.querySelectorAll("[data-assistant-text]")].map((node) => node.innerText.trim()).join(" "),
})));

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

const settled = (p, what) => until(() => thread(p), (seen) => seen.length > 0 && seen.at(-1).role === "assistant" && seen.every((m) => !["streaming", "queued"].includes(m.state)), what);

const block = (p) => p.evaluate(() => {
  const el = [...document.querySelectorAll("dc-assistant-choices")].at(-1);
  return el && {
    state: el.dataset.choicesState,
    picked: [...el.querySelectorAll("input:checked")].map((box) => box.nextElementSibling.textContent.trim()).join(),
    notes: [...el.querySelectorAll("textarea[data-choices-note]")].map((n) => n.value).join("|"),
  };
});

const tray = (p) => p.$$eval("[data-quote-tray-card]", (els) => els.map((el) => ({
  author: el.querySelector(".dc-quote-author").textContent, text: el.querySelector("[data-quote-tray-body]").textContent, reply: el.querySelector("textarea")?.value || "",
})));

const cards = (p) => p.evaluate(() => [...[...document.querySelectorAll('[data-role="user"]')].at(-1).querySelectorAll("[data-quote-entry]")].map((el) => ({
  author: el.querySelector(".dc-quote-author").textContent, text: el.querySelector("[data-quote-body]").textContent, reply: el.querySelector("[data-quote-reply]")?.innerText || "",
})));

// select marks words in the last answer that has them, a finger down before it like a long
// press leaves behind.
const select = (p, words) => p.evaluate((words) => {
  const body = [...document.querySelectorAll('[data-role="assistant"] [data-assistant-text]')].filter((el) => el.textContent.includes(words)).at(-1);
  body.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, pointerType: "touch" }));
  const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  for (let node = walk.nextNode(); node; node = walk.nextNode()) {
    const at = node.data.indexOf(words);
    if (at >= 0) return getSelection().setBaseAndExtent(node, at, node, at + words.length);
  }
  throw new Error(`no ${words}`);
}, words);

const sendFace = (p) => sleep(80).then(() => p.$eval("[data-share-send]", (el) => `${el.getAttribute("aria-label")} ${el.querySelector("i").className} ${el.title} ${el.disabled}`));

L.runFeature("assistant-share-act", async ({ browser, page, run, bag }) => {
  const fx = { links: [], bodies: [] };
  const link = async (name, write) => {
    const made = await postAs(page, "/settings/sharing/new?modal=1", [["name", name], ["amount", "1"], ["unit", "hours"], ["assistant", fx.id], ...(write ? [["grant:write", fx.id]] : [])]);
    const url = made.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)?.[0];
    assert(url, `making ${name} answered ${made.status}`);
    const listed = await page.evaluate(async () => {
      const doc = new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html");
      return [...doc.querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow);
    });
    const id = listed.find((one) => !fx.links.some((l) => l.id === one) && !fx.before.includes(one));
    const it = { id, at: `${new URL(url).pathname}/assistants/${fx.id}` };
    fx.links.push(it);
    return it;
  };
  const guest = async (it) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE });
    const p = await ctx.newPage();
    p.setDefaultTimeout(10000);
    L.wirePage(p, bag);
    p.on("response", (res) => { if (res.request().resourceType() !== "eventsource") res.text().then((t) => fx.bodies.push(t), () => {}); });
    await p.goto(`${BASE}${it.at}`, { waitUntil: "domcontentloaded" });
    await p.waitForFunction(() => customElements.get("dc-share-chat"));
    return p;
  };
  const say = async (p, words) => {
    await p.fill("[data-share-input]", words);
    await p.tap("[data-share-send]");
    await p.waitForFunction(() => document.querySelector("[data-share-input]").value === "");
  };
  const grant = (write) => postAs(page, `/settings/sharing/${fx.anna.id}?modal=1`, [["form", "save"], ["resource", `assistant:${fx.id}`], ...(write ? [["grant:write", fx.id]] : [])]);
  try {
    await run("the links stand: two of one name with Write, one without", async () => {
      await dismissUpdate(page);
      fx.before = await page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow));
      fx.id = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
      await dismissUpdate(page);
      [fx.anna, fx.twin, fx.reader] = [await link(GUEST, true), await link(GUEST, true), await link(`Rita ${TAG}`, false)];
      [fx.gp, fx.tp, fx.rp] = [await guest(fx.anna), await guest(fx.twin), await guest(fx.reader)];
    });

    await run("the guest picks and writes in an open question, the owner's half finished picks stay theirs, a reload keeps the guest's", async () => {
      const { gp } = fx;
      await say(gp, ASK);
      await Promise.all([settled(gp, "the guest's question"), settled(page, "the owner's question")]);
      await page.locator("[data-choices-option]", { hasText: "SQLite" }).click();
      await page.locator("textarea[data-choices-note]").first().fill("OWNERS_NOTE");
      await sleep(600);
      assert((await block(gp)).picked === "" && (await gp.textContent("[data-choices-count]")) === "0 of 2 answered" && await gp.isDisabled("[data-choices-send]"), `the guest's block starts as ${JSON.stringify(await block(gp))}`);
      await gp.locator("[data-choices-option]", { hasText: "PostgreSQL" }).tap();
      await gp.locator("textarea[data-choices-note]").nth(1).tap();
      await gp.keyboard.type("only the fast");
      await gp.keyboard.press("Enter");
      await gp.keyboard.type("ones");
      const holds = (b) => b?.state === "open" && b.picked === "PostgreSQL" && b.notes === "|only the fast\nones";
      assert(holds(await block(gp)) && await gp.isEnabled("[data-choices-send]"), `the block reads ${JSON.stringify(await block(gp))}`);
      await gp.reload({ waitUntil: "domcontentloaded" });
      await until(() => block(gp), holds, "the block after a reload");
      const owners = await block(page);
      assert(owners.picked === "SQLite" && owners.notes === "OWNERS_NOTE|", `the owner's block reads ${JSON.stringify(owners)}`);
      await fx.tp.reload({ waitUntil: "domcontentloaded" });
      const read = await until(() => block(fx.rp), Boolean, "the reader's block");
      const other = await until(() => block(fx.tp), Boolean, "the twin's block");
      assert(other.state === "open" && other.picked === "" && read.state === "readonly" && read.picked === "", `others read ${JSON.stringify([other, read])}`);
      assert(!fx.bodies.some((b) => b.includes("OWNERS_NOTE")), "the owner's note reached a guest");
    });

    await run("a pull while the guest writes an answer or holds a passage leaves the field, its keys and the selection alone", async () => {
      const { gp } = fx;
      const pulled = (act) => Promise.all([gp.waitForResponse((res) => res.request().headers()["x-dc-pull"] === "1").then((res) => res.finished()), act()]);
      const note = gp.locator("textarea[data-choices-note]").first();
      await note.tap();
      await gp.keyboard.type("before");
      await gp.evaluate(() => {
        window.lost = 0;
        document.activeElement.addEventListener("blur", () => { window.lost += 1; });
      });
      await pulled(() => postAs(page, `/assistants/${fx.id}`, { form: "compact" }));
      await until(() => thread(gp), (seen) => seen.at(-1).role === "cockpit", "the compaction in the guest's thread");
      await gp.keyboard.type(" during");
      await until(() => thread(gp), (seen) => seen.at(-1).state === "complete", "the compaction's end");
      await pulled(() => gp.evaluate(() => document.querySelector("dc-share-chat").stream.restart()));
      await sleep(300);
      await gp.keyboard.type(" after");
      const typed = { value: await note.inputValue(), lost: await gp.evaluate(() => window.lost) };
      assert(typed.value === "before during after" && typed.lost === 0, `the field reads ${JSON.stringify(typed)}`);
      await note.fill("");
      await select(gp, "Two things");
      await pulled(() => gp.evaluate(() => document.querySelector("dc-share-chat").stream.restart()));
      await sleep(300);
      assert(await gp.evaluate(() => getSelection().toString()) === "Two things", "the pull took the selection");
      await gp.evaluate(() => getSelection().removeAllRanges());
    });

    await run("of two who answer at once one answer goes in under the link's name and the other reads so", async () => {
      const { gp, tp } = fx;
      await page.fill("[data-assistant-input]", "OWNERS_DRAFT");
      await tp.locator("[data-choices-option]", { hasText: "SQLite" }).tap();
      await tp.locator("[data-choices-option]", { hasText: "Browser" }).tap();
      for (const p of [gp, tp]) {
        await p.route(`**${new URL(p.url()).pathname}`, async (route) => {
          if (route.request().method() === "POST") await sleep(500);
          await route.continue();
        });
      }
      await Promise.all([gp, tp].map((p) => p.evaluate(() => document.querySelector("[data-choices-send]").click())));
      await Promise.all([gp, tp, page, fx.rp].map((p) => until(() => block(p), (b) => b.state === "answered", "the answered block")));
      await Promise.all([gp, page].map((p) => settled(p, "the answer to the answers")));
      for (const p of [gp, tp]) await p.unroute(`**${new URL(p.url()).pathname}`);
      for (const p of [gp, page]) {
        const said = (await thread(p)).filter((m) => m.answered);
        assert(said.length === 1 && said[0].from === GUEST, `the answers read ${JSON.stringify(said)}`);
      }
      const toasts = await Promise.all([gp, tp].map((p) => p.$$eval(".toast", (els) => els.map((el) => el.textContent.trim()).join())));
      assert(toasts.filter((t) => t.includes("These questions were answered already.")).length === 1, `the toasts read ${JSON.stringify(toasts)}`);
      assert(await page.inputValue("[data-assistant-input]") === "OWNERS_DRAFT", "the owner's words left the box");
      assert(!(await gp.evaluate(() => Object.keys(localStorage).some((key) => key.includes("dc-share-answers")))), "the picks of a block that is over stay behind");
    });

    await run("the guest quotes a message and a passage with a reply each, in a tray that is theirs and outlasts a reload", async () => {
      const { gp } = fx;
      await page.fill("[data-assistant-input]", ["ECHO_ANSWER", "The passage worth quoting stands here.", ""].join("\n"));
      await page.keyboard.press("Enter");
      await Promise.all([gp, page].map((p) => until(() => thread(p), (seen) => seen.at(-1).state === "complete" && seen.at(-1).text === "The passage worth quoting stands here.", "the owner's turn")));
      await page.locator('[data-role="user"] [data-assistant-quote-msg]').last().click();
      const before = await tray(page);
      assert(before.length === 1, "the owner's quote does not stand in their tray");
      await gp.locator('[data-role="user"] [data-assistant-quote-msg]').last().tap();
      await gp.fill("[data-share-input]", "what is this?");
      await select(gp, "worth quoting");
      assert(await sendFace(gp) === "Quote ti ti-quote Quote false" && !(await gp.isVisible("[data-assistant-quote-pop]")), `the guest's button reads ${await sendFace(gp)}`);
      await gp.tap("[data-share-send]");
      await gp.fill("[data-share-input]", "and this?");
      const want = [{ author: "Owner", reply: "what is this?" }, { author: "Claude", reply: "" }];
      const holds = (t) => t.length === 2 && t.every((q, i) => q.author === want[i].author && q.reply === want[i].reply) && t[1].text === "worth quoting" && t[0].text.startsWith("ECHO_ANSWER");
      assert(holds(await tray(gp)), `the tray holds ${JSON.stringify(await tray(gp))}`);
      await gp.reload({ waitUntil: "domcontentloaded" });
      await until(() => tray(gp), holds, "the tray after a reload");
      assert(await gp.inputValue("[data-share-input]") === "and this?", "the words left the box");
      const count = (await thread(gp)).length;
      await gp.tap("[data-share-send]");
      await until(() => thread(gp), (seen) => seen.length === count + 2, "the sent quotes");
      await Promise.all([gp, page].map((p) => settled(p, "the answer to the quotes")));
      assert(!(await tray(gp)).length && await gp.inputValue("[data-share-input]") === "", "the sent quotes stay in the tray");
      assert(JSON.stringify(await tray(page)) === JSON.stringify(before), "the guest's send changed the owner's tray");
      const [theirs, owners] = [await cards(gp), await cards(page)];
      assert(theirs.map((c) => `${c.author}:${c.reply}`).join() === "Owner:what is this?,Claude:" && owners.map((c) => `${c.author}:${c.reply}`).join() === "You:what is this?,Claude:" && theirs[1].text === "worth quoting", `the cards read ${JSON.stringify([theirs, owners])}`);
      const address = gp.url();
      await gp.locator("[data-quote-jump]").last().tap();
      const spot = await gp.waitForSelector("[data-quote-spot]");
      assert(await spot.getAttribute("data-role") === "assistant" && gp.url() === address, "the card does not jump to its answer");
    });

    await run("the guest's send button is Quote for a finger's selection alone, sends nothing then and gives back the state it has by then", async () => {
      const { gp, rp } = fx;
      const count = (await thread(gp)).length;
      const rest = "Send message ti ti-send Send";
      const blur = () => gp.evaluate(() => document.activeElement.blur());
      const box = () => gp.locator("[data-share-send]").boundingBox().then(JSON.stringify);
      await gp.fill("[data-share-input]", "first line\nsecond line");
      await blur();
      const at = await box();
      assert(await sendFace(gp) === `${rest} false`, `the button starts as ${await sendFace(gp)}`);
      await select(gp, "worth quoting");
      assert(await sendFace(gp) === "Quote ti ti-quote Quote false" && await box() === at, `with a selection it reads ${await sendFace(gp)}`);
      await gp.keyboard.press("Escape");
      await until(() => sendFace(gp), (face) => face === `${rest} false`, "Esc");
      await sleep(400);
      let release = () => {};
      const held = new Promise((resolve) => { release = resolve; });
      const hold = async (route) => {
        if ((route.request().postData() || "").includes("form=message")) await held;
        await route.continue().catch(() => {});
      };
      await gp.route(`**${fx.anna.at}`, hold);
      await gp.tap("[data-share-send]");
      await until(() => sendFace(gp), (face) => face === `${rest} true`, "a send on its way");
      await select(gp, "worth quoting");
      assert(await sendFace(gp) === "Quote ti ti-quote Quote false", `while it sends the button reads ${await sendFace(gp)}`);
      await gp.tap("[data-share-send]");
      await until(() => tray(gp), (t) => t.length === 1 && t[0].text === "worth quoting", "the quote taken meanwhile");
      assert(await sendFace(gp) === `${rest} true` && await gp.evaluate(() => document.activeElement.tagName) !== "TEXTAREA", `after the quote it reads ${await sendFace(gp)}`);
      release();
      await until(() => thread(gp), (seen) => seen.length === count + 2, "one message and its answer");
      await gp.unroute(`**${fx.anna.at}`, hold);
      await settled(gp, "the answer");
      assert((await tray(gp)).length === 1 && await gp.inputValue("[data-share-input]") === "" && await sendFace(gp) === `${rest} false`, "the send took the later quote along");
      await gp.tap("[data-quote-tray-remove]");
      await select(rp, "worth quoting");
      assert(!(await rp.$("[data-share-send], [data-assistant-quote-pop], .ti-quote[data-assistant-quote]")), "a reader's page offers Quote");
    });

    await run("a waiting message goes back only through the link it came through", async () => {
      const { gp, tp } = fx;
      await say(gp, "SLOW");
      await until(() => thread(gp), (seen) => seen.at(-1).state === "streaming", "the running answer");
      await say(gp, "never mind");
      await say(tp, "the twin's");
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "the owner's" });
      const waiting = (seen) => seen.filter((m) => m.state === "queued");
      const all = await until(() => thread(gp), (seen) => waiting(seen).length === 3, "three waiting messages");
      await until(() => thread(tp), (seen) => waiting(seen).length === 3, "the twin's three");
      const offered = (seen) => waiting(seen).filter((m) => m.discard).map((m) => m.text).join();
      assert(offered(all) === "never mind" && offered(await thread(tp)) === "the twin's" && offered(await thread(fx.rp)) === "", `offered: ${offered(all)}, ${offered(await thread(tp))}, ${offered(await thread(fx.rp))}`);
      for (const m of waiting(all).filter((one) => !one.discard)) {
        const res = await postAs(gp, fx.anna.at, { form: "discard", message_id: m.id });
        assert(res.status === 400 && res.text.includes(FOREIGN), `taking back ${m.text} answered ${res.status} ${res.text}`);
      }
      await gp.tap("[data-assistant-discard]");
      for (const p of [gp, tp, page]) await until(() => thread(p), (seen) => waiting(seen).map((m) => m.text).join() === "the twin's,the owner's", "the two left");
    });

    await run("the guest stops the answer to their own messages, the owner reads who did, and no other answer", async () => {
      const { gp, tp, rp } = fx;
      const shows = (p) => p.locator("[data-share-stop]").isVisible();
      const turn = (await thread(gp)).find((m) => m.state === "streaming").id;
      assert(await shows(gp) && !(await shows(tp)) && !(await rp.$("[data-share-stop]")), "the stop stands on the wrong pages");
      const forged = await postAs(tp, fx.twin.at, { form: "cancel", message_id: turn });
      assert(forged.status === 400 && forged.text.includes("You can only stop an answer to your own messages."), `the twin's stop answered ${forged.status} ${forged.text}`);
      await gp.tap("[data-share-stop]");
      const reads = (words) => (seen) => seen.find((m) => m.id === turn)?.error === words;
      await Promise.all([until(() => thread(page), reads(`${GUEST} stopped this answer.`), "the owner's thread"), until(() => thread(gp), reads("This answer was stopped."), "the guest's thread"), until(() => thread(rp), reads("This answer was stopped."), "the reader's thread")]);
      await settled(gp, "the queue's answer");
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "SLOW" });
      const running = (await until(() => thread(gp), (seen) => seen.at(-1).state === "streaming", "the owner's answer")).at(-1).id;
      await sleep(400);
      assert(!(await shows(gp)), "the guest may stop the owner's answer");
      const denied = await postAs(gp, fx.anna.at, { form: "cancel", message_id: running });
      assert(denied.status === 400 && (await thread(gp)).at(-1).state === "streaming", `stopping the owner's answer: ${denied.status} ${denied.text}`);
      await postAs(page, `/assistants/${fx.id}`, { form: "cancel" });
      await until(() => thread(gp), (seen) => seen.at(-1).state === "cancelled", "the owner's stop");
    });

    await run("without Write there is no quote, no answer, no taking back and no stop, and a hand built request is refused", async () => {
      const { rp } = fx;
      await say(fx.gp, ASK);
      await until(() => block(rp), (b) => b.state === "readonly", "the open question");
      assert(!(await rp.$("[data-assistant-quote-msg], [data-assistant-quote-pop], [data-share-quotes], [data-assistant-discard], [data-share-stop], [data-choices-send]")), "a control stands on the read only page");
      const ask = (await thread(rp)).at(-1).id;
      for (const form of ["message", "answers", "discard", "cancel"]) {
        const res = await postAs(rp, fx.reader.at, { form, message: "x", message_id: ask, "pick-0": "0", "picks-1": "0" });
        assert(res.status === 403 && res.text.includes(DENIED), `form=${form} answered ${res.status} ${res.text}`);
      }
    });

    await run("with Write taken away an answer and a quote are refused and stay where they were", async () => {
      const { gp } = fx;
      await until(() => block(gp), (b) => b.state === "open", "the guest's question");
      await gp.locator("[data-choices-option]", { hasText: "PostgreSQL" }).last().tap();
      await gp.locator("dc-assistant-choices").last().locator("textarea[data-choices-note]").nth(1).fill("kept");
      await gp.locator("[data-assistant-quote-msg]").last().tap();
      await gp.fill("[data-share-input]", "kept too");
      assert((await grant(false)).status < 400, "taking Write away failed");
      await gp.locator("[data-choices-send]").tap();
      await gp.locator(".toast", { hasText: DENIED }).waitFor();
      await gp.tap("[data-share-send]");
      await gp.waitForFunction((words) => document.querySelector("[data-share-refused]").textContent === words, DENIED);
      const kept = async () => { const b = await block(gp); return b.state === "open" && b.picked === "PostgreSQL" && b.notes === "|kept" && (await tray(gp)).length === 1 && await gp.inputValue("[data-share-input]") === "kept too"; };
      assert(await kept(), "a refusal lost something");
      await grant(true);
      await gp.reload({ waitUntil: "domcontentloaded" });
      await until(kept, Boolean, "what stood there with Write back");
    });

    await run("no page or answer of a guest carried a link's id", async () => {
      assert(fx.bodies.length > 20 && fx.links.every((l) => l.id && !fx.bodies.some((b) => b.includes(l.id))), "a link's id reached a guest");
    });
  } finally {
    for (const it of fx.links) await postAs(page, `/settings/sharing/${it.id}`, { form: "revoke" }).catch(() => {});
    if (fx.id) await postAs(page, `/assistants/${fx.id}`, { form: "delete" }).catch(() => {});
  }
});
