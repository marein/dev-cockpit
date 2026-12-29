import { matchesTokens } from "@dc/filter";
import { buildIndex as buildTree, dirOf, emptyIndex, recountPicks as recountTree, rowSpecs } from "@dc/editor-change-tree";
import { fileRow, groupRow, moreRow } from "@dc/editor-change-rows";
import { LAYOUT_SAVE_MS } from "@dc/editor-saved";
import * as store from "@dc/store";

// How many changes the commit view builds rows for in one go; the folder rows
// over them ride along uncounted. A working copy with a few hundred changes is
// one screen of scrolling and arrives whole; beyond that a button asks for the
// next batch, because a list of thousands of rows costs more to build and lay
// out than anybody spends reading it. The cap is about the rows alone: the
// counts, the all box and the commit itself always speak for every change.
const COMMIT_ROWS_STEP = 500;
const MAX_SAVED_FOLDS = 200;
// The rows stand in blocks of this many. Chromium styles every row under an
// element again once a child is inserted or removed anywhere but at its end,
// Tabler's universal sibling rules ask for it, so a row that comes or goes
// costs its block and not thousands of rows.
const BLOCK_ROWS = 200;

// What every folder row needs is counted once per list into the index, see
// @dc/editor-change-tree, and the rendered rows are held by key. Only
// the first `shown` changes have rows, their folder rows ride along; the
// rest waits behind a button whose numbers count changes, and the picks,
// the summary and the commit always speak for the whole list. A list of its
// own rows brings fileRow (@dc/editor-change-rows has the editor's), keepOrder
// keeps the flat view in the order the list came in instead of by path, nouns
// name an entry and entries where it is no change, and onRender hears every time
// rows were built.
export function changeList({ listEl, filterEl, countEl, clearBtn, picks, kindOf, canOpen, open, active, onPick, onFilter, empty, stateKey, grouped, status, signal, fileRow: ownFileRow, keepOrder, nouns, onRender }) {
  let changes = [];
  let changesSig = null;
  let sorted = [];
  let query = "";
  let index = emptyIndex();
  let pendingScroll = null;
  let lastScroll = 0;
  let restored = false;
  let stateTimer = 0;
  // How many of the shown changes may carry rows right now; it grows with
  // the button and the walk and survives a re-render, so a refresh never
  // folds a list somebody grew back to its first batch.
  let shown = COMMIT_ROWS_STEP;
  // Which row the keyboard stands on, by key so it survives a rebuild, and
  // the rendered order the arrows walk, every row of it and not only the
  // built ones: walking into the batch behind the button builds it. The
  // walk covers every row, folders and files alike, so the key is typed:
  // "f:" plus the path for a file row, "g:" plus the directory for a
  // folder row.
  let activeKey = "";
  let order = [];
  const orderIndex = new Map();
  let activeRowEl = null;
  let scrollRaf = 0;
  let specList = [];
  let built = 0;
  let builtFiles = 0;
  let moreEl = null;
  const rowEls = new Map();
  const rowKeys = new WeakMap();
  const rowSigs = new WeakMap();
  let entrySigs = new WeakMap();
  const blocks = new WeakSet();
  const inputs = new Map();
  const picked = new Set();
  // The folded folders, by the directory their row is keyed with. A filter
  // opens every folder that holds a match, so each hit stands in view: while
  // one stands the folds are its own, empty again with every changed query,
  // and clearing it brings back the ones made without it.
  const folded = new Set();
  let filterFolds = new Set();
  const folds = () => (query === "" ? folded : filterFolds);
  let specFiles = 0;
  listEl.tabIndex = 0;

  // matches is the filter, the shared token match every list in this app
  // narrows with, over the path a row stands for.
  function matches(entry) {
    return query === "" || matchesTokens(entry.path, query) || (!!entry.from && matchesTokens(entry.from, query));
  }

  const selectable = (entry) => picks && kindOf(entry) !== "conflict";

  // setChanges takes a fresh list. The sort is the expensive half and
  // belongs to the list, not to a keystroke, so it is done here and the
  // filter only rebuilds the tree over it.
  function setChanges(list) {
    const sigs = list.map((entry) => JSON.stringify(entry));
    const sig = sigs.join("\n");
    if (sig === changesSig) return false;
    changesSig = sig;
    changes = list;
    entrySigs = new WeakMap(list.map((entry, i) => [entry, sigs[i]]));
    sorted = [...list].sort((a, b) => a.path.localeCompare(b.path));
    buildIndex();
    return true;
  }

  function buildIndex() {
    index = buildTree(sorted, { matches, selectable, picked });
    if (keepOrder) {
      const shownSet = new Set(index.shown);
      index.flat = changes.filter((entry) => shownSet.has(entry));
    }
  }

  function recountPicks() {
    recountTree(index, sorted, { selectable, picked });
  }

  function selectedPaths() {
    const paths = [];
    for (const entry of changes) {
      if (selectable(entry) && picked.has(entry.path)) paths.push(entry.path);
    }
    return paths;
  }

  // prunePicks drops picks the list no longer holds.
  function prunePicks() {
    for (const path of picked) {
      if (!index.byPath.has(path)) picked.delete(path);
    }
  }

  // setPick is the one place a single row's pick moves, and it moves every
  // number that counts it: the folders above the row, which is what their
  // checkboxes read, and the whole list's, which is what the commit button
  // and the summary's "picked in all" read. A pick that changed one of the
  // two and not the other is a commit button that stands disabled over
  // work somebody picked.
  function setPick(entry, on) {
    if (on === picked.has(entry.path)) return;
    if (on) picked.add(entry.path);
    else picked.delete(entry.path);
    const delta = on ? 1 : -1;
    index.pickedAll += delta;
    for (let n = index.nodes.get(dirOf(entry)); n; n = n.parent) n.picked += delta;
  }

  // pickFile moves one file's pick from its checkbox: the mark goes there,
  // and every folder above carries this file in its subtree, so each of their
  // rows may have to move to or from the mixed state.
  function pickFile(entry, on) {
    activeKey = `f:${entry.path}`;
    mark();
    setPick(entry, on);
    for (let n = index.nodes.get(dirOf(entry)); n; n = n.parent) paintGroupRow(n);
    onPick();
  }

  // pickGroup picks or drops everything below a folder from its checkbox.
  function pickGroup(node, on) {
    activeKey = `g:${node.dir}`;
    mark();
    const before = node.picked;
    const stack = [node];
    while (stack.length > 0) {
      const n = stack.pop();
      for (const entry of n.files) {
        if (!selectable(entry)) continue;
        if (on) picked.add(entry.path);
        else picked.delete(entry.path);
        const input = inputs.get(`f:${entry.path}`);
        if (input && !input.disabled) input.checked = on;
      }
      n.picked = on ? n.selectable : 0;
      paintGroupRow(n);
      for (const child of n.dirs.values()) stack.push(child);
    }
    // The whole list's number moves with the subtree, see setPick.
    index.pickedAll += node.picked - before;
    // A subtree toggle moves rows in both directions, the groups inside
    // it and the ones this folder sits in.
    for (let n = node.parent; n; n = n.parent) {
      n.picked += node.picked - before;
      paintGroupRow(n);
    }
    onPick();
  }

  // A row refresh kept over new changes holds the entry and the folder it was
  // built for, its moves act on what the list holds now.
  const current = (entry) => index.byPath.get(entry.path) || entry;
  const rowCtx = {
    picks,
    kindOf,
    canOpen,
    picked: (entry) => picked.has(entry.path),
    pick: (entry, on) => pickFile(current(entry), on),
    pickGroup: (node, on) => pickGroup(index.nodes.get(node.dir) || node, on),
    fold: (dir) => toggleFold(dir),
    open: (entry) => {
      activeKey = `f:${entry.path}`;
      mark();
      void open(current(entry));
    },
  };

  // paintGroupRow reads a folder's counted pick state back onto its row, so
  // a single file's checkbox never costs a rebuild of the list. A folder
  // that has no row right now, because it is merged into a chain or waits
  // behind the button, is counted all the same and simply has nothing to
  // paint.
  function paintGroupRow(node) {
    if (!node) return;
    const input = inputs.get(`g:${node.dir}`);
    if (!input) return;
    input.disabled = node.selectable === 0;
    input.checked = node.selectable > 0 && node.picked === node.selectable;
    input.indeterminate = node.picked > 0 && node.picked < node.selectable;
  }

  // toggleFold folds a folder's subtree away or brings it back. The row
  // keeps the mark, and the rebuild keeps the scroll and the focus.
  function toggleFold(dir) {
    const set = folds();
    if (!set.delete(dir)) set.add(dir);
    activeKey = `g:${dir}`;
    refresh();
    if (set === folded) scheduleState();
  }

  const keyOf = (spec) => (spec.entry ? `f:${spec.entry.path}` : `g:${spec.node.dir}`);
  const sigOf = (spec) => (spec.entry
    ? `${entrySigs.get(spec.entry)}\n${spec.depth}\n${picks && picked.has(spec.entry.path)}`
    : `${spec.label}\n${spec.depth}\n${spec.folded}\n${spec.node.count}`);

  function buildRow(spec) {
    const row = spec.entry ? (ownFileRow || fileRow)(spec.entry, spec, rowCtx) : groupRow(spec.node, spec, rowCtx);
    rowSigs.set(row, sigOf(spec));
    return standRow(keyOf(spec), row, spec);
  }

  function standRow(key, row, spec) {
    rowEls.set(key, row);
    rowKeys.set(row, key);
    const input = picks ? row.querySelector(":scope > input[type=checkbox]") : null;
    if (input) inputs.set(key, input);
    if (!spec.entry) paintGroupRow(spec.node);
    return row;
  }

  function moreEnd(rest) {
    return moreRow(rest, { step: COMMIT_ROWS_STEP, filtered: query !== "", nouns, picks, more: () => extend(), signal });
  }

  // paint builds the rows the list shows. With keep a row built for the same
  // spec stays where it stands, so new changes or a fold cost the rows they
  // touch: moving or building again thousands of rows froze the page for
  // seconds, and a kept row keeps its focus and what a caller put in it.
  function paint(keep) {
    const was = keep ? new Map(rowEls) : null;
    const scrollTop = keep ? 0 : listEl.scrollTop;
    rowEls.clear();
    inputs.clear();
    if (index.shown.length === 0) {
      order = [];
      orderIndex.clear();
      specList = [];
      specFiles = 0;
      built = 0;
      builtFiles = 0;
      moreEl = null;
      listEl.replaceChildren(empty(query));
      return;
    }
    const list = rowSpecs(index, grouped(), folds());
    specList = list;
    specFiles = 0;
    order = [];
    orderIndex.clear();
    for (let i = 0; i < list.length; i += 1) {
      if (list[i].entry) specFiles += 1;
      const key = keyOf(list[i]);
      orderIndex.set(key, i);
      order.push(key);
    }
    const quota = Math.max(shown, COMMIT_ROWS_STEP);
    const rows = [];
    let kept = 0;
    built = 0;
    builtFiles = 0;
    while (built < list.length && builtFiles < quota) {
      const spec = list[built];
      if (spec.entry) builtFiles += 1;
      const key = keyOf(spec);
      const row = was?.get(key);
      if (row && rowSigs.get(row) === sigOf(spec)) {
        rows.push(standRow(key, row, spec));
        kept += 1;
      } else {
        rows.push(buildRow(spec));
      }
      built += 1;
    }
    moreEl = built < list.length ? moreEnd(specFiles - builtFiles) : null;
    const listHadFocus = listEl.contains(document.activeElement);
    if (kept) place(rows);
    else listEl.replaceChildren(...blocksOf(rows));
    if (moreEl) listEl.append(moreEl);
    if (pendingScroll != null && listEl.clientHeight > 0) {
      listEl.scrollTop = pendingScroll;
      pendingScroll = null;
    } else if (!keep) {
      listEl.scrollTop = scrollTop;
    }
    mark(false);
    if (listHadFocus && (!keep || !listEl.contains(document.activeElement)) && !focusRow()) filterEl.focus();
    onRender?.();
  }

  function newBlock(rows) {
    const block = document.createElement("div");
    block.dataset.editorCommitBlock = "";
    blocks.add(block);
    block.append(...rows);
    return block;
  }

  function blocksOf(rows) {
    const made = [];
    for (let i = 0; i < rows.length; i += BLOCK_ROWS) made.push(newBlock(rows.slice(i, i + BLOCK_ROWS)));
    return made;
  }

  // place puts rows into the list in their order and moves none that stands
  // in it already. A row goes into the block of the row standing before it,
  // rows past the last block into new ones at the end, and a block that runs
  // empty stays: taking it out of the middle costs every row.
  function place(rows) {
    const wanted = new Set(rows);
    const homes = [];
    for (const child of [...listEl.children]) {
      if (!blocks.has(child)) {
        child.remove();
        continue;
      }
      homes.push(child);
      for (const row of [...child.children]) if (!wanted.has(row)) row.remove();
    }
    const at = new Map(homes.map((block, i) => [block, i]));
    const plan = homes.map(() => []);
    let into = 0;
    for (const row of rows) {
      const home = at.get(row.parentElement);
      if (home !== undefined && home > into) into = home;
      if (!homes.length || (home === undefined && into === homes.length - 1 && plan[into].length >= BLOCK_ROWS)) {
        homes.push(newBlock([]));
        plan.push([]);
        into = homes.length - 1;
      }
      plan[into].push(row);
    }
    homes.forEach((block, i) => {
      let next = block.firstElementChild;
      for (const row of plan[i]) {
        if (row === next) next = next.nextElementSibling;
        else block.insertBefore(row, next);
      }
      if (!block.isConnected) listEl.append(block);
    });
  }

  const render = () => paint(false);
  const refresh = () => paint(true);

  // extend builds the next batch behind the rows that already stand,
  // appended and never rebuilt: a full rebuild grows with everything built
  // so far, so a walk that crossed its tenth batch edge would pay for ten
  // thousand rows to gain one, and that once per edge. A batch is
  // COMMIT_ROWS_STEP more changes, the folder rows over them ride along
  // uncounted, and minSpec forces the walk to cover a row the arrows are
  // about to stand on. It answers whether rows still wait behind it.
  function extend(minSpec = -1) {
    const list = specList;
    if (built >= list.length) return false;
    if (moreEl) {
      moreEl.remove();
      moreEl = null;
    }
    const goal = builtFiles + COMMIT_ROWS_STEP;
    const batch = [];
    while (built < list.length && (builtFiles < goal || built <= minSpec)) {
      const spec = list[built];
      if (spec.entry) builtFiles += 1;
      batch.push(buildRow(spec));
      built += 1;
    }
    // The whole batch counts, so a list grown to its end has room for the
    // next changes.
    shown = Math.max(shown, builtFiles, goal);
    const tail = blocksOf(batch);
    if (built < list.length) {
      moreEl = moreEnd(specFiles - builtFiles);
      tail.push(moreEl);
    }
    listEl.append(...tail);
    onRender?.();
    return built < list.length;
  }

  // ---- the filter and the keyboard walk over its hits ----------------------

  // The filter stands over every list, short or long, and the keyboard owns
  // the rows from there with the real focus: the arrows reach every row,
  // folder rows and file rows alike, in the order they stand on the screen.
  // Nothing here changes what a commit takes: the filter narrows what is
  // shown and what the boxes over it act on, the picks themselves stand.

  function activeIndex() {
    if (!activeKey) return -1;
    const at = orderIndex.get(activeKey);
    return at === undefined ? -1 : at;
  }

  function activeRow() {
    return activeKey ? rowEls.get(activeKey) || null : null;
  }

  function activeInput() {
    return activeKey ? inputs.get(activeKey) || null : null;
  }

  // The mark has to survive a held arrow key, thirty presses a second over
  // a list of thousands of rows, so nothing here may cost what the list is
  // long: the old row is remembered instead of swept for, the index is a
  // map lookup, and the scroll runs once per frame in a rAF rather than
  // once per press, because reading geometry after every press is a forced
  // layout of the whole list and was the freeze itself. The mark moves at
  // once; only following it with the scroller waits for the next frame. A
  // rebuild only puts the mark back, the rows stand where they stood.
  function mark(follow = true) {
    if (activeRowEl) activeRowEl.classList.remove("active");
    activeRowEl = null;
    const row = activeRow();
    if (!row) return;
    row.classList.add("active");
    activeRowEl = row;
    if (!follow || scrollRaf) return;
    scrollRaf = requestAnimationFrame(() => {
      scrollRaf = 0;
      const marked = activeRowEl;
      if (!marked || !marked.isConnected) return;
      if (listEl.scrollHeight <= listEl.clientHeight) {
        marked.scrollIntoView({ block: "nearest" });
        return;
      }
      const box = listEl.getBoundingClientRect();
      const rect = marked.getBoundingClientRect();
      if (rect.top < box.top) listEl.scrollTop -= box.top - rect.top;
      else if (rect.bottom > box.bottom) listEl.scrollTop += rect.bottom - box.bottom;
    });
  }

  // focusRow puts the real focus on the marked row, which is what makes the
  // keys what they look like: the focused element is the one they act on.
  // It reports whether there was a row to focus.
  function focusRow() {
    const row = activeRow();
    if (!row) return false;
    row.focus({ preventScroll: true });
    return true;
  }

  // enter is the field's arrow down: into the list at the mark, or at the
  // first row when nothing is marked yet.
  function enter() {
    if (activeKey && focusRow()) return;
    activeKey = "";
    move(1);
  }

  function move(step) {
    if (order.length === 0) return;
    const at = activeIndex();
    // The walk stands still at the bottom instead of wrapping: on a list of
    // thirty thousand changes the wrap from the first row to the last would
    // have to build every row in between in one keystroke, and a held key
    // froze the page for two seconds exactly that way. Up past the first
    // row steps back out into the field, the way it walked in.
    const next = at < 0 ? 0 : at + step;
    if (next < 0) {
      filterEl.focus();
      return;
    }
    if (next >= order.length) return;
    activeKey = order[next];
    // Walking into the batch that was not built appends it, so the arrows
    // never run into a wall the button would have to be clicked for, and
    // the rows that already stand are not built a second time. The order
    // carries one key per spec, so the walk's index is the spec's.
    if (next >= built) extend(next);
    mark();
    focusRow();
  }

  // Enter opens the marked file. On a folder row in the list it folds or
  // unfolds the folder like a click on the row, from the field it does
  // nothing there.
  async function openActive() {
    const fromList = listEl.contains(document.activeElement);
    // Enter in the field with nothing marked yet takes the first hit: type,
    // Enter, and the top match stands.
    if (!activeKey) {
      const at = specList.findIndex((spec) => spec.entry);
      if (at < 0) return;
      activeKey = order[at];
      mark();
    }
    if (activeKey.startsWith("g:")) {
      if (fromList) toggleFold(activeKey.slice(2));
      return;
    }
    const entry = index.byPath.get(activeKey.slice(2));
    if (!entry) return;
    if (!canOpen(entry)) {
      status(`"${entry.path}" has nothing to compare.`);
      return;
    }
    await open(entry);
    if (!active()) return;
    if (fromList) focusRow();
    else filterEl.focus();
  }

  // The arrows sideways are a tree's: right opens a folded folder, left folds
  // an open one and otherwise steps out to the folder row the marked row
  // stands under.
  function foldActive(open) {
    if (!activeKey) return;
    let node;
    if (activeKey.startsWith("g:")) {
      const dir = activeKey.slice(2);
      if (folds().has(dir) === open) {
        toggleFold(dir);
        return;
      }
      node = index.nodes.get(dir)?.parent;
    } else {
      const entry = index.byPath.get(activeKey.slice(2));
      node = entry && index.nodes.get(dirOf(entry));
    }
    if (open) return;
    for (let n = node; n && n.dir; n = n.parent) {
      if (!orderIndex.has(`g:${n.dir}`)) continue;
      activeKey = `g:${n.dir}`;
      mark();
      focusRow();
      return;
    }
  }

  // Space is a click on the marked row's checkbox, nothing else: a file row
  // toggles its pick, a folder row its whole subtree, exactly what the
  // mouse gets there, the half checked state included, and like every
  // checkbox it stays where it is: stepping on is the arrows' business.
  function pickActive() {
    const input = activeInput();
    if (input && !input.disabled) input.click();
  }

  function setQuery(next) {
    if (next === query) return;
    query = next;
    filterFolds = new Set();
    buildIndex();
    // A changed filter is a changed list, so the walk starts at its top
    // again instead of keeping a mark somewhere in a list nobody is looking
    // at.
    activeKey = "";
    shown = COMMIT_ROWS_STEP;
    render();
    onFilter();
    scheduleState();
  }

  function persistState() {
    if (!stateKey) return;
    store.setJSON(stateKey, { filter: query, scroll: lastScroll, folded: [...folded].slice(-MAX_SAVED_FOLDS) });
  }

  function scheduleState() {
    if (!stateKey) return;
    clearTimeout(stateTimer);
    stateTimer = setTimeout(() => {
      stateTimer = 0;
      persistState();
    }, LAYOUT_SAVE_MS);
  }

  // restore puts a kept state back before the list renders: the filter,
  // the folders folded without one, the list's own scroll and how many
  // changes have rows. restoreState reads it from stateKey, a caller that
  // keeps it elsewhere hands it over and reads it back with snapshot.
  function restore(saved) {
    const filter = saved && typeof saved.filter === "string" ? saved.filter.trim() : "";
    if (filter) {
      filterEl.value = filter;
      query = filter;
      buildIndex();
    }
    if (Array.isArray(saved?.folded)) {
      for (const dir of saved.folded) if (typeof dir === "string" && dir) folded.add(dir);
    }
    lastScroll = Math.max(0, Math.round(Number(saved && saved.scroll) || 0));
    if (lastScroll > 0) pendingScroll = lastScroll;
    shown = Math.max(shown, Math.round(Number(saved && saved.shown) || 0));
  }

  function restoreState() {
    if (!stateKey) return;
    if (!restored) {
      restored = true;
      const saved = store.getJSON(stateKey, null);
      restore(saved && { filter: saved.filter, folded: saved.folded, scroll: saved.scroll });
    }
    persistState();
  }

  function forgetState() {
    if (!stateKey) return;
    if (filterEl.value !== "" || query !== "") clear();
    folded.clear();
    clearTimeout(stateTimer);
    stateTimer = 0;
    lastScroll = 0;
    pendingScroll = null;
    store.remove(stateKey);
  }

  listEl.addEventListener("scroll", () => {
    if (listEl.clientHeight === 0) return;
    lastScroll = Math.round(listEl.scrollTop);
    scheduleState();
  }, { signal, passive: true });
  signal.addEventListener("abort", () => {
    if (!stateTimer) return;
    clearTimeout(stateTimer);
    stateTimer = 0;
    persistState();
  });

  function clear() {
    filterEl.value = "";
    setQuery("");
  }

  function syncFilter() {
    // The count and the clear button keep their place and only appear,
    // because they float over the field's padding: what they must never do
    // is change the width of the box somebody is typing in.
    const asked = query !== "";
    clearBtn.style.visibility = asked ? "" : "hidden";
    countEl.textContent = asked ? `${index.shown.length} of ${index.total}` : "";
  }

  filterEl.addEventListener("input", () => setQuery(filterEl.value.trim()), { signal });
  filterEl.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      enter();
    } else if (e.key === "Enter" && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey) {
      e.preventDefault();
      void openActive();
    } else if (e.key === "Escape") {
      // A filter that stands is what Escape means here; the panel's own
      // Escape takes over once the field is empty, so one key leads out
      // step by step.
      if (filterEl.value === "") return;
      e.preventDefault();
      e.stopPropagation();
      clear();
    }
  }, { signal });
  // In the list the keys are the row's: the arrows move the focus itself,
  // so Space is the checkbox convention every browser taught, in a list
  // without picks a focused button's own press, Enter is the
  // row's diff or the folder's fold, left and right fold the way a tree
  // does, and Escape steps back out into the field. The walk
  // moves the real focus so every key acts on the element that visibly
  // holds it. A row may hold more than its own controls, a diff with a
  // field, whose keys are their own.
  const isRow = (node) => rowKeys.has(node) || node?.parentElement === listEl;
  const rowOfFocus = (target) => (isRow(target) ? target : isRow(target.parentElement) ? target.parentElement : null);
  listEl.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.target !== listEl && !rowOfFocus(e.target)) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      e.preventDefault();
      foldActive(e.key === "ArrowRight");
    } else if (e.key === "Enter") {
      e.preventDefault();
      void openActive();
    } else if (e.key === " " && !(e.target instanceof HTMLInputElement) && (picks || !(e.target instanceof HTMLButtonElement))) {
      e.preventDefault();
      pickActive();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      filterEl.focus();
    }
  }, { signal });
  // A row focused by a tap or a click is where the keys go on from. It
  // stands under the pointer, so nothing scrolls to it.
  listEl.addEventListener("focusin", (e) => {
    const key = rowKeys.get(rowOfFocus(e.target));
    if (!key || key === activeKey) return;
    activeKey = key;
    mark(false);
  }, { signal });
  clearBtn.addEventListener("click", () => {
    clear();
    filterEl.focus();
  }, { signal });

  return {
    setChanges,
    get changes() { return changes; },
    get index() { return index; },
    get query() { return query; },
    picked,
    recountPicks,
    selectedPaths,
    prunePicks,
    setPick,
    render,
    refresh,
    extend,
    reset() {
      shown = COMMIT_ROWS_STEP;
    },
    restoreState,
    forgetState,
    restore,
    snapshot: () => ({ filter: query, scroll: lastScroll, folded: [...folded].slice(-MAX_SAVED_FOLDS), shown }),
    focusRow,
    focusFilter() {
      filterEl.focus();
    },
    syncFilter,
    holdsFocus() {
      return document.activeElement === filterEl || listEl.contains(document.activeElement);
    },
    inList() {
      return listEl.contains(document.activeElement);
    },
  };
}
