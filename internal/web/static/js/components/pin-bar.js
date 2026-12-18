import { ensureOk, getText, postForm } from "@dc/http";
import { missedServerEvent, onServerEvent } from "@dc/events";
import { takeOver } from "@dc/dom";
import { notifyError } from "@dc/toast";

// A pull of the owner's page swaps the whole surface and its bar with it, the
// bar that replaces one shows the pin that one showed.
const handed = new Map();

// The pin bar over a thread (assistant_pins.gohtml). It shows one pin, the
// newest when it comes. A tap asks the conversation it stands in whether its
// thread shows that pin's message right now (dc-assistant-in-view,
// @dc/chat-pins). Where it does not, the tap lands there (dc-assistant-jump)
// and the bar stays on it. Where it does, the tap lands on the next older pin
// and shows that one, after the oldest the newest again. Nothing remembers a
// landing: the thread is read at the tap, so a scroll, a reload, a swap of
// the page or new messages that took the message out of view bring the next
// tap back to it first. A row of its list lands on its pin, shows it in the
// bar and closes the list. The bar pulls its rows and list again once a newer
// reading of its assistant's pins is told (dc:pins) or the thread moved, and
// shows a pin that came new, else its pin, else the next older one where that
// pin went.
class PinBar extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.assistant = this.getAttribute("assistant-id") || "";
    this.pulling = null;
    this.dirty = false;
    const was = handed.get(this.assistant);
    this.point(was || "");
    this.addEventListener("click", (event) => this.onClick(event), { signal });
    this.addEventListener("submit", (event) => void this.unpin(event), { signal });
    document.addEventListener("dc:pins", (event) => {
      if (event.detail.assistant === this.assistant && event.detail.rev > this.rev()) void this.refresh();
    }, { signal });
    onServerEvent("assistant", () => void this.refresh(), { signal });
    if (missedServerEvent("assistant")) void this.refresh();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    handed.set(this.assistant, this.current);
    queueMicrotask(() => handed.delete(this.assistant));
  }

  rows() {
    return [...this.querySelectorAll("[data-pin-bar-row]")];
  }

  rev() {
    return Number(this.querySelector("[data-pin-bar-rows]")?.dataset.pinsRev) || 0;
  }

  // point shows the pin id names, the newest where none of them is that pin,
  // and puts the mark where it stands among all of them.
  point(id) {
    const rows = this.rows();
    const at = Math.max(0, rows.findIndex((row) => row.dataset.pinBarRow === id));
    rows.forEach((row, i) => { row.hidden = i !== at; });
    this.current = rows[at]?.dataset.pinBarRow || "";
    this.hidden = !rows.length;
    if (!rows.length) this.closeList();
    const thumb = this.querySelector("[data-pin-bar-thumb]");
    if (!thumb || !rows.length) return;
    const size = `max(3px, ${100 / rows.length}%)`;
    thumb.style.height = size;
    thumb.style.top = rows.length > 1 ? `calc((100% - ${size}) * ${at / (rows.length - 1)})` : "0px";
  }

  after(id) {
    const rows = this.rows();
    const at = rows.findIndex((row) => row.dataset.pinBarRow === id);
    return rows[(at + 1) % rows.length]?.dataset.pinBarRow || "";
  }

  onClick(event) {
    if (event.target.closest("[data-pin-bar-next]")) {
      const id = this.inView(this.current) ? this.after(this.current) : this.current;
      if (id && this.jump(id)) this.point(id);
      return;
    }
    const link = event.target.closest("[data-assistant-pin-jump]");
    if (!link || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const id = link.dataset.assistantPinJump;
    if (!this.jump(id)) return;
    event.preventDefault();
    this.closeList();
    this.point(id);
  }

  // inView and jump ask the conversation the bar stands in, which answers by
  // taking the event.
  inView(id) {
    return !!id && this.ask("dc-assistant-in-view", id);
  }

  jump(id) {
    return this.ask("dc-assistant-jump", id);
  }

  ask(type, id) {
    return !this.dispatchEvent(new CustomEvent(type, { bubbles: true, cancelable: true, detail: { message: id } }));
  }

  closeList() {
    window.bootstrap?.Dropdown.getInstance(this.querySelector('[data-bs-toggle="dropdown"]'))?.hide();
  }

  // The row Unpin stood in leaves with the pull, the focus stays in the
  // open list, where Escape closes it.
  async unpin(event) {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    event.preventDefault();
    event.stopPropagation();
    const list = form.closest("[data-pin-menu]");
    const button = form.querySelector("button");
    if (button) button.disabled = true;
    try {
      await ensureOk(await postForm(form.action, Object.fromEntries(new FormData(form))), "The pin could not be taken off.");
    } catch (error) {
      notifyError(error);
    } finally {
      if (button) button.disabled = false;
    }
    await this.refresh();
    if (list && !list.contains(document.activeElement)) (list.querySelector("[data-assistant-pin-jump]") || list).focus({ preventScroll: true });
  }

  // A pull asked for while one is out runs once that one is done.
  refresh() {
    if (this.pulling) {
      this.dirty = true;
      return this.pulling;
    }
    this.dirty = false;
    this.pulling = this.pull().finally(() => {
      this.pulling = null;
      if (this.dirty && this.ac) return this.refresh();
    });
    return this.pulling;
  }

  async pull() {
    let html;
    try {
      html = await getText(this.getAttribute("list-url"));
    } catch {
      return;
    }
    const holder = document.createElement("div");
    holder.innerHTML = html;
    const fresh = holder.querySelector("[data-pin-bar-rows]");
    const list = holder.querySelector("[data-pins-list]");
    const rows = this.querySelector("[data-pin-bar-rows]");
    const shown = this.querySelector("[data-pins-list]");
    if (!this.ac || !fresh || !list || !rows || !shown) return;
    const before = this.rows().map((row) => row.dataset.pinBarRow);
    const was = before.indexOf(this.current);
    takeOver(rows, fresh);
    takeOver(shown, list);
    const now = this.rows().map((row) => row.dataset.pinBarRow);
    const came = now.find((id) => !before.includes(id));
    const kept = was < 0 ? "" : [...before.slice(was), ...before.slice(0, was)].find((id) => now.includes(id));
    this.point(came || kept || "");
  }
}

customElements.define("dc-pin-bar", PinBar);
