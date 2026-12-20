class Rows extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.addEventListener("click", (event) => {
      event.target.closest("[data-row-remove]")?.closest("[data-row]")?.remove();
      if (!event.target.closest("[data-row-add]")) return;
      const row = this.querySelector("template").content.firstElementChild.cloneNode(true);
      this.querySelector("[data-rows]").append(row);
      row.querySelector("input").focus();
    }, { signal: this.ac.signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }
}

customElements.define("dc-rows", Rows);
