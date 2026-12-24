import { copyText } from "@dc/dom";

const COARSE = window.matchMedia?.("(pointer: coarse)").matches ?? false;
const GAP_PX = 6;
const COPY_FEEDBACK_MS = 700;
// A tap already on its way when Quote left the button was meant for Quote.
export const LATE_TAP_MS = 350;
const CLICK_WAIT_MS = 400;
// A streaming answer drawn again takes the selection with it, not the quote.
const REDRAWN_MS = 3000;

let lapsed = null;

export function cleanQuoteText(text) {
  const lines = String(text || "").replace(/\r\n?/g, "\n").replace(/\xa0/g, " ").split("\n").map((line) => line.trimEnd());
  const kept = lines.filter((line, i) => line || (i > 0 && lines[i - 1]));
  while (kept.length && !kept[0]) kept.shift();
  while (kept.length && !kept[kept.length - 1]) kept.pop();
  return kept.join("\n");
}

function isEditable(node) {
  if (!node || node === document.body) return false;
  return Boolean(node.closest?.("input, textarea, select, [contenteditable]"));
}

function overlayOpen() {
  return Boolean(document.querySelector(".modal.show, .swal2-container, .dc-context-menu"));
}

// watchSelection offers to quote text selected inside one box under root.
//
// boxOf answers the box around an element, metaOf the source of a quote of a range.
// Text and source are captured with the selection, so a pending quote survives a
// redraw. On touch it does so for REDRAWN_MS, if redrawn says that the box is still
// there.
//
// A mouse gets the toolbar pop beside the selection. spare answers its place when
// there is no room, keepOff a rect it must not cover.
//
// Touch gets Quote on button. onFace gets whether the button is Quote now, dock gets
// the selected range whenever it may have moved on the screen, busy says when the
// button belongs to the voice recorder.
//
// holds says on which elements a press keeps the selection, off when nothing can be
// quoted, hears when Q and Esc count. first takes the keys before a sheet around
// root gets them.
export function watchSelection({ root, scroller, pop, button, boxOf, metaOf, redrawn, spare, keepOff, dock, holds, off, hears, busy, onFace, onQuote, first = false, signal }) {
  const quoteBtn = pop.querySelector("[data-assistant-quote]");
  const copyBtn = pop.querySelector("[data-assistant-quote-copy]");
  const selected = () => selectionIn(root, boxOf);

  let held = null;
  let touch = COARSE;
  let worn = false;
  let press = null;
  let pressed = false;
  let pointer = 0;
  let settling = 0;
  let fading = 0;
  let dragging = false;
  let copying = false;
  let copyTimer = 0;

  const resetCopy = () => {
    window.clearTimeout(copyTimer);
    copyTimer = 0;
    if (!copyBtn) return;
    copyBtn.classList.remove("is-copied");
    const icon = copyBtn.querySelector("i");
    if (icon) icon.className = "ti ti-copy";
  };

  const dropped = () => Boolean(held) && (!held.box.isConnected || !held.start.isConnected);

  const leaving = new MutationObserver(() => {
    if (dropped()) read();
  });

  const wear = (on) => {
    if (on === worn) return;
    worn = on;
    if (on) leaving.observe(root, { childList: true, subtree: true });
    else leaving.disconnect();
    onFace(on);
  };

  const wears = () => worn && !busy?.();

  const lapse = (entry) => {
    lapsed = { root, entry, until: performance.now() + LATE_TAP_MS };
  };

  const hide = (late = null) => {
    if (wears()) lapse(late);
    held = null;
    window.clearTimeout(fading);
    fading = 0;
    resetCopy();
    if (!pop.hidden) pop.hidden = true;
    wear(false);
  };

  const capture = (taken) => {
    const clean = cleanQuoteText(readRange(taken.range, taken.box) || taken.text);
    const meta = metaOf(taken.range, taken.box);
    if (!clean || !meta) return null;
    return { ...taken, clean, meta };
  };

  const beside = (rects, view, width, height) => {
    const last = held.backward ? rects[0] : rects[rects.length - 1];
    if (!last || last.bottom < view.top || last.top > view.bottom) return null;
    const above = (top) => top - height - GAP_PX;
    const tops = held.backward
      ? [above(last.top), Math.max(...rects.map((rect) => rect.bottom)) + GAP_PX]
      : [last.bottom + GAP_PX, above(Math.min(...rects.map((rect) => rect.top)))];
    const end = keepOff?.();
    for (const top of tops) {
      const bottom = top + height;
      if (top < view.top + GAP_PX || bottom > view.bottom - GAP_PX) continue;
      const meetsEnd = end?.height && top < end.bottom + GAP_PX && bottom > end.top - GAP_PX;
      const limit = meetsEnd ? end.left : view.right;
      const x = held.backward ? last.left : last.right;
      const left = Math.max(Math.min(x - width / 2, limit - width - GAP_PX), view.left + GAP_PX);
      if (!rects.some((rect) => rect.top < bottom && rect.bottom > top && rect.left < left + width && rect.right > left)) return { left, top };
    }
    return null;
  };

  const place = () => {
    if (held?.touch) {
      if (!dropped()) dock?.(held.range);
      return;
    }
    if (!held || pop.hidden && dragging) return;
    pop.hidden = false;
    if (dropped()) return;
    const view = scroller.getBoundingClientRect();
    const rects = [...held.range.getClientRects()].filter((rect) => rect.width > 0);
    const { width, height } = pop.getBoundingClientRect();
    const at = beside(rects, view, width, height) || spare(width, height);
    if (!at) {
      pop.hidden = true;
      return;
    }
    pop.style.left = `${Math.round(at.left)}px`;
    pop.style.top = `${Math.round(at.top)}px`;
  };

  const read = () => {
    if (copying) return;
    const taken = off() ? null : selected();
    if (taken) {
      if (dragging) {
        held = taken;
        pop.hidden = true;
        wear(false);
        return;
      }
      const next = capture(taken);
      if (!next) {
        hide();
        return;
      }
      held = { ...next, touch };
      window.clearTimeout(fading);
      fading = 0;
      resetCopy();
      if (touch) pop.hidden = true;
      wear(touch);
      place();
      return;
    }
    if (pressed || !held) return;
    const ended = document.getSelection()?.isCollapsed !== false;
    if (!held.touch && dropped()) return;
    if (ended && dropped() && redrawn(held.box)) {
      fading ||= window.setTimeout(() => {
        fading = 0;
        if (!pressed) hide();
      }, REDRAWN_MS);
      return;
    }
    hide(ended && !dropped() ? held : null);
  };

  const settle = () => {
    press = null;
    pressed = false;
    if (held && !selected()) read();
  };

  // What the finger went down on counts, whatever the button wears once it is
  // lifted: the face can turn under it, iOS drops a selection at the touch.
  const pressOn = () => {
    if (wears()) return { quote: true, entry: held };
    if (lapsed && performance.now() < lapsed.until && !busy?.()) return { quote: true, entry: lapsed.root === root ? lapsed.entry : null };
    return { quote: false };
  };

  const commit = (entry, focus = true) => {
    if (!entry) return;
    const text = cleanQuoteText((!dropped() && entry.range && entry.box?.isConnected && readRange(entry.range, entry.box)) || entry.clean || entry.text);
    const meta = entry.meta || (entry.range && entry.box?.isConnected ? metaOf(entry.range, entry.box) : null);
    hide();
    if (!text || !meta) return;
    document.getSelection()?.removeAllRanges();
    onQuote({ ...meta, text, whole: false }, { focus });
  };

  document.addEventListener("selectionchange", read, { signal });
  document.addEventListener("pointerdown", (event) => {
    const onButton = button.contains(event.target);
    if (press?.quote && !onButton && !event.isPrimary) return;
    window.clearTimeout(settling);
    pointer = event.pointerId;
    press = onButton ? pressOn() : null;
    if (press?.quote) event.preventDefault();
    if (event.target.closest?.("[data-code-copy]")) return;
    pressed = Boolean(press?.quote) || pop.contains(event.target) || Boolean(holds?.(event.target));
    if (pressed) return;
    touch = event.pointerType === "touch";
    dragging = !touch;
    if (held && !selected()) hide();
  }, { signal, capture: true });
  for (const type of ["pointerup", "pointercancel"]) {
    document.addEventListener(type, (event) => {
      if (event.pointerId === pointer && (press || pressed)) {
        window.clearTimeout(settling);
        if (type === "pointercancel") settle();
        else settling = window.setTimeout(settle, CLICK_WAIT_MS);
      }
      if (!dragging) return;
      dragging = false;
      read();
    }, { signal, capture: true });
  }
  pop.addEventListener("mousedown", (event) => event.preventDefault(), { signal });

  button.addEventListener("click", (event) => {
    const { quote, entry } = press || pressOn();
    window.clearTimeout(settling);
    press = null;
    pressed = false;
    if (!quote) return;
    event.preventDefault();
    commit(entry, false);
    lapse(null);
  }, { signal, capture: true });

  quoteBtn.addEventListener("click", () => {
    pressed = false;
    commit(held);
  }, { signal });

  copyBtn?.addEventListener("click", async () => {
    pressed = false;
    if (!held) return;
    const text = cleanQuoteText((!dropped() && readRange(held.range, held.box)) || held.clean || held.text);
    if (!text) return;
    copying = true;
    const ok = await copyText(text);
    copying = false;
    if (!ok || pop.hidden || signal?.aborted) return;
    copyBtn.classList.add("is-copied");
    const icon = copyBtn.querySelector("i");
    if (icon) icon.className = "ti ti-check";
    window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(resetCopy, COPY_FEEDBACK_MS);
  }, { signal });

  (first ? window : document).addEventListener("keydown", (event) => {
    if (off() || (hears && !hears()) || overlayOpen()) return;
    if (event.key === "Escape") {
      if ((pop.hidden && !worn) || busy?.()) return;
      event.preventDefault();
      if (first) event.stopPropagation();
      document.getSelection()?.removeAllRanges();
      hide();
      return;
    }
    if ((event.key !== "q" && event.key !== "Q") || event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
    if (isEditable(document.activeElement) || isEditable(event.target)) return;
    if (dragging) return;
    const active = selected();
    const target = active ? capture(active) : (!pop.hidden || worn ? held : null);
    if (!target) return;
    event.preventDefault();
    commit(target);
  }, { signal, capture: first });

  scroller.addEventListener("scroll", () => {
    if (!held?.touch && dropped()) hide();
    else place();
  }, { signal, passive: true });
  window.addEventListener("resize", () => place(), { signal });
  const sizer = new ResizeObserver(() => place());
  sizer.observe(scroller);
  signal?.addEventListener("abort", () => {
    sizer.disconnect();
    window.clearTimeout(settling);
    hide();
  }, { once: true });

  return {
    read,
    // take ends the selection for a control of the box itself. It answers the
    // passage selected in box, undefined when none is.
    take(box) {
      pressed = false;
      const active = selected();
      let entry;
      if (active?.box === box) entry = capture(active);
      else if (held?.box === box) entry = held.meta ? held : capture(held);
      hide();
      return entry;
    },
  };
}

function selectionIn(root, boxOf) {
  const selection = document.getSelection();
  if (!selection || selection.isCollapsed || !selection.rangeCount) return null;
  const range = selection.getRangeAt(0);
  const box = boxHolding(range, root, boxOf);
  const text = box ? selection.toString() : "";
  if (!text.trim()) return null;
  const backward = selection.focusNode === range.startContainer && selection.focusOffset === range.startOffset;
  const part = range.cloneRange();
  if (!box.contains(part.startContainer)) part.setStart(box, 0);
  if (!box.contains(part.endContainer)) part.setEnd(box, box.childNodes.length);
  return { text, box, start: part.startContainer, range: part, backward };
}

function boxHolding(range, root, boxOf) {
  const find = (node) => {
    const element = node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement;
    const box = element && boxOf(element);
    return box && root.contains(box) ? box : null;
  };
  const box = find(range.startContainer) || find(range.endContainer);
  if (!box) return null;
  if (!box.contains(range.startContainer)) {
    const before = document.createRange();
    before.setStart(range.startContainer, range.startOffset);
    before.setEndBefore(box);
    if (!blank(before)) return null;
  }
  if (!box.contains(range.endContainer)) {
    const after = document.createRange();
    after.setStartAfter(box);
    after.setEnd(range.endContainer, range.endOffset);
    if (!blank(after)) return null;
  }
  return box;
}

function blank(range) {
  const top = range.commonAncestorContainer;
  const walk = document.createTreeWalker(top, NodeFilter.SHOW_TEXT);
  for (let node = top.nodeType === Node.TEXT_NODE ? top : walk.nextNode(); node; node = walk.nextNode()) {
    if (!range.intersectsNode(node)) continue;
    const from = node === range.startContainer ? range.startOffset : 0;
    const to = node === range.endContainer ? range.endOffset : node.data.length;
    const element = node.parentElement;
    if (!node.data.slice(from, to).trim() || !element || element.closest("textarea, select, script, style, template")) continue;
    if (element.checkVisibility ? element.checkVisibility({ visibilityProperty: true }) : element.getClientRects().length) return false;
  }
  return true;
}

// Copy into an offscreen element so list markers and line breaks survive
// without loading media or custom elements.
function readRange(range, box) {
  const items = [...box.querySelectorAll("li")].filter((li) => range.intersectsNode(li));
  const copy = range.cloneContents();
  const clones = copy.querySelectorAll("li");
  if (clones.length === items.length) items.forEach((li, i) => listed(range, li) && clones[i].prepend(marker(li)));
  for (const node of copy.querySelectorAll("img, video, audio, canvas, iframe, template, script")) node.remove();
  for (const node of [...copy.querySelectorAll("*")].filter((el) => el.localName.includes("-"))) node.replaceWith(...node.childNodes);
  let root = copy;
  for (let up = range.commonAncestorContainer; up && up !== box && box.contains(up); up = up.parentNode) {
    if (up.nodeType !== Node.ELEMENT_NODE) continue;
    const shell = up.cloneNode(false);
    shell.append(root);
    root = shell;
  }
  const holder = box.cloneNode(false);
  Object.assign(holder.style, { position: "fixed", left: "-10000px", top: "0", opacity: "0", pointerEvents: "none" });
  holder.append(root);
  for (const node of [holder, ...holder.querySelectorAll("[id]")]) node.removeAttribute("id");
  document.body.append(holder);
  const text = holder.innerText;
  holder.remove();
  return text.trim() ? text : "";
}

function listed(range, li) {
  const part = document.createRange();
  part.selectNodeContents(li);
  const starts = li.contains(range.startContainer);
  if (starts) part.setStart(range.startContainer, range.startOffset);
  if (li.contains(range.endContainer)) part.setEnd(range.endContainer, range.endOffset);
  if (!part.toString().trim()) return false;
  if (!starts) return true;
  const lead = document.createRange();
  lead.setStart(li, 0);
  lead.setEnd(range.startContainer, range.startOffset);
  return !lead.toString().trim();
}

export function marker(li) {
  const list = li.parentElement;
  if (list?.localName !== "ol") return "- ";
  const start = Number.parseInt(list.getAttribute("start") || "1", 10);
  return `${(Number.isNaN(start) ? 1 : start) + [...list.children].indexOf(li)}. `;
}
