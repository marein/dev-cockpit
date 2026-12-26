const fs = require("fs");
const { BASE, sleep } = require("./lib");

// Saves the pictures of cockpit.js in SHOTS_DIR: the phone's tab bar and the
// open Cockpit sheet, each alone and side by side. Runs nowhere on its own.

const SHEET = "dc-ctx-sheet:not([hidden])";

module.exports = async ({ mp, run, fire, openCockpit, closeSheet }) => {
  await run("screenshots: the tab bar and the open sheet", async () => {
    await fire(mp, "notifications", { targets: ["a", "b", "c"], terminals: [], assistants: [] });
    await mp.emulateMedia({ colorScheme: "dark" });
    await mp.goto(`${BASE}/projects`, { waitUntil: "domcontentloaded" });
    await sleep(800);
    await fire(mp, "notifications", { targets: ["a", "b", "c"], terminals: [], assistants: [] });
    await sleep(300);
    const bar = await mp.screenshot();
    await openCockpit(mp);
    await mp.waitForSelector(`${SHEET} [data-cockpit-section=news] a[data-notify-id]`, { timeout: 8000 });
    await sleep(500);
    const sheet = await mp.screenshot();
    await closeSheet(mp);
    const img = (buf) => `<img src="data:image/png;base64,${buf.toString("base64")}" style="width:390px;border-radius:24px;border:1px solid #334">`;
    const shot = await mp.context().newPage();
    await shot.setViewportSize({ width: 880, height: 900 });
    await shot.setContent(`<body style="margin:0;background:#0b0f17;display:flex;gap:40px;padding:20px 30px;font:14px sans-serif;color:#aab">
      <div><div style="text-align:center;margin-bottom:8px">Tab bar</div>${img(bar)}</div>
      <div><div style="text-align:center;margin-bottom:8px">Cockpit tapped</div>${img(sheet)}</div></body>`);
    await shot.screenshot({ path: `${process.env.SHOTS_DIR}/control-center.png`, fullPage: true });
    await shot.close();
    fs.writeFileSync(`${process.env.SHOTS_DIR}/cockpit-tabbar.png`, bar);
    fs.writeFileSync(`${process.env.SHOTS_DIR}/cockpit-sheet.png`, sheet);
    await mp.emulateMedia({ colorScheme: null });
  });
};
