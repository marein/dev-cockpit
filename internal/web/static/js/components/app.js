import { confirmForm, isVisible as dialogVisible } from "@dc/dialog";
import { notifyError } from "@dc/toast";
import "@dc/theme";
import "@dc/chat-code";
import { watchCtx, initCtxLayout } from "@dc/ctx";
import { syncAnimations } from "@dc/dom";
import { measureServerClock } from "@dc/clock";
import { rowsOf, focusRow, focusFollowsPointer, openedByKeyboard } from "@dc/contextmenu";
import { openFileLink } from "@dc/termlinks";
import { installTooltips } from "@dc/tooltip";

// The glue around pe.js: a lazy custom element loader, the loading bar and the
// pe:* hooks. Every page is server rendered HTML, custom elements enhance it.

// The browser extension acts in no tab of an origin with this mark, so an
// assistant never reaches the owner's session there, also not through a
// fragment or a JSON answer that carries no page of the cockpit.
try {
  window.localStorage.setItem("dc-cockpit", "1");
} catch {}

// A dialog is not an outside click. Every dropdown that stays open on one
// (data-bs-auto-close="outside") would otherwise lose its menu the moment a
// confirm is answered: the dialog renders outside the menu, so the click that
// dismisses it reads as a click elsewhere on the page. Bootstrap's events
// bubble, so one listener holds every dropdown open while a dialog stands,
// instead of each surface tracking its own dialogs.
document.addEventListener("hide.bs.dropdown", (event) => {
  if (dialogVisible()) event.preventDefault();
});

document.addEventListener("show.bs.dropdown", (event) => {
  const dropdown = dropdownOf(event.target);
  if (dropdown) fitDropdown(dropdown.toggle, dropdown.menu);
});

document.addEventListener("shown.bs.dropdown", (event) => {
  const dropdown = dropdownOf(event.target);
  if (!dropdown) return;
  const { toggle, menu } = dropdown;
  const ac = new AbortController();
  event.target.addEventListener("hidden.bs.dropdown", () => {
    ac.abort();
    menu.style.removeProperty("--dc-dropdown-room");
  }, { once: true, signal: ac.signal });
  window.addEventListener("resize", () => fitDropdown(toggle, menu), { signal: ac.signal });
  if (menu.hasAttribute("data-own-selection")) return;
  menu.scrollTop = 0;
  focusFollowsPointer(menu, toggle, { signal: ac.signal });
  if (!openedByKeyboard() || menu.contains(document.activeElement)) return;
  const row = rowsOf(menu).find((item) => item.offsetParent);
  if (row) focusRow(menu, row);
});

// Cap every scrolling Bootstrap dropdown to the larger vertical room beside its
// toggle before Popper places it, so it scrolls inside itself instead of
// expanding an ancestor scroller or running past the viewport.
function fitDropdown(toggle, menu) {
  if (getComputedStyle(menu).overflowY === "hidden") return;
  const bounds = dropdownBounds(toggle, menu);
  const at = toggle.getBoundingClientRect();
  const span = bounds.bottom - bounds.top;
  const avail = toggle.closest(".dropend, .dropstart")
    ? span
    : Math.max(at.top - bounds.top, bounds.bottom - at.bottom);
  const room = Math.max(0, Math.min(Math.floor(avail), Math.floor(span)));
  menu.style.setProperty("--dc-dropdown-room", `${room}px`);
}

function dropdownBounds(toggle, menu) {
  let top = 0;
  let bottom = window.innerHeight;
  const cfg = toggle.getAttribute("data-bs-popper-config");
  if (!cfg || !cfg.includes('"fixed"')) {
    for (let el = menu.parentElement; el && el !== document.body && el !== document.documentElement; el = el.parentElement) {
      const ov = getComputedStyle(el).overflowY;
      if (ov === "hidden" || ov === "clip" || ov === "auto" || ov === "scroll") {
        const r = el.getBoundingClientRect();
        top = Math.max(top, r.top);
        bottom = Math.min(bottom, r.bottom);
      }
    }
  }
  return { top, bottom };
}

function dropdownOf(target) {
  if (!(target instanceof Element)) return null;
  const toggle = target.matches('[data-bs-toggle="dropdown"]') ? target : target.querySelector('[data-bs-toggle="dropdown"]');
  if (!toggle) return null;
  const isMenu = (node) => node?.classList.contains("dropdown-menu");
  const menu = [toggle.nextElementSibling, toggle.previousElementSibling].find(isMenu)
    ?? toggle.parentElement?.querySelector(".dropdown-menu");
  return menu ? { toggle, menu } : null;
}

const bootBuild = buildId(document);

