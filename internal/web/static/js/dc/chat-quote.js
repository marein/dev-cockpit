import { appPath } from "@dc/http";
import { watchQuoteCards } from "@dc/chat-quote-spot";
import { cleanQuoteText, marker, watchSelection } from "@dc/quote-selection";

const QUOTE_CLASS = "text-secondary my-1 py-1 ps-3 pe-2 dc-user-quote";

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
  const card = startEl?.closest?.("[data-quote-card]");
  if (!card || !message.contains(card)) return null;
  return endEl?.closest?.("[data-quote-card]") === card ? card : null;
}

function readCardMeta(card, host) {
  const messageId = card.getAttribute("data-quote-id") || "";
  const file = card.getAttribute("data-quote-file") || "";
  if (!messageId && !file) return null;
  const tone = card.getAttribute("data-quote-tone") || "info";
  const role = tone === "user" ? "user" : tone === "assistant" || tone === "event" ? "assistant" : "cockpit";
  const author = card.querySelector(".dc-quote-author")?.textContent?.trim() || "";
  const headline = card.querySelector(".dc-quote-headline")?.textContent?.trim() || "";
  const icon = readIcon(card.querySelector(".dc-quote-icon"), "ti-info-circle");
  const href = card.querySelector("[data-quote-jump]")?.getAttribute("href");
  if (file) return { file, author, headline, tone, icon, url: href };
  const url = href || quoteUrl(host, messageId);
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

// watchQuote quotes messages of a thread, a passage by selection
// (@dc/quote-selection) or a whole message by the quote icon in its head. The event
// dc-file-quote brings a quote from the Files tab, dc-quotes-answer puts the caret
// into the message box.
export function watchQuote(host, { log, scroller, earlier, input, button, pop, hears, busy, onFace, onQuote, signal }) {
  watchQuoteCards(host, { log, scroller, earlier, signal });
  if (!log || !scroller || !input || !pop) return;
  const selection = watchSelection({
    root: log,
    scroller,
    pop,
    button,
    boxOf: (element) => element.closest('[data-assistant-message][data-message-id]:not([data-message-id=""])'),
    metaOf: (range, message) => readSelectionMeta(range, message, host),
    redrawn: (message) => Boolean(log.querySelector(`[data-message-id="${CSS.escape(message.dataset.messageId)}"]`)),
    spare(width, height) {
      const form = input.form.getBoundingClientRect();
      return { left: (form.left + form.right - width) / 2, top: input.getBoundingClientRect().bottom - height };
    },
    keepOff: () => host.querySelector("[data-chat-end]")?.getBoundingClientRect(),
    holds: (target) => {
      const head = target.closest?.("[data-assistant-quote-msg]");
      return Boolean(head && log.contains(head));
    },
    off: () => input.disabled,
    hears,
    busy,
    onFace,
    onQuote,
    signal,
  });

  host.addEventListener("dc-file-quote", ({ detail }) => { detail.outcome = onQuote(detail.quote, detail); }, { signal });
  host.addEventListener("dc-quotes-answer", (event) => {
    if (input.disabled) return;
    event.preventDefault();
    input.focus();
    input.setSelectionRange(input.value.length, input.value.length);
  }, { signal });

  log.addEventListener("mousedown", (event) => {
    if (event.target.closest("[data-assistant-quote-msg]")) event.preventDefault();
  }, { signal });

  log.addEventListener("click", (event) => {
    const trigger = event.target.closest("[data-assistant-quote-msg]");
    if (!trigger || !log.contains(trigger) || input.disabled) return;
    const bubble = trigger.closest("[data-assistant-message]");
    if (!bubble || !log.contains(bubble) || !bubble.getAttribute("data-message-id")) return;
    event.preventDefault();
    let entry = selection.take(bubble);
    const whole = entry === undefined;
    if (whole) entry = { clean: cleanQuoteText(readMessageQuote(bubble)), meta: readBubbleMeta(bubble, host) };
    if (!entry?.clean || !entry.meta) return;
    document.getSelection()?.removeAllRanges();
    onQuote({ ...entry.meta, text: entry.clean, whole });
  }, { signal });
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
