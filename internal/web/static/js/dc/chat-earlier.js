import { getText } from "@dc/http";
import { notifyError } from "@dc/toast";
import { resolveHostlessLinks } from "@dc/docker";
import { flash } from "@dc/dom";

// A reader moving within this many screens of the first or the last message
// the thread holds brings the batch beyond it in: a fling covers a screen in
// a few frames, and the batch has to stand before it arrives.
const NEAR = 4;
// After a load that failed, a move tries again once the reader paused this
// long.
const PAUSE_MS = 300;
// The room held over the thread is set anew once it is off by more than this
// share of what the messages before the thread would take.
const OFF = 0.5;
// The thread holds at most this many messages, three batches: NEAR screens
// of one line messages on either side of a phone's screen and the batch that
// lands beside them. What comes in past it takes the place of as many on the
// far side.
const BOUND = 150;
// A message closer to the screen than this many screens is never let go.
const KEEP = 1;
const SIDES = ["earlier", "later"];

// A long conversation stands as a window of its messages, on the owner's
// page, in a tab and on a guest's page alike: a reader who moves toward the
// first or the last message the thread holds brings the batch beyond it, one
// request at a time, and past BOUND messages those farthest on the other side
// leave. Room stands over and under the thread for the messages it does not
// hold, and a batch takes its place in that room the moment it arrives, as
// messages that leave give theirs back to it: the height above the reader
// stays what it was, so the scroller is never written under a scroll that
// runs, which iOS would put back. A thread whose edge stands in view loads
// until it does not, one whose reader stands at the end of the room under it
// brings its last messages there. An address that names a message the thread
// does not hold brings the batch that starts at it and lands on it.
export class ChatEarlier {
  // root holds the lines around log that name the batches beyond it, log
  // holds the messages, and follow is the conversation's ChatFollow. The room
  // a surface before this one held came along with its messages. ended is
  // told when the thread got its end back from the server.
  constructor(root, log, follow, signal, ended = () => {}) {
    this.root = root;
    this.log = log;
    this.follow = follow;
    this.onEnded = ended;
    this.signal = signal;
    this.loading = null;
    this.jumping = null;
    this.live = false;
    this.failed = new Set();
    this.movedAt = { earlier: -Infinity, later: -Infinity };
    this.wake = null;
    this.timer = 0;
    this.spacer = root.querySelector("[data-assistant-earlier-space]") ?? document.createElement("div");
    this.room = Number(this.spacer.getAttribute("data-assistant-earlier-space")) || 0;
    this.spacerUnder = root.querySelector("[data-assistant-later-space]") ?? document.createElement("div");
    this.under = Number(this.spacerUnder.getAttribute("data-assistant-later-space")) || 0;
    // The room is never the browser's scroll anchor: it holds nothing to
    // read, and a batch moves its edges.
    for (const spacer of [this.spacer, this.spacerUnder]) spacer.style.overflowAnchor = "none";
    // A message that leaves for one as tall changes the room over the thread
    // alone, and a follower has to be brought to the new end all the same.
    follow.sizer.observe(this.spacer);
    follow.onUp = () => this.reach("earlier");
    follow.onDown = () => this.reach("later");
    // The button is gone once it was pressed: last messages that failed before
    // are asked for again, or the reader stands in the empty room.
    follow.onJump = () => this.failed.delete("later");
    follow.onEnd = () => this.fill();
    const sizer = new ResizeObserver(() => {
      this.wake?.();
      this.trim();
      this.settle();
      this.fill();
    });
    sizer.observe(follow.scroller);
    // A finger that comes down stops the scroller and holds it. What waited
    // for the page to be left alone is done under it: a reader who goes on
    // flicking leaves the page no rest.
    follow.scroller.addEventListener("touchstart", () => this.settle(true), { signal, passive: true });
    signal.addEventListener("abort", () => {
      sizer.disconnect();
      window.clearTimeout(this.timer);
      this.wake?.();
    }, { once: true });
  }

  bubble(messageId) {
    return this.log.querySelector(`[data-message-id="${CSS.escape(messageId)}"]`);
  }

  // line is the line that names the batch beyond a side of the thread, none
  // where the thread holds its first or its last message.
  line(side) {
    return this.root.querySelector(`[data-assistant-${side}]:not([hidden])`);
  }

  count(side) {
    return Number(this.line(side)?.getAttribute(`data-assistant-${side}-count`)) || 0;
  }

  ended() {
    return !this.line("later");
  }

