// Where a conversation stands against its end, the owner's page and a guest's
// alike: whether the reader follows the end, what takes them away from it,
// and the button that brings them back.

// A zoomed page scrolls in fractions of a pixel, and the last one is not
// always reached.
const END_SLACK = 2;
// A wheel's smooth scroll and a finger's fling go on after their last event,
// the scrolls inside this window still belong to the reader.
const STEER_MS = 250;
// A finger resting on the glass trembles, a drag starts past this.
const DRAG_PX = 8;
// The page has been left alone once nothing scrolled it and no input came for
// this long, and after a finger for that long: a scroller runs on from a
// finger's lift by itself, slower and slower, and on iOS puts itself back over
// a move of the page's until it has come to rest.
const REST_MS = 300;
const FLING_REST_MS = 1000;
const UP_KEYS = new Set(["ArrowUp", "PageUp", "Home"]);
const SCROLL_KEYS = new Set([...UP_KEYS, "ArrowDown", "PageDown", "End", " "]);

// The reader lets go by what they do, never by where the page happens to
// stand: a page that grows under a streaming answer stands off its end
// between two frames, and the browser moves scrollTop on its own when it
// clamps. A follower lets go only once a move of theirs takes them more than
// END_SLACK above the place they stood at when it began, input alone that
// leaves them there, a wheel's tick or a finger short of the scroll, keeps
// them following. Standing at the real end pins again, however the reader got
// there: an overlay scrollbar, an autoscroll or a selection send nothing but
// scrolls. Every change of size is answered by the observer, which runs after
// the layout and before the paint of the same frame, so a follower never sees
// the end below the edge. A key with the focus on the page itself steers only
// where hears says yes: of several conversations side by side, the one in
// front. A scroller without a box, a tab behind another, has no end and no
// place to read, so nothing is decided there; the browser keeps its scroll
// offset, and shown is told when the box is back. onUp is told of every move
// of the reader that takes them up or aims there, for what waits above,
// onDown of every one that takes them down or aims there, onJump of a press on
// the button before it moves them, and onEnd whenever the page put itself at the
// scroller's end, which a thread that holds no end there has to answer.
export class ChatFollow {
  constructor(scroller, { button = null, hears = () => true, shown = () => {}, signal }) {
    this.scroller = scroller;
    this.button = button;
    this.hears = hears;
    this.onShown = shown;
    this.onUp = () => {};
    this.onDown = () => {};
    this.onJump = () => {};
    this.onEnd = () => {};
    this.away = false;
    this.pinned = true;
    this.anchorEnd();
    this.readerLeft = false;
    this.ownTop = null;
    this.lastTop = scroller.scrollTop;
    this.lastHeight = scroller.scrollHeight;
    this.from = null;
    this.timer = 0;
    this.steeredAt = -Infinity;
    this.movedAt = -Infinity;
    this.aim = Infinity;
    this.touch = null;
    this.fingered = false;
    this.dragging = false;
    const options = { signal, passive: true };
    scroller.addEventListener("wheel", (event) => this.onWheel(event), options);
    scroller.addEventListener("touchstart", (event) => this.onTouchStart(event), options);
    scroller.addEventListener("touchmove", (event) => this.onTouchMove(event), options);
    scroller.addEventListener("touchend", () => this.onTouchEnd(), options);
    scroller.addEventListener("touchcancel", () => this.onTouchEnd(), options);
    scroller.addEventListener("pointerdown", (event) => this.onPointerDown(event), options);
    window.addEventListener("pointerup", () => this.onPointerUp(), options);
    window.addEventListener("pointercancel", () => this.onPointerUp(), options);
    document.addEventListener("keydown", (event) => this.onKeydown(event), options);
    scroller.addEventListener("scroll", () => this.onScroll(), options);
    // An unfolding card or note keeps its head under the tap, following the
    // end would push it away.
    scroller.addEventListener("show.bs.collapse", (event) => {
      if (event.target instanceof Element && event.target.matches("[data-picked-body], [data-assistant-note-rest]")) this.release(true);
    }, options);
    button?.addEventListener("click", (event) => {
      event.preventDefault();
      this.onJump();
      this.pin();
    }, { signal });
    this.sizer = new ResizeObserver(() => this.settle());
    this.sizer.observe(scroller);
    for (const child of scroller.children) this.sizer.observe(child);
    signal.addEventListener("abort", () => {
      this.sizer.disconnect();
      window.clearTimeout(this.timer);
    }, { once: true });
  }

