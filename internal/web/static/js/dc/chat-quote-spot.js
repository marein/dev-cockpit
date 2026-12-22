import { FLASH_MS } from "@dc/dom";

const SPOT_NAME = "dc-quote-spot";
const SPOT_HOLD_MS = 900;
const SPOT_FADE_MS = 1500;
const SPOT_TOTAL_MS = SPOT_HOLD_MS + SPOT_FADE_MS;

const BLOCK_TAGS = new Set([
  "ADDRESS", "ARTICLE", "ASIDE", "BLOCKQUOTE", "BR", "DD", "DETAILS",
  "DIALOG", "DIV", "DL", "DT", "FIELDSET", "FIGCAPTION", "FIGURE",
  "FOOTER", "FORM", "H1", "H2", "H3", "H4", "H5", "H6", "HEADER",
  "HGROUP", "HR", "LI", "MAIN", "NAV", "OL", "P", "PRE", "SECTION",
  "SUMMARY", "TABLE", "TBODY", "TD", "TFOOT", "TH", "THEAD", "TR", "UL",
]);

let activeSeq = 0;
let activeCleanup = null;

function clearSpot() {
  if (!activeCleanup) return;
  const run = activeCleanup;
  activeCleanup = null;
  run();
}

function supportsHighlight() {
  return typeof window.Highlight === "function" && typeof CSS !== "undefined" && Boolean(CSS.highlights);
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

function revealPassage(scroller, earlier, range) {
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
  earlier.follow?.release();
  earlier.follow?.place(() => { scroller.scrollTop += delta; });
}

function spotRange(bubble, range, signal) {
  const root = document.documentElement;
  root.style.removeProperty("--dc-quote-spot-alpha");
  const baseAlpha = Number.parseFloat(getComputedStyle(root).getPropertyValue("--dc-quote-spot-alpha")) || 0.34;
  CSS.highlights.set(SPOT_NAME, new window.Highlight(range));
  bubble.setAttribute("data-quote-spot", "range");
  let raf = 0;
  let timer = 0;
  const done = () => {
    window.cancelAnimationFrame(raf);
    window.clearTimeout(timer);
    CSS.highlights?.delete(SPOT_NAME);
    root.style.removeProperty("--dc-quote-spot-alpha");
    bubble.removeAttribute("data-quote-spot");
    signal?.removeEventListener("abort", clearSpot);
  };
  activeCleanup = done;
  signal?.addEventListener("abort", clearSpot, { once: true });
  if (reducedMotion()) {
    timer = window.setTimeout(clearSpot, SPOT_TOTAL_MS);
    return;
  }
  const start = performance.now();
  const tick = (now) => {
    if (activeCleanup !== done) return;
    const elapsed = now - start;
    if (elapsed >= SPOT_TOTAL_MS) {
      clearSpot();
      return;
    }
    if (elapsed > SPOT_HOLD_MS) {
      const t = (elapsed - SPOT_HOLD_MS) / SPOT_FADE_MS;
      const alpha = baseAlpha * (1 - t) * (1 - t);
      root.style.setProperty("--dc-quote-spot-alpha", alpha.toFixed(4));
    }
    raf = window.requestAnimationFrame(tick);
  };
  raf = window.requestAnimationFrame(tick);
}

function spotBubble(bubble, signal) {
  bubble.setAttribute("data-quote-spot", "bubble");
  let timer = 0;
  const done = () => {
    window.clearTimeout(timer);
    bubble.removeAttribute("data-quote-spot");
    signal?.removeEventListener("abort", clearSpot);
  };
  activeCleanup = done;
  signal?.addEventListener("abort", clearSpot, { once: true });
  timer = window.setTimeout(clearSpot, FLASH_MS);
}

export async function jumpToQuote({ earlier, scroller, messageId, text = "", whole = false, signal } = {}) {
  if (!earlier || !scroller || !messageId) return false;
  clearSpot();
  const seq = ++activeSeq;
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
    revealPassage(scroller, earlier, range);
    if (supportsHighlight()) {
      spotRange(bubble, range, signal);
      return true;
    }
  }
  spotBubble(bubble, signal);
  return true;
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
  log.addEventListener("click", (event) => {
    const toggle = event.target.closest("[data-quote-toggle]");
    if (toggle && log.contains(toggle)) {
      const card = toggle.closest("[data-quote-card]");
      if (!card) return;
      event.preventDefault();
      const expanded = card.toggleAttribute("data-quote-expanded");
      toggle.setAttribute("aria-expanded", String(expanded));
      toggle.textContent = expanded ? "Show less" : "Show more";
      return;
    }
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const card = event.target.closest("[data-quote-card]");
    if (!card || !log.contains(card)) return;
    const jump = card.querySelector("[data-quote-jump]");
    if (!jump) return;
    const onHead = Boolean(event.target.closest("[data-quote-jump]"));
    if (!onHead) {
      if (!event.target.closest("[data-quote-body]") || event.target.closest("button, a, input, textarea, select, summary")) return;
      const sel = document.getSelection();
      if (sel && !sel.isCollapsed && sel.toString().trim()) return;
    }
    const messageId = jump.getAttribute("data-quote-jump") || card.getAttribute("data-quote-id") || "";
    if (!messageId) return;
    event.preventDefault();
    const text = card.querySelector("[data-quote-body]")?.textContent || "";
    const whole = card.hasAttribute("data-quote-whole");
    void jumpToQuote({ earlier, scroller, messageId, text, whole, signal });
  }, { signal });
}
