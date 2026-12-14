import { changeList } from "@dc/editor-changes";
import { visibleLine } from "@dc/editor-comments";
import { baseName, parentDir } from "@dc/editor-format";
import { GIT_MARKS, revdiffKind } from "@dc/editor-marks";
import { el, takeAttributes, takeOver } from "@dc/dom";
import * as store from "@dc/store";

// The tree or the flat list of every Changes list of this device, its own
// choice beside the editor's, the tree unless the device picked the flat list.
const GROUPED_KEY = "dc-assistant-changes-grouped";
const GROUPED_EVENT = "dc:assistant-changes-grouped";

const grouped = () => store.get(GROUPED_KEY, "") !== "0";

// How long a task builds the rows of a batch put back before the page gets a
// frame: each frame costs the page more the longer the list grows, so the
// fewer it takes, the sooner the list stands.
const GROW_MS = 25;

// changeLists builds the file lists of the Changes section of the project
// open in an aside from the files the view carries, with the editor's change
// list (@dc/editor-changes): the rows in batches, the filter with its count
// and clear button, the tree or the flat list, the keyboard walk. A pull of
// the view keeps the lists that stand with what the reader did to them and
// feeds them only files that changed, which have tells the server. drawn
// hears whenever built rows took an unfolded diff, it may want drawing.
// moved hears when the reader changed what the aside's place keeps of a
// list, which state answers: its filter, folded folders and grown batch. A
// pull changes none of it. scroller answers the box the lists scroll in.
export function changeLists({ signal, drawn, moved, scroller }) {
  const lists = new Map();
  const waiting = new Set();
  let growing = 0;
  let held = null;

  // While a batch put back grows below the place it landed at, the scroller
  // anchors nothing: Chromium anchored a phone's aside at the end of the view
  // and carried the scroll down with every batch.
  const anchored = (on) => {
    growing += on ? -1 : 1;
    if (growing > 0 && !held) {
      held = scroller();
      held?.classList.add("dc-changes-growing");
    } else if (!growing && held) {
      held.classList.remove("dc-changes-growing");
      held = null;
    }
  };

  const grew = () => {
    for (const wait of [...waiting]) {
      if (!wait.reached()) continue;
      waiting.delete(wait);
      wait.resolve();
    }
  };

  // mount builds the lists of box not built yet, the diffs of the fold ids
  // in opened unfolded and each list as kept names it, the way a place put
  // back left them, and feeds a list that stood over a pull the files it
  // brought, once the view stands and the focus is back in it.
  function mount(box, opened = [], kept = {}) {
    for (const node of box.querySelectorAll("[data-assistant-changes-list]")) {
      const list = lists.get(node);
      if (!list) {
        lists.set(node, fileList(node, { signal, opened, drawn, moved, grew, anchored, kept: kept[node.dataset.assistantChangesList] }));
      } else if (list.pending) {
        const files = list.pending;
        list.pending = null;
        list.set(files);
      }
    }
  }

  // swap puts the pulled view fresh in place of current and answers the view
  // that stands. A list current and fresh both hold stays where it stands,
  // fresh takes its place around it (graft): moved into fresh, a list of
  // thousands of rows was styled and laid out anew and held the page for
  // seconds. A list fresh no longer holds ends.
  function swap(current, fresh) {
    const keep = new Map();
    for (const [node, list] of [...lists]) {
      const name = node.dataset.assistantChangesList;
      const next = current.contains(node) && fresh.querySelector(`[data-assistant-changes-list="${CSS.escape(name)}"]`);
      if (!next) {
        list.end();
        lists.delete(node);
        continue;
      }
      list.pending = readFiles(next);
      node.dataset.version = next.dataset.version || "";
      keep.set(next, node);
    }
    if (graft(current, fresh, keep)) return current;
    for (const [next, node] of keep) next.replaceWith(node);
    current.replaceWith(fresh);
    return fresh;
  }

  // have names the version of the files each list holds, so a pull answers
  // a list that did not change without them.
  function have() {
    return [...lists.keys()].map((node) => `${node.dataset.assistantChangesList}:${node.dataset.version || ""}`);
  }

  function reset() {
    for (const list of lists.values()) list.end();
    lists.clear();
  }

  // ready answers once every list built the batch it was put back with, or
  // as soon as reached says the rows that stand are enough.
  function ready(reached) {
    if (reached()) return Promise.resolve();
    return new Promise((resolve) => {
      const wait = { reached, resolve };
      waiting.add(wait);
      void Promise.all([...lists.values()].map((list) => list.grown)).then(() => {
        waiting.delete(wait);
        resolve();
      });
    });
  }

  // holds says the focus stands in a list.
  const holds = (el) => !!el && [...lists.keys()].some((node) => node.contains(el));

  const state = () => Object.fromEntries([...lists].map(([node, list]) => [node.dataset.assistantChangesList, list.snapshot()]));

  return { mount, swap, have, reset, ready, holds, state };
}

