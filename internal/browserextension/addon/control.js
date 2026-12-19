import { api, everyPage, GROUPS, POPUP } from "./api.js";
import { readLogEntry } from "./browser-context.js";
import { call, CockpitError, controlSetup, HANDSHAKE, readSetup } from "./cockpit.js";
import { controlPage } from "./control-page.js";
import { logKey } from "./log.js";

// State lives in session storage, so it ends with the browser and with an
// update: Control starts off. Chrome ends an idle service worker, the poll
// and an alarm bring it back.

const STATE = "control";
const TABS = "control-tabs";
const ALARM = "dc-control";
const GROUP = "dev-cockpit";
const ORANGE = "#f76707";
const POLL_TIMEOUT = 40000;
const OPEN_WAIT = 30000;
const READ_WAIT = 10000;
const LOOK_WAIT = 3000;
const PROBE_WAIT = 5000;
// A click or a key starts a load within moments or not at all.
const ACT_PAUSE = 400;
const AFTER_WAIT = 10000;
const QUIET_WAIT = 2000;
// Below the cockpit's wait for each, 75 and 45 seconds. A page holds a script
// while a dialog stands or its load never ends, the bound lets the next
// command run.
const COMMAND_WAIT = { open: 60000, read: 30000 };
// A wait takes its own time, the load of a page and the cockpit checks come
// on top, below the cockpit's wait of 25 seconds more.
const MAX_WAIT = 60000;
const WAIT_EXTRA = 15000;
const WAIT_EVERY = 250;
const MAX_CONSOLE = 100;
const RETRY = 5000;
const MAX_TEXT = 24000;
const MAX_ENTRIES = 300;
const MAX_NAME = 200;
const MAX_VALUE = 200;
const MAX_HREF = 4096;
const MAX_PROBED = 200;

export const NEEDS_TOKEN = "Control needs a control token, Setup takes it.";
export const NEEDS_ACCESS = "Control needs access to every page, Setup gives it.";

const emptyState = () => ({ on: false, since: 0, problem: "", name: "", expires: "" });
const emptyTabs = () => ({ tabs: [], groups: {}, marked: [] });

let queue = Promise.resolve();

// Session storage has no transactions, so every change of the state queues.
function serial(work) {
  const run = queue.then(work, work);
  queue = run.catch(() => {});
  return run;
}

async function read(key, fallback) {
  const kept = await api.storage.session.get(key);
  return { ...fallback, ...(kept[key] || {}) };
}

const readState = () => read(STATE, emptyState());
const readTabs = () => read(TABS, emptyTabs());
const writeState = (state) => api.storage.session.set({ [STATE]: state });
const writeTabs = (tabs) => api.storage.session.set({ [TABS]: tabs });

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function webAddress(text) {
  try {
    const url = new URL(text);
    return (url.protocol === "http:" || url.protocol === "https:") && !url.username && !url.password ? url.href : "";
  } catch {
    return "";
  }
}

const AT_COCKPIT = "The address leads to the cockpit, the extension does not open it.";
const CALLED_OFF = "The command was called off before it acted, nothing was done.";
const atCockpit = (tabId) => `Tab ${tabId} shows the cockpit, the extension does not act there.`;
const unreadable = (tabId) => `Tab ${tabId} shows a page the extension cannot read.`;
const silent = (tabId) => `The server of tab ${tabId} did not tell whether it is the cockpit, the extension does not act there.`;

function pageOrigin(url) {
  try {
    const parsed = new URL(url);
    return parsed.protocol === "http:" || parsed.protocol === "https:" ? parsed.origin : "";
  } catch {
    return "";
  }
}

const probed = new Map();

