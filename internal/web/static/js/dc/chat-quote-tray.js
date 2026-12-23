import { notifyInfo } from "@dc/toast";
import { jumpToQuote } from "@dc/chat-quote-spot";
import { cleanQuoteText } from "@dc/chat-quote";

const MAX_QUOTES = 10;
const CARD_LONG_LINES = 4;
const CARD_LONG_RUNES = 260;
const REPLY_MAX_PX = 96;
const PULSE_MS = 700;
const COARSE = window.matchMedia?.("(pointer: coarse)").matches ?? false;
const TRAY_CONTROL = "[data-quote-tray-clear], [data-quote-tray-remove], [data-quote-tray-expand], [data-quote-tray-comment], [data-quote-tray-jump]";
const VALID_TONES = new Set(["user", "assistant", "done", "blocked", "failed", "event", "info"]);
const ICON_RE = /^ti-[a-z0-9-]+$/;

function safeTone(tone) {
  return VALID_TONES.has(tone) ? tone : "info";
}

function safeIcon(icon) {
  return ICON_RE.test(icon || "") ? icon : "ti-info-circle";
}

function safeHref(url) {
  const value = String(url || "").trim();
  return value.startsWith("/") && !value.startsWith("//") ? value : "";
}

function isCardLong(text) {
  const value = String(text || "");
  return value.split("\n").length - 1 >= CARD_LONG_LINES || Array.from(value).length > CARD_LONG_RUNES;
}

function normalizeEntry(raw) {
  if (!raw || typeof raw !== "object") return null;
  const messageId = String(raw.messageId || "").trim();
  const text = cleanQuoteText(raw.text || "");
  if (!messageId || !text) return null;
  const comment = cleanQuoteText(raw.comment || "");
  return {
    messageId,
    role: String(raw.role || ""),
    author: String(raw.author || ""),
    headline: String(raw.headline || ""),
    tone: safeTone(raw.tone),
    icon: safeIcon(raw.icon),
    text,
    comment,
    whole: Boolean(raw.whole),
    url: safeHref(raw.url),
    expanded: false,
    editing: Boolean(comment),
  };
}

function quoteSignature(items) {
  if (!items || !items.length) return "";
  return JSON.stringify(items.map((q) => [q.messageId, cleanQuoteText(q.text), cleanQuoteText(q.comment), Boolean(q.whole)]));
}

function frameHeader(q) {
  const headline = String(q.headline || "").replace(/\s+/g, " ").trim();
  if (headline) return `Quoted from Cockpit note ${JSON.stringify(headline)}:`;
  if (q.role === "cockpit") return "Quoted from a Cockpit note:";
  if (q.role === "user") {
    const author = String(q.author || "").replace(/\s+/g, " ").trim();
    if (author && author !== "You") return `Quoted from ${author}:`;
    return "Quoted from the user's earlier message:";
  }
  if (q.role === "assistant") return "Quoted from your earlier answer:";
  return "Quoted from an earlier message:";
}

export function estimateQuotesBytes(items, mainText = "") {
  const prompt = String(mainText || "");
  if (!items || !items.length) return new TextEncoder().encode(prompt).length;
  const slash = /^\/[A-Za-z0-9:_-]+(?:\s|$)/.test(prompt);
  const blocks = items.map((q) => {
    const lines = cleanQuoteText(q.text).split("\n").map((line) => `> ${line}`).join("\n");
    const comment = cleanQuoteText(q.comment);
    return comment ? `${frameHeader(q)}\n${lines}\n\n${comment}` : `${frameHeader(q)}\n${lines}`;
  });
  let framed = "";
  if (slash) {
    framed = `${prompt.replace(/\n+$/, "")}\n\n${blocks.join("\n\n")}`;
  } else {
    framed = blocks.join("\n\n");
    if (prompt) framed += `\n\n${prompt}`;
  }
  return new TextEncoder().encode(framed).length;
}

function growReply(area) {
  if (!area || !area.getClientRects().length) return;
  area.style.height = "auto";
  area.style.height = `${Math.min(area.scrollHeight, REPLY_MAX_PX)}px`;
  area.style.overflowY = area.scrollHeight > REPLY_MAX_PX ? "auto" : "hidden";
}

function iconEl(name, extra = "") {
  const el = document.createElement("i");
  el.className = extra ? `ti ${name} ${extra}` : `ti ${name}`;
  el.setAttribute("aria-hidden", "true");
  return el;
}

