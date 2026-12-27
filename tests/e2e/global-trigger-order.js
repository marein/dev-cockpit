const L = require("./lib");
const { assert, BASE, sleep } = L;
const { hideSetup, showSetup } = require("./setup-page");
const fs = require("fs");
const path = require("path");

// The order of the global triggers (POST /triggers/order, @dc/list-order in
// dc-assistant-list). A mouse sorts the desktop's column, a finger the phone's
// sheet by the grip, while triggers answer, come and go. The README's row lists
// what it covers.
//
// It needs a fresh instance of global-triggers.js with its claude inbox
// mounted. The first checks need that no trigger was opened before:
//   -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox

const NOTIFY_DIR = process.env.NOTIFY_DIR || "";
const PROJECT = "zzgtorder";
const LIST = "/triggers";
const ROW = "data-global-trigger-row";
const COLUMN = ".dc-app > .dc-ctx";
const SHEET = "dc-ctx-sheet:not([hidden])";
const ORDER = (r) => r.url().endsWith(`${LIST}/order`);

const says = (text) => `ANSWER64:${Buffer.from(text).toString("base64")}`;
const LONG = Array.from({ length: 12 }, (_, i) => `Sentence ${i} of a long answer that never fits a row.`).join(" ");

function ring(session) {
  const file = path.join(NOTIFY_DIR, `${Date.now()}-${Math.floor(Math.random() * 1e6)}`);
  fs.writeFileSync(`${file}.tmp`, JSON.stringify({ session_id: session, hook_event_name: "Stop" }));
  fs.renameSync(`${file}.tmp`, `${file}.json`);
}

async function waitFor(what, read, timeout = 20000) {
  const deadline = Date.now() + timeout;
  let seen;
  while (Date.now() < deadline) {
    seen = await read().catch((e) => ({ error: e.message }));
    if (seen && !seen.error) return seen;
    await sleep(100);
  }
  assert(false, `timed out waiting for ${what}, last ${JSON.stringify(seen)}`);
}