// Every cockpit, of every release since the extension, answers its handshake
// path without a token with this realm, under every address it listens on.
// A page of an unmarked address, a fragment or a JSON answer, tells nothing
// itself. A certificate the user accepted in a tab holds for that tab's
// requests alone, the tab asks then.
async function cockpitAt(origin, setupOrigin, tabId) {
  if (origin === setupOrigin) return true;
  if (probed.has(origin)) return probed.get(origin);
  let realm;
  try {
    const response = await fetch(new URL(HANDSHAKE, origin), { credentials: "omit", redirect: "manual", cache: "no-store", referrerPolicy: "no-referrer", signal: AbortSignal.timeout(PROBE_WAIT) });
    realm = response.headers.get("WWW-Authenticate") || "";
  } catch (error) {
    const page = await Promise.race([inTab(tabId, "probe", { origin, path: HANDSHAKE, wait: PROBE_WAIT }, setupOrigin).catch(() => null), sleep(PROBE_WAIT + LOOK_WAIT)]);
    if (page?.cockpit) return true;
    if (typeof page?.realm !== "string") throw error;
    realm = page.realm;
  }
  const cockpit = /realm="dev-cockpit"/i.test(realm);
  if (probed.size >= MAX_PROBED) probed.clear();
  probed.set(origin, cockpit);
  return cockpit;
}

const TITLES = {
  "": POPUP ? "Open the panel" : "Pick elements",
  on: "dev-cockpit: Control is on",
  frame: "dev-cockpit: Control is on, an assistant opened this tab",
};

// The console count covers the lower half of the button, so Control turns the
// whole icon orange instead of marking a corner. Safari has no tab groups,
// there a tab an assistant opened keeps the plain icon with an orange frame.
async function drawn(size, mark) {
  const blob = await (await fetch(api.runtime.getURL(`icons/${size}.png`))).blob();
  const icon = await createImageBitmap(blob);
  const canvas = new OffscreenCanvas(size, size);
  const ctx = canvas.getContext("2d");
  ctx.drawImage(icon, 0, 0, size, size);
  if (mark === "frame") {
    const width = size / 8;
    ctx.lineWidth = width;
    ctx.strokeStyle = ORANGE;
    ctx.strokeRect(width / 2, width / 2, size - width, size - width);
  } else {
    ctx.globalCompositeOperation = "screen";
    ctx.fillStyle = ORANGE;
    ctx.fillRect(0, 0, size, size);
    ctx.globalCompositeOperation = "destination-in";
    ctx.drawImage(icon, 0, 0, size, size);
  }
  return ctx.getImageData(0, 0, size, size);
}

async function paint(tabId, mark) {
  const where = tabId === undefined ? {} : { tabId };
  if (mark) await api.action.setIcon({ ...where, imageData: { 16: await drawn(16, mark), 32: await drawn(32, mark) } });
  else await api.action.setIcon({ ...where, path: { 16: "icons/16.png", 32: "icons/32.png" } });
  await api.action.setTitle({ ...where, title: TITLES[mark] });
}

// A tab's own button stays until the tab closes, Chrome cannot reset it to
// the default one, so every change paints the marked tabs again. Queued, so a
// resume and a stop that cross end with the button of the final state.
const showIcon = () => serial(async () => {
  const { on } = await readState();
  const kept = await readTabs();
  await paint(undefined, on ? "on" : "").catch(() => {});
  for (const tabId of kept.marked) {
    const opened = on && kept.tabs.some((one) => one.id === tabId);
    await paint(tabId, opened ? "frame" : on ? "on" : "").catch(() => {});
  }
});

async function reported() {
  return serial(async () => {
    const kept = await readTabs();
    const tabs = [];
    for (const one of kept.tabs) {
      const tab = await api.tabs.get(one.id).catch(() => null);
      if (tab) tabs.push({ id: tab.id, url: (tab.url || tab.pendingUrl || one.url).slice(0, MAX_HREF), owner: one.owner });
    }
    if (tabs.length !== kept.tabs.length || tabs.some((one, i) => one.url !== kept.tabs[i].url)) await writeTabs({ ...kept, tabs });
    return tabs;
  });
}

async function tellTabs() {
  const state = await readState();
  const setup = await readSetup().catch(() => null);
  if (!state.on || !setup?.control) return;
  const tabs = await reported();
  await call(controlSetup(setup), "POST", "/api/browser-extension/control/tabs", { tabs: JSON.stringify(tabs) }, { timeout: 15000, said: true }).catch(() => {});
}

