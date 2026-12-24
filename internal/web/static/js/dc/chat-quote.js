import { copyText } from "@dc/dom";
import { appPath } from "@dc/http";
import { watchQuoteCards } from "@dc/chat-quote-spot";

const COARSE = window.matchMedia?.("(pointer: coarse)").matches ?? false;
const QUOTE_CLASS = "text-secondary my-1 py-1 ps-3 pe-2 dc-user-quote";
const GAP_PX = 6;
const COPY_FEEDBACK_MS = 700;
// A tap already on its way when Quote left the button was meant for Quote.
const LATE_TAP_MS = 350;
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

export function readMessageQuote(bubble) {
  if (!bubble) return "";
  const parts = [...bubble.querySelectorAll("[data-assistant-text]")]
    .filter((node) => !node.closest(".dc-quote-stack"))
    .map((node) => readNodeText(node, bubble))
    .filter(Boolean);
  if (parts.length) return parts.join("\n\n");
  const replies = [...bubble.querySelectorAll("[data-quote-reply]")]
    .map((node) => readNodeText(node, bubble))
    .filter(Boolean);
  if (replies.length) return replies.join("\n\n");
  const files = [...bubble.querySelectorAll("[data-assistant-files] [data-assistant-file]")]
    .map((node) => node.getAttribute("data-assistant-file")?.trim())
    .filter(Boolean);
  if (files.length) return files.join(", ");
  return bubble.querySelector("[data-assistant-note-headline]")?.textContent?.trim() || "";
}

export function writeUserText(node, text) {
  writeLines(node, text.split("\n"));
}

function writeLines(node, lines) {
  const blocks = quoteBlocks(lines);
  blocks.forEach((block, i) => {
    if (block.quote) {
      const quote = document.createElement("blockquote");
      quote.className = QUOTE_CLASS;
      writeLines(quote, block.lines);
      node.append(quote);
      return;
    }
    let plain = block.lines;
    if (i > 0 && plain[0] === "") plain = plain.slice(1);
    if (i < blocks.length - 1 && plain[plain.length - 1] === "") plain = plain.slice(0, -1);
    plain.forEach((line, n) => {
      if (n) node.append(document.createElement("br"));
      node.append(line);
    });
  });
}

function quoteBlocks(lines) {
  const blocks = [];
  for (const line of lines) {
    const quoted = line.startsWith(">");
    const text = quoted ? line.slice(1).replace(/^ /, "") : line;
    const last = blocks[blocks.length - 1];
    if (last && last.quote === quoted) last.lines.push(text);
    else blocks.push({ quote: quoted, lines: [text] });
  }
  return blocks;
}

function quoteUrl(host, messageId) {
  const assistantId = host?.getAttribute("assistant-id") || "";
  if (!assistantId || !messageId) return "";
  return appPath(`/assistants/${encodeURIComponent(assistantId)}?from=${encodeURIComponent(messageId)}#message-${encodeURIComponent(messageId)}`);
}

function readIcon(node, fallback) {
  if (!node) return fallback;
  const found = [...node.classList].find((name) => name.startsWith("ti-"));
  return found || fallback;
}

function quoteCardHolding(range, message) {
  if (!range || !message) return null;
  const startEl = range.startContainer.nodeType === Node.ELEMENT_NODE ? range.startContainer : range.startContainer.parentElement;
  const endEl = range.endContainer.nodeType === Node.ELEMENT_NODE ? range.endContainer : range.endContainer.parentElement;
  const card = startEl?.closest?.(".dc-quote-card[data-quote-id]");
  if (!card || !message.contains(card)) return null;
  return endEl?.closest?.(".dc-quote-card[data-quote-id]") === card ? card : null;
}

function readCardMeta(card, host) {
  const messageId = card.getAttribute("data-quote-id") || "";
  if (!messageId) return null;
  const tone = card.getAttribute("data-quote-tone") || "info";
  const role = tone === "user" ? "user" : tone === "assistant" || tone === "event" ? "assistant" : "cockpit";
  const author = card.querySelector(".dc-quote-author")?.textContent?.trim() || "";
  const headline = card.querySelector(".dc-quote-headline")?.textContent?.trim() || "";
  const icon = readIcon(card.querySelector(".dc-quote-icon"), "ti-info-circle");
  const url = card.querySelector("[data-quote-jump]")?.getAttribute("href") || quoteUrl(host, messageId);
  return { messageId, role, author, headline, tone, icon, url };
}

