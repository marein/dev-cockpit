import { api, el, EVERY_PAGE, everyPage, POPUP } from "./api.js";
import { call, CockpitError, cockpitOrigin, DOWNLOAD_PATH, dropSetup, fit, HANDSHAKE, NO_CONTROL, pattern, readSetup, saveSetup, setupSaved, VERSION } from "./cockpit.js";
import { BROWSER } from "./version.js";

// Every page is never dropped here: Chrome would drop the cockpit's address
// with it.

const form = document.querySelector("[data-setup-form]");
const address = document.querySelector("[data-address]");
const token = document.querySelector("[data-token]");
const tokenHint = document.querySelector("[data-token-hint]");
const control = document.querySelector("[data-control]");
const controlSaved = document.querySelector("[data-control-saved]");
const forgetControl = document.querySelector("[data-forget-control]");
const forget = document.querySelector("[data-forget]");
const every = document.querySelector("[data-every-page]");
const save = document.querySelector("[data-save]");
const result = document.querySelector("[data-result]");

let saved = null;
let round = 0;

function say(parts, error = false) {
  result.classList.toggle("error", error);
  result.replaceChildren(...[].concat(parts));
}

async function show(fresh) {
  saved = await readSetup().catch(() => null);
  if (saved && (fresh || !address.value)) address.value = saved.origin;
  if (fresh) {
    token.value = "";
    control.value = "";
  }
  token.placeholder = saved ? "Saved. Paste a new token to replace it." : "";
  tokenHint.textContent = saved ? "Left empty, the saved token stays." : "Paste the token the cockpit showed you once.";
  control.placeholder = saved?.control ? "Saved. Paste a new control token to replace it." : "";
  controlSaved.hidden = !saved?.control;
  forget.hidden = !saved;
  const granted = await everyPage();
  every.disabled = granted;
  if (granted || saved) every.checked = granted;
}

function words(n, one, many) {
  return `${n} ${n === 1 ? one : many}`;
}

function release(origin) {
  if (saved && pattern(saved.origin) === pattern(origin)) return Promise.resolve();
  return api.permissions.remove({ origins: [pattern(origin)] }).catch(() => {});
}

const controlOff = () => api.runtime.sendMessage({ control: "off" }).catch(() => null);

async function checkControl(origin, secret) {
  const answer = await call({ origin, token: secret }, "GET", "/api/browser-extension/control", null, { said: true });
  const end = new Date(answer.expires);
  const name = String(answer.name || "").slice(0, 100);
  const state = Number.isNaN(end.getTime()) ? "works" : `expires ${end.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}`;
  return `The control token ${name} ${state}. Switch Control on in the panel to use it.`;
}

async function finish(origin, secret, asked, wide, typedControl) {
  round += 1;
  const mine = round;
  say(`Allow the extension to reach ${origin}${wide ? " and every page" : ""} in the browser's prompt.`);
  let granted = false;
  try {
    granted = await asked;
  } catch {
    granted = false;
  }
  if (mine !== round) return;
  if (!granted) {
    say(wide ? `The browser did not grant the access. Save again and allow it, or untick Access to every page to allow ${origin} alone.` : `The browser did not grant access to ${origin}. Save again and allow it.`, true);
    return;
  }
  save.disabled = true;
  say("Checking…");
  try {
    const handshake = await call({ origin, token: secret }, "GET", HANDSHAKE);
    const fits = fit(handshake);
    let controlSaid = "";
    const checking = Boolean(typedControl) && !fits.blocks;
    if (checking) {
      if (!fits.control) throw new CockpitError("control", `${NO_CONTROL} Nothing was saved.`);
      try {
        controlSaid = await checkControl(origin, typedControl);
      } catch (error) {
        throw new CockpitError("control", `The address and the token work, the control token does not, nothing was saved. ${error instanceof CockpitError ? error.message : ""}`.trim());
      }
    }
    const before = saved;
    const keptControl = checking ? typedControl : before && before.origin === origin ? before.control : "";
    if (before?.control && before.control !== keptControl) await controlOff();
    await saveSetup(origin, secret, keptControl);
    setupSaved();
    if (before && pattern(before.origin) !== pattern(origin)) await api.permissions.remove({ origins: [pattern(before.origin)] }).catch(() => {});
    await show(true);
    const download = fits.text ? [" ", el("a", { href: new URL(DOWNLOAD_PATH, origin).href, target: "_blank", rel: "noopener" }, "Download")] : [];
    if (fits.blocks) {
      say(["Connected. ", fits.text, ...download], true);
      return;
    }
    const answer = await call({ origin, token: secret }, "GET", "/api/browser-extension/targets");
    const assistants = Array.isArray(answer.assistants) ? answer.assistants.length : 0;
    const coders = Array.isArray(answer.coders) ? answer.coders.length : 0;
    say([`Connected. The cockpit lists ${words(assistants, "assistant", "assistants")} and ${words(coders, "running coder", "running coders")}.`, ...(controlSaid ? [" ", controlSaid] : []), ...(fits.text ? [" ", fits.text, ...download] : [])]);
  } catch (error) {
    await release(origin);
    say(error instanceof CockpitError ? error.message : "The check failed.", true);
  } finally {
    save.disabled = false;
  }
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  const origin = cockpitOrigin(address.value);
  if (!origin) {
    say("Enter the cockpit's http or https address, like https://cockpit.example.com:3000.", true);
    address.focus();
    return;
  }
  const typed = token.value.trim();
  const secret = typed || (saved && saved.origin === origin ? saved.token : "");
  if (!secret) {
    say(`Paste the token of the cockpit at ${origin}.`, true);
    token.focus();
    return;
  }
  // The browser grants access only within the user's click, so it is asked first.
  const wide = every.checked && !every.disabled;
  const asked = api.permissions.request({ origins: wide ? [pattern(origin), ...EVERY_PAGE] : [pattern(origin)] });
  void finish(origin, secret, asked, wide, control.value.trim());
});

forgetControl.addEventListener("click", async () => {
  if (!saved?.control) return;
  await controlOff();
  await saveSetup(saved.origin, saved.token, "");
  setupSaved();
  await show(true);
  say("The control token is removed, Control is off.");
});

forget.addEventListener("click", async () => {
  if (!saved) return;
  const origin = saved.origin;
  if (saved.control) await controlOff();
  await dropSetup();
  setupSaved();
  await api.permissions.remove({ origins: [pattern(origin)] }).catch(() => {});
  address.value = "";
  await show(true);
  say("The address and the token are forgotten.");
});

document.querySelector("[data-version]").textContent = `Version ${VERSION}`;
document.querySelector("[data-every-safari]").hidden = BROWSER !== "safari";
for (const use of document.querySelectorAll("[data-use]")) use.hidden = use.dataset.use !== (POPUP ? "popup" : "panel");
api.commands?.getAll?.().then((commands) => {
  const key = commands.find((one) => one.name === "_execute_action")?.shortcut;
  if (key) for (const text of document.querySelectorAll("[data-key-text]")) text.textContent = ` or press ${key}`;
}).catch(() => {});
api.permissions.onAdded.addListener(() => void show(false));
api.permissions.onRemoved.addListener(() => void show(false));
void show(false);