export function serializeQuotes(items) {
  return (items || []).map(({ messageId, text, comment, whole }) => ({ messageId, text, comment: cleanQuoteText(comment), whole: Boolean(whole) }));
}

export function buildUserBubble({ text = "", attachments = [], quotes = [], renderAttachment, writeUserText }) {
  const node = document.createElement("div");
  node.className = "dc-msg dc-msg-user";
  node.setAttribute("data-assistant-message", "");
  node.setAttribute("data-no-pe", "");
  node.setAttribute("data-role", "user");
  node.setAttribute("data-state", "complete");

  const head = document.createElement("div");
  head.className = "d-flex align-items-baseline gap-2 mb-1";
  const author = document.createElement("span");
  author.className = "text-secondary small fw-medium text-truncate";
  author.textContent = "You";
  const stamp = document.createElement("dc-time");
  stamp.setAttribute("datetime", new Date().toISOString());
  stamp.className = "text-secondary small flex-shrink-0";
  head.append(author, stamp);
  node.append(head);

  if (quotes.length) {
    const stack = document.createElement("div");
    stack.className = "dc-quote-stack";
    stack.setAttribute("data-quote-stack", "");
    for (const q of quotes) {
      const entry = document.createElement("div");
      entry.className = "dc-quote-entry";
      entry.setAttribute("data-quote-entry", "");

      const long = isCardLong(q.text);
      const card = document.createElement("div");
      card.className = "dc-quote-card";
      card.setAttribute("data-quote-card", "");
      card.setAttribute("data-quote-id", q.messageId);
      card.setAttribute("data-quote-tone", safeTone(q.tone));
      if (q.whole) card.setAttribute("data-quote-whole", "");
      if (long) card.setAttribute("data-quote-long", "");

      const href = safeHref(q.url);
      const cardHead = document.createElement(href ? "a" : "div");
      cardHead.className = "dc-quote-head";
      if (href) {
        cardHead.href = href;
        cardHead.setAttribute("data-quote-jump", q.messageId);
        cardHead.title = "Jump to message";
      }
      cardHead.append(iconEl(safeIcon(q.icon), "dc-quote-icon"));
      const cardAuthor = document.createElement("span");
      cardAuthor.className = "dc-quote-author";
      cardAuthor.textContent = q.author || "You";
      cardHead.append(cardAuthor);
      if (q.headline) {
        const sep = document.createElement("span");
        sep.className = "dc-quote-sep";
        sep.setAttribute("aria-hidden", "true");
        sep.textContent = "·";
        const headline = document.createElement("span");
        headline.className = "dc-quote-headline";
        headline.textContent = q.headline;
        cardHead.append(sep, headline);
      }
      if (href) cardHead.append(iconEl("ti-arrow-up-right", "dc-quote-jump"));
      card.append(cardHead);

      const cardBody = document.createElement("div");
      cardBody.className = "dc-quote-body";
      cardBody.setAttribute("data-quote-body", "");
      cardBody.textContent = q.text;
      card.append(cardBody);

      const toggle = document.createElement("button");
      toggle.type = "button";
      toggle.className = "dc-quote-toggle";
      toggle.setAttribute("data-quote-toggle", "");
      toggle.setAttribute("aria-expanded", "false");
      toggle.hidden = !long;
      toggle.textContent = "Show more";
      card.append(toggle);
      entry.append(card);

      const comment = cleanQuoteText(q.comment);
      if (comment) {
        const reply = document.createElement("div");
        reply.className = "dc-quote-reply text-break";
        reply.setAttribute("data-quote-reply", "");
        writeUserText(reply, comment);
        entry.append(reply);
      }
      stack.append(entry);
    }
    node.append(stack);
  }

  const body = document.createElement("div");
  body.className = "text-break";
  body.setAttribute("data-assistant-text", "");
  if (text) writeUserText(body, text);
  node.append(body);

  if (attachments.length && renderAttachment) {
    const files = document.createElement("div");
    files.className = "d-flex flex-column gap-2 mt-2";
    files.setAttribute("data-assistant-files", "");
    files.append(...attachments.map((file) => renderAttachment(file)));
    node.append(files);
  }
  return node;
}

export class QuoteTray {
  constructor({ container, input, earlier, scroller, signal, onChange, onSubmit }) {
    this.container = container;
    this.input = input;
    this.getEarlier = earlier;
    this.scroller = scroller;
    this.signal = signal;
    this.onChange = onChange;
    this.onSubmit = onSubmit;
    this.items = [];
    this.pairable = false;
    this.rendering = false;
    this.defaultPlaceholder = input?.getAttribute("placeholder") || "What to do?";
    this.pulseTimers = new WeakMap();
    if (this.container) this.wire();
  }

