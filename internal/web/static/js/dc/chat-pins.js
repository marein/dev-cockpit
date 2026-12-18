import { ensureOk, postForm } from "@dc/http";
import { notifyError } from "@dc/toast";
import { flash } from "@dc/dom";

// The pins of a conversation, the owner's page and a guest's alike: the mark
// on every pinned bubble, on the owner's the control that sets it, and what
// the pin bar over the thread asks: whether the thread shows a message now
// and the landing on one. Every
// newer reading of the pins is told to the page as dc:pins, the bar pulls
// itself on it.

function showPinned(bubble, pinned) {
  bubble.toggleAttribute("data-pinned", pinned);
  for (const node of bubble.querySelectorAll("[data-pin-on]")) node.hidden = !pinned;
  for (const node of bubble.querySelectorAll("[data-pin-off]")) node.hidden = pinned;
  const button = bubble.querySelector("[data-assistant-pin]");
  if (!button) return;
  button.setAttribute("aria-pressed", String(pinned));
  button.classList.toggle("btn-orange", pinned);
  button.classList.toggle("btn-ghost-secondary", !pinned);
}

// A bubble carries the revision of the pins its render read, a reading of
// the stream carries its own. Each bubble shows the newer of the two, so a
// batch rendered before a pin moved and inserted after its frame came still
// ends up right, and a bubble already at the reading's revision is left
// alone. A message the owner is setting shows what they asked for until the
// server answered the last of it, and holds no revision meanwhile, so the
// next reading settles it whatever revision it was rendered with.
export class ChatPins {
  constructor(host, log, postUrl, signal, earlier = null) {
    this.host = host;
    this.log = log;
    this.postUrl = postUrl;
    this.signal = signal;
    this.earlier = earlier;
    this.reading = null;
    this.asked = new Map();
    host.addEventListener("dc-assistant-jump", (event) => {
      const id = event.detail?.message;
      if (!id || !earlier) return;
      event.preventDefault();
      void this.jump(id);
    }, { signal });
    host.addEventListener("dc-assistant-in-view", (event) => {
      if (earlier?.shows(event.detail?.message || "")) event.preventDefault();
    }, { signal });
    if (postUrl) {
      host.addEventListener("click", (event) => {
        const button = event.target.closest("[data-assistant-pin]");
        const bubble = button?.closest("[data-assistant-message]");
        if (!bubble || !host.contains(bubble)) return;
        event.preventDefault();
        this.toggle(bubble);
      }, { signal });
    }
    const added = new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) {
          if (node.nodeType === Node.ELEMENT_NODE && node.hasAttribute("data-pin-rev")) this.paint(node);
        }
      }
    });
    added.observe(log, { childList: true });
    signal.addEventListener("abort", () => added.disconnect());
  }

  apply(pins) {
    if (!pins) return;
    const own = this.host.getAttribute("assistant-id");
    if (own && pins.assistant && pins.assistant !== own) return;
    if (this.reading && pins.rev <= this.reading.rev) return;
    this.reading = { rev: pins.rev, ids: new Set((pins.pins || []).map((pin) => pin.message)) };
    for (const bubble of this.log.querySelectorAll("[data-assistant-message][data-pin-rev]")) this.paint(bubble);
    document.dispatchEvent(new CustomEvent("dc:pins", { detail: { assistant: pins.assistant || own, rev: pins.rev } }));
  }

  // jump lands on a pinned message the way a notification's link does, the
  // batch that starts at it brought in where the thread does not hold it,
  // and marks it.
  async jump(id) {
    if (!this.earlier.land(id)) await this.earlier.loading;
    const bubble = this.earlier.bubble(id);
    if (bubble) flash(bubble, this.signal);
  }

  paint(bubble) {
    const id = bubble.dataset.messageId;
    if (this.asked.has(id)) {
      this.showAsked(bubble, this.asked.get(id).pinned);
      return;
    }
    if (this.reading && Number(bubble.dataset.pinRev) < this.reading.rev) this.settle(bubble);
  }

  settle(bubble) {
    showPinned(bubble, this.reading.ids.has(bubble.dataset.messageId));
    bubble.dataset.pinRev = String(this.reading.rev);
  }

  showAsked(bubble, pinned) {
    showPinned(bubble, pinned);
    bubble.dataset.pinRev = "-1";
  }

  bubbles(id) {
    return this.host.querySelectorAll(`[data-assistant-message][data-message-id="${CSS.escape(id)}"]`);
  }

  // One post per message at a time, the next carries the state the last tap
  // asked for, so the server sees the taps in order and the last one wins.
  toggle(bubble) {
    const id = bubble.dataset.messageId;
    const pinned = !bubble.hasAttribute("data-pinned");
    const ask = this.asked.get(id);
    for (const node of this.bubbles(id)) this.showAsked(node, pinned);
    if (ask) {
      ask.pinned = pinned;
      return;
    }
    this.asked.set(id, { pinned, sent: null, was: !pinned });
    void this.send(id);
  }

  async send(id) {
    const ask = this.asked.get(id);
    try {
      while (ask.sent !== ask.pinned) {
        ask.sent = ask.pinned;
        const response = await postForm(this.postUrl, { form: "pin", message: id, pinned: String(ask.sent) });
        await ensureOk(response, "The pin could not be saved.");
        const data = await response.json().catch(() => ({}));
        ask.was = ask.sent;
        this.apply(data.pins);
      }
    } catch (error) {
      notifyError(error);
      ask.pinned = ask.was;
    } finally {
      this.asked.delete(id);
      for (const node of this.bubbles(id)) {
        if (this.reading) this.settle(node);
        else this.showAsked(node, ask.pinned);
      }
    }
  }
}
