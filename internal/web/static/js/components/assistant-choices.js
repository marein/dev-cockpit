import { conversationRefused, postForm, ensureOk, getText, getJSON } from "@dc/http";
import { notifyError } from "@dc/toast";
import { growTextarea, isModEnter, keepGrown } from "@dc/dom";
import { missedServerEvent, onServerEvent } from "@dc/events";
import * as store from "@dc/store";

// The composer's draft waits the same 200ms for the same reason: a word being
// typed is not a request.
const DRAFT_DEBOUNCE_MS = 200;

// The questions of one answer while the page may still answer them; the
// server renders every state, this only answers an open block. Send waits
// until every question has a pick or words, a second tap or Space takes a pick back,
// where a question takes several its checkboxes toggle on their own, and
// once the answers went out, or a message of the user stands under the
// answer, the block reloads itself and the server renders it over. What is
// picked and typed belongs to the assistant's draft, like the composer's
// words: saved when the hand rests, rendered back by the server on every
// page, and pulled again when another device saved. A block without a draft
// address is a guest's: their picks stay in this browser and go with the block.
class AssistantChoices extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.form = this.querySelector("[data-choices-form]");
    this.postUrl = this.getAttribute("post-url");
    this.draftUrl = this.getAttribute("draft-url");
    this.key = `dc-share-answers:${this.getAttribute("message-id")}`;
    if (["answered", "passed"].includes(this.dataset.choicesState)) store.remove(this.key);
    if (!this.form || !this.postUrl) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.fieldset = this.form.querySelector("fieldset");
    this.sendButton = this.querySelector("[data-choices-send]");
    this.count = this.querySelector("[data-choices-count]");
    this.sending = false;
    this.saveSeq = 0;
    this.saved = this.answers();
    this.picked = this.readPicked();
    if (!this.draftUrl) this.show(store.getJSON(this.key, []));
    this.form.addEventListener("click", (event) => this.onClick(event), { signal });
    this.form.addEventListener("input", (event) => {
      if (event.target.matches("textarea")) this.grow(event.target);
      this.sync();
      this.queueSave();
    }, { signal });
    this.form.addEventListener("keydown", (event) => this.onKeydown(event), { signal });
    this.form.addEventListener("keyup", (event) => this.onKeyup(event), { signal });
    this.form.addEventListener("submit", (event) => {
      event.preventDefault();
      void this.send();
    }, { signal });
    onServerEvent("draft", (event) => this.onDraftEvent(event.detail), { signal });
    this.form.querySelectorAll("textarea").forEach((note) => {
      this.grow(note);
      keepGrown(note, () => this.grow(note), signal);
    });
    this.watchThread();
    this.sync();
    if (missedServerEvent("draft")) void this.pull();
  }

  disconnectedCallback() {
    window.clearTimeout(this.saveTimer);
    this.ac?.abort();
    this.ac = null;
    this.observer?.disconnect();
    this.observer = null;
  }

  onClick(event) {
    const radio = event.target.closest('input[type="radio"]');
    if (!radio) return;
    if (this.picked.get(radio.name) === radio.value) {
      this.takeBack(radio);
      return;
    }
    this.picked.set(radio.name, radio.value);
    this.sync();
    this.queueSave();
  }

  takeBack(radio) {
    radio.checked = false;
    this.picked.delete(radio.name);
    this.sync();
    this.queueSave();
  }

  // Enter on an option would submit the form and send answers nobody meant to
  // send yet. Space on a picked radio clicks it in some browsers only, so both
  // halves of the key are taken and it takes the pick back in all of them.
  onKeydown(event) {
    this.spaced = null;
    if (isModEnter(event)) {
      event.preventDefault();
      void this.send();
    } else if (event.key === "Enter" && event.target.matches("input")) {
      event.preventDefault();
    } else if (event.key === " " && event.target.matches('input[type="radio"]:checked')) {
      event.preventDefault();
      this.spaced = event.target;
    }
  }

  onKeyup(event) {
    if (event.key !== " " || !this.spaced) return;
    event.preventDefault();
    if (this.spaced === event.target) this.takeBack(this.spaced);
    this.spaced = null;
  }

  readPicked() {
    return new Map([...this.form.querySelectorAll('input[type="radio"]:checked')].map((radio) => [radio.name, radio.value]));
  }

  // A note is measured at one line on its way, like the composer, so the
  // surface that follows the thread runs the grow where there is one.
  grow(note) {
    const grow = () => growTextarea(note, () => window.innerHeight);
    if (this.dispatchEvent(new CustomEvent("dc-choices-grow", { bubbles: true, cancelable: true, detail: grow }))) grow();
  }

  questions() {
    return [...this.form.querySelectorAll("[data-choices-question]")];
  }

  sync() {
    const questions = this.questions();
    const done = questions.filter((q) => q.querySelector("input:checked") || q.querySelector("textarea")?.value.trim()).length;
    if (this.sendButton) this.sendButton.disabled = this.sending || done < questions.length;
    if (this.count) this.count.textContent = `${done} of ${questions.length} answered`;
  }

  // answers reads the block in the shape the server stores, one pick per
  // question, so what the page shows and what the draft holds compare as text.
  answers() {
    return this.shape(this.picks());
  }

  shape(picks) {
    return JSON.stringify(this.questions().map((_, i) => [picks[i]?.option ?? -1, picks[i]?.options || [], picks[i]?.text || ""]));
  }

  picks() {
    return this.questions().map((q) => ({
      option: Number(q.querySelector('input[type="radio"]:checked')?.value ?? -1),
      options: [...q.querySelectorAll('input[type="checkbox"]:checked')].map((box) => Number(box.value)),
      text: q.querySelector("textarea")?.value || "",
    }));
  }

  // show paints picks in the shape the server stores them.
  show(picks) {
    this.questions().forEach((q, i) => {
      const option = String(picks[i]?.option ?? -1);
      const options = (picks[i]?.options || []).map(String);
      q.querySelectorAll("input").forEach((input) => { input.checked = input.value === option || options.includes(input.value); });
      const note = q.querySelector("textarea");
      if (note && note.value !== (picks[i]?.text || "")) {
        note.value = picks[i]?.text || "";
        this.grow(note);
      }
    });
    this.picked = this.readPicked();
    this.sync();
  }

  queueSave() {
    if (!this.draftUrl) {
      if (this.answers() === this.shape([])) store.remove(this.key);
      else store.setJSON(this.key, this.picks());
      return;
    }
    window.clearTimeout(this.saveTimer);
    this.saveTimer = window.setTimeout(() => void this.save(), DRAFT_DEBOUNCE_MS);
  }

  async save() {
    window.clearTimeout(this.saveTimer);
    const answers = this.answers();
    if (this.sending || answers === this.saved) return;
    this.saved = answers;
    const body = new URLSearchParams(new FormData(this.form));
    body.set("form", "answers-draft");
    body.set("message_id", this.getAttribute("message-id"));
    const seq = ++this.saveSeq;
    this.saving = true;
    let refused = false;
    try {
      refused = !(await postForm(this.postUrl, body)).ok;
    } catch {
      if (seq === this.saveSeq) this.saved = null;
    } finally {
      if (seq === this.saveSeq) this.saving = false;
    }
    if (seq !== this.saveSeq) return;
    // A refusal means the block is over, answered or passed somewhere else,
    // and the server renders it so.
    if (refused) {
      this.saved = null;
      void this.reload();
      return;
    }
    // Look once after the newest save: two devices that wrote at the same
    // moment both end on what the server kept.
    await this.pull();
  }

  onDraftEvent(detail) {
    const assistant = detail && typeof detail === "object" ? detail.assistant : "";
    if (assistant && assistant !== this.getAttribute("assistant-id")) return;
    void this.pull();
  }

  // pull never types over the user: a block holding what this device has not
  // saved yet keeps it, its own save looks again. Pulls run one at a time, so
  // an older answer never lands after a newer one.
  async pull() {
    if (!this.draftUrl || this.sending || this.saving) return;
    if (this.pulling) {
      this.pullAgain = true;
      return;
    }
    this.pulling = true;
    let draft = null;
    try {
      draft = await getJSON(this.draftUrl);
    } catch {
      draft = null;
    }
    this.pulling = false;
    if (this.pullAgain) {
      this.pullAgain = false;
      void this.pull();
      return;
    }
    if (!draft || !this.ac || this.sending || this.saving) return;
    const picks = (draft.answers || {})[this.getAttribute("message-id")] || [];
    const stored = this.shape(picks);
    const shown = this.answers();
    if (stored === shown) {
      this.saved = stored;
      return;
    }
    if (shown !== this.saved) return;
    this.show(picks);
    this.saved = stored;
  }

  async send() {
    if (this.sending || this.sendButton?.disabled) return;
    const body = new URLSearchParams(new FormData(this.form));
    body.set("form", "answers");
    body.set("message_id", this.getAttribute("message-id"));
    window.clearTimeout(this.saveTimer);
    this.sending = true;
    this.fieldset.disabled = true;
    this.sync();
    this.dispatchEvent(new CustomEvent("dc-choices-send", { bubbles: true }));
    try {
      await ensureOk(await postForm(this.postUrl, body), "The answers could not be sent.");
      await this.reload();
    } catch (error) {
      notifyError(conversationRefused(error, "The answers could not be sent."));
      this.sending = false;
      this.fieldset.disabled = false;
      this.sync();
      this.queueSave();
      if (error.status && error.status !== 403) void this.reload();
    }
  }

  // The block stays while the server still renders it open: a message of the
  // user the page shows before the server holds it, the one a send writes at
  // once, has not ended it yet.
  async reload() {
    const id = this.getAttribute("message-id");
    try {
      const holder = document.createElement("div");
      holder.innerHTML = await getText(this.getAttribute("fragment-url"));
      const fresh = holder.querySelector(`dc-assistant-choices[message-id="${CSS.escape(id)}"]`);
      if (!fresh || !this.isConnected || fresh.hasAttribute("post-url")) return;
      this.replaceWith(fresh);
      fresh.dispatchEvent(new CustomEvent("dc-choices-swap", { bubbles: true }));
    } catch (error) {
      void error;
    }
  }

  watchThread() {
    const bubble = this.closest("[data-assistant-message]");
    if (!bubble?.parentElement) return;
    const check = () => {
      for (let node = bubble.nextElementSibling; node; node = node.nextElementSibling) {
        if (node.getAttribute("data-role") === "user") {
          void this.reload();
          return;
        }
      }
    };
    this.observer = new MutationObserver(check);
    this.observer.observe(bubble.parentElement, { childList: true });
    check();
  }
}

customElements.define("dc-assistant-choices", AssistantChoices);
