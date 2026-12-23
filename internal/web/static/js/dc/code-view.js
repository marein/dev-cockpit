import { indentPref, loadEditorSettings } from "@dc/editor-settings";
import { languageFor } from "@dc/editor-language";
import { isDark } from "@dc/theme";

// codeView is read only until setEditable(true). text() returns the line ends the
// text came with. Without CodeMirror it falls back to a textarea.
export async function codeView(text, options) {
  const lineEnd = text.includes("\r\n") ? "\r\n" : "\n";
  let made;
  try {
    made = await codeMirror(text, options);
  } catch (err) {
    console.warn("CodeMirror unavailable, using textarea", err);
    made = plain(text, options);
  }
  return Object.assign(made, { text: () => made.lines().join(lineEnd) });
}

async function codeMirror(text, { name, onChange }) {
  const [view, state, commands, language, search, theme] = await Promise.all([
    import("@codemirror/view"),
    import("@codemirror/state"),
    import("@codemirror/commands"),
    import("@codemirror/language"),
    import("@codemirror/search"),
    import("@codemirror/theme-one-dark"),
  ]);
  const { EditorView, keymap } = view;
  const { Compartment, EditorState, Transaction } = state;
  const settings = loadEditorSettings();
  const indent = indentPref(settings.indent);
  const mode = new Compartment();
  const scheme = new Compartment();
  const highlight = new Compartment();
  const modeOf = (on) => [EditorState.readOnly.of(!on), EditorView.editable.of(on), on ? view.highlightActiveLine() : EditorView.contentAttributes.of({ tabindex: "0" })];
  const schemeTheme = () => (isDark() ? theme.oneDark : []);
  const editor = new EditorView({
    state: EditorState.create({
      doc: text,
      extensions: [
        view.lineNumbers(),
        view.highlightSpecialChars(),
        view.drawSelection(),
        view.placeholder("This file is empty."),
        commands.history(),
        search.search({ top: true }),
        language.indentOnInput(),
        language.bracketMatching(),
        language.syntaxHighlighting(language.defaultHighlightStyle, { fallback: true }),
        language.indentUnit.of(indent.style === "space" ? " ".repeat(indent.size) : "\t"),
        EditorState.tabSize.of(settings.tab_size),
        keymap.of([...commands.defaultKeymap, ...commands.historyKeymap, ...search.searchKeymap, commands.indentWithTab]),
        EditorView.lineWrapping,
        EditorView.theme({ "&": { height: "100%", fontSize: `${settings.font_size}px` }, ".cm-scroller": { overflow: "auto" } }),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) onChange?.();
        }),
        scheme.of(schemeTheme()),
        highlight.of([]),
        mode.of(modeOf(false)),
      ],
    }),
  });
  let saved = editor.state.doc;
  const ac = new AbortController();
  document.addEventListener("dc:theme", () => editor.dispatch({ effects: scheme.reconfigure(schemeTheme()) }), { signal: ac.signal });
  void languageFor(language, name, editor.state.doc.line(1).text).then((found) => {
    if (!ac.signal.aborted) editor.dispatch({ effects: highlight.reconfigure(found) });
  });
  const lineBelow = (px) => editor.state.doc.lineAt(editor.lineBlockAtHeight(editor.scrollDOM.scrollTop - editor.documentPadding.top + px).from);
  return {
    dom: editor.dom,
    scroller: editor.scrollDOM,
    lines: () => editor.state.doc.toJSON(),
    snapshot: () => editor.state.doc,
    markSaved(doc) {
      saved = doc;
    },
    isDirty: () => !editor.state.doc.eq(saved),
    // Only the difference is replaced, so caret, selection and scroll stay.
    setText(next) {
      const old = editor.state.doc.toString();
      const fresh = next.replaceAll("\r\n", "\n");
      if (old !== fresh) {
        let from = 0;
        while (from < old.length && from < fresh.length && old[from] === fresh[from]) from += 1;
        let tail = 0;
        while (tail < old.length - from && tail < fresh.length - from && old[old.length - 1 - tail] === fresh[fresh.length - 1 - tail]) tail += 1;
        editor.dispatch({ changes: { from, to: old.length - tail, insert: fresh.slice(from, fresh.length - tail) }, annotations: Transaction.addToHistory.of(false) });
      }
      saved = editor.state.doc;
    },
    setEditable(on) {
      editor.dispatch({ effects: mode.reconfigure(modeOf(on)) });
    },
    // The caret goes to the first visible line, else typing would scroll to the
    // top.
    focus() {
      const { from } = editor.scrollDOM.scrollTop > 0 ? lineBelow(editor.defaultLineHeight) : { from: 0 };
      editor.dispatch({ selection: { anchor: from } });
      editor.focus();
    },
    // A line, not pixels: the height of a line not drawn yet is an estimate.
    topLine: () => lineBelow(1).number,
    async toLine(line) {
      const { doc } = editor.state;
      if (line > 1) editor.dispatch({ effects: EditorView.scrollIntoView(doc.line(Math.min(line, doc.lines)).from, { y: "start", yMargin: 0 }) });
      await this.measure();
    },
    measure: () => new Promise((resolve) => editor.requestMeasure({ read: () => null, write: () => resolve() })),
    destroy() {
      ac.abort();
      editor.destroy();
    },
  };
}

function plain(text, { onChange }) {
  const area = document.createElement("textarea");
  area.className = "form-control font-monospace border-0 h-100";
  area.placeholder = "This file is empty.";
  area.spellcheck = false;
  area.readOnly = true;
  area.value = text;
  let saved = area.value;
  area.addEventListener("input", () => onChange?.());
  return {
    dom: area,
    scroller: area,
    lines: () => area.value.split("\n"),
    snapshot: () => area.value,
    markSaved(value) {
      saved = value;
    },
    isDirty: () => area.value !== saved,
    setText(next) {
      area.value = next;
      saved = area.value;
    },
    setEditable(on) {
      area.readOnly = !on;
    },
    focus: () => area.focus({ preventScroll: true }),
    topLine: () => area.scrollTop,
    async toLine(top) {
      area.scrollTop = top;
    },
    measure: () => Promise.resolve(),
    destroy() {},
  };
}
