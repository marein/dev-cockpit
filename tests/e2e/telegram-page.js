const L = require("./lib");
const { BASE } = L;
const { until, fixCoder } = require("./slack-page");

// The page side of the Telegram runners, which runs nowhere on its own: the
// Telegram tab of Settings › Messengers, its status, saving the token,
// binding the owner through a link the tab makes, and what the fake
// Telegram holds of the bot's messages.

const TOKEN = process.env.FAKE_TELEGRAM_TOKEN || "123456789:AAHfake-e2e-token_0123456789abcdef";
const OWNER = 1001;
const ANNA = 1002;
const TAB = `${BASE}/settings/messengers/telegram`;

const control = (fake, what, body) => fetch(`${fake.base}/control/${what}`, { method: "POST", body: JSON.stringify(body || {}) }).then((r) => r.json());
const botIn = (fake, thread, chat = OWNER) => fake.snapshot().messages.filter((m) => m.from === "bot" && m.chat === chat && m.thread === thread);
const own = (fake, id, chat = OWNER) => fake.snapshot().messages.find((m) => m.chat === chat && m.id === id);
const topicsOf = (fake) => fake.snapshot().topics.filter((t) => t.chat === OWNER);
const calls = (fake, method) => fake.snapshot().calls.filter((c) => !method || c.method === method).length;

async function openTab(page) {
  await page.goto(TAB, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForSelector("dc-bot-steps [data-telegram-status]", { timeout: 15000 });
}

// status reads the tab: the connection, the state of each step of the setup
// (the Coder row is a setting another run may have changed), the steps that
// stand open (seen, not a class), the summaries, the badges and whether they
// stand in one column, the line over the token, the token's field, the owner
// and the binding link.
const status = (page) => page.evaluate(() => {
  const q = (s) => document.querySelector(s);
  const text = (s) => q(s)?.textContent.trim().replace(/\s+/g, " ") || "";
  const steps = {};
  const summary = {};
  const badges = {};
  const edges = new Set();
  const open = [];
  for (const step of document.querySelectorAll("[data-telegram-step]")) {
    const key = step.dataset.telegramStep;
    if (key !== "coder") steps[key] = step.dataset.telegramState;
    summary[key] = step.querySelector('[data-telegram-live="summary"]')?.textContent.trim() || "";
    const badge = step.querySelector("[data-telegram-badge]");
    badges[key] = badge?.textContent.trim() || "";
    if (badge) edges.add(Math.round(badge.getBoundingClientRect().right));
    const body = step.querySelector(".collapse");
    if (body && body.getBoundingClientRect().height > 0 && getComputedStyle(body).display !== "none") open.push(key);
  }
  return {
    state: q("[data-telegram-status]")?.dataset.telegramConnection || "",
    steps,
    open: open.join(" "),
    summary,
    badges,
    column: edges.size === 1,
    token: text('[data-telegram-live="token-status"]'),
    tokenError: text("#telegram-token-error"),
    botError: text('[data-telegram-live="bot-error"]'),
    owner: text("[data-telegram-owner] [data-telegram-person-name]"),
    link: q("[data-telegram-link]")?.getAttribute("href") || "",
    ownerError: text("[data-telegram-owner-error]"),
  };
});

async function unfold(page, key) {
  const fold = page.locator(`[data-telegram-step="${key}"] [data-telegram-step-fold]`);
  if ((await fold.getAttribute("aria-expanded")) !== "true") await fold.click();
  await page.waitForFunction((k) => {
    const body = document.querySelector(`[data-telegram-step="${k}"] .collapse`);
    return body && body.classList.contains("show") && !body.classList.contains("collapsing");
  }, key, { timeout: 5000 });
}

async function saveToken(page, token, wantURL = true) {
  await openTab(page);
  await unfold(page, "token");
  await page.fill("[data-telegram-token]", token);
  const answer = page.waitForResponse((r) => r.request().method() === "POST" && r.url().startsWith(TAB));
  await page.click('#settings-assistant-telegram button[type="submit"]:not([form])');
  const res = await answer;
  if (wantURL) await page.waitForFunction(() => document.body.innerText.includes("Token saved."), null, { timeout: 10000 });
  return res.status();
}

// bind makes a binding link in the tab and presses Start on it as user,
// Markus unless named. New assistants run on claude, so a message starts one
// without a question.
async function bind(page, fake, user = OWNER, name = "Markus") {
  await openTab(page);
  await unfold(page, "owner");
  await page.click("[data-telegram-make-link] button");
  await page.waitForFunction(() => document.body.innerText.includes("Link made."), null, { timeout: 10000 });
  const link = (await status(page)).link;
  await control(fake, "start", { user, link });
  await until("bound", async () => (await status(page)).owner === name, 15000);
  await fixCoder(page, TAB, "claude");
  return link;
}

module.exports = { TOKEN, OWNER, ANNA, TAB, control, botIn, own, topicsOf, calls, openTab, status, unfold, saveToken, bind };
