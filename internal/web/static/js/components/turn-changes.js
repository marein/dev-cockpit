import { getText } from "@dc/http";

// The fold under a job's report with what its coder changed in that leg. The
// tree is the server's fragment, loaded when the fold first opens, so a thread
// of many reports carries no diff until somebody asks for one.
class TurnChanges extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.fold = this.querySelector("[data-turn-changes-fold]");
    this.fold?.addEventListener("toggle", () => this.load(), { signal: this.ac.signal });
    this.load();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.loading = false;
  }

  async load() {
    if (!this.fold?.open || this.loaded || this.loading || !this.ac) return;
    const body = this.querySelector("[data-turn-changes-body]");
    const { signal } = this.ac;
    this.loading = true;
    try {
      const html = await getText(this.getAttribute("src"), { signal });
      if (signal.aborted) return;
      body.innerHTML = html;
      this.loaded = true;
    } catch {
      if (signal.aborted) return;
      body.textContent = "The changes could not be loaded, close and open again to retry.";
    } finally {
      if (!signal.aborted) this.loading = false;
    }
  }
}

customElements.define("dc-turn-changes", TurnChanges);
