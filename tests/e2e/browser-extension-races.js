const X = require("./browser-extension-fixture");

// What browser-extension-panel.js, browser-extension-version.js and
// browser-extension-control.js share to bring up by hand what a busy host
// does by chance: a press that ends only after the panel drew itself anew,
// and a panel whose reads of the session storage answer late.

// A click into a panel gives its window the focus first, which a headless
// browser leaves out. The panel then checks its setup and draws.
async function pressOver(panel, selector, meanwhile = () => {}) {
  const { x, y } = await panel.center(selector);
  await panel.mouse("mouseMoved", x, y);
  await panel.mouse("mousePressed", x, y);
  await panel.eval(() => { window.dispatchEvent(new Event("focus")); });
  await meanwhile();
  await new Promise((resolve) => setTimeout(resolve, 200));
  await panel.mouse("mouseReleased", x, y);
}

const HOLD = `if (globalThis.chrome?.storage?.session) {
  const { session } = chrome.storage;
  const ask = session.get.bind(session);
  window.heldReads = "";
  session.get = async (keys) => {
    const got = await ask(keys);
    window.heldReads += JSON.stringify(keys);
    while (!window.letReads) await new Promise((resolve) => setTimeout(resolve, 20));
    return got;
  };
}`;

// Loads the panel again and runs meanwhile while its session reads wait with
// their answers in hand.
async function loadOver(panel, meanwhile) {
  await panel.send("Page.enable");
  const { identifier } = await panel.send("Page.addScriptToEvaluateOnNewDocument", { source: HOLD });
  await panel.send("Page.reload");
  await panel.send("Page.removeScriptToEvaluateOnNewDocument", { identifier });
  await panel.waitFor("window.heldReads?.includes('pick:') && window.heldReads.includes('control')", 8000, "that it reads its state");
  await meanwhile();
  await panel.eval(() => { window.letReads = true; });
  await new Promise((resolve) => setTimeout(resolve, 400));
}

// Loads the panel again, lets change move the tab's state under its first load,
// which starts a second one, and runs meanwhile while that one still reads.
async function loadTwice(panel, change, meanwhile) {
  await loadOver(panel, async () => {
    await change();
    await panel.eval(() => {
      const { session } = chrome.storage;
      const ask = session.get.bind(session);
      session.get = async (keys) => {
        const got = await ask(keys);
        window.readsAgain = true;
        while (!window.letAgain) await new Promise((resolve) => setTimeout(resolve, 20));
        return got;
      };
      window.letReads = true;
    });
    await panel.waitFor("window.readsAgain", 8000, "that it loads a second time");
    await meanwhile();
    await panel.eval(() => { window.letAgain = true; });
  });
}

const logged = (panel) => panel.eval(() => [...document.querySelectorAll("[data-console-list] .log-text")].map((el) => el.textContent));

const untilLogged = (panel, text) => X.until(() => logged(panel), (list) => list.includes(text), `the console never listed ${text}`);

module.exports = { pressOver, loadOver, loadTwice, logged, untilLogged };
