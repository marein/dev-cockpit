const crypto = require("crypto");
const { assert, sleep, BASE } = require("./lib");

// The global triggers' own area on the cost page, the last checks of costs.js
// on its instance and its books.

// globalTrigger posts one form of the global triggers' page.
async function globalTrigger(page, fields) {
  const token = await page.evaluate(() => document.querySelector('meta[name="csrf-token"]').content);
  const res = await page.request.post(`${BASE}/triggers`, { form: { csrf_token: token, ...fields }, headers: { Accept: "application/json" } });
  assert(res.ok(), `the trigger form answered ${res.status()}`);
  return (await res.json()).id;
}

async function triggerChecks({ page, run, mobilePage, helpers }) {
  const { tag, twoDaysAgo, HOST_STATE_DIR, call, writeTranscript, openCosts, legendValue, legendLabels, tipShown, waitFor } = helpers;
  const NIGHTLY = `cost nightly ${tag}`;
  const WEEKLY = `cost weekly ${tag}`;
  const triggers = [];

  await run("the global triggers are an area of their own beside the projects and the assistants, one line each, desktop and phone, light and dark", async () => {
    await openCosts(page);
    const total = (chart) => page.$$eval(`[data-cost-chart="${chart}"] .dc-cost-seg:not([data-cost-other])`, (segs) => segs.reduce((sum, s) => sum + parseFloat(s.dataset.v), 0));
    const before = await total("area");
    const projects = await total("project");
    const nightly = await globalTrigger(page, { form: "new", name: NIGHTLY, event: "cron", spec: "0 3 1 1 *", task: "MAGIC", coder: "claude", model: "cli" });
    const weekly = await globalTrigger(page, { form: "new", name: WEEKLY, event: "cron", spec: "0 3 1 1 *", task: "MAGIC", coder: "claude", model: "cli" });
    triggers.push(nightly, weekly);
    for (const [id, usds] of [[nightly, [2, 1]], [weekly, [0.5]]]) {
      const session = crypto.randomUUID();
      const cwd = `${HOST_STATE_DIR}/assistant/triggers/${id}/workspace`;
      writeTranscript(session, cwd, "cost reaction", usds.map((usd) => call(session, cwd, "claude-sonnet-5-5", usd, twoDaysAgo)).join(""));
    }
    await waitFor(async () => (await legendValue(page, "Global triggers", "area")) === "$3.50", "the area on the open page");
    const after = await total("area");
    assert(Math.abs(after - before - 3.5) < 0.001 && Math.abs((await total("model")) - after) < 0.001, `the total went from ${before} to ${after}`);
    assert(Math.abs((await total("project")) - projects) < 0.001 && (await legendLabels(page, "project")).every((l) => l !== "Global triggers" && l !== "Assistants"), "a trigger or an assistant stands among the projects");
    assert(Math.abs((await total("project")) + (await total("assistant")) + (await total("trigger")) - after) < 0.001, "the three areas do not add up");
    assert((await legendLabels(page, "area")).sort().join() === "Assistants,Global triggers,Projects", `the areas ${await legendLabels(page, "area")}`);
    assert((await legendValue(page, "Assistants", "area")) === "$2.75", `the assistants hold ${await legendValue(page, "Assistants", "area")}`);
    assert((await legendValue(page, NIGHTLY, "trigger")) === "$3.00" && (await legendValue(page, WEEKLY, "trigger")) === "$0.50", "the triggers' own chart");
    assert((await legendLabels(page, "trigger")).length === 2 && !(await legendLabels(page, "assistant")).includes(NIGHTLY), "a trigger stands among the assistants");

    const phone = await mobilePage();
    for (const p of [page, phone]) {
      for (const theme of ["light", "dark"]) {
        await p.emulateMedia({ colorScheme: theme });
        await openCosts(p);
        const colors = await p.$$eval('[data-cost-chart="area"] [data-cost-legend] .dc-cost-swatch', (els) => els.map((el) => getComputedStyle(el).backgroundColor));
        assert(new Set(colors).size === colors.length, `a color repeats in ${theme}`);
        for (const series of ["projects", "assistants", "triggers"]) {
          const key = p.locator(`[data-cost-chart="area"] [data-cost-legend] [data-series="${series}"]`);
          const shown = () => p.$$eval('[data-cost-chart="area"] .dc-cost-seg', (segs) => [...new Set(segs.filter((s) => getComputedStyle(s).display !== "none").map((s) => s.dataset.series))].join());
          const press = () => (p === phone ? key.tap() : key.click());
          await press();
          assert((await shown()) === series, `${series} alone shows ${await shown()}`);
          await press();
          assert((await shown()).split(",").length > 1, `a second press on ${series} did not show all`);
        }
      }
      await p.emulateMedia({ colorScheme: null });
    }
    await phone.locator('[data-cost-chart="area"] [data-cost-col]').nth(27).tap();
    const tip = await waitFor(() => tipShown(phone), "the tooltip of the tapped bar", 4000);
    assert(/\$3\.50\s*Global triggers/.test(tip) && /\$2\.75\s*Assistants/.test(tip), `the tooltip ${tip}`);
    assert(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the phone scrolls sideways");
  });

  await run("a renamed global trigger shows its new name, a deleted one keeps its line and its last name", async () => {
    await openCosts(page);
    await globalTrigger(page, { form: "edit", id: triggers[0], name: `${NIGHTLY} new` });
    await waitFor(async () => (await legendValue(page, `${NIGHTLY} new`, "trigger")) === "$3.00", "the new name on the open page", 15000);
    await globalTrigger(page, { form: "remove", id: triggers[0] });
    await sleep(12000);
    await openCosts(page);
    assert((await legendValue(page, `${NIGHTLY} new`, "trigger")) === "$3.00" && (await legendValue(page, "Global triggers", "area")) === "$3.50", "the deleted trigger lost its line");
    assert((await legendValue(page, "Assistants", "area")) === "$2.75", "the deleted trigger went to the assistants");
  });

  for (const id of triggers.slice(1)) await globalTrigger(page, { form: "remove", id }).catch(() => {});
}

module.exports = { triggerChecks };
