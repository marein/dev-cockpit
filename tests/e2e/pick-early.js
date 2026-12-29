const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: shells.js, coders.js and projects.js run this on
// their create form. pickedEarly opens the form's page with the modules of the
// form held back, picks an option of the select and lets the modules come:
// then hands the page over. sort is the stored order of the projects, the
// select stands in it afterwards.
async function pickedEarly({ page, path, modules, select, option, sort = "", then }) {
  const held = new RegExp(`/js/components/(${modules.join("|")})\\.[0-9a-f]+\\.js$`);
  const tags = modules.map((name) => `dc-${name}`);
  let release;
  const gate = new Promise((done) => { release = done; });
  await page.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
  await page.evaluate((sort) => (sort ? localStorage.setItem("dc-project-sort", sort) : localStorage.removeItem("dc-project-sort")), sort);
  await page.route(held, async (route) => {
    await gate;
    await route.continue().catch(() => {});
  });
  try {
    await page.goto(BASE + path, { waitUntil: "domcontentloaded" });
    const chosen = () => page.$eval(select, (el) => el.selectedOptions[0].textContent.trim());
    assert((await page.getAttribute(select, "autocomplete")) === "off", "a value the browser brings back on a way back reads as a pick");
    assert((await chosen()) !== option, `the form opened with ${option}, the check says nothing`);
    await page.selectOption(select, { label: option });
    assert(await page.evaluate((names) => names.every((name) => !customElements.get(name)), tags), "the form's modules were there before the pick, the check says nothing");
    release();
    assert((await L.waitUpgraded(page, tags)).length === 0, `not upgraded: ${tags}`);
    await sleep(300);
    const now = await chosen();
    assert(now === option, `${option} was picked, once the modules were there the form names ${now}`);
    return await then?.();
  } finally {
    release();
    await page.unroute(held);
    await page.evaluate(() => localStorage.removeItem("dc-project-sort"));
  }
}

module.exports = { pickedEarly };
