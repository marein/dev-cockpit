// Not a runner of its own: assistant-follow-paging.js plays a phone's scroller
// with these, the way iOS runs it on after a finger lifts, and counts what the
// page writes to it meanwhile. scroll names the transcript's scroller, sel its
// messages.

// unanchored makes a page a browser without scroll anchoring.
const unanchored = (page) => page.addInitScript(() => {
  const style = document.createElement("style");
  style.textContent = "* { overflow-anchor: none !important; }";
  new MutationObserver((_, watch) => {
    if (!document.head) return;
    document.head.append(style);
    watch.disconnect();
  }).observe(document, { childList: true, subtree: true });
});

// counted notes every write to a transcript's scroller that is not the
// script's own (own), and when the thread grew.
const counted = (page) => page.addInitScript(() => {
  const writes = { n: 0, by: [], own: false, grew: [] };
  window.__writes = writes;
  const scroller = "[data-assistant-scroll], [data-share-scroll]";
  const note = (node, how) => {
    if (writes.own || !(node instanceof Element) || !node.closest(scroller)) return;
    writes.n += 1;
    writes.by.push(how);
  };
  const top = Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop");
  Object.defineProperty(Element.prototype, "scrollTop", {
    configurable: true,
    enumerable: top.enumerable,
    get() { return top.get.call(this); },
    set(value) {
      if (this.matches(scroller)) note(this, "scrollTop");
      top.set.call(this, value);
    },
  });
  for (const name of ["scroll", "scrollTo", "scrollBy", "scrollIntoView"]) {
    const native = Element.prototype[name];
    Element.prototype[name] = function (...args) {
      if (name === "scrollIntoView" || this.matches(scroller)) note(this, name);
      return native.apply(this, args);
    };
  }
  new MutationObserver((records) => {
    if (records.some((r) => r.target.matches?.("[data-assistant-log], [data-share-log]") && r.addedNodes.length)) writes.grew.push(performance.now());
  }).observe(document, { childList: true, subtree: true });
});

// scripted is a finger's short stroke up the transcript that lifts in motion
// and the run the scroller makes after it, travel px long, where it puts
// itself at its own place on every frame, whatever the page wrote meanwhile:
// it slows a five hundredth every millisecond, with gaps of half a second
// between its last steps. Every frame reads how far the message read at the
// start, or once that one left the thread far below the one read then, stands
// off the place the stroke and the run alone gave it, how many
// messages the thread holds, whether the room over the thread stands in view
// and whether the line Loading earlier messages shows in view. It answers
// those frames, how many found the scroller off the place the run left it at,
// the writes to the scroller that were not its own, the room once it is over,
// and for every batch that came in how long after its answer it stood.
const scripted = (page, scroll, sel, travel) => page.evaluate(async ({ scroll, sel, travel }) => {
  const s = document.querySelector(scroll);
  const box = s.getBoundingClientRect();
  const writes = window.__writes;
  const frame = () => new Promise((r) => requestAnimationFrame(r));
  const fire = (type, y) => {
    const event = new Event(type, { bubbles: true });
    Object.defineProperty(event, "touches", { value: y === null ? [] : [{ identifier: 1, target: s, clientX: box.left + box.width / 2, clientY: y }] });
    s.dispatchEvent(event);
  };
  const first = () => [...s.querySelectorAll(sel)].find((n) => n.getBoundingClientRect().bottom > box.top + 1);
  let read = first();
  let at = { screen: read.getBoundingClientRect().top, top: s.scrollTop };
  const began = s.scrollTop;
  const frames = [];
  let fought = 0;
  let last = s.scrollTop;
  writes.n = 0;
  writes.by.splice(0);
  writes.grew.splice(0);
  const put = (top) => {
    if (Math.abs(s.scrollTop - last) >= 1) fought += 1;
    writes.own = true;
    s.scrollTop = top;
    writes.own = false;
    last = s.scrollTop;
  };
  const note = () => {
    if (!read.isConnected) {
      read = first();
      at = { screen: read.getBoundingClientRect().top, top: last };
    }
    const hint = s.querySelector("[data-assistant-earlier-hint]");
    const mark = hint?.getBoundingClientRect();
    const space = s.querySelector("[data-assistant-earlier-space]")?.getBoundingClientRect();
    frames.push({
      off: Math.round((read.getBoundingClientRect().top - at.screen - (at.top - last)) * 10) / 10,
      count: s.querySelectorAll(sel).length,
      room: !!space && space.height > 0 && space.bottom > box.top,
      hint: !!hint && getComputedStyle(hint).visibility === "visible" && mark.bottom > box.top && mark.top < box.bottom,
    });
  };
  const y = box.top + box.height / 3;
  const t0 = performance.now();
  fire("touchstart", y);
  for (let i = 1; i <= 4; i += 1) {
    fire("touchmove", y + 15 * i);
    put(last - 15);
    await frame();
    note();
  }
  fire("touchend", null);
  const from = last;
  const t1 = performance.now();
  for (let left = travel; left >= 0.5; left = travel * Math.exp(-0.002 * (performance.now() - t1))) {
    put(Math.round(from - travel + left));
    await frame();
    note();
  }
  put(from - travel);
  await frame();
  note();
  const answers = performance.getEntriesByType("resource").filter((e) => new URL(e.name).pathname.endsWith("/messages") && e.responseEnd >= t0).map((e) => e.responseEnd);
  return {
    frames,
    fought,
    writes: writes.n,
    by: writes.by.slice(0, 5),
    waits: writes.grew.map((time, i) => Math.round(time - answers[i])),
    went: Math.round(began - last),
    ms: Math.round(performance.now() - t0),
    id: read.dataset.messageId,
    screen: Math.round(read.getBoundingClientRect().top),
    space: Number(s.querySelector("[data-assistant-earlier-space]")?.dataset.assistantEarlierSpace ?? 0),
  };
}, { scroll, sel, travel });

module.exports = { unanchored, counted, scripted };
