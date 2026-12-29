// Not a runner of its own: assistant-stress.js puts watch into every page it
// drives, before the page's own scripts. It checks the thread on every frame
// and at every change, where the runner only sees it between two actions:
//
// - run: the messages the thread holds are one run of the whole thread in
//   order, none twice and none left out, at most cfg.bound of them, and the
//   line over the thread counts the messages before its first one,
// - place: the message read at the top of the screen keeps its place. At rest
//   it stands still on the screen. Under a scroll the height above it stays
//   what it was, so it moves by the scroll alone. A follower stays at the end.
//   The room over the thread set right at rest is checked when it changes:
//   the reader may move on in the same frame.
//   Leftover room over a thread that got its first message goes once the
//   reader rests and moves that message by as much: counted, not refused,
// - writes: nothing writes the scroller between two scrolls of a move that
//   runs, but the end's own follow and a finger that just came down,
// - asks: one batch of a surface at a time per side, each one joining the thread where it
//   stands, none asked again right after its answer, one that failed only once
//   the reader moves or asks for it, none at rest unless the room it fills
//   stands in view.
//
// A message's place in the whole thread is its id: the runner's thread is
// seeded with ids that count up, what came after stands in extra in order.
// What breaks goes to bad with the last events before it, the first five of
// a kind.
function watch(cfg) {
  if (window.top !== window) return;
  const S = {
    cfg, on: false, fast: false, bad: [], seen: {}, events: [], extra: [], own: false, landing: -1e9, relax: -1e9, jumping: -1e9,
    flying: { earlier: 0, later: 0, land: 0 },
    n: { frames: 0, blank: 0, writes: 0, asks: 0, failed: 0, most: 0, shift: 0, nobody: 0, moving: 0, snaps: 0 },
  };
  window.__stress = S;
  const time = () => performance.now();
  const note = (kind, data) => {
    S.events.push([Math.round(time()), kind, data]);
    if (S.events.length > 600) S.events.splice(0, 200);
  };
  const bad = (kind, detail) => {
    if (!S.on) return;
    S.seen[kind] = (S.seen[kind] || 0) + 1;
    note("BAD", kind);
    if (S.seen[kind] <= 5) S.bad.push({ t: Math.round(time()), kind, detail, trail: S.events.slice(-40) });
  };
  const host = () => document.querySelector(cfg.host);
  const scroller = () => host()?.querySelector(cfg.scroll) ?? null;
  const logOf = (s) => s?.querySelector(cfg.log) ?? null;
  const place = (id) => {
    if (!/^[0-9a-f]{16}$/.test(id)) return -1;
    const n = parseInt(id, 16);
    return n < cfg.seeded ? n : -1;
  };
  const stack = () => (new Error().stack || "").split("\n").slice(3, 8).map((line) => line.trim().replace(/^at /, "").replace(/https?:\/\/[^/]+/, "").replace(/\.[0-9a-f]{12}\.js/, ".js")).join(" < ");

  const input = { at: -1e9, down: false, moved: false, chain: false, landed: false };
  const scroll = { at: -1e9, any: -1e9, top: 0, page: null };
  let tracked = null;
  let surface = 0;
  let prev = null;
  let frame = { wrote: false, into: false, end: false, landed: false };
  let pending = null;
  let lastKey = "";
  const track = (s) => {
    if (s === tracked) return;
    tracked = s;
    surface += 1;
    S.flying = { earlier: 0, later: 0, land: 0 };
    prev = null;
    pending = null;
    lastKey = "";
    input.chain = false;
    scroll.at = -1e9;
    scroll.top = s ? s.scrollTop : 0;
    scroll.page = null;
    note("surface", s ? "new" : "none");
  };
  const heard = (kind) => {
    input.at = time();
    input.chain = true;
    note("in", kind);
  };
  const passive = { capture: true, passive: true };
  // A touch belongs to the node it began on and ends there, also once that
  // node left the page: nothing of it reaches the document then.
  const lifted = (type) => {
    input.down = false;
    heard(type);
  };
  document.addEventListener("touchstart", (event) => {
    input.down = true;
    input.moved = false;
    input.landed = true;
    frame.landed = true;
    window.setTimeout(() => { input.landed = false; }, 0);
    heard("touchstart");
    const target = event.target;
    for (const type of ["touchend", "touchcancel"]) {
      target.addEventListener(type, () => { if (!target.isConnected) lifted(`${type} off the page`); }, { once: true, passive: true });
    }
  }, passive);
  document.addEventListener("touchmove", () => {
    input.moved = true;
    input.at = time();
    input.chain = true;
  }, passive);
  for (const type of ["touchend", "touchcancel"]) document.addEventListener(type, () => lifted(type), passive);
  document.addEventListener("wheel", (event) => heard(`wheel ${Math.round(event.deltaY)}`), passive);
  document.addEventListener("keydown", (event) => {
    if (["PageUp", "PageDown", "Home", "End", "ArrowUp", "ArrowDown", " "].includes(event.key)) heard(`key ${event.key}`);
  }, passive);
  // A click on Jump to the end or Send asks for the thread's last messages,
  // also after they failed. A tap is heard as a touch.
  let called = -1e9;
  document.addEventListener("click", (event) => {
    if (event.target.closest?.("[data-chat-end], [data-assistant-send]")) called = time();
  }, passive);
  document.addEventListener("scroll", (event) => {
    const s = scroller();
    if (!s || event.target !== s) return;
    track(s);
    const top = s.scrollTop;
    const page = scroll.page !== null && Math.abs(top - scroll.page) < 1;
    scroll.page = null;
    if (!page) {
      if (Math.abs(top - scroll.top) >= 1) scroll.any = time();
      if (input.chain || time() - input.at < 300) {
        if (pending && time() - pending.t < 250) bad("the scroller was written under a scroll that runs", pending);
        scroll.at = time();
      } else if (Math.abs(top - scroll.top) >= 1) {
        S.n.nobody += 1;
        note("nobody", [Math.round(scroll.top), Math.round(top)]);
      }
      pending = null;
    }
    scroll.top = top;
  }, passive);
  document.addEventListener("scrollend", (event) => {
    if (event.target !== scroller()) return;
    note("scrollend", Math.round(event.target.scrollTop));
    if (!input.down && (scroll.at >= input.at || time() - input.at > 40)) input.chain = false;
  }, passive);

  const wrote = (s, how, by) => {
    track(s);
    const pinned = !!host()?.follow?.pinned;
    const running = input.chain && time() - scroll.at < 250;
    const w = { t: Math.round(time()), how, by: Math.round(by), pinned, down: input.down, landed: input.landed, running, stack: stack() };
    S.n.writes += 1;
    frame.wrote = true;
    if (how === "scrollIntoView") frame.into = true;
    if (pinned) frame.end = true;
    scroll.page = s.scrollTop;
    note("write", w);
    const landing = how === "scrollIntoView" && time() - S.landing < 30000;
    if (running && !pinned && !input.landed && !landing) pending = w;
  };
  const top = Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop");
  Object.defineProperty(Element.prototype, "scrollTop", {
    configurable: true,
    enumerable: top.enumerable,
    get() { return top.get.call(this); },
    set(value) {
      if (S.own || this !== scroller()) {
        top.set.call(this, value);
        return;
      }
      const before = top.get.call(this);
      top.set.call(this, value);
      wrote(this, "scrollTop", top.get.call(this) - before);
    },
  });
  for (const name of ["scroll", "scrollTo", "scrollBy", "scrollIntoView"]) {
    const native = Element.prototype[name];
    Element.prototype[name] = function (...args) {
      const s = scroller();
      if (S.own || !s || (name === "scrollIntoView" ? !s.contains(this) : this !== s)) return native.apply(this, args);
      const before = top.get.call(s);
      const out = native.apply(this, args);
      wrote(s, name, top.get.call(s) - before);
      return out;
    };
  }

  const side = (url) => (url.searchParams.has("before") ? "earlier" : url.searchParams.has("from") ? "land" : "later");
  const inView = (at) => {
    const h = host();
    const s = scroller();
    const space = h?.querySelector(`[data-assistant-${at}-space]`);
    if (!s || !space?.isConnected) return false;
    const view = s.getBoundingClientRect();
    const box = space.getBoundingClientRect();
    return box.height > 0 && (at === "earlier" ? box.bottom > view.top : box.top < view.bottom);
  };
  const asked = {};
  const recent = [];
  const native = window.fetch;
  window.fetch = function (resource, init) {
    let url = null;
    try {
      url = new URL(typeof resource === "string" ? resource : resource.url, window.location.href);
    } catch {
      url = null;
    }
    if (!url || !url.pathname.endsWith(cfg.batches)) return native.call(this, resource, init);
    const s = scroller();
    const log = logOf(s);
    const at = side(url);
    const now = time();
    const ask = { t: Math.round(now), side: at, q: url.search, first: log?.firstElementChild?.dataset.messageId, last: log?.lastElementChild?.dataset.messageId, flying: { ...S.flying }, rest: s ? Math.round(s.scrollHeight - s.scrollTop - s.clientHeight) : null, since: Math.round(now - input.at) };
    S.n.asks += 1;
    note("ask", ask);
    if (S.flying[at] > 0) bad("two batches on their way at one side", ask);
    if (url.searchParams.has("before") && url.searchParams.get("before") !== ask.first) bad("a batch asked for that does not join the thread's first message", ask);
    if (url.searchParams.has("after") && url.searchParams.get("after") !== ask.last) bad("a batch asked for that does not join the thread's last message", ask);
    const last = asked[at];
    const reader = at === "later" && !url.search ? Math.max(input.at, called) : input.at;
    if (last && last.q === ask.q && last.done && (last.ok ? now - last.done < 250 : reader <= last.done)) bad(last.ok ? "a batch asked for again right after its answer" : "a failed batch asked for again with no move of the reader", { ask, was: { t: last.t, done: Math.round(last.done), ok: last.ok } });
    recent.push(now);
    while (recent[0] < now - 1000) recent.shift();
    if (recent.length > 8 && !S.fast) bad("more than 8 batches asked for within a second", ask);
    const resting = !input.chain && !input.down && now - input.at > 1500;
    if (resting && at !== "land" && now - S.landing > 5000) {
      const end = at === "later" && !url.search;
      if (end ? ask.rest > 2 && now - S.jumping > 30000 : !inView(at)) bad("a batch asked for at rest with no room of its side in view", ask);
    }
    asked[at] = ask;
    S.flying[at] += 1;
    const from = surface;
    const done = (ok, status) => {
      if (from === surface) S.flying[at] -= 1;
      ask.ok = ok;
      ask.done = time();
      if (!ok) S.n.failed += 1;
      note("answer", [at, status, ask.q]);
    };
    const going = native.call(this, resource, init);
    going.then((res) => done(res.ok, res.status), () => done(false, "error"));
    return going;
  };

  window.addEventListener("unhandledrejection", (event) => bad("unhandled rejection", String(event.reason?.message ?? event.reason).slice(0, 300)));
  // The browser tells of a ResizeObserver that changed a size it watches as
  // an error event: it delivers that change a frame later, nothing broke.
  window.addEventListener("error", (event) => {
    if (!String(event.message).startsWith("ResizeObserver loop")) bad("uncaught error", String(event.message).slice(0, 300));
  });

  const checkRun = (h, log) => {
    const ids = [];
    for (const node of log.children) ids.push(node.dataset.messageId || "");
    const key = ids.join(",");
    S.n.most = Math.max(S.n.most, ids.length);
    if (ids.length > cfg.bound) bad("the thread holds more messages than its bound", ids.length);
    if (key === lastKey) return;
    lastKey = key;
    note("run", [ids[0], ids.at(-1), ids.length]);
    if (ids.some((id, i) => id && ids.indexOf(id) !== i)) bad("a message stands twice in the thread", ids.filter((id, i) => id && ids.indexOf(id) !== i).slice(0, 5));
    const places = ids.map(place);
    let news = -1;
    for (let i = 0; i < ids.length; i += 1) {
      if (places[i] < 0) {
        if (news < 0) news = i;
        continue;
      }
      if (news >= 0) bad("a message of the thread stands after a later one", { id: ids[i], after: ids[news] });
      else if (i && places[i] !== places[i - 1] + 1) bad("the thread leaves messages out or stands out of order", { at: i, ids: ids.slice(Math.max(0, i - 2), i + 2) });
    }
    if (news > 0 && places[news - 1] !== cfg.seeded - 1) bad("the thread leaves messages out before its newest ones", { last: ids[news - 1], next: ids[news] });
    if (news >= 0) {
      const late = ids.slice(news).map((id) => S.extra.indexOf(id));
      let unknown = false;
      for (let i = 0; i < late.length; i += 1) {
        if (late[i] < 0) {
          unknown = true;
          continue;
        }
        if (unknown || (i ? late[i] !== late[i - 1] + 1 : news > 0 && late[i] !== 0)) bad("the thread's newest messages stand out of order or leave one out", { ids: ids.slice(news), want: S.extra });
      }
    }
    const before = h.querySelector("[data-assistant-earlier]");
    const shown = !!before && !before.hidden;
    if (places[0] >= 0) {
      if (shown !== places[0] > 0) bad("the line over the thread and its first message disagree", { first: ids[0], shown });
      else if (shown && Number(before.getAttribute("data-assistant-earlier-count")) !== places[0]) bad("the line over the thread counts wrong", { first: ids[0], count: before.getAttribute("data-assistant-earlier-count") });
    }
    const after = h.querySelector("[data-assistant-later]");
    const more = !!after && !after.hidden;
    const end = places.at(-1);
    if (!more && end >= 0 && end < cfg.seeded - 1) bad("the thread shows no line under it and does not hold its end", { last: ids.at(-1) });
  };

  new MutationObserver(() => {
    const s = scroller();
    const log = logOf(s);
    if (!log) return;
    S.n.most = Math.max(S.n.most, log.children.length);
    if (log.children.length > cfg.bound) bad("the thread holds more messages than its bound", log.children.length);
    const h = host();
    if (!S.on || !prev || prev.s !== s || prev.pinned || h.follow?.pinned || !s.clientHeight || Number(h.earlier?.room ?? 0) === prev.room) return;
    const now = time();
    if (input.down || now - Math.max(input.at, scroll.any) <= 250 || now < S.relax || frame.into || frame.end) return;
    note("room at rest", [prev.room, h.earlier.room]);
    compare(h, s, log, now, true);
  }).observe(document, { childList: true, subtree: true, attributes: true, attributeFilter: ["data-assistant-earlier-space"] });

  const read = (s, log, view) => {
    const nodes = log.children;
    let low = 0;
    let high = nodes.length;
    while (low < high) {
      const mid = (low + high) >> 1;
      if (nodes[mid].getBoundingClientRect().bottom > view.top + 1) high = mid;
      else low = mid + 1;
    }
    return nodes[low] ?? null;
  };

  // compare checks the message read against the last look at it and takes a
  // new one.
  const compare = (h, s, log, now, resting) => {
    const wrotes = frame;
    frame = { wrote: false, into: false, end: false, landed: false };
    const view = s.getBoundingClientRect();
    const scrolled = s.scrollTop;
    const pinned = !!h.follow?.pinned;
    const room = Number(h.earlier?.room ?? 0);
    const lax = now < S.relax || wrotes.into || wrotes.end;
    if (prev && prev.s === s && !lax) {
      const node = prev.node.isConnected && prev.node.parentElement === log ? prev.node : null;
      if (pinned && prev.pinned) {
        const rest = s.scrollHeight - scrolled - s.clientHeight;
        prev.off = resting && rest > 3 ? (prev.off || 0) + 1 : 0;
        if (prev.off === 3) bad("a follower stood off the end for three frames", { rest: Math.round(rest), top: Math.round(scrolled) });
      } else if (!pinned && !prev.pinned) {
        if (prev.screen >= view.height) {
          // Nothing is read in the empty room, the thread comes to the reader.
        } else if (!node) {
          if (resting) bad("the message read left the thread at rest", { id: prev.id });
        } else {
          const box = node.getBoundingClientRect();
          const screen = box.top - view.top;
          const moved = screen + scrolled - prev.at;
          if (resting && wrotes.wrote && prev.room > 0 && !room && place(log.firstElementChild.dataset.messageId || "") === 0) {
            S.n.snaps += 1;
          } else if (resting) {
            const by = Math.round(screen - prev.screen);
            const detail = { id: prev.id, by, above: Math.round(moved), top: [Math.round(prev.top), Math.round(scrolled)], height: [prev.height, s.scrollHeight], wrote: wrotes.wrote };
            if (Math.abs(by) <= cfg.tol) {
              // In place.
            } else if (Math.abs(moved) > cfg.tol) {
              bad("the message read moved on the screen at rest", detail);
            } else if (s.scrollHeight < prev.height - 1 && s.scrollHeight - scrolled - s.clientHeight <= 2) {
              bad("a shorter scroller moved the message read at rest", detail);
            } else {
              // A scroll with nothing changed above it and no input heard is
              // still the reader's: the browser keeps a touch to itself that
              // lands on a fling under load.
              heard("unheard scroll");
              scroll.at = now;
            }
          } else if (wrotes.wrote || wrotes.landed) {
            if (Math.abs(screen - prev.screen) > 900) bad("the message read jumped under a write to the scroller", { id: prev.id, by: Math.round(screen - prev.screen) });
          } else if (Math.abs(moved) > cfg.tol) {
            bad("the height above the message read changed under a scroll", { id: prev.id, by: Math.round(moved), screen: [Math.round(prev.screen), Math.round(screen)] });
          }
          if (!resting && !wrotes.wrote && !wrotes.landed) S.n.shift = Math.max(S.n.shift, Math.abs(Math.round(moved)));
        }
      }
    }
    const node = read(s, log, view);
    const off = prev && prev.s === s && pinned && prev.pinned ? prev.off : 0;
    if (node) {
      const box = node.getBoundingClientRect();
      prev = { s, node, id: node.dataset.messageId, screen: box.top - view.top, at: box.top - view.top + scrolled, top: scrolled, pinned, off, room, height: s.scrollHeight };
    } else {
      prev = null;
    }
  };

  const tick = () => {
    requestAnimationFrame(tick);
    const h = host();
    const s = scroller();
    const log = logOf(s);
    track(s);
    if (!s || !log || !s.clientHeight) {
      prev = null;
      return;
    }
    checkRun(h, log);
    const now = time();
    if (input.chain && !input.down && now - Math.max(input.at, scroll.at) > 700) input.chain = false;
    if (pending && now - pending.t > 250) pending = null;
    if (!S.on) {
      frame = { wrote: false, into: false, end: false, landed: false };
      prev = null;
      return;
    }
    S.n.frames += 1;
    const resting = !input.chain && !input.down && now - input.at > 250;
    if (!resting) S.n.moving += 1;
    compare(h, s, log, now, resting);
    const view = s.getBoundingClientRect();
    const x = view.left + view.width / 2;
    if (![view.top + 40, view.top + view.height / 2, view.bottom - 40].some((y) => document.elementFromPoint(x, y)?.closest("[data-assistant-message]"))) S.n.blank += 1;
  };
  requestAnimationFrame(tick);

  // drag moves the scroller the way a hand on the scrollbar or a tap on the
  // phone's status bar does: a scroll with no touch, wheel or key before it.
  S.drag = (by) => {
    const s = scroller();
    if (!s) return;
    heard(`drag ${by}`);
    S.own = true;
    s.scrollTop += by;
    S.own = false;
  };
  S.read = () => {
    const h = host();
    const s = scroller();
    const log = logOf(s);
    if (!s || !log) return null;
    const view = s.getBoundingClientRect();
    const ids = [...log.children].map((node) => node.dataset.messageId || "");
    const line = (at) => {
      const node = h.querySelector(`[data-assistant-${at}]`);
      return !!node && !node.hidden;
    };
    const button = h.querySelector("[data-chat-end]");
    const x = view.left + view.width / 2;
    const first = log.firstElementChild?.getBoundingClientRect();
    const at = read(s, log, view);
    return {
      first: ids[0], last: ids.at(-1), held: ids.length, state: log.lastElementChild?.dataset.state ?? "",
      top: Math.round(s.scrollTop), rest: Math.round(s.scrollHeight - s.scrollTop - s.clientHeight), height: s.scrollHeight,
      box: { x: Math.round(x), top: Math.round(view.top), bottom: Math.round(view.bottom), right: Math.round(view.right) },
      pinned: !!h.follow?.pinned, held: !!h.follow?.held?.(), loading: !!h.earlier?.loading, failed: [...(h.earlier?.failed ?? [])], live: !!h.earlier?.live,
      flying: S.flying.earlier + S.flying.later + S.flying.land,
      roomUp: inView("earlier"), roomDown: inView("later"), room: Number(h.earlier?.room ?? 0), under: Number(h.earlier?.under ?? 0),
      earlier: line("earlier"), later: line("later"),
      button: !!button && !button.hidden && button.getBoundingClientRect().height > 0,
      moving: input.chain || input.down || time() - scroll.any < 300,
      blank: ![view.top + 40, view.top + view.height / 2, view.bottom - 40].some((y) => document.elementFromPoint(x, y)?.closest("[data-assistant-message]")),
      firstTop: first ? Math.round(first.top - view.top) : null,
      screen: at ? { id: at.dataset.messageId, at: Math.round(at.getBoundingClientRect().top - view.top) } : null,
      bad: S.bad.length,
    };
  };
}

module.exports = { watch };