window.app = {
  navigate: (url) => (top.location.href = url),
  loadElements: (node) => Promise.allSettled([...node.querySelectorAll(":not(:defined)")]
    .filter((n) => !customElements.get(n.localName))
    .map((n) => import(n.localName))),
  showProgress(delay) {
    document.querySelector(".dc-page-progress")?.remove();
    const progress = document.createElement("div");
    progress.classList.add("dc-page-progress");
    const timeout = setTimeout(() => document.head.after(progress), delay ?? 250);
    return () => clearTimeout(timeout) || progress.classList.add("dc-page-progress--finish");
  },
  peInit() {
    if (!window.pe) return window.addEventListener("pe:init", window.app.peInit);
    window.app.navigate = window.pe.navigate;
    window.pe.selectSource = window.pe.selectTarget = (d) => d.querySelector("[data-page-content]");
  },
};

function buildId(doc) {
  return doc.querySelector('meta[name="dc-build"]')?.getAttribute("content") || "";
}

// The head is never swapped, so a redeploy leaves the tab on stale assets. Detect
// a build id mismatch while parsing, then reload in the succeed hook, which runs
// after pe.js pushed the response url, so a boosted form lands on its result page
// instead of back on the form.
function buildChanged(dom) {
  const build = buildId(dom);
  return Boolean(bootBuild && build && build !== bootBuild);
}

function syncJingle(dom) {
  const fresh = dom.querySelector('meta[name="dc-jingle"]');
  const meta = document.querySelector('meta[name="dc-jingle"]');
  if (fresh && meta) meta.setAttribute("content", fresh.getAttribute("content") || "");
}

window.app.peInit();
installTooltips();

// The phone has no list column on the page: [data-ctx-area] (the tab bar's
// Projects, Terminals, Assistants and Cockpit, the Cockpit sheet's Triggers, the
// way back in a trigger's head and the Terminals button in a terminal's head)
// opens the area's column as a sheet instead. A row in the sheet navigates and the
// sheet closes with it.
document.addEventListener("click", (event) => {
  const trigger = event.target instanceof Element && event.target.closest("[data-ctx-area]");
  if (!trigger) return;
  event.preventDefault();
  const area = trigger.getAttribute("data-ctx-area");
  const toggle = () => {
    const sheet = document.querySelector("dc-ctx-sheet");
    if (!sheet || typeof sheet.open !== "function") return;
    if (!sheet.hidden && sheet.area === area) sheet.close();
    else void sheet.open(area, trigger);
  };
  if (customElements.get("dc-ctx-sheet")) toggle();
  else void customElements.whenDefined("dc-ctx-sheet").then(toggle);
});

