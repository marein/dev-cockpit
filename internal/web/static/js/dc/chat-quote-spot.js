import { FLASH_MS, el } from "@dc/dom";
import { BLOCK_TAGS, findPassage, rangeTexts } from "@dc/file-passage";
import { watchCardPress } from "@dc/quote-press";

const SPOT_HOLD_MS = 900;
const SPOT_FADE_MS = 1500;
const SPOT_TOTAL_MS = SPOT_HOLD_MS + SPOT_FADE_MS;

let activeSeq = 0;
let active = null;

function clearSpot() {
  const spot = active;
  active = null;
  spot?.abort();
}

// endSpot ends the mark on the page and a jump to a message still on its way.
export function endSpot() {
  clearSpot();
  activeSeq += 1;
}

// startSpot answers a signal that aborts when the mark on box ends.
function startSpot(box, kind, ms, signal) {
  const spot = new AbortController();
  active = spot;
  box.setAttribute("data-quote-spot", kind);
  const timer = window.setTimeout(clearSpot, ms);
  signal?.addEventListener("abort", clearSpot, { signal: spot.signal });
  spot.signal.addEventListener("abort", () => {
    window.clearTimeout(timer);
    box.removeAttribute("data-quote-spot");
  });
  return spot.signal;
}

function reducedMotion() {
  return window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
}

function normalizeNeedle(raw) {
  return String(raw || "").replace(/[\s\u00a0]+/g, " ").trim();
}

function stripListMarkers(raw) {
  return String(raw || "")
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.replace(/^\s*(?:[-*+]|\d+[.)])\s+/, ""))
    .join("\n");
}

function stripQuoteMarkers(raw) {
  return String(raw || "")
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.replace(/^\s*(?:>\s*)+/, ""))
    .join("\n");
}

function buildTextIndex(roots) {
  const chars = [];
  const map = [];
  const pushSpace = () => {
    if (!chars.length || chars[chars.length - 1] === " ") return;
    chars.push(" ");
    map.push(null);
  };
  const walk = (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const data = node.data;
      for (let i = 0; i < data.length; i += 1) {
        if (/[\s\u00a0]/.test(data[i])) {
          pushSpace();
        } else {
          chars.push(data[i]);
          map.push({ node, start: i, end: i + 1 });
        }
      }
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    if (node.matches(".dc-quote-stack, script, style, template")) return;
    const block = BLOCK_TAGS.has(node.tagName);
    if (block) pushSpace();
    for (let child = node.firstChild; child; child = child.nextSibling) walk(child);
    if (block) pushSpace();
  };
  for (const root of roots) {
    if (!root) continue;
    pushSpace();
    walk(root);
  }
  while (chars.length && chars[chars.length - 1] === " ") {
    chars.pop();
    map.pop();
  }
  return { text: chars.join(""), map };
}

function candidateNeedles(raw) {
  const variants = [raw, stripListMarkers(raw), stripListMarkers(stripQuoteMarkers(raw))];
  const trimmed = String(raw || "").trimEnd();
  if (trimmed.endsWith("…")) {
    const cut = trimmed.slice(0, -1);
    variants.push(cut, stripListMarkers(cut), stripListMarkers(stripQuoteMarkers(cut)));
  }
  const seen = new Set();
  const out = [];
  for (const variant of variants) {
    const norm = normalizeNeedle(variant);
    if (norm && !seen.has(norm)) {
      seen.add(norm);
      out.push(norm);
    }
  }
  return out;
}

function matchIndex(index, needles) {
  if (!index.text) return null;
  for (const needle of needles) {
    const at = index.text.indexOf(needle);
    if (at < 0) continue;
    const first = index.map[at];
    const last = index.map[at + needle.length - 1];
    if (!first || !last) continue;
    const range = document.createRange();
    range.setStart(first.node, first.start);
    range.setEnd(last.node, last.end);
    return range;
  }
  return null;
}

export function findPassageRange(bubble, text) {
  if (!bubble || !text) return null;
  const needles = candidateNeedles(text);
  if (!needles.length) return null;
  const bodies = [...bubble.querySelectorAll("[data-assistant-text]")].filter((el) => !el.closest(".dc-quote-stack"));
  if (bodies.length) {
    const range = matchIndex(buildTextIndex(bodies), needles);
    if (range) return range;
  }
  const replies = [...bubble.querySelectorAll("[data-quote-reply]")];
  if (replies.length) {
    const range = matchIndex(buildTextIndex(replies), needles);
    if (range) return range;
  }
  const preview = bubble.querySelector("[data-assistant-note-preview]");
  if (preview) return matchIndex(buildTextIndex([preview]), needles);
  return null;
}

