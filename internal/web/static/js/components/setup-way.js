import { flash, takeAttributes, takeOver } from "@dc/dom";
import { missedServerEvent, onServerEvent } from "@dc/events";
import { createPull } from "@dc/pull";

// The line on the settings pages of a Setup item. The server decides what it
// says. The item's place is marked when the address names the item.
class SetupWay extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.mark();
    window.addEventListener("dc:navigated", () => this.mark(), { signal });
    const pull = createPull(() => `/setup/way/${this.getAttribute("item")}`, (doc) => this.take(doc), signal);
    onServerEvent("setup", pull, { signal });
    if (missedServerEvent("setup")) pull();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  // mark takes the item out of the address, so a reload marks nothing again.
  mark() {
    const url = new URL(window.location.href);
    if (url.searchParams.get("setup") !== this.getAttribute("item")) return;
    const spot = document.getElementById(url.hash.slice(1));
    if (spot) flash(spot, this.ac.signal);
    url.searchParams.delete("setup");
    window.history.replaceState(window.history.state, "", url);
  }

  take(doc) {
    const fresh = doc.querySelector("dc-setup-way");
    if (!fresh) return;
    takeAttributes(this, fresh);
    [...this.children].forEach((own, i) => {
      if (!own.isEqualNode(fresh.children[i])) takeOver(own, fresh.children[i]);
    });
  }
}

customElements.define("dc-setup-way", SetupWay);
