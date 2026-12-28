const L = require("./lib");
const { assert, BASE, sleep } = L;

// The PDF viewer in the editor (dc-pdf-view, @dc/pdf-lib, @dc/editor-viewer),
// chromium, on a 390px phone with touch and on the desktop: a project, an
// assistant, a global trigger and a guest of a link.
//
// Instance of assistant.js (tests/e2e/fakes first on PATH, a scratch HOME) with
// HTTPS, the clipboard needs it. The runner writes its PDFs itself and deletes
// what it uses. The library comes from jsDelivr.
//
// Gotcha: this Chromium selects no text on a long press, whatever the page, so
// the phone's selection is made with a range.

const TAG = Math.random().toString(36).slice(2, 7);
const PROJECT = `pdfview${TAG}`;

// pdf writes a document of text pages, each { text, size, rotate, links }. A link
// is a page number or an address, a picture is 400 by 200 pixels in hex. The
// output is plain ASCII.
function pdf(pages, { script = "", encrypt = "" } = {}) {
  const objects = ["", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"];
  const add = (body) => objects.push(body);
  const first = 4;
  const kids = pages.map((_, i) => `${first + i * 2} 0 R`);
  const later = [];
  let next = first + pages.length * 2;
  pages.forEach(({ text, size = [595, 842], rotate = 0, links = [], picture = "" }) => {
    const annots = links.map((target, i) => {
      const at = `/Rect [60 ${size[1] - 160 - i * 40} 300 ${size[1] - 130 - i * 40}] /Border [0 0 0]`;
      later.push(typeof target === "number"
        ? `<< /Type /Annot /Subtype /Link ${at} /Dest [${kids[target - 1]} /XYZ 0 ${pages[target - 1].size?.[1] ?? 842} null] >>`
        : `<< /Type /Annot /Subtype /Link ${at} /A << /S /URI /URI (${target}) >> >>`);
      return `${next++} 0 R`;
    });
    const image = picture && `\nq 400 0 0 200 60 300 cm\nBI /W 400 /H 200 /BPC 8 /CS /RGB /F /AHx ID\n${picture}>\nEI Q`;
    const content = `BT /F1 24 Tf 60 ${size[1] - 80} Td (${text}) Tj ET${image}`;
    add(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${size.join(" ")}] /Rotate ${rotate} /Resources << /Font << /F1 3 0 R >> >> /Contents ${objects.length + 2} 0 R /Annots [${annots.join(" ")}] >>`);
    add(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`);
  });
  later.forEach(add);
  objects[0] = `<< /Type /Catalog /Pages 2 0 R ${script ? `/OpenAction << /S /JavaScript /JS (${script}) >>` : ""} >>`;
  objects[1] = `<< /Type /Pages /Kids [${kids.join(" ")}] /Count ${pages.length} >>`;
  let out = "%PDF-1.4\n";
  const offsets = objects.map((body, i) => {
    const at = out.length;
    out += `${i + 1} 0 obj\n${body}\nendobj\n`;
    return at;
  });
  const start = out.length;
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map((at) => `${String(at).padStart(10, "0")} 00000 n \n`).join("")}`;
  return `${out}trailer\n<< /Size ${objects.length + 1} /Root 1 0 R ${encrypt} >>\nstartxref\n${start}\n%%EOF\n`;
}

// heavy is a document of count pages. Each draws a picture that does not compress,
// about 0.5 MB a page. The table of its objects is at the end, like in most files.
function heavy(count) {
  const picture = () => Array.from({ length: 480000 }, () => "0123456789abcdef"[Math.floor(Math.random() * 16)]).join("");
  return pdf(Array.from({ length: count }, (_, i) => ({ text: `Heavy ${i + 1}`, picture: picture() })));
}

const book = (count, word) => pdf(Array.from({ length: count }, (_, i) => ({ text: `${word} ${i + 1}` })));
const LINKED = [{ text: "Contents of the guide", links: [3, "https://example.com/"] }, { text: "Second" }, { text: "Third" }];
const FILES = {
  "linked.pdf": pdf(LINKED, { script: "globalThis.__ran = 1; app.alert(1)" }),
  "long.pdf": book(200, "Sheet"),
  "mixed.pdf": pdf([{ text: "Upright" }, { text: "Wide", size: [1190, 842] }, { text: "Turned", size: [595, 842], rotate: 90 }]),
  "broken.pdf": "%PDF-1.4\nthis is no document\n",
  "locked.pdf": pdf([{ text: "Secret" }], { encrypt: `/Encrypt << /Filter /Standard /V 1 /R 2 /P -4 /O <${"11".repeat(32)}> /U <${"22".repeat(32)}> >> /ID [<${"33".repeat(16)}> <${"33".repeat(16)}>]` }),
  "a name with spaces.PDF": book(1, "Single"),
  "note.md": "# Note\n",
};

const until = async (what, test) => {
  for (let i = 0; i < 80; i += 1) {
    if (await test()) return;
    await sleep(100);
  }
  throw new Error(`waited in vain for ${what}`);
};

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

// put uploads files into a project.
async function put(page, base, path, content) {
  const cut = path.lastIndexOf("/");
  const status = await page.evaluate(async ([url, dir, name, text]) => {
    const form = new FormData();
    form.append("dir", dir);
    form.append("dirs", "1");
    form.append("overwrite", "1");
    form.append("files", new Blob([text]), name);
    return (await fetch(url, { method: "POST", headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content, Accept: "application/json" }, body: form })).status;
  }, [`${base}/upload`, cut < 0 ? "" : path.slice(0, cut), path.slice(cut + 1), content]);
  assert(status === 200, `${path} is not written: ${status}`);
}

async function open(page, base, file) {
  await page.goto(`${BASE}${base}?file=${encodeURIComponent(file)}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector(`.editor-tab.active[data-path="${file}"]`, { timeout: 15000 });
}