// data-no-pe opts a link or form out of boosting into a native load. A file
// link opens through openFileLink, in place when the page is its editor, also
// inside data-no-pe.
window.addEventListener("pe:click", (e) => (e.detail.a.closest("[data-no-pe]") || e.detail.a.hasAttribute("data-file-link")) && e.preventDefault());
document.addEventListener("click", (event) => {
  const link = event.target instanceof Element && event.target.closest("a[data-file-link]");
  if (!link || event.defaultPrevented) return;
  event.preventDefault();
  openFileLink(link.href, event);
});
document.addEventListener("click", (event) => {
  const link = event.target instanceof Element && event.target.closest("a[data-chat-file-open], a[data-chat-file-gone]");
  if (!link || event.defaultPrevented || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  event.preventDefault();
  if (link.hasAttribute("aria-busy")) return;
  link.setAttribute("aria-busy", "true");
  import("@dc/chat-files")
    .then(({ openChatFile }) => openChatFile(link))
    .catch((err) => notifyError(err?.message || "The file could not be opened."))
    .finally(() => link.removeAttribute("aria-busy"));
});
window.addEventListener("pe:submit", (e) => e.detail.form.closest("[data-no-pe]") && e.preventDefault());

// The work surface is the column that scrolls, never the page, so a move
// from one terminal to the next carries the column's scroll position over
// into the fresh body instead of landing at the top of the strip.
const isAttachPath = (path) => /^\/(coders|shells|splits)\/(?!new$)[^/]+$/.test(path);
// The fresh terminal has no rows until it renders, so the column is held at
// the old height for a moment, or the position would clamp to the top.
const keepScroll = (detail) => {
  const scroller = document.querySelector(".dc-work-body");
  const top = scroller ? scroller.scrollTop : 0;
  const height = scroller ? scroller.scrollHeight : 0;
  detail.succeed.push(() => {
    const next = document.querySelector(".dc-work-body");
    if (!next) return;
    const page = next.querySelector(".attach-page");
    if (page) {
      page.style.minHeight = `${height}px`;
      setTimeout(() => { page.style.minHeight = ""; }, 2000);
    }
    next.scrollTop = top;
  });
};

const showActiveWorkTab = () => {
  document.querySelectorAll(".dc-work-tabs").forEach((nav) => {
    const tab = nav.querySelector(".nav-link.active");
    if (!tab || nav.scrollWidth <= nav.clientWidth) return;
    const box = nav.getBoundingClientRect();
    const at = tab.getBoundingClientRect();
    if (at.left >= box.left && at.right <= box.right) return;
    nav.scrollLeft += at.left + at.width / 2 - (box.left + box.width / 2);
  });
};

if (document.querySelector(".dc-app")) {
  void watchCtx();
  initCtxLayout();
  showActiveWorkTab();
  // Chromium does not scroll to the fragment again on a reload.
  if (window.location.pathname === "/docs") document.getElementById(window.location.hash.slice(1))?.scrollIntoView();
  void measureServerClock().then(() => syncAnimations(document));
}
window.addEventListener("dc:navigated", initCtxLayout);
window.addEventListener("dc:navigated", showActiveWorkTab);
window.addEventListener("dc:navigated", () => syncAnimations(document));
syncAnimations(document);

window.addEventListener("pe:navigate", (e) => {
  if (isAttachPath(window.location.pathname) && isAttachPath(new URL(e.detail.url, window.location.origin).pathname)) {
    keepScroll(e.detail);
  }
});

window.addEventListener("pe:form", (e) => {
  if (isAttachPath(window.location.pathname)
    && /^\/coders\/[^/]+\/resume$/.test(new URL(e.detail.form.action, window.location.origin).pathname)) {
    keepScroll(e.detail);
  }
});

// After a post pe.js scrolls to the form's id, which hides the message at the
// top of the work body.
const showPageFlash = () => {
  const flash = document.querySelector(".dc-work-body > .alert-dismissible:first-child");
  if (flash) flash.parentElement.scrollTop = 0;
};

const closeOpenModals = () => {
  document.querySelectorAll(".modal.show").forEach((modal) => window.bootstrap?.Modal.getInstance(modal)?.hide());
};
const dropModalOverlay = () => {
  document.querySelectorAll(".modal-backdrop").forEach((backdrop) => backdrop.remove());
  document.body.classList.remove("modal-open");
  document.body.style.removeProperty("overflow");
  document.body.style.removeProperty("padding-right");
};

window.addEventListener("pe:navigate", (e) => {
  let stale = false;
  closeOpenModals();
  e.detail.succeed.push(dropModalOverlay);
  e.detail.parsed.push((dom) => { stale = buildChanged(dom); syncJingle(dom); if (!stale) window.app.loadElements(dom); });
  e.detail.succeed.push(() => { if (stale) location.reload(); });
  e.detail.succeed.push(() => window.dispatchEvent(new CustomEvent("dc:navigated")));
  e.detail.catch.push((err) => err?.name !== "AbortError" && notifyError("Could not load the page."));
  e.detail.finally.push(window.app.showProgress(0));
});

window.addEventListener("pe:include", (e) => {
  e.detail.parsed.push((dom) => window.app.loadElements(dom));
});

window.addEventListener("pe:form", (e) => {
  const buttons = [...e.detail.form.querySelectorAll("button")];
  // The loading look belongs to something styled as a button: it paints the
  // label transparent and puts a spinner in the element's own box. On anything
  // else (a chip, an icon in a row) that leaves an empty shape with a spinner
  // wherever the nearest positioned ancestor is, so those only go dead and the
  // surface they sit on shows the wait.
  buttons.forEach((b) => { b.disabled = true; if (b.classList.contains("btn")) b.classList.add("btn-loading"); });
  let stale = false;
  closeOpenModals();
  e.detail.succeed.push(dropModalOverlay, showPageFlash);
  e.detail.parsed.push((dom) => { stale = buildChanged(dom); syncJingle(dom); if (!stale) window.app.loadElements(dom); });
  e.detail.succeed.push(() => { if (stale) location.reload(); });
  e.detail.succeed.push(() => window.dispatchEvent(new CustomEvent("dc:navigated")));
  e.detail.catch.push((err) => err?.name !== "AbortError" && notifyError("Could not submit, the connection failed or was cut off."));
  e.detail.finally.push(window.app.showProgress(0));
  e.detail.finally.push(() => buttons.forEach((b) => { b.disabled = false; b.classList.remove("btn-loading"); }));
});

// data-confirm forms confirm first, then submit through pe.js (native when
// opted out).
document.addEventListener("submit", async (event) => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement) || !form.dataset.confirm) return;
  if (form.dataset.ajaxDelete !== undefined || form.dataset.ajaxRefresh !== undefined) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (!(await confirmForm(form))) return;
  if (form.closest("[data-no-pe]")) form.submit();
  else window.pe.submit(form);
}, true);

await window.app.loadElements(document.body).finally(window.app.showProgress());