function revealPassage(scroller, range, move) {
  const view = scroller.getBoundingClientRect();
  if (view.height <= 0) return;
  let box = range.getBoundingClientRect();
  if (!box.height && !box.width) box = range.getClientRects()[0] || box;
  if (!box.height && !box.width) return;
  const pad = Math.min(48, Math.round(view.height * 0.15));
  if (box.top >= view.top + 8 && box.bottom <= view.bottom - pad) return;
  let delta = 0;
  if (box.height >= view.height - 2 * pad) {
    delta = box.top - (view.top + pad);
  } else {
    delta = (box.top + box.bottom) / 2 - (view.top + view.height * 0.4);
  }
  if (Math.abs(delta) < 1) return;
  move(delta);
}

// sidewaysBox answers the nearest box around an element that scrolls sideways, or
// scroller if there is none.
function sidewaysBox(el, scroller) {
  let box = el;
  while (box !== scroller && !(box.scrollWidth > box.clientWidth && /auto|scroll/.test(getComputedStyle(box).overflowX))) box = box.parentElement;
  return box;
}

// sidewaysTo answers the scrollLeft at which box shows all rects. It keeps the
// current one if they show there and prefers 0 if they fit there. If the rects are
// wider than the box, it shows the first one and as much to its left as fits.
function sidewaysTo(box, rects) {
  const view = box.clientWidth;
  const edge = box.getBoundingClientRect().left + box.clientLeft - box.scrollLeft;
  const [first] = rects;
  const left = Math.min(...rects.map((rect) => rect.left)) - edge;
  const right = Math.max(...rects.map((rect) => rect.right)) - edge;
  if (left >= box.scrollLeft - 1 && right <= box.scrollLeft + view + 1) return box.scrollLeft;
  if (right <= view + 1) return 0;
  if (right - left <= view) return Math.max(left - view / 4, right - view);
  return Math.min(first.left - edge, Math.max(left, first.right - edge - view));
}

// A code block and a diagram scroll sideways on their own, a wide table scrolls
// the whole file. An outer box is scrolled to show the whole inner box.
function revealSideways(range, scroller) {
  const shown = new Map();
  const show = (box, rects) => shown.set(box, [...(shown.get(box) || []), ...rects]);
  for (const { node, from, to } of rangeTexts(range)) {
    const part = document.createRange();
    part.setStart(node, from);
    part.setEnd(node, to);
    const rects = [...part.getClientRects()].filter((rect) => rect.width);
    if (!rects.length) continue;
    let box = sidewaysBox(node.parentElement, scroller);
    show(box, rects);
    while (box !== scroller) {
      const inner = box;
      box = sidewaysBox(inner.parentElement, scroller);
      show(box, [inner.getBoundingClientRect()]);
    }
  }
  const moves = [...shown].map(([box, rects]) => [box, sidewaysTo(box, rects)]);
  for (const [box, left] of moves) box.scrollLeft = left;
}

// clipsOf answers the boxes between an element and host that cut off what leaves
// them. The parts of a drawing say so too, but have no box to cut at.
function clipsOf(element, host) {
  const clips = [];
  for (let box = element; box && box !== host; box = box.parentElement) {
    if (!(box instanceof HTMLElement)) continue;
    const { overflowX, overflowY } = getComputedStyle(box);
    if (overflowX !== "visible" || overflowY !== "visible") clips.push(box);
  }
  return clips;
}

function partRects({ range, clips }) {
  const views = clips.map((box) => {
    const { left, top } = box.getBoundingClientRect();
    return { left: left + box.clientLeft, top: top + box.clientTop, right: left + box.clientLeft + box.clientWidth, bottom: top + box.clientTop + box.clientHeight };
  });
  return [...range.getClientRects()].map((rect) => views.reduce((cut, view) => ({
    left: Math.max(cut.left, view.left),
    top: Math.max(cut.top, view.top),
    right: Math.min(cut.right, view.right),
    bottom: Math.min(cut.bottom, view.bottom),
  }), rect)).filter((rect) => rect.right > rect.left && rect.bottom > rect.top);
}

