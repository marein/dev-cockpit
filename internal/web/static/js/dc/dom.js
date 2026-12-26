import { serverNow } from "@dc/clock";

export function qs(selector, root = document) {
  return root.querySelector(selector);
}

export function qsa(selector, root = document) {
  return Array.from(root.querySelectorAll(selector));
}

export function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value == null) {
      continue;
    }
    if (key === "class" || key === "className") {
      node.className = value;
    } else if (key === "dataset" && typeof value === "object") {
      Object.assign(node.dataset, value);
    } else if (key === "style" && typeof value === "object") {
      Object.assign(node.style, value);
    } else if (key in node) {
      node[key] = value;
    } else {
      node.setAttribute(key, value);
    }
  }
  for (const child of children.flat()) {
    if (child == null) {
      continue;
    }
    node.append(child.nodeType ? child : document.createTextNode(String(child)));
  }
  return node;
}

export function syncAnimations(root) {
  if (!root || typeof root.getAnimations !== "function") return;
  const now = document.timeline.currentTime ?? 0;
  const server = serverNow();
  for (const animation of root.getAnimations({ subtree: true })) {
    if (animation.effect?.getTiming().iterations !== Infinity) continue;
    const since = Number(animation.effect.target?.dataset?.workingSince) || 0;
    animation.startTime = since ? now - Math.max(0, server - since) : 0;
  }
}

export const FLASH_MS = 1600;

// flash marks a node briefly where something just landed. The class goes off
// and on with a layout between, so a mark still running starts over. With
// since a mark that began on a node since replaced goes on where it stands.
export function flash(node, signal, since = performance.now()) {
  const done = () => {
    window.clearTimeout(node.dcFlash);
    node.classList.remove("dc-flash");
  };
  done();
  const gone = performance.now() - since;
  if (gone >= FLASH_MS) return;
  void node.offsetWidth;
  node.classList.add("dc-flash");
  for (const animation of node.getAnimations()) if (animation.animationName === "dc-flash") animation.currentTime = gone;
  node.dcFlash = window.setTimeout(done, FLASH_MS - gone);
  signal?.addEventListener("abort", done, { once: true });
}

// A key with Ctrl, Alt or Cmd, or one of these alone, is no move by keyboard.
const moves = (event) => !event.ctrlKey && !event.metaKey && !event.altKey && !["Control", "Meta", "Alt", "Shift"].includes(event.key);
let pointed = false;
window.addEventListener("pointerdown", () => { pointed = true; }, { capture: true, passive: true });
window.addEventListener("keydown", (event) => { if (moves(event)) pointed = false; }, { capture: true, passive: true });

// moveFocus gives a control the focus the page moves by itself. After a mouse or a
// finger data-focus-quiet hides it until the next key, a browser shows it there if
// words were typed into a field before.
export function moveFocus(node) {
  node.focus({ preventScroll: true });
  if (!pointed || document.activeElement !== node) return;
  const quiet = new AbortController();
  const end = () => {
    node.removeAttribute("data-focus-quiet");
    quiet.abort();
  };
  node.setAttribute("data-focus-quiet", "");
  // A window that loses the focus keeps the element active.
  node.addEventListener("blur", () => { if (document.activeElement !== node) end(); }, { signal: quiet.signal });
  window.addEventListener("keydown", (event) => { if (moves(event)) end(); }, { capture: true, passive: true, signal: quiet.signal });
}

export function markWorking(icon, since) {
  if (since > 0) icon.dataset.workingSince = since;
  else delete icon.dataset.workingSince;
  icon.classList.toggle("working", since > 0);
  syncAnimations(icon);
}

export function isModEnter(event) {
  return (event.ctrlKey || event.metaKey) && !event.shiftKey && !event.altKey && event.key === "Enter";
}

export function jumpTextEdge(event, input) {
  if (event.key !== "Home" && event.key !== "End") return false;
  if (!input || event.metaKey || event.ctrlKey || event.altKey || event.isComposing) return false;
  event.preventDefault();
  const to = event.key === "Home" ? 0 : input.value.length;
  if (event.shiftKey) {
    const anchor = input.selectionDirection === "backward" ? input.selectionEnd : input.selectionStart;
    if (to < anchor) input.setSelectionRange(to, anchor, "backward");
    else input.setSelectionRange(anchor, to, "forward");
  } else {
    input.setSelectionRange(to, to);
  }
  input.scrollTop = to === 0 ? 0 : input.scrollHeight;
  return true;
}

const GROW_SHARE = 0.35;

// A box that is not laid out measures a scrollHeight of 0, and growing it then
// would leave it one line high once it shows. Safari on iOS leaves the caret's
// new line under the visible part of a box at its cap, so the box with the
// focus shows it itself. Measuring makes the box short for a moment, and a
// browser then moves what scrolls around it, so that goes back to its place.
export function growTextarea(input, surface, share = GROW_SHARE) {
  if (!input?.getClientRects().length) return;
  const places = [];
  for (let node = input.parentElement; node; node = node.parentElement) {
    if (node.scrollTop) places.push([node, node.scrollTop]);
  }
  input.style.height = "auto";
  const max = Math.round(surface() * share);
  input.style.height = `${Math.min(input.scrollHeight, max)}px`;
  const scrolls = input.scrollHeight > max;
  input.style.overflowY = scrolls ? "auto" : "hidden";
  for (const [node, top] of places) {
    if (node.scrollTop !== top) node.scrollTo({ top, behavior: "instant" });
  }
  if (scrolls && input === document.activeElement) showCaret(input);
}

// countText shows how much of its bound a message holds once it nears it,
// and answers whether it is over.
export function countText(counter, used, max) {
  const over = used > max;
  counter?.classList.toggle("d-none", used < max * 0.8);
  counter?.classList.toggle("text-danger", over);
  if (counter) counter.textContent = `${Math.round(used / 1024)} of ${Math.round(max / 1024)} KB`;
  return over;
}

