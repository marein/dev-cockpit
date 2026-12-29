import { missedServerEvent, onServerEvent } from "@dc/events";
import { createPull } from "@dc/pull";
import { withoutTip } from "@dc/tooltip";

// The Setup ring in the status line. Its parts are swapped in place, so an open
// menu stays open when an item changes elsewhere.
class SetupRing extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    const pull = createPull(() => "/setup/ring", (doc) => this.take(doc), signal);
    onServerEvent("setup", pull, { signal });
    if (missedServerEvent("setup")) pull();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  take(doc) {
    const fresh = doc.querySelector("dc-setup-ring");
    if (!fresh) return;
    const toggle = this.querySelector("[data-setup-ring]");
    if (fresh.hidden) window.bootstrap?.Dropdown.getInstance(toggle)?.hide();
    for (const part of ["[data-setup-ring]", "[data-setup-ring-menu]"]) this.swap(this.querySelector(part), fresh.querySelector(part));
    this.hidden = fresh.hidden;
    window.bootstrap?.Dropdown.getInstance(toggle)?.update();
  }

  swap(part, fresh) {
    if (withoutTip(() => part.innerHTML) === fresh.innerHTML) return;
    const rows = () => [...part.querySelectorAll(".dropdown-item")];
    const held = rows().indexOf(document.activeElement);
    part.replaceChildren(...fresh.childNodes);
    if (held >= 0) rows()[Math.min(held, rows().length - 1)]?.focus({ preventScroll: true });
  }
}

customElements.define("dc-setup-ring", SetupRing);
