import { ChatStream, appendLive, keepUnfolded, showTool, writeLive } from "@dc/chat-stream";
import { ChatFollow } from "@dc/chat-follow";
import { ChatEarlier, placeLine, pullPath } from "@dc/chat-earlier";
import { resolveHostlessLinks } from "@dc/docker";
import { markWorking } from "@dc/dom";
import { ChatPins } from "@dc/chat-pins";
import { watchQuoteCards } from "@dc/chat-quote-spot";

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
    this.follow = new ChatFollow(this.scroller, { button: this.querySelector("[data-chat-end]"), signal });
    this.earlier = new ChatEarlier(this.thread, this.log, this.follow, signal, () => void this.pull());
    this.pins = new ChatPins(this, this.log, "", signal, this.earlier);
    watchQuoteCards(this, { log: this.log, scroller: this.scroller, earlier: this.earlier, signal });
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

  landOnHash() {
    const hash = window.location.hash;
    return hash.startsWith("#message-") && this.earlier.land(decodeURIComponent(hash.slice("#message-".length)));
  }

  onFrame(frame) {
    switch (frame.kind) {
      case "start":
        this.live = { id: frame.messageId, html: frame.html || "", text: frame.text || "", tool: null };
        if (this.headIcon) markWorking(this.headIcon, Number(frame.since || this.headIcon.dataset.workingSince) || 0);
        this.paint(true);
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
        if (this.headIcon) markWorking(this.headIcon, 0);
        void this.pull();
        break;
      case "message":
      case "gone":
        void this.pull();
        break;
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
      const response = await fetch(pullPath(this.getAttribute("page-url"), this.getAttribute("pull-from")), { cache: "no-store", headers: { Accept: "text/html", "X-DC-Pull": "1" }, signal: this.ac?.signal });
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
  // the end, the next one asks for the window.
  apply(html) {
    const doc = window.pe.parse(html);
    const fresh = doc.querySelector("[data-share-log]");
    if (!fresh) return;
    const head = doc.querySelector("[data-share-head-icon]");
    if (this.headIcon && head) markWorking(this.headIcon, head.classList.contains("working") ? Number(head.dataset.workingSince) || 0 : 0);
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
      keepUnfolded(old, node);
      const adopted = document.adoptNode(node);
      resolveHostlessLinks(adopted);
      window.app?.loadElements?.(adopted);
      return adopted;
    });
    const older = first?.previousElementSibling ?? null;
    while (this.log.lastChild && this.log.lastChild !== older) this.log.lastChild.remove();
    this.log.append(...nodes);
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
