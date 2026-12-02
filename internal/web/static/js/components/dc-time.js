export function relativeTime(value) {
  const t = value instanceof Date ? value.getTime() : Date.parse(value);
  if (Number.isNaN(t)) return "";
  const seconds = Math.max(0, (Date.now() - t) / 1000);
  if (seconds < 45) return "just now";
  if (seconds < 3600) return Math.round(seconds / 60) + "m ago";
  if (seconds < 86400) return Math.round(seconds / 3600) + "h ago";
  return Math.round(seconds / 86400) + "d ago";
}

// One formatter for every stamp: a thread moved into a fresh surface
// connects all of its stamps again, and building the format is what costs.
const STAMP = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

class DcTime extends HTMLElement {
  static observedAttributes = ["datetime"];

  connectedCallback() {
    this.render();
  }

  attributeChangedCallback() {
    if (this.isConnected) this.render();
  }

  render() {
    const stamp = new Date(this.getAttribute("datetime") || "");
    if (Number.isNaN(stamp.getTime())) return;
    if (this.hasAttribute("relative")) {
      this.textContent = relativeTime(stamp);
      this.title = STAMP.format(stamp);
      return;
    }
    const text = STAMP.format(stamp);
    if (this.textContent !== text) this.textContent = text;
  }
}

customElements.define("dc-time", DcTime);