  rest() {
    return this.scroller.scrollHeight - this.scroller.scrollTop - this.scroller.clientHeight;
  }

  shown() {
    return this.scroller.clientHeight > 0;
  }

  atEnd() {
    return this.rest() <= END_SLACK;
  }

  // A size change alone can bring the reader to the end, a taller scroller
  // fires no scroll and the browser's clamp to a shorter end is none of
  // theirs. Under their hand the page waits with the end until it lifts.
  settle() {
    if (!this.shown()) {
      this.away = true;
      return;
    }
    if (this.away) {
      this.away = false;
      this.onShown();
    }
    if (this.pinned) {
      if (this.holding()) this.later();
      else this.toEnd();
    } else if (this.atEnd()) {
      if (this.steering(performance.now())) this.later();
      else this.pin();
    }
    this.paint();
  }

  // A follower's move that has not left the end yet holds the page still, a
  // smooth scroll or a finger the page jumped under would stop or run on from
  // the new end. The end catches up once the move is over.
  holding() {
    return this.from !== null && this.steering(performance.now());
  }

  later() {
    if (this.timer) return;
    this.timer = window.setTimeout(() => {
      this.timer = 0;
      this.settle();
    }, STEER_MS);
  }

  toEnd() {
    this.from = null;
    this.place(() => { this.scroller.scrollTop = this.scroller.scrollHeight; });
    this.onEnd();
  }

  // place runs a move of the page's own and notes where it ended, so the
  // scroll event it fires reads as the page's and not as the reader's.
  place(move) {
    move();
    this.ownTop = this.lastTop = this.scroller.scrollTop;
  }

  // shift runs a move of the page's own that keeps the reader's place over
  // what changed above it. The end their input aims at and the place a
  // follower's move began at moved with the content, so they move by as much:
  // input that brought messages in above would read the move as a scroll to
  // the end it aimed at, or as no move up at all. A scroll of the reader no
  // event has told yet is heard first, the page's move would pass for it.
  shift(move) {
    if (Math.abs(this.scroller.scrollTop - this.lastTop) >= 0.5) this.onScroll();
    const top = this.scroller.scrollTop;
    this.place(move);
    const by = this.scroller.scrollTop - top;
    this.aim += by;
    if (this.from !== null) this.from += by;
  }

  // keep runs a change that lays the page out on its way, a box measured at
  // one line before it grows, and puts the scroller back where it stood:
  // WebKit keeps the clamp to that passing layout, and the clamp is nobody's.
  keep(change) {
    const top = this.scroller.scrollTop;
    change();
    if (this.pinned) this.toEnd();
    else if (this.scroller.scrollTop !== top) this.place(() => { this.scroller.scrollTop = top; });
  }

  pin() {
    this.pinned = true;
    this.readerLeft = false;
    this.anchorEnd();
    this.toEnd();
    this.paint();
  }

  // A follower's anchor is the end. The browser's own anchoring would move
  // them up when a message above the screen moves below it, which changes no
  // height and reads as a scroll of theirs.
  anchorEnd() {
    this.scroller.style.overflowAnchor = this.pinned ? "none" : "";
  }

  // release lets go of the end. The page lets go too, for a landing on a
  // message or for notes landing under an answer, and only that kind of
  // letting go may be taken back by pinIfNear.
  release(byReader = false) {
    if (byReader) this.readerLeft = true;
    this.from = null;
    if (!this.pinned) return;
    this.pinned = false;
    this.anchorEnd();
    this.paint();
  }