  wire() {
    const { container, signal } = this;
    container.addEventListener("mousedown", (event) => {
      if (event.target.closest(TRAY_CONTROL)) event.preventDefault();
    }, { signal });

    container.addEventListener("click", (event) => {
      if (event.target.closest("[data-quote-tray-clear]")) {
        event.preventDefault();
        this.clear();
        if (!COARSE) this.input?.focus();
        return;
      }
      const card = event.target.closest("[data-quote-tray-card]");
      if (!card) return;
      const index = Number(card.dataset.quoteIndex);
      const item = this.items[index];
      if (!item) return;

      if (event.target.closest("[data-quote-tray-remove]")) {
        event.preventDefault();
        this.items.splice(index, 1);
        this.collapseEmptyReplies();
        if (!this.items.length) this.pairable = false;
        this.render();
        this.onChange?.({ immediate: true });
        if (!COARSE) this.input?.focus();
        return;
      }

      const expand = event.target.closest("[data-quote-tray-expand]");
      if (expand) {
        event.preventDefault();
        item.expanded = !item.expanded;
        card.toggleAttribute("data-quote-expanded", item.expanded);
        this.syncCardExpandButton(card, item.expanded);
        return;
      }

      if (event.target.closest("[data-quote-tray-comment]")) {
        event.preventDefault();
        if (item.editing && !cleanQuoteText(item.comment)) {
          this.collapseCardReply(card, item);
          this.input?.focus();
          return;
        }
        const collapsed = this.collapseEmptyReplies(item);
        const opened = !item.editing;
        if (opened) item.editing = true;
        if (collapsed || opened) this.render();
        const area = this.replyInput(index);
        if (area) {
          this.growReply(area);
          area.focus();
          area.setSelectionRange(area.value.length, area.value.length);
        }
        return;
      }

      const jump = event.target.closest("[data-quote-tray-jump]");
      const onBody = !jump && Boolean(event.target.closest("[data-quote-tray-body]"));
      if (onBody) {
        const sel = document.getSelection();
        if (sel && !sel.isCollapsed && sel.toString().trim()) return;
      }
      if (jump || onBody) {
        event.preventDefault();
        void jumpToQuote({
          earlier: this.getEarlier?.(),
          scroller: this.scroller,
          messageId: item.messageId,
          text: item.text,
          whole: item.whole,
          signal: this.signal,
        });
      }
    }, { signal });

    container.addEventListener("input", (event) => {
      const area = event.target.closest("[data-quote-tray-reply-input]");
      if (!area) return;
      const card = area.closest("[data-quote-tray-card]");
      const item = card ? this.items[Number(card.dataset.quoteIndex)] : null;
      if (!item) return;
      item.comment = area.value;
      this.growReply(area);
      this.syncCardCommentButton(card, item);
      this.syncPlaceholder();
      this.onChange?.({ immediate: false });
    }, { signal });

    container.addEventListener("keydown", (event) => {
      const area = event.target.closest("[data-quote-tray-reply-input]");
      if (!area) return;
      if (event.key === "Enter" && !COARSE && !event.shiftKey && !event.isComposing) {
        event.preventDefault();
        this.onSubmit?.();
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        const card = area.closest("[data-quote-tray-card]");
        const item = card ? this.items[Number(card.dataset.quoteIndex)] : null;
        if (item && !cleanQuoteText(area.value)) {
          this.collapseCardReply(card, item);
        }
        this.input?.focus();
      }
    }, { signal });

    container.addEventListener("focusout", (event) => {
      if (this.rendering) return;
      const area = event.target.closest("[data-quote-tray-reply-input]");
      if (!area) return;
      const card = area.closest("[data-quote-tray-card]");
      const item = card ? this.items[Number(card.dataset.quoteIndex)] : null;
      if (!item || !item.editing || cleanQuoteText(area.value)) return;
      if (event.relatedTarget && card.contains(event.relatedTarget) && event.relatedTarget.closest?.("[data-quote-tray-comment]")) return;
      this.collapseCardReply(card, item);
    }, { signal });

    if (typeof ResizeObserver === "function") {
      let resizeRaf = 0;
      let lastWidth = 0;
      const ro = new ResizeObserver(() => {
        const width = container.clientWidth;
        if (!width || width === lastWidth) return;
        lastWidth = width;
        if (resizeRaf) return;
        resizeRaf = window.requestAnimationFrame(() => {
          resizeRaf = 0;
          this.syncTrayOverflow();
        });
      });
      ro.observe(container);
      signal?.addEventListener("abort", () => {
        window.cancelAnimationFrame(resizeRaf);
        ro.disconnect();
      }, { once: true });
    }
  }

