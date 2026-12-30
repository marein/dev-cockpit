import { labelCockpitTab } from "@dc/cockpit";
import { latestServerEvent, onServerEvent } from "@dc/events";
import { windowSeen } from "@dc/dom";
import { getJSON, postForm } from "@dc/http";
import { playNotification } from "@dc/jingle";
import { showToast } from "@dc/toast";
import "dc-time";
import "@dc/gitprompt";

// Notification bell + center. The element renders a bell with an unread badge
// and a dropdown listing recent "coder finished" / "needs attention" events.
// The rail mounts the bell, and with the inline attribute the element is a
// bare list instead (the phone's Cockpit sheet shows the newest few, limit="3",
// and its Show all the whole list). The toast, the title counter and the
// shared unread state live in a module level channel shared by all instances;
// each element only mirrors the channel state into its own DOM. The channel
// also keeps the phone's Cockpit tab dot ([data-cockpit-dot]), the open backup
// review counts ([data-backup-reviews]) and the dots for open setup items
// ([data-setup-dot]) live. The server stream itself is the app-wide one in
// @dc/events; the channel just subscribes to its "notifications" events.

const channel = {
  unread: null,
  targets: [],
  // terminals is targets narrowed to the coders and the shells, the server's
  // own answer (see notifyterminals.go): a compose action, a backup job and a
  // standing git question are no terminals, and neither are the assistants,
  // which get a narrowing of their own, and so do the global triggers. The bell
  // counts targets, each area's news dot reads its own list.
  terminals: [],
  assistants: [],
  triggers: [],
  // moved maps the key a coder was started under to the id its news carries
  // since, see notifyterminals.go: a page opened before holds the key.
  moved: new Map(),
  held: new Map(),
  listeners: new Set(),
  readUrl: "/notifications/read",

  addListener(listener, readUrl) {
    if (readUrl) this.readUrl = readUrl;
    this.listeners.add(listener);
    if (this.unread !== null) listener({ unread: this.unread });
  },

  removeListener(listener) {
    this.listeners.delete(listener);
  },

  receive(payload) {
    if (!payload) return;
    this.targets = payload.targets || [];
    this.terminals = payload.terminals || [];
    this.assistants = payload.assistants || [];
    this.triggers = payload.triggers || [];
    this.moved = new Map(Object.entries(payload.moved || {}));
    // A toast already on screen and the own visible page act on the real
    // server state right away, independent of the grace window below.
    dismissReadToast(this.targets);
    reconcileOwnTarget(this.targets);
    // Every brand new unread enters the grace window instead of showing at
    // once; see the graceDelay note for why. The own visible page is held too:
    // its automatic read lands inside the window and drops the hold, so the
    // badge never even flashes on the page you are looking at.
    if (payload.added) this.hold(payload.added);
    this.reconcileHolds();
    this.render();
  },

  // hold puts one target's news into the grace window: nothing about it shows
  // (no badge, dot, toast or jingle) until the timer fires. A read landing
  // first clears it in reconcileHolds, so the whole notification stays silent.
  hold(added) {
    const sid = added.targetId;
    const existing = this.held.get(sid);
    if (existing) clearTimeout(existing.timer);
    const timer = setTimeout(() => {
      this.held.delete(sid);
      this.render();
      // If the grace window elapsed with the target visibly on screen
      // (a slow read, or an inactive split pane), surface it quietly:
      // no toast, no jingle.
      if (!shownTargets().includes(sid)) toast(added);
    }, graceDelay);
    this.held.set(sid, { timer, added });
  },

  // reconcileHolds drops a held target the server no longer reports as
  // unread: it was read within the grace window, so its news never surfaces.
  reconcileHolds() {
    const unread = new Set(this.targets);
    this.held.forEach((entry, sid) => {
      if (unread.has(sid)) return;
      clearTimeout(entry.timer);
      this.held.delete(sid);
    });
  },

  // render applies the visible state minus whatever is still held. Because a
  // target holds at most one unread entry, the shown count is just the number
  // of shown targets.
  render() {
    const shown = this.targets.filter((id) => !this.held.has(id));
    const count = shown.length;
    const pulse = this.unread !== null && count > this.unread;
    this.unread = count;
    updateTitle(count);
    paintCockpit();
    decorateNews(shown, {
      terminal: this.terminals.filter((id) => !this.held.has(id)),
      assistant: this.assistants.filter((id) => !this.held.has(id)),
      trigger: this.triggers.filter((id) => !this.held.has(id)),
    });
    this.listeners.forEach((listener) => listener({ unread: count, pulse }));
  },
};

