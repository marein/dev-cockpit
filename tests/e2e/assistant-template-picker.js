const L = require("./lib");
const { assert, sleep, BASE } = L;

// Not a runner of its own: assistant-templates.js runs these for assistant.js.
// The template picker of a message box (dc-template-picker over
// template_picker.gohtml, in the @ list's place and shell, @dc/composer-popup's
// placePopup and markText shared with it). The button inside the box at its
// right end (44 by 44, the row's four controls untouched) and Ctrl+Alt+P or
// Cmd+Option+P open it, no character does: / and paths stay text. It reads
// GET /assistants/templates as JSON in its order, the three inserted last
// first with the history icon, the rest by title, and POSTs form=use on a
// pick. Checked on a 390px phone: the tap that opens it moves no focus, the
// head, the rows and the filter 44 tall, the gear small, the list over the keyboard's room scrolling
// inside while the box and the page stay, two taps from a closed composer to
// a template in the box, the text inserted at the cursor, nothing sent, the
// box grown, the draft and the order on the server, a filter from eight
// templates on, its icon as tall as the filter, the count at the filter's
// size and the gear at its icon's. On the desktop the keys: the filter takes
// the focus and marks its hits, arrows, Enter and Tab insert
// without sending, Escape gives the box back unchanged, the button pressed,
// open and focused by Tab looking like its hover, the @ list and the
// picker never stand at once, Save as template and the gear open the
// templates sheet, the empty state (its read answered by page.route), a
// change from the sheet on the next opening.
// In an editor tab the button and the key open the front assistant's picker
// and a markdown tab in front keeps Ctrl+Alt+P for its preview. The guest's
// side is in assistant-share.js.
//
// Gotchas: the templates are shared by the whole instance, the run makes and
// removes only titles that start with TAG and reads the order of its own;
// headless Chromium cannot shrink the visual viewport, the keyboard's room is
// a 390x450 viewport.

const PANEL = "[data-template-panel]";
const ROWS = `${PANEL} [data-template-list] [role="option"]`;
const OPEN = "[data-template-open]";
const BOX = "[data-assistant-input]";

function rect(page, selector) {
  return page.evaluate((sel) => {
    const node = document.querySelector(sel);
    if (!node || !node.getClientRects().length) return null;
    const r = node.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), bottom: Math.round(r.bottom), right: Math.round(r.right) };
  }, selector);
}

function composer(page, root = "") {
  return page.evaluate(([box, panel, mention]) => {
    const input = document.querySelector(box);
    const active = document.activeElement;
    const picker = document.querySelector(panel);
    return {
      value: input.value,
      at: [input.selectionStart, input.selectionEnd],
      focus: active === input ? "box" : active?.hasAttribute("data-template-filter") ? "filter" : active === document.body ? "body" : active?.tagName,
      open: !!picker && !picker.hidden && picker.getClientRects().length > 0,
      mention: !!document.querySelector(mention)?.getClientRects().length,
      sent: document.querySelectorAll('[data-assistant-message][data-role="user"]').length,
    };
  }, [`${root} ${BOX}`.trim(), `${root} ${PANEL}`.trim(), `${root} [data-mention-panel]:not([hidden])`.trim()]);
}

// settled waits for the picker's opening animation, which scales it, so a
// measure reads where it stands.
async function settled(page, root = "") {
  await page.waitForFunction((sel) => {
    const panel = document.querySelector(sel);
    return panel && !panel.hidden && !panel.getAnimations().length;
  }, `${root} ${PANEL}`.trim(), { timeout: 8000 });
}

async function paint(page) {
  await sleep(300);
  return page.$eval(OPEN, (el) => {
    const style = getComputedStyle(el);
    return { bg: style.backgroundColor, shadow: style.boxShadow, icon: getComputedStyle(el.querySelector("i")).color };
  });
}

