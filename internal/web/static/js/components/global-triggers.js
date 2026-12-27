import { filesItem } from "@dc/assistant-actions";
import { openMenu, wireRowMenus } from "@dc/contextmenu";
import { deleteTrigger, pauseTrigger } from "@dc/trigger-actions";
import { openFormModal } from "dc-form-modal";

const ROW = "[data-global-trigger-row]";

// The menu of a row in the list of the global triggers, on a right click, a
// long press and its three dots. The list around the rows refreshes itself
// (dc-assistant-list), and a row that held the focus holds it after the swap.
class GlobalTriggers extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    wireRowMenus(this, ROW, (row, x, y) => this.openRowMenu(row, x, y), { signal });
    this.addEventListener("click", (event) => {
      const button = event.target.closest("[data-trigger-menu]");
      if (!button) return;
      event.preventDefault();
      event.stopPropagation();
      const rect = button.getBoundingClientRect();
      this.openRowMenu(button.closest(ROW), rect.left, rect.bottom + 4);
    }, { signal });
    this.addEventListener("focusin", (event) => { this.focused = event.target.closest(ROW)?.dataset.globalTriggerRow; }, { signal });
    // A swap takes the focused row out while it still counts as connected, so
    // whether the focus left or the row did shows once the swap is through.
    this.addEventListener("focusout", ({ target }) => queueMicrotask(() => {
      if (target.isConnected && !this.contains(document.activeElement)) this.focused = "";
    }), { signal });
    document.addEventListener("dc:assistant-counts", () => this.keepFocus(), { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  keepFocus() {
    if (!this.focused || document.activeElement !== document.body) return;
    this.querySelector(`[data-global-trigger-row="${CSS.escape(this.focused)}"]`)?.focus({ preventScroll: true });
  }

  openRowMenu(row, x, y) {
    if (!row) return null;
    // A long press on the grip is both a drag and a menu, the menu wins.
    row.closest("dc-assistant-list").order?.cancel();
    const { globalTriggerRow: id, triggerName: name, triggerChange: change, triggerPaused } = row.dataset;
    const paused = triggerPaused !== undefined;
    return openMenu({
      x,
      y,
      signal: this.ac.signal,
      items: [
        { label: "Open", icon: "ti-message", href: row.href, action: () => window.app.navigate(row.href) },
        filesItem(row.getAttribute("href")),
        change && { label: "Change", icon: "ti-pencil", href: change, action: () => openFormModal(change, row) },
        change && { label: paused ? "Resume" : "Pause", icon: paused ? "ti-player-play" : "ti-player-pause", action: () => void pauseTrigger(id, !paused) },
        { label: "Delete", icon: "ti-trash", danger: true, action: () => void this.delete(id, name, row.getAttribute("href")) },
      ],
    });
  }

  // The page of a deleted trigger leaves by itself, its editor does not.
  async delete(id, name, url) {
    if (await deleteTrigger(id, name) && window.location.pathname.startsWith(`${url}/`)) window.app.navigate("/triggers");
  }
}

customElements.define("dc-global-triggers", GlobalTriggers);
