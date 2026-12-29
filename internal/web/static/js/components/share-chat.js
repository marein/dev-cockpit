import { ChatStream, appendLive, keepState, showTool, writeLive } from "@dc/chat-stream";
import { PULL } from "@dc/http";
import { compactConversation, syncCompact, takeContext } from "@dc/assistant-ring";
import { ChatFollow } from "@dc/chat-follow";
import { ChatEarlier, placeLine, pullPath } from "@dc/chat-earlier";
import { resolveHostlessLinks } from "@dc/docker";
import { markWorking } from "@dc/dom";
import { ChatPins } from "@dc/chat-pins";
import { watchQuote } from "@dc/chat-quote";
import { watchQuoteCards } from "@dc/chat-quote-spot";
import { ShareComposer } from "@dc/share-composer";

// A bubble that stands keeps what the guest unfolded in it until it moves:
// its state, or the questions it asks, which end while its state holds.
function settled(bubble) {
  return `${bubble.dataset.state}:${bubble.querySelector("[data-choices-state]")?.dataset.choicesState || ""}`;
}

class ShareChat extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.scroller = this.querySelector("[data-share-scroll]");
    this.thread = this.querySelector("[data-share-thread]");
    this.log = this.thread?.querySelector("[data-share-log]");
    this.headIcon = this.querySelector("[data-share-head-icon]");
    if (!this.scroller || !this.log) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.live = null;
    this.over = false;
    this.follow = new ChatFollow(this.scroller, { button: this.querySelector("[data-chat-end]"), signal });
    this.earlier = new ChatEarlier(this.thread, this.log, this.follow, signal, () => void this.pull());
    this.pins = new ChatPins(this, this.log, "", signal, this.earlier);
    const form = this.querySelector("[data-share-composer]");
    this.composer = form ? new ShareComposer(form, { root: this, follow: this.follow, scroller: this.scroller, earlier: this.earlier, sent: () => this.pull(), signal }) : null;
    this.busy(Number(this.headIcon?.dataset.workingSince) || 0);
    if (this.composer) this.write(signal);
    else watchQuoteCards(this, { log: this.log, scroller: this.scroller, earlier: this.earlier, signal });
    resolveHostlessLinks(this.thread);
    // A microtask later, like the owner's: a boosted navigation pushes the
    // address it lands on after the element connected.
    queueMicrotask(() => {
      if (!this.ac) return;
      if (!this.landOnHash()) this.follow.toEnd();
      this.earlier.start(true);
    });
    this.stream = new ChatStream(this.getAttribute("stream-url"), {
      onFrame: (frame) => this.onFrame(frame),
      onOpen: () => {
        this.live = null;
        this.over = false;
        void this.pull();
      },
      onClosed: () => this.end(),
    });
    this.stream.open();
    document.addEventListener("visibilitychange", () => this.stream?.check(), { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.stream?.close();
    this.stream = null;
  }

  // busy marks since when a turn or a compaction runs, 0 for none.
  busy(since) {
    this.toggleAttribute("running", since > 0);
    if (this.headIcon) markWorking(this.headIcon, since);
    syncCompact(this, since > 0);
  }

  async compact() {
    if (await compactConversation(this, this.getAttribute("page-url"))) void this.pull();
  }

  // What a guest who may write does in the thread itself: quote it, answer its
  // questions, take a waiting message back and compact it.
  write(signal) {
    const { log, scroller, earlier, composer } = this;
    this.querySelector("[data-assistant-compact]")?.addEventListener("click", () => void this.compact(), { signal });
    watchQuote(this, { log, scroller, earlier, input: composer.input, button: composer.button, pop: this.querySelector("[data-assistant-quote-pop]"), onFace: (on) => composer.wearQuote(on), onQuote: (entry, how) => composer.quotes.add(entry, how), signal });
    this.addEventListener("dc-choices-send", () => this.follow.pin(), { signal });
    this.addEventListener("dc-choices-swap", () => this.follow.settle(), { signal });
    this.addEventListener("dc-choices-grow", (event) => {
      event.preventDefault();
      this.follow.keep(event.detail);
    }, { signal });
    log.addEventListener("click", async (event) => {
      const button = event.target.closest("[data-assistant-discard]");
      if (!button) return;
      const id = button.getAttribute("data-assistant-discard");
      button.disabled = true;
      if (await composer.post({ form: "discard", message_id: id }, "The message could not be taken back.")) earlier.bubble(id)?.remove();
      else button.disabled = false;
    }, { signal });
  }

  landOnHash() {
    const hash = window.location.hash;
    return hash.startsWith("#message-") && this.earlier.land(decodeURIComponent(hash.slice("#message-".length)));
  }

  onFrame(frame) {
    switch (frame.kind) {
      case "start":
        this.live = { id: frame.messageId, html: frame.html || "", text: frame.text || "", tool: null };
        this.over = false;
        this.busy(Number(frame.since || this.headIcon?.dataset.workingSince) || 0);
        this.paint(true);
        // The page says whether the guest may stop this answer.
        if (this.composer && !this.earlier.ended()) void this.pull();
        break;
      case "html":
        if (this.live?.id !== frame.messageId) break;
        this.live.html = frame.html || "";
        this.live.text = "";
        this.paint(true);
        break;
      case "delta": {
        if (this.live?.id !== frame.messageId) break;
        const text = frame.text || "";
        this.live.text += text;
        const body = this.liveBody();
        if (body) appendLive(body, text);
        break;
      }
      case "tool":
        if (this.live?.id !== frame.messageId) break;
        this.live.tool = frame.text || "";
        if (!showTool(this.liveBubble(), this.live.tool)) this.pullBubble();
        break;
      case "end":
        this.live = null;
        this.over = true;
        this.busy(0);
        this.composer?.stoppable("");
        void this.pull();
        break;
      case "message":
      case "gone":
        void this.pull();
        break;
      case "models": {
        const picks = this.querySelector("dc-assistant-picks");
        if (picks) void customElements.whenDefined("dc-assistant-picks").then(() => picks.apply(frame.models, false));
        break;
      }
      case "pins":
        this.pins.apply(frame.pins);
        break;
    }
  }

  liveBubble() {
    return this.earlier.bubble(this.live.id);
  }

  liveBody() {
    return this.liveBubble()?.querySelector("[data-assistant-text]");
  }

  // The tool frame comes once, often before the pull that brings its bubble,
  // so the live answer holds the tool's name like its text until it lands.
  paint(pullMissing) {
    if (!this.live) return;
    const body = this.liveBody();
    if (body) {
      writeLive(body, this.live.html, this.live.text);
      resolveHostlessLinks(body);
      if (this.live.tool !== null) showTool(this.liveBubble(), this.live.tool);
    } else if (pullMissing) {
      this.pullBubble();
    }
  }

  // pullBubble asks for the bubble of the live answer the thread lacks. A
  // thread that does not hold its end takes none, see apply, and every frame
  // of the answer would ask again: its bubble comes with the end.
  pullBubble() {
    if (this.earlier.ended()) void this.pull();
  }

  async pull() {
    if (this.pulling) {
      this.again = true;
      return;
    }
    this.pulling = true;
    try {
      const response = await fetch(pullPath(this.getAttribute("page-url"), this.getAttribute("pull-from")), { cache: "no-store", headers: { Accept: "text/html", ...PULL }, signal: this.ac?.signal });
      if (!response.ok) {
        this.end();
        return;
      }
      const html = await response.text();
      await this.earlier.loading;
      if (!this.ac) return;
      this.apply(html);
      this.paint(false);
    } catch (error) {
      void error;
    } finally {
      this.pulling = false;
      if (this.again && this.ac) {
        this.again = false;
        void this.pull();
      }
    }
  }

  // A pull renders the window on, the messages the guest holds above it stay
  // as they stand, as many as the thread's bound leaves room for. A pull that
  // starts at a message the thread lacks leaves a gap nothing could fill, it
  // then stands alone. A thread that does not hold its end, its reader far
  // up, takes nothing of it: the end comes with the reader. A pull asked from
  // a message so far back that it ends before the thread does says nothing of
  // the end, the next one asks for the window. An unchanged bubble never leaves
  // the page: a field in it would lose its focus and what is typed next.
  apply(html) {
    const doc = window.pe.parse(html);
    const fresh = doc.querySelector("[data-share-log]");
    if (!fresh) return;
    const head = doc.querySelector("[data-share-head-icon]");
    // The first message names the assistant.
    const title = this.querySelector("[data-share-title]");
    const name = doc.querySelector("[data-share-title]")?.textContent;
    if (title && name && title.textContent !== name) title.textContent = name;
    takeContext(this, doc);
    // The end of a turn is told a moment before the server counts it as over.
    if (head) this.busy(this.over ? 0 : Number(head.dataset.workingSince) || 0);
    this.composer?.stoppable(doc.querySelector("[data-share-stop]")?.dataset.shareStop || "");
    if (!this.earlier.ended()) return;
    if (doc.querySelector("[data-assistant-later]:not([hidden])")) {
      this.removeAttribute("pull-from");
      this.again = true;
      return;
    }
    const held = new Set([...this.log.children].map((node) => node.dataset.messageId));
    if (!this.earlier.admit([...fresh.children].filter((node) => !held.has(node.dataset.messageId)).length)) return;
    const standing = new Map([...this.log.children].map((node) => [node.dataset.messageId, node]));
    const first = standing.get(fresh.firstElementChild?.dataset.messageId);
    if (!first) placeLine(this.thread, this.log, "earlier", doc.querySelector("[data-assistant-earlier]"));
    const nodes = [...fresh.children].map((node) => {
      const old = standing.get(node.dataset.messageId);
      if (old && settled(old) === settled(node)) return old;
      keepState(old, node);
      const adopted = document.adoptNode(node);
      resolveHostlessLinks(adopted);
      window.app?.loadElements?.(adopted);
      return adopted;
    });
    const older = first?.previousElementSibling ?? null;
    const start = () => (older ? older.nextElementSibling : this.log.firstElementChild);
    const stays = new Set(nodes);
    for (let node = start(), next; node; node = next) {
      next = node.nextElementSibling;
      if (!stays.has(node)) node.remove();
    }
    let at = start();
    for (const node of nodes) {
      if (node === at) at = at.nextElementSibling;
      else this.log.insertBefore(node, at);
    }
    this.thread.querySelector("[data-share-empty]")?.toggleAttribute("hidden", this.log.children.length > 0);
    const from = doc.querySelector("dc-share-chat")?.getAttribute("pull-from");
    if (from) this.setAttribute("pull-from", from);
  }

  end() {
    this.stream?.close();
    this.stream = null;
    this.querySelector("[data-share-ended]")?.removeAttribute("hidden");
  }
}

customElements.define("dc-share-chat", ShareChat);
