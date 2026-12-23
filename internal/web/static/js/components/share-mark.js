import { missedServerEvent, onServerEvent } from "@dc/events";
import { getText } from "@dc/http";

class ShareMark extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.inFlight = false;
    this.dirty = false;
    onServerEvent("shares", () => void this.refresh(), { signal: this.ac.signal });
    if (missedServerEvent("shares")) void this.refresh();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  async refresh() {
    if (this.inFlight) {
      this.dirty = true;
      return;
    }
    const { signal } = this.ac;
    this.inFlight = true;
    this.dirty = false;
    try {
      const html = (await getText(this.getAttribute("src"), { signal })).trim();
      if (!signal.aborted && Boolean(html) !== Boolean(this.firstElementChild)) this.innerHTML = html;
    } catch (error) {
      void error;
    } finally {
      this.inFlight = false;
      if (this.dirty && this.ac) void this.refresh();
    }
  }
}

customElements.define("dc-share-mark", ShareMark);