const WRAP = ["font-family", "font-size", "font-weight", "font-style", "font-stretch", "font-variant", "font-kerning", "font-feature-settings", "line-height", "letter-spacing", "word-spacing", "text-transform", "text-indent", "tab-size", "white-space", "word-break", "overflow-wrap", "direction", "padding-top", "padding-right", "padding-bottom", "padding-left"];

// A textarea tells nothing about where its caret stands, so the caret's line
// is read from a copy of the text before it, wrapped at the box's width.
function showCaret(input) {
  const style = getComputedStyle(input);
  const copy = document.createElement("div");
  for (const name of WRAP) copy.style.setProperty(name, style.getPropertyValue(name));
  Object.assign(copy.style, { position: "absolute", top: "0", left: "0", visibility: "hidden", border: "0", boxSizing: "border-box", width: `${input.clientWidth}px` });
  copy.textContent = input.value.slice(0, input.selectionDirection === "backward" ? input.selectionStart : input.selectionEnd);
  const mark = copy.appendChild(document.createElement("span"));
  mark.style.display = "inline-block";
  mark.textContent = "\u200b";
  document.body.append(copy);
  const top = mark.offsetTop - parseFloat(style.paddingTop);
  const bottom = mark.offsetTop + mark.offsetHeight + parseFloat(style.paddingBottom);
  copy.remove();
  if (bottom > input.scrollTop + input.clientHeight) input.scrollTop = bottom - input.clientHeight;
  else if (top < input.scrollTop) input.scrollTop = top;
}

// How a text wraps follows the box's width, which changes after a grow on
// connect: the layout settles, a hidden box shows, the viewport turns. The
// height alone does not count, the grow itself sets it, and it runs as the
// next task because a box resized inside its own observer is a loop error in
// WebKit, whose animation frames a headless run delays by most of a second.
// The window's resize covers the surface the cap is a share of.
export function keepGrown(input, grow, signal) {
  if (!input) return;
  let width = 0;
  let timer = 0;
  const observer = new ResizeObserver(() => {
    if (input.offsetWidth === width) return;
    width = input.offsetWidth;
    window.clearTimeout(timer);
    timer = window.setTimeout(grow);
  });
  observer.observe(input);
  window.addEventListener("resize", grow, { signal });
  signal.addEventListener("abort", () => {
    observer.disconnect();
    window.clearTimeout(timer);
  }, { once: true });
}

const ESCAPE = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

// The one escape in the app, imported by everything that builds markup from a
// value: the toast, the editor, the menus. Element content would not need the
// two quotes, but a second copy of this with a smaller set is how a value ends
// up unquoted inside an attribute one day, so there is no second copy.
export function escapeHtml(value) {
  return String(value).replace(/[&<>"']/g, (char) => ESCAPE[char]);
}

// Whether what this window shows counts as seen by somebody, the one test
// behind every "they have read it" in the app: the notification center reads
// its own targets on it, the git dialog reads the question's entry on it. A
// visible but unfocused window is the browser on a second monitor or behind
// another app, and nobody there has seen anything, which is why visibility
// alone is not it.
export function windowSeen() {
  return document.visibilityState === "visible" && document.hasFocus();
}

export async function copyText(text) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      void 0;
    }
  }
  const focused = document.activeElement;
  const selection = document.getSelection();
  const { anchorNode, anchorOffset, focusNode, focusOffset } = selection;
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.opacity = "0";
  document.body.append(area);
  area.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  area.remove();
  if (anchorNode) selection.setBaseAndExtent(anchorNode, anchorOffset, focusNode, focusOffset);
  focused?.focus?.({ preventScroll: true });
  return ok;
}

// copyPending copies a text that is still on its way. Safari lets a click
// write the clipboard only from a write that starts inside the click, so the
// write starts at once and its item waits for the text.
export async function copyPending(pending) {
  if (window.ClipboardItem && navigator.clipboard?.write) {
    try {
      await navigator.clipboard.write([new ClipboardItem({ "text/plain": pending.then((text) => new Blob([text], { type: "text/plain" })) })]);
      return true;
    } catch {
      void 0;
    }
  }
  return copyText(await pending);
}

const shownFolds = new WeakMap();

// A fold follows its source until somebody toggles it, then keeps that state
// for as long as the node shows the same document. Folds are known by their
// place among the folds, the rendered HTML carries no ids.
export function swapKeepingFolds(node, html, doc) {
  const last = shownFolds.get(node);
  const toggled = last?.doc === doc ? last.folds.map(({ fold, open }) => (fold.open === open ? null : fold.open)) : [];
  node.innerHTML = html;
  const folds = qsa("details", node).map((fold, i) => {
    const open = fold.open;
    if (toggled[i] != null) fold.open = toggled[i];
    return { fold, open };
  });
  shownFolds.set(node, { doc, folds });
}

// takeAttributes gives node the attributes fresh carries, and only those.
export function takeAttributes(node, fresh) {
  for (const { name } of [...node.attributes]) if (!fresh.hasAttribute(name)) node.removeAttribute(name);
  for (const { name, value } of fresh.attributes) if (node.getAttribute(name) !== value) node.setAttribute(name, value);
}

// takeOver makes node show what the parsed fresh shows and keeps its place.
// Chromium styles everything under an element again once one of its
// children is inserted or removed anywhere but at its end, Tabler's
// universal sibling rules ask for it, so a node swapped among long siblings
// costs all of them, one that takes over costs what it holds.
export function takeOver(node, fresh) {
  takeAttributes(node, fresh);
  node.replaceChildren(...fresh.childNodes);
}
