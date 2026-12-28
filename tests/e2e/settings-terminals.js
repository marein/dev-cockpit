const L = require("./lib");
const { assert, BASE, sleep } = L;
const { until } = require("./slack-page");

// The order of the settings pages and the pages that replace General, chromium,
// a 390x844 touch phone beside a desktop. The rail's Settings, /settings and
// the docs open Setup, the first page. The rest of the column is sorted by name,
// the coders as one group. Settings › Terminals (settings_terminals.gohtml) holds
// Restore, Shell history and the coders' Paste as file, Settings › Assistants ›
// Thread the assistants' Paste as file. Each page saves its own settings, shows
// the message in view and leaves the other page's alone. Settings › Messengers
// opens Slack, Telegram is its second tab. The old addresses redirect and keep
// the anchor. The form of a page loaded before the split, with the markup of a
// released build, still saves all four settings.
//
// Needs a fresh throwaway instance with the fakes first on PATH, they bring
// more than one coder. It puts its settings back.

const COCKPIT = '.dc-tabbar button[data-ctx-area="cockpit"]';
const SHEET = "dc-ctx-sheet:not([hidden])";
const FIRST = "/setup";
const TERMINALS = "/settings/terminals";
const THREAD = "/settings/assistant/thread";
const DEFAULTS = { restore: false, history: false, coder: "true 7500", assistant: "true 7500", done: false };

const OLD_FORM = (token) => `<form method="post" action="/settings/general" id="settings-general">
  <input type="hidden" name="csrf_token" value="${token}"><input type="hidden" name="form" value="general">
  <input type="checkbox" name="restore" value="on"><input type="checkbox" name="history" value="on" checked>
  <input type="hidden" name="paste_assistant" value="0"><input type="checkbox" name="paste_assistant" value="1" checked>
  <input type="number" name="paste_assistant_chars" value="4000">
  <input type="hidden" name="paste_coder" value="0"><input type="checkbox" name="paste_coder" value="1" checked>
  <input type="number" name="paste_coder_chars" value="5000">
  <button type="submit" class="btn btn-primary">Save</button></form>`;

const open = async (one, path) => {
  await one.goto(`${BASE}${path}`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(one);
};

// rows reads a column's rows from top to bottom, a coder's in brackets.
const rows = (one, scope) => one.$$eval(`${scope} [data-settings-nav] > *`, (all) => all
  .map((el) => ({ el, top: el.getBoundingClientRect().top }))
  .sort((a, b) => a.top - b.top)
  .map(({ el }) => {
    const name = (el.querySelector(".dc-trunc, .flex-column > span")?.textContent || el.textContent).trim();
    return el.classList.contains("is-nested") ? `(${name})` : name;
  }));

// stands reads both pages in a session of their own, past what a tab shows.
const stands = (page) => page.evaluate(async ([terminals, thread]) => {
  const read = async (path) => new DOMParser().parseFromString(await (await fetch(path)).text(), "text/html");
  const [t, a] = await Promise.all([read(terminals), read(thread)]);
  const on = (doc, name) => doc.querySelector(`input[type="checkbox"][name="${name}"]`).hasAttribute("checked");
  const paste = (doc, name) => `${on(doc, name)} ${doc.querySelector(`[name="${name}_chars"]`).getAttribute("value")}`;
  return { restore: on(t, "restore"), history: on(t, "history"), coder: paste(t, "paste_coder"), assistant: paste(a, "paste_assistant"), done: on(a, "unfold-done") };
}, [TERMINALS, THREAD]);

const same = (got, want, what) => assert(JSON.stringify(got) === JSON.stringify(want), `${what}: ${JSON.stringify(got)}`);

async function save(one, form, tap) {
  const button = one.locator(`${form} button[type="submit"]`);
  await Promise.all([one.waitForResponse((r) => r.request().method() === "POST"), tap ? button.tap() : button.click()]);
  await one.waitForSelector('.alert:has-text("Settings saved.")', { timeout: 8000 });
  await until(`the message of ${form} in view`, () => one.$eval(".alert-success", (el) => {
    const box = el.getBoundingClientRect();
    const body = el.closest(".dc-work-body").getBoundingClientRect();
    return box.top >= body.top && box.bottom <= body.bottom && el.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2));
  }), 3000);
}

