import { appPath, getText } from "@dc/http";
import { singleFlight } from "@dc/single-flight";

const finePointer = window.matchMedia("(pointer: fine)");
const PAUSE_MS = 200;
const WORD_KEY = "dc-assistant-search";

// The search across every assistant's thread in its sheet. The server answers
// the rows for the word in the field; a row is a link that opens the thread
// on its message, the sheet closes as it goes. The arrows walk from the field
// through the rows, Enter in the field opens the first, Escape closes the
// sheet like any other. The word outlives a navigation for the tab's life,
// so the sheet reopens on it after a hit was opened.
class AssistantSearch extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.input = this.querySelector("[data-assistant-search-input]");
    this.hits = this.querySelector("[data-assistant-search-hits]");
    this.clear = this.querySelector("[data-assistant-search-clear]");
    this.url = this.getAttribute("search-url");
    if (!this.input || !this.hits || !this.url) return;
    this.ac = new AbortController();
    const signal = this.ac.signal;
    this.timer = 0;
    this.shown = null;
    this.pull = singleFlight(() => this.fetchHits());
    this.sheet = this.closest(".offcanvas");
    this.input.value = readWord();
    this.clear?.classList.toggle("d-none", !this.input.value);

    this.input.addEventListener("input", () => {
      this.clear?.classList.toggle("d-none", !this.input.value);
      keepWord(this.input.value);
      window.clearTimeout(this.timer);
      this.timer = window.setTimeout(() => void this.pull(), PAUSE_MS);
    }, { signal });
    this.clear?.addEventListener("click", () => {
      this.input.value = "";
      this.input.dispatchEvent(new Event("input"));
      this.input.focus();
    }, { signal });
    this.addEventListener("keydown", (event) => this.onKeydown(event), { signal });
    this.hits.addEventListener("click", (event) => {
      if (event.target.closest("[data-assistant-hit]")) this.closeSheet();
    }, { signal });
    this.sheet?.addEventListener("show.bs.offcanvas", () => {
      this.shown = null;
      if (this.input.value.trim()) void this.pull();
    }, { signal });
    this.sheet?.addEventListener("shown.bs.offcanvas", () => {
      if (finePointer.matches) this.input.focus();
    }, { signal });
  }

  disconnectedCallback() {
    window.clearTimeout(this.timer);
    this.ac?.abort();
    this.ac = null;
  }

  async fetchHits() {
    const query = this.input.value.trim();
    if (query === this.shown) return;
    const url = appPath(this.url) + "?q=" + encodeURIComponent(query);
    let html;
    try {
      html = await getText(url, { signal: this.ac?.signal });
    } catch (error) {
      if (error.name === "AbortError" || !this.ac || this.input.value.trim() !== query) return;
      const line = document.createElement("div");
      line.className = "p-3 text-danger small";
      line.setAttribute("role", "alert");
      line.textContent = error.message || "The search failed.";
      this.hits.replaceChildren(line);
      this.shown = null;
      return;
    }
    if (!this.ac || this.input.value.trim() !== query) return;
    this.hits.innerHTML = html;
    this.hits.scrollTop = 0;
    this.shown = query;
    await window.app?.loadElements?.(this.hits);
  }

  rows() {
    return [...this.hits.querySelectorAll("[data-assistant-hit]")];
  }

  onKeydown(event) {
    if (event.isComposing) return;
    const rows = this.rows();
    const at = rows.indexOf(document.activeElement);
    if (event.key === "Enter" && event.target === this.input) {
      event.preventDefault();
      window.clearTimeout(this.timer);
      if (this.shown === this.input.value.trim()) rows[0]?.click();
      else void this.pull().then(() => this.rows()[0]?.click());
      return;
    }
    if (event.key === "ArrowDown") {
      const next = rows[at + 1];
      if (!next) return;
      event.preventDefault();
      next.focus();
      return;
    }
    if (event.key === "ArrowUp" && at >= 0) {
      event.preventDefault();
      (rows[at - 1] || this.input).focus();
    }
  }

  closeSheet() {
    if (this.sheet) window.bootstrap?.Offcanvas.getInstance(this.sheet)?.hide();
  }
}

function readWord() {
  try {
    return window.sessionStorage.getItem(WORD_KEY) || "";
  } catch {
    return "";
  }
}

function keepWord(word) {
  try {
    if (word) window.sessionStorage.setItem(WORD_KEY, word);
    else window.sessionStorage.removeItem(WORD_KEY);
  } catch {
    void 0;
  }
}

customElements.define("dc-assistant-search", AssistantSearch);
