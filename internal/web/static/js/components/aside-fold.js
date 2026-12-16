import { toggleAsideFold } from "@dc/ctx";

class AsideFold extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.addEventListener("click", (event) => {
      if (event.target instanceof Element && event.target.closest("[data-fold-aside]")) toggleAsideFold();
    }, { signal });
    document.addEventListener("dc:aside-fold", () => this.sync(), { signal });
    window.addEventListener("dc:navigated", () => this.sync(), { signal });
    this.sync();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  sync() {
    const button = this.querySelector("[data-fold-aside]");
    if (!button) return;
    const folded = Boolean(this.closest(".dc-app")?.hasAttribute("data-aside-folded"));
    const label = folded ? "Show Watching" : "Hide Watching";
    button.setAttribute("aria-expanded", String(!folded));
    button.setAttribute("aria-label", label);
    button.title = label;
  }
}

customElements.define("dc-aside-fold", AsideFold);
