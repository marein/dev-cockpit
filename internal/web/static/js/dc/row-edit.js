import { growTextarea } from "@dc/dom";
import { refuse } from "@dc/editor-comments";

// A row of a list edits where it stands: the pencil hides the reading half
// and shows the row's own form in its place, so nothing repeats itself and
// nothing jumps. Only one row is open at a time. Cancel resets the form back
// to the rendered values, so a reopened row starts from what is stored, and
// Escape cancels the edit instead of closing the whole sheet, the focus back
// on the pencil. The kind names the row's attributes: data-<kind>-entry,
// -view, -edit, -edit-open and -edit-cancel. A text box of the list marked
// data-<kind>-text grows with its text.
export function wireRowEdits(root, kind, signal) {
  const entry = `[data-${kind}-entry]`;
  const grows = `textarea[data-${kind}-text]`;
  const grow = (field) => growTextarea(field, () => window.innerHeight);
  const growAll = (within) => within.querySelectorAll(grows).forEach(grow);

  const close = (row) => {
    const form = row?.querySelector(`[data-${kind}-edit]`);
    if (!form || form.hidden) return;
    const focused = form.contains(document.activeElement);
    form.reset();
    for (const field of form.querySelectorAll(".is-invalid")) field.classList.remove("is-invalid");
    form.hidden = true;
    row.querySelector(`[data-${kind}-view]`).hidden = false;
    if (focused) row.querySelector(`[data-${kind}-edit-open]`)?.focus();
  };
  const open = (row) => {
    if (!row) return;
    for (const other of root.querySelectorAll(entry)) {
      if (other !== row) close(other);
    }
    row.querySelector(`[data-${kind}-view]`).hidden = true;
    const form = row.querySelector(`[data-${kind}-edit]`);
    form.hidden = false;
    growAll(form);
    const title = form.querySelector('input[name="title"]');
    title?.focus();
    title?.setSelectionRange(title.value.length, title.value.length);
  };

  root.addEventListener("click", (event) => {
    const opener = event.target.closest(`[data-${kind}-edit-open]`);
    if (opener) {
      event.preventDefault();
      open(opener.closest(entry));
      return;
    }
    const cancel = event.target.closest(`[data-${kind}-edit-cancel]`);
    if (cancel) {
      event.preventDefault();
      close(cancel.closest(entry));
    }
  }, { signal });
  root.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    const row = event.target.closest(entry);
    if (!row || row.querySelector(`[data-${kind}-edit]`)?.hidden !== false) return;
    event.stopPropagation();
    close(row);
  }, { signal });
  root.addEventListener("input", (event) => {
    event.target.classList?.remove("is-invalid");
    if (event.target.matches?.(grows)) grow(event.target);
  }, { signal });
  root.addEventListener("shown.bs.collapse", (event) => growAll(event.target), { signal });
  window.addEventListener("resize", () => growAll(root), { signal });
}

// refuseField says why the server refused a form at the field it names and
// answers whether the form holds that field. What was typed stays.
export function refuseField(form, name, sentence) {
  const field = name ? form.elements.namedItem(name) : null;
  if (!(field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement)) return false;
  refuse(field, sentence);
  return true;
}
