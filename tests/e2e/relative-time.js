const L = require("./lib");
const { assert, BASE } = L;

// Relative stamps (dc-time with the relative attribute) moving on while the
// page stays open, under Playwright's fake clock, so no check waits a
// minute. The stamps stand on /docs, cleared of any stamp of its own: one
// clock for all of them and none for absolute stamps, a tick writing only
// the stamps whose words changed, just now becoming 1m ago and on to hours,
// the title with the exact time and an absolute stamp never touched, nothing
// ticking while the page is hidden and the right words at once when it
// shows again, a removed stamp left alone and the clock gone with the last
// stamp. Any instance.

const TICK = 15000;
const START = new Date("2026-03-02T09:00:00Z");

L.runFeature("RELATIVE-TIME", async ({ page, run }) => {
  await page.clock.install({ time: START });
  await page.goto(`${BASE}/docs`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.clock.pauseAt(new Date(START.getTime() + 60000));
  await page.evaluate(async () => {
    await import(JSON.parse(document.querySelector('script[type="importmap"]').textContent).imports["dc-time"]);
    for (const old of document.querySelectorAll("dc-time")) old.remove();
    const live = new Set();
    const set = window.setInterval;
    const clear = window.clearInterval;
    window.setInterval = (fn, ms, ...rest) => {
      const id = set(fn, ms, ...rest);
      live.add(id);
      return id;
    };
    window.clearInterval = (id) => {
      live.delete(id);
      clear(id);
    };
    const box = document.createElement("div");
    box.id = "rt-box";
    document.body.append(box);
    let writes = 0;
    new MutationObserver((records) => { writes += records.length; })
      .observe(box, { childList: true, characterData: true, subtree: true });
    window.rt = {
      live: () => live.size,
      writes: () => { const n = writes; writes = 0; return n; },
      add: (count, at, relative = true) => {
        const made = [];
        for (let i = 0; i < count; i += 1) {
          const time = document.createElement("dc-time");
          time.setAttribute("datetime", at);
          if (relative) time.setAttribute("relative", "");
          made.push(time);
        }
        box.append(...made);
        return made;
      },
      words: () => [...new Set([...box.querySelectorAll("dc-time[relative]")].map((t) => t.textContent))],
      hide: (hidden) => {
        Object.defineProperty(document, "visibilityState", { configurable: true, get: () => (hidden ? "hidden" : "visible") });
        document.dispatchEvent(new Event("visibilitychange"));
      },
    };
  });
  const rt = (body, arg) => page.evaluate(body, arg);

  await run("absolute stamps start no clock and every relative stamp shares one", async () => {
    const absolute = await rt(() => { window.rt.add(50, new Date().toISOString(), false); return window.rt.live(); });
    assert(absolute === 0, `absolute stamps started ${absolute} clocks`);
    const shared = await rt(() => { window.rt.add(500, new Date().toISOString()); return window.rt.live(); });
    assert(shared === 1, `500 relative stamps run ${shared} clocks`);
    const words = await rt(() => window.rt.words());
    assert(JSON.stringify(words) === '["just now"]', `fresh stamps read ${JSON.stringify(words)}`);
    return "one clock for 500 stamps";
  });

  await run("a tick writes only the stamps whose words changed and moves just now on to minutes and hours", async () => {
    await rt(() => window.rt.writes());
    await page.clock.runFor(TICK);
    const quiet = await rt(() => ({ writes: window.rt.writes(), words: window.rt.words() }));
    assert(quiet.writes === 0 && JSON.stringify(quiet.words) === '["just now"]', `a tick without a change wrote ${JSON.stringify(quiet)}`);
    await page.clock.runFor(3 * TICK);
    const minute = await rt(() => ({ writes: window.rt.writes(), words: window.rt.words() }));
    assert(JSON.stringify(minute.words) === '["1m ago"]', `a minute later the stamps read ${JSON.stringify(minute.words)}`);
    assert(minute.writes === 500, `the minute's ticks made ${minute.writes} writes for 500 stamps`);
    await page.clock.runFor(4 * TICK);
    assert(JSON.stringify(await rt(() => window.rt.words())) === '["2m ago"]', "the minutes do not move on");
    await page.clock.fastForward(2 * 3600 * 1000);
    const hours = await rt(() => window.rt.words());
    assert(JSON.stringify(hours) === '["2h ago"]', `two hours later the stamps read ${JSON.stringify(hours)}`);
    return "just now, 1m, 2m, 2h";
  });

  await run("the title keeps the exact time and an absolute stamp keeps its words", async () => {
    const seen = await rt(() => {
      const relative = document.querySelector("#rt-box dc-time[relative]");
      const absolute = document.querySelector("#rt-box dc-time:not([relative])");
      const format = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
      const want = format.format(new Date(relative.getAttribute("datetime")));
      return { title: relative.title, absolute: absolute.textContent, want, wantAbsolute: format.format(new Date(absolute.getAttribute("datetime"))) };
    });
    assert(seen.title === seen.want, `the title reads ${seen.title}, not ${seen.want}`);
    assert(seen.absolute === seen.wantAbsolute, `the absolute stamp reads ${seen.absolute}, not ${seen.wantAbsolute}`);
  });

  await run("nothing ticks while the page is hidden and it shows the right time at once when it shows again", async () => {
    const hidden = await rt(() => { window.rt.hide(true); return window.rt.live(); });
    assert(hidden === 0, `a hidden page keeps ${hidden} clocks`);
    await page.clock.fastForward(3 * 3600 * 1000);
    const asleep = await rt(() => window.rt.words());
    assert(JSON.stringify(asleep) === '["2h ago"]', `a hidden page painted ${JSON.stringify(asleep)}`);
    const back = await rt(() => { window.rt.hide(false); return { words: window.rt.words(), live: window.rt.live() }; });
    assert(JSON.stringify(back.words) === '["5h ago"]', `the page showing again reads ${JSON.stringify(back.words)} before any tick`);
    assert(back.live === 1, `the page showing again runs ${back.live} clocks`);
    return "2h hidden for 3h, 5h at once";
  });

  await run("a removed stamp is left alone and the clock goes with the last stamp", async () => {
    const left = await rt(() => {
      const gone = document.querySelector("#rt-box dc-time[relative]");
      gone.remove();
      window.rt.gone = gone;
      return gone.textContent;
    });
    await page.clock.fastForward(26 * 3600 * 1000);
    const after = await rt(() => ({ gone: window.rt.gone.textContent, words: window.rt.words() }));
    assert(after.gone === left, `a removed stamp moved from ${left} to ${after.gone}`);
    assert(JSON.stringify(after.words) === '["1d ago"]', `the stamps on the page read ${JSON.stringify(after.words)}`);
    const live = await rt(() => {
      for (const time of document.querySelectorAll("#rt-box dc-time")) time.remove();
      return window.rt.live();
    });
    assert(live === 0, `the page without stamps keeps ${live} clocks`);
    const again = await rt(() => { window.rt.add(1, new Date().toISOString()); return window.rt.live(); });
    assert(again === 1, `a new stamp after the last one went runs ${again} clocks`);
  });
});