  pinIfNear(distance) {
    if (!this.pinned && !this.readerLeft && this.shown() && this.rest() < distance) this.pin();
  }

  // carry hands what the reader had to the surface that replaces this one,
  // adopt takes it over; the place itself is the surface's to restore, and a
  // place the new surface no longer holds lands at the end.
  carry(place) {
    return { pinned: this.pinned, readerLeft: this.readerLeft, place };
  }

  adopt(carried, restore) {
    if (carried.pinned || !carried.place) {
      this.pin();
      return;
    }
    this.release();
    if (!restore(carried.place)) {
      this.pin();
      return;
    }
    this.readerLeft = carried.readerLeft;
    this.paint();
  }

  paint() {
    if (this.button) this.button.hidden = this.pinned;
  }

  // The end a move of the reader aims at is the one that stood when it began:
  // a wheel's or a key's smooth scroll runs to that place, and an answer
  // growing meanwhile has moved the end on by the time it arrives.
  steer() {
    this.steeredAt = this.movedAt = performance.now();
    this.ownTop = null;
    this.aim = this.scroller.scrollHeight - this.scroller.clientHeight - END_SLACK;
  }

  // hold notes where a follower stood as a move begins that may take them up,
  // the place their scrolls are measured from. That is the last place a
  // scroll or the page's own move read, not scrollTop: Chromium applies a
  // wheel's scroll before the main thread hears of the wheel. At the top the
  // input is all there is, no scroll follows it.
  hold() {
    if (this.pinned && this.from === null) this.from = this.lastTop;
    this.onUp();
  }

  onWheel(event) {
    if (event.ctrlKey || !event.deltaY) return;
    this.fingered = false;
    this.steer();
    if (event.deltaY < 0) this.hold();
    else this.onDown();
  }

  onTouchStart(event) {
    const touch = event.touches[0];
    this.touch = touch ? { x: touch.clientX, y: touch.clientY } : null;
    this.fingered = true;
    this.steer();
    this.heedLift(event.target);
  }

  // A touch ends on the node it began on, also once that node left the
  // scroller, the room a batch took the place of or a message replaced under
  // the finger. Nothing of that end reaches the scroller, the finger would
  // stay down for good.
  heedLift(target) {
    if (!(target instanceof Node)) return;
    const lifted = () => {
      target.removeEventListener("touchend", lifted);
      target.removeEventListener("touchcancel", lifted);
      if (!this.scroller.contains(target)) this.onTouchEnd();
    };
    target.addEventListener("touchend", lifted, { passive: true });
    target.addEventListener("touchcancel", lifted, { passive: true });
  }

  onTouchMove(event) {
    const touch = event.touches[0];
    if (!touch || !this.touch) return;
    this.steer();
    const dx = touch.clientX - this.touch.x;
    const dy = touch.clientY - this.touch.y;
    if (dy > DRAG_PX && dy >= Math.abs(dx)) this.hold();
    else if (-dy > DRAG_PX && -dy >= Math.abs(dx)) this.onDown();
  }

  onTouchEnd() {
    this.touch = null;
    this.steer();
  }

  // A press on the scrollbar arrives at the scroller itself, outside its
  // client area. An overlay scrollbar takes no room and reports nothing, its
  // drag reads in onScroll as a move nobody claimed.
  onPointerDown(event) {
    if (event.target !== this.scroller || event.offsetX < this.scroller.clientWidth) return;
    this.dragging = true;
    this.fingered = false;
    this.steer();
    this.hold();
  }

  onPointerUp() {
    if (!this.dragging) return;
    this.dragging = false;
    this.steer();
    if (this.pinned || this.rest() <= END_SLACK) this.pin();
  }

