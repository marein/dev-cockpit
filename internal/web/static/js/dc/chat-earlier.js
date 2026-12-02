import { getText } from "@dc/http";
import { notifyError } from "@dc/toast";
import { resolveHostlessLinks } from "@dc/docker";

// The earlier messages of a long conversation come a batch at a time, in
// place, on the owner's page, in a tab and on a guest's page alike: the button
// over the thread loads the batch before its first message, and the message
// the reader was looking at keeps its place in the viewport. An address that
// names a message above the thread loads what lies between and lands on it.
export class ChatEarlier {
  // root holds the button over log, which holds the messages, and follow is
  // the conversation's ChatFollow.
  constructor(root, log, follow) {
    this.root = root;
    this.log = log;
    this.follow = follow;
    this.loading = null;
  }

  bubble(messageId) {
    return this.log.querySelector(`[data-message-id="${CSS.escape(messageId)}"]`);
  }

  readingPlace() {
    const scroller = this.follow.scroller;
    const top = scroller.getBoundingClientRect().top;
    for (const message of scroller.querySelectorAll("[data-assistant-message][data-message-id]")) {
      const rect = message.getBoundingClientRect();
      if (rect.bottom > top) return { id: message.getAttribute("data-message-id"), offset: rect.top - top };
    }
    return null;
  }

  // focus brings one message to the top of the transcript, the way a
  // notification's link lands on the answer it announced, and lets go of the
  // end so the settling page does not drag the reader away from it.
  focus(messageId) {
    const node = this.bubble(messageId);
    if (!node) return false;
    this.follow.release();
    this.drawScreen(node);
    this.follow.place(() => node.scrollIntoView({ block: "start", behavior: "instant" }));
    return true;
  }

  // drawScreen draws the message a landing puts at the top and those under it
  // as far as the screen reaches. At their guessed sizes the browser holds a
  // message further down while they grow, and that carries the one landed on
  // away. Only those, a landing far back brings two thousand.
  drawScreen(node) {
    const nodes = [];
    const reach = this.follow.scroller.clientHeight;
    for (let height = 0; node && height < reach; node = node.nextElementSibling) {
      node.style.contentVisibility = "visible";
      nodes.push(node);
      height += node.getBoundingClientRect().height;
    }
    drawn(nodes);
  }

  anchor(messageId, offset) {
    const node = this.bubble(messageId);
    if (!node) return false;
    this.follow.release();
    const shift = node.getBoundingClientRect().top - this.follow.scroller.getBoundingClientRect().top - offset;
    this.follow.shift(() => { this.follow.scroller.scrollTop += shift; });
    return true;
  }

  // land puts the message an address names at the top when it is rendered,
  // and when it stands above the thread loads what lies between and lands
  // there once it is in. It answers whether it landed at once.
  land(messageId) {
    if (this.focus(messageId)) return true;
    const link = this.root.querySelector("[data-assistant-earlier-url]");
    if (!link) return false;
    this.loading = (async () => {
      try {
        const html = await getText(link.getAttribute("data-assistant-earlier-url") + "&since=" + encodeURIComponent(messageId));
        if (!this.root.isConnected) return;
        this.put(html);
        this.focus(messageId);
      } catch (error) {
        void error;
      } finally {
        this.loading = null;
      }
    })();
    return false;
  }

  show(link) {
    if (this.loading) return this.loading;
    link.classList.add("disabled");
    link.setAttribute("aria-disabled", "true");
    this.loading = (async () => {
      try {
        const html = await getText(link.getAttribute("data-assistant-earlier-url"));
        if (!this.root.isConnected) return;
        const place = this.readingPlace();
        const focused = document.activeElement === link;
        const button = this.put(html, true);
        if (place) this.anchor(place.id, place.offset);
        if (focused) button?.querySelector("[data-assistant-earlier-url]")?.focus({ preventScroll: true });
      } catch (error) {
        link.classList.remove("disabled");
        link.removeAttribute("aria-disabled");
        notifyError(error.message || "The earlier messages could not be loaded.");
      } finally {
        this.loading = null;
      }
    })();
    return this.loading;
  }

  // draw lays a batch out at once instead of at the size a message off screen
  // guesses: the place is set on the real heights, so nothing above the reader
  // grows later and reads as a scroll of theirs.
  put(html, draw = false) {
    const holder = document.createElement("div");
    holder.innerHTML = html;
    const button = holder.querySelector(":scope > [data-assistant-earlier]");
    button?.remove();
    resolveHostlessLinks(holder);
    const nodes = [...holder.children];
    if (draw) drawn(nodes);
    this.log.prepend(...nodes);
    placeEarlier(this.root, this.log, button);
    window.app?.loadElements?.(this.log);
    return button;
  }
}

// drawn lays nodes out at once until the frame after next. By then they stand
// on screen or keep the size they were drawn at.
function drawn(nodes) {
  for (const node of nodes) node.style.contentVisibility = "visible";
  requestAnimationFrame(() => requestAnimationFrame(() => {
    for (const node of nodes) node.style.contentVisibility = "";
  }));
}

// placeEarlier puts button over log in root in place of the one standing
// there, and takes that one away when there is no batch left before.
export function placeEarlier(root, log, button) {
  const stale = root.querySelector("[data-assistant-earlier]");
  if (button) stale ? stale.replaceWith(button) : log.before(button);
  else stale?.remove();
}

// pullPath is the address a conversation pulls itself again from: its page,
// rendered from the first message of the window it last got, so what the
// reader loaded above it stays and the pull stays small.
export function pullPath(page, from) {
  const url = new URL(page, window.location.href);
  if (from) url.searchParams.set("from", from);
  return url.pathname + url.search;
}