  syncCardExpandButton(card, expanded) {
    const expand = card?.querySelector("[data-quote-tray-expand]");
    if (!expand) return;
    expand.setAttribute("aria-expanded", String(expanded));
    expand.setAttribute("aria-label", expanded ? "Show less" : "Show more");
    expand.title = expanded ? "Show less" : "Show more";
    const icon = expand.querySelector("i");
    if (icon) icon.className = `ti ${expanded ? "ti-chevron-up" : "ti-chevron-down"}`;
  }

  keepFollow(change) {
    const earlier = this.getEarlier?.();
    if (earlier?.live && earlier.follow) earlier.follow.keep(change);
    else change();
  }

  growReply(area) {
    if (!area) return;
    this.keepFollow(() => growReply(area));
  }

  measureTrayOverflow() {
    if (!this.container || !this.items.length || this.container.classList.contains("d-none")) return;
    for (const area of this.container.querySelectorAll("[data-quote-tray-reply-input]")) growReply(area);
    for (const card of this.container.querySelectorAll("[data-quote-tray-card]")) {
      const body = card.querySelector("[data-quote-tray-body]");
      const expand = card.querySelector("[data-quote-tray-expand]");
      if (!body || !expand || body.clientWidth === 0) continue;
      const item = this.items[Number(card.dataset.quoteIndex)];
      if (!item) continue;
      const wasExpanded = card.hasAttribute("data-quote-expanded");
      if (wasExpanded) card.removeAttribute("data-quote-expanded");
      const overflows = body.scrollHeight > body.clientHeight + 1;
      if (wasExpanded && overflows) {
        card.setAttribute("data-quote-expanded", "");
      } else if (wasExpanded && !overflows) {
        item.expanded = false;
        this.syncCardExpandButton(card, false);
      }
      card.toggleAttribute("data-quote-long", overflows);
      expand.hidden = !overflows;
    }
  }

  syncTrayOverflow() {
    if (!this.container || !this.items.length || this.container.classList.contains("d-none")) return;
    this.keepFollow(() => this.measureTrayOverflow());
  }

  collapseCardReply(card, item) {
    if (!item || !item.editing || cleanQuoteText(item.comment)) return false;
    item.editing = false;
    item.comment = "";
    card?.querySelector(".dc-quote-tray-reply")?.remove();
    this.syncCardCommentButton(card, item);
    this.syncPlaceholder();
    return true;
  }

  collapseEmptyReplies(except = null) {
    let changed = false;
    for (const item of this.items) {
      if (item === except || !item.editing || cleanQuoteText(item.comment)) continue;
      item.editing = false;
      item.comment = "";
      changed = true;
    }
    return changed;
  }

  replyInput(index) {
    return this.container?.querySelector(`[data-quote-tray-card][data-quote-index="${index}"] [data-quote-tray-reply-input]`) || null;
  }

  syncCardCommentButton(card, item) {
    const btn = card?.querySelector("[data-quote-tray-comment]");
    if (!btn) return;
    const has = Boolean(cleanQuoteText(item.comment));
    btn.classList.toggle("is-active", has || item.editing);
    btn.setAttribute("aria-pressed", String(has || item.editing));
    const label = has ? "Edit reply" : "Add reply";
    btn.setAttribute("aria-label", label);
    btn.title = label;
  }

  onMainInput() {
    if (this.items.length > 0 && !this.input?.value.trim()) this.pairable = true;
  }

  add(raw, { focus = true } = {}) {
    if (this.input?.disabled) return false;
    const entry = normalizeEntry(raw);
    if (!entry) return false;

    const dupIndex = this.items.findIndex((q) => q.messageId === entry.messageId && q.text === entry.text && q.whole === entry.whole);
    if (dupIndex >= 0) {
      this.pulse(dupIndex);
      if (focus) this.focusMain();
      return false;
    }
    if (this.items.length >= MAX_QUOTES) {
      notifyInfo(`At most ${MAX_QUOTES} quotes per message.`);
      return false;
    }

    if (this.items.length === 0) {
      this.pairable = !this.input?.value.trim();
    } else if (this.pairable && !cleanQuoteText(this.items[this.items.length - 1].comment) && this.input?.value.trim()) {
      const prev = this.items[this.items.length - 1];
      prev.comment = cleanQuoteText(this.input.value.trim());
      prev.editing = true;
      this.input.value = "";
    }

    this.collapseEmptyReplies();
    this.items.push(entry);
    this.render();
    const list = this.container?.querySelector(".dc-quote-tray-list");
    if (list) list.scrollTop = list.scrollHeight;
    if (focus) this.focusMain();
    this.onChange?.({ immediate: true });
    return true;
  }