async function group(tabId) {
  if (!GROUPS) {
    await serial(async () => {
      const now = await readTabs();
      if (!now.marked.includes(tabId)) await writeTabs({ ...now, marked: [...now.marked, tabId] });
    });
    await showIcon();
    return;
  }
  const tab = await api.tabs.get(tabId).catch(() => null);
  if (!tab) return;
  let groupId = (await readTabs()).groups[tab.windowId];
  const standing = Number.isInteger(groupId) ? await api.tabGroups.get(groupId).catch(() => null) : null;
  if (standing && standing.windowId === tab.windowId && tab.groupId === groupId) return;
  groupId = await api.tabs.group(standing && standing.windowId === tab.windowId ? { groupId, tabIds: [tabId] } : { tabIds: [tabId], createProperties: { windowId: tab.windowId } });
  await api.tabGroups.update(groupId, { title: GROUP, color: "orange" }).catch(() => {});
  await serial(async () => {
    const now = await readTabs();
    await writeTabs({ ...now, groups: { ...now.groups, [tab.windowId]: groupId } });
  });
}

function settle(tabId, ms) {
  return new Promise((resolve) => {
    let done = false;
    const loaded = (tab) => tab && tab.status === "complete" && /^https?:/.test(tab.url || "");
    const finish = (tab) => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      api.tabs.onUpdated.removeListener(listen);
      api.tabs.onRemoved.removeListener(gone);
      resolve(tab);
    };
    const listen = (id, change, tab) => {
      if (id === tabId && loaded(tab)) finish(tab);
    };
    const gone = (id) => {
      if (id === tabId) finish(null);
    };
    const timer = setTimeout(() => void api.tabs.get(tabId).then(finish, () => finish(null)), ms);
    api.tabs.onUpdated.addListener(listen);
    api.tabs.onRemoved.addListener(gone);
    api.tabs.get(tabId).then((tab) => { if (loaded(tab)) finish(tab); }, () => finish(null));
  });
}

async function inTab(tabId, op, arg, origin) {
  const [hit] = await api.scripting.executeScript({ target: { tabId, frameIds: [0] }, func: controlPage, args: [op, { ...arg, cockpit: origin }] });
  const answer = hit?.result;
  return answer && typeof answer === "object" ? answer : null;
}

async function openTab(address, job) {
  const { owner } = job;
  const origin = job.setup.origin;
  const url = webAddress(address);
  if (!url) return { error: "The extension opens only http and https addresses." };
  if (new URL(url).origin === origin) return { error: AT_COCKPIT };
  const last = await api.windows.getLastFocused({ windowTypes: ["normal"] }).catch(() => null);
  const tab = await api.tabs.create({ url, active: false, ...(Number.isInteger(last?.id) ? { windowId: last.id } : {}) });
  await serial(async () => {
    const kept = await readTabs();
    await writeTabs({ ...kept, tabs: [...kept.tabs, { id: tab.id, url, owner }] });
  });
  await group(tab.id).catch(() => {});
  const now = (await settle(tab.id, OPEN_WAIT)) || tab;
  const at = pageOrigin(now.url || "");
  const [looked, probe] = await Promise.all([
    Promise.race([inTab(tab.id, "look", { maxName: MAX_NAME }, origin).catch(() => null), sleep(LOOK_WAIT)]),
    at ? cockpitAt(at, origin, tab.id).catch(() => false) : false,
  ]);
  if (looked?.cockpit || probe) {
    await api.tabs.remove(tab.id).catch(() => {});
    await forgetTab(tab.id);
    return { error: AT_COCKPIT };
  }
  // Before the answer, so the cockpit knows the tab the answer names when the
  // assistant's next command comes.
  await tellTabs();
  return { tab: tab.id, url: now.url || now.pendingUrl || url, title: String(now.title || "").slice(0, 500) };
}

const openedFor = (kept, tabId, job) => kept.tabs.some((one) => one.id === tabId && one.owner === job.owner);

