const fs = require("fs");
const path = require("path");
const L = require("./lib");
const { assert, BASE, sleep } = L;

// HTML files and PDFs in the Files tab of an assistant (dc-file-view over
// @dc/html-preview and dc-pdf-view), chromium, on a 390px phone with touch and
// once on the desktop, for the owner, in an editor tab and for guests with and
// without Write. Instance of assistant-files.js. The PDF library comes from
// jsDelivr.

const INSTANCES = process.env.INSTANCES || "/instances";
const TAG = Math.random().toString(36).slice(2, 7);
const OWN = "assistant-files";
const PHONE = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true };
const ROWS = '<script>for (let i = 0; i < 120; i += 1) document.write(`<p>row ${i}</p>`)</script>';
const report = (head) => `<!doctype html><title>Report</title><link rel="stylesheet" href="site.css"><script src="app.js"></script><h1>${head}</h1>
<a id="next" href="docs/next.html#here">next</a> <a id="out" href="../../../x.html">out</a> <a id="paper" href="book.pdf">paper</a><input id="field" autofocus><script>document.getElementById("field").focus()</script>${ROWS}`;
const NEXT = `<!doctype html><title>Next</title><h1>Next</h1>${ROWS}<h2 id="here">Here</h2>`;

function pdf(count) {
  const objects = ["<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"];
  const kids = [];
  for (let i = 1; i <= count; i += 1) {
    const text = `BT /F1 24 Tf 60 760 Td (Sheet ${i}) Tj ET`;
    kids.push(`${objects.length + 1} 0 R`);
    objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents ${objects.length + 2} 0 R >>`, `<< /Length ${text.length} >>\nstream\n${text}\nendstream`);
  }
  objects[1] = `<< /Type /Pages /Kids [${kids.join(" ")}] /Count ${count} >>`;
  let out = "%PDF-1.4\n";
  const offsets = objects.map((body, i) => { const at = out.length; out += `${i + 1} 0 obj\n${body}\nendobj\n`; return at; });
  const start = out.length;
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map((at) => `${String(at).padStart(10, "0")} 00000 n \n`).join("")}`;
  return `${out}trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${start}\n%%EOF\n`;
}

const until = async (what, test, ms = 12000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await test().catch(() => false)) return;
    await sleep(100);
  }
  throw new Error(`waited in vain for ${what}`);
};

async function post(page, url, fields) {
  return page.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.append("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" }, body: body.toString() });
    return { status: res.status, text: await res.text() };
  }, [url, fields]);
}

const frames = (page) => page.frames().filter((f) => f.url().includes("/html-preview/"));
async function shown(page, head) {
  let frame = null;
  await until(`the page ${head}`, async () => {
    const all = frames(page);
    [frame] = all;
    return all.length === 1 && (await frame.evaluate(() => document.readyState === "complete" && document.querySelector("h1").textContent)) === head;
  });
  await sleep(300);
  return frame;
}
const scrolled = (page) => frames(page)[0].evaluate(() => Math.round(window.scrollY));
async function scrollPage(page, top) {
  await frames(page)[0].evaluate((at) => window.scrollTo(0, at), top);
  await sleep(300);
}
const stands = (page, top) => until(`the page at ${top}`, async () => Math.abs(await scrolled(page) - top) < 2);

const paper = (page) => page.evaluate(() => {
  const view = document.querySelector("dc-pdf-view");
  const box = view.querySelector(".dc-pdf-scroll");
  return { page: Number(view.querySelector(".dc-pdf-page").value), zoom: view.querySelector(".dc-pdf-scale").textContent, top: Math.round(box.scrollTop), drawn: !!view.querySelector(".page canvas") };
});
async function goTo(page, number) {
  await until("the document", async () => (await paper(page)).drawn);
  await page.locator(".dc-pdf-page").click();
  await page.keyboard.type(String(number));
  await page.keyboard.press("Enter");
  await until(`page ${number}`, async () => (await paper(page)).page === number);
  await sleep(400);
  return paper(page);
}
const same = (what, page, was) => until(`${what}: page ${was.page} at ${was.zoom}`, async () => {
  const now = await paper(page);
  return now.drawn && now.page === was.page && now.zoom === was.zoom && Math.abs(now.top - was.top) < 5;
});

