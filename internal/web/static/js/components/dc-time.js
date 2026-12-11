// The words of a relative stamp change 45 seconds apart at the closest, so a
// tick every quarter minute is never more than one step behind.
const TICK = 15000;

function ago(at, now) {
  const seconds = Math.max(0, (now - at) / 1000);
  if (seconds < 45) return "just now";
  if (seconds < 3600) return Math.round(seconds / 60) + "m ago";
  if (seconds < 86400) return Math.round(seconds / 3600) + "h ago";
  return Math.round(seconds / 86400) + "d ago";
}

// One formatter for every stamp: a thread moved into a fresh surface
// connects all of its stamps again, and building the format is what costs.
const STAMP = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

// One clock moves every relative stamp on the page, and only while the page
// shows. A hidden tab's timers are throttled or frozen, so a page that shows
// again paints at once instead of waiting for the next tick.
const relative = new Set();
let clock = 0;

function tick() {
  const now = Date.now();
  for (const time of relative) time.paint(now);
}

function wind() {
  const run = relative.size > 0 && document.visibilityState === "visible";
  if (run && !clock) clock = setInterval(tick, TICK);
  if (!run && clock) {
    clearInterval(clock);
    clock = 0;
  }
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") tick();
  wind();
});

class DcTime extends HTMLElement {
  static observedAttributes = ["datetime"];

  #at = NaN;

  connectedCallback() {
    this.render();
  }

  disconnectedCallback() {
    if (relative.delete(this) && !relative.size) wind();
  }

  attributeChangedCallback() {
    if (this.isConnected) this.render();
  }

  render() {
    const stamp = new Date(this.getAttribute("datetime") || "");
    this.#at = stamp.getTime();
    if (Number.isNaN(this.#at)) {
      if (relative.delete(this) && !relative.size) wind();
      return;
    }
    if (this.hasAttribute("relative")) {
      this.title = STAMP.format(stamp);
      this.paint(Date.now());
      relative.add(this);
      if (relative.size === 1) wind();
      return;
    }
    const text = STAMP.format(stamp);
    if (this.textContent !== text) this.textContent = text;
  }

  paint(now) {
    const text = ago(this.#at, now);
    if (this.textContent !== text) this.textContent = text;
  }
}

customElements.define("dc-time", DcTime);
