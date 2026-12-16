// The quote of an assistant's thread: Quote over a selection inside one of its
// messages, and the user's bubble that shows a sent quote as one.

const COARSE = window.matchMedia?.("(pointer: coarse)").matches ?? false;

// The tag plainTextHTML gives a quote in the user's words, so the bubble a
// sent message stands in until the server's arrives swaps without a move.
const QUOTE_CLASS = "text-secondary my-1 py-1 ps-3 pe-0";

const BELOW = ["bottom-100", "start-50", "translate-middle-x", "mb-3", "dc-tap"];
const GAP_PX = 6;

function quoteText(text) {
  const lines = text.replace(/\r\n?/g, "\n").replace(/\xa0/g, " ").split("\n").map((line) => line.trimEnd());
  const kept = lines.filter((line, i) => line || (i > 0 && lines[i - 1]));
  while (kept.length && !kept[0]) kept.shift();
  while (kept.length && !kept[kept.length - 1]) kept.pop();
  return kept.map((line) => (line ? `> ${line}` : ">")).join("\n");
}

// writeUserText writes a user's words the way plainTextHTML renders them.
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

// watchQuote shows the button while the selection lies inside one message of
// the log: beside the selection's moving end under a mouse, over the thread's
// foot under a finger, out of the way of the browser's own menu. What is
// selected is kept as the selection changes, because a tap on the button can
// clear the selection before its click lands and a message drawn again while
// an answer streams drops it; the button then quotes what was selected until
// the next press elsewhere. Quote hands the lines to the composer like a hand
// off does.
export function watchQuote(host, { log, scroller, input, button, signal }) {
  if (!log || !scroller || !input || !button) return;
  let held = null;
  let touch = COARSE;
  let pressed = false;
  let dragging = false;

  const hide = () => {
    held = null;
    if (!button.hidden) button.hidden = true;
  };
  const dropped = () => Boolean(held) && (!held.message.isConnected || !held.start.isConnected);
  const place = () => {
    if (!held) return;
    button.classList.toggle("btn-sm", !touch);
    for (const name of BELOW) button.classList.toggle(name, touch);
    button.hidden = false;
    if (touch) {
      button.style.removeProperty("left");
      button.style.removeProperty("top");
      return;
    }
    if (dropped()) return;
    const rects = [...held.range.getClientRects()].filter((rect) => rect.width > 0);
    const rect = held.backward ? rects[0] : rects[rects.length - 1];
    const view = scroller.getBoundingClientRect();
    if (!rect || rect.bottom < view.top || rect.top > view.bottom) {
      button.hidden = true;
      return;
    }
    const base = button.offsetParent?.getBoundingClientRect() || view;
    const width = button.offsetWidth;
    const height = button.offsetHeight;
    let top = held.backward ? rect.top - height - GAP_PX : rect.bottom + GAP_PX;
    if (top + height > view.bottom - GAP_PX) top = rect.top - height - GAP_PX;
    top = Math.max(view.top + GAP_PX, top);
    const x = held.backward ? rect.left : rect.right;
    const left = Math.min(Math.max(x - width / 2, view.left + GAP_PX), view.right - width - GAP_PX);
    button.style.left = `${Math.round(left - base.left)}px`;
    button.style.top = `${Math.round(top - base.top)}px`;
  };
  const read = () => {
    const taken = input.disabled ? null : selected(log);
    if (taken) {
      held = taken;
      if (dragging) button.hidden = true;
      else place();
      return;
    }
    if (pressed || dropped()) return;
    hide();
  };

  document.addEventListener("selectionchange", read, { signal });
  // A mouse that still drags out the selection would run into the button, so
  // it shows once the mouse lets go.
  document.addEventListener("pointerdown", (event) => {
    pressed = button.contains(event.target);
    if (pressed) return;
    touch = event.pointerType === "touch";
    dragging = !touch;
    if (dropped()) hide();
  }, { signal, capture: true });
  for (const type of ["pointerup", "pointercancel"]) {
    document.addEventListener(type, () => {
      if (!dragging) return;
      dragging = false;
      read();
    }, { signal, capture: true });
  }
  button.addEventListener("mousedown", (event) => event.preventDefault(), { signal });
  button.addEventListener("click", () => {
    pressed = false;
    const text = held ? quoteText((!dropped() && readRange(held.range, held.message)) || held.text) : "";
    hide();
    if (!text) return;
    document.getSelection()?.removeAllRanges();
    host.dispatchEvent(new CustomEvent("dc-assistant-handoff", { cancelable: true, detail: { text: `${text}\n\n`, focus: true } }));
  }, { signal });
  scroller.addEventListener("scroll", () => {
    if (touch) return;
    if (dropped()) hide();
    else place();
  }, { signal, passive: true });
  window.addEventListener("resize", () => place(), { signal });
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
  return message && log.contains(message) ? message : null;
}

// messageHolding is the one message that holds every character of the range a
// reader sees. A triple click selects a paragraph up to the start of what
// follows, the next message or the composer at the end of one, so what lies
// outside it only has to show no text.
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

// readRange reads the range as it stands on screen. The browser's own text of
// a selection leaves out the bullets and numbers of a list, so a copy of the
// range gets them as text and is read off screen, inside copies of the
// elements around it, whose styles keep its line breaks. Media and the
// cockpit's own elements stay out of the copy, nothing in it may load or
// start.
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

// listed says whether the selection takes an item from its start, so its
// marker belongs to the quote, and holds any of its text at all.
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

function marker(li) {
  const list = li.parentElement;
  if (list?.localName !== "ol") return "- ";
  const start = Number.parseInt(list.getAttribute("start") || "1", 10);
  return `${(Number.isNaN(start) ? 1 : start) + [...list.children].indexOf(li)}. `;
}