// graft makes current show what fresh shows and leaves standing every node of
// current that keep maps a node of fresh to, with the elements above it.
// Above a kept list no element comes or goes, one that changed takes over
// what fresh shows in its place (takeOver of @dc/dom), so a pull costs what
// changed and not the rows of the list. Where the elements above a kept node
// differ in shape it changes nothing and answers false.
function graft(current, fresh, keep) {
  const pairs = new Map([[fresh, current]]);
  for (const [next, node] of keep) {
    let a = next.parentElement;
    let b = node.parentElement;
    while (a && b && a !== fresh && b !== current) {
      if (pairs.has(a) && pairs.get(a) !== b) return false;
      pairs.set(a, b);
      a = a.parentElement;
      b = b.parentElement;
    }
    if (a !== fresh || b !== current) return false;
  }
  const standing = new Set([...pairs.values(), ...keep.values()]);
  if (standing.size !== pairs.size + keep.size) return false;
  const counterpart = (child) => keep.get(child) || pairs.get(child);
  for (const [next, old] of pairs) {
    const want = next.children;
    const have = old.children;
    if (want.length !== have.length) return false;
    for (let i = 0; i < want.length; i += 1) {
      const kept = counterpart(want[i]);
      if (kept ? kept !== have[i] : standing.has(have[i]) || want[i].tagName !== have[i].tagName) return false;
    }
  }
  for (const [next, old] of pairs) {
    takeAttributes(old, next);
    const have = old.children;
    [...next.children].forEach((child, i) => {
      if (!counterpart(child) && !have[i].isEqualNode(child)) takeOver(have[i], child);
    });
  }
  return true;
}

function readFiles(node) {
  const script = node.querySelector(":scope > script[data-assistant-changes-data]");
  if (!script) return null;
  script.remove();
  try {
    const files = JSON.parse(script.textContent);
    return Array.isArray(files) ? files : [];
  } catch {
    return [];
  }
}