// The app-wide stream (see @dc/events) delivers every server push; the channel
// only handles the notification ones. It resends a notification snapshot on
// every reconnect, so a woken background tab reconciles from here too.
onServerEvent("notifications", (event) => channel.receive(event.detail));

// On becoming visible or focused again, re-check whether the target whose
// page is open should mark itself read. Focus is the desktop comeback signal,
// the window stays visible while the browser sits behind another app. The
// stream reconnect is owned by @dc/events.
document.addEventListener("visibilitychange", () => {
  if (document.hidden) return;
  reconcileOwnTarget(channel.targets);
});

window.addEventListener("focus", () => reconcileOwnTarget(channel.targets));

// Activating a split pane clears its device-local changed dot and reconciles
// right away instead of waiting for the next server event.
document.addEventListener("dc:terminal-activated", (event) => {
  const id = event.detail && event.detail.id;
  if (id) {
    document.querySelectorAll(`[data-pane-head] [data-notify-target="${CSS.escape(id)}"]`)
      .forEach((icon) => icon.classList.remove("changed"));
  }
  reconcileOwnTarget(channel.targets);
});

for (const type of ["dc:assistant-shown", "dc:trigger-shown"]) document.addEventListener(type, () => reconcileOwnTarget(channel.targets));

// reviews counts the open backup reviews, setupOpen the open setup items. Both
// come from the last event, else from the freshly rendered page
// (adoptRendered).
let reviews = null;
let setupOpen = null;

onServerEvent("backupreviews", (event) => {
  adoptRendered();
  reviews = Number(event.detail && event.detail.count) || 0;
  paintReviews();
  paintCockpit();
});

onServerEvent("setup", (event) => {
  adoptRendered();
  setupOpen = Number(event.detail && event.detail.open) || 0;
  paintSetup();
  paintCockpit();
});

// A boosted navigation brings the server's render of the marks.
window.addEventListener("dc:navigated", () => { paintReviews(); paintSetup(); paintCockpit(); });

// adoptRendered takes both counts out of a dot the server rendered and nobody
// read yet. That render is at least as fresh as the page it came with,
// so it stands over an older event, the way the next event stands over it.
function adoptRendered() {
  document.querySelectorAll("[data-cockpit-dot]:not([data-cockpit-adopted])").forEach((dot) => {
    dot.dataset.cockpitAdopted = "";
    reviews = Number(dot.dataset.reviews) || 0;
    setupOpen = Number(dot.dataset.setup) || 0;
  });
}

function paintSetup() {
  adoptRendered();
  if (setupOpen === null) return;
  document.querySelectorAll("[data-setup-dot]").forEach((dot) => dot.classList.toggle("d-none", setupOpen === 0));
}

// paintReviews writes the open backup reviews onto every count of them, the
// rail's Settings, the settings sections' Backup row and the Cockpit sheet's
// Settings head, hidden at zero.
function paintReviews() {
  adoptRendered();
  if (reviews === null) return;
  document.querySelectorAll("[data-backup-reviews]").forEach((badge) => {
    badge.textContent = String(reviews);
    badge.classList.toggle("d-none", reviews === 0);
    badge.setAttribute("aria-label", `${reviews} backup ${reviews === 1 ? "file" : "files"} to resolve`);
  });
}

// paintCockpit shows the phone's Cockpit tab dot while anything in its sheet wants
// attention, an unread notification, an open backup review or an open setup
// item. Until the stream has spoken, the unread part is what the server
// rendered. The dot carries no number, so the tab's own label says it.
function paintCockpit() {
  adoptRendered();
  document.querySelectorAll("[data-cockpit-dot]").forEach((dot) => {
    const unread = channel.unread !== null ? channel.unread : Number(dot.dataset.unread) || 0;
    Object.assign(dot.dataset, { unread, reviews: reviews || 0, setup: setupOpen || 0 });
    dot.classList.toggle("d-none", !unread && !reviews && !setupOpen);
  });
  labelCockpitTab();
}

function updateTitle(unread) {
  const base = document.title.replace(/^\(\d+\+?\)\s/, "");
  document.title = unread > 0 ? `(${unread > 99 ? "99+" : unread}) ${base}` : base;
}