  // shows says whether the thread shows a message now. A sliver at an edge
  // is no message read: half of it, or half the screen where it is taller,
  // has to stand inside the scroller.
  shows(messageId) {
    const node = this.bubble(messageId);
    if (!node) return false;
    const view = this.follow.scroller.getBoundingClientRect();
    const box = node.getBoundingClientRect();
    const seen = Math.min(box.bottom, view.bottom) - Math.max(box.top, view.top);
    return seen > 0 && seen >= Math.min(box.height, view.height) / 2;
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
    flash(node, this.signal);
    return true;
  }

  // drawScreen draws the message a landing puts at the top and those under it
  // as far as the screen reaches. At their guessed sizes the browser holds a
  // message further down while they grow, and that carries the one landed on
  // away.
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
    if (!this.bubble(messageId)) return false;
    this.follow.release();
    this.follow.shift(() => this.keep(messageId, offset));
    return true;
  }

  // keep moves the scroller by what the message stands off its place. Nothing
  // is written where it stands there already, a browser that kept the place
  // itself runs its scroll on and a write would end that.
  keep(messageId, offset) {
    const scroller = this.follow.scroller;
    const shift = this.bubble(messageId).getBoundingClientRect().top - scroller.getBoundingClientRect().top - offset;
    if (Math.abs(shift) >= 0.5) scroller.scrollTop += shift;
  }

  // land puts the message an address names at the top when the thread holds
  // it, and else brings the batch that starts at it in place of the thread's
  // messages and lands there once it is in. It answers whether it landed at
  // once.
  land(messageId) {
    if (this.focus(messageId)) return true;
    const line = this.root.querySelector("[data-assistant-earlier]");
    if (!line) return false;
    this.loading = (async () => {
      try {
        const html = await getText(`${batchPath(line, "earlier")}?from=${encodeURIComponent(messageId)}`);
        if (!this.root.isConnected || !this.replace(html)) return;
        for (const side of SIDES) this.space(side, this.fair(side));
        this.focus(messageId);
      } catch (error) {
        void error;
      } finally {
        this.loading = null;
        this.settle();
        this.fill();
      }
    })();
    return false;
  }

  // start lets the batches come once the thread stands where it is read: a
  // page stands at its top before it lands, and that is no reader up there.
  // What a fresh page brought is drawn once, like a batch: a reader who jumps
  // past messages nobody drew yet and comes back up would see each grow to
  // its real size above them, and only a browser that anchors hides that.
  start(fresh = false) {
    this.live = true;
    this.trim();
    if (fresh) this.draw();
    this.settle();
    this.fill();
  }

  draw() {
    const place = this.follow.pinned ? null : this.readingPlace();
    drawn([...this.log.children]);
    if (this.follow.pinned) this.follow.toEnd();
    else if (place) this.follow.shift(() => this.keep(place.id, place.offset));
  }

  // above is how far the first message the thread holds stands above the top
  // of the screen, below how far its last one ends under the screen's foot.
  above() {
    return this.follow.scroller.getBoundingClientRect().top - this.log.getBoundingClientRect().top;
  }

  below() {
    return this.log.getBoundingClientRect().bottom - this.follow.scroller.getBoundingClientRect().bottom;
  }

  // reach hears every move of the reader that takes them toward a side of
  // the thread or aims there.
  reach(side) {
    const now = performance.now();
    const paused = now - this.movedAt[side] >= PAUSE_MS;
    this.movedAt[side] = now;
    if (!this.live || this.loading || (this.failed.has(side) && !paused)) return;
    if (side === "later" && !this.ended() && this.follow.atEnd()) void this.jump();
    else if ((side === "earlier" ? this.above() : this.below()) <= NEAR * this.follow.scroller.clientHeight) this.load(side);
  }

  // fill loads where the room around the thread stands in view, with no move
  // of the reader: a window shorter than the screen, or a reader the batches
  // have not caught up with. A reader at the end of the room under the thread
  // came for its end.
  fill() {
    if (!this.live || this.loading || !this.follow.shown()) return;
    const view = this.follow.scroller.getBoundingClientRect();
    if (!this.failed.has("earlier") && this.room > 0 && this.spacer.getBoundingClientRect().bottom > view.top) this.load("earlier");
    else if (this.failed.has("later") || this.ended()) return;
    else if (this.follow.atEnd()) void this.jump();
    else if (this.under > 0 && this.spacerUnder.getBoundingClientRect().top < view.bottom) this.load("later");
  }

  load(side) {
    const url = this.line(side)?.getAttribute(`data-assistant-${side}-url`);
    if (!url) return;
    this.failed.delete(side);
    this.hint(side, true);
    this.loading = (async () => {
      try {
        const html = await getText(url);
        await this.boxed();
        if (!this.root.isConnected) return;
        // The thread moved on at that side while the batch was asked for,
        // it no longer joins it.
        if (this.line(side)?.getAttribute(`data-assistant-${side}-url`) === url) this.swap(side, html);
      } catch (error) {
        this.failed.add(side);
        notifyError(error.message || `The ${side} messages could not be loaded.`);
      } finally {
        this.loading = null;
        this.hint(side, false);
      }
      this.settle();
      this.fill();
    })();
  }

  // boxed waits for the transcript to have a box: a tab behind another has no
  // heights to take off the room.
  boxed() {
    return new Promise((resolve) => {
      this.wake = () => {
        if (this.root.isConnected && !this.follow.shown()) return;
        this.wake = null;
        resolve();
      };
      this.wake();
    });
  }

  // swap puts a batch in at a side of the thread and takes its real height
  // off the room there, after as many messages left at the other side as the
  // batch brings past the bound, all in one task and so before anything is
  // painted: what stands above the reader is as tall as before, nothing moves
  // and nothing is written to the scroller. A batch that would cost the
  // messages the reader stands at by now, at the other side, is not put in
  // and waits for their next move to its side like one that failed.
  swap(side, html) {
    const { nodes, lines } = parse(html);
    const other = side === "earlier" ? "later" : "earlier";
    const spare = this.log.children.length + nodes.length - BOUND;
    if (spare > 0 && !this.sheds(other, spare)) {
      this.failed.add(side);
      return;
    }
    const scroller = this.follow.scroller;
    this.quiet(() => {
      if (spare > 0) this.shed(other, spare);
      drawn(nodes);
      if (side === "earlier") {
        const first = this.log.firstElementChild;
        const top = first.getBoundingClientRect().top;
        this.log.prepend(...nodes);
        placeLine(this.root, this.log, side, lines[side]);
        this.space(side, this.room - (first.getBoundingClientRect().top - top));
      } else {
        const height = scroller.scrollHeight;
        this.log.append(...nodes);
        placeLine(this.root, this.log, side, lines[side]);
        this.space(side, this.ended() ? 0 : Math.max(0, this.under - (scroller.scrollHeight - height)));
      }
    });
    window.app?.loadElements?.(this.log);
    if (side !== "later" || !this.ended()) return;
    // The room left under the thread's last messages went with them, and a
    // reader down in it stands at the end now by the browser's clamp, which
    // is nobody's scroll: they came for the end and follow it.
    if (!this.follow.pinned && this.follow.atEnd()) this.follow.pin();
    this.onEnded();
  }

  // quiet runs a change of the thread that leaves what stands above the
  // reader as tall as it was. The browser's own anchoring rests meanwhile, it
  // would hold a message of the layout in between and move the scroller, so
  // the last layout runs before it is back. The list of messages leaves the
  // anchoring for as long, and that lets go of the anchor the browser took
  // before the change, which the scroller's own rest does not: Chromium holds
  // it across, the list itself for a reader up in the room over the thread,
  // and back on moves the scroller by what the change moved its edge, batch
  // after batch. The heights can come out a pixel less than before, and the
  // clamp that moves a follower up by it is the page's own move.
  quiet(change) {
    const scroller = this.follow.scroller;
    const run = () => {
      scroller.style.overflowAnchor = "none";
      this.log.style.overflowAnchor = "none";
      change();
      void scroller.scrollHeight;
    };
    if (this.follow.pinned) this.follow.shift(run);
    else run();
    this.follow.anchorEnd();
    this.log.style.overflowAnchor = "";
  }

  // far is how many messages at a side of the thread, counted from there,
  // stand further from the screen than KEEP screens.
  far(side) {
    const view = this.follow.scroller.getBoundingClientRect();
    const reach = KEEP * view.height;
    let count = 0;
    if (side === "earlier") {
      for (let node = this.log.firstElementChild; node && node.getBoundingClientRect().bottom < view.top - reach; node = node.nextElementSibling) count += 1;
    } else {
      for (let node = this.log.lastElementChild; node && node.getBoundingClientRect().top > view.bottom + reach; node = node.previousElementSibling) count += 1;
    }
    return count;
  }

  // sheds says whether count messages can leave at a side: none of them
  // stands near the screen, and the one the thread then starts or ends with
  // has a name to ask the batch beyond it by.
  sheds(side, count) {
    const nodes = this.log.children;
    const edge = side === "earlier" ? nodes[count] : nodes[nodes.length - count - 1];
    return count > 0 && !!edge?.getAttribute("data-message-id") && !!this.root.querySelector(`[data-assistant-${side}]`) && this.far(side) >= count;
  }

  // shed lets count messages at a side of the thread go, and the room on
  // that side takes exactly their height in the same task, see quiet. Over
  // the thread that height is read before they go: a reader at the end
  // stands at the scroller's last place, and a thread laid out shorter would
  // move them by the browser's clamp, which reads as a scroll of theirs. The
  // line over a thread that held its first message shows before that reading
  // too, so the room is as much shorter as the line is tall.
  shed(side, count) {
    const scroller = this.follow.scroller;
    const nodes = side === "earlier" ? [...this.log.children].slice(0, count) : [...this.log.children].slice(-count);
    const beyond = this.count(side) + count;
    if (side === "earlier") {
      const top = this.log.children[count].getBoundingClientRect().top;
      this.root.querySelector("[data-assistant-earlier]").hidden = false;
      const height = top - nodes[0].getBoundingClientRect().top;
      for (const node of nodes) node.remove();
      this.name(side, beyond);
      this.space(side, this.room + height);
    } else {
      const height = scroller.scrollHeight;
      for (const node of nodes) node.remove();
      this.name(side, beyond);
      this.space(side, this.under + height - scroller.scrollHeight);
    }
    free(nodes);
  }

  // name writes on a side's line the batch beyond the message the thread now
  // starts or ends with there, and how many messages stand beyond it.
  name(side, count) {
    const line = this.root.querySelector(`[data-assistant-${side}]`);
    const edge = side === "earlier" ? this.log.firstElementChild : this.log.lastElementChild;
    const key = side === "earlier" ? "before" : "after";
    line.setAttribute(`data-assistant-${side}-url`, `${batchPath(line, side)}?${key}=${encodeURIComponent(edge.getAttribute("data-message-id"))}`);
    line.setAttribute(`data-assistant-${side}-count`, count);
    line.hidden = false;
  }

  // trim lets the messages past the bound go, at the side the reader is
  // further from: a surface that took over a thread and what came after it.
  trim() {
    const spare = this.log.children.length - BOUND;
    if (!this.live || spare <= 0 || !this.follow.shown()) return;
    const side = SIDES.find((at) => this.sheds(at, spare));
    if (side) this.quiet(() => this.shed(side, spare));
  }

  // admit makes room for count more messages at the thread's end and answers
  // whether they belong into the thread: not while it does not hold its end.
  // Past the bound as many leave at its top. Where the reader stands up
  // there, the last messages leave instead, and what comes at the end waits
  // for them like every message under the thread.
  admit(count = 1) {
    if (!this.ended()) return false;
    const spare = this.log.children.length + count - BOUND;
    if (!this.live || spare <= 0 || !this.follow.shown()) return true;
    if (this.sheds("earlier", spare)) {
      this.quiet(() => this.shed("earlier", spare));
      return true;
    }
    const last = Math.min(this.far("later"), BOUND / 3);
    if (!this.sheds("later", last)) return true;
    this.quiet(() => this.shed("later", last));
    return false;
  }

  // jump brings the thread's last messages in place of those it holds, for a
  // reader who stands at the end of the room under them. The room over the
  // new ones keeps the scroller as tall as it was, so that reader stands at
  // the thread's end with nothing written to the scroller, and one who moved
  // off it meanwhile as far above the end as they went. It answers whether
  // the thread holds its end now. One on its way answers a second call too.
  jump() {
    if (this.jumping) return this.jumping;
    const line = this.root.querySelector("[data-assistant-later]");
    this.failed.delete("later");
    this.hint("later", true);
    const loading = (async () => {
      try {
        const html = await getText(batchPath(line, "later"));
        await this.boxed();
        if (!this.root.isConnected) return false;
        const height = this.follow.scroller.scrollHeight;
        if (!this.replace(html, height)) return false;
        if (this.follow.pinned && !this.follow.atEnd()) this.follow.toEnd();
        return true;
      } catch (error) {
        this.failed.add("later");
        notifyError(error.message || "The last messages could not be loaded.");
        return false;
      } finally {
        this.loading = this.jumping = null;
        this.hint("later", false);
        this.settle();
        this.fill();
      }
    })();
    this.loading = this.jumping = loading;
    return loading;
  }

  // end answers once the thread holds its end, which it brings where it does
  // not, and false when that failed or the surface left the page meanwhile.
  // The last messages already on their way are the ones it waits for: asked
  // again after they failed, they would be a retry nobody made.
  async end() {
    while (!this.ended()) {
      if (!this.root.isConnected) return false;
      if (this.loading && !this.jumping) await this.loading;
      else if (!(await this.jump())) return false;
    }
    return true;
  }

  // replace puts a batch in place of the messages the thread holds, with no
  // room under it. Over it stands what keeps the scroller as tall as tall
  // says, none without it. That room is as tall as the scroller was before
  // the batch is measured against it, so the scroller is never laid out
  // shorter than it was: the browser's clamp would put a reader who stands
  // off its end there, up in the room once that is back, and batch after
  // batch would come after them.
  replace(html, tall = 0) {
    const { nodes, lines } = parse(html);
    if (!nodes.length) return false;
    const scroller = this.follow.scroller;
    const gone = [...this.log.children];
    this.quiet(() => {
      drawn(nodes);
      this.log.replaceChildren(...nodes);
      for (const side of SIDES) placeLine(this.root, this.log, side, lines[side]);
      this.space("later", 0);
      this.space("earlier", tall);
      if (tall) this.space("earlier", Math.max(0, 2 * tall - scroller.scrollHeight));
    });
    free(gone);
    window.app?.loadElements?.(this.log);
    if (this.ended()) this.onEnded();
    return true;
  }

  // space holds room of this height on a side of the thread. Room over the
  // thread that a batch overdrew is less than none: the thread then starts
  // that far above the top of the scroller, out of reach, until settle makes
  // room for it.
  space(side, room) {
    const over = side === "earlier";
    const spacer = over ? this.spacer : this.spacerUnder;
    if (over) this.room = room;
    else this.under = room;
    if (!room) {
      spacer.remove();
      return;
    }
    const line = this.root.querySelector(`[data-assistant-${side}]`) ?? this.log;
    if (!spacer.isConnected) over ? line.before(spacer) : line.after(spacer);
    spacer.setAttribute(`data-assistant-${side}-space`, room);
    spacer.style.height = `${Math.max(room, 0)}px`;
    spacer.style.marginTop = `${Math.min(room, 0)}px`;
  }

  // fair is what the messages beyond a side of the thread would take at the
  // average height of those it holds.
  fair(side) {
    const held = this.log.children.length;
    return held ? Math.round((this.count(side) * this.log.getBoundingClientRect().height) / held) : 0;
  }

  // settle sets the room right where the batches left it wrong. Under the
  // thread that is none where messages wait or any where none do, and it
  // stands below the reader, so it is set at once. Over the thread it is none
  // yet, far off what the messages before the thread would take, or any over
  // a thread that holds its first message. That changes the height above the
  // reader, so the scroller is written to keep them where they are, and that
  // only holds once the page has been left alone or a finger holds it
  // (still).
  settle(still = false) {
    window.clearTimeout(this.timer);
    if (!this.live || !this.root.isConnected || !this.follow.shown()) return;
    if (this.ended() ? this.under : !this.under) this.space("later", this.fair("later"));
    const fair = this.fair("earlier");
    if (Math.abs(this.room - fair) <= fair * OFF) return;
    const wait = still ? 0 : this.follow.unrest(performance.now());
    if (wait > 0) {
      this.timer = window.setTimeout(() => this.settle(), wait);
      return;
    }
    const scroller = this.follow.scroller;
    const place = this.follow.pinned ? null : this.readingPlace();
    this.follow.shift(() => {
      this.space("earlier", fair);
      if (this.follow.pinned) scroller.scrollTop = scroller.scrollHeight;
      else if (place) this.keep(place.id, place.offset);
    });
    this.fill();
  }

  hint(side, on) {
    this.root.querySelector(`[data-assistant-${side}-hint]`)?.classList.toggle("invisible", !on);
  }

  // carry hands what the thread holds to log, the thread of next, the fresh
  // render that replaces this surface. A thread away from its end goes over
  // as it stands, the fresh render holds the end and nothing of it. Else the
  // messages above the fresh render's first one go along with the line and
  // the room over them, as many as the bound leaves room for. A fresh render
  // that starts at a message this thread lacks leaves a gap nothing could
  // fill, it then stands alone.
  carry(next, log) {
    if (!log) return;
    const line = (side) => this.root.querySelector(`[data-assistant-${side}]`);
    if (!this.ended()) {
      log.replaceChildren(...this.log.children);
      for (const side of SIDES) placeLine(next, log, side, line(side));
      this.rehome(next, log, SIDES);
      return;
    }
    const first = log.querySelector(":scope > [data-message-id]");
    const here = first && this.bubble(first.getAttribute("data-message-id"));
    if (!here || here.parentElement !== this.log) return;
    const older = [...this.log.children].slice(0, [...this.log.children].indexOf(here));
    const spare = Math.min(older.length, older.length + log.children.length - BOUND);
    if (this.live && this.follow.shown() && this.sheds("earlier", spare)) {
      this.quiet(() => this.shed("earlier", spare));
      older.splice(0, spare);
    }
    log.prepend(...older);
    if (older.length) placeLine(next, log, "earlier", line("earlier"));
    this.rehome(next, log, ["earlier"]);
  }

  rehome(next, log, sides) {
    for (const side of sides) {
      const spacer = side === "earlier" ? this.spacer : this.spacerUnder;
      if (!spacer.isConnected) continue;
      const line = next.querySelector(`[data-assistant-${side}]`) ?? log;
      side === "earlier" ? line.before(spacer) : line.after(spacer);
    }
  }
}

