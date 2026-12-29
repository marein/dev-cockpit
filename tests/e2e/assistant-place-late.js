const L = require("./lib");
const { assert, BASE, sleep } = L;

// Not a runner of its own: assistant-place.js runs this check on its assistant
// with a project open on Changes. The project's pull takes 3 seconds, longer
// than the aside waits invisible. The aside still shows after about 2 seconds,
// the project lands at the scroll it was left at once it stands, and the place
// in the store never gives way to the top. A reader who turned the wheel or
// typed in the aside meanwhile keeps the aside as they have it.
module.exports.lateChecks = async function lateChecks({ run, page, REPO, id, view, aside, scrollTo, frames, stored }) {
  await run("a project pull slower than the wait shows the aside in time and lands at its scroll once it stands, unless the reader took the aside", async () => {
    await page.click(`[data-assistant-project="${REPO}"] [data-assistant-project-changes]`);
    await page.waitForSelector("#assistant-projects [data-assistant-project-changes-section]", { state: "visible", timeout: 10000 });
    const opened = await aside(page);
    assert(opened.max > 40, `the project does not scroll at this height: ${JSON.stringify(opened)}`);
    const top = await scrollTo(page, Math.round(opened.max / 2));
    await page.route(view, async (route) => {
      await sleep(3000);
      await route.continue().catch(() => {});
    });
    const late = async (take) => {
      await page.goto(`${BASE}/assistants/${id}`, { waitUntil: "domcontentloaded" });
      await L.dismissUpdate(page);
      await page.waitForFunction(() => (window.__frames || []).some((f) => f.shown), null, { timeout: 8000 });
      const all = await frames(page);
      const first = all.find((f) => f.shown);
      assert(first.t - all[0].t <= 2500 && !first.view, `the aside showed after ${first.t - all[0].t}ms on ${first.view || "the cards"}`);
      await page.waitForFunction(() => !document.querySelector(".dc-aside-landing"), null, { timeout: 3000 });
      await take?.();
      const early = await stored(page, id);
      await page.waitForFunction((want) => window.__frames.some((f) => f.view === want), `${REPO}/changes`, { timeout: 15000 });
      await sleep(600);
      return { early, back: await aside(page), kept: await stored(page, id) };
    };
    try {
      const plain = await late();
      assert(plain.early.scroll === top && plain.early.project?.name === REPO, `the wait wrote over the place: ${JSON.stringify(plain.early)}`);
      assert(plain.back.view === `${REPO}/changes` && Math.abs(plain.back.top - top) <= 2 && Math.abs(plain.kept.scroll - top) <= 2, `the late project landed at ${plain.back.top}, left at ${top}, the store holds ${plain.kept.scroll}`);
      const takes = {
        wheel: async () => {
          await page.hover("#assistant-projects");
          await page.mouse.wheel(0, 30);
        },
        key: async () => {
          await page.focus("#assistant-projects button");
          await page.keyboard.press("Shift");
        },
      };
      for (const [how, take] of Object.entries(takes)) {
        await page.evaluate(({ key, top }) => localStorage.setItem(key, JSON.stringify({ ...JSON.parse(localStorage.getItem(key)), scroll: top })), { key: `dc-assistant-aside:${id}`, top });
        const { back } = await late(take);
        assert(back.view === `${REPO}/changes` && back.top === 0, `after the reader's ${how} the project moved the aside to ${back.top}`);
      }
      return `landed at ${top} after the wait`;
    } finally {
      await page.unroute(view);
      await page.click("#assistant-projects [data-assistant-project-back]").catch(() => {});
      await page.waitForSelector(`#assistant-projects [data-assistant-project="${REPO}"]`, { state: "visible", timeout: 5000 }).catch(() => {});
    }
  });
};