function readBubbleMeta(bubble, host) {
  const messageId = bubble?.getAttribute("data-message-id") || "";
  if (!messageId) return null;
  const role = bubble.getAttribute("data-role") || "";
  const noteEl = bubble.querySelector("[data-assistant-note], [data-assistant-origin]");
  const headline = noteEl?.querySelector("[data-assistant-note-headline]")?.textContent?.trim() || "";
  let tone = "info";
  let icon = "ti-info-circle";
  if (noteEl) {
    const badgeIcon = readIcon(noteEl.querySelector(".badge i"), "");
    if (noteEl.hasAttribute("data-assistant-origin")) {
      tone = "event";
      icon = badgeIcon || "ti-bolt";
    } else {
      const wake = noteEl.getAttribute("data-assistant-wake");
      const compose = noteEl.getAttribute("data-assistant-compose");
      const approval = noteEl.getAttribute("data-assistant-approval-note");
      if (wake === "done" || compose === "done" || approval === "done") tone = "done";
      else if (wake === "blocked") tone = "blocked";
      else if (compose === "failed" || approval === "failed") tone = "failed";
      icon = badgeIcon || "ti-info-circle";
    }
  } else if (role === "user") {
    tone = "user";
    icon = "ti-user";
  } else if (role === "assistant") {
    tone = "assistant";
    icon = "ti-sparkles";
  }
  let author = "Cockpit";
  if (role === "user") {
    author = bubble.querySelector("[data-assistant-from]")?.getAttribute("data-from-author")?.trim()
      || bubble.querySelector(":scope > div span.fw-medium")?.textContent?.trim()
      || "You";
  } else if (role === "assistant") {
    author = host?.getAttribute("coder-label")?.trim()
      || bubble.querySelector(":scope > div span.fw-medium")?.textContent?.trim()
      || "Assistant";
  }
  return { messageId, role, author, headline, tone, icon, url: quoteUrl(host, messageId) };
}

function readSelectionMeta(range, message, host) {
  const card = quoteCardHolding(range, message);
  if (card) return readCardMeta(card, host);
  return readBubbleMeta(message, host);
}

function isEditable(node) {
  if (!node || node === document.body) return false;
  return Boolean(node.closest?.("input, textarea, select, [contenteditable]"));
}

function overlayOpen() {
  return Boolean(document.querySelector(".modal.show, .swal2-container, .dc-context-menu"));
}

