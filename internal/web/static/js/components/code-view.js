import { loadEditorSettings } from "@dc/editor-settings";
import { languageFor } from "@dc/editor-filetypes";
import { isDark } from "@dc/theme";

// The <pre> stays when CodeMirror cannot load from the CDN.
class CodeView extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    void this.mount(this.ac.signal);
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.view?.destroy();
    this.view = null;
  }

  async mount(signal) {
    const plain = this.querySelector("pre");
    if (!plain) return;
    let modules;
    try {
      modules = await Promise.all([
        import("codemirror"),
        import("@codemirror/state"),
        import("@codemirror/language"),
        import("@codemirror/theme-one-dark"),
      ]);
    } catch (err) {
      console.warn("CodeMirror unavailable, showing plain text", err);
      return;
    }
    if (signal.aborted) return;
    const [{ EditorView, basicSetup }, { Compartment, EditorState }, language, { oneDark }] = modules;
    const text = plain.textContent;
    const settings = loadEditorSettings();
    const scheme = new Compartment();
    const lang = new Compartment();
    const schemeTheme = () => (isDark() ? oneDark : []);
    this.view = new EditorView({
      parent: this,
      state: EditorState.create({
        doc: text,
        extensions: [
          basicSetup,
          EditorState.readOnly.of(true),
          EditorView.editable.of(false),
          EditorState.tabSize.of(settings.tab_size),
          EditorView.theme({ "&": { fontSize: `${settings.font_size}px` } }),
          settings.line_wrap ? EditorView.lineWrapping : [],
          scheme.of(schemeTheme()),
          lang.of([]),
        ],
      }),
    });
    plain.remove();
    document.addEventListener("dc:theme", () => this.view?.dispatch({ effects: scheme.reconfigure(schemeTheme()) }), { signal });
    const langExt = await languageFor(language, this.getAttribute("filename"), text.split("\n", 1)[0]);
    if (!signal.aborted) this.view?.dispatch({ effects: lang.reconfigure(langExt) });
  }
}

customElements.define("dc-code-view", CodeView);
