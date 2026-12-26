import { flash, moveFocus, qs, qsa, takeOver } from "@dc/dom";
import { missedServerEvent, onServerEvent } from "@dc/events";
import { heldLine } from "@dc/held-line";
import { ensureOk, postForm } from "@dc/http";
import { createPull } from "@dc/pull";
import { notifyError } from "@dc/toast";

// The items and tips of the Setup page, pulled again on every setup event, so a
// change on another device shows here too. An item whose state changed folds or
// unfolds at its place, every other one stays the way the user left it. Hide
// and Show again post without a page load. Opening a tip marks it as read.
class Setup extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.pull = createPull(() => "/setup/items", (doc) => this.take(doc), signal);
    this.line = heldLine(this.closest(".dc-work-body"), () => qsa("details", this).map((row) => [row, row.firstElementChild]), { signal });
    onServerEvent("setup", () => this.pull(), { signal });
    this.addEventListener("submit", (event) => this.send(event), { signal });
    this.addEventListener("toggle", (event) => this.read(event.target), { capture: true, signal });
    if (missedServerEvent("setup")) this.pull();
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  async send(event) {
    event.preventDefault();
    event.stopPropagation();
    const form = event.target;
    const button = event.submitter;
    if (button) button.disabled = true;
    this.pressed = form.closest("[data-setup-item]");
    try {
      await ensureOk(await postForm("/setup", Object.fromEntries(new FormData(form))), "That could not be saved.");
      this.pull();
    } catch (error) {
      this.pressed = null;
      notifyError(error?.message || "That could not be saved.");
      if (button) button.disabled = false;
    }
  }

  read(tip) {
    if (!tip.matches("[data-setup-tip]") || !tip.open || qs("[data-setup-tip-read]", tip)) return;
    postForm("/setup", { form: "read", id: tip.dataset.setupTip }).catch(() => {});
  }

  async take(doc) {
    const waits = this.fresh;
    this.fresh = doc;
    if (waits) return;
    await this.line.rested();
    const fresh = this.fresh;
    this.fresh = null;
    if (!this.ac) return;
    const back = this.line.hold();
    takeOver(qs("[data-setup-summary]", this), qs("[data-setup-summary]", fresh));
    const pressed = qsa("[data-setup-item]", this).filter((own) => this.takeItem(own, fresh));
    for (const own of qsa("[data-setup-tip] > summary", this)) {
      const next = qs(`[data-setup-tip="${CSS.escape(own.parentNode.dataset.setupTip)}"] > summary`, fresh);
      if (next && !own.isEqualNode(next)) takeOver(own, next);
    }
    back();
    pressed[0]?.firstElementChild.scrollIntoView({ block: "nearest" });
  }

  // takeItem keeps the focus on the row and answers whether the user pressed its
  // Hide or Show again.
  takeItem(own, doc) {
    const next = qs(`[data-setup-item="${CSS.escape(own.dataset.setupItem)}"]`, doc);
    if (!next || next.dataset.setupState === own.dataset.setupState) return false;
    const pressed = this.pressed === own;
    if (pressed) this.pressed = null;
    const active = document.activeElement;
    const held = own.contains(active) || (pressed && active === document.body);
    takeOver(own, next);
    if (held) moveFocus(own.firstElementChild);
    if (own.dataset.setupState === "done") flash(own, this.ac.signal);
    return pressed;
  }
}

customElements.define("dc-setup", Setup);
