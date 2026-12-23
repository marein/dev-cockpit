const L = require("./lib");
const { assert, BASE, sleep, dismissUpdate } = L;

// The files of a guest whose link grants Write (POST
// /share/<token>/assistants/<id>/user-upload, `Attachments` of
// @dc/assistant-attach in @dc/share-composer), chromium, the owner on a
// desktop, two links of one name with Write and one without on phones. The
// guest picks several files with the button, pastes a picture and a long text
// and drops one, a picture shows small in its chip and opens the picture
// editor, a cross takes one out, and the chips outlast a reload with their
// pictures, on their own link alone. Before the message is sent no address of
// a link opens a file of it. Sent, with words or alone, the files show in the
// message for guest and owner and open there, the prompt names them, the
// owner's own chips and words stay. An SVG and an HTML page with a script run
// none for the owner either. The send waits for a file on its way until the
// server stored it. Leaving the conversation ends the uploads on their way, a
// toast says so, what was stored before stays in the tray, and neither they
// nor a send answered after the guest came back touch the words typed since.
// A message names only files of its own link: the twin link's, the owner's
// unsent one and another file of the workspace are refused by hand built
// sends, and a path a guest types opens its file for them as for the owner.
// Without Write there is no button and an upload is refused, also once Write
// is taken away, what stood in the tray stays.
//
// Instance: like assistant.js's (tests/e2e/fakes first on PATH, a scratch
// HOME). It removes what it makes. Under a minute.

const TAG = Date.now().toString(36).slice(-5);
const GUEST = `Anna ${TAG}`;
const DENIED = "The link does not let you write to this assistant.";
const PHONE = { hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } };
const RUNS = 'document.documentElement.setAttribute("data-ran","1");localStorage.setItem("ran","1")';
const SVG = `<svg xmlns="http://www.w3.org/2000/svg" width="300" height="200"><rect width="300" height="200" fill="teal"/><script>${RUNS}</script></svg>`;
const HTML = `<!doctype html><title>page</title><script>${RUNS}</script>`;
const LONG = "a long line of words ".repeat(500);

const postAs = (page, path, body) => page.evaluate(async ({ path, body }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body: new URLSearchParams(body) });
  return { status: res.status, text: await res.text() };
}, { path, body });

const uploadAs = (page, path, name) => page.evaluate(async ({ path, name }) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content || "";
  const body = new FormData();
  body.append("file", new File(["by hand"], name, { type: "text/plain" }));
  const res = await fetch(path, { method: "POST", headers: { "X-CSRF-Token": token, Accept: "application/json" }, body });
  return { status: res.status, text: await res.text() };
}, { path, name });

const statusOf = (page, path) => page.evaluate(async (path) => (await fetch(path)).status, path);

const chips = (p) => p.$$eval("[data-assistant-attachments] [data-assistant-attachment]", (els) => els.map((el) => {
  const image = el.querySelector("img");
  return `${el.dataset.assistantAttachment}${image?.naturalWidth && image.getClientRects().length ? "*" : ""}${el.querySelector("[data-assistant-attachment-edit]") ? "+" : ""}`;
}).join());

const lastSent = (p) => p.evaluate(() => {
  const el = [...document.querySelectorAll('[data-role="user"]')].at(-1);
  return el && {
    from: el.querySelector("dc-message-from")?.textContent.trim() || "",
    text: el.querySelector("[data-assistant-text]")?.innerText.trim() || "",
    files: [...el.querySelectorAll("[data-assistant-file]")].map((node) => node.dataset.assistantFile).join(),
    drawn: [...el.querySelectorAll("img.dc-assistant-media")].every((image) => image.naturalWidth > 0),
    ids: el.dataset.messageId,
  };
});

async function until(read, holds, what, ms = 15000) {
  const end = Date.now() + ms;
  let seen;
  do {
    seen = await read();
    if (holds(seen)) return seen;
    await sleep(100);
  } while (Date.now() < end);
  throw new Error(`${what}: ${JSON.stringify(seen)}`);
}