  onKeydown(event) {
    if (!SCROLL_KEYS.has(event.key) || event.ctrlKey || event.metaKey || event.altKey) return;
    const target = event.target;
    if (target === document.body ? !this.hears() : !this.scroller.contains(target)) return;
    if (target.isContentEditable || target.closest?.("input, textarea, select")) return;
    this.fingered = false;
    this.steer();
    const up = UP_KEYS.has(event.key) || (event.key === " " && event.shiftKey);
    if (up) this.hold();
    else this.onDown();
  }

  // held says a hand is on the page, a finger on the glass or a press on the
  // scrollbar: the scroll is the hand's until it lifts.
  held() {
    return !!this.touch || this.dragging;
  }

  // unrest is how long the page still has to be left alone before a move of
  // its own holds: no hand on it, and no input and no scroll, the reader's or
  // the page's own, for the time a scroll takes to come to rest. Nothing left
  // to wait for is zero or less.
  unrest(now) {
    const pause = this.fingered ? FLING_REST_MS : REST_MS;
    return this.held() ? pause : pause - (now - this.movedAt);
  }

  steering(now) {
    return this.held() || now - this.steeredAt < STEER_MS;
  }

  // A scroll that reads back the page's own last move is the page's, and a
  // clamp up to a shorter end is nobody's. Any other is the reader's, by the
  // input before it or by a means this does not see, a scrollbar without a
  // gutter, find in page, an autoscroll. A follower it takes more than
  // END_SLACK above where they stood lets go, a smaller move up holds the page
  // still while it may go on. Away from the end, one right after the reader's
  // input that stands at the end it aimed for pins, and outside the reader's
  // input the real end pins, whoever moved there.
  onScroll() {
    const top = this.scroller.scrollTop;
    const height = this.scroller.scrollHeight;
    const end = this.atEnd();
    const now = performance.now();
    const steering = this.steering(now);
    const own = this.ownTop !== null && Math.abs(top - this.ownTop) < 1;
    const clamped = end && height < this.lastHeight && top < this.lastTop;
    const up = top < this.lastTop - 0.5 && !clamped;
    this.movedAt = now;
    if (up && !own) this.onUp();
    if (top > this.lastTop + 0.5 && !own) this.onDown();
    if (own || clamped) {
      if (!this.pinned && !steering && end) this.pin();
    } else if (this.pinned) {
      const from = this.from ?? this.lastTop;
      if (!end && top < from - END_SLACK) {
        this.release(true);
      } else if (up || steering) {
        if (up) this.from = from;
        this.steeredAt = now;
      }
    } else if (steering) {
      this.steeredAt = now;
      if (end || (!up && top >= this.aim)) this.pin();
      else this.release(true);
    } else if (end) {
      this.pin();
    } else if (up) {
      this.release(true);
    }
    this.lastTop = top;
    this.lastHeight = height;
    this.paint();
  }
}

// carrySizes hands the messages of a surface that replaces this one the size
// each stands at here. A message off screen keeps the size it was last drawn
// at, and a fresh render has drawn none, so without it the thread above the
// reading place would change its height across the swap. Only the messages
// the fresh render holds are measured, a long thread loaded far back costs
// what the render brings.
export function carrySizes(from, to) {
  const here = new Map();
  for (const node of from.querySelectorAll("[data-assistant-message][data-message-id]")) here.set(node.getAttribute("data-message-id"), node);
  for (const node of to.querySelectorAll("[data-assistant-message][data-message-id]")) {
    const old = here.get(node.getAttribute("data-message-id"));
    if (!old) continue;
    const box = getComputedStyle(old);
    const frame = parseFloat(box.paddingTop) + parseFloat(box.paddingBottom) + parseFloat(box.borderTopWidth) + parseFloat(box.borderBottomWidth);
    const size = old.getBoundingClientRect().height - frame;
    if (size > 0) node.style.containIntrinsicBlockSize = `auto ${size}px`;
  }
}
