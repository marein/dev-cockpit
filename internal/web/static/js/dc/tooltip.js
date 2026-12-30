import { LONG_PRESS } from "@dc/contextmenu";
import { el as make } from "@dc/dom";
import { isMac } from "@dc/terminal-keys";

// The cockpit's one tooltip. The browser's own title tooltip comes late, never
// on keyboard focus and never on touch, so every title and the aria-label of
// an icon only control is shown here instead: 300ms after a mouse rests on it,
// at once on keyboard focus, after a held finger on touch. The text is the
// element's aria-label, its title where that says more, and the shortcut from
// aria-keyshortcuts or a trailing "(Ctrl+K)" in the title. While a pointer
// shows for a resting mouse the element's title is emptied, so the browser
// shows nothing of its own, and put back when the pointer leaves; a title the
// page writes meanwhile is taken over. As with the browser's own, a click
// keeps the tip away until the pointer leaves the element.

const TIP_ID = "dc-tip";
const HOVER_DELAY = 300;
// A held row opens its menu and no tip.
const HOLD_DELAY = LONG_PRESS + 50;
const HOLD_SHOWN = 1500;
const WARM = 300;
const CONTROL = "button, a[href], summary, [role=button], [role=tab], [role=menuitem], dc-head-fold";

let node = null;
let shownFor = null;
let shownHow = "";
let pending = null;
let borrowed = null;
let described = null;
let timer = 0;
let hideTimer = 0;
let watch = 0;
let lastHidden = 0;
let hold = null;
let swallowClickUntil = 0;
let quiet = null;
let rest = null;
const titles = new MutationObserver(() => {
  const title = borrowed?.el.getAttribute("title");
  if (!title) return;
  borrowed.title = title;
  borrowed.el.setAttribute("title", "");
  show(borrowed.el, "hover");
});

const hasText = (el) => el.textContent.trim() !== "";
const iconControl = (el) => el.matches(CONTROL) && el.hasAttribute("aria-label") && !hasText(el);

function titleOf(el) {
  if (borrowed?.el === el) return borrowed.title;
  return el.getAttribute("title") || "";
}

// targetOf is the element a tip would speak for: the innermost one with a
// title, or an icon only control with its aria-label.
function targetOf(start) {
  for (let el = start instanceof Element ? start : null; el && el !== document.body; el = el.parentElement) {
    if (titleOf(el).trim() || iconControl(el)) return el;
  }
  return null;
}

function keyOf(el) {
  const spec = el.getAttribute("aria-keyshortcuts");
  if (!spec) return "";
  const options = spec.split(/\s+/).filter(Boolean);
  const pick = options.find((option) => /Meta/.test(option) === isMac()) || options[0];
  return pick.replace(/Control/g, "Ctrl").replace(/Meta/g, "Cmd");
}

function textOf(el) {
  const label = (el.getAttribute("aria-label") || "").trim();
  let title = titleOf(el).trim();
  let key = keyOf(el);
  const trailing = /\s*\(([^()]+)\)$/.exec(title);
  if (trailing && /^(Ctrl|Cmd|Alt|Shift|Esc)\b/.test(trailing[1])) {
    key ||= trailing[1];
    title = title.slice(0, trailing.index).trim();
  }
  if (!label || (hasText(el) && title)) return { main: title || label, more: "", key };
  const same = !title || label.toLowerCase().includes(title.toLowerCase());
  return { main: label, more: same ? "" : title, key };
}

function borrow(el) {
  if (!el.getAttribute("title")) return;
  borrowed = { el, title: el.getAttribute("title") };
  el.setAttribute("title", "");
  titles.observe(el, { attributes: true, attributeFilter: ["title"] });
}

function giveBack() {
  if (!borrowed) return;
  titles.disconnect();
  const { el, title } = borrowed;
  borrowed = null;
  if (el.getAttribute("title") === "") el.setAttribute("title", title);
}

function tipNode() {
  if (node?.isConnected) return node;
  node = make("div", { id: TIP_ID, class: "dc-tip", popover: "manual", role: "tooltip" });
  document.body.appendChild(node);
  node.showPopover();
  return node;
}

// The tip describes its element while it shows, unless it only repeats the
// name a screen reader reads anyway.
function describe(el) {
  undescribe();
  if (node.textContent === (el.getAttribute("aria-label") || "").trim()) return;
  described = el;
  el.setAttribute("aria-describedby", [el.getAttribute("aria-describedby"), TIP_ID].filter(Boolean).join(" "));
}

function undescribe() {
  if (!described) return;
  const others = (described.getAttribute("aria-describedby") || "").split(/\s+/).filter((id) => id && id !== TIP_ID);
  if (others.length) described.setAttribute("aria-describedby", others.join(" "));
  else described.removeAttribute("aria-describedby");
  described = null;
}

// withoutTip reads the page as it is without what a shown tip wrote onto its
// element, for a refresh that compares live markup with a fresh render.
export function withoutTip(read) {
  const from = borrowed?.el;
  const about = described;
  giveBack();
  undescribe();
  const result = read();
  if (from) borrow(from);
  if (about) describe(about);
  return result;
}

