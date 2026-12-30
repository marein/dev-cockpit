import * as projectActions from "@dc/project-actions";
import { menuJustClosed, wireRowMenus } from "@dc/contextmenu";

// The project index, the list column beside the board and the phone's sheet:
// every row carries the project's menu behind its three dots, on a right click
// and on a touch long press. The column is swapped whole on every projects,
// terminals and docker event (@dc/ctx beside the board, dc-ctx-sheet in the
// sheet), and this element is the list itself, so every render wires its own
// rows. An open menu outlives that swap on purpose, the way the tab strip's
// does: it acts on the facts the row carried when it opened, and a navigation
// closes it like every other menu. The entries are built out of what the row
// carries, the same attributes and hidden spans the board's git and compose
// buttons carry, through @dc/project-actions.
class ProjectIndex extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    wireRowMenus(this, "[data-index-project]", (row, x, y) => this.openRowMenu(row, x, y), { signal });
    this.addEventListener("click", (event) => {
      const button = event.target.closest("[data-index-menu]");
      if (!button) return;
      // The dots sit inside the row's link: the click is neither the link's
      // nor, in the sheet, the tap that closes it.
      event.preventDefault();
      event.stopPropagation();
      if (menuJustClosed()) return;
      const rect = button.getBoundingClientRect();
      this.openRowMenu(button.closest("[data-index-project]"), Math.round(rect.right), Math.round(rect.bottom));
    }, { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  openRowMenu(row, x, y) {
    if (!row) return false;
    projectActions.openProjectMenu({
      name: row.dataset.indexProject,
      path: row.dataset.indexPath,
      tagsURL: row.dataset.indexTagsUrl,
      deleteNote: row.dataset.indexDeleteNote,
      gitHolder: row.dataset.gitProject ? row : null,
      gitIcon: row.querySelector("[data-index-menu] .ti"),
      composeHolder: row.dataset.dockerProject ? row : null,
    }, { x, y });
    return true;
  }
}

customElements.define("dc-project-index", ProjectIndex);