async function openAside(page) {
  await page.waitForSelector("dc-assistant[ready], dc-share-chat");
  const button = page.locator("[data-assistant-watching-button]");
  if (await button.isVisible() && !(await page.locator("#assistant-aside.show").count())) await button.click();
  await sleep(400);
  await page.locator("[data-assistant-files-tab]").click();
}
async function openTab(page, url) {
  await page.goto(url, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await openAside(page);
}
async function open(page, rel) {
  if (await page.locator("[data-file-back]").isVisible().catch(() => false)) await page.locator("[data-file-back]").click();
  await page.locator(`[data-assistant-listed-file="${OWN}/${rel}"] [data-file-open]`).click();
  await page.waitForSelector(`dc-file-view[data-file-path="${OWN}/${rel}"]`);
}
const asks = (page) => page.locator("[data-file-page]").getByRole("button", { name: "Trust assistant" });
const flip = (page) => page.locator("[data-file-source]").click();
const inSource = (page) => page.locator("[data-file-code] .cm-content");

L.runFeature("assistant-files-viewer", async ({ browser, page, run, bag }) => {
  await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
  const made = [];
  const make = async () => {
    const id = JSON.parse((await post(page, "/assistants/new", [["form", "new"], ["coder", "claude"]])).text).id;
    made.push(id);
    await post(page, `/assistants/${id}`, [["form", "rename"], ["title", `Viewer ${TAG} ${made.length}`]]);
    const root = path.join(INSTANCES, id, "workspace");
    const write = (rel, text) => {
      const full = path.join(root, rel);
      fs.mkdirSync(path.dirname(full), { recursive: true });
      fs.writeFileSync(`${full}.tmp`, text);
      fs.renameSync(`${full}.tmp`, full);
    };
    write(`${OWN}/site.css`, "h1 { color: rgb(1, 2, 3); }");
    write(`${OWN}/app.js`, "window.beside = true;");
    write(`${OWN}/report.html`, report("First"));
    write(`${OWN}/docs/next.html`, NEXT);
    write(`${OWN}/book.pdf`, pdf(60));
    write(`${OWN}/broken.pdf`, "%PDF-1.4\nno document\n");
    return { id, root, write, home: `${BASE}/assistants/${id}`, read: (rel) => fs.readFileSync(path.join(root, OWN, rel), "utf8") };
  };
  const a = await make();
  const phone = await (await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE })).newPage();
  phone.setDefaultTimeout(10000);
  L.wirePage(phone, bag);
  await L.login(phone);
  const before = await page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow));

  try {
    await run("phone: a page asks for the trust once, the answer is the editor's too", async () => {
      await openTab(phone, a.home);
      await open(phone, "report.html");
      await asks(phone).waitFor();
      assert(!frames(phone).length, "a page runs before the trust");
      await flip(phone);
      await inSource(phone).waitFor();
      assert((await inSource(phone).innerText()).includes("<h1>First</h1>"), "the source is another");
      await flip(phone);
      await asks(phone).tap();
      const frame = await shown(phone, "First");
      const got = await frame.evaluate(() => [window.beside, getComputedStyle(document.querySelector("h1")).color, window.origin]);
      assert(got.join() === "true,rgb(1, 2, 3),null", `beside the page: ${got}`);
      const trusted = await phone.evaluate(async (url) => (await fetch(url)).text(), `/assistants/${a.id}/editor/trust`);
      assert(trusted === '{"trusted":true}', `the editor is told ${trusted}`);
    });

    await run("phone: the page fills the sheet, a finger scrolls it alone, links open in the tab", async () => {
      const box = await phone.locator(".dc-html-page").boundingBox();
      const body = await phone.locator("[data-file-body]").boundingBox();
      assert(Math.abs(box.height - body.height) < 1 && box.width > 300, `the page is ${box.width} by ${box.height}`);
      const cdp = await phone.context().newCDPSession(phone);
      const touch = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points });
      await touch("touchStart", [{ x: 200, y: 700 }]);
      for (let y = 660; y >= 300; y -= 40) { await touch("touchMove", [{ x: 200, y }]); await sleep(16); }
      await touch("touchEnd", []);
      await until("the scroll", async () => (await scrolled(phone)) > 200);
      assert(await phone.locator("#assistant-aside .offcanvas-body").evaluate((el) => el.scrollTop) === 0, "the sheet scrolled too");
      await scrollPage(phone, 0);
      await frames(phone)[0].locator("#out").tap();
      await phone.locator(".toast", { hasText: "That link leads out of the workspace." }).waitFor();
      await frames(phone)[0].locator("#next").tap();
      await shown(phone, "Next");
      await until("the heading", () => frames(phone)[0].evaluate(() => Math.abs(document.getElementById("here").getBoundingClientRect().bottom - innerHeight) < 400));
      await open(phone, "report.html");
      await shown(phone, "First");
      await frames(phone)[0].locator("#paper").tap();
      await until("the document", async () => (await paper(phone)).drawn);
    });

    await run("phone: a page keeps its place through a rewrite, its source, an edit and a reload", async () => {
      await open(phone, "report.html");
      await shown(phone, "First");
      await scrollPage(phone, 1500);
      a.write(`${OWN}/report.html`, report("Second"));
      await shown(phone, "Second");
      await stands(phone, 1500);
      await flip(phone);
      await inSource(phone).waitFor();
      assert(!frames(phone).length, "the page runs behind its source");
      a.write(`${OWN}/report.html`, report("Third"));
      await until("the new source", async () => (await inSource(phone).innerText()).includes("Third"));
      await flip(phone);
      await shown(phone, "Third");
      await stands(phone, 1500);
      await phone.locator("[data-file-edit]").tap();
      await phone.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
      assert(await phone.locator("[data-file-source]").isHidden(), "the switch stands beside an edit");
      await sleep(500);
      await phone.keyboard.press("Control+a");
      await phone.keyboard.insertText(report("Mine"));
      await phone.locator("[data-file-save]").tap();
      await shown(phone, "Mine");
      await stands(phone, 1500);
      assert(a.read("report.html") === report("Mine"), "the save is not on the disk");
      await phone.reload({ waitUntil: "domcontentloaded" });
      await sleep(2500);
      await openAside(phone);
      await shown(phone, "Mine");
      await stands(phone, 1500);
      await flip(phone);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await openAside(phone);
      await inSource(phone).waitFor();
      await flip(phone);
      await shown(phone, "Mine");
    });

    await run("phone: a PDF keeps page and zoom through a rewrite, another tab and a reload", async () => {
      await open(phone, "book.pdf");
      await goTo(phone, 40);
      await phone.locator('[title="Zoom in"]').tap();
      await sleep(600);
      const was = await paper(phone);
      const loaded = phone.waitForResponse((res) => res.url().includes("book.pdf") && res.url().includes("/raw/"), { timeout: 15000 });
      fs.appendFileSync(path.join(a.root, OWN, "book.pdf"), "\n");
      await loaded;
      await same("the rewrite", phone, was);
      await phone.locator("[data-assistant-triggers-tab]").tap();
      await sleep(400);
      await phone.locator("[data-assistant-files-tab]").tap();
      await same("another tab", phone, was);
      await phone.reload({ waitUntil: "domcontentloaded" });
      await openAside(phone);
      await same("the reload", phone, was);
      await open(phone, "broken.pdf");
      await phone.getByText("The PDF is broken, the viewer cannot open it.").waitFor();
    });

    await run("phone: the page adds no step to back, the sheet closes over it", async () => {
      await open(phone, "report.html");
      await shown(phone, "Mine");
      const steps = await phone.evaluate(() => history.length);
      await flip(phone);
      await flip(phone);
      await shown(phone, "Mine");
      assert(await phone.evaluate(() => history.length) === steps, "the page made a step");
      await scrollPage(phone, 900);
      await phone.locator("#assistant-aside .btn-close").tap();
      await phone.waitForSelector("#assistant-aside", { state: "hidden" });
      await openAside(phone);
      await stands(phone, 900);
    });

    await run("desktop: a page with autofocus leaves the message box alone, a yes in the editor opens it", async () => {
      const b = await make();
      await openTab(page, b.home);
      await open(page, "report.html");
      await asks(page).waitFor();
      await page.locator("[data-assistant-input]").click();
      await page.keyboard.type("one ");
      const { status } = await post(phone, `/assistants/${b.id}/editor/trust`, []);
      assert(status === 200, `the editor's yes answered ${status}`);
      await shown(page, "First");
      await sleep(400);
      await page.keyboard.type("two ");
      b.write(`${OWN}/report.html`, report("Again"));
      const frame = await shown(page, "Again");
      await page.keyboard.type("three");
      assert(await page.inputValue("[data-assistant-input]") === "one two three" && await frame.inputValue("#field") === "", `the box holds ${await page.inputValue("[data-assistant-input]")}`);
      await frame.locator("#field").click();
      await page.keyboard.press("Control+Alt+KeyP");
      await inSource(page).waitFor();
      assert(await page.evaluate(() => document.activeElement.title) === "Show preview", "the focus is lost");
      await flip(page);
    });

    await run("desktop: page and PDF fit an aside from 420 to 200px", async () => {
      for (const name of ["report.html", "book.pdf"]) {
        await open(page, name);
        if (name === "book.pdf") await until("the document", async () => (await paper(page)).drawn);
        for (const width of [420, 330, 297, 277, 257, 230, 200]) {
          await page.evaluate((px) => document.querySelector(".dc-app").style.setProperty("--dc-aside-w", `${px}px`), width);
          await sleep(200);
          const bad = await page.evaluate(() => {
            const box = document.querySelector("dc-file-view").getBoundingClientRect();
            const parts = [...document.querySelectorAll("[data-file-head] :is(button, a, .dc-file-name), .dc-pdf-bar :is(button, a, input, span)")].filter((each) => each.checkVisibility()).map((each) => [each.title || each.className, each.getBoundingClientRect()]);
            return parts.flatMap(([name, at], i) => [
              ...(at.left < box.left - 0.5 || at.right > box.right + 0.5 ? [`${name} is cut`] : []),
              ...parts.slice(i + 1).filter(([, to]) => at.left < to.right - 1 && to.left < at.right - 1 && at.top < to.bottom - 1 && to.top < at.bottom - 1).map(([other]) => `${name} lies over ${other}`),
            ]);
          });
          assert(!bad.length, `${name} at ${width}px: ${bad.join(", ")}`);
        }
      }
      await page.evaluate(() => document.querySelector(".dc-app").style.removeProperty("--dc-aside-w"));
    });

    await run("a guest answers for the link alone, reads without Write and edits with it", async () => {
      for (const writes of [false, true]) {
        const res = await post(page, "/settings/sharing/new?modal=1", [["name", `Viewer ${writes} ${TAG}`], ["amount", "1"], ["unit", "hours"], ["assistant", a.id], ...(writes ? [["grant:write", a.id]] : [])]);
        const at = res.text.match(/\/share\/[\w-]+/)?.[0];
        assert(at, `the link answered ${res.status}`);
        const guest = await (await browser.newContext({ ignoreHTTPSErrors: true, ...PHONE })).newPage();
        guest.setDefaultTimeout(10000);
        L.wirePage(guest, bag);
        await openTab(guest, `${BASE}${at}/assistants/${a.id}`);
        await open(guest, "report.html");
        await asks(guest).waitFor();
        assert(!frames(guest).length, "the owner's yes counts for a guest");
        await asks(guest).tap();
        const frame = await shown(guest, "Mine");
        assert(await frame.evaluate(() => window.beside) && !frame.url().includes(at.split("/").pop()), "the files beside the page are missing or its address tells the link");
        assert(await guest.locator("[data-file-edit]").count() === (writes ? 1 : 0) && await guest.locator("[data-file-editor]").count() === 0, "the controls do not follow the link");
        for (const route of ["editor", "editor/list", "editor/raw?path=x"]) {
          const code = await guest.evaluate(async (url) => (await fetch(url)).status, `${at}/assistants/${a.id}/${route}`);
          assert(code === 404, `${route} answers a guest ${code}`);
        }
        await flip(guest);
        await inSource(guest).waitFor();
        if (writes) {
          await guest.locator("[data-file-edit]").tap();
          await guest.waitForSelector("dc-file-view .cm-content[contenteditable=true]");
          await guest.keyboard.press("Control+a");
          await guest.keyboard.insertText(report("Guest"));
          await guest.locator("[data-file-save]").tap();
          await until("the save", async () => a.read("report.html") === report("Guest"));
          await guest.locator("[data-file-edit]").waitFor();
          await flip(guest);
          await shown(guest, "Guest");
        }
        await open(guest, "book.pdf");
        await goTo(guest, 30);
        await guest.context().close();
      }
    });

    await run("an editor tab of the assistant shows both", async () => {
      const name = `afv-${TAG}`;
      await L.createProject(phone, name);
      try {
        await phone.goto(`${BASE}/projects/${name}/editor`, { waitUntil: "domcontentloaded" });
        await phone.waitForSelector("dc-editor[ready], [data-editor-tree]", { state: "attached" });
        await sleep(800);
        await phone.keyboard.press("Control+i");
        await phone.locator(`[data-editor-sheet] .dropdown-item:has-text("Viewer ${TAG} 1")`).first().tap();
        const item = phone.locator(".dropdown-item:visible", { hasText: /^\s*Open\s*$/ }).first();
        await item.waitFor({ timeout: 3000 }).then(() => item.tap()).catch(() => {});
        const button = phone.locator(".editor-assistant-box [data-assistant-watching-button]");
        const files = async () => {
          await button.tap();
          await phone.locator("[data-editor-sheet] [data-assistant-files-tab]").tap();
          await sleep(500);
        };
        await files();
        await open(phone, "report.html");
        await shown(phone, "Guest");
        await scrollPage(phone, 700);
        await phone.locator("[data-editor-sheet] :is([data-editor-sheet-close], .btn-close)").first().tap();
        await files();
        await shown(phone, "Guest");
        await stands(phone, 700);
        await open(phone, "book.pdf");
        const was = await goTo(phone, 25);
        await phone.locator("[data-editor-sheet] :is([data-editor-sheet-close], .btn-close)").first().tap();
        await files();
        await same("the sheet", phone, was);
      } finally {
        await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
        await L.deleteProject(phone, name);
      }
    });
  } finally {
    // Chromium logs this for every page with autofocus.
    bag.consoleErrors = bag.consoleErrors.filter((line) => !line.includes("Blocked autofocusing"));
    await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" }).catch(() => {});
    const now = await page.evaluate(async () => [...new DOMParser().parseFromString(await (await fetch("/settings/sharing")).text(), "text/html").querySelectorAll("[data-share-row]")].map((row) => row.dataset.shareRow));
    for (const id of now.filter((one) => !before.includes(one))) await post(page, `/settings/sharing/${id}`, [["form", "revoke"]]).catch(() => {});
    for (const id of made) await post(page, `/assistants/${id}`, [["form", "delete"]]).catch(() => {});
  }
});
