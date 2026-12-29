const L = require("./lib");
const { assert, sleep } = L;

// What late answers do to a split, run by split.js on its split of two
// shells: the server tells a size once its pane has settled, so the answer to
// an earlier size comes in under a later one. Held back by hand here, a busy
// host does it on its own. The terminals of a split also load one after the
// other, and the keyboard belongs to the remembered pane.

module.exports = async function splitLate({ page, run, ids, gid }) {
  const url = `${L.BASE}/splits/${gid}`;
  const stand = (p) => p.waitForFunction((want) => want.every((id) => document.querySelector(`terminal-attach[terminal-id="${id}"] .xterm-screen canvas`)), ids, { timeout: 20000 });

  await run("a pane keeps the size it asked for last while the answer to an earlier one comes in", async () => {
    await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
    const p = await page.context().newPage();
    let answer;
    const gate = new Promise((resolve) => { answer = resolve; });
    try {
      await p.addInitScript(() => {
        const add = EventSource.prototype.addEventListener;
        window.told = {};
        window.held = null;
        EventSource.prototype.addEventListener = function (type, fn, ...rest) {
          if (type !== "terminal-size") return add.call(this, type, fn, ...rest);
          const id = new URL(this.url).pathname.split("/")[2];
          return add.call(this, type, (event) => {
            window.told[id] = JSON.parse(event.data).rows;
            if (window.held) window.held.push(() => fn(event));
            else fn(event);
          }, ...rest);
        };
      });
      const drawn = () => p.$$eval(".attach-split-pane terminal-attach", (hosts) => hosts.map((host) => ({ box: host.clientHeight, screen: Math.round(host.querySelector(".xterm-screen").getBoundingClientRect().height) })));
      const full = (panes, when) => assert(panes.length === 2 && panes.every((one) => one.box > 400 && one.screen > one.box * 0.9), `${when}: ${panes.map((one) => `${one.screen} of ${one.box} px`).join(", ")}`);
      await p.setViewportSize({ width: 1360, height: 900 });
      await p.goto(url, { waitUntil: "domcontentloaded" });
      await stand(p);
      await sleep(1500);
      full(await drawn(), "the panes before");
      const rows = await p.evaluate(() => window.told);
      await p.evaluate(() => { window.held = []; });
      await p.setViewportSize({ width: 1360, height: 500 });
      await p.waitForFunction((were) => Object.keys(were).every((id) => window.told[id] < were[id]), rows, { timeout: 15000 });
      const asked = new Set();
      await p.route(/\/shells\/[^/]+\/resize$/, async (route) => {
        asked.add(route.request().url());
        await gate;
        await route.continue();
      });
      await p.setViewportSize({ width: 1360, height: 900 });
      for (const end = Date.now() + 8000; asked.size < 2; await sleep(50)) assert(Date.now() < end, `${asked.size} of 2 panes asked for their rows back`);
      await p.evaluate(() => {
        window.held.splice(0).forEach((tell) => tell());
        window.held = null;
      });
      await sleep(400);
      full(await drawn(), "the panes under the late answer");
      answer();
      await p.waitForFunction((were) => Object.keys(were).every((id) => window.told[id] === were[id]), rows, { timeout: 15000 });
      full(await drawn(), "the panes in the end");
      return `${Object.values(rows).join(" and ")} rows`;
    } finally {
      answer();
      await p.close();
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await stand(page);
    }
  });

  await run("the remembered pane has the keyboard on a plain open", async () => {
    await page.click(`terminal-attach[terminal-id="${ids[1]}"]`);
    await page.goto(url, { waitUntil: "domcontentloaded" });
    await stand(page);
    await page.waitForFunction((id) => document.activeElement?.closest("terminal-attach")?.getAttribute("terminal-id") === id, ids[1], { timeout: 5000 });
    assert((await page.getAttribute("terminal-attach[active]", "terminal-id")) === ids[1], "the remembered pane is not the active one");
  });
};
