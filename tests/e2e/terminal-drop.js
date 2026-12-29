const L = require("./lib");
const { relay } = require("./relay");
const { assert, sleep } = L;

// What a lost connection leaves of a terminal, run by terminal.js in its
// project. The browser comes back to the address of the page load by itself, so
// what changed since then is easily lost. The shell is its own: another page
// open on it, like the runner's phone page, keeps it at the rows it has room
// for. That a phone does so whatever the other windows do is the last check.

module.exports = async function dropChecks({ engine, browser, page, run, project }) {
  const shellUrl = await L.createShell(page, project);
  await page.goto(`${L.BASE}/projects`, { waitUntil: "domcontentloaded" });
  const line = await relay();
  const ctx = await L.newDesktop(browser, engine);
  const p = await ctx.newPage();
  try {
    await ctx.addCookies((await page.context().cookies()).map((cookie) => ({ ...cookie, domain: "localhost" })));
    await p.addInitScript(() => {
      const add = EventSource.prototype.addEventListener;
      window.told = 0;
      EventSource.prototype.addEventListener = function (type, fn, ...rest) {
        return add.call(this, type, type === "terminal-size" ? (event) => { window.told += 1; fn(event); } : fn, ...rest);
      };
    });
    const load = async () => {
      await p.goto(line.origin + new URL(shellUrl).pathname, { waitUntil: "domcontentloaded" });
      await p.waitForSelector("#terminal .xterm-screen canvas", { timeout: 10000 });
      await p.waitForFunction(() => window.told > 0, null, { timeout: 10000 });
      await sleep(600);
    };
    const drawn = (on = p) => on.evaluate(() => ({ screen: Math.round(document.querySelector("#terminal .xterm-screen").getBoundingClientRect().height), box: document.querySelector("terminal-attach").clientHeight }));
    const full = async (when) => {
      const { screen, box } = await drawn();
      assert(box > 600 && screen > box * 0.9, `${when}: ${screen} of ${box} px`);
    };
    const comeBack = async () => {
      const told = await p.evaluate(() => window.told);
      line.restore();
      await p.waitForFunction((n) => window.told > n, told, { timeout: 15000 });
      await sleep(1500);
    };
    const type = async (text) => {
      await p.click("#terminal .xterm-screen");
      await p.keyboard.type(text);
      await p.keyboard.press("Enter");
    };
    const text = () => p.evaluate(() => document.querySelector(".attach-selection").textContent);

    await run("desktop: a terminal that lost its connection comes back at the size of its window, made high before or meanwhile", async () => {
      await p.setViewportSize({ width: 1360, height: 500 });
      await load();
      await p.setViewportSize({ width: 1360, height: 900 });
      await p.waitForFunction(() => document.querySelector("#terminal .xterm-screen").getBoundingClientRect().height > 600, null, { timeout: 8000 });
      await sleep(1200);
      await p.evaluate(() => {
        const screen = document.querySelector("#terminal .xterm-screen");
        window.lowest = Infinity;
        const look = () => {
          window.lowest = Math.min(window.lowest, Math.round(screen.getBoundingClientRect().height));
          requestAnimationFrame(look);
        };
        look();
      });
      line.drop();
      await sleep(300);
      await comeBack();
      await full("made high before the drop");
      const { box } = await drawn();
      const lowest = await p.evaluate(() => window.lowest);
      assert(lowest > box * 0.9, `the terminal fell to ${lowest} of ${box} px on its way back`);
      await p.setViewportSize({ width: 1360, height: 500 });
      await load();
      line.drop();
      await sleep(300);
      await p.setViewportSize({ width: 1360, height: 900 });
      await sleep(400);
      await comeBack();
      await full("made high while the connection was gone");
    });

    await run("desktop: a program still reads the colors picked since the page load once the connection is back", async () => {
      await p.setViewportSize({ width: 1360, height: 900 });
      await load();
      let asked = 0;
      const background = async () => {
        asked += 1;
        await type(`clear; printf '\\e]11;?\\a'; read -rs -t 3 -d $'\\a' x; echo "BG${asked}\${x#*rgb}"`);
        const answer = new RegExp(`BG${asked}:\\S+`);
        for (const end = Date.now() + 8000; Date.now() < end; await sleep(150)) {
          const found = (await text()).match(answer);
          if (found) return found[0].slice(`BG${asked}`.length);
        }
        throw new Error(`no program was told a background: ${(await text()).slice(-200)}`);
      };
      const before = await background();
      const posted = p.waitForResponse((res) => res.url().endsWith("/terminal-theme"), { timeout: 8000 });
      await p.evaluate(() => {
        localStorage.setItem("dc-terminal-theme", "solarized-light");
        document.dispatchEvent(new CustomEvent("terminal-setting-change", { detail: { setting: "theme", value: "solarized-light" } }));
      });
      await posted;
      const picked = await background();
      assert(picked !== before, `the pick changed no background: ${picked}`);
      line.drop();
      await sleep(300);
      await comeBack();
      const after = await background();
      assert(after === picked, `picked ${picked}, told ${after} after the drop`);
    });

    await run("a phone beside a desktop stands at its own rows again whenever another window made the terminal higher", async () => {
      const mobile = await L.newMobile(browser);
      const phone = await mobile.newPage();
      try {
        await mobile.addCookies(await page.context().cookies());
        await p.setViewportSize({ width: 1360, height: 860 });
        await load();
        await phone.goto(`${L.BASE}${new URL(shellUrl).pathname}`, { waitUntil: "domcontentloaded" });
        await phone.waitForSelector("#terminal .xterm-screen canvas", { timeout: 10000 });
        await phone.evaluate(() => {
          window.highest = 0;
          const look = () => {
            window.highest = Math.max(window.highest, document.querySelector("#terminal .xterm-screen").getBoundingClientRect().height);
            requestAnimationFrame(look);
          };
          look();
        });
        const fits = async (when) => {
          let now;
          const right = async () => {
            now = await drawn(phone);
            return now.screen <= now.box && now.screen > now.box * 0.9;
          };
          for (const end = Date.now() + 6000; Date.now() < end && !(await right()); await sleep(100));
          await sleep(1000);
          assert(await right(), `${when} the phone's terminal stands ${now.screen} px high in ${now.box}`);
        };
        const raised = async (when, by) => {
          await phone.evaluate(() => { window.highest = 0; });
          await by();
          await phone.waitForFunction(() => window.highest > document.querySelector("terminal-attach").clientHeight, null, { timeout: 10000 });
          await fits(when);
        };
        await fits("at first");
        // The phone asked for these rows once before from here on.
        for (const height of [880, 860]) await raised(`beside a window of ${height} px`, () => p.setViewportSize({ width: 1360, height }));
        await raised("after only the desktop lost its connection", async () => {
          line.drop();
          await sleep(300);
          line.restore();
        });
        await raised("beside one more desktop", async () => {
          const more = await ctx.newPage();
          await more.goto(line.origin + new URL(shellUrl).pathname, { waitUntil: "domcontentloaded" });
          await more.waitForSelector("#terminal .xterm-screen canvas", { timeout: 10000 });
          await sleep(1500);
          await more.close();
        });
        // The desktop's next size comes in while the phone's is under way, so
        // the phone never hears that the terminal had the one it asked for.
        let grown = null;
        await phone.route(/\/resize$/, async (route) => {
          if (!grown) {
            grown = p.setViewportSize({ width: 1360, height: 900 });
            await sleep(50);
          }
          await route.continue();
        });
        await raised("after the desktop's window grew twice", () => p.setViewportSize({ width: 1360, height: 880 }));
        assert(grown, "the phone never asked, the check says nothing");
        await grown;
      } finally {
        await mobile.close();
      }
    });
  } finally {
    await ctx.close();
    line.close();
    await L.deleteShell(page, shellUrl).catch(() => {});
  }
};
