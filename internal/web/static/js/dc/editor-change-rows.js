import { baseName, parentDir } from "@dc/editor-format";
import { GIT_MARKS } from "@dc/editor-marks";

// The rows of a change list, the markup alone: what a file row, a folder row
// and the end of a list longer than its built rows show. The list holds what
// they stand for and lends them the moves a click makes, see changeList in
// @dc/editor-changes.

export function numbersOf(entry) {
  if (entry.binary) return "binary";
  if (entry.added || entry.removed) return `+${entry.added || 0} −${entry.removed || 0}`;
  return "";
}

// fileRow is the editor's row of one change: the pick, the mark and the name
// in the colour of its kind, the lines that came and went, and the button
// that opens it. ctx lends kindOf, canOpen, picks, picked(entry), pick(entry,
// on) and open(entry).
export function fileRow(entry, { nested, depth }, ctx) {
  const kind = ctx.kindOf(entry);
  const info = GIT_MARKS[kind];
  const row = document.createElement("div");
  row.className = "editor-commit-row";
  row.tabIndex = -1;
  if (nested) {
    row.classList.add("editor-commit-nested");
    row.style.paddingLeft = `${0.5 + (depth || 1) * 1.1}rem`;
  }
  row.dataset.path = entry.path;
  if (ctx.picks) {
    const check = document.createElement("input");
    check.type = "checkbox";
    check.tabIndex = -1;
    check.className = "form-check-input m-0 flex-shrink-0";
    check.setAttribute("aria-label", `Include ${entry.path}`);
    if (kind === "conflict") {
      check.disabled = true;
      check.title = "Resolve the conflict first.";
    } else {
      check.checked = ctx.picked(entry);
      check.addEventListener("change", () => ctx.pick(entry, check.checked));
    }
    row.appendChild(check);
  }
  const openBtn = document.createElement("button");
  openBtn.type = "button";
  openBtn.tabIndex = -1;
  openBtn.className = "editor-commit-open";
  const isDirEntry = entry.path.endsWith("/");
  const shownPath = isDirEntry ? entry.path.slice(0, -1) : entry.path;
  const line = document.createElement("div");
  line.className = "editor-commit-line";
  const markEl = document.createElement("span");
  markEl.className = `small fw-bold flex-shrink-0 ${info.cls}`;
  markEl.textContent = info.mark;
  const nameEl = document.createElement("span");
  nameEl.className = `text-truncate ${info.cls}`;
  nameEl.textContent = baseName(shownPath) + (isDirEntry ? "/" : "");
  line.append(markEl, nameEl);
  const numbers = numbersOf(entry);
  if (numbers) {
    const counts = document.createElement("span");
    counts.className = "small ms-auto ps-2 flex-shrink-0";
    if (entry.binary) {
      counts.classList.add("text-secondary");
      counts.textContent = numbers;
    } else {
      const plus = document.createElement("span");
      plus.className = "text-green";
      plus.textContent = `+${entry.added || 0}`;
      const minus = document.createElement("span");
      minus.className = "text-red ms-1";
      minus.textContent = `−${entry.removed || 0}`;
      counts.append(plus, minus);
    }
    line.append(counts);
  }
  openBtn.append(line);
  // The full path on a line of its own, wrapping instead of being cut: a
  // name alone does not tell two same named files apart. A file at the
  // root would only repeat its name, and under a group row the folder
  // already stands above the file.
  const renamed = !!entry.from && entry.from !== entry.path;
  if (renamed || (!nested && parentDir(shownPath))) {
    const pathEl = document.createElement("div");
    pathEl.className = "editor-commit-path";
    pathEl.textContent = renamed ? `${entry.from} → ${entry.path}` : entry.path;
    openBtn.append(pathEl);
  }
  openBtn.title = [renamed ? `${entry.from} → ${entry.path}` : entry.path, info.label, numbers].filter(Boolean).join(" · ");
  if (!ctx.canOpen(entry)) {
    openBtn.disabled = true;
  } else {
    openBtn.addEventListener("click", () => ctx.open(entry));
  }
  row.append(openBtn);
  return row;
}