function place(tip, el) {
  const at = el.getBoundingClientRect();
  const gap = 6;
  const margin = 4;
  const { offsetWidth: width, offsetHeight: height } = tip;
  let top = at.bottom + gap;
  if (top + height > window.innerHeight - margin && at.top - gap - height >= margin) top = at.top - gap - height;
  const left = Math.min(Math.max(at.left + at.width / 2 - width / 2, margin), window.innerWidth - width - margin);
  tip.style.left = `${Math.round(left)}px`;
  tip.style.top = `${Math.round(Math.max(top, margin))}px`;
}

function show(el, how) {
  clearTimeout(timer);
  pending = null;
  if (!el.isConnected) return;
  const { main, more, key } = textOf(el);
  if (!main) return;
  const tip = tipNode();
  tip.replaceChildren(make("div", { class: "dc-tip-main" }, main, key ? make("kbd", {}, key) : null));
  if (more) tip.append(make("div", { class: "dc-tip-more" }, more));
  shownHow = how;
  if (how === "hover") borrow(el);
  describe(el);
  place(tip, el);
  shownFor = el;
  clearInterval(watch);
  watch = setInterval(() => {
    if (!shownFor?.isConnected || !shownFor.getClientRects().length) hide();
  }, 250);
}

function hide(left = false) {
  clearTimeout(timer);
  clearTimeout(hideTimer);
  clearInterval(watch);
  pending = null;
  if (shownFor && left) lastHidden = Date.now();
  shownFor = null;
  shownHow = "";
  node?.remove();
  undescribe();
  giveBack();
}

function hoverOn(el) {
  if (el === shownFor || el === pending || el === quiet) return;
  hide(true);
  pending = el;
  const delay = Date.now() - lastHidden < WARM ? 0 : HOVER_DELAY;
  timer = setTimeout(() => show(el, "hover"), delay);
}

function dropHold() {
  clearTimeout(hold?.timer);
  hold = null;
}

function holdStart(event) {
  dropHold();
  swallowClickUntil = 0;
  if (event.touches.length !== 1) return;
  const el = targetOf(event.target);
  if (!el || !iconControl(el) || el.closest("[data-own-hold]")) return;
  const touch = event.touches[0];
  hold = {
    el,
    x: touch.clientX,
    y: touch.clientY,
    shown: false,
    timer: setTimeout(() => {
      if (document.querySelector(".dc-context-menu")) return;
      hold.shown = true;
      show(el, "touch");
    }, HOLD_DELAY),
  };
}

function holdEnd(event) {
  if (!hold) return;
  const { shown } = hold;
  dropHold();
  if (!shown) return;
  if (event.type === "touchend") {
    if (event.cancelable) event.preventDefault();
    swallowClickUntil = Date.now() + 500;
  }
  clearTimeout(hideTimer);
  hideTimer = setTimeout(hide, HOLD_SHOWN);
}

// installTooltips wires the document once; app.js calls it.
export function installTooltips() {
  const capture = { capture: true, passive: true };
  // A move, not pointerover, asks for a tip: content that comes under a
  // resting pointer (a reload, a swap, a panel opening) fires pointerover too.
  document.addEventListener("pointermove", (event) => {
    if (event.pointerType === "touch") return;
    if (rest?.x === event.clientX && rest?.y === event.clientY) return;
    rest = { x: event.clientX, y: event.clientY };
    const el = targetOf(event.target);
    if (el) hoverOn(el);
  }, capture);
  document.addEventListener("pointerout", (event) => {
    if (event.pointerType === "touch") return;
    const stays = (el) => event.relatedTarget instanceof Node && el.contains(event.relatedTarget);
    if (quiet && !stays(quiet)) quiet = null;
    const el = shownFor || pending;
    if (el && !stays(el)) hide(true);
  }, capture);
  document.addEventListener("pointerdown", (event) => {
    if (event.pointerType !== "touch") quiet = targetOf(event.target);
    if (event.pointerType !== "touch" || !hold?.shown) hide();
  }, capture);
  document.addEventListener("focusin", (event) => {
    const el = targetOf(event.target);
    if (el !== event.target || el === quiet || !el.matches(":focus-visible")) return;
    hide();
    show(el, "focus");
  }, capture);
  document.addEventListener("focusout", (event) => {
    if (event.target === shownFor) hide();
  }, capture);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Tab") quiet = null;
    if (["Escape", "Enter", " "].includes(event.key) || shownHow === "hover") hide();
  }, capture);
  document.addEventListener("touchstart", holdStart, capture);
  document.addEventListener("touchmove", (event) => {
    const touch = event.touches[0];
    if (hold && touch && Math.hypot(touch.clientX - hold.x, touch.clientY - hold.y) > 10) {
      if (hold.shown) hide();
      dropHold();
    }
  }, capture);
  document.addEventListener("touchend", holdEnd, { capture: true, passive: false });
  document.addEventListener("touchcancel", holdEnd, capture);
  // A held control answers with its tip, never with its own click or the
  // browser's menu for a link.
  document.addEventListener("click", (event) => {
    if (Date.now() > swallowClickUntil) return;
    swallowClickUntil = 0;
    event.preventDefault();
    event.stopPropagation();
  }, { capture: true });
  document.addEventListener("contextmenu", (event) => {
    if (hold && hold.el.matches("a[href]")) event.preventDefault();
  }, { capture: true });
  document.addEventListener("scroll", (event) => {
    if (shownFor && (event.target === document || event.target.contains?.(shownFor))) hide();
  }, capture);
  window.addEventListener("resize", () => hide());
  window.addEventListener("blur", () => hide());
  document.addEventListener("dc:navigated", () => hide());
}
