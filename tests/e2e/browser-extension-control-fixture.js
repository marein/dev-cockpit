const crypto = require("crypto");
const dns = require("dns");
const fs = require("fs");
const http = require("http");
const os = require("os");
const path = require("path");
const tls = require("tls");
const { execFileSync } = require("child_process");
const L = require("./lib");
const X = require("./browser-extension-fixture");
const { assert, BASE, sleep } = L;

// What browser-extension-control.js and browser-extension-control-act.js
// share: the commands an assistant posts over the local API socket
// (APISOCK, default /apisock/s), the panel's Control box, the control
// token of Settings › Browser and the setup, and the browser's trust in the
// instance's certificate.

const { ORIGIN } = X;
const APISOCK = process.env.APISOCK || "/apisock/s";
const DIALOG = ".swal2-popup:not(.swal2-toast)";
const NOT_ON = "No browser has Control on. Ask the user to switch it on in the extension's panel.";
const AT_COCKPIT = "The address leads to the cockpit, the extension does not open it.";
const atCockpit = (tab) => `Tab ${tab} shows the cockpit, the extension does not act there.`;
const silent = (tab) => `The server of tab ${tab} did not tell whether it is the cockpit, the extension does not act there.`;
const noTab = (browser, tab) => `The browser ${browser} has no tab ${tab} that extension-tab-open opened for you, or it was closed.`;

// As `cockpit extension-tab-*` posts, over the local socket.
function asAssistant(id, where, body) {
  return new Promise((resolve, reject) => {
    const data = new URLSearchParams(body).toString();
    const req = http.request({ socketPath: APISOCK, path: where, method: "POST", headers: { "X-Dev-Cockpit-Assistant": id, "Content-Type": "application/x-www-form-urlencoded", "Content-Length": Buffer.byteLength(data), Accept: "application/json" } }, (res) => {
      let raw = "";
      res.on("data", (c) => { raw += c; });
      res.on("end", () => {
        let json = {};
        try { json = JSON.parse(raw); } catch {}
        resolve({ status: res.statusCode, json, raw });
      });
    });
    req.on("error", reject);
    req.end(data);
  });
}

const open = (id, url) => asAssistant(id, "/assistants/extension-tabs/open", { url });
const readTab = (id, tab) => asAssistant(id, "/assistants/extension-tabs/read", { tab: String(tab) });

function done(res) {
  if (res.status !== 200 || typeof res.json.text !== "string") throw new Error(`the command answered ${res.status}: ${res.raw}`);
  return res.json.text;
}

function failed(res, sentence) {
  assert(res.status >= 400 && res.json.error === sentence, `want ${JSON.stringify(sentence)}, got ${res.status} ${res.raw}`);
}

const openedTab = (text) => Number((text.match(/^Opened tab (\d+) at /) || [])[1] || 0);

const tabsOf = (ext) => ext.worker.evaluate(async () => Promise.all((await chrome.tabs.query({})).map(async (t) => {
  const group = t.groupId >= 0 ? await chrome.tabGroups.get(t.groupId).catch(() => null) : null;
  return { id: t.id, url: t.url || t.pendingUrl || "", active: t.active, group: group ? `${group.title} ${group.color}` : "" };
})));
const tabOf = async (ext, id) => (await tabsOf(ext)).find((one) => one.id === id) || null;

const controlBox = (panel) => panel.eval(() => {
  const box = document.querySelector("[data-control]");
  const r = box.getBoundingClientRect();
  const st = getComputedStyle(box);
  const button = document.querySelector("[data-control-switch]");
  const alert = document.querySelector("[data-alert]");
  const alertShown = getComputedStyle(alert).display !== "none" && alert.getBoundingClientRect().height > 0;
  return { shown: st.display !== "none" && st.visibility !== "hidden" && r.height > 0, on: box.classList.contains("on"), pressed: button.getAttribute("aria-pressed"), label: button.textContent, disabled: button.disabled, text: document.querySelector("[data-control-text]").textContent, alert: alertShown ? alert.textContent : "", border: st.borderTopColor };
});