async function ownTab(tabId, job, settleFor = READ_WAIT) {
  if (!openedFor(await readTabs(), tabId, job)) return { error: `Tab ${tabId} was not opened for you.` };
  let tab = await api.tabs.get(tabId).catch(() => null);
  if (!tab) return { error: `Tab ${tabId} is closed.` };
  if (tab.status !== "complete") tab = (await settle(tabId, settleFor)) || tab;
  if (!(await everyPage())) return { error: "The extension has no access to every page. Ask the user to give it in the extension's setup." };
  if (!(await holds(job))) return { error: CALLED_OFF };
  await group(tabId).catch(() => {});
  return { tab };
}

// Asked again before every command, so a tab that went into the cockpit
// under any address, a redirect or a click included, stays closed. A tab
// between two pages answers an error that passes, a wait looks again.
async function inOwnTab(tabId, job, op, arg, settleFor = READ_WAIT) {
  const origin = job.setup.origin;
  const own = await ownTab(tabId, job, settleFor);
  if (own.error) return own;
  const at = pageOrigin(own.tab.url || "");
  if (!at) return { error: unreadable(tabId), passing: true };
  let cockpit;
  try {
    cockpit = await cockpitAt(at, origin, tabId);
  } catch {
    const looked = await Promise.race([inTab(tabId, "look", { maxName: MAX_NAME }, origin).catch(() => null), sleep(LOOK_WAIT)]);
    return { error: looked?.cockpit ? atCockpit(tabId) : silent(tabId) };
  }
  if (cockpit) return { error: atCockpit(tabId) };
  const page = await inTab(tabId, op, { ...arg, origin: at, command: job.id, maxName: MAX_NAME }, origin).catch(() => null);
  if (!page) return { error: unreadable(tabId), passing: true };
  if (page.cockpit) return { error: atCockpit(tabId) };
  if (page.moved) return { error: `Tab ${tabId} moved to another site meanwhile, nothing was done. Ask again.`, passing: true };
  if (page.calledOff) return { error: page.typed ? `The command was called off after ${page.typed} typed characters.` : CALLED_OFF };
  if (page.error) return { error: String(page.error).slice(0, 300) };
  return { page, at };
}

// Looks four times a second from here, the page keeps no timer: a tab in the
// background runs its timers late.
async function waitTab(tabId, job, arg) {
  const t0 = Date.now();
  const end = t0 + arg.wait;
  for (;;) {
    const left = Math.max(end - Date.now(), 0);
    const look = await Promise.race([inOwnTab(tabId, job, "wait", arg, Math.min(left, READ_WAIT)), sleep(left + LOOK_WAIT).then(() => null)]);
    if (!look) return { error: `Tab ${tabId} does not answer, a dialog may hold it, which only the user closes.` };
    if (look.page?.met) return { tab: tabId, met: true, element: look.page.element || null, waited: Date.now() - t0, url: String(look.page.url || "").slice(0, MAX_HREF), title: String(look.page.title || "").slice(0, 500) };
    if (look.error && !look.passing) return { error: (await api.tabs.get(tabId).catch(() => null)) ? look.error : `Tab ${tabId} closed while the wait looked.` };
    if (Date.now() >= end) return { tab: tabId, met: false, waited: Date.now() - t0 };
    await sleep(Math.min(WAIT_EVERY, Math.max(end - Date.now(), 0)));
  }
}