const read = (page, at = 0) => page.evaluate((i) => {
  const view = document.querySelectorAll("dc-pdf-view")[i];
  const box = view.querySelector(".dc-pdf-scroll");
  const edge = box.getBoundingClientRect();
  const sheets = [...view.querySelectorAll(".page")];
  const seen = sheets.filter((n) => n.getBoundingClientRect().bottom > edge.top + 1 && n.getBoundingClientRect().top < edge.bottom - 1);
  return {
    page: Number(view.querySelector(".dc-pdf-page").value),
    count: Number(view.querySelector(".dc-pdf-bar .text-secondary").textContent.replace("/ ", "")),
    zoom: parseInt(view.querySelector(".dc-pdf-scale").textContent, 10),
    top: Math.round(box.scrollTop), left: Math.round(box.scrollLeft), over: box.scrollWidth - box.clientWidth, width: Math.round(edge.width),
    sheets: sheets.map((n) => Math.round(n.getBoundingClientRect().width)),
    seen: seen.map((n) => Number(n.dataset.pageNumber)),
    blank: seen.filter((n) => !n.querySelector("canvas") || !n.querySelector(".textLayer span")).length,
    drawn: view.querySelectorAll(".page canvas").length,
  };
}, at);

// drawn waits until every page in view stands with its text.
async function drawn(page, at = 0) {
  let got = null;
  await until("the pages in view", async () => {
    got = await read(page, at).catch(() => null);
    return got?.seen.length && !got.blank;
  });
  return got;
}

async function goTo(page, number) {
  await page.locator(".dc-pdf-page").first().click();
  await page.keyboard.type(String(number));
  await page.keyboard.press("Enter");
  await until(`page ${number}`, async () => (await read(page)).page === number);
  await sleep(400);
  return drawn(page);
}

