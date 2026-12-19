import { fire } from "@dc/dialog";
import { copyText } from "@dc/dom";
import { postForm } from "@dc/http";
import { formView, invalid, promptView } from "@dc/prompt-view";
import { errorText, notifyError, notifySuccess } from "@dc/toast";

const PAGE = "/settings/browser";
const STAMP = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

// The server keeps only a token's hash, so the token stands in this dialog
// alone: a click beside it does not close it, Copy leaves it open, and the
// list behind it is loaded again once it closes.
class BrowserExtensionTokens extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.querySelector("[data-browser-extension-token-new]")?.addEventListener("click", () => void this.make(false), { signal: this.ac.signal });
    this.querySelector("[data-browser-extension-control-token-new]")?.addEventListener("click", () => void this.make(true), { signal: this.ac.signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  async make(control) {
    if (this.asking) return;
    this.asking = true;
    try {
      const made = await this.askName(control);
      if (made) await this.show(made);
    } finally {
      this.asking = false;
    }
  }

  async askName(control) {
    const days = Number(this.getAttribute("control-days")) || 30;
    const view = promptView({
      title: control ? "New control token" : "New token",
      text: control ? "One per browser, named after it. While Control is on there, assistants open pages, read them, click and type in them without asking you." : "One token per browser, named after it.",
      icon: control ? "hand-click" : "key",
      placeholder: "Firefox on the laptop",
      confirmText: "Make token",
      after: control ? [{
        as: "field", control: "select", id: "dc-control-token-days", label: "Holds for", value: "7",
        options: [...new Set([1, 7, days])].map((n) => ({ value: String(n), text: n === 1 ? "1 day" : `${n} days` })),
      }] : undefined,
    });
    const result = await fire({
      ...view,
      inputAttributes: {
        ...view.inputAttributes,
        maxlength: this.getAttribute("name-max"),
        autocomplete: "off",
        autocorrect: "off",
        spellcheck: "false",
        enterkeyhint: "done",
      },
      showLoaderOnConfirm: true,
      allowOutsideClick: () => !window.Swal.isLoading(),
      preConfirm: async (name) => {
        const form = control ? { form: "new-control-token", name, days: document.getElementById("dc-control-token-days")?.value || "" } : { form: "new-token", name };
        try {
          const response = await postForm(PAGE, form);
          if (response.ok) return await response.json();
          window.Swal.showValidationMessage(invalid(await errorText(response, "The token could not be made.")));
        } catch {
          window.Swal.showValidationMessage(invalid("The cockpit could not be reached."));
        }
        return false;
      },
    });
    return result.isConfirmed ? result.value : null;
  }

  async show({ name, token, expires }) {
    const end = expires ? new Date(expires) : null;
    const view = formView({
      title: name,
      text: end ? `Paste it into the extension's setup under Control token. It expires ${STAMP.format(end)}.` : "Paste it into the extension's setup under Token.",
      details: [
        { as: "code", label: "Token", value: token },
        { as: "note", value: "Shown only now, the cockpit keeps only its hash." },
      ],
      icon: "key",
      confirmText: "Done",
    });
    await fire({
      ...view,
      showCancelButton: false,
      showDenyButton: true,
      denyButtonText: "Copy",
      focusDeny: true,
      allowOutsideClick: false,
      customClass: { ...view.customClass, denyButton: "btn" },
      preDeny: async () => {
        if (await copyText(token)) notifySuccess("Copied.");
        else notifyError("The clipboard is not available.");
        return false;
      },
    });
    Promise.resolve(window.app.navigate(`${PAGE}#settings-browser-tokens`)).catch(() => {});
  }
}

customElements.define("dc-browser-extension-tokens", BrowserExtensionTokens);