// Server-rendered target lists opt into live news marks: a [data-notify-target]
// coder or shell icon wears the news dot while it has news, and
// [data-notify-project-dot] shows while any target inside the same project
// container has news. A dot that names other containers in
// data-notify-projects (their element ids, space separated: the worktree
// rows folded under a main's badge) collects theirs instead of its own. The
// bell is the only place that counts; everywhere else the dot is the whole
// statement, so [data-notify-any] (the Terminals button of the rail and the
// tabbar) only asks whether a terminal is new at all, which is why it reads
// the narrowed list and not every target. Its value names the area, so the
// assistants' entry points read theirs and stay dark for a terminal's news and
// the other way round.
function decorateNews(targetIds, areas) {
  const ids = new Set(targetIds || []);
  document.querySelectorAll("[data-notify-target]").forEach((icon) => {
    icon.classList.toggle("news", ids.has(icon.getAttribute("data-notify-target")));
  });
  document.querySelectorAll("[data-notify-targets]").forEach((icon) => {
    const targets = (icon.getAttribute("data-notify-targets") || "").split(" ");
    icon.classList.toggle("news", targets.some((id) => ids.has(id)));
  });
  document.querySelectorAll("[data-notify-project-dot]").forEach((dot) => {
    const scopes = projectScopes(dot);
    if (scopes.length === 0) return;
    const any = scopes.some((scope) => [...scope.querySelectorAll("[data-notify-target]")]
      .some((el) => ids.has(el.getAttribute("data-notify-target"))));
    dot.classList.toggle("d-none", !any);
  });
  document.querySelectorAll("[data-notify-any]").forEach((dot) => {
    const area = dot.getAttribute("data-notify-any") || "terminal";
    dot.classList.toggle("d-none", ((areas || {})[area] || []).length === 0);
  });
}

function projectScopes(dot) {
  const named = (dot.getAttribute("data-notify-projects") || "").split(" ").filter(Boolean);
  if (named.length > 0) return named.map((id) => document.getElementById(id)).filter(Boolean);
  const scope = dot.closest("[data-project-name]");
  return scope ? [scope] : [];
}

function targetURL(notification) {
  return notification.url || "/coders/" + encodeURIComponent(notification.targetId);
}

// openUrl follows a notification URL boosted, the hard navigation stays the
// fallback. An assistant entry names the conversation's page and the answer
// in the fragment, which the page lands on itself.
function openUrl(url) {
  if (window.app?.navigate) window.app.navigate(url);
  else window.location.href = url;
}

function openTarget(notification) {
  postForm(channel.readUrl, { id: notification.id })
    .catch(() => {})
    .finally(() => openUrl(targetURL(notification)));
}

// pe.js boosts every anchor and does not look at a consumed click, so an
// entry click would navigate twice, the raw href racing the read post.
// Cancelling pe:click leaves the click to openTarget alone.
window.addEventListener("pe:click", (event) => {
  if (event.detail.a.closest("a[data-notify-id]")) event.preventDefault();
});

// A push notification click is handed over by the service worker as a message
// with a reply port, see sw.js, because the consumed assistant query is
// stripped from the address and no window matches the notification URL. The
// ack on the port tells the worker the page took it, a page that stays
// silent is driven by client.navigate instead.
navigator.serviceWorker?.addEventListener("message", (event) => {
  const data = event.data;
  if (!data || data.type !== "open-url" || !data.url) return;
  event.ports[0]?.postMessage(true);
  openUrl(data.url);
});

