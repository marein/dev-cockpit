// The script of the page an HTML preview runs in, see internal/web/htmlpreview.go.
// It gets the text of the file from the cockpit and writes it into its own
// document. The page's scripts can send the same messages, so @dc/html-preview
// trusts none of them.
(() => {
  const cockpit = window.parent;
  if (cockpit === window) return;

  const MAX_PLACES = 20;
  const GROWTH_MS = 2000;
  const { origin } = location;
  const tell = (type, data) => cockpit.postMessage({ type: `dc-page-${type}`, ...data }, origin);

  // The page starts again while its source is edited, so it must not take the
  // focus before somebody used it.
  for (const target of [window, HTMLElement.prototype]) {
    const { focus } = target;
    target.focus = function (...args) {
      if (navigator.userActivation?.hasBeenActive ?? true) focus.apply(this, args);
    };
  }

  // Where the page is scrolled: the viewport under "", every other scrolled
  // element under its path from the root, written as child indexes.
  const places = new Map();
  let wanted = [];
  let settled = false;

  function wayTo(node) {
    if (node === document) return "";
    const way = [];
    for (let at = node; at !== document.documentElement; at = at.parentElement) {
      if (!at?.parentElement) return null;
      way.unshift([...at.parentElement.children].indexOf(at));
    }
    return way.join("/");
  }

  function scrollerAt(way) {
    if (way === "") return document.scrollingElement || document.documentElement;
    return way.split("/").reduce((at, i) => at?.children[i], document.documentElement);
  }

  function restore() {
    wanted = wanted.filter(([way, left, top]) => {
      const node = scrollerAt(way);
      node?.scrollTo({ left, top, behavior: "instant" });
      return !node || Math.abs(node.scrollTop - top) > 1 || Math.abs(node.scrollLeft - left) > 1;
    });
  }

  // Content that is drawn late, like a chart, can make the page long enough later.
  function restoreUntil(end) {
    if (settled) return;
    restore();
    if (wanted.length && performance.now() < end) requestAnimationFrame(() => restoreUntil(end));
    else requestAnimationFrame(() => { settled = true; });
  }

  let reporting = false;
  function onScroll(e) {
    const way = e.target.nodeType ? wayTo(e.target) : null;
    if (!settled || way === null) return;
    const node = scrollerAt(way);
    places.delete(way);
    places.set(way, [node.scrollLeft, node.scrollTop]);
    if (reporting) return;
    reporting = true;
    requestAnimationFrame(() => {
      reporting = false;
      tell("place", { place: JSON.stringify([...places].slice(-MAX_PLACES)) });
    });
  }

  // replace adds no history entry, back belongs to the cockpit.
  const jump = (hash) => location.replace(location.href.split("#")[0] + hash);

  function onClick(e) {
    const link = e.target.closest?.("a, area");
    const href = link?.getAttribute("href") ?? link?.getAttribute("xlink:href");
    if (href == null || e.defaultPrevented) return;
    if (/^\s*([a-z][a-z\d+.-]*:)?\/\//i.test(href)) {
      link.setAttribute("target", "_blank");
      link.setAttribute("rel", "noopener noreferrer");
      return;
    }
    if (/^\s*[a-z][a-z\d+.-]*:/i.test(href)) return;
    e.preventDefault();
    if (href.startsWith("#")) jump(href);
    else tell("link", { href });
  }

  function onKeydown(e) {
    if (e.code !== "KeyP" || !e.altKey || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.repeat) return;
    e.preventDefault();
    tell("close");
  }

  function write({ html, place, hash }) {
    try {
      wanted = JSON.parse(place).map(([way, [left, top]]) => [way, left, top]);
      for (const [way, ...at] of wanted) places.set(way, at);
    } catch {}

    // open() drops every listener, so the ones below come after it. Nothing is
    // added to the text of the file.
    document.open();
    addEventListener("scroll", onScroll, { capture: true, passive: true });
    addEventListener("click", onClick);
    addEventListener("keydown", onKeydown, { capture: true });
    for (const type of ["wheel", "touchstart", "pointerdown", "keydown"]) {
      addEventListener(type, () => { settled = true; }, { capture: true, passive: true, once: true });
    }
    addEventListener("DOMContentLoaded", restore);
    addEventListener("load", () => setTimeout(() => {
      if (hash) {
        settled = true;
        jump(`#${hash}`);
      } else {
        restoreUntil(performance.now() + GROWTH_MS);
      }
      requestAnimationFrame(() => requestAnimationFrame(() => tell("shown")));
    }));
    document.write(html);
    document.close();
  }

  addEventListener("message", (e) => {
    if (e.source === cockpit && e.origin === origin && e.data?.type === "dc-page-write") write(e.data);
  });
  addEventListener("load", () => tell("ready"));
})();