async function touches(page) {
  const cdp = await page.context().newCDPSession(page);
  const send = (type, points) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map(([x, y], id) => ({ x, y, id })) });
  return {
    async swipe([x0, y0], [x1, y1]) {
      await send("touchStart", [[x0, y0]]);
      for (let i = 1; i <= 8; i += 1) {
        await send("touchMove", [[x0 + ((x1 - x0) * i) / 8, y0 + ((y1 - y0) * i) / 8]]);
        await sleep(12);
      }
      await send("touchEnd", []);
    },
    async pinch(x, y, from, to) {
      const at = (span) => [[x - span / 2, y], [x + span / 2, y]];
      await send("touchStart", at(from));
      for (let i = 1; i <= 12; i += 1) {
        await send("touchMove", at(from + ((to - from) * i) / 12));
        await sleep(16);
      }
      await send("touchEnd", []);
    },
  };
}

// spot is the place under a point, as fractions of its page.
const spot = (page, x, y) => page.evaluate(([px, py]) => {
  const sheet = document.elementsFromPoint(px, py).find((n) => n.classList.contains("page"));
  const box = sheet.getBoundingClientRect();
  return [Number(sheet.dataset.pageNumber), (px - box.left) / box.width, (py - box.top) / box.height];
}, [x, y]);
const near = (a, b, by = 0.02) => a.every((n, i) => Math.abs(n - b[i]) <= by);
const tab = (page, name) => page.locator(`.editor-tab[data-path="${name}"]`);
const clip = (page) => page.evaluate(() => navigator.clipboard.readText());