// shownTargets returns every id the page renders visibly, active or not, but
// only while the window has focus. A pane on screen in the focused window
// counts as seen: it auto-reads (reconcileOwnTarget), so it never toasts,
// jingles, badges or pushes, on a solo page and on a split alike. A visible
// but unfocused window (the browser behind another app on the desktop) counts
// as away, its news rings and pushes. What an inactive split pane keeps is
// the device-local changed dot (markChanged) until it is activated. The
// pathname match stays as the fallback for pages without islands. A page that
// still holds the key a coder was started under shows the id it took since.
function shownTargets() {
  if (!windowSeen()) return [];
  const shown = [...document.querySelectorAll("terminal-attach[terminal-id]")]
    .filter((el) => el.offsetParent !== null)
    .map((el) => el.getAttribute("terminal-id"))
    .filter(Boolean);
  // An assistant on screen counts like a pane, and only the one that is on
  // screen: the others keep their news, which is what makes the list column's
  // own marks mean something.
  shown.push(...[...document.querySelectorAll("dc-assistant[assistant-id]")]
    .filter((el) => el.offsetParent !== null)
    .map((el) => el.getAttribute("assistant-id"))
    .filter(Boolean));
  shown.push(...[...document.querySelectorAll("dc-trigger-history[target-id]")].map((el) => el.getAttribute("target-id")));
  if (!shown.length) {
    const match = window.location.pathname.match(/^\/(?:coders|shells)\/([^/]+)$/);
    if (match) shown.push(decodeURIComponent(match[1]));
  }
  return shown.flatMap((id) => channel.moved.has(id) ? [id, channel.moved.get(id)] : [id]);
}

// Unread news for a target whose page is visibly open is news the user is
// already looking at: mark the whole target read quietly. Runs on every
// event including the initial one, so a page frozen in the background (a
// locked phone) reconciles itself right after its SSE stream reconnects, and
// again when the tab becomes visible. A split view page reconciles every
// member it shows.
let markingOwn = false;
function reconcileOwnTarget(targets) {
  if (markingOwn) return;
  const unread = targets || [];
  const own = shownTargets().filter((id) => unread.includes(id));
  if (!own.length) return;
  markChanged(own);
  markingOwn = true;
  Promise.allSettled(own.map((id) => postForm(channel.readUrl, { target: id })))
    .finally(() => { markingOwn = false; });
}

// markChanged keeps the split page's orientation hint: news that is being
// auto-read because its pane is on screen still paints the changed dot on an
// inactive pane's head until that pane is activated. Client-side only, it
// never counts into any badge and never pushes.
function markChanged(ids) {
  ids.forEach((id) => {
    const island = document.querySelector(`terminal-attach[terminal-id="${CSS.escape(id)}"]`);
    if (!island || island.hasAttribute("active")) return;
    document.querySelectorAll(`[data-pane-head] [data-notify-target="${CSS.escape(id)}"]`)
      .forEach((icon) => icon.classList.add("changed"));
  });
}

// The whole notification (badge, title counter, list dots, toast, jingle)
// waits out a short grace period before it shows.
//
// Why: the server pushes a new unread event to every connected tab and device
// at once. When one tab has the target's own page open and visible, that tab
// marks the news read automatically, but that is a round trip (POST, then a
// read event back to everyone). Without the delay every other tab would have
// already bumped its badge, popped a toast and rung the jingle for news the
// user is, in that moment, actively looking at somewhere else. The grace
// window lets the read land first, so the news that was seen surfaces nowhere.
// The price we accepted: every notification appears about 0.75s later, even
// when nobody is looking, which is imperceptible for "coder done" or "command
// finished" and worth it to stop a phone ringing for a target open on the
// desktop.
const EMPTY = "Nothing yet. News of coders, shells and assistants shows up here.";
const graceDelay = 750;

let shownToastTarget = null;
let shownToastHandle = null;

// A toast for a target that got read on another device is handled news:
// take it down instead of letting the timer run out.
function dismissReadToast(unreadTargets) {
  if (!shownToastTarget) return;
  if ((unreadTargets || []).includes(shownToastTarget)) return;
  shownToastTarget = null;
  shownToastHandle?.close();
  shownToastHandle = null;
}

function toast(added) {
  playNotification().catch(() => {});

  let detail;
  if (added.detail) {
    detail = document.createElement("div");
    detail.className = "text-secondary small text-start text-break";
    detail.textContent = added.detail;
  } else if (added.project) {
    detail = document.createElement("div");
    detail.className = "text-secondary small text-start text-break";
    const folder = document.createElement("i");
    folder.className = "ti ti-folder me-1";
    detail.append(folder, document.createTextNode(added.project));
  }

  shownToastTarget = added.targetId;
  shownToastHandle = showToast({
    icon: added.failed ? "error" : "info",
    title: added.title || `Something new in "${added.targetName}".`,
    detail: detail,
    timer: 8000,
    onClick: () => openTarget(added),
    onHidden: () => {
      if (shownToastTarget === added.targetId) {
        shownToastTarget = null;
        shownToastHandle = null;
      }
    },
  });
}