// fileList is one list. Its rows are copies of the list's row template, a
// row's diff a copy of its fold template made on the first unfold, kept
// with the path while it stands open: a row built again, for a filter, a
// fold of its folder or new files, takes it back with its drawn diff. The
// files and the state stay with the list's node, so a list whose aside moved
// to a fresh surface builds again as it stood. New files build only the rows
// that changed, a batch put back grows one batch a task (grown), a list
// grown to thousands of rows never holds the page.
function fileList(node, { signal, opened, drawn, moved, grew, anchored, kept }) {
  const ac = new AbortController();
  const own = AbortSignal.any([signal, ac.signal]);
  const name = node.dataset.assistantChangesList;
  const listEl = node.querySelector("[data-assistant-changed-files]");
  const filterEl = node.querySelector("[data-assistant-changes-filter]");
  const groupBtn = node.querySelector("[data-assistant-changes-group]");
  const rowTemplate = node.querySelector("template[data-assistant-changed-row]");
  const foldTemplate = node.querySelector("template[data-assistant-changed-fold]");
  const folds = new Map();
  for (const fold of listEl.querySelectorAll("[data-assistant-changed-file] > [data-assistant-fold].show")) folds.set(fold.parentElement.dataset.assistantChangedFile, fold);
  const opening = new Set(opened);
  let largest = 0;
  let target = 0;
  let foldsBuilt = false;

  const foldId = (path) => `${node.dataset.foldPrefix}-${path.replace(/[^A-Za-z0-9-]/gu, (c) => `_${c.codePointAt(0).toString(16)}_`)}`;
  const rowOf = (path) => listEl.querySelector(`[data-assistant-changed-file="${CSS.escape(path)}"]`);

  function fileURL(path) {
    const url = new URL(node.dataset.fileUrl, window.location.href);
    url.searchParams.set("file", path);
    url.searchParams.sort();
    return url.pathname + url.search;
  }

  function newFold(path, open) {
    const fold = foldTemplate.content.firstElementChild.cloneNode(true);
    fold.id = foldId(path);
    if (open) fold.classList.add("show");
    const box = fold.querySelector("[data-assistant-diff]");
    box.dataset.list = name;
    box.dataset.path = path;
    fold.querySelector("[data-assistant-changed-open]")?.setAttribute("href", fileURL(path));
    return fold;
  }

  function paintBar(row, entry) {
    const [green, red] = row.querySelector("[data-assistant-changed-bar]").children;
    green.style.width = `${largest ? Math.floor(((entry.added || 0) * 100) / largest) : 0}%`;
    red.style.width = `${largest ? Math.floor(((entry.removed || 0) * 100) / largest) : 0}%`;
  }

  function fileRow(entry, { nested, depth }) {
    const row = rowTemplate.content.firstElementChild.cloneNode(true);
    const info = GIT_MARKS[revdiffKind(entry)];
    const id = foldId(entry.path);
    row.dataset.assistantChangedFile = entry.path;
    row.tabIndex = -1;
    if (nested) row.style.paddingLeft = `${depth * 1.1}rem`;
    const toggle = row.querySelector("[data-assistant-changed-toggle]");
    toggle.setAttribute("aria-controls", id);
    const mark = row.querySelector("[data-assistant-changed-mark]");
    mark.classList.add(info.cls);
    mark.title = info.label;
    mark.textContent = info.mark;
    const label = row.querySelector("[data-assistant-changed-name]");
    label.title = entry.path;
    label.replaceChildren(...visibleLine(baseName(entry.path)));
    if (entry.binary) {
      row.querySelector("[data-assistant-changed-lines]").remove();
      row.querySelector("[data-assistant-changed-bar]").remove();
    } else {
      row.querySelector("[data-assistant-changed-binary]").remove();
      const [plus, minus] = row.querySelector("[data-assistant-changed-lines]").children;
      plus.textContent = `+${entry.added || 0}`;
      minus.textContent = `−${entry.removed || 0}`;
      paintBar(row, entry);
    }
    const dir = row.querySelector("[data-assistant-changed-dir]");
    if (entry.from && entry.from !== entry.path) dir.replaceChildren(...visibleLine(entry.from), " → ", ...visibleLine(entry.path));
    else if (!nested && parentDir(entry.path)) dir.replaceChildren(...visibleLine(parentDir(entry.path)));
    else dir.remove();
    if (!folds.has(entry.path) && opening.delete(id)) folds.set(entry.path, newFold(entry.path, true));
    const fold = folds.get(entry.path);
    if (fold) {
      row.append(fold);
      toggle.setAttribute("aria-expanded", "true");
      foldsBuilt = true;
    }
    return row;
  }

  const list = changeList({
    listEl,
    filterEl,
    countEl: node.querySelector("[data-assistant-changes-filter-count]"),
    clearBtn: node.querySelector("[data-assistant-changes-filter-clear]"),
    picks: false,
    kindOf: revdiffKind,
    canOpen: () => true,
    open: (entry) => rowOf(entry.path)?.querySelector(":scope > [data-assistant-changed-toggle]")?.click(),
    active: () => node.isConnected,
    onPick: () => {},
    onFilter: () => {
      target = 0;
      list.syncFilter();
    },
    status: () => {},
    empty: (query) => el("div", { class: "text-secondary small px-2 py-1" }, `No file matches "${query}".`),
    grouped,
    signal: own,
    keepOrder: true,
    fileRow,
    onRender: () => {
      const was = node.dcKept && JSON.stringify(node.dcKept);
      node.dcKept = snapshot();
      if (was && was !== JSON.stringify(node.dcKept)) moved();
      if (!foldsBuilt) return;
      foldsBuilt = false;
      drawn();
    },
  });

  // A row's toggle is no data-bs-toggle of Bootstrap: every Collapse it makes
  // looks up the target of each such toggle on the page, so with thousands
  // of rows the first unfold of a diff held the page for seconds. The fold
  // comes with the tap that first unfolds it.
  listEl.addEventListener("click", (event) => {
    const row = event.target.closest("[data-assistant-changed-toggle]")?.parentElement;
    if (!row?.hasAttribute("data-assistant-changed-file")) return;
    const path = row.dataset.assistantChangedFile;
    let fold = row.querySelector(":scope > [data-assistant-fold]");
    if (!fold) {
      fold = newFold(path, false);
      row.append(fold);
    }
    folds.set(path, fold);
    window.bootstrap?.Collapse.getOrCreateInstance(fold, { toggle: false }).toggle();
  }, { signal: own });
  // Bootstrap knows no toggle of a fold, the row's own says what it does.
  const foldOf = (event) => (event.target.matches?.("[data-assistant-fold]") && event.target.parentElement?.hasAttribute("data-assistant-changed-file") ? event.target : null);
  for (const [type, open] of [["show.bs.collapse", true], ["hide.bs.collapse", false]]) {
    listEl.addEventListener(type, (event) => {
      foldOf(event)?.parentElement.querySelector(":scope > [data-assistant-changed-toggle]").setAttribute("aria-expanded", String(open));
    }, { signal: own });
  }
  listEl.addEventListener("hidden.bs.collapse", (event) => {
    const fold = foldOf(event);
    const path = fold?.parentElement.dataset.assistantChangedFile;
    if (fold && folds.get(path) === fold) folds.delete(path);
  }, { signal: own });

  // The tree wears the tint of a pressed toggle, Tabler's own pressed ghost
  // keeps too little contrast in the dark scheme.
  const paintGroup = () => {
    const on = grouped();
    groupBtn.classList.toggle("bg-primary-lt", on);
    groupBtn.setAttribute("aria-pressed", String(on));
  };
  groupBtn.addEventListener("click", () => {
    store.set(GROUPED_KEY, grouped() ? "0" : "1");
    document.dispatchEvent(new CustomEvent(GROUPED_EVENT));
  }, { signal: own });
  document.addEventListener(GROUPED_EVENT, () => {
    paintGroup();
    target = 0;
    list.reset();
    list.render();
  }, { signal: own });

  function set(files) {
    node.dcFiles = files;
    const was = largest;
    largest = files.reduce((most, f) => Math.max(most, (f.added || 0) + (f.removed || 0)), 0);
    if (!list.setChanges(files)) return;
    const paths = new Set(files.map((f) => f.path));
    for (const path of [...folds.keys()]) if (!paths.has(path)) folds.delete(path);
    list.refresh();
    if (largest !== was) {
      for (const row of listEl.querySelectorAll("[data-assistant-changed-file]")) {
        const entry = list.index.byPath.get(row.dataset.assistantChangedFile);
        if (entry && !entry.binary) paintBar(row, entry);
      }
    }
    list.syncFilter();
  }

  async function grow() {
    if (target <= list.snapshot().shown) {
      target = 0;
      return;
    }
    anchored(false);
    let more = true;
    while (more && target > list.snapshot().shown) {
      await new Promise((resolve) => setTimeout(resolve, 0));
      if (own.aborted || !target) break;
      const until = performance.now() + GROW_MS;
      do more = list.extend();
      while (more && target > list.snapshot().shown && performance.now() < until);
      grew();
    }
    target = 0;
    anchored(true);
  }

  function snapshot() {
    const { filter, folded, shown } = list.snapshot();
    return { filter, folded, shown: Math.max(shown, target) };
  }

  paintGroup();
  const back = kept || node.dcKept;
  list.restore(back && { filter: back.filter, folded: back.folded });
  target = Math.round(Number(back?.shown) || 0);
  set(readFiles(node) || node.dcFiles || []);
  return { set, end: () => ac.abort(), pending: null, snapshot, grown: grow() };
}
