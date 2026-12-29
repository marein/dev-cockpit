import { el } from "@dc/dom";
import { changeList } from "@dc/editor-changes";
import { visibleLine } from "@dc/editor-comments";
import { baseName, parentDir } from "@dc/editor-format";
import * as store from "@dc/store";

// How long a task builds the rows of a batch put back before the page gets a
// frame: each frame costs the page more the longer the list grows, so the
// fewer it takes, the sooner the list stands.
const GROW_MS = 25;

// While a batch put back grows below the place it landed at, the scroller
// anchors nothing: Chromium anchored a phone's aside at the end of the view
// and carried the scroll down with every batch.
const growing = new WeakMap();

function anchored(box, on) {
  if (!box) return;
  const lists = (growing.get(box) || 0) + (on ? -1 : 1);
  growing.set(box, lists);
  box.classList.toggle("dc-changes-growing", lists > 0);
}

// asideFileList builds a list of files in an aside with the editor's change
// list (@dc/editor-changes): the filter box of assistant_filter_box.gohtml with
// the switch between the tree and the flat list, and the rows in batches. filter
// and rows name its controls (data-assistant-<filter>-*) and its rows
// (data-assistant-<rows>-*). The switch counts for every list of that filter
// name on this device, the tree unless the device picked the flat list. draw
// fills the copy of the row template beyond the name and the folder. moved hears
// when the reader changed what snapshot answers: the filter, the folded folders
// and the grown batch. The files and that state stay with the list's node, so a
// list whose aside moved to a fresh surface builds again as it stood. A batch
// put back grows one batch a task, a list grown to thousands of rows never holds
// the page.
export function asideFileList(node, { filter, rows, signal, kept, scroller, draw, open, active, none, nouns, moved, built }) {
  const key = `dc-assistant-${filter}-grouped`;
  const flipped = `dc:assistant-${filter}-grouped`;
  const grouped = () => store.get(key, "") !== "0";
  const control = (name) => node.querySelector(`[data-assistant-${filter}-${name}]`);
  const listEl = node.querySelector(`[data-assistant-${rows}-files]`);
  const groupBtn = control("group");
  const template = node.querySelector(`template[data-assistant-${rows}-row]`);
  const waiting = new Set();
  let target = 0;
  let grows = false;

  function fileRow(entry, { nested, depth }) {
    const row = template.content.firstElementChild.cloneNode(true);
    row.setAttribute(`data-assistant-${rows}-file`, entry.path);
    row.tabIndex = -1;
    if (nested) row.style.paddingLeft = `${depth * 1.1}rem`;
    const label = row.querySelector(`[data-assistant-${rows}-name]`);
    label.title = entry.path;
    label.replaceChildren(...visibleLine(baseName(entry.path)));
    const dir = row.querySelector(`[data-assistant-${rows}-dir]`);
    if (entry.from && entry.from !== entry.path) dir.replaceChildren(...visibleLine(entry.from), " → ", ...visibleLine(entry.path));
    else if (!nested && parentDir(entry.path)) dir.replaceChildren(...visibleLine(parentDir(entry.path)));
    else dir.remove();
    draw(row, entry);
    return row;
  }

  const list = changeList({
    listEl,
    filterEl: control("filter"),
    countEl: control("filter-count"),
    clearBtn: control("filter-clear"),
    picks: false,
    canOpen: () => true,
    open,
    active,
    onPick: () => {},
    onFilter: () => {
      target = 0;
      list.syncFilter();
    },
    status: () => {},
    empty: (query) => (!query && none?.()) || el("div", { class: "text-secondary small px-2 py-1" }, `No file matches "${query}".`),
    grouped,
    signal,
    keepOrder: true,
    fileRow,
    nouns,
    onRender: () => {
      const was = node.dcKept && JSON.stringify(node.dcKept);
      node.dcKept = snapshot();
      if (was && was !== JSON.stringify(node.dcKept)) moved();
      built?.();
    },
  });

  // The tree wears the tint of a pressed toggle, Tabler's own pressed ghost
  // keeps too little contrast in the dark scheme.
  const paintGroup = () => {
    const on = grouped();
    groupBtn.classList.toggle("bg-primary-lt", on);
    groupBtn.setAttribute("aria-pressed", String(on));
  };
  groupBtn.addEventListener("click", () => {
    store.set(key, grouped() ? "0" : "1");
    document.dispatchEvent(new CustomEvent(flipped));
  }, { signal });
  document.addEventListener(flipped, () => {
    paintGroup();
    target = 0;
    list.reset();
    list.render();
  }, { signal });

  function snapshot() {
    const { filter: query, folded, shown } = list.snapshot();
    return { filter: query, folded, shown: Math.max(shown, target) };
  }

  function restore(back) {
    list.restore(back && { filter: back.filter, folded: back.folded });
    target = Math.round(Number(back?.shown) || 0);
    node.dcKept = snapshot();
  }

  // set answers whether the files differ from the ones the list held.
  function set(files) {
    node.dcFiles = files;
    if (!list.setChanges(files)) return false;
    list.refresh();
    list.syncFilter();
    void grow();
    return true;
  }

  async function grow() {
    if (grows) return;
    const short = () => !signal.aborted && target > list.snapshot().shown;
    if (short()) {
      const box = scroller();
      grows = true;
      anchored(box, false);
      let more = true;
      while (more && short()) {
        await new Promise((resolve) => setTimeout(resolve, 0));
        const until = performance.now() + GROW_MS;
        while (more && short() && performance.now() < until) more = list.extend();
        settle();
      }
      anchored(box, true);
      grows = false;
    }
    target = 0;
    settle();
  }

  function settle() {
    for (const wait of [...waiting]) {
      if (grows && !wait.reached()) continue;
      waiting.delete(wait);
      wait.resolve();
    }
  }

  // ready answers once the list built the batch it was put back with, or as
  // soon as reached says the rows that stand in its element are enough.
  function ready(reached) {
    const stands = () => reached(listEl);
    if (!grows || stands()) return Promise.resolve();
    return new Promise((resolve) => waiting.add({ reached: stands, resolve }));
  }

  paintGroup();
  list.syncFilter();
  restore(kept || node.dcKept);

  return {
    listEl,
    rowOf: (path) => listEl.querySelector(`[data-assistant-${rows}-file="${CSS.escape(path)}"]`),
    set,
    restore,
    snapshot,
    ready,
  };
}