async function empty(page) {
  await page.$eval(BOX, (el) => {
    el.value = "";
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await sleep(300);
}

async function pickerChecks({ page, run, mobilePage, id, helpers: { openAssistant, post, read, shown, openSheet, closeSheet, TAG } }) {
  const made = [];
  const add = async (title, text) => {
    const answer = await post(page, "/assistants/templates", { form: "save", title: `${TAG} ${title}`, text });
    assert(answer.status === 200, `saving ${title} answered ${JSON.stringify(answer)}`);
    made.push(answer.body.slug);
    return answer.body.slug;
  };
  const used = (slug) => post(page, "/assistants/templates", { form: "use", slug });
  const worktree = await add("own worktree", "Work in your own worktree until the change is releasable.");
  const look = await add("phone look", "Look at it at 390px with the keyboard up, light and dark.");
  const plan = await add("plan step", "Read the plan, do the next step only.");
  await used(plan);
  await used(look);
  await used(worktree);

  await run("phone: the template button stands inside the message box, 44 by 44, and the row keeps its four controls", async () => {
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await empty(mp);
    const box = await rect(mp, BOX);
    const button = await rect(mp, OPEN);
    assert(button.w >= 44 && button.h >= 44, `the button is ${button.w}x${button.h}`);
    assert(button.right === box.right && button.x > box.x && button.bottom >= box.bottom && button.bottom <= box.bottom + 2, `the button stands at ${JSON.stringify(button)} beside the box ${JSON.stringify(box)}`);
    const row = await mp.$$eval("[data-assistant-form] > .d-flex.align-items-end > *", (els) => els.filter((el) => el.getClientRects().length).map((el) => Math.round(el.getBoundingClientRect().width)));
    assert(row.length === 4 && row[0] === 40 && row[1] === 40 && row[3] === 40 && row[2] >= 220, `the composer row reads ${row}`);
    const pad = await mp.$eval(BOX, (el) => parseFloat(getComputedStyle(el).paddingRight));
    assert(pad >= 40 && pad < 44, `the box leaves ${pad}px for the button`);
    assert(await mp.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page scrolls sideways");
    return `box ${box.w}, button ${button.w}x${button.h}, row ${row.join("/")}`;
  });

  let order = [];
  await run("phone: a tap opens the picker without moving the focus, the ones inserted last first with their icon, the rows and the head 44 tall, the gear small", async () => {
    const mp = await mobilePage();
    const listed = mp.waitForResponse((r) => new URL(r.url()).pathname === "/assistants/templates" && r.request().method() === "GET", { timeout: 8000 });
    await mp.tap(OPEN);
    await listed;
    await mp.waitForSelector(`${ROWS}[data-slug="${worktree}"]`, { timeout: 8000 });
    await settled(mp);
    const state = await composer(mp);
    assert(state.open && state.focus === "body", `the tap left ${JSON.stringify(state)}`);
    const tapped = await paint(mp);
    assert(tapped.bg === "rgba(0, 0, 0, 0)" && tapped.shadow === "none", `the tapped button paints ${JSON.stringify(tapped)}`);
    assert(await mp.getAttribute(OPEN, "aria-expanded") === "true", "the button does not say it is open");
    order = await mp.$$eval(ROWS, (els) => els.map((el) => ({ slug: el.dataset.slug, icon: el.querySelector("[data-template-row-icon]").className, h: Math.round(el.getBoundingClientRect().height) })));
    const mine = order.filter((r) => [worktree, look, plan].includes(r.slug)).map((r) => r.slug);
    assert(JSON.stringify(mine) === JSON.stringify([worktree, look, plan]) && order[0].slug === worktree, `the rows stand ${JSON.stringify(order.map((r) => r.slug))}`);
    assert(order.slice(0, 3).every((r) => r.icon.includes("ti-history")) && order.slice(3).every((r) => r.icon.includes("ti-template")), `the icons read ${order.map((r) => r.icon)}`);
    assert(order.every((r) => r.h >= 44), `a row is ${Math.min(...order.map((r) => r.h))}px tall`);
    const head = await rect(mp, ".dc-template-head");
    const gear = await rect(mp, "[data-template-manage]");
    assert(head.h >= 44 && gear.h < 44, `head ${head.h}, gear ${gear.w}x${gear.h}`);
    assert(!(await shown(mp, "[data-template-save]")), "Save as template shows over an empty box");
    assert(!(await shown(mp, `${PANEL} .dc-mention-foot`)), "the key hints show on a phone");
    const panel = await rect(mp, PANEL);
    const form = await rect(mp, "[data-assistant-form]");
    assert(panel.bottom <= form.y && panel.x >= 0 && panel.right <= 390, `the picker stands at ${JSON.stringify(panel)} over the form at ${form.y}`);
    await mp.tap(OPEN);
    assert(!(await composer(mp)).open, "a second tap on the button left the picker open");
    return `${order.length} rows, head ${head.h}, gear ${gear.h}`;
  });

  await run("phone: with the keyboard's room the picker stands above the box, its list scrolls inside, the box and the page stay, a tap inserts at the cursor and sends nothing", async () => {
    const mp = await mobilePage();
    await mp.tap(BOX);
    await mp.keyboard.type("Fix the login redirect.");
    await mp.setViewportSize({ width: 390, height: 450 });
    await sleep(400);
    const before = await rect(mp, "[data-assistant-form]");
    const thread = await mp.$eval("[data-assistant-scroll]", (el) => el.scrollTop);
    await mp.tap(OPEN);
    await mp.waitForSelector(`${ROWS}[data-slug="${worktree}"]`, { timeout: 8000 });
    await settled(mp);
    assert((await composer(mp)).focus === "box", "the tap took the focus out of the box, the keyboard would drop");
    assert(await shown(mp, "[data-template-save]"), "Save as template is missing while the box holds text");
    const panel = await rect(mp, PANEL);
    const head = await rect(mp, "[data-assistant-head]");
    assert(panel.y >= head.bottom && panel.bottom <= before.y, `the picker ${JSON.stringify(panel)} leaves the room between ${head.bottom} and ${before.y}`);
    const list = await mp.$eval(`${PANEL} [data-template-list]`, (el) => ({ client: el.clientHeight, height: el.scrollHeight, contain: getComputedStyle(el).overscrollBehaviorY }));
    assert(list.contain === "contain", `the list chains its scroll: ${list.contain}`);
    if (list.height > list.client) {
      const at = await rect(mp, `${PANEL} [data-template-list]`);
      await mp.mouse.move(at.x + 60, at.y + 30);
      for (let i = 0; i < 5; i += 1) await mp.mouse.wheel(0, 120);
      await sleep(300);
      assert(await mp.$eval(`${PANEL} [data-template-list]`, (el) => el.scrollTop) > 0, "the list does not scroll inside");
      await mp.$eval(`${PANEL} [data-template-list]`, (el) => { el.scrollTop = 0; });
    }
    const after = await rect(mp, "[data-assistant-form]");
    assert(after.y === before.y && await mp.evaluate(() => scrollY) === 0 && await mp.$eval("[data-assistant-scroll]", (el) => el.scrollTop) === thread, "the composer or the page moved under the picker");
    const sent = (await composer(mp)).sent;
    await mp.tap(`${ROWS}[data-slug="${look}"]`);
    await sleep(300);
    const state = await composer(mp);
    const want = "Fix the login redirect. Look at it at 390px with the keyboard up, light and dark.";
    assert(state.value === want && state.at[0] === want.length && state.at[1] === want.length, `the box reads ${JSON.stringify(state)}`);
    assert(state.focus === "box" && !state.open && state.sent === sent, `after the pick ${JSON.stringify(state)}`);
    const grown = await mp.$eval(BOX, (el) => el.getBoundingClientRect().height);
    assert(grown > 44, `the box did not grow, ${grown}px`);
    await mp.waitForFunction(async ([assistant, text]) => (await (await fetch(`/assistants/${assistant}/draft`, { headers: { Accept: "application/json" } })).json()).text === text, [id, want], { timeout: 8000, polling: 300 });
    const listed = await read(page);
    assert(listed[0].slug === look && listed[0].recent, `the server's order starts with ${listed[0].title}`);
    await empty(mp);
    await mp.setViewportSize({ width: 390, height: 844 });
    return `picker ${panel.y}-${panel.bottom}, box grew to ${Math.round(grown)}`;
  });

  await run("phone: from a closed composer two taps put a template in the box, from eight templates on a filter narrows the list", async () => {
    const mp = await mobilePage();
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await empty(mp);
    await mp.tap(OPEN);
    await mp.waitForSelector(`${ROWS}[data-slug="${plan}"]`, { timeout: 8000 });
    await mp.tap(`${ROWS}[data-slug="${plan}"]`);
    await sleep(200);
    const state = await composer(mp);
    assert(state.value === "Read the plan, do the next step only." && state.focus === "box", `two taps left ${JSON.stringify(state)}`);
    await empty(mp);
    const total = (await read(page)).length;
    for (let i = total; i < 8; i += 1) await add(`filler ${i}`, `filler text ${i}`);
    await add("zulu release", "Tag it once the gates pass.");
    await mp.tap(OPEN);
    await mp.waitForSelector("[data-template-filter]", { state: "visible", timeout: 8000 });
    await settled(mp);
    const filter = await rect(mp, "[data-template-filter]");
    assert(filter.h >= 44, `the filter is ${filter.h}px tall`);
    const addon = await rect(mp, `${PANEL} .input-icon-addon`);
    assert(addon.y === filter.y && addon.h === filter.h, `the filter's icon stands in ${JSON.stringify(addon)}, the filter in ${JSON.stringify(filter)}`);
    const sizes = await mp.evaluate((panel) => {
      const style = (sel) => getComputedStyle(document.querySelector(`${panel} ${sel}`));
      const text = (sel) => `${style(sel).fontSize}/${style(sel).lineHeight}`;
      return { filter: text("[data-template-filter]"), count: text("[data-template-count]"), icon: style(".input-icon-addon .ti").fontSize, gear: style("[data-template-manage] .ti").fontSize };
    }, PANEL);
    assert(sizes.count === sizes.filter && sizes.gear === sizes.icon, `the head's sizes read ${JSON.stringify(sizes)}`);
    await mp.tap("[data-template-filter]");
    await mp.keyboard.type(`${TAG} rel`);
    await sleep(200);
    const rows = await mp.$$eval(ROWS, (els) => els.map((el) => ({ slug: el.dataset.slug, title: el.querySelector("[data-template-row-title]").innerHTML, text: el.querySelector("[data-template-row-text]").innerHTML })));
    assert(rows[0]?.title.includes("<mark>rel</mark>") && rows[0].title.includes("zulu"), `the title hit is not first: ${JSON.stringify(rows)}`);
    assert(rows.some((r) => r.slug === worktree && r.text.includes("<mark>rel</mark>easable")), `the text hit is missing or unmarked: ${JSON.stringify(rows)}`);
    const all = (await read(page)).length;
    assert((await mp.textContent("[data-template-count]")).trim() === `${rows.length} of ${all}`, "the count does not say how many match");
    await mp.tap(`${ROWS}[data-slug="${worktree}"]`);
    await sleep(200);
    const picked = await composer(mp);
    assert(picked.value === "Work in your own worktree until the change is releasable." && picked.focus === "box", `the filtered pick left ${JSON.stringify(picked)}`);
    await empty(mp);
    return `${total} templates before, ${rows.length} hits`;
  });

  await run("desktop: / and paths stay text, Ctrl+Alt+P and Cmd+Option+P open the picker, typing filters with marks, arrows move, Enter and Tab insert without sending, Escape gives the box back", async () => {
    await openAssistant(page, id);
    await empty(page);
    await page.focus(BOX);
    await page.keyboard.type("/plan and src/main.go ");
    let state = await composer(page);
    assert(state.value === "/plan and src/main.go " && !state.open && !state.mention, `typing / did something: ${JSON.stringify(state)}`);
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForSelector(ROWS, { timeout: 8000 });
    state = await composer(page);
    assert(state.open && state.focus === "filter", `Ctrl+Alt+P left ${JSON.stringify(state)}`);
    const foot = await page.$eval(`${PANEL} .dc-mention-foot`, (el) => (el.getClientRects().length ? el.textContent.replace(/\s+/g, " ").trim() : ""));
    assert(foot.includes("Ctrl+Alt+P") && foot.includes("Esc close"), `the key hints read ${JSON.stringify(foot)}`);
    await page.keyboard.type("plan step");
    await sleep(150);
    const hits = await page.$$eval(ROWS, (els) => els.map((el) => el.querySelector("[data-template-row-title]").innerHTML));
    assert(hits.length >= 1 && hits.every((h) => /<mark>plan<\/mark>/i.test(h) && /<mark>step<\/mark>/i.test(h)), `the filter shows ${JSON.stringify(hits)}`);
    await page.keyboard.press("Escape");
    state = await composer(page);
    assert(!state.open && state.focus === "box" && state.value === "/plan and src/main.go " && state.at[0] === 22, `Escape left ${JSON.stringify(state)}`);
    const sent = state.sent;
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForSelector(ROWS, { timeout: 8000 });
    await page.keyboard.type(TAG);
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowUp");
    const second = await page.$eval(`${ROWS}.active`, (el) => el.dataset.slug);
    const listed = await page.$$eval(ROWS, (els) => els.map((el) => el.dataset.slug));
    assert(second === listed[1], "the arrows do not move the mark");
    const text = (await read(page)).find((t) => t.slug === second).text;
    await page.keyboard.press("Enter");
    await sleep(300);
    state = await composer(page);
    assert(state.value === `/plan and src/main.go ${text}` && state.focus === "box" && !state.open && state.sent === sent, `Enter left ${JSON.stringify(state)}`);
    await page.keyboard.press("Meta+Alt+KeyP");
    await page.waitForSelector(ROWS, { timeout: 8000 });
    assert((await composer(page)).focus === "filter", "Cmd+Option+P does not open the picker");
    await page.keyboard.press("Tab");
    await sleep(300);
    state = await composer(page);
    assert(state.value.length > `/plan and src/main.go ${text}`.length && !state.open && state.focus === "box" && state.sent === sent, `Tab left ${JSON.stringify(state)}`);
    await sleep(1200);
    assert((await composer(page)).sent === sent, "a key of the picker sent the message");
    await empty(page);
    return `${listed.length} rows for ${TAG}`;
  });

  await run("desktop: pressed, open and focused by Tab the template button looks like its hover, no background, the icon in the primary color", async () => {
    await openAssistant(page, id);
    await empty(page);
    const at = await page.$eval(OPEN, (el) => { const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; });
    await page.mouse.move(5, 5);
    const rest = await paint(page);
    await page.mouse.move(at.x, at.y);
    const hover = await paint(page);
    assert(hover.bg === "rgba(0, 0, 0, 0)" && hover.shadow === "none" && hover.icon !== rest.icon, `hover paints ${JSON.stringify(hover)}, rest ${JSON.stringify(rest)}`);
    await page.mouse.down();
    const pressed = await paint(page);
    await page.mouse.up();
    await page.waitForSelector(ROWS, { timeout: 8000 });
    const open = await paint(page);
    await page.keyboard.press("Escape");
    await page.mouse.move(5, 5);
    await page.focus(BOX);
    await page.keyboard.press("Tab");
    const tabbed = await paint(page);
    assert(await page.$eval(OPEN, (el) => el === document.activeElement && el.matches(":focus-visible")), "Tab does not focus the button");
    const like = (state) => JSON.stringify(state) === JSON.stringify(hover);
    assert(like(pressed) && like(open) && like(tabbed), `hover ${JSON.stringify(hover)}, pressed ${JSON.stringify(pressed)}, open ${JSON.stringify(open)}, Tab ${JSON.stringify(tabbed)}`);
    await page.focus(BOX);
    return `${hover.icon} on ${hover.bg}`;
  });

  await run("desktop: the @ list and the picker never stand at once", async () => {
    await page.focus(BOX);
    await page.keyboard.type("look at @");
    await page.waitForSelector("[data-mention-panel]:not([hidden])", { timeout: 8000 });
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForSelector(ROWS, { timeout: 8000 });
    let state = await composer(page);
    assert(state.open && !state.mention, `the key left ${JSON.stringify(state)}`);
    await page.keyboard.press("Escape");
    await page.keyboard.type("x @");
    await sleep(300);
    state = await composer(page);
    assert(!state.open && state.mention, `typing @ left ${JSON.stringify(state)}`);
    await page.click(OPEN);
    await page.waitForSelector(ROWS, { timeout: 8000 });
    state = await composer(page);
    assert(state.open && !state.mention && state.focus === "filter", `the button left ${JSON.stringify(state)}`);
    await page.keyboard.press("Escape");
    await empty(page);
    return "one at a time";
  });

  await run("desktop: Save as template opens the sheet's add form holding the box's text with the title focused, the gear opens the sheet, a change there shows on the next opening", async () => {
    const text = `${TAG} saved from the box\nsecond line`;
    await page.focus(BOX);
    await page.$eval(BOX, (el, value) => {
      el.value = value;
      el.dispatchEvent(new Event("input", { bubbles: true }));
    }, text);
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForSelector("[data-template-save]", { state: "visible", timeout: 8000 });
    await page.click("[data-template-save]");
    await page.waitForSelector("#assistant-templates.show #templates-new.show", { timeout: 10000 });
    await page.waitForFunction((want) => document.querySelector("#templates-text")?.value === want && document.activeElement?.id === "templates-title", text, { timeout: 8000 });
    assert(!(await composer(page)).open, "the picker stayed open under the sheet");
    await page.keyboard.type(`${TAG} from the box`);
    await page.click("#templates-new button[type=submit]");
    const saved = await page.waitForFunction(async (title) => (await (await fetch("/assistants/templates", { headers: { Accept: "application/json" } })).json()).find((t) => t.title === title)?.slug, `${TAG} from the box`, { timeout: 8000 });
    made.push(await saved.jsonValue());
    await closeSheet(page);
    await page.focus(BOX);
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForSelector(ROWS, { timeout: 8000 });
    await page.click("[data-template-manage]");
    await page.waitForSelector("#assistant-templates.show", { timeout: 8000 });
    assert(!(await composer(page)).open, "the gear left the picker open");
    await closeSheet(page);
    const renamed = await post(page, "/assistants/templates", { form: "save", slug: plan, title: `${TAG} plan renamed`, text: "Renamed elsewhere." });
    assert(renamed.status === 200, `the rename answered ${JSON.stringify(renamed)}`);
    const navigations = [];
    page.on("framenavigated", (frame) => { if (frame === page.mainFrame()) navigations.push(frame.url()); });
    await page.focus(BOX);
    await page.keyboard.press("Control+Alt+KeyP");
    await page.waitForFunction((slug) => document.querySelector(`[data-template-list] [data-slug="${slug}"]`)?.textContent.includes("plan renamed"), plan, { timeout: 8000 });
    assert(!navigations.length, `the page loaded again: ${navigations}`);
    await page.keyboard.press("Escape");
    await empty(page);
    return "filled, focused, renamed live";
  });

  await run("desktop: with no templates the picker says so and offers to add one", async () => {
    await page.route("**/assistants/templates", (route) => {
      if (route.request().method() === "GET" && (route.request().headers().accept || "").includes("json")) route.fulfill({ status: 200, contentType: "application/json", body: "[]" });
      else route.continue();
    });
    try {
      await openAssistant(page, id);
      await page.focus(BOX);
      const sent = (await composer(page)).sent;
      await page.keyboard.type("hello");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector("[data-template-none]", { state: "visible", timeout: 8000 });
      const said = (await page.textContent("[data-template-none]")).replace(/\s+/g, " ").trim();
      assert(said.startsWith("No templates yet.") && said.includes("Add a template"), `the empty picker says ${JSON.stringify(said)}`);
      await page.keyboard.press("Enter");
      await sleep(600);
      const state = await composer(page);
      assert(state.open && state.value === "hello" && state.sent === sent, `Enter on the empty picker left ${JSON.stringify(state)}`);
      await page.keyboard.press("Escape");
      await empty(page);
      await page.click(OPEN);
      await page.waitForSelector("[data-template-add]", { state: "visible", timeout: 8000 });
      await page.click("[data-template-add]");
      await page.waitForSelector("#assistant-templates.show #templates-new.show", { timeout: 10000 });
      await page.waitForFunction(() => document.activeElement?.id === "templates-title" && document.querySelector("#templates-text").value === "", null, { timeout: 8000 });
      await closeSheet(page);
      return said;
    } finally {
      await page.unroute("**/assistants/templates");
    }
  });

  await run("an assistant's editor tab opens its picker by the button and the key, a markdown tab in front keeps Ctrl+Alt+P for its preview", async () => {
    const project = `${TAG}-pick-${Date.now().toString(36)}`;
    await L.createProject(page, project);
    try {
      await page.evaluate(async (proj) => {
        const token = document.querySelector('meta[name="csrf-token"]').content;
        const post = (url, form) => fetch(url, { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/x-www-form-urlencoded" }, body: form });
        await post(`/projects/${proj}/editor/create`, "path=notes.md");
        await post(`/projects/${proj}/editor/file`, `path=notes.md&content=${encodeURIComponent("# Notes\n")}`);
      }, project);
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector('.editor-item[data-path="notes.md"]', { timeout: 20000 });
      await page.click('.editor-item[data-path="notes.md"]');
      await page.waitForSelector(".cm-content", { timeout: 10000 });
      await page.keyboard.press("Control+i");
      await page.waitForSelector(`[data-asst-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${id}"]`;
      await page.waitForSelector(`${host}[ready][active]`, { timeout: 15000 });
      await page.click(`${host} ${OPEN}`);
      await page.waitForSelector(`${host} ${ROWS}`, { timeout: 8000 });
      let state = await composer(page, host);
      assert(state.open && state.focus === "filter", `the tab's button left ${JSON.stringify(state)}`);
      await page.keyboard.press("Escape");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector(`${host} ${ROWS}`, { timeout: 8000 });
      const ids = await page.$eval(host, (el) => [...el.querySelectorAll("[id]")].map((n) => n.id).filter((n) => /template/.test(n)));
      assert(ids.length && ids.every((n) => n.startsWith(`assistant-${id}-`)), `the picker's ids carry no assistant: ${ids}`);
      await page.keyboard.press("Enter");
      state = await composer(page, host);
      assert(!state.open && state.focus === "box" && state.value.length > 0, `the tab's Enter left ${JSON.stringify(state)}`);
      await empty(page);
      await page.click('.editor-tab[data-path="notes.md"]');
      await page.waitForFunction((sel) => !document.querySelector(sel)?.hasAttribute("active"), host, { timeout: 8000 });
      await page.locator(".cm-content:visible").first().click();
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector("[data-editor-preview-pane]:not([hidden])", { timeout: 10000 });
      assert(!(await page.$(`${PANEL}:not([hidden])`)), "the picker opened behind a markdown tab");
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForFunction(() => document.querySelector("[data-editor-preview-pane]").hidden, null, { timeout: 6000 });
      return `${ids.length} ids under assistant-${id}`;
    } finally {
      await L.deleteProject(page, project).catch(() => {});
    }
  });

  for (const slug of made) await post(page, "/assistants/templates", { form: "delete", slug }).catch(() => {});
}

module.exports = { pickerChecks, composer, rect, settled };