// From the list the panel shows, once the page's catch handed over what it
// still held, so an open right before misses nothing. A dialog holds that
// hand over alone. An entry the tab caught on a page of the cockpit stays out.
async function consoleOf(tabId, job) {
  const origin = job.setup.origin;
  const own = await ownTab(tabId, job);
  if (own.error) return own;
  const at = pageOrigin(own.tab.url || "");
  if (at) {
    let cockpit;
    try {
      cockpit = await cockpitAt(at, origin, tabId);
    } catch {
      return { error: silent(tabId) };
    }
    const looked = cockpit ? null : await Promise.race([inTab(tabId, "flush", {}, origin).catch(() => null), sleep(LOOK_WAIT)]);
    if (cockpit || looked?.cockpit) return { error: atCockpit(tabId) };
  }
  const log = (await api.storage.local.get(logKey(tabId)))[logKey(tabId)];
  const pages = new Map([[origin, true]]);
  const shown = [];
  for (const raw of Array.isArray(log?.entries) ? log.entries : []) {
    const from = pageOrigin((raw?.mark ? raw.url : raw?.page) || "");
    if (from && !pages.has(from)) pages.set(from, await cockpitAt(from, origin, tabId).catch(() => true));
    if (from && pages.get(from)) continue;
    const entry = readLogEntry(raw, { message: 1000, stack: 1000, lines: 4 });
    if (entry) shown.push({ ...entry, time: Math.round(entry.time) || 0 });
  }
  const newest = shown.slice(-MAX_CONSOLE);
  const left = Number.isSafeInteger(log?.left) && log.left > 0 ? log.left : 0;
  return { tab: tabId, url: String(own.tab.url || "").slice(0, MAX_HREF), title: String(own.tab.title || "").slice(0, 500), console: newest, earlier: shown.length - newest.length + left };
}

async function scrollTab(tabId, job, arg) {
  const { page, error } = await inOwnTab(tabId, job, "scroll", arg);
  if (error) return { error };
  return { tab: tabId, element: page.element || null, scroll: page.scroll || null, url: String(page.url || "").slice(0, MAX_HREF), title: String(page.title || "").slice(0, 500) };
}

// A tab on a page of the cockpit, or of a server that did not tell, is listed
// without its title.
async function listTabs(job) {
  const origin = job.setup.origin;
  const tabs = [];
  for (const one of (await readTabs()).tabs) {
    if (one.owner !== job.owner) continue;
    const tab = await api.tabs.get(one.id).catch(() => null);
    if (!tab) continue;
    const url = String(tab.url || tab.pendingUrl || one.url || "");
    const at = pageOrigin(url);
    const cockpit = at ? await cockpitAt(at, origin, one.id).catch(() => null) : false;
    tabs.push({ id: one.id, url: url.slice(0, MAX_HREF), title: cockpit === false ? String(tab.title || "").slice(0, 500) : "", owner: one.owner, cockpit: cockpit === true, loading: tab.status !== "complete" });
  }
  return { tabs };
}

// Before the answer the cockpit learns the tab is gone, so a command without
// a tab right after acts in the one opened before.
async function closeTab(tabId, job) {
  if (!openedFor(await readTabs(), tabId, job)) return { error: `Tab ${tabId} was not opened for you.` };
  if (!(await holds(job))) return { error: CALLED_OFF };
  await api.tabs.remove(tabId).catch(() => {});
  await forgetTab(tabId);
  await tellTabs();
  return { tab: tabId };
}

async function readTab(tabId, job) {
  const { page, error } = await inOwnTab(tabId, job, "read", { maxText: MAX_TEXT, maxEntries: MAX_ENTRIES, maxValue: MAX_VALUE, maxHref: MAX_HREF });
  if (error) return { error };
  return { tab: tabId, url: page.url, title: page.title, text: page.text, entries: page.entries, cut: page.cut };
}

// Where the tab stands once what the command started settled.
async function after(tabId, origin) {
  await sleep(ACT_PAUSE);
  let tab = await api.tabs.get(tabId).catch(() => null);
  if (tab && tab.status !== "complete") tab = (await settle(tabId, AFTER_WAIT)) || (await api.tabs.get(tabId).catch(() => null));
  if (!tab) return { gone: true };
  const looked = await Promise.race([inTab(tabId, "look", { maxName: MAX_NAME }, origin).catch(() => ({})), sleep(QUIET_WAIT).then(() => null)]);
  return { url: String(tab.url || tab.pendingUrl || "").slice(0, MAX_HREF), title: String(tab.title || "").slice(0, 500), loading: tab.status !== "complete", quiet: looked === null, focus: looked?.focus || null };
}

async function actTab(tabId, job, op, arg) {
  const { page, error } = await inOwnTab(tabId, job, op, arg);
  if (error) return { error };
  return { tab: tabId, element: page.element, covered: page.covered || null, typed: page.typed || 0, ...(await after(tabId, job.setup.origin)) };
}