class Notifications extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;

    this.inline = this.hasAttribute("inline");
    this.limit = Number(this.getAttribute("limit")) || 0;
    this.compact = this.hasAttribute("compact");
    if (!this.inline && !this.querySelector(".dc-notify-bell")) {
      this.innerHTML = `
      <div class="dropdown">
        <button type="button" class="btn btn-icon dc-notify-bell" data-bs-toggle="dropdown" data-bs-auto-close="outside" aria-label="Notifications">
          <i class="ti ti-bell fs-2"></i>
          <span class="dc-notify-badge d-none" aria-hidden="true">0</span>
        </button>
        <div class="dropdown-menu dropdown-menu-end dc-notify-menu">
          <div class="d-flex align-items-center gap-2 px-3 py-2 border-bottom">
            <span class="fw-bold">Notifications</span>
            <button type="button" class="btn btn-link btn-sm ms-auto p-0 dc-notify-read-all">Mark all read</button>
          </div>
          <div class="list-group list-group-flush dc-notify-list"></div>
        </div>
      </div>`;
    }

    this.bell = this.querySelector(".dc-notify-bell");
    this.badge = this.querySelector(".dc-notify-badge");
    this.menu = this.querySelector(".dc-notify-menu");
    this.list = this.querySelector(".dc-notify-list");
    if (!this.inline) this.renderEmpty(EMPTY);

    this.listener = (state) => this.apply(state);
    channel.addListener(this.listener, this.getAttribute("read-url"));
    // A boosted pe.js navigation swaps the body for server HTML whose badge,
    // title counter and news dots are in their defaults, and the app-wide
    // stream deliberately does not reconnect (no fresh snapshot). This element
    // remounts on every swap, so re-apply the channel's known state here.
    if (channel.unread !== null) channel.render();

    this.addEventListener("show.bs.dropdown", () => this.refresh(), { signal });
    if (this.inline && this.seed) this.renderList(this.seed.notifications || []);
    else if (this.inline) this.queueRefresh();

    this.querySelector(".dc-notify-read-all")?.addEventListener("click", () => {
      postForm(channel.readUrl, { all: "1" })
        .catch(() => {})
        .finally(() => this.refresh());
    }, { signal });

    this.list.addEventListener("click", (event) => {
      const item = event.target.closest("a[data-notify-id]");
      if (!item) return;
      event.preventDefault();
      // The menu closes itself before the page swaps.
      if (window.bootstrap && this.bell) window.bootstrap.Dropdown.getOrCreateInstance(this.bell).hide();
      openTarget({ id: item.dataset.notifyId, targetId: item.dataset.notifyTarget, url: item.getAttribute("href") });
    }, { signal });
  }

  disconnectedCallback() {
    channel.removeListener(this.listener);
    this.ac?.abort();
    this.ac = null;
  }

  apply(state) {
    // An inline list only stands while its sheet is open, so it follows every
    // move of the channel.
    if (this.inline) {
      this.queueRefresh();
      return;
    }
    const unread = state.unread || 0;
    this.badge.textContent = unread > 99 ? "99+" : String(unread);
    this.badge.classList.toggle("d-none", unread === 0);
    if (state.pulse) {
      this.bell.classList.remove("dc-notify-ring");
      void this.bell.offsetWidth;
      this.bell.classList.add("dc-notify-ring");
    }
    if (this.menu.classList.contains("show")) this.refresh();
  }

  // queueRefresh folds the pulls a mount asks for in one go (the listener's
  // first call, the channel's re-render, the mount itself) into one.
  queueRefresh() {
    if (this.refreshQueued) return;
    this.refreshQueued = true;
    queueMicrotask(() => {
      this.refreshQueued = false;
      if (this.ac) this.refresh();
    });
  }

  refresh() {
    const listUrl = this.getAttribute("list-url") || "/notifications";
    getJSON(listUrl)
      .then((data) => this.renderList(data.notifications || []))
      .catch(() => this.renderEmpty("Could not load notifications."));
  }

  renderEmpty(text) {
    const empty = document.createElement("div");
    empty.className = "text-center text-secondary py-4 px-3";
    const icon = document.createElement("i");
    icon.className = "ti ti-bell-off fs-1 d-block mb-2";
    const label = document.createElement("div");
    label.textContent = text;
    empty.append(icon, label);
    this.list.replaceChildren(empty);
  }

  renderList(items) {
    if (!items.length) {
      this.renderEmpty(EMPTY);
      return;
    }
    const shown = this.limit > 0 ? items.slice(0, this.limit) : items;
    this.list.replaceChildren(...shown.map((n) => this.renderItem(n)));
  }

  renderItem(n) {
    if (this.compact) return this.renderLine(n);
    const item = document.createElement("a");
    item.href = targetURL(n);
    item.dataset.notifyId = n.id;
    item.dataset.notifyTarget = n.targetId;
    item.className = "list-group-item list-group-item-action d-flex align-items-start gap-3 dc-notify-item" + (n.read ? "" : " dc-notify-unread");

    const icon = document.createElement("i");
    icon.className = `ti ti-bell-ringing ${n.failed ? "text-danger" : "text-primary"} fs-2 dc-notify-icon`;
    icon.setAttribute("aria-hidden", "true");

    const body = document.createElement("div");
    body.className = "d-flex flex-column min-w-0 flex-fill";

    const name = document.createElement("span");
    name.className = "text-truncate";
    name.textContent = n.title || n.targetName;
    body.append(name);
    if (n.detail) {
      const detail = document.createElement("span");
      detail.className = "text-secondary small text-break";
      detail.textContent = n.detail;
      body.append(detail);
    } else if (n.project) {
      const project = document.createElement("span");
      project.className = "text-secondary small text-truncate";
      const folder = document.createElement("i");
      folder.className = "ti ti-folder me-1";
      project.append(folder, document.createTextNode(n.project));
      body.append(project);
    }

    const time = document.createElement("dc-time");
    time.className = "d-block text-secondary small mt-1";
    time.setAttribute("datetime", n.createdAt);
    time.setAttribute("relative", "");

    body.append(time);
    item.append(icon, body);

    if (!n.read) {
      const dot = document.createElement("span");
      dot.className = "status-dot status-dot-animated bg-blue mt-2 flex-shrink-0";
      const said = document.createElement("span");
      said.className = "visually-hidden";
      said.textContent = "unread";
      item.append(dot, said);
    }
    return item;
  }

  // renderLine is the Cockpit sheet's row: title, source and age on one
  // line, the text cut where it runs out and whole in the tooltip.
  renderLine(n) {
    const item = document.createElement("a");
    item.href = targetURL(n);
    item.dataset.notifyId = n.id;
    item.dataset.notifyTarget = n.targetId;
    item.className = "list-group-item list-group-item-action d-flex align-items-center gap-2 py-2 small dc-notify-item" + (n.read ? "" : " dc-notify-unread");

    const icon = document.createElement("i");
    icon.className = `ti ti-bell-ringing ${n.failed ? "text-danger" : "text-primary"} dc-notify-icon`;
    icon.setAttribute("aria-hidden", "true");

    const text = document.createElement("span");
    text.className = "text-truncate flex-fill";
    const title = n.title || n.targetName;
    const source = n.detail || n.project || "";
    text.textContent = title;
    if (source) {
      const rest = document.createElement("span");
      rest.className = "text-secondary";
      rest.textContent = ` · ${source}`;
      text.append(rest);
    }
    item.title = source ? `${title} · ${source}` : title;

    const time = document.createElement("dc-time");
    time.className = "text-secondary text-nowrap";
    time.setAttribute("datetime", n.createdAt);
    time.setAttribute("relative", "");

    item.append(icon, text, time);
    if (!n.read) {
      const dot = document.createElement("span");
      dot.className = "status-dot status-dot-animated bg-blue flex-shrink-0";
      const said = document.createElement("span");
      said.className = "visually-hidden";
      said.textContent = "unread";
      item.append(dot, said);
    }
    return item;
  }
}

customElements.define("dc-notifications", Notifications);

const missedNotifications = latestServerEvent("notifications");
if (missedNotifications) channel.receive(missedNotifications);
const missedReviews = latestServerEvent("backupreviews");
if (missedReviews) {
  adoptRendered();
  reviews = Number(missedReviews.count) || 0;
  paintReviews();
  paintCockpit();
}
const missedSetup = latestServerEvent("setup");
if (missedSetup) {
  adoptRendered();
  setupOpen = Number(missedSetup.open) || 0;
  paintSetup();
  paintCockpit();
}
