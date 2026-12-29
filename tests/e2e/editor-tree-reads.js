const L = require("./lib");
const { answered } = require("./routes");
const { BASE, assert, sleep } = L;

// Not a runner of its own: editor.js runs these on a page and a project of
// their own. The file tree stands empty while its root is read again. Until the
// answer is there a second read can overtake the first, and each of them can
// fail. The routes put the reads into the one order that hurts. The rows of an
// unfolded folder come later still, and the reader may scroll before they do.

const TOP = 420;
const REFRESH = "[data-editor-refresh]";
const ROW = ".editor-tree .editor-item";
const rootList = (url) => url.pathname.endsWith("/editor/list") && url.searchParams.get("path") === "";
const rowOf = (path) => `.editor-tree .editor-item[data-path="${path}"]`;

async function treeReadChecks({ ctx, run, bag, tag, openRowMenu, menuItem, mobilePage }) {
  const project = `zztc-r-${tag}`;
  const own = { consoleErrors: [], pageErrors: bag.pageErrors };
  const page = await ctx.newPage();
  L.wirePage(page, own);
  let made = false;
  let written = 0;
  let out = 0;
  let last = 0;
  const lists = (r) => r.url().includes("/editor/list?");
  page.on("request", (r) => { if (lists(r)) { out += 1; last = Date.now(); } });
  for (const over of ["requestfinished", "requestfailed"]) page.on(over, (r) => { if (lists(r)) { out -= 1; last = Date.now(); } });

  // Nobody reads the tree, and the disk's own news of the last write is through.
  const quiet = async (ms = 1500) => {
    for (const end = Date.now() + 30000; out > 0 || Date.now() - last < ms;) {
      assert(Date.now() < end, "the tree never stopped reading");
      await sleep(50);
    }
  };
  const top = () => page.evaluate(() => Math.round(document.querySelector(".editor-tree").scrollTop));
  const post = (route, fields) => page.evaluate(async ([project, route, fields]) => {
    const res = await fetch(`/projects/${project}/editor/${route}`, {
      method: "POST",
      headers: { "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
      body: new URLSearchParams(fields),
    });
    if (!res.ok) throw new Error(`${route} ${JSON.stringify(fields)}: ${res.status}`);
  }, [project, route, fields]);
  // The commit view, one of the places the tree is hidden behind, needs a repository.
  const repository = async () => {
    const shell = await L.createShell(page, project);
    await page.waitForSelector("#terminal .xterm-screen canvas", { timeout: 15000 });
    await page.evaluate((href) => fetch(`${href}/input`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
      body: JSON.stringify({ items: [{ raw: "git init -q\r" }] }),
    }), new URL(shell).pathname);
    await answered(page, async (url) => (await (await fetch(url, { headers: { Accept: "application/json" } })).json()).repo, `/projects/${project}/editor/git/changes`, 30000);
    await L.deleteShell(page, shell);
  };
  const write = () => post("file", { path: `zz_${String(written += 1).padStart(3, "0")}.txt`, content: "x" });

  async function ready() {
    const editor = `${BASE}/projects/${project}/editor`;
    if (!made) {
      made = true;
      await L.createProject(page, project);
      await page.goto(editor, { waitUntil: "domcontentloaded" });
      await post("mkdir", { path: "aa" });
      for (let i = 0; i < 60; i += 1) await post("file", { path: `row_${String(i).padStart(2, "0")}.txt`, content: "x" });
      await post("file", { path: "aa/one.txt", content: "x" });
    }
    await page.goto(editor, { waitUntil: "domcontentloaded" });
    await page.waitForSelector(".cm-editor", { state: "attached", timeout: 15000 });
    await page.waitForSelector(rowOf("row_00.txt"), { timeout: 10000 });
    await quiet();
    await scrollTo(TOP);
    assert((await top()) === TOP, `the tree did not scroll: ${await top()}`);
  }

  // hold answers the reads of the root by turn: steps[n] gets the read and
  // came, whose nth promise is through once that read is on its way.
  async function hold(steps, body) {
    let asked = 0;
    const came = steps.map(() => {
      let open;
      const gate = new Promise((done) => { open = done; });
      return Object.assign(gate, { open });
    });
    const handler = async (route) => {
      const n = asked;
      asked += 1;
      came[n]?.open();
      const go = () => route.continue().catch(() => {});
      await (steps[n] || go)({ came, go, fail: () => route.abort().catch(() => {}) });
    };
    await page.route(rootList, handler);
    try {
      await body(came);
    } finally {
      await page.unroute(rootList, handler);
    }
    return asked;
  }

  // slowFolder unfolds aa and lets its rows take their time from then on.
  async function slowFolder(body) {
    if (!(await page.isVisible(rowOf("aa/one.txt")))) await page.click(rowOf("aa"));
    await page.waitForSelector(rowOf("aa/one.txt"), { timeout: 8000 });
    const slow = (url) => url.pathname.endsWith("/editor/list") && url.searchParams.get("path") === "aa";
    await page.route(slow, async (route) => { await sleep(1500); await route.continue().catch(() => {}); });
    try {
      await body();
    } finally {
      await page.unroute(slow);
    }
  }
  const scrollTo = async (to, p = page) => {
    await p.evaluate((at) => { document.querySelector(".editor-tree").scrollTop = at; }, to);
    await sleep(500);
  };

  const waitsForSecond = async ({ came, go }) => { await came[1]; await go(); };
  const pass = ({ go }) => go();
  const second = (came) => Promise.race([came[1], sleep(15000).then(() => { throw new Error("no second read of the root came"); })]);
  // The write reaches the page over its stream, which a loading page has yet to open.
  const writeUntil = async (gate) => {
    let through = false;
    void gate.then(() => { through = true; });
    for (const end = Date.now() + 15000; !through;) {
      assert(Date.now() < end, "no write made the page read the root");
      await write();
      await Promise.race([gate, sleep(1500)]);
    }
  };
  const stands = async (what) => {
    await page.waitForSelector(ROW, { timeout: 10000 }).catch(() => { throw new Error(`${what}: the tree stayed empty`); });
    await quiet();
    // The place comes back with the frame that shows the tree again.
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    const at = await top();
    assert(Math.abs(at - TOP) <= 2, `${what}: the tree jumped: ${TOP} -> ${at}`);
  };

  try {
    await run("the tree keeps its place when a second read overtakes the first", async () => {
      await ready();
      const said = [];
      for (const [what, act] of [
        ["a write during Refresh", async () => { await page.click(REFRESH); await write(); }],
        ["Refresh twice", async () => { await page.click(REFRESH); await page.click(REFRESH); }],
      ]) {
        const reads = await hold([waitsForSecond, pass], async (came) => { await act(); await second(came); await stands(what); });
        said.push(`${what} ${reads} reads`);
        await ready();
      }
      await openRowMenu(page, rowOf("row_25.txt"));
      const held = await top();
      assert(held === TOP, `the menu moved the tree to ${held}`);
      await hold([waitsForSecond, pass], async (came) => {
        await menuItem(page, "Delete").click();
        await L.confirmSwal(page);
        await second(came);
        await stands("an own delete");
        assert(!(await page.$(rowOf("row_25.txt"))), "the deleted file is still in the tree");
      });
      return said.join(", ");
    });

    await run("the tree keeps its place when a refresh and a write come while its folders still load", async () => {
      await ready();
      await scrollTo(0);
      await slowFolder(async () => {
        await scrollTo(TOP);
        const loaded = page.waitForResponse((r) => r.url().endsWith("/editor/list?path=aa"), { timeout: 15000 });
        const folderAsked = page.waitForRequest((r) => r.url().endsWith("/editor/list?path=aa"), { timeout: 15000 });
        await hold([pass, async ({ came, go }) => { await came[2]; await go(); }, pass], async (came) => {
          await page.click(REFRESH);
          await folderAsked;
          await page.click(REFRESH);
          await loaded;
          await sleep(300);
          await writeUntil(came[2]);
          await stands("the write after both");
        });
      });
    });

    await run("a reload brings the tree back at its place when a second read overtakes its first", async () => {
      await ready();
      await hold([waitsForSecond, async ({ go }) => { await sleep(2000); await go(); }], async (came) => {
        await page.reload({ waitUntil: "domcontentloaded" });
        await writeUntil(came[1]);
        await stands("the reload");
      });
    });

    await run("the place of the tree outlives a reload while the tree waits", async () => {
      await ready();
      const never = () => new Promise(() => {});
      await hold([never, pass], async () => {
        await page.click(REFRESH);
        await sleep(1000);
        await page.reload({ waitUntil: "domcontentloaded" });
        await stands("a reload in the middle of a refresh");
      });
    });

    await run("the place of the tree outlives a fold while the tree waits", async () => {
      await ready();
      let answer;
      const asked = new Promise((done) => { answer = done; });
      await hold([async ({ go }) => { await asked; await go(); }], async () => {
        await page.click(REFRESH);
        await sleep(1000);
        await page.click("[data-editor-drawer-toggle]");
        await page.waitForSelector(".editor-tree", { state: "hidden", timeout: 4000 });
        answer();
        await page.waitForSelector(ROW, { state: "attached", timeout: 10000 });
        await quiet();
        await page.click("[data-editor-drawer-toggle]");
        await page.waitForSelector(".editor-tree", { state: "visible", timeout: 4000 });
        await stands("a fold in the middle of a refresh");
      });
    });

    const box = () => page.evaluate(() => {
      const tree = document.querySelector(".editor-tree");
      return { rows: tree.querySelectorAll(".editor-item").length, error: tree.querySelector(":scope > .text-danger")?.textContent || "", text: tree.textContent.trim().slice(0, 60) };
    });
    await run("a second read that fails leaves the tree not at Loading, and the next one brings it back at its place", async () => {
      for (const [what, back] of [["Refresh", () => page.click(REFRESH)], ["a write", write]]) {
        await ready();
        await hold([waitsForSecond, ...Array(9).fill(({ fail }) => fail())], async (came) => {
          await page.click(REFRESH);
          await write();
          await second(came);
          await quiet(500);
          const failed = await box();
          assert(failed.error && !failed.rows, `the second read failed and the tree shows "${failed.text}"`);
        });
        await back();
        await stands(`${what} after the failed read`);
      }
    });

    await run("a first read that fails behind the second leaves the tree standing", async () => {
      await ready();
      await hold([async ({ came, fail }) => { await came[1]; await sleep(1500); await fail(); }, pass], async (came) => {
        await page.click(REFRESH);
        await page.click(REFRESH);
        await second(came);
        await page.waitForSelector(ROW, { timeout: 10000 });
        await quiet(500);
        const late = await box();
        assert(late.rows > 50, `the first read failed behind the second and took the tree away: "${late.text}"`);
        await stands("the first read failing late");
      });
    });

    await run("a new folder stays the picked row when a second read overtakes", async () => {
      await ready();
      await scrollTo(0);
      // An open file is the row a rebuild picks on its own.
      await page.click(rowOf("row_01.txt"));
      await page.waitForSelector('.editor-tab[data-path="row_01.txt"].active', { timeout: 8000 });
      await openRowMenu(page, rowOf("row_00.txt"));
      await menuItem(page, "New folder").click();
      await page.waitForSelector(".swal2-input", { state: "visible", timeout: 4000 });
      await page.fill(".swal2-input", "bb");
      await hold([waitsForSecond, async ({ go }) => { await sleep(600); await go(); }], async (came) => {
        await page.click(".swal2-confirm");
        await second(came);
        await page.waitForSelector(rowOf("bb"), { timeout: 10000 });
        await quiet();
      });
      const picked = await page.$$eval(".editor-tree .editor-item.selected", (rows) => rows.map((row) => row.dataset.path));
      assert(picked.join() === "bb", `the new folder is not the picked row: ${picked.join() || "none"}`);
    });

    // Where a row stands from the top of the tree, the first one in view or path.
    const seenRow = (p, path = "") => p.evaluate((path) => {
      const tree = document.querySelector(".editor-tree");
      const from = tree.getBoundingClientRect().top;
      const row = [...tree.querySelectorAll(".editor-item")].find((el) => (path ? el.dataset.path === path : el.getBoundingClientRect().bottom > from + 1));
      return { path: row?.dataset.path || "", off: row ? Math.round(row.getBoundingClientRect().top - from) : 0, top: Math.round(tree.scrollTop), all: !!tree.querySelector('[data-path="aa/one.txt"]') };
    }, path);
    const still = async (p, path) => {
      let seen = await seenRow(p, path);
      for (const end = Date.now() + 4000; Date.now() < end;) {
        await sleep(120);
        const next = await seenRow(p, path);
        if (next.path === seen.path && next.off === seen.off) return next;
        seen = next;
      }
      throw new Error(`the tree never came to rest: ${JSON.stringify(seen)}`);
    };
    // scrolled plays a load or a Refresh whose folder waits until the reader has
    // scrolled, and answers where the first row in view stood before and stands
    // after its rows came.
    const scrolled = async (p, what, act, scroll) => {
      let go;
      const waits = new Promise((done) => { go = done; });
      const slow = (url) => url.pathname.endsWith("/editor/list") && url.searchParams.get("path") === "aa";
      const handler = async (route) => { await waits; await route.continue().catch(() => {}); };
      await p.route(slow, handler);
      try {
        await act();
        await p.waitForSelector(rowOf("row_00.txt"), { state: "attached", timeout: 15000 });
        await sleep(400);
        if (scroll) await scroll();
        const mine = await still(p);
        assert(!mine.all, `${what}: the folder came before the scroll`);
        go();
        await p.waitForSelector(rowOf("aa/one.txt"), { state: "attached", timeout: 10000 });
        await sleep(400);
        return { mine, now: await still(p, mine.path) };
      } finally {
        go();
        await p.unroute(slow, handler);
      }
    };
    const keeps = (what, { mine, now }) => {
      assert(mine.top > 100 && Math.abs(mine.top - TOP) > 60, `${what}: the scroll is no place of its own: ${JSON.stringify(mine)}`);
      assert(Math.abs(now.off - mine.off) <= 2, `${what}: the reader's scroll was dropped: ${JSON.stringify(mine)} -> ${JSON.stringify(now)}`);
    };
    const unfolded = async () => {
      await ready();
      await scrollTo(0);
      if (!(await page.isVisible(rowOf("aa/one.txt")))) await page.click(rowOf("aa"));
      await page.waitForSelector(rowOf("aa/one.txt"), { timeout: 8000 });
      await scrollTo(TOP);
    };
    const reload = (p) => () => p.reload({ waitUntil: "domcontentloaded" });

    await run("a scroll made while the folders still load is the new place of the tree", async () => {
      await unfolded();
      const wheel = async () => {
        const box = await page.locator(".editor-tree").boundingBox();
        await page.mouse.move(box.x + 80, box.y + 200);
        for (let i = 0; i < 4; i += 1) { await page.mouse.wheel(0, 60); await sleep(40); }
      };
      const keys = async () => {
        await page.focus(".editor-tree");
        await page.keyboard.press("PageDown");
      };
      for (const [what, act, scroll] of [["a reload", reload(page), wheel], ["Refresh", () => page.click(REFRESH), wheel], ["Refresh and a key", () => page.click(REFRESH), keys]]) {
        await scrollTo(TOP);
        const moved = await scrolled(page, what, act, scroll);
        keeps(what, moved);
        // The place is kept like any other: the next reload brings it back.
        await reload(page)();
        await page.waitForSelector(rowOf("aa/one.txt"), { timeout: 15000 });
        await sleep(400);
        const again = await still(page);
        assert(Math.abs(again.top - moved.now.top) <= 2, `${what}: the next reload lost the new place: ${moved.now.top} -> ${again.top}`);
      }
    });

    await run("phone: a swipe made while the folders still load is the new place of the tree", async () => {
      await unfolded();
      const phone = await mobilePage();
      const cdp = await phone.context().newCDPSession(phone);
      const drawer = async () => {
        if (!(await phone.$(".editor.editor-drawer-open"))) await phone.tap("[data-editor-drawer-toggle]");
        await phone.waitForSelector(".editor.editor-drawer-open", { timeout: 4000 });
        await sleep(300);
      };
      const swipe = async () => {
        await drawer();
        const box = await phone.locator(".editor-tree").boundingBox();
        const x = box.x + 110;
        let y = box.y + box.height - 100;
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] });
        for (let i = 0; i < 12; i += 1) {
          y -= 22;
          await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y }] });
          await sleep(16);
        }
        await sleep(120);
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
      };
      await phone.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await phone.waitForSelector(rowOf("aa"), { state: "attached", timeout: 15000 });
      await drawer();
      if (!(await phone.$(rowOf("aa/one.txt")))) await phone.tap(rowOf("aa"));
      await phone.waitForSelector(rowOf("aa/one.txt"), { timeout: 8000 });
      const put = async () => {
        await phone.evaluate((at) => { document.querySelector(".editor-tree").scrollTop = at; }, TOP);
        await sleep(500);
      };
      for (const [what, act] of [["a reload", reload(phone)], ["Refresh", () => phone.tap(REFRESH)]]) {
        await put();
        keeps(what, await scrolled(phone, what, act, swipe));
      }
    });

    await run("a tree the reader does not scroll goes back to its place once its folders are there", async () => {
      await unfolded();
      // The desktop's tree is folded away and shown again while a folder still
      // loads: it goes to its place at once, and the rows that come move it.
      const fold = async () => {
        await page.click("[data-editor-drawer-toggle]");
        await page.waitForSelector(".editor-tree", { state: "hidden", timeout: 4000 });
        await page.click("[data-editor-drawer-toggle]");
        await page.waitForSelector(".editor-tree", { state: "visible", timeout: 4000 });
      };
      for (const [what, act, meanwhile] of [["a reload", reload(page)], ["Refresh", () => page.click(REFRESH)], ["Refresh and a fold", () => page.click(REFRESH), fold]]) {
        await scrollTo(TOP);
        const { now } = await scrolled(page, what, act, meanwhile);
        assert(Math.abs(now.top - TOP) <= 2, `${what}: the tree jumped: ${TOP} -> ${now.top}`);
      }
      // A press in the tree is no scroll, before the fold as little as after it.
      const click = () => page.click(rowOf("row_02.txt"));
      const menu = async () => {
        await openRowMenu(page, rowOf("row_03.txt"));
        await page.keyboard.press("Escape");
        await page.waitForSelector(".dc-context-menu", { state: "hidden", timeout: 4000 });
      };
      const wrong = [];
      let last = "aa/one.txt";
      const holds = async (what, ...steps) => {
        await scrollTo(TOP);
        await scrolled(page, what, () => page.click(REFRESH), async () => { for (const step of steps) { await step(); await sleep(200); } });
        const read = async () => {
          await page.waitForSelector(rowOf(last), { state: "attached", timeout: 15000 });
          await sleep(400);
          return (await still(page)).top;
        };
        const now = await read();
        await reload(page)();
        const again = await read();
        if (Math.abs(now - TOP) > 2 || Math.abs(again - TOP) > 2) wrong.push(`${what}: ${TOP} -> ${now}, after a reload ${again}`);
      };
      await holds("a click on a file, then a fold", click, fold);
      await holds("a row's menu, then a fold", menu, fold);
      // With less to scroll the browser moves the tree up to its end. That is no
      // scroll of the reader either. The checks before left files, so the tree says
      // how much has to go until its end stands above TOP.
      const size = page.viewportSize();
      const { less, many } = await page.evaluate((end) => {
        const tree = document.querySelector(".editor-tree");
        const less = tree.scrollHeight - tree.clientHeight - end;
        const files = [...tree.querySelectorAll(".editor-file")];
        return { less, many: files.slice(-Math.ceil(less / files[0].offsetHeight)).map((row) => row.dataset.path) };
      }, TOP - 200);
      const taller = () => page.setViewportSize({ width: size.width, height: size.height + less });
      const back = () => page.setViewportSize(size);
      const toggle = () => page.click("[data-editor-drawer-toggle]");
      const movedUp = async () => { const { top: at } = await still(page); assert(at < TOP - 60, `the browser did not move the tree: ${TOP} -> ${at}`); };
      const each = async (route, fields, state) => {
        for (const path of many) await post(route, { path, ...fields });
        await page.waitForSelector(rowOf(many.at(-1)), { state, timeout: 15000 });
      };
      try {
        await holds("a fold, then a taller window", fold, taller, movedUp, back);
        await holds("a window that gets taller while the tree is folded away", fold, toggle, taller, toggle, movedUp, back);
        await holds("a fold, then files that go", fold, () => each("delete", {}, "detached"), movedUp, () => each("file", { content: "x" }, "attached"));
      } finally {
        await back();
      }
      // A folder in the folder: the rows of the first one move the tree after
      // the click, while those of the second are still to come.
      last = "aa/in/two.txt";
      await post("mkdir", { path: "aa/in" });
      await post("file", { path: last, content: "x" });
      await reload(page)();
      await page.click(rowOf("aa/in"), { timeout: 15000 });
      await page.waitForSelector(rowOf(last), { state: "attached", timeout: 8000 });
      await quiet();
      const inner = (url) => url.pathname.endsWith("/editor/list") && url.searchParams.get("path") === "aa/in";
      await page.route(inner, async (route) => {
        await page.waitForSelector(rowOf("aa/one.txt"), { state: "attached", timeout: 10000 }).catch(() => {});
        await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(done))))).catch(() => {});
        await route.continue().catch(() => {});
      });
      try {
        await holds("a fold, then a click in the tree", fold, () => page.click(rowOf("row_26.txt")));
      } finally {
        await page.unroute(inner);
        await post("delete", { path: "aa/in" });
      }
      assert(!wrong.length, `the tree lost its place after ${wrong.join("; ")}`);
    });

    await run("a revealed file stays in view when a second read overtakes and folders still load", async () => {
      await ready();
      await page.click(rowOf("row_59.txt"));
      const tab = '.editor-tab[data-path="row_59.txt"]';
      await page.waitForSelector(`${tab}.active`, { timeout: 8000 });
      await scrollTo(0);
      await slowFolder(async () => {
        await page.click(tab, { button: "right" });
        await page.waitForSelector(".dc-context-menu", { state: "visible", timeout: 4000 });
        await hold([waitsForSecond, pass], async (came) => {
          await menuItem(page, "Reveal in tree").click();
          await writeUntil(came[1]);
          await page.waitForSelector(rowOf("row_59.txt"), { timeout: 10000 });
          await quiet();
        });
      });
      const seen = await page.evaluate((sel) => {
        const box = document.querySelector(".editor-tree").getBoundingClientRect();
        const row = document.querySelector(sel).getBoundingClientRect();
        return { row: Math.round(row.top - box.top), height: Math.round(box.height), in: row.top >= box.top && row.bottom <= box.bottom };
      }, rowOf("row_59.txt"));
      assert(seen.in, `the revealed file is out of view: ${JSON.stringify(seen)}`);
    });

    await run("a folder link of a preview brings its folder into view out of a hidden tree, and a reload keeps it there", async () => {
      const folder = "dir_39";
      const link = "[data-editor-preview-pane] a";
      await ready();
      for (let i = 0; i < 40; i += 1) await post("mkdir", { path: `dir_${String(i).padStart(2, "0")}` });
      await post("file", { path: "links.md", content: `[the folder](${folder})\n` });
      await repository();
      const phone = await mobilePage();
      const inView = (p) => p.evaluate((sel) => {
        const box = document.querySelector(".editor-tree").getBoundingClientRect();
        const row = document.querySelector(sel)?.getBoundingClientRect();
        return !!row && row.height > 0 && row.top >= box.top - 1 && row.bottom <= box.bottom + 1;
      }, rowOf(folder));
      const drawer = async (open) => {
        if (!!(await phone.$(".editor.editor-drawer-open")) !== open) await (open ? phone.tap("[data-editor-drawer-toggle]") : phone.evaluate(() => document.querySelector("[data-editor-backdrop]").click()));
        await phone.waitForFunction((open) => !!document.querySelector(".editor.editor-drawer-open") === open, open, { timeout: 4000 });
        await sleep(300);
      };
      const load = async (p, act) => {
        await act();
        await p.waitForSelector(rowOf(folder), { state: "attached", timeout: 15000 });
        await still(p);
      };
      // follow clicks the link with the folders' answers at hand, as from a cockpit
      // on the same machine: the rows are in before the browser draws the tree. It
      // answers what went another way.
      const follow = (p) => p.evaluate(async ([link, sel]) => {
        const tree = document.querySelector(".editor-tree");
        const old = tree.querySelector(sel);
        const base = `${location.pathname}/list?path=`;
        const kept = new Map();
        for (const path of ["", ...[...tree.querySelectorAll(".editor-dir")].map((row) => row.dataset.path)]) {
          const url = base + encodeURIComponent(path);
          kept.set(url, await (await fetch(url)).json());
        }
        const real = window.fetch;
        window.fetch = (url, ...rest) => (kept.has(url) ? Promise.resolve({ ok: true, status: 200, json: async () => structuredClone(kept.get(url)) }) : real(url, ...rest));
        try {
          return await new Promise((done) => {
            setTimeout(() => done("the tree did not show"), 8000);
            new ResizeObserver((entries, seen) => {
              if (!tree.clientHeight) return;
              seen.disconnect();
              const row = tree.querySelector(sel);
              done(row && row !== old ? "" : "the browser drew the tree before its rows were in");
            }).observe(tree);
            document.querySelector(link).click();
          });
        } finally {
          window.fetch = real;
        }
      }, [link, rowOf(folder)]);
      const commit = async (p) => {
        await p.click("[data-editor-commit-toggle]");
        await p.waitForSelector("[data-editor-commit]", { state: "visible", timeout: 4000 });
      };
      const previewed = new Set();
      const wrong = [];
      for (const [what, p, hide] of [
        ["folded away", page, () => page.click("[data-editor-drawer-toggle]")],
        ["the commit view in its place", page, () => commit(page)],
        ["phone, the commit view in its place", phone, async () => { await commit(phone); await drawer(false); }],
      ]) {
        await load(p, () => p.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" }));
        if (p === phone) await drawer(true);
        if (!previewed.has(p)) {
          previewed.add(p);
          await p.click(rowOf("links.md"));
          const tab = '.editor-tab[data-path="links.md"]';
          await p.waitForSelector(`${tab}.active`, { timeout: 8000 });
          await openRowMenu(p, tab);
          await menuItem(p, "Show preview").click();
        }
        await p.waitForSelector(link, { state: "attached", timeout: 8000 });
        if (p === phone) await drawer(true);
        await scrollTo(0, p);
        assert(!(await inView(p)), `${what}: the folder is in view before the click`);
        await hide();
        await p.waitForSelector(".editor-tree", { state: "hidden", timeout: 4000 });
        const amiss = await follow(p);
        assert(!amiss, `${what}: ${amiss}`);
        await still(p);
        if (!(await inView(p))) wrong.push(what);
        // The place is stored a moment later. Where it never is, the reload tells.
        await p.waitForFunction((key) => Number(localStorage.getItem(key)) === Math.round(document.querySelector(".editor-tree").scrollTop), `dc-editor-tree-scroll:${project}`, { timeout: 3000 }).catch(() => {});
        await load(p, reload(p));
        if (!(await inView(p))) wrong.push(`${what}, after a reload`);
      }
      assert(!wrong.length, `the folder is out of view: ${wrong.join("; ")}`);
    });
  } finally {
    if (made) await L.deleteProject(page, project).catch(() => {});
    await page.close();
    bag.consoleErrors.push(...own.consoleErrors.filter((text) => !/Failed to load resource: net::ERR_FAILED/.test(text)));
  }
}

module.exports = { treeReadChecks };