// Checked in front before and after, so the picture never shows another tab.
// Chrome takes at most two pictures a second.
async function capture(tabId, windowId) {
  for (let tries = 0; ; tries++) {
    if (!(await api.tabs.get(tabId).catch(() => null))?.active) return "";
    try {
      const shot = await api.tabs.captureVisibleTab(windowId, { format: "png" });
      return (await api.tabs.get(tabId).catch(() => null))?.active ? shot : "";
    } catch (error) {
      if (tries >= 2 || !/MAX_CAPTURE|quota/i.test(String(error?.message || error))) throw error;
      await sleep(600);
    }
  }
}

// The browser pictures only the tab in front of its window: a tab in the
// background comes to the front for the picture, the user's tab comes back.
async function shootTab(tabId, job) {
  const origin = job.setup.origin;
  const own = await ownTab(tabId, job);
  if (own.error) return own;
  const win = await api.windows.get(own.tab.windowId).catch(() => null);
  if (!win || win.state === "minimized") return { error: `The window of tab ${tabId} is minimized, no picture was taken. Ask the user to open it.` };
  const front = own.tab.active ? null : (await api.tabs.query({ active: true, windowId: own.tab.windowId }))[0] || null;
  try {
    if (front) await api.tabs.update(tabId, { active: true });
    const { page, at, error } = await inOwnTab(tabId, job, "shown", {});
    if (error) return { error };
    if (!page.visible) return { error: `Tab ${tabId} is not on the screen, no picture was taken. Ask the user to show its window.` };
    const shot = await capture(tabId, own.tab.windowId);
    if (!shot) return { error: "Another tab came to the front, no picture was taken. Ask again." };
    const still = await inTab(tabId, "look", { origin: at, maxName: MAX_NAME }, origin).catch(() => null);
    if (!still || still.cockpit || still.moved) return { error: still?.cockpit ? atCockpit(tabId) : `Tab ${tabId} moved meanwhile, no picture was taken. Ask again.` };
    const tab = (await api.tabs.get(tabId).catch(() => null)) || own.tab;
    return { tab: tabId, url: String(tab.url || "").slice(0, MAX_HREF), title: String(tab.title || "").slice(0, 500), picture: await (await fetch(shot)).blob() };
  } finally {
    if (front && (await api.tabs.get(tabId).catch(() => null))?.active) await api.tabs.update(front.id, { active: true }).catch(() => {});
  }
}

const waitOf = (command) => Math.min(Math.max(Number(command.wait) || 0, 0), MAX_WAIT);

const keysOf = (keys) => (Array.isArray(keys) ? keys : []).slice(0, 20).map((one) => ({ key: String(one?.key || ""), shift: one?.shift === true, ctrl: one?.ctrl === true, alt: one?.alt === true, meta: one?.meta === true })).filter((one) => one.key);

// The command that runs now. It ends with its answer, Off or its bound,
// while what it started may still wait on the page.
let current = null;

const holds = async (job) => current === job && (await readState()).on;

// A script asks right before it acts in the page, so one the page held behind
// a load or a dialog does nothing once Control went off, the command was
// given up or the cockpit no longer waits for it.
export async function controlLive(id, sender) {
  const job = current;
  if (!job || typeof id !== "string" || id !== job.id || sender?.tab?.id !== job.tab || sender.frameId !== 0 || !(await holds(job))) return false;
  try {
    const answer = await call(controlSetup(job.setup), "GET", `/api/browser-extension/control/waits?id=${encodeURIComponent(id)}`, null, { timeout: PROBE_WAIT, said: true });
    return answer.waits === true && current === job;
  } catch {
    return false;
  }
}

