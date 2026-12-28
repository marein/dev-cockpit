// The lines a pass draws have their real height only in the next pass, so the row
// comes closer with each.
const PASSES = 8;
const NEAR_PX = 1;

// rowKeeper keeps the first visible row of a view at the top edge. It holds a
// position in the text and how far its row stands below the edge. A scrollTop does
// not bring the row back: the height of a line not drawn yet is an estimate, and
// with wrapped lines often a wrong one. When the text wraps anew, through the width,
// the gutter or a color swatch, the row is put back before the next paint. A new
// wrap picks no other row, so a width changed and changed back ends at the same row.
// What comes and goes between the lines, like the deleted lines of a diff, wraps
// nothing, there CodeMirror keeps the place. The row belongs to the document, a new
// state starts without one.
export function rowKeeper({ EditorSelection }, { EditorView, ViewPlugin }) {
  const scrolls = EditorView.scrollIntoView(0).type;

  class Keeper {
    constructor(view) {
      this.view = view;
      this.row = null;
      this.width = 0;
      this.depth = 0;
      this.loose = false;
      this.placing = false;
      this.gone = false;
      this.frame = 0;
      this.resized = new ResizeObserver(() => this.hold());
      this.resized.observe(view.contentDOM);
    }

    destroy() {
      this.gone = true;
      this.resized.disconnect();
      cancelAnimationFrame(this.frame);
    }

    // A gutter grows and shrinks with the lines in view, and the text wraps anew
    // between two frames. The row is held at once, else the scroll that follows would
    // count as the reader's. An edit or a jump may move the row away, follow checks
    // that in the next frame.
    update(u) {
      if (u.geometryChanged && !this.placing) queueMicrotask(() => { if (!this.gone && this.wrap() !== this.width) this.hold(); });
      if (this.row && u.docChanged) this.row.pos = u.changes.mapPos(this.row.pos, 1);
      if (this.placing || !(u.docChanged || u.transactions.some((tr) => tr.scrollIntoView || tr.effects.some((e) => e.is(scrolls))))) return;
      this.loose = true;
      cancelAnimationFrame(this.frame);
      this.frame = requestAnimationFrame(() => this.follow());
    }

    // offsetOf is null for a position that is not drawn.
    offsetOf(pos) {
      const rect = this.view.coordsAtPos(pos, 1);
      return rect && rect.top - this.view.scrollDOM.getBoundingClientRect().top;
    }

    stands() {
      const offset = this.offsetOf(this.row.pos);
      if (offset === null) return false;
      if (Math.abs(offset - this.row.offset) < NEAR_PX) return true;
      const { scrollTop, scrollHeight, clientHeight } = this.view.scrollDOM;
      return offset > this.row.offset && scrollTop >= scrollHeight - clientHeight - 1;
    }

    wrap() {
      return this.view.contentDOM.getBoundingClientRect().width;
    }

    // depthOf is how far the row stands below the start of its line, null when one of
    // the two is not drawn.
    depthOf() {
      const start = this.offsetOf(this.view.state.doc.lineAt(this.row.pos).from);
      const offset = this.offsetOf(this.row.pos);
      return start === null || offset === null ? null : Math.round(offset - start);
    }

    // A new width moves every row but the first of the document. Nothing wraps above
    // that one, and a block that comes in above it has to show.
    moves() {
      const first = this.row.offset >= 0 && this.depth === 0 && this.row.pos <= this.view.state.doc.line(1).to;
      return !first && this.wrap() !== this.width;
    }

    // In the same width the depth changes only when the line wraps at another place. A
    // row that is not drawn any more was scrolled away.
    rewrapped() {
      if (this.moves()) return true;
      const depth = this.depthOf();
      return depth !== null && this.depth !== null && depth !== this.depth;
    }

    settled() {
      this.loose = false;
      this.width = this.wrap();
      this.depth = this.row && this.depthOf();
    }

    topRow() {
      const { view } = this;
      const left = view.contentDOM.getBoundingClientRect().left + view.scrollDOM.scrollLeft;
      const pos = view.posAtCoords({ x: left + 1, y: view.scrollDOM.getBoundingClientRect().top + 1 }, false);
      const offset = this.offsetOf(pos);
      return offset === null ? null : { pos, offset };
    }

    // CodeMirror gives up a measure that takes too many rounds and can leave the top
    // blank. An empty transaction draws it.
    drawnTopRow() {
      this.view.dispatch({});
      return this.topRow();
    }

    // follow takes the row a scroll brought to the top. When the width changed too, the
    // new wrap has already moved the text, so follow leaves the row to hold.
    follow() {
      if (!this.view.scrollDOM.clientHeight || (this.row && !this.loose && this.moves())) return;
      this.view.requestMeasure();
      if (!this.row || !this.stands()) this.row = this.topRow() || this.drawnTopRow();
      this.settled();
    }

    hold() {
      if (!this.row || this.loose || !this.rewrapped()) this.follow();
      else this.place();
    }

    // CodeMirror moves the text once more when it measures the new wrap. The measure
    // requested here runs in the first stands, before the row is placed.
    place() {
      const { scrollDOM } = this.view;
      if (!scrollDOM.clientHeight) return;
      const left = scrollDOM.scrollLeft;
      this.view.requestMeasure();
      this.placing = true;
      for (let i = 0; i < PASSES && !this.stands(); i += 1) {
        const at = EditorSelection.cursor(this.row.pos, 1);
        this.view.dispatch({ effects: EditorView.scrollIntoView(at, { y: "start", yMargin: this.row.offset }) });
      }
      this.placing = false;
      if (!this.stands()) this.row = this.topRow() || this.drawnTopRow();
      if (scrollDOM.scrollLeft !== left) scrollDOM.scrollLeft = left;
      this.settled();
    }

    put({ line, column, offset }) {
      const { doc } = this.view.state;
      const { from, length } = doc.line(Math.max(1, Math.min(line, doc.lines)));
      this.row = { pos: from + Math.max(0, Math.min(column, length)), offset };
      this.place();
    }

    saved() {
      if (!this.row || this.loose) this.follow();
      if (!this.row) return null;
      const line = this.view.state.doc.lineAt(this.row.pos);
      return { line: line.number, column: this.row.pos - line.from, offset: this.row.offset };
    }
  }

  return ViewPlugin.fromClass(Keeper, { eventObservers: { scroll() { this.follow(); } } });
}

export function savedRow(row) {
  if (!Number.isInteger(row?.line) || !Number.isInteger(row.column) || !Number.isFinite(row.offset)) return null;
  return { line: row.line, column: row.column, offset: row.offset };
}
