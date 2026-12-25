import { DEFER_CONFIRM_MS } from "@dc/dialog";
import { windowSeen } from "@dc/dom";
import { ensureOk, postForm, postJSON } from "@dc/http";
import { approvalView } from "@dc/prompt-view";
import { notifyError } from "@dc/toast";

// One open approval as a card in the page, the dialog's own view of it with
// its buttons. The answer goes where the dialog's goes, and whoever answers
// first takes the question off every page. It stands in for the dialog on its
// page, so it reads the question's news the same way. The card may land under
// a finger, so Approve waits as long as the dialog's does.
class Approval extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.question = JSON.parse(this.getAttribute("question"));
    const view = approvalView(this.question);
    this.innerHTML = `<div class="${view.customClass.popup}" role="group" aria-label="Approval">${view.html}`
      + `<label class="dc-ask-check"><input type="checkbox" class="form-check-input" data-approval-remember><span>${view.inputPlaceholder}</span></label>`
      + `<div class="dc-ask-actions"><button type="button" class="${view.customClass.denyButton}" data-approval-deny>${view.denyButtonText}</button>`
      + `<button type="button" class="${view.customClass.confirmButton}" data-approval-approve disabled>${view.confirmButtonText}</button></div></div>`;
    this.approve = this.querySelector("[data-approval-approve]");
    this.deny = this.querySelector("[data-approval-deny]");
    this.approve.addEventListener("click", () => void this.answer(true), { signal });
    this.deny.addEventListener("click", () => void this.answer(false), { signal });
    document.addEventListener("visibilitychange", () => this.markSeen(), { signal });
    window.addEventListener("focus", () => this.markSeen(), { signal });
    this.markSeen();
    this.timer = setTimeout(() => { this.approve.disabled = false; }, DEFER_CONFIRM_MS);
  }

  disconnectedCallback() {
    clearTimeout(this.timer);
    this.ac?.abort();
    this.ac = null;
  }

  markSeen() {
    if (this.question.target && windowSeen()) void postForm("/notifications/read", { target: this.question.target }).catch(() => {});
  }

  async answer(approve) {
    const { key, id } = this.question;
    const remember = approve && this.querySelector("[data-approval-remember]").checked;
    this.approve.disabled = true;
    this.deny.disabled = true;
    try {
      await ensureOk(await postJSON("/git/prompt", { key, id, approve, remember }), "The answer could not be sent.");
    } catch (err) {
      notifyError(err?.message || "The answer could not be sent.");
      this.approve.disabled = false;
      this.deny.disabled = false;
    }
  }
}

customElements.define("dc-approval", Approval);