async function perform(job, command) {
  const { tab } = job;
  if (!(await holds(job))) return { error: "Control went off in the browser before the command ran." };
  if (command.op === "open") return openTab(String(command.url || ""), job);
  if (command.op === "read" && tab) return readTab(tab, job);
  if (command.op === "click" && tab) return actTab(tab, job, "click", { entry: Number(command.entry) || 0, selector: String(command.selector || "") });
  if (command.op === "type" && tab) return actTab(tab, job, "type", { entry: Number(command.entry) || 0, selector: String(command.selector || ""), text: String(command.text || ""), clear: command.clear === true });
  if (command.op === "press" && tab) return actTab(tab, job, "press", { keys: keysOf(command.keys) });
  if (command.op === "screenshot" && tab) return shootTab(tab, job);
  if (command.op === "tabs") return listTabs(job);
  if (command.op === "close" && tab) return closeTab(tab, job);
  if (command.op === "wait" && tab) return waitTab(tab, job, { text: String(command.text || ""), selector: String(command.selector || ""), gone: command.gone === true, wait: waitOf(command) });
  if (command.op === "console" && tab) return consoleOf(tab, job);
  if (command.op === "scroll" && tab) return scrollTab(tab, job, { entry: Number(command.entry) || 0, selector: String(command.selector || ""), up: command.up === true });
  return { error: "The extension does not know that command. Ask the user to update it." };
}

// Off ends the wait too, so On polls again at once. Off ended the call in
// the cockpit, nothing waits for its answer.
const HALTED = {};
let halt = () => {};

function bounded(work, ms, late) {
  let timer;
  const bound = new Promise((resolve) => {
    timer = setTimeout(() => resolve(late), ms);
    halt = () => resolve(HALTED);
  });
  return Promise.race([work, bound]).finally(() => {
    clearTimeout(timer);
    halt = () => {};
  });
}

async function run(setup, command) {
  let result;
  const tab = Number.isInteger(command.tab) ? command.tab : 0;
  const job = { id: String(command.id || ""), tab, owner: String(command.owner || "").slice(0, 64), setup };
  const wait = command.op === "wait" ? waitOf(command) + WAIT_EXTRA : COMMAND_WAIT[command.op] || COMMAND_WAIT.read;
  const late = tab
    ? `Tab ${tab} did not answer within ${wait / 1000} seconds. A dialog or a load that never ends keeps a page from answering.`
    : command.op === "open" ? `The browser did not open the address within ${wait / 1000} seconds.` : `The browser did not answer within ${wait / 1000} seconds.`;
  current = job;
  try {
    result = await bounded(perform(job, command), wait, { error: late });
  } catch (error) {
    result = { error: `The browser refused it: ${String(error?.message || error).slice(0, 200)}` };
  } finally {
    if (current === job) current = null;
  }
  if (result === HALTED) return;
  const picture = result?.picture instanceof Blob ? result.picture : null;
  if (picture) delete result.picture;
  const form = new FormData();
  form.set("id", String(command.id || ""));
  form.set("result", JSON.stringify(result));
  if (picture) form.set("picture", picture, "tab.png");
  await call(controlSetup(setup), "POST", "/api/browser-extension/control/answer", form, { timeout: picture ? 60000 : 15000, said: true }).catch(() => {});
}

let running = false;

async function loop() {
  if (running) return;
  running = true;
  try {
    for (;;) {
      const state = await readState();
      if (!state.on) return;
      const setup = await readSetup().catch(() => null);
      if (!setup?.control) {
        await stop(NEEDS_TOKEN);
        return;
      }
      let answer;
      try {
        // A poll stands up to 25 seconds, a short ask ends a problem as soon
        // as the cockpit answers again.
        if (state.problem) {
          await call(controlSetup(setup), "GET", "/api/browser-extension/control", null, { timeout: 15000, said: true });
          await problem("");
        }
        answer = await call(controlSetup(setup), "POST", "/api/browser-extension/control/poll", { on: String(state.since), tabs: JSON.stringify(await reported()) }, { timeout: POLL_TIMEOUT, said: true });
      } catch (error) {
        if (error instanceof CockpitError && error.kind === "token") {
          await stop(error.message);
          return;
        }
        if (error instanceof CockpitError && error.status === 410) continue;
        await problem(error instanceof CockpitError ? error.message : "The cockpit could not be reached.");
        await sleep(RETRY);
        continue;
      }
      if (answer.command && typeof answer.command === "object") await run(setup, answer.command);
    }
  } finally {
    running = false;
  }
}