L.runFeature("editor PDF viewer", async ({ browser, page, run, mobilePage, bag }) => {
  await L.createProject(page, PROJECT);
  const project = `/projects/${PROJECT}/editor`;
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  for (const [path, content] of Object.entries(FILES)) await put(page, project, path, content);
  const phone = await mobilePage();
  for (const target of [phone, page]) await target.context().grantPermissions(["clipboard-read", "clipboard-write"], { origin: new URL(BASE).origin });
  const made = [];

  try {
    await run("phone: the library comes with the first PDF, the page fits the width", async () => {
      const loads = [];
      phone.on("request", (req) => { if (req.url().includes("pdfjs-dist")) loads.push(req.url()); });
      await open(phone, project, "note.md");
      await phone.waitForSelector(".cm-line");
      await sleep(800);
      assert(!loads.length, `loaded before a PDF: ${loads}`);
      await phone.keyboard.press("Escape");
      await open(phone, project, "linked.pdf");
      const got = await drawn(phone);
      assert(loads.length && loads.every((url) => /pdfjs-dist@\d+\.\d+\.\d+\//.test(url)), `no fixed version: ${loads}`);
      assert(got.count === 3 && got.page === 1 && got.over === 0 && got.sheets.every((w) => w > 360 && w <= 390), JSON.stringify(got));
      assert(!await phone.locator("dc-pdf-view :is(embed, object, iframe)").count(), "a plugin shows the PDF");
      assert(await phone.evaluate(() => globalThis.__ran === undefined), "the document's script ran");
    });

    await run("phone: a pinch zooms where the fingers are, sharp, and a finger pans the page", async () => {
      const hand = await touches(phone);
      const before = await spot(phone, 200, 400);
      const from = await read(phone);
      await hand.pinch(200, 400, 80, 240);
      assert(near(await spot(phone, 200, 400), before), `the point moved from ${before} to ${await spot(phone, 200, 400)}`);
      await until("a sharp page", () => phone.evaluate(() => {
        const ratio = Math.max(...[...document.querySelectorAll('dc-pdf-view .page[data-page-number="1"] canvas')].map((c) => c.width / c.getBoundingClientRect().width));
        return ratio >= devicePixelRatio * 0.98;
      }));
      const zoomed = await read(phone);
      assert(Math.abs(zoomed.zoom / from.zoom - 3) < 0.15 && zoomed.over > 300, JSON.stringify(zoomed));
      assert(await phone.evaluate(() => visualViewport.scale) === 1, "the cockpit zoomed with it");
      await hand.swipe([300, 400], [120, 400]);
      await sleep(400);
      assert((await read(phone)).left > zoomed.left + 100, "a finger does not pan sideways");
      assert(await tab(phone, "linked.pdf").evaluate((n) => n.classList.contains("active")), "the pan changed the tab");
      await phone.getByTitle("Fit to width").tap();
      await until("the fitted page", async () => (await read(phone)).over === 0);
      await phone.getByTitle("Zoom in").tap();
      const more = await read(phone);
      await phone.getByTitle("Zoom out").tap();
      const less = await read(phone);
      assert(more.zoom > from.zoom && less.zoom < more.zoom, `${from.zoom} ${more.zoom} ${less.zoom}`);
      await phone.getByTitle("Fit to width").tap();
    });

    await run("phone: a link jumps, a web link opens a tab, text goes to the clipboard, the file downloads", async () => {
      const links = phone.locator("dc-pdf-view .linkAnnotation a");
      await links.first().tap();
      await until("the third page", async () => (await read(phone)).seen.includes(3));
      assert(await phone.evaluate(() => location.hash) === "", "the jump changed the address");
      await goTo(phone, 1);
      await phone.context().route("https://example.com/**", (route) => route.fulfill({ body: "out", contentType: "text/html" }));
      const [out] = await Promise.all([phone.context().waitForEvent("page"), links.nth(1).tap()]);
      await out.waitForLoadState();
      assert(out.url() === "https://example.com/" && await out.evaluate(() => !window.opener && !document.referrer), "the web link knows where it comes from");
      await out.close();
      await phone.evaluate(() => getSelection().selectAllChildren(document.querySelector("dc-pdf-view .textLayer span")));
      await phone.keyboard.press("Control+c");
      assert(await clip(phone) === "Contents of the guide", await clip(phone));
      await open(phone, project, "a name with spaces.PDF");
      await drawn(phone);
      const [download] = await Promise.all([phone.waitForEvent("download"), phone.getByTitle("Download").tap()]);
      assert(download.suggestedFilename() === "a name with spaces.PDF", download.suggestedFilename());
    });

    await run("phone: 200 pages scroll, only those near the view are drawn", async () => {
      const start = Date.now();
      await open(phone, project, "long.pdf");
      const first = await drawn(phone);
      assert(Date.now() - start < 8000 && first.count === 200, `${Date.now() - start} ms`);
      const hand = await touches(phone);
      for (let i = 0; i < 4; i += 1) await hand.swipe([200, 600], [200, 200]);
      await until("a scrolled page", async () => (await read(phone)).page > 3);
      for (const number of [60, 130, 200]) {
        const got = await goTo(phone, number);
        assert(got.seen.includes(number) && got.drawn <= 12, JSON.stringify({ ...got, sheets: 0 }));
        assert((await phone.locator(`dc-pdf-view .page[data-page-number="${number}"] .textLayer`).innerText()).trim() === `Sheet ${number}`, `page ${number} shows another one`);
      }
      assert(!await phone.locator('dc-pdf-view .page[data-page-number="1"] canvas').count(), "a far page keeps its canvas");
    });

    await run("phone: the page and the zoom outlive another tab and a reload", async () => {
      await goTo(phone, 120);
      await (await touches(phone)).pinch(200, 400, 100, 180);
      await sleep(800);
      const before = await read(phone);
      const at = await spot(phone, 200, 400);
      await tab(phone, "note.md").tap();
      await phone.waitForSelector(".cm-line");
      assert(!await phone.locator("dc-pdf-view").count(), "the viewer outlives its tab");
      await tab(phone, "long.pdf").tap();
      for (const how of ["the tab", "the reload"]) {
        await drawn(phone);
        await sleep(400);
        const after = await read(phone);
        assert(after.zoom === before.zoom && near(await spot(phone, 200, 400), at), `${how}: ${JSON.stringify([after.page, after.zoom, before.zoom])} ${at} ${await spot(phone, 200, 400)}`);
        if (how === "the tab") await phone.reload({ waitUntil: "domcontentloaded" });
      }
    });

    await run("phone: a large PDF shows before all of it is read, its parts come as parts", async () => {
      await put(page, project, "heavy.pdf", heavy(10));
      const answers = [];
      const note = (res) => { if (res.url().includes("/editor/raw?")) answers.push([res.request().headers().range ? "part" : "whole", res.status()].join(" ")); };
      phone.on("response", note);
      const cdp = await phone.context().newCDPSession(phone);
      await open(phone, project, "note.md");
      await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 20, downloadThroughput: 1e6, uploadThroughput: 1e6 });
      // Chromium reports a body as canceled although a script read it to its end.
      const whole = new Promise((resolve) => {
        for (const end of ["requestfinished", "requestfailed"]) phone.on(end, (req) => { if (req.url().includes("/editor/raw?") && !req.headers().range) resolve(Date.now()); });
      });
      await open(phone, project, "heavy.pdf");
      const got = await drawn(phone);
      const shown = Date.now();
      assert(got.count === 10, JSON.stringify(got));
      assert((await goTo(phone, 9)).seen.includes(9), "page 9 does not show");
      assert(await whole > shown + 1000, `the first page waited for the whole file, ${await whole - shown} ms`);
      await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
      phone.off("response", note);
      const kinds = [...new Set(answers)].sort();
      assert(kinds.join() === "part 206,whole 200" && answers.filter((a) => a === "whole 200").length === 1, `${kinds} ${answers.length}`);
    });

    await run("phone: leaving the page field goes to the typed page, Escape does not", async () => {
      await open(phone, project, "long.pdf");
      await drawn(phone);
      await goTo(phone, 120);
      const field = phone.locator(".dc-pdf-page");
      const leaves = [
        [55, () => field.evaluate((n) => n.blur())],
        [90, () => phone.getByTitle("Zoom in").tap()],
        [77, () => phone.touchscreen.tap(200, 500)],
      ];
      for (const [number, leave] of leaves) {
        await field.tap();
        await phone.keyboard.type(String(number));
        await leave();
        await until(`page ${number}`, async () => (await read(phone)).seen.includes(number));
      }
      for (const end of [false, true]) {
        await goTo(phone, 120);
        await field.tap();
        // After a tap Safari leaves a cursor where a selection was.
        await field.evaluate((n, last) => n.setSelectionRange(last ? n.value.length : 0, last ? n.value.length : 0), end);
        await phone.keyboard.type("77");
        const typed = await field.inputValue();
        assert(typed === "77", `the field reads ${typed}`);
        await field.evaluate((n) => n.blur());
        await until("page 77", async () => (await read(phone)).page === 77);
      }
      await sleep(400);
      for (const keys of [["1", "2", "Escape"], ["Backspace"], ["x"], []]) {
        const { top } = await read(phone);
        await field.tap();
        for (const key of keys) await phone.keyboard.press(key);
        await field.evaluate((n) => n.blur());
        await sleep(300);
        const after = await read(phone);
        assert(after.page === 77 && after.top === top, `${keys}: ${after.page} ${after.top}, was ${top}`);
      }
    });

    await run("phone: an ended session says so, Try again shows the PDF after a login", async () => {
      await open(phone, project, "linked.pdf");
      await drawn(phone);
      await tab(phone, "note.md").tap();
      await phone.waitForSelector(".cm-line");
      const cookies = await phone.context().cookies();
      await phone.context().clearCookies();
      try {
        await tab(phone, "linked.pdf").tap();
        await phone.locator("dc-pdf-view").getByText("The session has expired.").waitFor({ timeout: 10000 });
      } finally {
        await phone.context().addCookies(cookies);
      }
      await phone.locator("dc-pdf-view").getByRole("button", { name: "Try again" }).tap();
      assert((await drawn(phone)).count === 3, "Try again shows nothing");
    });

    await run("phone: Try again brings the library that did not load", async () => {
      for (const part of ["pdf.min.mjs", "pdf_viewer.mjs", "pdf.worker.min.mjs"]) {
        const context = await L.newMobile(browser);
        await context.addCookies(await phone.context().cookies());
        const fresh = await context.newPage();
        const cut = (url) => url.pathname.endsWith(part);
        await context.route(cut, (route) => route.abort());
        await open(fresh, project, "linked.pdf");
        const note = fresh.locator("dc-pdf-view").getByText("The PDF viewer could not be loaded.");
        await note.waitFor({ timeout: 15000 });
        await context.unroute(cut);
        await fresh.locator("dc-pdf-view").getByRole("button", { name: "Try again" }).tap();
        assert((await drawn(fresh)).count === 3 && !await note.count(), `${part}: Try again shows nothing`);
        assert(fresh.workers().length === 1, `${part}: ${fresh.workers().length} workers`);
        await context.close();
      }
    });

    await run("phone: a broken PDF and one with a password say so and offer the download", async () => {
      for (const [name, text] of [["broken.pdf", "The PDF is broken, the viewer cannot open it."], ["locked.pdf", "The PDF has a password, the viewer cannot open it."]]) {
        await open(phone, project, name);
        await phone.locator("dc-pdf-view").getByText(text).waitFor({ timeout: 10000 });
        const [download] = await Promise.all([phone.waitForEvent("download"), phone.locator("dc-pdf-view").getByRole("button", { name: "Download" }).tap()]);
        assert(download.suggestedFilename() === name, download.suggestedFilename());
      }
    });

    await run("desktop: pages of every size stand whole and upright, in both themes", async () => {
      await open(page, project, "mixed.pdf");
      const got = await drawn(page);
      const [upright, wide, turned] = got.sheets;
      assert(got.over === 0 && wide > got.width - 30 && Math.abs(upright / wide - 0.5) < 0.02 && Math.abs(turned / wide - 842 / 1190) < 0.02, JSON.stringify(got));
      const colors = async (scheme) => {
        await page.emulateMedia({ colorScheme: scheme });
        await sleep(300);
        return page.evaluate(() => [".dc-pdf-body", ".page"].map((s) => getComputedStyle(document.querySelector(`dc-pdf-view ${s}`)).backgroundColor));
      };
      const light = await colors("light");
      const dark = await colors("dark");
      await page.emulateMedia({ colorScheme: null });
      assert(light[1] === "rgb(255, 255, 255)" && dark[1] === light[1] && dark[0] !== light[0], `${light} ${dark}`);
    });

    await run("desktop: the mouse selects a line, the wheel with Ctrl zooms, the keys scroll", async () => {
      await open(page, project, "linked.pdf");
      await drawn(page);
      const line = await page.locator("dc-pdf-view .textLayer span").first().boundingBox();
      await page.mouse.move(line.x + 1, line.y + line.height / 2);
      await page.mouse.down();
      await page.mouse.move(line.x + line.width - 1, line.y + line.height / 2, { steps: 6 });
      await page.mouse.up();
      await page.keyboard.press("Control+c");
      assert(await clip(page) === "Contents of the guide", await clip(page));
      const { zoom, top } = await read(page);
      await page.keyboard.press("PageDown");
      await until("the next screen", async () => (await read(page)).top > top + 200);
      await sleep(600);
      const at = await spot(page, 800, 500);
      await page.mouse.move(800, 500);
      await page.keyboard.down("Control");
      await page.mouse.wheel(0, -100);
      await page.keyboard.up("Control");
      await until("the zoom", async () => (await read(page)).zoom > zoom);
      assert(near(await spot(page, 800, 500), at), "the zoom left the pointer");
    });

    await run("desktop: a move to another group keeps the page and the zoom", async () => {
      await open(page, project, "long.pdf");
      await drawn(page);
      await goTo(page, 80);
      await page.getByTitle("Zoom in").click();
      await sleep(600);
      const before = await read(page);
      for (const label of ["Split right", "Move to group 1"]) {
        await tab(page, "long.pdf").click({ button: "right" });
        await page.locator(".dc-context-menu .dropdown-item:visible", { hasText: label }).first().click();
        await sleep(500);
        const after = await drawn(page, label === "Split right" ? 1 : 0);
        assert(after.page === 80 && after.zoom === before.zoom && Math.abs(after.top - before.top) < 6, `${label}: ${after.page} ${after.zoom} ${after.top}, was ${before.zoom} ${before.top}`);
        assert(label !== "Split right" || after.width < before.width - 100, "the group is as wide as before");
      }
    });

    await run("desktop: a file changed on disk shows when its tab comes back, a deleted one says so", async () => {
      await put(page, project, "live.pdf", book(2, "Old"));
      await open(page, project, "live.pdf");
      assert((await drawn(page)).count === 2, "the first state");
      await put(page, project, "live.pdf", book(5, "New"));
      await tab(page, "long.pdf").click();
      await drawn(page);
      await tab(page, "live.pdf").click();
      await until("the new state", async () => (await drawn(page)).count === 5);
      assert((await page.locator("dc-pdf-view .textLayer").first().innerText()).trim() === "New 1", "the old text");
      await tab(page, "long.pdf").click();
      await page.route("**/editor/raw?path=live.pdf", (route) => route.fulfill({ status: 404, body: "gone" }));
      await tab(page, "live.pdf").click();
      await page.locator("dc-pdf-view").getByText("The file could not be loaded.").waitFor({ timeout: 10000 });
      await page.unroute("**/editor/raw?path=live.pdf");
      await page.locator("dc-pdf-view").getByRole("button", { name: "Try again" }).click();
      assert((await drawn(page)).count === 5, "Try again shows nothing");
      assert(page.workers().length > 0, "no worker reads the PDF");
      for (let left = await page.locator(".editor-tab").count(); left > 0; left -= 1) await page.locator(".editor-tab").first().click({ button: "middle" });
      await until("the end of the workers", () => page.workers().length === 0);
    });

    await run("phone: an assistant, a global trigger and a guest open a PDF the same way", async () => {
      await page.goto(`${BASE}/assistants`, { waitUntil: "domcontentloaded" });
      const assistant = await act(page, "/assistants/new", { form: "new", coder: "claude" });
      assert(assistant.body.id, JSON.stringify(assistant));
      made.push([`/assistants/${assistant.body.id}`, { form: "delete" }]);
      const trigger = await act(page, "/triggers", { form: "new", name: `Pdf ${TAG}`, event: "cron", spec: "0 5 * * *", timezone: "UTC", task: "Say hello", coder: "claude", model: "cli" });
      assert(trigger.body.id, JSON.stringify(trigger));
      made.push(["/triggers", { form: "remove", id: trigger.body.id }]);
      const link = await act(page, "/settings/sharing/new", { amount: "1", unit: "hours", name: `pdf${TAG}`, project: PROJECT });
      const token = (link.text.match(/\/share\/([\w-]+)"/) || [])[1];
      assert(token, `no link: ${link.status}`);
      const context = await L.newMobile(browser);
      const guest = await context.newPage();
      L.wirePage(guest, bag);
      for (const [target, base, dir] of [[phone, `/assistants/${assistant.body.id}/editor`, "assistant-files/"], [phone, `/triggers/${trigger.body.id}/editor`, "trigger-files/"], [guest, `/share/${token}${project}`, ""]]) {
        if (dir) await put(page, base, `${dir}linked.pdf`, FILES["linked.pdf"]);
        await open(target, base, `${dir}linked.pdf`);
        const got = await drawn(target);
        assert(got.count === 3 && got.over === 0, `${base}: ${JSON.stringify(got)}`);
        await target.locator("dc-pdf-view .linkAnnotation a").first().tap();
        await until("the third page", async () => (await read(target)).seen.includes(3));
        await target.reload({ waitUntil: "domcontentloaded" });
        await drawn(target);
      }
      await context.close();
    });
  } finally {
    await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    for (const [url, fields] of made) await act(page, url, fields).catch(() => {});
    await L.deleteProject(page, PROJECT);
  }
});
