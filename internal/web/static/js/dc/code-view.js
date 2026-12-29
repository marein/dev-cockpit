import { indentPref, loadEditorSettings } from "@dc/editor-settings";
import { languageFor, languageKey } from "@dc/editor-language";
import { isDark } from "@dc/theme";

// codeView is read only until setEditable(true). text() returns the line ends the
// text came with. Without CodeMirror it falls back to a textarea, a caller with a
// text field of its own passes fallback: false and gets the error. Without a name
// the first line names the language.
export async function codeView(text, options) {
  const lineEnd = text.includes("\r\n") ? "\r\n" : "\n";
  let made;
  try {
    made = await codeMirror(text, options);
  } catch (err) {
    if (options.fallback === false) throw err;
    console.warn("CodeMirror unavailable, using textarea", err);
    made = plain(text, options);
  }
  return Object.assign(made, { text: () => made.lines().join(lineEnd) });
}

async function codeMirror(text, { name, onChange, onCovered, placeholder = "This file is empty.", keys = [] }) {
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
  const attributes = new Compartment();
  const modeOf = (on) => [EditorState.readOnly.of(!on), EditorView.editable.of(on), on ? view.highlightActiveLine() : EditorView.contentAttributes.of({ tabindex: "0" })];
  const schemeTheme = () => (isDark() ? theme.oneDark : []);
  // Tab indents. After Escape it leaves the editor, until another key or a click.
  let leaves = false;
  const letLeave = () => {
    leaves = true;
    return true;
  };
  const stay = () => { leaves = false; };
  const editor = new EditorView({
    state: EditorState.create({
      doc: text,
      extensions: [
        view.lineNumbers(),
        view.highlightSpecialChars(),
        view.drawSelection(),
        view.placeholder(placeholder),
        commands.history(),
        search.search({ top: true }),
        language.indentOnInput(),
        language.bracketMatching(),
        language.syntaxHighlighting(language.defaultHighlightStyle, { fallback: true }),
        language.indentUnit.of(indent.style === "space" ? " ".repeat(indent.size) : "\t"),
        EditorState.tabSize.of(settings.tab_size),
        EditorView.domEventHandlers({
          keydown: (event) => { if (!["Escape", "Tab", "Shift"].includes(event.key)) stay(); },
          mousedown: stay,
          blur: stay,
        }),
        keymap.of([
          ...keys,
          { key: "Escape", run: () => letLeave() && false },
          // The bundled toggleTabFocusMode needs a newer @codemirror/view and throws.
          { key: "Ctrl-m", mac: "Shift-Alt-m", run: letLeave },
          { key: "Tab", run: (target) => !leaves && commands.indentMore(target), shift: (target) => !leaves && commands.indentLess(target) },
          ...commands.defaultKeymap,
          ...commands.historyKeymap,
          ...search.searchKeymap,
        ]),
        EditorView.lineWrapping,
        EditorView.theme({ "&": { height: "100%", fontSize: `${settings.font_size}px` }, ".cm-scroller": { overflow: "auto" } }),
        EditorView.updateListener.of((update) => {
          if (!update.docChanged) return;
          onChange?.();
          followLanguage();
          void showCaret();
        }),
        scheme.of(schemeTheme()),
        highlight.of([]),
        attributes.of([]),
        mode.of(modeOf(false)),
      ],
    }),
  });
  let saved = editor.state.doc;
  const ac = new AbortController();
  document.addEventListener("dc:theme", () => editor.dispatch({ effects: scheme.reconfigure(schemeTheme()) }), { signal: ac.signal });
  let key = "";
  function followLanguage() {
    const first = editor.state.doc.line(1).text;
    const next = languageKey(name, first);
    if (next === key) return;
    key = next;
    void languageFor(language, name, first).then((found) => {
      if (!ac.signal.aborted && key === next) editor.dispatch({ effects: highlight.reconfigure(found) });
    });
  }
  followLanguage();
  const measure = () => new Promise((resolve) => editor.requestMeasure({ read: () => null, write: () => resolve() }));
  // CodeMirror scrolls the caret into its scrollers, but a phone's keyboard lies
  // over them. The browser moves it out of there for a text field alone.
  async function showCaret() {
    const screen = window.visualViewport;
    if (!screen || screen.height >= window.innerHeight - 1 || !editor.hasFocus) return;
    await measure();
    if (ac.signal.aborted) return;
    editor.dom.querySelector(".cm-cursor-primary")?.scrollIntoView({ block: "nearest" });
    const hidden = () => (editor.coordsAtPos(editor.state.selection.main.head)?.bottom || 0) + editor.defaultLineHeight / 2 - screen.offsetTop - screen.height;
    const uncover = () => {
      for (let node = editor.scrollDOM; node && hidden() > 0; node = node.parentElement) node.scrollTop += hidden();
    };
    uncover();
    // A page too short to scroll leaves the caret under the keyboard.
    if (hidden() <= 0 || !onCovered) return;
    onCovered(hidden());
    uncover();
  }
  window.visualViewport?.addEventListener("resize", () => void showCaret(), { signal: ac.signal });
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
    // The caret stays where it is, or takes the given range.
    resume(from, to) {
      if (from !== undefined) editor.dispatch({ selection: { anchor: from, head: to }, scrollIntoView: true });
      editor.focus();
    },
    setAttributes(names) {
      editor.dispatch({ effects: attributes.reconfigure(EditorView.contentAttributes.of(names)) });
    },
    // A line, not pixels: the height of a line not drawn yet is an estimate.
    topLine: () => lineBelow(1).number,
    async toLine(line) {
      const { doc } = editor.state;
      if (line > 1) editor.dispatch({ effects: EditorView.scrollIntoView(doc.line(Math.min(line, doc.lines)).from, { y: "start", yMargin: 0 }) });
      await measure();
    },
    measure,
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
