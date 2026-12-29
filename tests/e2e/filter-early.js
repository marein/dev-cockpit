const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-search.js, projects.js and song-player.js
// run this on their own filter. typedEarly types into a filter that remembers
// its words while the module that runs it is still on its way: once it is there
// the typed words stand, not the remembered ones, they filter the list, and a
// reload brings them back. row is a row of the list, open the control that
// shows the field where it is hidden at first.
async function typedEarly({ ctx, bag, path, tag, module, key, field, row, open = "" }) {
  const words = "nothing reads like this";
  const page = await ctx.newPage();
  L.wirePage(page, bag);
  let release;
  const held = new Promise((done) => { release = done; });
  const loaded = async () => {
    await page.waitForFunction((name) => !!customElements.get(name), tag, { timeout: 15000 });
    await sleep(500);
  };
  const read = () => page.evaluate(({ key, field, row }) => ({
    words: document.querySelector(field).value,
    kept: localStorage.getItem(key),
    rows: [...document.querySelectorAll(row)].filter((n) => n.getClientRects().length).length,
  }), { key, field, row });
  try {
    await page.route(new RegExp(`/js/components/${module}\\.[0-9a-f]+\\.js$`), async (route) => {
      await held;
      await route.continue().catch(() => {});
    });
    await page.goto(BASE + path, { waitUntil: "domcontentloaded" });
    await page.evaluate((key) => localStorage.setItem(key, "words from before"), key);
    if (open) await page.click(open);
    await page.click(field, { timeout: 8000 });
    await page.keyboard.type(words);
    assert(!(await page.evaluate((name) => !!customElements.get(name), tag)), `${module}.js was there before the words, the check says nothing`);
    release();
    await loaded();
    const early = await read();
    assert(early.words === words && early.kept === words && early.rows === 0, `the words typed before the module came read ${JSON.stringify(early)}`);
    await page.reload({ waitUntil: "domcontentloaded" });
    await loaded();
    const again = await read();
    assert(again.words === words && again.rows === 0, `after a reload the filter reads ${JSON.stringify(again)}`);
  } finally {
    release();
    await page.evaluate((key) => localStorage.removeItem(key), key).catch(() => {});
    await page.close();
  }
}

module.exports = { typedEarly };
