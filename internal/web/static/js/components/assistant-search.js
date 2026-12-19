import { appPath, getText } from "@dc/http";
import { singleFlight } from "@dc/single-flight";

const PAUSE_MS = 200;
// A warm search answers well within this, its spinner would only blink.
const SPIN_MS = 300;

// Every page draws its list column anew. The hits a column showed and its
// scroll position carry over to the next page's column, or to the list sheet
// opened after it, which shows them at once without a request, so opening a
// message or an assistant changes only the right side. A page of another area
// drops them.
let kept = null;

// The messages that hold every word of the list's filter, under the rows the
// filter leaves, in the list column and in the list sheet alike. Enter in the
// filter opens the first row left, else the first message.
class AssistantSearch extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.column = this.closest(".dc-ctx");
    this.field = this.column?.querySelector("[data-ctx-filter]");
    this.body = this.column?.querySelector(".dc-ctx-body");
    this.url = this.getAttribute("search-url");
    if (!this.field || !this.body || !this.url) return;
    this.area = this.closest("[data-area]")?.dataset.area || "";
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.timer = 0;
    this.shown = "";
    this.pull = singleFlight(() => this.fetchHits());
    this.field.addEventListener("input", () => this.typed(), { signal });
    this.field.addEventListener("keydown", (event) => this.onKeydown(event), { signal });
    document.addEventListener("dc:list-fold", () => void this.pull(), { signal });
    window.addEventListener("pe:navigate", (event) => this.keep(event.detail), { signal });
    window.addEventListener("dc:navigated", () => this.markCurrent(), { signal });
    void this.pull();
  }

  disconnectedCallback() {
    window.clearTimeout(this.timer);
    this.ac?.abort();
    this.ac = null;
  }

  // Typing scrolls the list to the top, where the row Enter opens stands.
  // The filter puts a remembered text back without the focus, then the
  // scroll position stays.
  typed() {
    window.clearTimeout(this.timer);
    const query = this.field.value.trim();
    if (!query) this.settle();
    if (kept?.query === query && query !== this.shown && this.getClientRects().length) {
      const { html, top } = kept;
      kept = null;
      void this.show(html, query);
      // The scroll position holds only after the filter hid the rows, its
      // listener on the same input runs after this one.
      queueMicrotask(() => { this.body.scrollTop = top; });
      return;
    }
    if (document.activeElement === this.field) this.body.scrollTo(0, 0);
    this.timer = window.setTimeout(() => void this.pull(), PAUSE_MS);
  }

  keep(detail) {
    if (this.shown && this.getClientRects().length) kept = { query: this.shown, html: this.html, top: this.body.scrollTop };
    detail.succeed.push(() => {
      if (document.querySelector(".dc-app")?.dataset.area !== this.area) kept = null;
    });
  }

  // A column out of sight, the page's column on a phone or a folded one,
  // sends no request. An answer to an older text leaves the region busy, the
  // newer text's own request follows and settles it.
  async fetchHits() {
    const query = this.field.value.trim();
    if (query === this.shown || (query && !this.getClientRects().length)) {
      this.settle();
      return;
    }
    let html = "";
    if (query) {
      this.setAttribute("aria-busy", "true");
      const spin = window.setTimeout(() => this.spin(), SPIN_MS);
      try {
        html = await getText(appPath(this.url) + "?q=" + encodeURIComponent(query), { signal: this.ac?.signal });
      } catch (error) {
        if (error.name === "AbortError" || !this.ac || this.field.value.trim() !== query) return;
        this.settle();
        const line = document.createElement("div");
        line.className = "editor-palette-empty text-danger small";
        line.setAttribute("role", "alert");
        line.textContent = error.message || "The search failed.";
        this.replaceChildren(line);
        this.shown = null;
        return;
      } finally {
        window.clearTimeout(spin);
      }
      if (!this.ac || this.field.value.trim() !== query) return;
    }
    await this.show(html, query);
  }

  // The messages of an older text go, they no longer fit the rows above.
  spin() {
    const query = this.field.value.trim();
    if (!this.ac || !query || query === this.shown || this.spinner) return;
    this.spinner = document.createElement("div");
    this.spinner.className = "text-secondary small text-center py-3";
    this.spinner.innerHTML = '<span class="spinner-border spinner-border-sm" role="status" aria-label="Searching messages"></span>';
    this.replaceChildren(this.spinner);
    this.shown = null;
    delete this.dataset.query;
  }

  settle() {
    this.removeAttribute("aria-busy");
    this.spinner?.remove();
    this.spinner = null;
  }

  show(html, query) {
    this.settle();
    this.innerHTML = html;
    this.html = html;
    this.shown = query;
    this.dataset.query = query;
    this.markCurrent();
    return window.app?.loadElements?.(this);
  }

  // The hit of the open message is marked current, like its assistant's row.
  // A new page draws its column before its address is set, so the mark is set
  // again after the navigation.
  markCurrent() {
    const here = window.location.pathname + window.location.search;
    for (const hit of this.querySelectorAll("[data-assistant-hit]")) hit.classList.toggle("active", hit.getAttribute("href").split("#")[0] === here);
  }

  onKeydown(event) {
    if (event.key !== "Enter" || event.isComposing) return;
    const query = this.field.value.trim();
    if (!query) return;
    event.preventDefault();
    window.clearTimeout(this.timer);
    const open = () => [...this.column.querySelectorAll("[data-assistant-body] [data-assistant-instance], [data-assistant-hit]")].find((row) => row.getClientRects().length)?.click();
    if (this.shown === query) open();
    else void this.pull().then(open);
  }
}

customElements.define("dc-assistant-search", AssistantSearch);
