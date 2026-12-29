import { growTextarea, keepGrown } from "@dc/dom";

// How much of the window a script may fill, the rest stays free for a finger that
// scrolls the form.
const SCRIPT_SHARE = 0.6;

// The code editor over the text field of script_field.gohtml. The field stays in
// the form and holds the text at every moment, so the form is read and refused as
// without the editor. It is out of sight but can take the focus, from its label or
// a refusal, and hands it on. The editor loads once the field shows. Until then,
// and when it cannot load, the field itself takes the text.
class ScriptField extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.field = this.previousElementSibling;
    this.host = this.querySelector("[data-script-editor]");
    const grow = () => { if (!this.code) growTextarea(this.field, () => window.innerHeight, SCRIPT_SHARE); };
    keepGrown(this.field, grow, signal);
    this.field.addEventListener("input", () => {
      if (this.code && this.code.text() !== this.field.value) this.code.setText(this.field.value);
      grow();
    }, { signal });
    this.field.addEventListener("focus", () => this.code?.resume(), { signal });
    for (const type of ["compositionstart", "compositionend"]) {
      this.field.addEventListener(type, () => { this.composing = type === "compositionstart"; }, { signal });
    }
    // The form hears of a change from the field alone.
    this.addEventListener("input", (event) => event.stopPropagation(), { signal });
    // Escape would close the dialog around the script.
    this.addEventListener("keydown", (event) => { if (event.key === "Escape") event.stopPropagation(); }, { signal });
    (window.visualViewport || window).addEventListener("resize", () => this.cap(), { signal });
    const shown = new ResizeObserver(() => {
      if (!this.field.getClientRects().length) return;
      shown.disconnect();
      void this.load();
    });
    shown.observe(this.field);
    const refused = new MutationObserver(() => this.describe());
    refused.observe(this.field, { attributeFilter: ["aria-invalid"] });
    signal.addEventListener("abort", () => {
      shown.disconnect();
      refused.disconnect();
    }, { once: true });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.code?.destroy();
    this.code = null;
    this.swap(false);
  }

  async load() {
    const { field } = this;
    const { signal } = this.ac;
    let code;
    try {
      const { codeView } = await import("@dc/code-view");
      code = await codeView(field.value, {
        fallback: false,
        placeholder: field.placeholder,
        onChange: () => this.write(),
        onCovered: (px) => { this.host.style.maxHeight = `${this.host.clientHeight - Math.ceil(px)}px`; },
        // The key of a form, it edits nothing.
        keys: [{ key: "Mod-Enter", run: () => true }],
      });
    } catch (err) {
      console.warn("CodeMirror unavailable, the text field stays", err);
      return;
    }
    // A word a phone's keyboard still composes would be lost with the focus.
    if (this.composing && !signal.aborted) {
      await new Promise((resolve) => {
        field.addEventListener("compositionend", resolve, { once: true });
        signal.addEventListener("abort", resolve, { once: true });
      });
    }
    if (signal.aborted) code.destroy();
    else this.take(code);
  }

  take(code) {
    const { field } = this;
    const { selectionStart, selectionEnd, scrollTop } = field;
    const typing = document.activeElement === field;
    code.setText(field.value);
    code.setEditable(true);
    this.cap();
    this.host.replaceChildren(code.dom);
    this.swap(true);
    this.code = code;
    this.describe();
    code.scroller.scrollTop = scrollTop;
    if (typing) code.resume(selectionStart, selectionEnd);
  }

  // A phone's keyboard takes from the screen, not from the window.
  cap() {
    const screen = window.visualViewport;
    this.host.style.maxHeight = `${Math.round((screen ? screen.height * screen.scale : window.innerHeight) * SCRIPT_SHARE)}px`;
  }

  swap(on) {
    this.hidden = !on;
    this.field.classList.toggle("visually-hidden", on);
    for (const [name, value] of [["aria-hidden", "true"], ["tabindex", "-1"]]) {
      if (on) this.field.setAttribute(name, value);
      else this.field.removeAttribute(name);
    }
  }

  write() {
    const text = this.code?.text();
    if (text === undefined || text === this.field.value) return;
    this.field.value = text;
    this.field.dispatchEvent(new Event("input", { bubbles: true }));
  }

  describe() {
    if (!this.code) return;
    const { field } = this;
    const [label] = field.labels;
    if (label) label.id ||= `${field.id}-label`;
    const names = {
      "aria-labelledby": label?.id,
      "aria-describedby": [field.getAttribute("aria-describedby"), `${field.id}-keys`].filter(Boolean).join(" "),
      "aria-invalid": field.getAttribute("aria-invalid"),
      writingsuggestions: "false",
    };
    this.code.setAttributes(Object.fromEntries(Object.entries(names).filter(([, value]) => value)));
  }
}

customElements.define("dc-script-field", ScriptField);