async function problem(text) {
  await serial(async () => {
    const state = await readState();
    if (state.on && state.problem !== text) await writeState({ ...state, problem: text });
  });
}

async function release() {
  const kept = await serial(async () => {
    const before = await readTabs();
    await writeTabs({ ...emptyTabs(), marked: before.marked });
    return before;
  });
  const ids = [];
  for (const one of kept.tabs) {
    const tab = await api.tabs.get(one.id).catch(() => null);
    if (tab && Number.isInteger(tab.groupId) && Object.values(kept.groups).includes(tab.groupId)) ids.push(tab.id);
  }
  if (ids.length && api.tabs.ungroup) await api.tabs.ungroup(ids).catch(() => {});
}

async function stop(why) {
  await serial(() => writeState({ ...emptyState(), problem: why }));
  probed.clear();
  halt();
  await api.alarms.clear(ALARM).catch(() => {});
  await showIcon();
  await release();
}

// A refused On keeps its reason where a stop does, so the panel shows one
// reason at a time.
async function refuse(why) {
  await serial(async () => {
    if (!(await readState()).on) await writeState({ ...emptyState(), problem: why });
  });
}

export async function switchControl(on, why = "") {
  const setup = await readSetup().catch(() => null);
  if (!on) {
    await stop(why);
    if (setup?.control) await call(controlSetup(setup), "POST", "/api/browser-extension/control/off", {}, { timeout: 15000, said: true }).catch(() => {});
    return;
  }
  if (!setup?.control) return refuse(NEEDS_TOKEN);
  if (!(await everyPage())) return refuse(NEEDS_ACCESS);
  let token;
  try {
    token = await call(controlSetup(setup), "GET", "/api/browser-extension/control", null, { timeout: 15000, said: true });
  } catch (error) {
    return refuse(error instanceof CockpitError ? error.message : "The cockpit could not be asked.");
  }
  await serial(() => writeState({ on: true, since: Date.now(), problem: "", name: String(token.name || "").slice(0, 100), expires: String(token.expires || "").slice(0, 40) }));
  await api.alarms.create(ALARM, { periodInMinutes: 0.5 });
  await showIcon();
  void loop();
}

export async function resumeControl() {
  const state = await readState();
  await showIcon();
  if (state.on) void loop();
}

// The browser names the tab in front as a new tab's opener, not the page
// that opened it, so the group tells a tab a controlled tab's page opened. A
// tab the extension opens has no opener. It stays the user's.
export async function tabOpened(tab) {
  if (!(await readState()).on) return;
  if (!Number.isInteger(tab?.id) || !Number.isInteger(tab.openerTabId) || !Number.isInteger(tab.groupId) || tab.groupId < 0 || !api.tabs.ungroup) return;
  const kept = await readTabs();
  if (!Object.values(kept.groups).includes(tab.groupId) || kept.tabs.some((one) => one.id === tab.id)) return;
  await api.tabs.ungroup(tab.id).catch(() => {});
}

export async function forgetTab(tabId) {
  const had = await serial(async () => {
    const kept = await readTabs();
    const opened = kept.tabs.some((one) => one.id === tabId);
    if (!opened && !kept.marked.includes(tabId)) return false;
    await writeTabs({ ...kept, tabs: kept.tabs.filter((one) => one.id !== tabId), marked: kept.marked.filter((one) => one !== tabId) });
    return opened;
  });
  if (had) await tellTabs();
}

// A load may reset the tab's button.
export async function tabMoved(tabId) {
  const kept = await readTabs();
  if (kept.marked.includes(tabId)) void showIcon();
  if (kept.tabs.some((one) => one.id === tabId)) void tellTabs();
}

export async function accessChanged() {
  if ((await readState()).on && !(await everyPage())) await switchControl(false, "Control went off: the extension lost access to every page, Setup gives it again.");
}

export function onAlarm(alarm) {
  if (alarm?.name === ALARM) void resumeControl();
}
