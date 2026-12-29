import { commentGutter } from "@dc/comment-gutter";
import { lineBlocks } from "@dc/line-blocks";
import { isDark } from "@dc/theme";

// How many unchanged lines stay visible around a change when the folding is
// on. Three reads well on a phone and on a wide screen, it is not worth a
// setting.
const collapseMargin = 3;

export const collapseOption = (collapse) => (collapse ? { margin: collapseMargin } : undefined);

const MERGE = "@codemirror/merge";
let merging = null;
let misses = 0;

async function fetchMerge(tries = 2) {
  try {
    return await import(misses ? `${import.meta.resolve(MERGE)}#${misses}` : MERGE);
  } catch (err) {
    misses += 1;
    if (tries > 1) return fetchMerge(tries - 1);
    throw err;
  }
}

// Chromium never asks again for a module that failed to load, one closed
// connection to the CDN would end every diff until the page is loaded again.
// A new fragment is a new module to it.
export function loadMerge() {
  merging ??= fetchMerge().catch((err) => {
    merging = null;
    throw err;
  });
  return merging;
}

export function unifiedDiff(merge, original, collapse) {
  return merge.unifiedMergeView({
    original,
    // Nothing in the editor writes a chunk back into the buffer, the
    // revision side is there to be read.
    mergeControls: false,
    gutter: true,
    highlightChanges: true,
    collapseUnchanged: collapseOption(collapse),
  });
}

const threadCount = (n) => (n === 1 ? "1 thread" : `${n} threads`);

// inlineDiff draws doc against original as the editor's inline diff, for the
// assistant's aside. onLine hears a press on the gutter beside a line of doc,
// a line only original holds stands in a widget and takes none. The handle
// marks the lines of line comment threads the way the editor does
// (setComments), puts an element under a line (setBlocks), whose height the
// diff follows, and a fold of unchanged lines names the threads it hides.
export async function inlineDiff(original, doc, { onLine } = {}) {
  const [view, state, merge, theme] = await Promise.all([
    import("@codemirror/view"),
    import("@codemirror/state"),
    loadMerge(),
    import("@codemirror/theme-one-dark"),
  ]);
  const { BlockType, EditorView, ViewPlugin, lineNumbers } = view;
  const { Compartment, EditorState } = state;
  const scheme = new Compartment();
  const marks = new Compartment();
  const commentsExtension = commentGutter(state, view);
  const schemeTheme = () => (isDark() ? theme.oneDark : []);
  let threads = [];

  const blocks = lineBlocks(state, view);

  // The fold is @codemirror/merge's own widget, its note is a child that
  // takes no pointer, so a press on it still lands where the fold reads its
  // place to unfold.
  const paintFolds = (v) => {
    for (const fold of v.contentDOM.querySelectorAll(".cm-collapsedLines")) {
      const block = v.lineBlockAt(v.posAtDOM(fold));
      const from = v.state.doc.lineAt(block.from).number;
      const to = v.state.doc.lineAt(block.to).number;
      const hidden = threads.filter((t) => t.line >= from && t.line <= to).length;
      let note = fold.querySelector(":scope > [data-fold-threads]");
      if (!hidden) {
        note?.remove();
        continue;
      }
      if (!note) {
        note = document.createElement("span");
        note.className = "pe-none";
        note.dataset.foldThreads = "";
        fold.append(note);
      }
      note.textContent = ` · ${threadCount(hidden)}`;
    }
  };
  const foldKey = {};
  const folds = ViewPlugin.define((v) => {
    const paint = () => v.requestMeasure({ key: foldKey, read: () => null, write: () => paintFolds(v) });
    paint();
    return { update: paint };
  });

  const editor = new EditorView({
    state: EditorState.create({
      doc,
      extensions: [
        lineNumbers(),
        EditorState.readOnly.of(true),
        EditorView.editable.of(false),
        EditorView.lineWrapping,
        scheme.of(schemeTheme()),
        marks.of(commentsExtension(null)),
        blocks.extension,
        folds,
        unifiedDiff(merge, original, true),
      ],
    }),
  });
  const ac = new AbortController();
  document.addEventListener("dc:theme", () => editor.dispatch({ effects: scheme.reconfigure(schemeTheme()) }), { signal: ac.signal });
  if (onLine) {
    editor.dom.addEventListener("click", (event) => {
      if (!(event.target instanceof Element) || !event.target.closest(".cm-gutters")) return;
      const cell = event.target.closest(".cm-gutterElement")?.getBoundingClientRect();
      const y = (cell ? cell.top + cell.height / 2 : event.clientY) - editor.documentTop;
      const block = editor.elementAtHeight(y);
      if (block.type !== BlockType.Text || y < block.top || y > block.bottom) return;
      onLine(editor.state.doc.lineAt(block.from).number);
    }, { signal: ac.signal });
  }
  return {
    dom: editor.dom,
    get doc() {
      return editor.state.doc;
    },
    lineText(line) {
      const text = editor.state.doc;
      return line >= 1 && line <= text.lines ? text.line(line).text : "";
    },
    setComments(data) {
      threads = data || [];
      editor.dispatch({ effects: marks.reconfigure(commentsExtension(data)) });
    },
    setBlocks(byLine) {
      blocks.set(editor, [...byLine].map(([line, dom]) => ({ dom, line })));
    },
    destroy() {
      ac.abort();
      blocks.destroy();
      editor.destroy();
    },
  };
}