L.runFeature("global-trigger-order", async ({ browser, page, run, mobilePage }) => {
  assert(NOTIFY_DIR, "NOTIFY_DIR is not set: run with -v <state-dir>/notification-inbox/claude:/inbox -e NOTIFY_DIR=/inbox");
  await hideSetup(page);
  const phone = await mobilePage();
  const cdp = await phone.context().newCDPSession(phone);
  // The third page writes and reads beside the two that show the list.
  const other = await page.context().newPage();
  await other.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });

  const post = (url, fields) => other.evaluate(async ([target, values]) => {
    const body = new URLSearchParams(values);
    body.set("csrf_token", document.querySelector('meta[name="csrf-token"]').content);
    const res = await fetch(target, { method: "POST", body, headers: { Accept: "application/json" } });
    return { status: res.status, body: await res.json().catch(() => ({})) };
  }, [url, fields]);
  const sort = (ids) => other.evaluate(async ([target, list]) => (await fetch(target, {
    method: "POST", body: JSON.stringify({ ids: list }),
    headers: { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content },
  })).status, [`${LIST}/order`, ids]);
  const make = async (name, more = {}) => {
    const made = await post(LIST, { form: "new", batch: "0s", coder: "claude", model: "cli", event: "job-done", task: "x", name, ...more });
    assert(made.status === 200, `the trigger answered ${made.status} ${JSON.stringify(made.body)}`);
    return made.body.id;
  };
  const remove = (id) => post(LIST, { form: "remove", id });
  const listed = async (id) => other.evaluate(async ([target, one]) => (await (await fetch(target, { headers: { Accept: "application/json" } })).json()).triggers.find((t) => t.id === one), [`${LIST}?all=1`, id]);

  const box = (target) => (target === phone ? SHEET : COLUMN);
  const rows = (target) => target.locator(`${box(target)} [${ROW}]`);
  const row = (target, id) => target.locator(`${box(target)} [${ROW}="${id}"]`);
  const shown = (target) => rows(target).evaluateAll((els, name) => els.map((el) => el.getAttribute(name)), ROW);
  const stands = (target, want, what) => waitFor(what, async () => (await shown(target)).join() === want.join() || { error: (await shown(target)).join() });
  const scroller = (target) => target.locator(`${box(target)} .dc-ctx-body`);
  const top = (target) => scroller(target).evaluate((n) => n.scrollTop);
  const middle = async (locator) => {
    const at = await locator.boundingBox();
    return { x: Math.round(at.x + at.width / 2), y: Math.round(at.y + at.height / 2) };
  };
  const carried = (target) => target.locator(`${box(target)} .dc-row-dragging`).evaluateAll((els, name) => els.map((el) => el.getAttribute(name)).join(), ROW);
  const openList = async () => {
    await phone.tap('.dc-tabbar button[data-ctx-area="cockpit"]');
    await phone.locator(`${SHEET} button[data-ctx-area="triggers"]`).tap();
    await rows(phone).first().waitFor({ state: "visible", timeout: 10000 });
    await L.waitUpgraded(phone, ["dc-assistant-list", "dc-global-triggers"]);
    await sleep(300);
  };

  // A hand is the mouse on the desktop or a finger on the phone, which touches
  // through CDP.
  const mouse = {
    target: page,
    grab: async (id) => {
      const at = await middle(row(page, id));
      await page.mouse.move(at.x, at.y);
      await page.mouse.down();
      return at;
    },
    move: (x, y) => page.mouse.move(x, y),
    drop: () => page.mouse.up(),
  };
  const finger = {
    target: phone,
    grab: async (id) => {
      const at = await middle(row(phone, id).locator("[data-trigger-grip]"));
      await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ ...at, id: 1 }] });
      return at;
    },
    move: (x, y) => cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y, id: 1 }] }),
    drop: () => cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] }),
  };
  const glide = async (hand, from, y) => {
    for (let i = 1; i <= 10; i += 1) {
      await hand.move(from.x, Math.round(from.y + (y - from.y) * (i / 10)));
      await sleep(20);
    }
  };
  // lift carries a row to the list's upper edge until the list has scrolled to
  // its top. The row stays in the hand.
  const lift = async (hand, id) => {
    await row(hand.target, id).scrollIntoViewIfNeeded();
    await sleep(500);
    const from = await hand.grab(id);
    const edge = await scroller(hand.target).boundingBox();
    await glide(hand, from, Math.round(edge.y + 6));
    await waitFor("the list to scroll to its top", async () => (await top(hand.target)) === 0);
    assert(await carried(hand.target) === id, `the hand carries ${await carried(hand.target)}`);
  };
  const drop = async (hand) => {
    const [saved] = await Promise.all([hand.target.waitForResponse(ORDER, { timeout: 15000 }), hand.drop()]);
    assert(saved.status() === 204, `the order answered ${saved.status()}`);
  };
  const first = (id, order) => [id, ...order.filter((one) => one !== id)];

  await L.createProject(other, PROJECT).catch(() => {});
  const projectPath = await L.projectPath(other, PROJECT);
  await other.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
  const coder = (await post("/coders/new", { name: "watched", project: projectPath, coder: "claude", automatic_approval: "on", prompt: "Write the README." })).body.id;
  assert(coder, "no coder to listen to");

  const SCHEDULE = { event: "cron", spec: "20 22 * * 5", timezone: "Europe/Berlin" };
  let order = [];
  let talks = "";
  let over = "";
  let once = "";

  await run("the newest stands first, done or not, and each row says calmly where it stands", async () => {
    const made = [];
    talks = await make("Talks", { event: "coder-news", task: says(LONG) });
    made.push(talks);
    once = await make("One shot", { event: "coder-news", once: "1", task: says("Done with it.") });
    made.push(once);
    for (let i = 0; i < 11; i += 1) made.push(await make(`Filler ${i}`));
    made.push(await make("Friday", SCHEDULE));
    over = await make("Ran out", { ...SCHEDULE, until: "1s" });
    made.push(over);
    ring(coder);
    await waitFor("the answers", async () => (await listed(talks)).answered && (await listed(once)).answered && (await listed(over)).state === "expired", 40000);
    order = made.reverse();
    await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await openList();
    await stands(phone, order, "the newest first");
    const text = (id) => row(phone, id).innerText();
    assert(/\bExpired\b/.test(await text(over)) && /\bDone\b/.test(await text(once)), `the rows read ${await text(over)} and ${await text(once)}`);
    for (const id of [over, once]) {
      const icon = await row(phone, id).locator(".dc-term-icon").getAttribute("class");
      assert(!icon.includes("danger"), `the icon of one that is over wears ${icon}`);
    }
    const friday = await text(order[1]);
    assert(friday.includes("Next 20") && !friday.includes("22 * *"), `the schedule reads ${friday}`);
    assert((await text(order[2])).includes("Job done · any job"), `another event reads ${await text(order[2])}`);
    const list = await scroller(phone).innerText();
    assert(!/Done and expired|older/.test(list), "the list still has a heading or a fold");
    assert(await scroller(phone).evaluate((n) => n.scrollWidth <= n.clientWidth), "the list is wider than the phone");
  });

  await run("a mouse sorts the list, the area opens its first row, and it stays after a reload", async () => {
    order = first(once, order);
    assert(await sort(order) === 204, "the order was refused");
    await page.goto(`${BASE}${LIST}`, { waitUntil: "domcontentloaded" });
    assert(new URL(page.url()).pathname === `${LIST}/${once}`, `the area opens ${page.url()}`);
    await L.waitUpgraded(page, ["dc-assistant-list", "dc-global-triggers"]);
    assert(await row(page, once).locator("[data-trigger-grip]").isHidden(), "the desktop shows a grip");
    await stands(page, order, "the order of the server");
    await lift(mouse, talks);
    await drop(mouse);
    order = first(talks, order);
    await stands(page, order, "the dropped order");
    await stands(phone, order, "the phone to follow");
    assert(new URL(page.url()).pathname === `${LIST}/${once}`, "the drag opened the row");
    await page.reload({ waitUntil: "domcontentloaded" });
    await stands(page, order, "the order after a reload");
  });

  await run("a finger sorts by the grip, scrolls right after and opens a row with a tap", async () => {
    const last = order.at(-1);
    await lift(finger, last);
    await drop(finger);
    order = first(last, order);
    await stands(phone, order, "the dropped order");
    assert(await phone.locator(`${SHEET} [data-global-triggers]`).isVisible() && new URL(phone.url()).pathname === "/projects", "the drag opened a row");
    const edge = await scroller(phone).boundingBox();
    const at = { x: 120, y: Math.round(edge.y + edge.height - 60) };
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ ...at, id: 1 }] });
    await glide(finger, at, at.y - 300);
    await finger.drop();
    await waitFor("the list to scroll", async () => (await top(phone)) > 150);
    await sleep(900);
    assert((await shown(phone)).join() === order.join(), "a swipe over the rows sorted them");
    const still = await top(phone);
    await sleep(600);
    assert(Math.abs(await top(phone) - still) <= 1, "the list jumped after the scroll");
    const grip = await middle(row(phone, order[6]).locator("[data-trigger-grip]"));
    await phone.touchscreen.tap(grip.x, grip.y);
    await sleep(500);
    assert(new URL(phone.url()).pathname === "/projects", "a tap on the grip opened the row");
    await row(phone, order[6]).tap({ position: { x: 100, y: 14 } });
    await phone.waitForURL((url) => url.pathname === `${LIST}/${order[6]}`);
    await L.waitUpgraded(phone, ["dc-trigger-history"]);
    await phone.locator("[data-trigger-back]").tap();
    await stands(phone, order, "the order on the way back");
    await phone.reload({ waitUntil: "domcontentloaded" });
    await openList();
    await stands(phone, order, "the order after a reload");
    await stands(page, order, "the desktop to follow");
  });

  for (const [what, hand] of [["a mouse", mouse], ["a finger", finger]]) {
    await run(`${what} keeps its row while triggers answer, come and go`, async () => {
      const goes = await make("Goes");
      const target = hand.target;
      order = first(goes, order);
      await stands(target, order, "the row that goes");
      const moved = order[8];
      await lift(hand, moved);
      const { fired } = await listed(talks);
      const news = `Said during ${what}`;
      await post(LIST, { form: "edit", id: talks, task: says(news) });
      ring(coder);
      await waitFor("the answer", async () => { const now = await listed(talks); return now.fired > fired && !now.reacting; }, 40000);
      const came = await make(`Came during ${what}`);
      assert((await remove(goes)).status === 200, "the row could not go");
      await sleep(700);
      assert(await carried(target) === moved, "an update took the row out of the hand");
      assert((await shown(target)).join() === order.join(), "the rows moved under the hand");
      await drop(hand);
      order = first(came, first(moved, order)).filter((id) => id !== goes);
      await stands(target, order, "the drop with what came and went");
      await waitFor("the answer on its row", async () => (await row(target, talks).innerText()).includes(news));
      await stands(target === page ? phone : page, order, "the other device");
      await remove(came);
      order = order.filter((id) => id !== came);
      await stands(target, order, "the new one gone");
    });
  }

  for (const [what, hand, past] of [["a mouse", mouse, 10], ["a finger", finger, -10], ["a finger past the edge", finger, 30]]) {
    await run(`${what} held at the lower edge stops the list at its last row`, async () => {
      const { target } = hand;
      await scroller(target).evaluate((n) => { n.scrollTop = 0; });
      await sleep(600);
      const end = await scroller(target).evaluate((n) => n.scrollHeight - n.clientHeight);
      assert(end > 100, `the list scrolls by ${end} only`);
      const [id] = order;
      const last = order.at(-1);
      const edge = await scroller(target).boundingBox();
      await glide(hand, await hand.grab(id), Math.min(Math.round(edge.y + edge.height + past), target.viewportSize().height - 2));
      await waitFor("the list to scroll to its end", async () => (await top(target)) >= end - 1);
      await sleep(1500);
      assert(Math.abs(await top(target) - end) <= 1, `the list ends at ${end} and scrolled to ${await top(target)}`);
      assert(await carried(target) === id, `the hand carries ${await carried(target)}`);
      const at = await row(target, last).boundingBox();
      assert(at.y >= edge.y && at.y + at.height <= edge.y + edge.height + 1, `the last row stands at ${at.y}, the list from ${edge.y} on over ${edge.height}`);
      await drop(hand);
      order = [...order.slice(1), id];
      await stands(target, order, "the row at the end");
      assert(Math.abs(await top(target) - end) <= 1, "the drop moved the list");
      await stands(target === page ? phone : page, order, "the other device");
    });
  }

  await run("a long press on the grip opens the menu and carries nothing", async () => {
    await scroller(phone).evaluate((n) => { n.scrollTop = 0; });
    await sleep(600);
    const at = await finger.grab(order[1]);
    await phone.locator(".dc-context-menu").waitFor({ state: "visible", timeout: 5000 });
    await glide(finger, at, at.y + 120);
    assert(await carried(phone) === "", "the menu's row is carried too");
    await cdp.send("Input.dispatchTouchEvent", { type: "touchCancel", touchPoints: [] });
    await sleep(600);
    await phone.locator(`${SHEET} .dc-ctx-title`).tap();
    await phone.locator(".dc-context-menu").waitFor({ state: "detached" });
    const came = await make("After the menu");
    order = first(came, order);
    await stands(phone, order, "the list to go on");
  });

  await run("a list read before a drop never brings the old order back", async () => {
    let held = null;
    let old = null;
    await page.route("**/ctx/triggers?**", async (route) => {
      if (held) return route.continue();
      held = route;
      old = await route.fetch();
    });
    const before = order;
    await scroller(page).evaluate((n) => { n.scrollTop = 0; });
    await sleep(600);
    await post(LIST, { form: "edit", id: talks, task: says("Later") });
    await waitFor("the list to be read", async () => old);
    await page.evaluate((name) => {
      window.seenOrders = [];
      const list = document.querySelector(".dc-app > .dc-ctx [data-assistant-body]");
      const note = () => window.seenOrders.push([...list.querySelectorAll(`[${name}]`)].map((n) => n.getAttribute(name)).join());
      new MutationObserver(note).observe(list, { childList: true, subtree: true });
    }, ROW);
    const from = await mouse.grab(order[0]);
    await glide(mouse, from, (await middle(row(page, order[2]))).y + 8);
    await held.fulfill({ response: old });
    await sleep(300);
    assert(await carried(page) === order[0], "the answer took the row out of the hand");
    await drop(mouse);
    order = [order[1], order[2], order[0], ...order.slice(3)];
    await sleep(1500);
    const went = await page.evaluate(() => window.seenOrders);
    assert(went.length && !went.includes(before.join()), "the old order showed again");
    await stands(page, order, "the dropped order");
    await page.unroute("**/ctx/triggers?**");
  });

  await run("a refused order says so and the list shows the server's again", async () => {
    await page.route(`**${LIST}/order`, (route) => route.fulfill({ status: 413, contentType: "text/plain", body: "Too many entries." }));
    const from = await mouse.grab(order[0]);
    await glide(mouse, from, (await middle(row(page, order[1]))).y + 8);
    await mouse.drop();
    await page.locator(".toast", { hasText: "Too many entries." }).first().waitFor({ state: "visible", timeout: 5000 });
    await stands(page, order, "the server's order");
    await page.unroute(`**${LIST}/order`);
  });

  await run("a sort on another device leaves a scrolled list where it is", async () => {
    await scroller(phone).evaluate((n) => { n.scrollTop = 320; });
    await sleep(900);
    const visible = async () => rows(phone).evaluateAll((els, name) => {
      const edge = els[0].closest(".dc-ctx-body").getBoundingClientRect();
      return els.filter((n) => n.getBoundingClientRect().bottom > edge.top && n.getBoundingClientRect().top < edge.bottom).map((n) => n.getAttribute(name));
    }, ROW);
    let [cut, next] = await visible();
    let { y } = await row(phone, next).boundingBox();
    const holds = async (what) => {
      await stands(phone, order, what);
      await sleep(600);
      const now = (await row(phone, next).boundingBox()).y;
      assert(Math.abs(now - y) <= 1, `${what} moved the rows from ${y} to ${now}`);
    };
    order = [...order.filter((id) => id !== cut), cut];
    await sort(order);
    await holds("the first row in view sent to the end");
    order = first(cut, order);
    await sort(order);
    await holds("a row brought to the top");
    for (const [what, up] of [["to the top", Infinity], ["up by two", 2], ["up by one", 1]]) {
      await scroller(phone).evaluate((n) => { n.scrollTop = 320; });
      await sleep(900);
      [cut, next] = await visible();
      ({ y } = await row(phone, next).boundingBox());
      const seat = Math.max(0, order.indexOf(cut) - up);
      order = order.filter((id) => id !== cut);
      order.splice(seat, 0, cut);
      await sort(order);
      await holds(`the first row in view brought ${what}`);
    }
  });

  await run("nobody but the owner sorts, and the assistants' triggers have no grip", async () => {
    const owner = (await post("/assistants/new", { form: "new", coder: "claude" })).body.id;
    await post("/assistants/triggers", { form: "new", assistant: owner, event: "job-done", name: "Its own", task: "x" });
    await other.goto(`${BASE}/assistants/${owner}`, { waitUntil: "domcontentloaded" });
    await other.click("[data-assistant-triggers-tab]");
    await other.locator("[data-assistant-trigger]").first().waitFor({ state: "visible" });
    assert(await other.locator("[data-assistant-triggers] .dc-row-grip").count() === 0, "an assistant's trigger carries a grip");
    const link = await other.evaluate(async (assistant) => {
      const csrf_token = document.querySelector('meta[name="csrf-token"]').content;
      const res = await fetch("/settings/sharing/new", { method: "POST", body: new URLSearchParams({ csrf_token, amount: "1", unit: "hours", name: "gtorder", assistant }), headers: { Accept: "text/html" } });
      return ((await res.text()).match(/value="[^"]*(\/share\/[^"]+)"/) || [])[1];
    }, owner);
    assert(link, "no link");
    const stranger = await browser.newContext({ ignoreHTTPSErrors: true });
    const guest = await stranger.newPage();
    await guest.goto(BASE + link, { waitUntil: "domcontentloaded" });
    await guest.locator(".dc-app").waitFor({ state: "visible" });
    const base = new URL(guest.url()).pathname.split("/").slice(0, 3).join("/");
    const answers = await guest.evaluate(async (targets) => {
      const headers = { "Content-Type": "application/json", "X-CSRF-Token": document.querySelector('meta[name="csrf-token"]').content };
      const out = [];
      for (const target of targets) {
        const res = await fetch(target, { method: "POST", headers, body: JSON.stringify({ ids: [] }), redirect: "manual" });
        out.push(res.type === "opaqueredirect" ? "login" : res.status);
      }
      return out;
    }, [`${base}${LIST}/order`, `${LIST}/order`]);
    assert(answers[0] === 404 && answers[1] !== 204, `a guest's order answered ${answers}`);
    await stands(page, order, "the order untouched");
    await stranger.close();
    await other.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
    await post(`/assistants/${owner}`, { form: "delete" });
  });

  await run("the docs say how to sort", async () => {
    const text = await other.locator("#triggers").innerText();
    assert(text.includes("Put the list in your own order") && text.includes("A new trigger goes to the top."), "the docs do not say how to sort");
  });

  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  await phone.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  for (const id of order) await remove(id).catch(() => {});
  await L.deleteProject(other, PROJECT).catch(() => {});
  await showSetup(page).catch(() => {});
});