// parse reads a batch as the server answers it: its messages, and the lines
// that name the batches before and after it.
function parse(html) {
  const holder = document.createElement("div");
  holder.innerHTML = html;
  const lines = {};
  for (const side of SIDES) {
    lines[side] = holder.querySelector(`:scope > [data-assistant-${side}]`);
    lines[side]?.remove();
  }
  resolveHostlessLinks(holder);
  return { nodes: [...holder.children], lines };
}

// batchPath is where a thread's batches are answered, read off one of its
// lines.
function batchPath(line, side) {
  return new URL(line.getAttribute(`data-assistant-${side}-url`), window.location.href).pathname;
}

// drawn lays nodes out at once instead of at the size a message off screen
// guesses, until the frame after next: the real height of a batch comes off
// the room beside it, so nothing above the reader grows later and reads as a
// scroll of theirs. By then they stand on screen or keep the size they were
// drawn at.
function drawn(nodes) {
  for (const node of nodes) node.style.contentVisibility = "visible";
  requestAnimationFrame(() => requestAnimationFrame(() => {
    for (const node of nodes) node.style.contentVisibility = "";
  }));
}

// free lets go of the pictures, clips and recordings of messages that left
// the thread: a browser keeps what one decoded or played until the element
// itself is collected, and a phone runs out of memory before that.
function free(nodes) {
  for (const node of nodes) {
    for (const media of node.querySelectorAll("video, audio")) {
      media.pause();
      media.removeAttribute("src");
      media.load();
    }
    for (const picture of node.querySelectorAll("img")) picture.removeAttribute("src");
  }
}

