const L = require("./lib");
const { assert, sleep, BASE } = L;
const { composer, rect, settled } = require("./assistant-template-picker");

// Not a runner of its own: assistant-templates.js runs these for assistant.js.
// The placeholders of a message template (@dc/placeholders, the form in
// template_picker.gohtml filled by dc-template-picker): {{name}} and
// {{name:default}}, a name of 1 to 40 letters, digits, spaces, _ or -,
// trimmed, anything else plain text. Picking a template with placeholders
// shows the form in the composer's place, one field per name in the order of its
// first use, the name its label, the default prefilled and never selected. On
// every device the first field takes the focus with the cursor at its end and
// the whole form stands in view; a tap focuses a field and selects nothing.
// Checked on a 390px phone
// with the keyboard's room: the form under the head, fields 44 tall, Back and Insert small, next and done on the
// keyboard, the list keys silent, Enter moving on and inserting from the last
// without sending, the title as text. At 390x844 Back, the gear, Save as
// template and Insert stand equally tall, smaller than their head. On the desktop: Tab and Shift+Tab round
// the fields and buttons, Ctrl+Enter and Cmd+Enter from any field, an empty
// field keeping its placeholder, no value remembered, Escape back to the list
// with the row still marked and a second Escape closing it with the message as
// it was. While the form is open it stands in the composer's place in the
// page flow, the message box's row gone, so a phone's keyboard keeps it in
// view as it keeps the box, nothing outside it takes the focus (the rest of
// the page inert), Insert stands small in its head and the fields carry no
// autofill: autocomplete off, a neutral name and id. The focused field stands
// whole in the form, with the next one, down four fields and back up while the
// visual viewport ends above the keyboard. The @ list of the same box opens over it and a tap
// picks a file while the visual viewport starts inside the composer, as iOS
// reports it with the keyboard up, before the form and after leaving it by
// Back, Escape, Insert and a tap outside. A message that holds a
// placeholder sends as typed without a question, on Enter and the button and
// in an assistant's editor tab.

const PANEL = "[data-template-panel]";
const ROWS = `${PANEL} [data-template-list] [role="option"]`;
const OPEN = "[data-template-open]";
const BOX = "[data-assistant-input]";
const SWAL = ".swal2-popup";

function form(page, root = "") {
  return page.evaluate((host) => {
    const scope = host ? document.querySelector(host) : document;
    const seen = (el) => {
      if (!el || !el.getClientRects().length) return false;
      const style = getComputedStyle(el);
      return style.display !== "none" && style.visibility !== "hidden";
    };
    const r = (el) => {
      const b = el.getBoundingClientRect();
      return { y: Math.round(b.y), h: Math.round(b.height), bottom: Math.round(b.bottom) };
    };
    const fill = scope.querySelector("[data-template-fill]");
    const active = document.activeElement;
    const inputs = [...scope.querySelectorAll("[data-template-field-input]")];
    return {
      shown: seen(fill),
      list: seen(scope.querySelector("[data-template-list]")),
      title: scope.querySelector("[data-template-fill-title]")?.innerHTML,
      labels: inputs.map((i) => i.labels[0]?.textContent),
      values: inputs.map((i) => i.value),
      hints: inputs.map((i) => i.getAttribute("enterkeyhint")),
      attrs: inputs.map((i) => ({ autocomplete: i.getAttribute("autocomplete"), name: i.name, id: i.id, all: [...i.attributes].map((a) => a.value).join(" ") })),
      headed: !!fill?.querySelector(".dc-template-head [data-template-insert]") && fill?.lastElementChild === scope.querySelector("[data-template-fields]"),
      inert: document.querySelectorAll("[inert]").length,
      boxInert: !!scope.querySelector("[data-assistant-input]")?.closest("[inert]"),
      boxes: inputs.map(r),
      buttons: ["[data-template-back]", "[data-template-insert]"].map((sel) => (seen(scope.querySelector(sel)) ? r(scope.querySelector(sel)) : null)),
      focus: inputs.includes(active) ? `field:${active.labels[0]?.textContent}` : active?.hasAttribute("data-template-back") ? "back" : active?.hasAttribute("data-template-insert") ? "insert" : active?.hasAttribute("data-template-filter") ? "filter" : active?.matches("[data-assistant-input]") ? "box" : active?.tagName,
      selected: active && inputs.includes(active) ? [active.selectionStart, active.selectionEnd] : null,
    };
  }, root);
}