// spotRange marks a range of box with elements of its own in host, the positioned
// element around it. Safari does not reliably repaint a CSS highlight that changed
// or left, an element that leaves is always repainted. The mark follows the text
// on every frame and ends with it.
function spotRange(box, range, host, signal) {
  const parts = [...rangeTexts(range, true)].map(({ node, from, to }) => {
    const part = document.createRange();
    part.setStart(node, from);
    part.setEnd(node, to);
    return { node, range: part, clips: clipsOf(node.parentElement, host), dark: Boolean(node.parentElement.closest("pre, kbd")) };
  });
  const ended = startSpot(box, "range", SPOT_TOTAL_MS, signal);
  let frame = 0;
  const layers = [false, true].filter((dark) => parts.some((part) => part.dark === dark)).map((dark) => {
    const layer = el("div", { class: `dc-quote-mark${dark ? " dc-quote-mark-dark" : ""}`, "aria-hidden": "true" });
    host.append(layer);
    if (!reducedMotion()) {
      const { opacity } = getComputedStyle(layer);
      // The curve is (1 - t)².
      layer.animate([{ opacity }, { opacity, offset: SPOT_HOLD_MS / SPOT_TOTAL_MS, easing: "cubic-bezier(0.3333, 0.6667, 0.6667, 1)" }, { opacity: 0 }], { duration: SPOT_TOTAL_MS, fill: "forwards" });
    }
    return { layer, own: parts.filter((part) => part.dark === dark), drawn: "" };
  });
  const draw = () => {
    if (parts.some(({ node }) => !node.isConnected)) {
      clearSpot();
      return;
    }
    for (const each of layers) {
      const { left, top } = each.layer.getBoundingClientRect();
      const styles = each.own.flatMap(partRects).map((rect) => `left:${rect.left - left}px;top:${rect.top - top}px;width:${rect.right - rect.left}px;height:${rect.bottom - rect.top}px`);
      const drawn = styles.join();
      if (drawn === each.drawn) continue;
      each.drawn = drawn;
      each.layer.replaceChildren(...styles.map((style) => el("div", { style })));
    }
    frame = window.requestAnimationFrame(draw);
  };
  ended.addEventListener("abort", () => {
    window.cancelAnimationFrame(frame);
    for (const { layer } of layers) layer.remove();
  });
  draw();
  return ended;
}

export async function jumpToQuote({ earlier, scroller, messageId, text = "", whole = false, signal } = {}) {
  if (!earlier || !scroller || !messageId) return false;
  endSpot();
  const seq = activeSeq;
  if (!earlier.land(messageId)) {
    const pending = earlier.loading;
    if (pending) await pending;
  }
  if (signal?.aborted || seq !== activeSeq || !scroller.isConnected) return false;
  const bubble = earlier.bubble(messageId);
  if (!bubble || !bubble.isConnected) return false;
  clearSpot();
  const range = !whole && text ? findPassageRange(bubble, text) : null;
  if (range) {
    const rest = bubble.querySelector("[data-assistant-note-rest].collapse:not(.show)");
    if (rest && rest.contains(range.startContainer)) {
      rest.classList.add("show");
      bubble.querySelector("[data-assistant-note-fold]")?.setAttribute("aria-expanded", "true");
      earlier.follow?.release();
    }
    revealPassage(scroller, range, (delta) => {
      earlier.follow?.release();
      earlier.follow?.place(() => { scroller.scrollTop += delta; });
    });
    spotRange(bubble, range, bubble, signal);
    return true;
  }
  startSpot(bubble, "bubble", FLASH_MS, signal);
  return true;
}

// jumpToPassage scrolls the rendered file in box to a quoted passage and marks it
// like a passage of a message. It answers false if the file does not hold it.
export function jumpToPassage({ box, scroller, text, before = "", signal }) {
  endSpot();
  const range = findPassage(box, text, before);
  if (!range) return false;
  for (let fold = range.startContainer.parentElement; fold && box.contains(fold); fold = fold.parentElement) if (fold.tagName === "DETAILS") fold.open = true;
  const reveal = () => revealPassage(scroller, range, (delta) => { scroller.scrollTop += delta; });
  revealSideways(range, scroller);
  reveal();
  holdPassage(box, reveal, spotRange(box, range, scroller, signal));
  return true;
}

// Pictures and diagrams above the passage load later and would push it away, so it
// is kept in view until the reader acts or its mark ends.
function holdPassage(box, reveal, ended) {
  const grown = new ResizeObserver(reveal);
  const end = () => grown.disconnect();
  ended.addEventListener("abort", end);
  for (const type of ["pointerdown", "wheel", "keydown"]) window.addEventListener(type, end, { capture: true, passive: true, signal: ended });
  grown.observe(box);
}