L.runFeature("settings-terminals", async ({ page, run, mobilePage }) => {
  const phone = await mobilePage();
  for (const one of [page, phone]) one.setDefaultTimeout(10000);
  await open(page, "/projects");
  same(await stands(page), DEFAULTS, "this instance has stored settings already, it needs a fresh one");

  await run("the rail's Settings, /settings and the docs open Setup, the first row of the column", async () => {
    await page.click('.dc-rail a:has-text("Settings")');
    await page.waitForURL(`${BASE}${FIRST}`);
    assert(await page.locator(`.dc-rail a[href="${FIRST}"].active`).count() === 1 && await page.locator(`[data-settings-nav] a[href="${FIRST}"].active`).isVisible(), "Setup is not marked");
    await open(page, "/settings");
    assert(page.url() === `${BASE}${FIRST}`, `/settings led to ${page.url()}`);
    await open(page, "/docs");
    await page.click('[data-bs-target="#settings-body"], #settings .accordion-button').catch(() => {});
    assert(await page.locator(`#settings a[href="${FIRST}"]`).count() === 1, "the docs do not lead to the settings");
  });

  await run("the column and the phone's Cockpit sheet start with Setup, the rest is sorted by name, the coders one group, General is gone", async () => {
    await open(page, TERMINALS);
    await open(phone, "/projects");
    await phone.tap(COCKPIT);
    await phone.waitForSelector(`${SHEET} [data-settings-nav]`);
    for (const [one, scope] of [[page, ".dc-ctx"], [phone, SHEET]]) {
      const all = await rows(one, scope);
      const top = all.filter((name) => !name.startsWith("("));
      const group = all.slice(all.indexOf("Coder") + 1, all.indexOf("Costs"));
      same(top, ["Setup", "Approvals", "Assistants", "Backup", "Browser", "Coder", "Costs", "Docker", "Editor", "Forges", "Messengers", "Notifications", "Plugins", "Projects", "Sharing", "SSH agent", "Terminals", "Trust"], "the rows are");
      assert(group.length > 1 && group.every((name) => name.startsWith("(")) && group.length === all.length - top.length, `the coders stand apart: ${all}`);
    }
    await phone.locator(`${SHEET} a[href="${TERMINALS}"]`).tap();
    await phone.waitForURL(`${BASE}${TERMINALS}`);
    return (await rows(page, ".dc-ctx")).join(", ");
  });

  await run("phone: Terminals saves its three settings by tap and leaves the assistants' alone, a reload keeps them", async () => {
    assert(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the page is wider than the phone");
    await phone.locator('#settings-terminal-restore input[type="checkbox"]').tap();
    await phone.locator('#settings-shell-history input[type="checkbox"]').tap();
    await phone.locator("#settings-paste-coder-chars").tap();
    await phone.fill("#settings-paste-coder-chars", "900");
    await save(phone, "#settings-terminals", true);
    assert(new URL(phone.url()).pathname === TERMINALS, `the save led to ${phone.url()}`);
    await phone.reload({ waitUntil: "domcontentloaded" });
    same(await stands(page), { ...DEFAULTS, restore: true, history: true, coder: "true 900" }, "after the save");
  });

  await run("Thread saves the assistants' threshold beside its switches and leaves Terminals alone, its link leads there", async () => {
    await open(phone, TERMINALS);
    await phone.locator('#settings-paste-file a[href^="/settings/assistant/thread"]').tap();
    await phone.waitForURL(`${BASE}${THREAD}#settings-paste-file`);
    await until("the threshold in view", () => phone.$eval("#settings-paste-assistant-chars", (el) => { const box = el.getBoundingClientRect(); return box.top >= 0 && box.bottom < innerHeight; }), 5000);
    await open(page, THREAD);
    await page.check('[name="unfold-done"][type="checkbox"]');
    await page.fill("#settings-paste-assistant-chars", "1200");
    await page.press("#settings-paste-assistant-chars", "Enter");
    await until("the save", async () => (await stands(page)).assistant === "true 1200", 8000);
    same(await stands(page), { restore: true, history: true, coder: "true 900", assistant: "true 1200", done: true }, "after the save");
  });

  await run("a save says so in view, on a phone and in a low window, above the form and in it", async () => {
    await page.setViewportSize({ width: 1280, height: 768 });
    for (const [path, form] of [[THREAD, "#settings-assistant-thread"], [TERMINALS, "#settings-terminals"], ["/settings/approvals", "#settings-approvals"], ["/settings/editor/lsp", "#settings-editor-lsp"], ["/settings/assistant/models", "#settings-assistant-models"]]) {
      for (const one of [phone, page]) {
        await open(one, path);
        await save(one, form, one === phone);
      }
    }
  });

  await run("a refused number on Thread stays at its field with the switches as set, and stores nothing", async () => {
    await open(page, THREAD);
    await page.uncheck('[name="unfold-done"][type="checkbox"]');
    await page.fill("#settings-paste-assistant-chars", "3");
    await page.$eval("#settings-assistant-thread", (form) => { form.noValidate = true; });
    await Promise.all([page.waitForResponse((r) => r.status() === 422), page.click('#settings-assistant-thread button[type="submit"]')]);
    await page.waitForSelector("#settings-paste-assistant-chars-error", { state: "visible" });
    assert(await page.inputValue("#settings-paste-assistant-chars") === "3" && !(await page.isChecked('[name="unfold-done"][type="checkbox"]')), "the refusal lost what was set");
    const now = await stands(page);
    assert(now.assistant === "true 1200" && now.done, `the refusal stored ${JSON.stringify(now)}`);
  });

  await run("phone: Messengers opens Slack out of the sheet, Telegram is one tap away, both tabs in view", async () => {
    await open(phone, "/projects");
    await phone.tap(COCKPIT);
    await phone.locator(`${SHEET} [data-settings-nav] a:has-text("Messengers")`).tap();
    for (const bot of ["slack", "telegram"]) {
      if (bot === "telegram") await phone.tap('[data-messenger-sections] a:has-text("Telegram")');
      await phone.waitForURL(`${BASE}/settings/messengers/${bot}`);
      await phone.waitForSelector(`[data-${bot}-status]`);
      const got = await phone.evaluate(() => ({
        tabs: [...document.querySelectorAll("[data-messenger-sections] a")].map((a) => a.textContent.trim() + (a.classList.contains("active") ? "*" : "")).join(),
        inView: [...document.querySelectorAll("[data-messenger-sections] a")].every((a) => { const box = a.getBoundingClientRect(); return box.left >= 0 && box.right <= innerWidth && box.width > 0; }),
        rows: [...document.querySelectorAll(".dc-ctx [data-settings-nav] .active")].map((a) => a.textContent.trim()).join(),
        wide: document.documentElement.scrollWidth > innerWidth,
      }));
      same(got, { tabs: bot === "slack" ? "Slack*,Telegram" : "Slack,Telegram*", inView: true, rows: "Messengers", wide: false }, `the ${bot} tab`);
    }
  });

  await run("the old addresses lead to their new places with their anchor, typed and from a link of an open page", async () => {
    for (const bot of ["slack", "telegram"]) {
      await open(phone, `/settings/assistant/${bot}#settings-assistant-${bot}`);
      assert(phone.url() === `${BASE}/settings/messengers/${bot}#settings-assistant-${bot}`, `it led to ${phone.url()}`);
    }
    await open(phone, "/settings/general#settings-shell-history");
    assert(phone.url() === `${BASE}${TERMINALS}#settings-shell-history`, `it led to ${phone.url()}`);
    await open(page, "/docs");
    await page.evaluate(() => {
      const link = Object.assign(document.createElement("a"), { href: "/settings/general", id: "old-link", textContent: "General" });
      document.querySelector(".dc-work-body").prepend(link);
    });
    await page.click("#old-link");
    await page.waitForSelector("#settings-terminals");
    assert(new URL(page.url()).pathname === TERMINALS, `the link led to ${page.url()}`);
  });

  await run("the form of a page loaded before the split saves all four settings", async () => {
    await open(page, TERMINALS);
    await page.evaluate((html) => { document.querySelector("#settings-terminals").outerHTML = html; }, OLD_FORM(await page.getAttribute('meta[name="csrf-token"]', "content")));
    await page.click('#settings-general button[type="submit"]');
    await page.waitForSelector("#settings-terminals .alert");
    assert(new URL(page.url()).pathname === TERMINALS, `the old form led to ${page.url()}`);
    same(await stands(page), { restore: false, history: true, coder: "true 5000", assistant: "true 4000", done: true }, "after the old form");
  });

  await open(page, TERMINALS);
  await page.uncheck('[name="restore"][type="checkbox"]');
  await page.uncheck('[name="history"][type="checkbox"]');
  await page.fill("#settings-paste-coder-chars", "7500");
  await save(page, "#settings-terminals");
  await open(page, THREAD);
  await page.uncheck('[name="unfold-done"][type="checkbox"]');
  await page.fill("#settings-paste-assistant-chars", "7500");
  await save(page, "#settings-assistant-thread");
  await sleep(100);
});