async function setBox(page, value, root = "") {
  await page.$eval(`${root} ${BOX}`.trim(), (el, text) => {
    el.focus();
    el.value = text;
    el.setSelectionRange(text.length, text.length);
    el.dispatchEvent(new Event("input", { bubbles: true }));
  }, value);
  await sleep(300);
}

// posts counts the messages the composer posts, the one send path's request.
function posts(page, id) {
  const sent = [];
  const listen = (request) => {
    if (request.method() !== "POST" || new URL(request.url()).pathname !== `/assistants/${id}`) return;
    const body = new URLSearchParams(request.postData() || "");
    if (body.get("form") === "message") sent.push(body.get("message"));
  };
  page.on("request", listen);
  return { sent, stop: () => page.off("request", listen) };
}

async function placeholderChecks({ page, run, mobilePage, id, helpers: { openAssistant, post, read, TAG } }) {
  const made = [];
  const add = async (title, text) => {
    const answer = await post(page, "/assistants/templates", { form: "save", title: `${TAG} ${title}`, text });
    assert(answer.status === 200, `saving ${title} answered ${JSON.stringify(answer)}`);
    made.push(answer.body.slug);
    return answer.body.slug;
  };
  const long = "n".repeat(41);
  const text = `Review {{branch}} against {{ base :master}}, push {{branch}}. {{}} {{a.b}} {{${long}}} {{base:other}} stay.`;
  const fill = await add("<i>fill</i> review", text);
  const plain = await add("fill plain", "No {{}} and no {{a.b}} here.");
  const keyboard = await add("fill test", "test {{name:default}}, {{name}} / {{Qwe Abc:asdqwe}}");

  await run("phone: a template with placeholders opens the form in the composer's place with the first field focused and all of it in view, a tap focuses a field and selects nothing, a repeated name one field, the default prefilled, invalid ones plain text, fields 44 tall, Back and Insert small, next and done, Enter moves on and inserts from the last", async () => {
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await setBox(mp, "");
    await mp.tap(BOX);
    await mp.keyboard.type("Start.");
    await mp.setViewportSize({ width: 390, height: 450 });
    await sleep(400);
    const before = await rect(mp, "[data-assistant-form]");
    const sent = (await composer(mp)).sent;
    await mp.tap(OPEN);
    await mp.waitForSelector(`${ROWS}[data-slug="${fill}"]`, { timeout: 8000 });
    await settled(mp);
    await mp.tap(`${ROWS}[data-slug="${plain}"]`);
    await sleep(300);
    let state = await composer(mp);
    assert(state.value === "Start. No {{}} and no {{a.b}} here." && !state.open && state.focus === "box", `a template without a valid placeholder ended with ${JSON.stringify(state)}`);
    await setBox(mp, "Start.");
    await mp.tap(OPEN);
    await mp.waitForSelector(`${ROWS}[data-slug="${fill}"]`, { timeout: 8000 });
    await settled(mp);
    await mp.tap(`${ROWS}[data-slug="${fill}"]`);
    await sleep(300);
    let shown = await form(mp);
    assert(shown.shown && !shown.list, `the form and the list stand ${JSON.stringify(shown)}`);
    assert(shown.title === `${TAG} &lt;i&gt;fill&lt;/i&gt; review`, `the title reads ${shown.title}`);
    assert(JSON.stringify(shown.labels) === '["branch","base"]' && JSON.stringify(shown.values) === '["","master"]', `the fields read ${JSON.stringify(shown)}`);
    assert(JSON.stringify(shown.hints) === '["next","done"]', `the keyboard keys read ${JSON.stringify(shown.hints)}`);
    assert(shown.attrs.every((a) => a.autocomplete === "off" && !/name|mail/i.test(`${a.name} ${a.id}`) && !/branch|base/i.test(a.all)), `the fields invite autofill: ${JSON.stringify(shown.attrs)}`);
    assert(shown.headed && shown.boxInert && shown.inert > 0, `Insert is not in the head or the composer is not inert: ${JSON.stringify(shown)}`);
    assert(shown.focus === "field:branch" && JSON.stringify(shown.selected) === "[0,0]", `picking focused ${shown.focus} with ${JSON.stringify(shown.selected)} selected`);
    await mp.setViewportSize({ width: 390, height: 844 });
    await sleep(400);
    const seen = await mp.evaluate(() => [...document.querySelectorAll("[data-template-fill] .dc-template-head, [data-template-fill] [data-template-field-input], [data-template-fill] label")].map((el) => {
      const b = el.getBoundingClientRect();
      return b.height > 0 && b.top >= 0 && b.bottom <= innerHeight && b.left >= 0 && b.right <= innerWidth;
    }));
    shown = await form(mp);
    assert(shown.focus === "field:branch" && seen.length === 5 && seen.every(Boolean), `with the keyboard down the form is focused on ${shown.focus} or not all in view: ${JSON.stringify(seen)}`);
    await mp.tap('[data-template-field-input][id$="-1"]');
    await sleep(300);
    shown = await form(mp);
    assert(shown.focus === "field:base" && JSON.stringify(shown.values) === '["","master"]' && JSON.stringify(shown.selected) === "[6,6]", `a tap on a field with a default left ${JSON.stringify(shown)}`);
    await mp.setViewportSize({ width: 390, height: 450 });
    await sleep(400);
    await mp.keyboard.type("/dev");
    await mp.tap('[data-template-field-input][id$="-0"]');
    await sleep(300);
    shown = await form(mp);
    assert(shown.focus === "field:branch" && JSON.stringify(shown.values) === '["","master/dev"]', `typing after the default or the tap on the next field left ${JSON.stringify(shown)}`);
    assert(shown.boxes.every((b) => b.h >= 44) && shown.buttons[0] && shown.buttons[1] && shown.buttons[0].h === shown.buttons[1].h && shown.buttons[1].h < 44, `a field is short or Back and Insert are not small alike: ${JSON.stringify([shown.boxes, shown.buttons])}`);
    const panel = await rect(mp, PANEL);
    const head = await rect(mp, "[data-assistant-head]");
    const after = await rect(mp, "[data-assistant-form]");
    const flow = await mp.$eval(PANEL, (el) => getComputedStyle(el).position);
    assert(flow === "static" && !(await rect(mp, BOX)) && panel.y >= head.bottom && panel.y >= after.y && panel.bottom <= after.bottom && Math.abs(after.bottom - before.bottom) <= 1 && panel.right <= 390, `the form ${JSON.stringify(panel)} (${flow}) does not stand in the composer's place ${JSON.stringify(after)} under ${head.bottom}, the composer ended at ${before.bottom}`);
    assert(await mp.evaluate(() => scrollY === 0 && document.documentElement.scrollWidth <= innerWidth), "the page moved under the form");
    await mp.keyboard.press("ArrowDown");
    await mp.keyboard.press("Tab");
    await mp.keyboard.press("Shift+Tab");
    shown = await form(mp);
    assert(shown.shown && shown.focus === "field:branch", `a list key acted in the form: ${JSON.stringify(shown)}`);
    await mp.keyboard.type("login");
    await mp.keyboard.press("Enter");
    shown = await form(mp);
    assert(shown.shown && shown.focus === "field:base" && JSON.stringify(shown.selected) === "[10,10]", `Enter in the first field left ${JSON.stringify(shown)}`);
    await mp.keyboard.press("Enter");
    await sleep(300);
    state = await composer(mp);
    const want = `Start. Review login against master/dev, push login. {{}} {{a.b}} {{${long}}} master/dev stay.`;
    assert(state.value === want && state.at[0] === want.length && state.focus === "box" && !state.open && state.sent === sent, `Enter in the last field left ${JSON.stringify(state)}`);
    assert((await read(page))[0].slug === fill, "the filled template is not the one inserted last");
    await setBox(mp, "");
    await mp.setViewportSize({ width: 390, height: 844 });
    return `form ${panel.y}-${panel.bottom} in the composer's place ${after.y}-${after.bottom}`;
  });

  await run("phone: at 390x844 Back, the gear, Save as template and Insert stand equally tall, smaller than their head", async () => {
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await setBox(mp, "Start.");
    await mp.tap(OPEN);
    await mp.waitForSelector(`${ROWS}[data-slug="${keyboard}"]`, { timeout: 8000 });
    await settled(mp);
    const listHead = await rect(mp, "[data-template-choose] .dc-template-head");
    const gear = await rect(mp, "[data-template-manage]");
    const save = await rect(mp, "[data-template-save]");
    await mp.tap(`${ROWS}[data-slug="${keyboard}"]`);
    await sleep(300);
    const fillHead = await rect(mp, "[data-template-fill] .dc-template-head");
    const back = await rect(mp, "[data-template-back]");
    const insert = await rect(mp, "[data-template-insert]");
    const heights = { back: back?.h, gear: gear?.h, save: save?.h, insert: insert?.h };
    await mp.tap("[data-template-back]");
    await sleep(300);
    await mp.tap(OPEN);
    await setBox(mp, "");
    assert(Object.values(heights).every((h) => h && h === insert.h && h < listHead.h && h < fillHead.h), `the buttons stand ${JSON.stringify(heights)} in heads of ${listHead?.h} and ${fillHead?.h}`);
    return `${insert.h}px in heads of ${listHead.h} and ${fillHead.h}`;
  });

  await run("phone: at 390x844 the first field takes the focus with its default and nothing selected, with the keyboard's room the form stands in the composer's place in the page flow, the box's row back after Back and Insert, a tap on a field selecting nothing, the second field whole when focused, the page inert, no autofill", async () => {
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await setBox(mp, "");
    await mp.tap(BOX);
    await mp.setViewportSize({ width: 390, height: 450 });
    await sleep(400);
    const sent = (await composer(mp)).sent;
    const before = await rect(mp, "[data-assistant-form]");
    try {
      const open = async () => {
        await mp.tap(OPEN);
        await mp.waitForSelector(`${ROWS}[data-slug="${keyboard}"]`, { timeout: 8000 });
        await settled(mp);
        await mp.tap(`${ROWS}[data-slug="${keyboard}"]`);
        await mp.waitForSelector("[data-template-field-input]", { timeout: 8000 });
        await sleep(300);
      };
      const whole = () => mp.evaluate(() => {
        const field = document.activeElement.parentElement.getBoundingClientRect();
        const list = document.querySelector("[data-template-fields]").getBoundingClientRect();
        return { top: Math.round(field.top), bottom: Math.round(field.bottom), inList: field.top >= list.top && field.bottom <= list.bottom, inView: field.top >= 0 && field.bottom <= innerHeight };
      });
      await mp.setViewportSize({ width: 390, height: 844 });
      await sleep(400);
      await open();
      let shown = await form(mp);
      assert(JSON.stringify(shown.labels) === '["name","Qwe Abc"]' && JSON.stringify(shown.values) === '["default","asdqwe"]' && shown.focus === "field:name" && JSON.stringify(shown.selected) === "[7,7]", `the form at 390x844 reads ${JSON.stringify(shown)}`);
      await mp.setViewportSize({ width: 390, height: 450 });
      await sleep(400);
      const taps = [];
      for (const at of [0, 1, 0]) {
        await mp.tap(`[data-template-field-input][id$="-${at}"]`);
        await sleep(300);
        const now = await form(mp);
        taps.push(`${now.focus} ${JSON.stringify(now.selected)}`);
      }
      const tapped = await form(mp);
      assert(/^field:name \[(\d+),\1\]$/.test(taps[0]) && /^field:Qwe Abc \[(\d+),\1\]$/.test(taps[1]) && /^field:name \[(\d+),\1\]$/.test(taps[2]) && JSON.stringify(tapped.values) === '["default","asdqwe"]', `taps on the fields left ${taps.join(", ")} with ${JSON.stringify(tapped.values)}`);
      assert(shown.attrs.every((a) => a.autocomplete === "off" && !/name|mail/i.test(`${a.name} ${a.id}`) && !/name|qwe/i.test(a.all)), `the fields invite autofill: ${JSON.stringify(shown.attrs)}`);
      const panel = await rect(mp, PANEL);
      const after = await rect(mp, "[data-assistant-form]");
      const flow = await mp.$eval(PANEL, (el) => getComputedStyle(el).position);
      assert(flow === "static" && !(await rect(mp, BOX)) && panel.y >= after.y && panel.bottom <= after.bottom && Math.abs(after.bottom - before.bottom) <= 1, `the form ${JSON.stringify(panel)} (${flow}) does not take the composer's place ${JSON.stringify(after)}, it ended at ${before.bottom}`);
      const insert = await rect(mp, "[data-template-insert]");
      const fillHead = await rect(mp, "[data-template-fill] .dc-template-head");
      assert(shown.headed && insert.y >= fillHead.y && insert.bottom <= fillHead.bottom && insert.h < 44, `Insert ${JSON.stringify(insert)} is not small in the head ${JSON.stringify(fillHead)}`);
      let field = await whole();
      assert(field.inList && field.inView, `the first field stands cut ${JSON.stringify(field)}`);
      assert(shown.boxInert && shown.inert > 0, `the page is not inert: ${JSON.stringify(shown)}`);
      const kept = await mp.evaluate(() => {
        document.querySelector("[data-assistant-input]").focus();
        document.querySelector("[data-assistant-send]").focus();
        document.querySelector("[data-assistant-head] a, [data-assistant-head] button")?.focus();
        return document.activeElement?.matches("[data-template-field-input]");
      });
      assert(kept, "something outside the form took the focus");
      const walk = [];
      for (let i = 0; i < 4; i++) {
        await mp.keyboard.press("Tab");
        walk.push((await form(mp)).focus);
      }
      assert(walk.join(" ") === "field:Qwe Abc insert back field:name", `Tab walks ${walk.join(" ")}`);
      await mp.keyboard.press("Enter");
      await sleep(300);
      shown = await form(mp);
      field = await whole();
      assert(shown.focus === "field:Qwe Abc" && field.inList && field.inView, `the second field stands cut ${JSON.stringify(field)}: ${shown.focus}`);
      await mp.tap("[data-template-back]");
      await sleep(300);
      shown = await form(mp);
      const back = await rect(mp, BOX);
      assert(!shown.shown && shown.inert === 0 && !shown.boxInert && back && back.h > 0, `Back left the page inert or the box away: ${JSON.stringify(shown)}, box ${JSON.stringify(back)}`);
      await mp.tap(`${ROWS}[data-slug="${keyboard}"]`);
      await mp.waitForSelector("[data-template-field-input]", { timeout: 8000 });
      await sleep(300);
      await mp.tap("[data-template-insert]");
      await sleep(300);
      const state = await composer(mp);
      shown = await form(mp);
      assert(state.value === "test default, default / asdqwe" && state.focus === "box" && !state.open && state.sent === sent && shown.inert === 0 && await rect(mp, BOX), `Insert left ${JSON.stringify(state)}, ${shown.inert} inert`);
      await setBox(mp, "");
      return `form ${panel.y}-${panel.bottom} in the composer's place ${after.y}-${after.bottom}`;
    } finally {
      await mp.setViewportSize({ width: 390, height: 844 });
    }
  });

  await run("phone: at 390x844 with the visual viewport ending above the keyboard, every placeholder field of four that takes the focus, down and back up, stands whole in the list with the next one", async () => {
    const answer = await post(page, "/assistants/templates", { form: "save", title: `${TAG} fill four`, text: "{{one}} {{two}} {{three}} {{four}}" });
    assert(answer.status === 200, `saving fill four answered ${JSON.stringify(answer)}`);
    const four = answer.body.slug;
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await setBox(mp, "");
    await mp.tap(BOX);
    await mp.evaluate(() => {
      const view = window.visualViewport;
      const top = Math.max(0, Math.round(document.querySelector("[data-assistant-form]").getBoundingClientRect().bottom) - 400);
      Object.defineProperty(view, "offsetTop", { configurable: true, get: () => top });
      Object.defineProperty(view, "height", { configurable: true, get: () => 400 });
      view.dispatchEvent(new Event("resize"));
    });
    const seen = () => mp.evaluate(() => {
      const list = document.querySelector("[data-template-fields]");
      const room = list.getBoundingClientRect();
      const whole = (el) => {
        const box = el.getBoundingClientRect();
        return box.top >= room.top - 0.5 && box.bottom <= room.bottom + 0.5;
      };
      const field = document.activeElement?.closest("[data-template-fields] > *");
      const next = field?.nextElementSibling;
      return { focus: document.activeElement?.labels?.[0]?.textContent, whole: !!field && whole(field), next: next ? whole(next) : null, scroll: Math.round(list.scrollTop), cut: list.scrollHeight > list.clientHeight };
    });
    try {
      await mp.tap(OPEN);
      await mp.waitForSelector(`${ROWS}[data-slug="${four}"]`, { timeout: 8000 });
      await settled(mp);
      await mp.tap(`${ROWS}[data-slug="${four}"]`);
      await mp.waitForFunction(() => document.activeElement?.matches("[data-template-field-input]"), null, { timeout: 8000 });
      await sleep(300);
      const steps = [await seen()];
      for (const at of [1, 2, 3, 2, 1, 0]) {
        await mp.focus(`[data-template-field-input][id$="-${at}"]`);
        await sleep(200);
        steps.push(await seen());
      }
      const names = ["one", "two", "three", "four", "three", "two", "one"];
      assert(steps[0].cut, `the four fields fit the list, nothing scrolls: ${JSON.stringify(steps[0])}`);
      assert(steps.every((s, i) => s.focus === names[i] && s.whole && s.next === (names[i] === "four" ? null : true)), `a focused field or the next one stands cut: ${JSON.stringify(steps)}`);
      return steps.map((s) => `${s.focus}@${s.scroll}`).join(" ");
    } finally {
      await mp.evaluate(() => {
        delete window.visualViewport.offsetTop;
        delete window.visualViewport.height;
        window.visualViewport.dispatchEvent(new Event("resize"));
      }).catch(() => {});
      await post(page, "/assistants/templates", { form: "delete", slug: four }).catch(() => {});
    }
  });

  await run("phone: @ opens the file list over the box and a tap picks a file while the visual viewport starts inside the composer, as iOS reports it with the keyboard up, before the placeholder form and after leaving it by Back, Escape, Insert and a tap outside", async () => {
    const project = `${TAG}-at-${Date.now().toString(36)}`;
    await L.createProject(page, project);
    await page.evaluate(async (proj) => {
      const token = document.querySelector('meta[name="csrf-token"]').content;
      await fetch(`/projects/${proj}/editor/create`, { method: "POST", headers: { "X-CSRF-Token": token, "Content-Type": "application/x-www-form-urlencoded" }, body: "path=notes.md" });
    }, project);
    const mp = await mobilePage();
    await mp.setViewportSize({ width: 390, height: 844 });
    await mp.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
    await mp.waitForSelector("dc-assistant[ready]", { timeout: 15000 });
    await setBox(mp, "");
    await mp.tap(BOX);
    await mp.evaluate(() => {
      const view = window.visualViewport;
      const top = Math.round(document.querySelector("[data-assistant-form]").getBoundingClientRect().top) + 20;
      Object.defineProperty(view, "offsetTop", { configurable: true, get: () => top });
      Object.defineProperty(view, "height", { configurable: true, get: () => 400 });
      view.dispatchEvent(new Event("resize"));
    });
    const picked = [];
    const mention = async (after) => {
      const left = await mp.evaluate(() => ({ inert: document.querySelectorAll("[inert]").length, filling: !!document.querySelector("[data-template-filling]") }));
      assert(!left.inert && !left.filling, `${after} left ${JSON.stringify(left)}`);
      await setBox(mp, "");
      await mp.tap(BOX);
      await mp.keyboard.type(`@${project}`);
      const row = `[data-mention-list] [role="option"][data-project-name="${project}"]`;
      await mp.waitForSelector(row, { timeout: 8000 });
      await sleep(300);
      const place = await mp.evaluate(() => {
        const panel = document.querySelector("[data-mention-panel]").getBoundingClientRect();
        return { top: Math.round(panel.top), bottom: Math.round(panel.bottom), box: Math.round(document.querySelector("[data-assistant-input]").getBoundingClientRect().top) };
      });
      assert(place.bottom <= place.box && place.bottom > place.top, `${after} the @ list stands at ${JSON.stringify(place)}, not over the box`);
      await mp.tap(row);
      await mp.keyboard.type("notes");
      const file = mp.locator('[data-mention-list] [role="option"]', { hasText: "notes.md" }).first();
      await file.waitFor({ timeout: 8000 });
      await file.tap();
      await mp.waitForFunction(() => !document.querySelector("[data-mention-panel]")?.getClientRects().length, null, { timeout: 8000 });
      const value = await mp.$eval(BOX, (el) => el.value);
      assert(value.endsWith(`/${project}/notes.md `), `${after} @ put ${JSON.stringify(value)}`);
      picked.push(after);
      await setBox(mp, "");
    };
    const openForm = async () => {
      await mp.tap(BOX);
      await mp.tap(OPEN);
      await mp.waitForSelector(`${ROWS}[data-slug="${keyboard}"]`, { timeout: 8000 });
      await settled(mp);
      await mp.tap(`${ROWS}[data-slug="${keyboard}"]`);
      await mp.waitForFunction(() => document.activeElement?.matches("[data-template-field-input]"), null, { timeout: 8000 });
      await sleep(200);
    };
    try {
      await mention("before the form");
      await openForm();
      await mp.tap("[data-template-back]");
      await sleep(200);
      await mention("after Back");
      await openForm();
      await mp.keyboard.press("Escape");
      await sleep(200);
      await mp.keyboard.press("Escape");
      await sleep(200);
      await mention("after Escape twice");
      await openForm();
      await mp.tap("[data-template-insert]");
      await sleep(200);
      await mention("after Insert");
      await openForm();
      const top = await mp.$eval("[data-assistant-scroll]", (el) => el.getBoundingClientRect().top);
      await mp.touchscreen.tap(195, Math.round(top) + 20);
      await sleep(200);
      await mention("after a tap outside");
      return picked.join(", ");
    } finally {
      await mp.evaluate(() => {
        delete window.visualViewport.offsetTop;
        delete window.visualViewport.height;
        window.visualViewport.dispatchEvent(new Event("resize"));
      }).catch(() => {});
      await L.deleteProject(page, project).catch(() => {});
    }
  });

  await run("desktop: the placeholder form's first field takes the focus with the cursor after its default and nothing selected, Tab and Shift+Tab go round fields and buttons, Ctrl+Enter and Cmd+Enter insert from any field, an empty field keeps its placeholder, no value is remembered, Escape goes back and a second Escape closes", async () => {
    await openAssistant(page, id);
    await setBox(page, "x ");
    const sent = (await composer(page)).sent;
    const pick = async (slug = fill, query = "fill review") => {
      await page.keyboard.press("Control+Alt+KeyP");
      await page.waitForSelector(ROWS, { timeout: 8000 });
      await page.keyboard.type(`${TAG} ${query}`);
      await page.waitForFunction((want) => document.querySelector('[data-template-list] [role="option"].active')?.dataset.slug === want, slug, { timeout: 8000 });
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => document.activeElement?.matches("[data-template-field-input]"), null, { timeout: 8000 });
    };
    await pick(keyboard, "fill test");
    const first = await form(page);
    assert(first.focus === "field:name" && first.values[0] === "default" && JSON.stringify(first.selected) === "[7,7]", `the first field is not focused with the cursor after its default: ${JSON.stringify(first)}`);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await sleep(200);
    await pick();
    const order = [];
    for (const key of ["Tab", "Tab", "Tab", "Shift+Tab", "Shift+Tab", "Shift+Tab", "Shift+Tab"]) {
      await page.keyboard.press(key);
      order.push((await form(page)).focus);
    }
    assert(order.join(" ") === "field:base insert back insert field:base field:branch back", `Tab walks ${order.join(" ")}`);
    await page.keyboard.press("Tab");
    await page.keyboard.press("Tab");
    await page.keyboard.type("/dev");
    await page.keyboard.press("Control+Enter");
    await sleep(300);
    let state = await composer(page);
    const empty = `x Review {{branch}} against master/dev, push {{branch}}. {{}} {{a.b}} {{${long}}} master/dev stay.`;
    assert(state.value === empty && state.focus === "box" && !state.open && state.sent === sent, `Ctrl+Enter left ${JSON.stringify(state)}`);
    await setBox(page, "x ");
    await pick();
    let shown = await form(page);
    assert(JSON.stringify(shown.values) === '["","master"]', `the form remembers ${JSON.stringify(shown.values)}`);
    await page.keyboard.type("b1");
    await page.keyboard.press("Meta+Enter");
    await sleep(300);
    state = await composer(page);
    assert(state.value === `x Review b1 against master, push b1. {{}} {{a.b}} {{${long}}} master stay.` && state.focus === "box" && !state.open, `Cmd+Enter left ${JSON.stringify(state)}`);
    await setBox(page, "keep me");
    await page.$eval(BOX, (el) => el.setSelectionRange(2, 2));
    await pick();
    await page.keyboard.press("Escape");
    await sleep(200);
    shown = await form(page);
    const marked = await page.$eval(`${ROWS}.active`, (el) => el.dataset.slug).catch(() => "");
    assert(!shown.shown && shown.list && shown.focus === "filter" && marked === fill && shown.inert === 0, `Escape in the form left ${JSON.stringify(shown)} with ${marked} marked`);
    await page.keyboard.press("Escape");
    await sleep(200);
    state = await composer(page);
    assert(!state.open && state.value === "keep me" && state.focus === "box" && state.at[0] === 2 && state.at[1] === 2, `the second Escape left ${JSON.stringify(state)}`);
    await sleep(800);
    assert((await composer(page)).sent === sent, "a key of the form sent the message");
    await setBox(page, "");
    return order.join(" ");
  });

  await run("desktop: a message that holds a placeholder sends as typed at once on Enter and on the button, no question", async () => {
    await openAssistant(page, id);
    const tap = posts(page, id);
    try {
      const held = "Deploy {{ target }} now, {{}} stays.";
      await setBox(page, held);
      await page.keyboard.press("Enter");
      await page.waitForFunction((text) => [...document.querySelectorAll('[data-assistant-message][data-role="user"]')].some((el) => el.textContent.includes(text)), "Deploy {{ target }} now", { timeout: 8000 });
      await sleep(800);
      const state = await composer(page);
      assert(!(await page.$(SWAL)) && tap.sent.length === 1 && tap.sent[0] === held && state.value === "" && state.focus === "box", `Enter asked or did not send: ${JSON.stringify(tap.sent)}, left ${JSON.stringify(state)}`);
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 }).catch(() => {});
      await setBox(page, "Ship {{branch:main}}.");
      await page.click("[data-assistant-send]");
      await sleep(800);
      assert(!(await page.$(SWAL)) && tap.sent.length === 2 && tap.sent[1] === "Ship {{branch:main}}.", `the button asked or did not send: ${JSON.stringify(tap.sent)}`);
      await page.waitForFunction(() => !document.querySelector("dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 }).catch(() => {});
      return `${tap.sent.length} posts`;
    } finally {
      tap.stop();
    }
  });

  await run("an assistant's editor tab fills a template's placeholders in its picker and sends one left as typed", async () => {
    const project = `${TAG}-fill-${Date.now().toString(36)}`;
    await L.createProject(page, project);
    const tap = posts(page, id);
    try {
      await page.goto(`${BASE}/projects/${project}/editor`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForSelector(".cm-editor, .editor-textarea", { state: "attached", timeout: 20000 });
      await sleep(600);
      await page.keyboard.press("Control+i");
      await page.waitForSelector(`[data-asst-pick="${id}"]`, { state: "visible", timeout: 10000 });
      await L.openPicked(page, `[data-asst-pick="${id}"]`);
      const host = `.editor-assistant-box dc-assistant[assistant-id="${id}"]`;
      await page.waitForSelector(`${host}[ready][active]`, { timeout: 15000 });
      await page.waitForFunction(() => !document.querySelector(".editor-assistant-box dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 }).catch(() => {});
      await setBox(page, "", host);
      await page.click(`${host} ${OPEN}`);
      await page.waitForSelector(`${host} ${ROWS}[data-slug="${fill}"]`, { timeout: 8000 });
      await page.click(`${host} ${ROWS}[data-slug="${fill}"]`);
      await page.waitForFunction(() => document.activeElement?.matches("[data-template-field-input]"), null, { timeout: 8000 });
      const shown = await form(page, host);
      assert(shown.shown && JSON.stringify(shown.labels) === '["branch","base"]' && shown.focus === "field:branch", `the tab's form reads ${JSON.stringify(shown)}`);
      const ids = await page.$eval(host, (el) => [...el.querySelectorAll("[data-template-fill] [id]")].map((n) => n.id));
      assert(ids.length && ids.every((n) => n.startsWith(`assistant-${id}-`)), `the form's ids carry no assistant: ${ids}`);
      await page.keyboard.press("Escape");
      await sleep(200);
      assert(!(await form(page, host)).shown && (await composer(page, host)).open, "Escape in the tab's form did not go back to the list");
      await page.click(`${host} ${ROWS}[data-slug="${fill}"]`);
      await page.waitForFunction(() => document.activeElement?.matches("[data-template-field-input]"), null, { timeout: 8000 });
      await page.keyboard.press("Enter");
      await page.keyboard.press("Enter");
      await sleep(300);
      const state = await composer(page, host);
      assert(state.value.startsWith("Review {{branch}} against master") && state.focus === "box" && !state.open && !tap.sent.length, `the tab's insert left ${JSON.stringify(state)}`);
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => document.querySelector(".editor-assistant-box [data-assistant-input]")?.value === "", null, { timeout: 8000 });
      await sleep(800);
      assert(!(await page.$(SWAL)) && tap.sent.length === 1 && tap.sent[0].startsWith("Review {{branch}}"), `the tab asked or posted ${JSON.stringify(tap.sent)}`);
      await page.waitForFunction(() => !document.querySelector(".editor-assistant-box dc-assistant")?.hasAttribute("running"), null, { timeout: 30000 }).catch(() => {});
      return `${ids.length} ids, one post`;
    } finally {
      tap.stop();
      await L.deleteProject(page, project).catch(() => {});
    }
  });

  for (const slug of made) await post(page, "/assistants/templates", { form: "delete", slug }).catch(() => {});
}

module.exports = { placeholderChecks };
