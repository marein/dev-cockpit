import { get, set } from "@dc/store";

const KEY = "dc-rail-scroll";
const FADE = 20;

class RailAreas extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.wanted = Number(get(KEY)) || 0;
    this.scrolled = false;
    this.addEventListener("scroll", () => {
      if (!this.clientHeight) return;
      if (Math.abs(this.scrollTop - this.at) > 1) this.scrolled = true;
      if (this.scrolled) this.keep();
      this.fade();
    }, { signal: this.ac.signal, passive: true });
    this.resizes = new ResizeObserver(() => this.sync());
    this.resizes.observe(this);
    this.changes = new MutationObserver(() => this.sync());
    this.changes.observe(this, { childList: true, subtree: true });
    this.sync();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.resizes?.disconnect();
    this.changes?.disconnect();
  }

  sync() {
    if (!this.clientHeight) return;
    if (!this.scrolled) this.place();
    this.fade();
  }

  // The update button under the areas is rendered hidden, dc-update-check shows
  // it later if there is an update. Until then the areas are taller and can
  // clamp the wanted position, so a clamped position is not stored.
  place() {
    this.scrollTop = this.wanted;
    const before = this.scrollTop;
    this.reveal();
    this.at = this.scrollTop;
    if (this.at !== before) this.keep();
  }

  keep() {
    this.wanted = Math.round(this.scrollTop);
    set(KEY, String(this.wanted));
  }

  reveal() {
    const active = this.querySelector(".dc-rail-btn.active");
    if (!active) return;
    const box = this.getBoundingClientRect();
    const entry = active.getBoundingClientRect();
    const room = Math.min(FADE, Math.max(0, (box.height - entry.height) / 2));
    const above = entry.top - box.top - room;
    const below = entry.bottom - box.bottom + room;
    if (above < 0) this.scrollTop += Math.floor(above);
    else if (below > 0) this.scrollTop += Math.ceil(below);
  }

  fade() {
    const size = Math.min(FADE, this.clientHeight / 4);
    const top = this.scrollTop;
    const bottom = this.scrollHeight - this.clientHeight - top;
    this.style.setProperty("--dc-fade-top", `${top < 1 ? 0 : Math.min(size, top)}px`);
    this.style.setProperty("--dc-fade-bottom", `${bottom < 1 ? 0 : Math.min(size, bottom)}px`);
  }
}

customElements.define("dc-rail-areas", RailAreas);
