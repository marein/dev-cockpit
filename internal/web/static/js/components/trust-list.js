import { missedServerEvent, onServerEvent } from "@dc/events";
import { getText } from "@dc/http";

// The rows also change when a link ends and when something is renamed or deleted.
const EVENTS = ["trust", "shares", "projects", "assistant"];

class TrustList extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.inFlight = false;
    this.dirty = false;
    for (const type of EVENTS) onServerEvent(type, () => this.refresh(), { signal: this.ac.signal });
    if (EVENTS.some(missedServerEvent)) this.refresh();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  refresh() {
    if (this.inFlight) {
      this.dirty = true;
      return;
    }
    this.inFlight = true;
    getText(window.location.pathname, { signal: this.ac.signal, headers: { "X-DC-Pull": "1" } })
      .then((html) => {
        if (!this.ac || html === this.shown) return;
        const fresh = new DOMParser().parseFromString(html, "text/html").querySelector("[data-trust-list]");
        const list = this.querySelector("[data-trust-list]");
        if (!fresh || !list) return;
        this.shown = html;
        list.replaceWith(fresh);
      })
      .catch(() => {})
      .finally(() => {
        this.inFlight = false;
        if (this.dirty && this.ac) {
          this.dirty = false;
          this.refresh();
        }
      });
  }
}

customElements.define("dc-trust-list", TrustList);