function syncQuoteCard(card) {
  const body = card.querySelector("[data-quote-body]");
  const toggle = card.querySelector("[data-quote-toggle]");
  if (!body || !toggle || body.clientWidth === 0) return;
  const wasExpanded = card.hasAttribute("data-quote-expanded");
  if (wasExpanded) card.removeAttribute("data-quote-expanded");
  const overflows = body.scrollHeight > body.clientHeight + 1;
  if (wasExpanded && overflows) {
    card.setAttribute("data-quote-expanded", "");
  } else if (wasExpanded && !overflows) {
    toggle.setAttribute("aria-expanded", "false");
    if (toggle.textContent !== "Show more") toggle.textContent = "Show more";
  }
  card.toggleAttribute("data-quote-long", overflows);
  toggle.hidden = !overflows;
}

function unfoldCard(card, on) {
  card.toggleAttribute("data-quote-expanded", on);
  const toggle = card.querySelector("[data-quote-toggle]");
  toggle.setAttribute("aria-expanded", String(on));
  toggle.textContent = on ? "Show less" : "Show more";
}

// keepUnfolded unfolds in a fresh render of a message the quotes that stand
// unfolded in the old one.
export function keepUnfolded(old, fresh) {
  const cards = fresh.querySelectorAll("[data-quote-card]");
  old?.querySelectorAll("[data-quote-card]").forEach((card, i) => {
    if (cards[i] && card.hasAttribute("data-quote-expanded")) unfoldCard(cards[i], true);
  });
}

export function watchQuoteCards(host, { log, scroller, earlier, signal }) {
  if (!host || !log || !scroller || !earlier) return;
  const keepFollow = (change) => {
    if (earlier?.live && earlier.follow) earlier.follow.keep(change);
    else change();
  };
  const syncCards = (cards) => {
    if (!cards.length) return;
    keepFollow(() => {
      for (const card of cards) syncQuoteCard(card);
    });
  };
  const syncCardOverflow = (root = log) => {
    syncCards([...root.querySelectorAll("[data-quote-card]")]);
  };
  syncCardOverflow(log);
  if (typeof MutationObserver === "function") {
    const mo = new MutationObserver((records) => {
      const cards = new Set();
      for (const record of records) {
        for (const node of record.addedNodes) {
          if (node.nodeType !== Node.ELEMENT_NODE) continue;
          if (node.matches?.("[data-quote-card]")) cards.add(node);
          else node.querySelectorAll?.("[data-quote-card]").forEach((card) => cards.add(card));
        }
      }
      syncCards([...cards]);
    });
    mo.observe(log, { childList: true, subtree: true });
    signal?.addEventListener("abort", () => mo.disconnect(), { once: true });
  }
  const resizeTarget = scroller || log;
  if (typeof ResizeObserver === "function" && resizeTarget) {
    let resizeRaf = 0;
    let lastWidth = resizeTarget.clientWidth;
    const ro = new ResizeObserver(() => {
      const width = resizeTarget.clientWidth;
      if (!width || width === lastWidth) return;
      lastWidth = width;
      if (resizeRaf) return;
      resizeRaf = window.requestAnimationFrame(() => {
        resizeRaf = 0;
        syncCardOverflow(log);
      });
    });
    ro.observe(resizeTarget);
    signal?.addEventListener("abort", () => {
      window.cancelAnimationFrame(resizeRaf);
      ro.disconnect();
    }, { once: true });
  }
  const pressed = watchCardPress(log, "[data-quote-card]", "[data-quote-jump]", signal);
  log.addEventListener("click", (event) => {
    const toggle = event.target.closest("[data-quote-toggle]");
    if (toggle && log.contains(toggle)) {
      const card = toggle.closest("[data-quote-card]");
      if (!card) return;
      event.preventDefault();
      unfoldCard(card, !card.hasAttribute("data-quote-expanded"));
      return;
    }
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const card = pressed(event);
    const jump = card?.querySelector("[data-quote-jump]");
    if (!jump) return;
    // @dc/chat-files opens the link in the head of a file's card.
    if (card.dataset.quoteFile) {
      if (!jump.contains(event.target)) jump.click();
      return;
    }
    const messageId = jump.getAttribute("data-quote-jump") || card.getAttribute("data-quote-id") || "";
    if (!messageId) return;
    event.preventDefault();
    const text = card.querySelector("[data-quote-body]")?.textContent || "";
    const whole = card.hasAttribute("data-quote-whole");
    void jumpToQuote({ earlier, scroller, messageId, text, whole, signal });
  }, { signal });
}
