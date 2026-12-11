import { syncAnimations } from "@dc/dom";
import { get, set, remove } from "@dc/store";

const MIN_CTX_WIDTH = 200;
const pageArea = () => document.querySelector(".dc-app")?.dataset.area || "";
export const areaKey = (kind, area = pageArea()) => `dc-ctx-${kind}:${area}`;
const clampWidth = (px) => Math.round(Math.min(Math.max(px, MIN_CTX_WIDTH), Math.max(MIN_CTX_WIDTH, window.innerWidth * 0.5)));
const applyWidth = (app, prop, px) => {
  if (px > 0) app.style.setProperty(prop, `${clampWidth(px)}px`);
  else app.style.removeProperty(prop);
};

function resizable(app, box, handle, { prop, kind, fromRight = false }) {
  applyWidth(app, prop, parseInt(get(areaKey(kind), "0"), 10) || 0);
  if (!handle) return;
  let dragging = false;
  let width = 0;
  let timer = null;
  const saveWidth = () => {
    timer = null;
    if (width > 0) set(areaKey(kind), String(width));
  };
  const endDrag = () => {
    if (!dragging) return;
    dragging = false;
    handle.classList.remove("active");
    if (timer !== null) window.clearTimeout(timer);
    saveWidth();
  };
  handle.addEventListener("mousedown", (e) => e.preventDefault());
  handle.addEventListener("pointerdown", (e) => {
    dragging = true;
    width = 0;
    handle.classList.add("active");
    handle.setPointerCapture(e.pointerId);
  });
  handle.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    if (e.buttons === 0) {
      endDrag();
      return;
    }
    const rect = box.getBoundingClientRect();
    width = clampWidth(fromRight ? rect.right - e.clientX : e.clientX - rect.left);
    applyWidth(app, prop, width);
    if (timer === null) timer = window.setTimeout(saveWidth, 150);
  });
  handle.addEventListener("pointerup", endDrag);
  handle.addEventListener("pointercancel", endDrag);
  handle.addEventListener("lostpointercapture", endDrag);
  handle.addEventListener("dblclick", () => {
    applyWidth(app, prop, 0);
    remove(areaKey(kind));
  });
}

function foldable(app, box, button, { kind, folded }) {
  if (!button) return;
  app.classList.toggle(folded, get(areaKey(kind), "") !== "");
  const scroller = box.querySelector(".dc-ctx-body");
  let top = 0;
  const sync = () => {
    const open = !app.classList.contains(folded);
    const label = (open ? button.dataset.foldOpen : button.dataset.foldClosed) || "";
    button.setAttribute("aria-expanded", String(open));
    button.setAttribute("aria-label", label);
    button.title = label;
  };
  sync();
  button.addEventListener("click", () => {
    const fold = !app.classList.contains(folded);
    if (fold && scroller) top = scroller.scrollTop;
    app.classList.toggle(folded, fold);
    if (fold) set(areaKey(kind), "1");
    else remove(areaKey(kind));
    sync();
    if (fold) return;
    if (scroller && top) scroller.scrollTop = top;
    box.dispatchEvent(new CustomEvent("dc:unfolded"));
  });
}

export function initCtxLayout() {
  const app = document.querySelector(".dc-app");
  if (!app) return;
  const ctx = app.querySelector(":scope > .dc-ctx");
  if (ctx && !ctx.dataset.ctxLayout) {
    ctx.dataset.ctxLayout = "1";
    resizable(app, ctx, ctx.querySelector("[data-ctx-resize]"), { prop: "--dc-ctx-w", kind: "width" });
    foldable(app, ctx, ctx.querySelector("[data-ctx-fold]"), { kind: "fold", folded: "dc-ctx-folded" });
    const body = ctx.querySelector(".dc-ctx-body");
    if (body && ctx.hasAttribute("data-ctx-keep-scroll")) keepCtxScroll(body, pageArea());
  }
  const asideHandle = app.querySelector("[data-ctx-resize=aside]");
  const aside = asideHandle?.parentElement;
  if (aside && !aside.dataset.ctxLayout) {
    aside.dataset.ctxLayout = "1";
    resizable(app, aside, asideHandle, { prop: "--dc-aside-w", kind: "aside-width", fromRight: true });
    foldable(app, aside, aside.querySelector("[data-ctx-fold=aside]"), { kind: "aside-fold", folded: "dc-aside-folded" });
  }
}

export function keepCtxScroll(body, area) {
  const key = areaKey("scroll", area);
  const top = parseInt(get(key, "0"), 10) || 0;
  if (top > 0) body.scrollTop = top;
  if (body.dataset.ctxScroll) return;
  body.dataset.ctxScroll = "1";
  let timer = null;
  body.addEventListener("scroll", () => {
    if (timer !== null) return;
    timer = window.setTimeout(() => {
      timer = null;
      if (body.isConnected) set(key, String(Math.round(body.scrollTop)));
    }, 150);
  }, { passive: true });
}

let inFlight = false;
let dirty = false;

// The area a rendered document's column belongs to. A column only ever
// replaces one of its own kind: a pull started on one page can land after a
// boosted navigation left it, and its answer describes the page that was left.
const areaOf = (root) => root.querySelector(".dc-app")?.getAttribute("data-area") || "";

export function swapCtx(doc) {
  const ctx = document.querySelector(".dc-ctx");
  const fresh = doc.querySelector(".dc-ctx");
  if (!ctx || !fresh) return;
  if (areaOf(document) !== areaOf(doc)) return;
  const title = ctx.querySelector(".dc-ctx-title");
  const freshTitle = fresh.querySelector(".dc-ctx-title");
  if (title && freshTitle && title.innerHTML !== freshTitle.innerHTML) title.replaceChildren(...freshTitle.childNodes);
  const body = ctx.querySelector(".dc-ctx-body");
  const freshBody = fresh.querySelector(".dc-ctx-body");
  if (!body || !freshBody || body.innerHTML === freshBody.innerHTML) return;
  const top = body.scrollTop;
  body.replaceChildren(...freshBody.childNodes);
  body.scrollTop = top;
  document.dispatchEvent(new CustomEvent("dc:rendered", { detail: { root: body } }));
  syncAnimations(body);
}

export async function refreshCtx() {
  if (inFlight) {
    dirty = true;
    return;
  }
  inFlight = true;
  dirty = false;
  const here = () => window.location.pathname + window.location.search;
  const asked = here();
  try {
    const response = await fetch(asked, { credentials: "same-origin", headers: { Accept: "text/html" } });
    if (!response.ok) return;
    const html = await response.text();
    if (asked !== here()) return;
    swapCtx(new DOMParser().parseFromString(html, "text/html"));
  } catch (err) {
    void err;
  } finally {
    inFlight = false;
    if (dirty) void refreshCtx();
  }
}

export async function watchCtx() {
  const { onServerEvent } = await import("@dc/events");
  onServerEvent("projects", () => {
    if (document.querySelector(".dc-ctx [data-ctx-list='projects']")) void refreshCtx();
  });
  onServerEvent("terminals", () => {
    if (document.querySelector(".dc-ctx [data-ctx-list]")) void refreshCtx();
  });
  onServerEvent("docker", () => {
    if (document.querySelector(".dc-ctx [data-ctx-list='projects']")) void refreshCtx();
  });
}
