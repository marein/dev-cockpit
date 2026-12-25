const L = require("./lib");
const { assert, BASE } = L;

// The costs settings, checks of costs.js on its instance and its books.

async function settingsChecks({ page, run, mobilePage, helpers }) {
  const { openCosts, visible } = helpers;

  await run("the costs settings switch the refresh and show where the prices stand", async () => {
    const box = '#settings-costs input[name="price_refresh"]';
    const text = (sel) => page.locator(sel).innerText();
    await page.goto(`${BASE}/settings/general`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(page);
    assert(await page.locator('input[name="price_refresh"], #settings-price-refresh, [data-price-status]').count() === 0, "the list prices still sit in the general settings");
    await Promise.all([page.waitForURL(/\/settings\/costs$/), page.click('[data-settings-nav] a[href="/settings/costs"]')]);
    await page.waitForSelector("#settings-costs", { state: "visible", timeout: 8000 });
    assert(await page.locator('[data-settings-nav] a[href="/settings/costs"].active').count() === 1, "the costs entry is not marked");
    assert(await page.locator(box).isChecked(), "the refresh is not on by default");
    assert(/^API list prices\. Local Ollama models count tokens only\.$/.test(await text("[data-costs-settings-note]")), "the note is missing");
    const table = await text("[data-price-table]");
    const fetched = await text("[data-price-fetched]");
    assert(table === "Built into this version" && fetched === "Never" || table === "Refreshed from LiteLLM" && fetched !== "Never" && fetched !== "",
      `table ${table}, last fetch ${fetched}`);
    const next = await text("[data-price-next]");
    assert(next === "Within a minute" || /\d/.test(next), `next fetch ${next}`);
    const otable = await text("[data-ollama-table]");
    const ofetched = await text("[data-ollama-fetched]");
    const outcome = await text("[data-ollama-outcome]");
    assert(otable === "Built into this version" && ofetched === "Never" || otable === "Refreshed from ollama.com" && /\d/.test(ofetched) && /^Took \d+ models$/.test(outcome),
      `ollama table ${otable}, last fetch ${ofetched}, outcome ${outcome}`);
    assert(outcome === "None yet" || /^(Took \d+ models|Kept the last table, .+)$/.test(outcome), `ollama outcome ${outcome}`);
    const ultra = '[data-ollama-model="nemotron-3-ultra"]';
    assert(await visible(page, ultra), "the Ollama table lacks nemotron-3-ultra");
    assert(/^\$\d/.test(await text(`${ultra} [data-ollama-input]`)) && /^\$\d/.test(await text(`${ultra} [data-ollama-output]`)), "nemotron-3-ultra prices");
    assert(/^\$[\d.]+ \/ \$[\d.]+ \/ \$[\d.]+$/.test(await text('[data-ollama-model="deepseek-v4-pro"] [data-ollama-off-peak]')), "deepseek-v4-pro has no off-peak rate");
    const models = await page.$$eval("[data-price-model]", (rows) => rows.map((r) => r.dataset.priceModel));
    for (const m of ["claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-4-5", "nemotron-3-ultra", "qwen3:8b"]) assert(models.includes(m), `model ${m} missing in ${models}`);
    const opus = '[data-price-model="claude-opus-5-5"]';
    assert((await text(`${opus} [data-price-output]`)) === "$20.00", "opus output price");
    for (const f of ["input", "cache-read", "cache-write-5m", "cache-write-1h", "web-search"]) {
      assert(/^\$\d/.test(await text(`${opus} [data-price-${f}]`)), `opus ${f} price`);
    }
    assert((await text('[data-price-model="claude-haiku-4-5"] [data-price-output]')) === "$5.00", "haiku output price");
    const ollama = '[data-price-model="nemotron-3-ultra"]';
    assert(await page.locator(`${ollama} [data-price-unpriced]`).count() === 0, "the ollama cloud model is marked unpriced");
    assert(/^\$\d/.test(await text(`${ollama} [data-price-input]`)), "the ollama cloud model shows no price");
    const local = '[data-price-model="qwen3:8b"]';
    assert(await visible(page, `${local} [data-price-unpriced]`), "the local model is not marked unpriced");
    assert(await page.locator(`${local} [data-price-input]`).count() === 0, "the local model shows a price");

    await page.locator(box).uncheck();
    await Promise.all([page.waitForURL(/\/settings\/costs/), page.click('#settings-costs button[type="submit"]')]);
    await page.goto(`${BASE}/settings/costs`, { waitUntil: "domcontentloaded" });
    assert(!(await page.locator(box).isChecked()), "switching the refresh off did not stick");
    assert((await text("[data-price-next]")) === "None, refresh is off", "the next fetch does not say the refresh is off");
    await openCosts(page);
    assert(/refresh is off\./.test(await page.locator("[data-cost-prices]").innerText()), "the page does not say the refresh is off");
    await page.goto(`${BASE}/settings/costs`, { waitUntil: "domcontentloaded" });
    await page.locator(box).check();
    await Promise.all([page.waitForURL(/\/settings\/costs/), page.click('#settings-costs button[type="submit"]')]);
    await page.goto(`${BASE}/settings/costs`, { waitUntil: "domcontentloaded" });
    assert(await page.locator(box).isChecked(), "switching the refresh back on did not stick");
    assert((await text("[data-price-next]")) !== "None, refresh is off", "the next fetch still says the refresh is off");
    await openCosts(page);
    assert(!/refresh is off/.test(await page.locator("[data-cost-prices]").innerText()), "the page still says the refresh is off");
  });

  await run("the costs settings keep three months by default, at least two", async () => {
    const field = '#settings-costs input[name="retention"]';
    const kept = () => page.locator("[data-cost-retention-kept]").innerText();
    const months = (n) => {
      const d = new Date();
      const names = [];
      for (let i = n - 1; i >= 0; i--) names.push(new Date(d.getFullYear(), d.getMonth() - i, 1).toLocaleString("en-US", { month: "long" }));
      return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
    };
    const save = async (value) => {
      await page.fill(field, value);
      await page.evaluate(() => {
        const form = document.querySelector("#settings-costs");
        form.querySelector('input[name="retention"]').removeAttribute("min");
        form.querySelector('input[name="retention"]').removeAttribute("max");
        form.dataset.stale = "1";
      });
      await page.click('#settings-costs button[type="submit"]');
      await page.waitForSelector("#settings-costs:not([data-stale])", { state: "visible", timeout: 8000 });
    };
    await page.goto(`${BASE}/settings/costs`, { waitUntil: "domcontentloaded" });
    assert((await page.inputValue(field)) === "3", `default ${await page.inputValue(field)}`);
    assert(await visible(page, field), "the months field is not visible");
    const help = await page.locator("[data-cost-retention-help]").innerText();
    assert(/^This month included, 2 to 120, default 3\. Older months are deleted\.$/.test(help), `help ${help}`);
    assert((await kept()) === `Kept now: ${months(3)}.`, `kept ${await kept()}`);
    for (const refused of ["1", "121", "9999999999999999"]) {
      await save(refused);
      assert(/Keep 2 to 120 months\./.test(await page.locator("#settings-costs").innerText()), `${refused} months are not refused`);
      assert((await page.inputValue(field)) === "3", `a refused ${refused} was stored`);
    }
    await save("2");
    assert((await page.inputValue(field)) === "2" && (await kept()) === `Kept now: ${months(2)}.`, `two months ${await kept()}`);
    await save("3");
    assert((await page.inputValue(field)) === "3", "three months did not come back");
  });

  await run("the phone reaches the costs settings from the Cockpit sheet", async () => {
    const m = await mobilePage();
    await m.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await L.dismissUpdate(m);
    await m.click('.dc-tabbar [data-ctx-area="cockpit"]');
    const link = 'dc-ctx-sheet:not([hidden]) [data-settings-nav] a[href="/settings/costs"]';
    await m.waitForSelector(link, { state: "visible", timeout: 8000 });
    await Promise.all([m.waitForURL(/\/settings\/costs$/), m.click(link)]);
    await m.waitForSelector('[data-price-model="claude-opus-5-5"]', { state: "visible", timeout: 8000 });
    assert(await visible(m, '[data-price-model="claude-opus-5-5"] [data-price-web-search]'), "the last price of a row is not shown on a phone");
    const cut = await m.$$eval("[data-price-model] dd", (dds) => dds.filter((d) => d.scrollWidth > d.clientWidth).map((d) => d.textContent));
    assert(cut.length === 0, `prices overflow their cell: ${cut}`);
    const overflow = await m.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    assert(overflow <= 0, `the costs settings scroll sideways by ${overflow}px`);
  });
}

module.exports = { settingsChecks };