// Keep captured text and metadata across streaming redraws so a redraw never
// drops a pending quote. A mouse gets the toolbar beside its selection, a finger
// gets Quote on button, the one at the end of the message box: onFace tells the
// owner of its face, busy says when that button is the recorder's.
export function watchQuote(host, { log, scroller, earlier, input, button, pop, hears, busy, onFace, onQuote, signal }) {
  watchQuoteCards(host, { log, scroller, earlier, signal });
  if (!log || !scroller || !input || !pop) return;
  const quoteBtn = pop.querySelector("[data-assistant-quote]");
  const copyBtn = pop.querySelector("[data-assistant-quote-copy]");
  if (!quoteBtn) return;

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

  const dropped = () => Boolean(held) && (!held.message.isConnected || !held.start.isConnected);

  const redrawn = () => dropped() && Boolean(log.querySelector(`[data-message-id="${CSS.escape(held.message.dataset.messageId)}"]`));

  const leaving = new MutationObserver(() => {
    if (dropped()) read();
  });

  const wear = (on) => {
    if (on === worn) return;
    worn = on;
    if (on) leaving.observe(log, { childList: true, subtree: true });
    else leaving.disconnect();
    onFace(on);
  };

  const wears = () => worn && !busy?.();

  const lapse = (entry) => {
    lapsed = { host, entry, until: performance.now() + LATE_TAP_MS };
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
    const clean = cleanQuoteText(readRange(taken.range, taken.message) || taken.text);
    const meta = readSelectionMeta(taken.range, taken.message, host);
    if (!clean || !meta) return null;
    return { ...taken, clean, meta };
  };

  const overBox = (width, height) => {
    const form = input.form.getBoundingClientRect();
    return { left: (form.left + form.right - width) / 2, top: input.getBoundingClientRect().bottom - height };
  };

  const beside = (rects, view, width, height) => {
    const last = held.backward ? rects[0] : rects[rects.length - 1];
    if (!last || last.bottom < view.top || last.top > view.bottom) return null;
    const above = (top) => top - height - GAP_PX;
    const tops = held.backward
      ? [above(last.top), Math.max(...rects.map((rect) => rect.bottom)) + GAP_PX]
      : [last.bottom + GAP_PX, above(Math.min(...rects.map((rect) => rect.top)))];
    const end = host.querySelector("[data-chat-end]")?.getBoundingClientRect();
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
    if (!held || held.touch || pop.hidden && dragging) return;
    pop.hidden = false;
    if (dropped()) return;
    const view = scroller.getBoundingClientRect();
    const rects = [...held.range.getClientRects()].filter((rect) => rect.width > 0);
    const { width, height } = pop.getBoundingClientRect();
    const at = beside(rects, view, width, height) || overBox(width, height);
    pop.style.left = `${Math.round(at.left)}px`;
    pop.style.top = `${Math.round(at.top)}px`;
  };

  const read = () => {
    if (copying) return;
    const taken = input.disabled ? null : selected(log);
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
    if (ended && redrawn()) {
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
    if (held && !selected(log)) read();
  };

  // What the finger went down on counts, whatever the button wears once it is
  // lifted: the face can turn under it, iOS drops a selection at the touch.
  const pressOn = () => {
    if (wears()) return { quote: true, entry: held };
    if (lapsed && performance.now() < lapsed.until && !busy?.()) return { quote: true, entry: lapsed.host === host ? lapsed.entry : null };
    return { quote: false };
  };

  const commit = (entry, focus = true) => {
    if (!entry) return;
    const text = cleanQuoteText((!dropped() && entry.range && entry.message?.isConnected && readRange(entry.range, entry.message)) || entry.clean || entry.text);
    const meta = entry.meta || (entry.range && entry.message?.isConnected ? readSelectionMeta(entry.range, entry.message, host) : null);
    hide();
    if (!text || !meta?.messageId) return;
    document.getSelection()?.removeAllRanges();
    onQuote?.({ ...meta, text, whole: false }, { focus });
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
    const headQuote = event.target.closest?.("[data-assistant-quote-msg]");
    pressed = Boolean(press?.quote) || pop.contains(event.target) || Boolean(headQuote && log.contains(headQuote));
    if (pressed) return;
    touch = event.pointerType === "touch";
    dragging = !touch;
    if (held && !selected(log)) hide();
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
  log.addEventListener("mousedown", (event) => {
    if (event.target.closest("[data-assistant-quote-msg]")) event.preventDefault();
  }, { signal });

  log.addEventListener("click", (event) => {
    const trigger = event.target.closest("[data-assistant-quote-msg]");
    if (!trigger || !log.contains(trigger) || input.disabled) return;
    const bubble = trigger.closest("[data-assistant-message]");
    if (!bubble || !log.contains(bubble) || !bubble.getAttribute("data-message-id")) return;
    event.preventDefault();
    pressed = false;
    const active = selected(log);
    let entry = null;
    let whole = false;
    if (active && active.message === bubble) {
      entry = capture(active);
    } else if (held && held.message === bubble) {
      entry = held.meta ? held : capture(held);
    } else {
      const text = cleanQuoteText(readMessageQuote(bubble));
      const meta = readBubbleMeta(bubble, host);
      if (text && meta) {
        entry = { clean: text, meta };
        whole = true;
      }
    }
    hide();
    if (!entry?.clean || !entry?.meta?.messageId) return;
    document.getSelection()?.removeAllRanges();
    onQuote?.({ ...entry.meta, text: entry.clean, whole });
  }, { signal });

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
    const text = cleanQuoteText((!dropped() && readRange(held.range, held.message)) || held.clean || held.text);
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

  document.addEventListener("keydown", (event) => {
    if (input.disabled || (hears && !hears()) || overlayOpen()) return;
    if (event.key === "Escape") {
      if ((pop.hidden && !worn) || busy?.()) return;
      event.preventDefault();
      document.getSelection()?.removeAllRanges();
      hide();
      return;
    }
    if ((event.key !== "q" && event.key !== "Q") || event.ctrlKey || event.metaKey || event.altKey || event.isComposing) return;
    if (isEditable(document.activeElement) || isEditable(event.target)) return;
    if (dragging) return;
    const active = selected(log);
    const target = active ? capture(active) : (!pop.hidden || worn ? held : null);
    if (!target) return;
    event.preventDefault();
    commit(target);
  }, { signal });

  scroller.addEventListener("scroll", () => {
    if (held?.touch) return;
    if (dropped()) hide();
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
}

function selected(log) {
  const selection = document.getSelection();
  if (!selection || selection.isCollapsed || !selection.rangeCount) return null;
  const range = selection.getRangeAt(0);
  const message = messageHolding(range, log);
  const text = message ? selection.toString() : "";
  if (!text.trim()) return null;
  const backward = selection.focusNode === range.startContainer && selection.focusOffset === range.startOffset;
  const part = range.cloneRange();
  if (!message.contains(part.startContainer)) part.setStart(message, 0);
  if (!message.contains(part.endContainer)) part.setEnd(message, message.childNodes.length);
  return { text, message, start: part.startContainer, range: part, backward };
}

function messageOf(node, log) {
  const element = node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement;
  const message = element?.closest("[data-assistant-message]");
  if (!message || !log.contains(message)) return null;
  return message.getAttribute("data-message-id") ? message : null;
}

function messageHolding(range, log) {
  const message = messageOf(range.startContainer, log) || messageOf(range.endContainer, log);
  if (!message) return null;
  if (!message.contains(range.startContainer)) {
    const before = document.createRange();
    before.setStart(range.startContainer, range.startOffset);
    before.setEndBefore(message);
    if (!blank(before)) return null;
  }
  if (!message.contains(range.endContainer)) {
    const after = document.createRange();
    after.setStartAfter(message);
    after.setEnd(range.endContainer, range.endOffset);
    if (!blank(after)) return null;
  }
  return message;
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
function readRange(range, message) {
  const items = [...message.querySelectorAll("li")].filter((li) => range.intersectsNode(li));
  const copy = range.cloneContents();
  const clones = copy.querySelectorAll("li");
  if (clones.length === items.length) items.forEach((li, i) => listed(range, li) && clones[i].prepend(marker(li)));
  for (const node of copy.querySelectorAll("img, video, audio, canvas, iframe, template, script")) node.remove();
  for (const node of [...copy.querySelectorAll("*")].filter((el) => el.localName.includes("-"))) node.replaceWith(...node.childNodes);
  let root = copy;
  for (let up = range.commonAncestorContainer; up && up !== message && message.contains(up); up = up.parentNode) {
    if (up.nodeType !== Node.ELEMENT_NODE) continue;
    const shell = up.cloneNode(false);
    shell.append(root);
    root = shell;
  }
  const holder = message.cloneNode(false);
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

function readNodeText(source, message) {
  const copy = source.cloneNode(true);
  for (const node of copy.querySelectorAll(".dc-quote-stack, img, video, audio, canvas, iframe, template, script, style")) node.remove();
  for (const li of copy.querySelectorAll("li")) {
    if (li.textContent.trim()) li.prepend(marker(li));
  }
  for (const node of [...copy.querySelectorAll("*")].filter((el) => el.localName.includes("-"))) node.replaceWith(...node.childNodes);
  const holder = message.cloneNode(false);
  holder.removeAttribute("id");
  Object.assign(holder.style, { position: "fixed", left: "-10000px", top: "0", opacity: "0", pointerEvents: "none", contentVisibility: "visible" });
  holder.append(copy);
  for (const node of holder.querySelectorAll("[id]")) node.removeAttribute("id");
  document.body.append(holder);
  const text = holder.innerText;
  holder.remove();
  return cleanQuoteText(text);
}

function marker(li) {
  const list = li.parentElement;
  if (list?.localName !== "ol") return "- ";
  const start = Number.parseInt(list.getAttribute("start") || "1", 10);
  return `${(Number.isNaN(start) ? 1 : start) + [...list.children].indexOf(li)}. `;
}
