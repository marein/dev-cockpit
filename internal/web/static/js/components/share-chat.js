import { ChatStream, appendLive, keepUnfolded, showTool, writeLive } from "@dc/chat-stream";
import { ChatFollow } from "@dc/chat-follow";
import { ChatEarlier, placeEarlier, pullPath } from "@dc/chat-earlier";
import { resolveHostlessLinks } from "@dc/docker";
import { markWorking } from "@dc/dom";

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
    this.earlier = new ChatEarlier(this.thread, this.log, this.follow);
    resolveHostlessLinks(this.thread);
    this.addEventListener("click", (event) => {
      const earlier = event.target.closest("[data-assistant-earlier-url]");
      if (!earlier) return;
      event.preventDefault();
      event.stopPropagation();
      void this.earlier.show(earlier);
    }, { signal });
    // A microtask later, like the owner's: a boosted navigation pushes the
    // address it lands on after the element connected.
    queueMicrotask(() => {
      if (this.ac && !this.landOnHash()) this.follow.toEnd();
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
        if (!showTool(this.liveBubble(), this.live.tool)) void this.pull();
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
      void this.pull();
    }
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

  // A pull renders the window on, the batches the guest loaded above it stay
  // as they stand. A pull that starts at a message the thread lacks leaves a
  // gap nothing could fill, it then stands alone.
  apply(html) {
    const doc = new DOMParser().parseFromString(html, "text/html");
    const fresh = doc.querySelector("[data-share-log]");
    if (!fresh) return;
    const standing = new Map([...this.log.children].map((node) => [node.dataset.messageId, node]));
    const first = standing.get(fresh.firstElementChild?.dataset.messageId);
    if (!first) placeEarlier(this.thread, this.log, doc.querySelector("[data-assistant-earlier]"));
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
    const head = doc.querySelector("[data-share-head-icon]");
    if (this.headIcon && head) markWorking(this.headIcon, head.classList.contains("working") ? Number(head.dataset.workingSince) || 0 : 0);
  }

  end() {
    this.stream?.close();
    this.stream = null;
    this.querySelector("[data-share-ended]")?.removeAttribute("hidden");
  }
}

customElements.define("dc-share-chat", ShareChat);