async function switchControl(panel, on) {
  await panel.click("[data-control-switch]");
  return X.until(() => controlBox(panel), (c) => c.on === on && c.pressed === String(on) && !c.disabled, `Control never went ${on ? "on" : "off"}`, 15000);
}

async function makeControlToken(page, name, days) {
  await page.goto(`${BASE}/settings/browser`, { waitUntil: "domcontentloaded" });
  await L.dismissUpdate(page);
  await page.waitForFunction(() => customElements.get("dc-browser-extension-tokens"));
  await page.click("[data-browser-extension-control-token-new]");
  await page.waitForSelector(`${DIALOG} .swal2-input`, { state: "visible" });
  const asked = await page.evaluate(() => ({ title: document.querySelector(".swal2-popup .dc-ask-title")?.textContent || "", days: [...document.querySelectorAll("#dc-control-token-days option")].map((o) => o.textContent), chosen: document.getElementById("dc-control-token-days")?.value }));
  await page.fill(`${DIALOG} .swal2-input`, name);
  if (days) await page.selectOption("#dc-control-token-days", days);
  await page.focus(`${DIALOG} .swal2-input`);
  await page.keyboard.press("Enter");
  await page.waitForSelector(`${DIALOG} .dc-ask-code pre`, { state: "visible", timeout: 10000 });
  const token = await page.textContent(`${DIALOG} .dc-ask-code pre`);
  const said = await page.textContent(`${DIALOG} .dc-prompt-text`);
  await page.click(`${DIALOG} .swal2-confirm`);
  await page.waitForSelector(".swal2-container", { state: "detached", timeout: 5000 });
  return { token, said, asked };
}

async function setUpControl(ext, send, control, address = ORIGIN) {
  const page = await X.setupPage(ext);
  await page.fill("[data-address]", address);
  await page.fill("[data-token]", send);
  await page.fill("[data-control]", control);
  await sleep(250);
  await page.click("[data-save]");
  const said = await X.until(() => page.textContent("[data-result]"), (t) => t && t !== "Checking…" && !t.startsWith("Allow the extension to reach"), "the setup never answered", 12000);
  return { page, said, error: await page.evaluate(() => document.querySelector("[data-result]").classList.contains("error")) };
}

// The cockpit under the address its host name resolves to, which the browser
// takes for another origin.
async function otherAddress() {
  const url = new URL(ORIGIN);
  const { address } = await dns.promises.lookup(url.hostname, { family: 4 });
  if (address === url.hostname) throw new Error("BASE_URL needs a host name, the cockpit is opened under its address too");
  url.hostname = address;
  return url.origin;
}

function keyOf(origin) {
  const url = new URL(origin);
  return new Promise((resolve, reject) => {
    const socket = tls.connect({ host: url.hostname, port: Number(url.port || 443), servername: url.hostname, rejectUnauthorized: false }, () => {
      const der = socket.getPeerX509Certificate().publicKey.export({ type: "spki", format: "der" });
      socket.end();
      resolve(crypto.createHash("sha256").update(der).digest("base64"));
    });
    socket.on("error", reject);
  });
}

// launchWith's options for a browser that trusts the instance's certificate
// by its key alone, under every address, as a browser whose user trusted it,
// and no other certificate. Chromium takes it from its start on, for the
// extension's worker and every tab: Playwright's ignoreHTTPSErrors acts in a
// tab only once it attached there, and a tab the extension opens can load
// before.
async function trusted() {
  return ORIGIN.startsWith("https:") ? { trustAll: false, args: [`--ignore-certificate-errors-spki-list=${await keyOf(ORIGIN)}`] } : {};
}

function selfSigned() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "dc-ctl-cert-"));
  try {
    const key = path.join(dir, "key.pem");
    const cert = path.join(dir, "cert.pem");
    execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", key, "-out", cert, "-days", "2", "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost"], { stdio: "ignore" });
    return { key: fs.readFileSync(key), cert: fs.readFileSync(cert) };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

module.exports = { APISOCK, DIALOG, NOT_ON, AT_COCKPIT, atCockpit, silent, noTab, asAssistant, open, readTab, done, failed, openedTab, tabsOf, tabOf, controlBox, switchControl, makeControlToken, setUpControl, otherAddress, trusted, selfSigned };