// A group row is one folder's line over its whole subtree: the checkbox
// picks and drops everything below it, a mixed pick reads as
// indeterminate, and the rest of the row is the button that folds it. The
// two are siblings with a gap between them, so a tap meant for one never
// lands on the other. The folder is only a grouping, what is committed are
// always the files. ctx lends picks, pickGroup(node, on) and fold(dir).
export function groupRow(node, { label, depth, folded }, ctx) {
  const row = document.createElement("div");
  row.className = "editor-commit-row editor-commit-grouprow";
  row.tabIndex = -1;
  row.dataset.dir = node.dir;
  if (depth) row.style.paddingLeft = `${0.5 + depth * 1.1}rem`;
  if (ctx.picks) {
    const check = document.createElement("input");
    check.type = "checkbox";
    check.tabIndex = -1;
    check.className = "form-check-input m-0 flex-shrink-0";
    check.setAttribute("aria-label", `Include everything in ${node.dir}`);
    check.addEventListener("change", () => ctx.pickGroup(node, check.checked));
    row.appendChild(check);
  }
  const foldBtn = document.createElement("button");
  foldBtn.type = "button";
  foldBtn.tabIndex = -1;
  foldBtn.className = "editor-commit-open";
  foldBtn.dataset.editorCommitFold = "";
  foldBtn.setAttribute("aria-expanded", String(!folded));
  foldBtn.addEventListener("click", () => ctx.fold(node.dir));
  const line = document.createElement("div");
  line.className = "editor-commit-line";
  const chevron = document.createElement("i");
  chevron.className = `ti ${folded ? "ti-chevron-right" : "ti-chevron-down"} flex-shrink-0 text-secondary`;
  chevron.setAttribute("aria-hidden", "true");
  const icon = document.createElement("i");
  icon.className = "ti ti-folder flex-shrink-0 text-secondary";
  icon.setAttribute("aria-hidden", "true");
  const nameEl = document.createElement("span");
  nameEl.className = "text-truncate small fw-medium";
  nameEl.textContent = label;
  const count = document.createElement("span");
  count.className = "small text-secondary ms-auto ps-2 flex-shrink-0";
  count.textContent = String(node.count);
  line.append(chevron, icon, nameEl, count);
  row.title = node.dir;
  foldBtn.append(line);
  row.append(foldBtn);
  return row;
}

// moreRow is the end of a list that is longer than the panel builds at
// once. Its number is counted in the file rows still to come, changes
// plainly and matches under a filter, never in tree rows: the folder
// rows are grouping and adding them in made three thousand hits read as
// five thousand missing. A folded folder's files are not counted, its row
// stands for them. The waiting ones are picked and committed with the rest
// regardless, because a row nobody can see must not read as a change
// nobody can commit.
export function moreRow(rest, { step, filtered, nouns = ["change", "changes"], picks, more, signal }) {
  const row = document.createElement("div");
  row.className = "px-2 py-2 border-top";
  row.dataset.editorCommitRest = String(rest);
  const btn = document.createElement("button");
  btn.type = "button";
  btn.tabIndex = -1;
  btn.className = "btn btn-sm btn-ghost-secondary w-100";
  btn.dataset.editorCommitShowMore = "";
  btn.textContent = `Show ${Math.min(rest, step)} more`;
  btn.addEventListener("click", () => more(), { signal });
  const kind = filtered ? ["match", "matches"] : nouns;
  const note = document.createElement("div");
  note.className = "small text-secondary mt-1";
  const tail = picks ? (rest === 1 ? " The box above picks it with the rest." : " The box above picks them with the rest.") : "";
  note.textContent = (rest === 1
    ? `One more ${kind[0]} is not listed here.`
    : `${rest} more ${kind[1]} are not listed here.`) + tail;
  row.append(btn, note);
  return row;
}
