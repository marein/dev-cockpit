const { assert, sleep } = require("./lib");

// Not a runner of its own: what Playwright's routes and polls leave open.

const NOTHING = "**/nothing-asks-for-this";
const keepers = new WeakMap();

// steady guards every page of a browser. When the last route of a page goes,
// Playwright can forget a request that is on its way. It never gets an answer,
// and what waits for it in the page waits for good. So a page whose routes go
// keeps one that catches nothing, until it loads anew.
function steady(browser) {
  const newContext = browser.newContext.bind(browser);
  browser.newContext = async (...options) => {
    const context = await newContext(...options);
    const unroute = context.unroute.bind(context);
    context.unroute = async (...args) => {
      await Promise.all(context.pages().map((page) => keepers.get(page)()));
      await unroute(...args);
    };
    context.on("page", keepRouting);
    return context;
  };
  return browser;
}

function keepRouting(page) {
  const route = page.route.bind(page);
  const unroute = page.unroute.bind(page);
  const pass = (one) => one.continue().catch(() => {});
  let kept = false;
  const keep = async () => {
    if (kept || page.isClosed()) return;
    kept = true;
    await route(NOTHING, pass);
  };
  keepers.set(page, keep);
  page.unroute = async (...args) => {
    await keep();
    await unroute(...args);
  };
  for (const name of ["goto", "reload"]) {
    const load = page[name].bind(page);
    page[name] = async (...args) => {
      const [address, hash] = String(args[0]).split("#");
      const stays = name === "goto" && hash !== undefined && page.url().split("#")[0] === address;
      if (kept && !stays) {
        kept = false;
        await unroute(NOTHING, pass);
      }
      return load(...args);
    };
  }
}

// routeLive comes back once a route caught a request of the page. Playwright
// answers page.route a few milliseconds before the requests of the page that
// already stands run through it. A key, a click by coordinates or a touch
// right after it can send its request past the route. page.click, page.fill
// and page.evaluate ask the page first and page.goto makes a new one, so
// before those page.route alone is enough.
async function routeLive(page, url, handler) {
  await page.route(url, handler);
  const probe = "**/health?route-live";
  let caught = false;
  const answer = (route) => {
    caught = true;
    return route.fulfill({ status: 204 });
  };
  await page.route(probe, answer);
  for (const end = Date.now() + 10000; !caught;) {
    assert(Date.now() < end, "the route never caught a request of the page");
    await page.evaluate(() => fetch("/health?route-live").then(() => {}, () => {}));
  }
  await page.unroute(probe, answer);
}

// answered asks the page until the answer holds and returns it. waitForFunction
// does not await an async function while it polls, the first call passes.
async function answered(page, ask, arg, timeout = 8000) {
  for (const end = Date.now() + timeout; ; await sleep(200)) {
    const got = await page.evaluate(ask, arg);
    if (got) return got;
    assert(Date.now() < end, `the page gave no answer that holds within ${timeout} ms`);
  }
}

module.exports = { steady, routeLive, answered };
