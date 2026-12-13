import { onServerEvent } from "@dc/events";
import { ensureOk } from "@dc/http";
import { renameCoder } from "@dc/rename";

// A heading that keeps its terminal's name current. The name of a coder lives
// with the program, not with the page: the CLI writes it into its own session
// record, so a rename happens where no handler can announce it and the heading
// would stand on whatever was true when the page was rendered. The server sees
// the moved name on its next watch tick and sends the plain `terminals` event
// every other terminal change sends; this pulls the one name from name-url and
// re-applies it to the label and, with a title-suffix, to the browser title.
// With rename-id, a click on the label opens that coder's rename (rename-mode
// says how, see @dc/rename), and a new name arrives the same way once the CLI
// ran the command. A coder that moved to another session since the page was
// opened answers that session's id with its name, and the rename follows it.
class LiveName extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.url = this.getAttribute("name-url");
    this.titleSuffix = this.getAttribute("title-suffix") ?? "";
    this.label = this.querySelector("[data-name-label]");
    if (!this.label) return;
    this.renameID = this.getAttribute("rename-id");
    if (this.renameID) {
      const options = { mode: this.getAttribute("rename-mode"), label: this.getAttribute("coder-label") };
      const rename = () => void renameCoder(this.renameID, this.label.textContent.trim(), options);
      this.label.addEventListener("click", rename, { signal: this.ac.signal });
      this.label.addEventListener("keydown", (event) => {
        if (event.key !== "Enter" && event.key !== " ") return;
        event.preventDefault();
        rename();
      }, { signal: this.ac.signal });
    }
    if (!this.url) return;
    this.pulling = false;
    this.dirty = false;
    onServerEvent("terminals", () => void this.sync(), { signal: this.ac.signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  // sync pulls the current name and applies it when it moved. Overlapping
  // events coalesce into one trailing pull, so a burst costs two fetches at
  // most instead of one per event.
  async sync() {
    if (!this.ac) return;
    if (this.pulling) {
      this.dirty = true;
      return;
    }
    this.dirty = false;
    this.pulling = true;
    try {
      const response = await ensureOk(await fetch(this.url, { headers: { Accept: "text/html" }, cache: "no-store", signal: this.ac.signal }), "Request failed.");
      const name = (await response.text()).trim();
      const id = response.headers.get("X-Coder-Id");
      if (id && this.renameID) this.renameID = id;
      if (name && name !== this.label.textContent.trim()) {
        this.label.textContent = name;
        if (this.titleSuffix) document.title = name + this.titleSuffix;
      }
    } catch (error) {
      void error;
    } finally {
      this.pulling = false;
      if (this.dirty && this.ac) void this.sync();
    }
  }
}

customElements.define("dc-live-name", LiveName);