const settled = (p) => p.waitForFunction(() => {
  const all = [...document.querySelectorAll("[data-assistant-message]")];
  return all.length && all.at(-1).dataset.role === "assistant" && all.every((el) => !["streaming", "queued"].includes(el.dataset.state));
});

const text = (name, body, mimeType = "text/plain") => ({ name, mimeType, buffer: Buffer.from(body) });

L.runFeature("assistant-share-files", async ({ browser, page, run, bag }) => {
  const fx = { links: [] };
  const link = async (name, write, ids = [fx.id]) => {
    const made = await postAs(page, "/settings/sharing/new?modal=1", [["name", name], ["amount", "1"], ["unit", "hours"], ...ids.map((id) => ["assistant", id]), ...(write ? ids.map((id) => ["grant:write", id]) : [])]);
    const url = made.text.match(/https:\/\/[^"<\s]+\/share\/[\w-]+/)?.[0];
    assert(url, `making ${name} answered ${made.status}`);
    const listed = await page.evaluate(async () => {
      const doc = new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html");
      return [...doc.querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow);
    });
    const it = { id: listed.find((one) => !fx.links.some((l) => l.id === one) && !fx.before.includes(one)), at: `${new URL(url).pathname}/assistants/${fx.id}` };
    fx.links.push(it);
    return it;
  };
  const guest = async (it) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE });
    const p = await ctx.newPage();
    p.setDefaultTimeout(10000);
    L.wirePage(p, bag);
    await p.goto(`${BASE}${it.at}`, { waitUntil: "domcontentloaded" });
    await p.waitForFunction(() => customElements.get("dc-share-chat"));
    return p;
  };
  const pick = async (p, files) => {
    const [chooser] = await Promise.all([p.waitForEvent("filechooser"), p.tap("[data-assistant-attach]")]);
    await chooser.setFiles(files);
  };
  const reads = (p, want) => until(() => chips(p), (seen) => seen === want, `the tray, not ${want}`);
  const send = async (p) => {
    const before = (await lastSent(p))?.ids;
    await p.tap("[data-share-send]");
    return until(() => lastSent(p), (m) => m && m.ids !== before && m.drawn, "the sent message");
  };
  const paste = (p, { files = [], words = "" }) => p.evaluate(({ files, words }) => {
    const data = new DataTransfer();
    for (const f of files) data.items.add(new File([Uint8Array.from(atob(f.body), (c) => c.charCodeAt(0))], f.name, { type: f.type }));
    if (words) data.setData("text/plain", words);
    const event = new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true });
    document.querySelector("[data-share-input]").dispatchEvent(event);
  }, { files, words });
  const grant = (write) => postAs(page, `/settings/sharing/${fx.anna.id}?modal=1`, [["form", "save"], ["resource", `assistant:${fx.id}`], ...(write ? [["grant:write", fx.id]] : [])]);
  try {
    await run("the links stand: two of one name with Write, one without", async () => {
      await dismissUpdate(page);
      fx.before = await page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow));
      fx.id = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      await page.goto(`${BASE}/assistants/${fx.id}`, { waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => customElements.get("dc-assistant"));
      await dismissUpdate(page);
      [fx.anna, fx.twin, fx.reader] = [await link(GUEST, true), await link(GUEST, true), await link(`Rita ${TAG}`, false)];
      [fx.gp, fx.tp, fx.rp] = [await guest(fx.anna), await guest(fx.twin), await guest(fx.reader)];
      fx.png = Buffer.from((await page.evaluate(() => {
        const canvas = document.createElement("canvas");
        [canvas.width, canvas.height] = [600, 400];
        const g = canvas.getContext("2d");
        g.fillStyle = "orange";
        g.fillRect(0, 0, 600, 400);
        return canvas.toDataURL("image/png");
      })).split(",")[1], "base64");
      await page.setInputFiles("input[data-assistant-file]", [text("owners.txt", "the owner's")]);
      await page.fill("[data-assistant-input]", "OWNERS_DRAFT");
      await reads(page, "owners.txt");
    });

    await run("the guest attaches by button, paste and drop, takes one out, and the tray outlasts a reload with its pictures", async () => {
      const { gp } = fx;
      await pick(gp, [{ name: "shot.png", mimeType: "image/png", buffer: fx.png }, text("wrong.txt", "x"), text("evil.svg", SVG, "image/svg+xml"), text("index.html", HTML, "text/html")]);
      await reads(gp, "shot.png*+,wrong.txt,evil.svg*+,index.html");
      await gp.tap('[data-assistant-attachment-remove="wrong.txt"]');
      await reads(gp, "shot.png*+,evil.svg*+,index.html");
      await gp.tap("[data-share-input]");
      await gp.keyboard.type("SHOW_PROMPT");
      await paste(gp, { files: [{ name: "shot.png", type: "image/png", body: fx.png.toString("base64") }] });
      await reads(gp, "shot.png*+,evil.svg*+,index.html,shot-2.png*+");
      await gp.evaluate(() => {
        const data = new DataTransfer();
        data.items.add(new File(["1;2"], "dropped.csv", { type: "text/csv" }));
        const at = document.querySelector("[data-share-log]") || document.querySelector("[data-share-scroll]");
        for (const type of ["dragenter", "drop"]) at.dispatchEvent(new DragEvent(type, { dataTransfer: data, bubbles: true, cancelable: true }));
      });
      await reads(gp, "shot.png*+,evil.svg*+,index.html,shot-2.png*+,dropped.csv");
      assert(await gp.evaluate(() => !document.querySelector(".dc-dropping")), "the drop's mark stays");
      await gp.reload({ waitUntil: "domcontentloaded" });
      await reads(gp, "shot.png*,evil.svg*,index.html,shot-2.png*,dropped.csv");
      assert(await gp.inputValue("[data-share-input]") === "SHOW_PROMPT", "the words left the box");
      const beside = await gp.context().newPage();
      await beside.goto(`${BASE}${fx.twin.at}`, { waitUntil: "domcontentloaded" });
      await beside.waitForFunction(() => customElements.get("dc-share-chat"));
      assert(await beside.inputValue("[data-share-input]") === "SHOW_PROMPT" && await chips(beside) === "", "the twin link shows the files of this one in the same browser");
      await beside.close();
      await fx.tp.reload({ waitUntil: "domcontentloaded" });
      await fx.tp.waitForFunction(() => customElements.get("dc-share-chat"));
      assert(await chips(fx.tp) === "" && await chips(page) === "owners.txt", "another tray shows the guest's files");
    });

    await run("before the message is sent no link opens a file of it", async () => {
      for (const [who, p, at] of [["the guest", fx.gp, fx.anna.at], ["the twin", fx.tp, fx.twin.at], ["the reader", fx.rp, fx.reader.at]]) {
        for (const path of ["user-upload/shot.png", `link-upload/${fx.anna.id}/shot.png`, `..%2Flink-upload%2F${fx.anna.id}%2Fshot.png`]) {
          const status = await statusOf(p, `${at}/media/${path}`);
          assert(status === 404, `${who} got ${status} for ${path}`);
        }
      }
      assert(await statusOf(page, `/assistants/${fx.id}/media/user-upload/shot.png`) === 404, "the file lies among the assistant's already");
    });

    await run("sent, the files show and open in the message for both, the prompt names them, the owner's own stay", async () => {
      const { gp } = fx;
      const names = "shot.png,evil.svg,index.html,shot-2.png,dropped.csv";
      const mine = await send(gp);
      assert(mine.files === names && mine.from === GUEST && mine.text === "SHOW_PROMPT", `the guest reads ${JSON.stringify(mine)}`);
      const theirs = await until(() => lastSent(page), (m) => m?.ids === mine.ids && m.drawn, "the owner's thread");
      assert(theirs.files === names && theirs.from === GUEST, `the owner reads ${JSON.stringify(theirs)}`);
      assert(await chips(gp) === "" && await gp.inputValue("[data-share-input]") === "", "the sent files stay in the tray");
      assert(await chips(page) === "owners.txt" && await page.inputValue("[data-assistant-input]") === "OWNERS_DRAFT", "the guest's send took the owner's");
      await settled(gp);
      const prompt = await page.evaluate(async (path) => (await fetch(path)).text(), `/assistants/${fx.id}/media/assistant-files/prompt.txt`);
      assert(names.split(",").every((name) => prompt.includes(`/workspace/user-upload/${name}\n`)), `the prompt reads ${prompt}`);
      for (const p of [gp, page]) {
        const [file] = await Promise.all([p.waitForEvent("download"), p.click('[data-assistant-file="index.html"]')]);
        assert(file.suggestedFilename() === "index.html" && require("fs").readFileSync(await file.path(), "utf8") === HTML, "the download is not the file");
      }
      await gp.tap('[data-assistant-file="shot.png"]');
      await gp.waitForSelector(".pswp--open");
      await sleep(600);
      await gp.tap(".pswp__button--close");
      await gp.waitForSelector(".pswp--open", { state: "detached" });
      await until(() => lastSent(fx.rp), (m) => m?.files === names && m.drawn, "the reader's thread");
    });

    await run("an SVG and a page of a guest run no script for the owner", async () => {
      for (const name of ["evil.svg", "index.html"]) {
        const tab = await page.context().newPage();
        const res = await tab.goto(`${BASE}/assistants/${fx.id}/media/user-upload/${name}`);
        await sleep(200);
        assert(res.status() === 200 && res.headers()["content-security-policy"] === "sandbox", `${name} answered ${res.status()} ${JSON.stringify(res.headers())}`);
        assert(!(await tab.evaluate(() => document.documentElement.getAttribute("data-ran"))), `${name} ran its script`);
        await tab.close();
      }
      assert(!(await page.evaluate(() => localStorage.getItem("ran"))), "a script reached the owner's storage");
    });

    await run("a picture is edited in its chip, a long paste becomes a file, and files go without words", async () => {
      const { gp } = fx;
      await pick(gp, [{ name: "plan.png", mimeType: "image/png", buffer: fx.png }]);
      await reads(gp, "plan.png*+");
      await gp.tap("[data-assistant-attachment-edit]");
      await gp.waitForFunction(() => document.querySelector("[data-image-editor]").classList.contains("show") && !document.querySelector("[data-image-save]").disabled);
      await sleep(300);
      const cdp = await gp.context().newCDPSession(gp);
      const touch = (type, x, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: x ? [{ x, y, id: 1 }] : [] });
      await touch("touchStart", 100, 380);
      for (let i = 1; i < 10; i += 1) { await sleep(16); await touch("touchMove", 100 + i * 15, 380 + i * 5); }
      await touch("touchEnd");
      await gp.waitForFunction(() => !document.querySelector("[data-image-undo]").disabled);
      await gp.tap("[data-image-save]");
      await reads(gp, "plan-edited.png*+");
      await gp.waitForFunction(() => getComputedStyle(document.querySelector("[data-image-editor]")).display === "none");
      await paste(gp, { words: LONG });
      const tray = await until(() => chips(gp), (seen) => /^plan-edited\.png\*\+,pasted-text-\d{8}-\d{6}\.txt$/.test(seen), "the pasted text's chip");
      assert(await gp.inputValue("[data-share-input]") === "", `the tray reads ${tray}`);
      const sent = await send(gp);
      assert(sent.files === tray.replace("*+", "") && sent.text === "", `the message reads ${JSON.stringify(sent)}`);
      await settled(gp);
    });

    await run("the send waits for a file on its way", async () => {
      const { gp } = fx;
      let go;
      const held = new Promise((resolve) => { go = resolve; });
      await gp.route("**/user-upload", async (route) => { await held; await route.continue(); });
      await gp.fill("[data-share-input]", "with the file");
      await pick(gp, [text("slow.txt", "slow")]);
      await gp.waitForSelector("[data-assistant-attachment]");
      assert(await gp.isDisabled("[data-share-send]"), "the send is open while a file is on its way");
      await gp.evaluate(() => {
        window.early = false;
        let answered = 0;
        const send = XMLHttpRequest.prototype.send;
        XMLHttpRequest.prototype.send = function (body) {
          this.addEventListener("readystatechange", () => { if (this.readyState === 4) answered += 1; });
          return send.call(this, body);
        };
        new MutationObserver(() => {
          if (document.querySelector('[data-assistant-attachment="large.bin"] .btn-close') && !answered) window.early = true;
        }).observe(document.querySelector("[data-assistant-attachments]"), { childList: true });
      });
      go();
      await gp.waitForFunction(() => !document.querySelector("[data-share-send]").disabled);
      await gp.unroute("**/user-upload");
      await pick(gp, [{ name: "large.bin", mimeType: "application/octet-stream", buffer: Buffer.alloc(40 << 20, 7) }]);
      await gp.waitForSelector('[data-assistant-attachment="large.bin"] .btn-close', { timeout: 30000 });
      assert(!(await gp.evaluate(() => window.early)), "a file counts as attached before the server stored it");
      await gp.tap('[data-assistant-attachment-remove="large.bin"]');
      const sent = await send(gp);
      assert(sent.files === "slow.txt" && sent.text === "with the file", `the message reads ${JSON.stringify(sent)}`);
      await settled(gp);
    });

    await run("leaving the conversation ends an upload, and neither it nor a send answered late touches newer words", async () => {
      fx.other = JSON.parse((await postAs(page, "/assistants/new", { form: "new", coder: "claude" })).text).id;
      const pair = await link(`Pia ${TAG}`, true, [fx.id, fx.other]);
      const p = await guest(pair);
      const go = async (id) => {
        const path = pair.at.replace(fx.id, id);
        await p.tap('[data-ctx-area="assistants"]');
        await p.tap(`[data-ctx-sheet] a[href="${path}"]`);
        await p.waitForFunction((at) => document.querySelector("[data-share-composer]")?.action.endsWith(at) && customElements.get("dc-share-chat"), path);
      };
      const box = () => p.inputValue("[data-share-input]");
      const more = async (words) => {
        await p.tap("[data-share-input]");
        await p.keyboard.press("End");
        await p.keyboard.type(words);
      };
      let free;
      let held = new Promise((resolve) => { free = resolve; });
      await p.route("**/user-upload", async (route) => {
        if (!route.request().postDataBuffer().includes("quick.txt")) await held;
        await route.continue().catch(() => {});
      });
      await more("the photo");
      await pick(p, [text("quick.txt", "quick"), text("slow.txt", "slow"), text("never.txt", "never")]);
      await until(() => chips(p), (seen) => seen === "quick.txt,slow.txt", "the tray while the second file is on its way");
      await go(fx.other);
      await p.locator(".toast", { hasText: "2 files were not attached because you left the conversation." }).waitFor();
      assert(await box() === "" && await chips(p) === "", "the other conversation shows what was typed in this one");
      await go(fx.id);
      assert(await box() === "the photo" && await chips(p) === "quick.txt" && !(await p.isDisabled("[data-share-send]")), `the box came back with ${await box()} and ${await chips(p)}`);
      await more(" of the door");
      free();
      await sleep(500);
      await go(fx.other);
      await go(fx.id);
      assert(await box() === "the photo of the door" && await chips(p) === "quick.txt", `after the upload the box reads ${await box()} and ${await chips(p)}`);
      await p.unroute("**/user-upload");

      held = new Promise((resolve) => { free = resolve; });
      const taken = new Promise((resolve) => {
        void p.route((url) => url.pathname === pair.at, async (route) => {
          if (route.request().method() !== "POST") return route.continue();
          const response = await route.fetch();
          resolve();
          await held;
          return route.fulfill({ response });
        });
      });
      await p.tap("[data-share-send]");
      await taken;
      await go(fx.other);
      await go(fx.id);
      await more(" and the key");
      free();
      await until(box, (words) => words === " and the key", "the box once the send was answered");
      assert(await chips(p) === "", "the sent file came back");
      await go(fx.other);
      await go(fx.id);
      assert(await box() === " and the key" && await chips(p) === "", `the box came back with ${await box()} and ${await chips(p)}`);
      await settled(p);
      await p.context().close();
    });

    await run("a message names only files of its own link, and a path a guest types opens its file", async () => {
      const { gp, tp } = fx;
      assert((await uploadAs(tp, `${fx.twin.at}/user-upload`, "twins.txt")).status === 200, "the twin's upload failed");
      const count = await gp.$$eval("[data-assistant-message]", (els) => els.length);
      for (const name of ["twins.txt", "owners.txt", "prompt.txt", "../../workspace/assistant-files/prompt.txt"]) {
        const res = await postAs(gp, fx.anna.at, [["form", "message"], ["message", "mine"], ["attachment", name]]);
        assert(res.status === 400 && res.text.includes("is no longer available. Remove it or attach it again."), `naming ${name} answered ${res.status} ${res.text}`);
      }
      assert(await gp.$$eval("[data-assistant-message]", (els) => els.length) === count, "a refused message stands in the thread");
      await postAs(page, `/assistants/${fx.id}`, { form: "message", message: "FILELINK" });
      await until(() => statusOf(gp, `${fx.anna.at}/media/assistant-files/proof.txt`), (status) => status === 200, "the file the answer links");
      await settled(gp);
      await gp.fill("[data-share-input]", "see assistant-files/proof.txt please");
      await send(gp);
      const typed = await gp.evaluate(() => [...document.querySelectorAll('[data-role="user"]')].at(-1).querySelector("[data-assistant-text] a")?.getAttribute("href"));
      assert(typed === `${fx.anna.at}/media/assistant-files/proof.txt` && await statusOf(gp, typed) === 200, `the guest's words link ${typed}`);
      assert(await statusOf(gp, `${fx.anna.at}/media/user-upload/owners.txt`) === 404, "the owner's unsent file opens");
      await settled(gp);
    });

    await run("without Write there is no button and an upload is refused, what stood in the tray stays", async () => {
      const { gp, rp } = fx;
      assert(!(await rp.$("[data-assistant-attach], input[data-assistant-file], [data-assistant-attachments]")), "the read only page offers a file");
      const denied = await uploadAs(rp, `${fx.reader.at}/user-upload`, "x.txt");
      assert(denied.status === 403 && denied.text.includes(DENIED), `the reader's upload answered ${denied.status} ${denied.text}`);
      await pick(gp, [text("kept.txt", "kept")]);
      await reads(gp, "kept.txt");
      assert((await grant(false)).status < 400, "taking Write away failed");
      await pick(gp, [text("late.txt", "late")]);
      await gp.locator(".toast", { hasText: DENIED }).waitFor();
      await reads(gp, "kept.txt");
      await gp.tap("[data-share-send]");
      await gp.waitForFunction((words) => document.querySelector("[data-share-refused]").textContent === words, DENIED);
      assert(await chips(gp) === "kept.txt", "the refused file left the tray");
      await grant(true);
      const sent = await send(gp);
      assert(sent.files === "kept.txt", `the message reads ${JSON.stringify(sent)}`);
      await settled(gp);
    });
  } finally {
    for (const it of fx.links) await postAs(page, `/settings/sharing/${it.id}`, { form: "revoke" }).catch(() => {});
    for (const id of [fx.id, fx.other]) if (id) await postAs(page, `/assistants/${id}`, { form: "delete" }).catch(() => {});
  }
});
