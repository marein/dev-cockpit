import { toggleListFold } from "@dc/ctx";

class ListFold extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.addEventListener("click", (event) => {
      if (event.target instanceof Element && event.target.closest("[data-fold-list]")) toggleListFold();
    }, { signal });
    document.addEventListener("dc:list-fold", () => this.sync(), { signal });
    window.addEventListener("dc:navigated", () => this.sync(), { signal });
    this.sync();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  sync() {
    const button = this.querySelector("[data-fold-list]");
    if (!button) return;
    const folded = Boolean(this.closest(".dc-app")?.hasAttribute("data-list-folded"));
    const label = folded ? "Show the list" : "Hide the list";
    button.setAttribute("aria-expanded", String(!folded));
    button.setAttribute("aria-label", label);
    button.title = label;
  }
}

customElements.define("dc-list-fold", ListFold);
