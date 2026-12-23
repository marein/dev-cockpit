import { conversationRefused, postForm, ensureOk } from "@dc/http";
import { notifyError, showToast } from "@dc/toast";

const KINDS = {
  chat: { model: "model", effort: "effort", frameModel: "chat", frameEffort: "chatEffort" },
  check: { model: "check_model", effort: "check_effort", frameModel: "check", frameEffort: "checkEffort" },
  trigger: { model: "trigger_model", effort: "trigger_effort", frameModel: "trigger", frameEffort: "triggerEffort" },
};

class AssistantPicks extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.at = "";
    this.held = new Map();
    this.saved = this.values();
    const save = this.querySelector("[data-assistant-model-save]");
    if (save) {
      save.hidden = true;
      save.form?.addEventListener("submit", (event) => {
        event.preventDefault();
        void this.save();
      }, { signal });
    }
    this.addEventListener("dc-model-change", () => void this.save(), { signal });
    this.addEventListener("change", (event) => {
      if (event.target.matches?.("[data-effort-select]")) void this.save();
    }, { signal });
    this.addEventListener("focusout", (event) => {
      for (const [control, value] of this.held) {
        if (!control.contains(event.target) || control.contains(event.relatedTarget)) continue;
        this.held.delete(control);
        this.put(control, value);
        const kind = control.getAttribute("data-assistant-model-pick");
        if (kind) this.control(kind, "effort")?.closest("dc-effort-pick")?.follow?.(value);
      }
    }, { signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  control(kind, part) {
    const attribute = part === "model" ? "data-assistant-model-pick" : "data-assistant-effort-pick";
    return this.querySelector(`[${attribute}="${kind}"]`);
  }

  read(control) {
    if (!control) return "";
    if (typeof control.value === "string") return control.value;
    return control.querySelector("[data-model-select]")?.value ?? "";
  }

  put(control, value) {
    if (typeof control.set === "function") {
      control.set(value);
      return;
    }
    const select = control.matches("select") ? control : control.querySelector("select");
    if (!select) return;
    if (![...select.options].some((option) => option.value === value)) {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = value;
      select.append(option);
    }
    select.value = value;
  }

  values() {
    const out = {};
    for (const kind of Object.keys(KINDS)) {
      out[kind] = { model: this.read(this.control(kind, "model")), effort: this.read(this.control(kind, "effort")) };
    }
    return out;
  }

  // moved are the fields of the picks that differ from the saved ones. Only
  // those are posted, somebody else may have changed the others meanwhile.
  moved(values) {
    const fields = {};
    for (const [kind, names] of Object.entries(KINDS)) {
      for (const part of ["model", "effort"]) {
        if (this.control(kind, part) && values[kind][part] !== this.saved[kind][part]) fields[names[part]] = values[kind][part];
      }
    }
    return fields;
  }

  // show puts the saved picks into the selects. A select somebody is in keeps
  // its value until they leave it, unless own says the picks are theirs.
  show(own) {
    if (own) this.held.clear();
    for (const kind of Object.keys(KINDS)) {
      for (const part of ["model", "effort"]) {
        const control = this.control(kind, part);
        if (!control) continue;
        if (!own && control.contains(document.activeElement)) this.held.set(control, this.saved[kind][part]);
        else this.put(control, this.saved[kind][part]);
      }
      this.control(kind, "effort")?.closest("dc-effort-pick")?.follow?.(this.saved[kind].model);
    }
  }

  apply(models, own) {
    if (!models || models.assistant !== this.getAttribute("assistant-id")) return;
    const at = models.updatedAt || "";
    if (at && this.at && Date.parse(at) < Date.parse(this.at)) return;
    this.at = at;
    const next = {};
    for (const [kind, names] of Object.entries(KINDS)) {
      next[kind] = { model: models[names.frameModel] || "", effort: models[names.frameEffort] || "" };
    }
    this.saved = next;
    const launched = models.launcher === "ollama";
    for (const icon of this.querySelectorAll("[data-assistant-ring-icon]")) icon.toggleAttribute("hidden", launched);
    for (const icon of this.querySelectorAll("[data-assistant-ring-launcher]")) icon.toggleAttribute("hidden", !launched);
    const warning = this.querySelector("[data-ollama-warning]");
    if (warning) {
      warning.textContent = models.warning || "";
      warning.hidden = !models.warning;
    }
    this.show(own);
  }

  async save() {
    if (this.saving) return;
    const fields = this.moved(this.values());
    if (!Object.keys(fields).length) return;
    this.saving = true;
    this.held.clear();
    try {
      const response = await postForm(this.getAttribute("post-url"), { form: "model", ...fields });
      await ensureOk(response, "The models could not be saved.");
      const data = await response.json().catch(() => ({}));
      this.apply(data.models, true);
      showToast({ icon: "success", title: data.message || "Models saved." });
    } catch (error) {
      // A pick the coder refuses stays, the next pick may complete it. A page
      // that may no longer change the picks goes back to the ones it showed
      // before.
      if (error.status === 403 || error.status === 404) this.show(true);
      notifyError(conversationRefused(error, "The models could not be saved."));
    } finally {
      this.saving = false;
    }
  }
}

customElements.define("dc-assistant-picks", AssistantPicks);