  focusMain() {
    if (!this.input || this.input.disabled) return;
    this.input.focus();
    this.input.setSelectionRange(this.input.value.length, this.input.value.length);
  }

  pulse(index) {
    const card = this.container?.querySelector(`[data-quote-tray-card][data-quote-index="${index}"]`);
    if (!card) return;
    card.scrollIntoView({ block: "nearest" });
    card.classList.remove("dc-quote-pulse");
    void card.offsetWidth;
    card.classList.add("dc-quote-pulse");
    window.clearTimeout(this.pulseTimers.get(card));
    this.pulseTimers.set(card, window.setTimeout(() => card.classList.remove("dc-quote-pulse"), PULSE_MS));
  }

  set(rawList, { silent = false } = {}) {
    const expanded = new Set(this.items.filter((q) => q.expanded).map((q) => `${q.messageId}\0${q.text}\0${q.whole}`));
    const parsed = (Array.isArray(rawList) ? rawList : []).map(normalizeEntry).filter(Boolean).slice(0, MAX_QUOTES);
    for (const q of parsed) {
      if (expanded.has(`${q.messageId}\0${q.text}\0${q.whole}`)) q.expanded = true;
    }
    this.items = parsed;
    this.pairable = this.items.length > 0 && !this.input?.value.trim();
    this.render();
    if (!silent) this.onChange?.({ immediate: true });
  }

  restore(snapshot) {
    this.set(snapshot, { silent: true });
  }

  restoreAttr(attr) {
    if (!attr) return "";
    let parsed = [];
    try {
      parsed = JSON.parse(attr);
    } catch {
      parsed = [];
    }
    if (Array.isArray(parsed) && parsed.length) this.set(parsed, { silent: true });
    return this.signature();
  }

  clear({ silent = false } = {}) {
    this.items = [];
    this.pairable = false;
    this.render();
    if (!silent) this.onChange?.({ immediate: true });
  }

  hasComments() {
    return this.items.some((q) => Boolean(cleanQuoteText(q.comment)));
  }

  hasFocus() {
    return Boolean(this.container && document.activeElement && this.container.contains(document.activeElement));
  }

  snapshot() {
    return this.items.map((q) => ({ ...q, comment: cleanQuoteText(q.comment) }));
  }

  payload() {
    return this.items.map((q) => ({ messageId: q.messageId, text: q.text, comment: cleanQuoteText(q.comment), whole: q.whole }));
  }

  signature() {
    return quoteSignature(this.items);
  }

  signatureOf(rawList) {
    const parsed = (Array.isArray(rawList) ? rawList : []).map(normalizeEntry).filter(Boolean).slice(0, MAX_QUOTES);
    return quoteSignature(parsed);
  }

  differsFromAttr(attr) {
    let parsed = [];
    try {
      parsed = JSON.parse(attr || "[]");
    } catch {
      parsed = [];
    }
    return this.signatureOf(parsed) !== this.signature();
  }

  framedBytes(mainText) {
    return estimateQuotesBytes(this.items, mainText);
  }

  syncPlaceholder() {
    if (!this.input) return;
    if (!this.items.length) {
      this.input.placeholder = this.defaultPlaceholder;
      return;
    }
    if (this.items.every((q) => Boolean(cleanQuoteText(q.comment)))) {
      this.input.placeholder = "Add a note";
      return;
    }
    this.input.placeholder = this.items.length === 1 ? "Reply to quote" : `Reply to ${this.items.length} quotes`;
  }