// placeLine puts line, which names the batch beyond a side of log, at that
// side of log in root in place of the one standing there. Without one the
// thread holds its first or its last message there, and the line standing
// waits unseen.
export function placeLine(root, log, side, line) {
  const stale = root.querySelector(`[data-assistant-${side}]`);
  if (!line) {
    if (stale) stale.hidden = true;
  } else if (stale) {
    stale.replaceWith(line);
  } else if (side === "earlier") {
    log.before(line);
  } else {
    log.after(line);
  }
}

// threadMoved says a fresh render of a surface holds another last message or
// state of it than root does, a message root lacks, or lacks one root holds
// below the first of the render.
export function threadMoved(root, fresh) {
  const messages = (from) => [...from.querySelectorAll("[data-assistant-message][data-message-id]")];
  const id = (node) => node?.getAttribute("data-message-id");
  const last = (nodes) => `${id(nodes.at(-1))}:${nodes.at(-1)?.getAttribute("data-state")}`;
  const lacks = (nodes, others) => {
    const have = new Set(nodes.map(id));
    return others.some((node) => !have.has(id(node)));
  };
  const had = messages(root);
  const now = messages(fresh);
  return last(now) !== last(had) || lacks(had, now) || lacks(now, had.slice(had.findIndex((node) => id(node) === id(now[0]))));
}

// pullPath is the address a conversation pulls itself again from: its page,
// rendered from the first message of the window it last got, so what the
// reader holds above it stays and the pull stays small.
export function pullPath(page, from) {
  const url = new URL(page, window.location.href);
  if (from) url.searchParams.set("from", from);
  return url.pathname + url.search;
}