  render() {
    this.syncPlaceholder();
    if (!this.container) return;
    if (!this.items.length) {
      if (this.container.classList.contains("d-none") && !this.container.childNodes.length) return;
      this.keepFollow(() => {
        this.rendering = true;
        try {
          this.container.classList.add("d-none");
          this.container.replaceChildren();
        } finally {
          this.rendering = false;
        }
      });
      return;
    }
    const frag = document.createDocumentFragment();
    if (this.items.length >= 2) {
      const head = document.createElement("div");
      head.className = "dc-quote-tray-head";
      const count = document.createElement("span");
      count.className = "dc-quote-tray-count";
      count.setAttribute("data-quote-tray-count", "");
      count.textContent = `${this.items.length} quotes`;
      const clearBtn = document.createElement("button");
      clearBtn.type = "button";
      clearBtn.className = "dc-quote-tray-clear";
      clearBtn.setAttribute("data-quote-tray-clear", "");
      clearBtn.textContent = "Clear all";
      head.append(count, clearBtn);
      frag.append(head);
    }

    const list = document.createElement("div");
    list.className = "dc-quote-tray-list";

    this.items.forEach((item, index) => {
      const hasComment = Boolean(cleanQuoteText(item.comment));
      const card = document.createElement("div");
      card.className = "dc-quote-tray-card";
      card.setAttribute("data-quote-tray-card", "");
      card.setAttribute("data-quote-id", item.messageId);
      card.setAttribute("data-quote-tone", item.tone);
      card.dataset.quoteIndex = String(index);
      if (item.expanded) card.setAttribute("data-quote-expanded", "");

      const top = document.createElement("div");
      top.className = "dc-quote-tray-top";

      const jump = document.createElement("button");
      jump.type = "button";
      jump.className = "dc-quote-tray-jump";
      jump.setAttribute("data-quote-tray-jump", "");
      jump.title = "Jump to message";
      jump.append(iconEl(item.icon, "dc-quote-icon"));
      const author = document.createElement("span");
      author.className = "dc-quote-author";
      author.textContent = item.author || "You";
      jump.append(author);
      if (item.headline) {
        const sep = document.createElement("span");
        sep.className = "dc-quote-sep";
        sep.setAttribute("aria-hidden", "true");
        sep.textContent = "·";
        const headline = document.createElement("span");
        headline.className = "dc-quote-headline";
        headline.textContent = item.headline;
        jump.append(sep, headline);
      }

      const actions = document.createElement("div");
      actions.className = "dc-quote-tray-actions";

      const expand = document.createElement("button");
      expand.type = "button";
      expand.className = "dc-quote-tray-btn";
      expand.setAttribute("data-quote-tray-expand", "");
      expand.setAttribute("aria-expanded", String(item.expanded));
      expand.setAttribute("aria-label", item.expanded ? "Show less" : "Show more");
      expand.title = item.expanded ? "Show less" : "Show more";
      expand.hidden = !item.expanded;
      expand.append(iconEl(item.expanded ? "ti-chevron-up" : "ti-chevron-down"));
      actions.append(expand);

      const commentBtn = document.createElement("button");
      commentBtn.type = "button";
      commentBtn.className = `dc-quote-tray-btn${hasComment || item.editing ? " is-active" : ""}`;
      commentBtn.setAttribute("data-quote-tray-comment", "");
      commentBtn.setAttribute("aria-pressed", String(hasComment || item.editing));
      const commentLabel = hasComment ? "Edit reply" : "Add reply";
      commentBtn.setAttribute("aria-label", commentLabel);
      commentBtn.title = commentLabel;
      commentBtn.append(iconEl("ti-message-2"));
      actions.append(commentBtn);

      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "dc-quote-tray-btn";
      remove.setAttribute("data-quote-tray-remove", "");
      remove.setAttribute("aria-label", "Remove quote");
      remove.title = "Remove quote";
      remove.append(iconEl("ti-x"));
      actions.append(remove);

      top.append(jump, actions);
      card.append(top);

      const body = document.createElement("div");
      body.className = "dc-quote-tray-body";
      body.setAttribute("data-quote-tray-body", "");
      body.textContent = item.text;
      card.append(body);

      if (item.editing || hasComment) {
        const wrap = document.createElement("div");
        wrap.className = "dc-quote-tray-reply";
        const area = document.createElement("textarea");
        area.rows = 1;
        area.className = "dc-quote-tray-reply-input";
        area.setAttribute("data-quote-tray-reply-input", "");
        area.placeholder = "Reply to this quote";
        area.setAttribute("aria-label", "Reply to this quote");
        area.value = item.comment || "";
        wrap.append(area);
        card.append(wrap);
      }

      list.append(card);
    });

    frag.append(list);
    this.keepFollow(() => {
      this.container.classList.remove("d-none");
      this.rendering = true;
      try {
        this.container.replaceChildren(frag);
      } finally {
        this.rendering = false;
      }
      this.measureTrayOverflow();
    });
  }
}
