import { getJSON, postForm } from "@dc/http";
import { hitRanges, matchesTokens } from "@dc/filter";
import { markText, placePopup } from "@dc/composer-popup";
import { isModEnter } from "@dc/dom";
import { fillPlaceholders, placeholderFields } from "@dc/placeholders";

const FINE = window.matchMedia("(pointer: fine)");
// From this many templates on a phone gets the filter too, below it a tap on
// the row is quicker than typing.
const FILTER_FROM = 8;
const SNIPPET_CHARS = 200;
const HIT_LEAD = 28;

// snippet is what a row shows of a text on one line: its start, or where a
// query hits only further on, the words just before that hit, so the mark
// stands in view.
function snippet(text, query) {
  const line = text.replace(/\s+/g, " ").trim();
  const first = query.trim() ? hitRanges(line, query)[0] : null;
  if (!first || first[0] <= HIT_LEAD) return line.slice(0, SNIPPET_CHARS);
  const from = line.lastIndexOf(" ", first[0] - HIT_LEAD / 2) + 1;
  return `…${line.slice(from, from + SNIPPET_CHARS)}`;
}

// A query keeps the picker's order, the templates whose title it hits first.
function hits(templates, query) {
  if (!query.trim()) return templates;
  const found = templates.filter((t) => matchesTokens(`${t.title}\n${t.text}`, query));
  return [...found.filter((t) => matchesTokens(t.title, query)), ...found.filter((t) => !matchesTokens(t.title, query))];
}

// The templates over a message box, opened by the button inside the box or
// Ctrl+Alt+P, Cmd+Option+P on a Mac. A pick inserts the text at the cursor
// and sends nothing, one with placeholders after a form for their values in
// the message box's place. The box keeps the focus while the picker is open from a
// tap, so a phone's keyboard stays as it was; opened by a key or a mouse the
// filter takes it (holdFocus). The list is pulled again on every opening,
// what was pulled before shows until it lands.
class TemplatePicker extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.form = this.closest("form");
    this.input = this.form?.querySelector(this.getAttribute("input") || "textarea");
    this.button = this.form?.querySelector("[data-template-open]");
    this.panel = this.querySelector("[data-template-panel]");
    this.list = this.querySelector("[data-template-list]");
    this.filter = this.querySelector("[data-template-filter]");
    this.filterRow = this.querySelector("[data-template-filter-row]");
    this.heading = this.querySelector("[data-template-title]");
    this.count = this.querySelector("[data-template-count]");
    this.saveButton = this.querySelector("[data-template-save]");
    this.rowTemplate = this.querySelector("[data-template-row]");
    this.noteTemplate = this.querySelector("[data-template-note]");
    this.emptyTemplate = this.querySelector("[data-template-empty]");
    this.choose = this.querySelector("[data-template-choose]");
    this.fill = this.querySelector("[data-template-fill]");
    this.fillTitle = this.querySelector("[data-template-fill-title]");
    this.fields = this.querySelector("[data-template-fields]");
    this.fieldTemplate = this.querySelector("[data-template-field]");
    this.backButton = this.querySelector("[data-template-back]");
    this.insertButton = this.querySelector("[data-template-insert]");
    if (!this.input || !this.button || !this.panel || !this.list || !this.filter || !this.fill) return;
    this.ac = new AbortController();
    const signal = this.ac.signal;
    this.shown = false;
    this.templates = null;
    this.failed = "";
    this.active = "";
    this.index = -1;
    this.filling = null;
    this.names = [];
    this.held = [];
    this.returnTo = null;
    this.placed = document.activeElement === this.input;
    this.button.addEventListener("mousedown", (event) => event.preventDefault(), { signal });
    this.button.addEventListener("pointerdown", () => this.prefetch(), { signal });
    this.button.addEventListener("click", () => {
      if (this.shown) this.close(true);
      else this.open(FINE.matches);
    }, { signal });
    this.panel.addEventListener("mousedown", (event) => {
      if (!event.target.closest("input")) event.preventDefault();
    }, { signal });
    this.panel.addEventListener("click", (event) => this.onClick(event), { signal });
    this.list.addEventListener("mousemove", (event) => this.onPointer(event), { signal });
    this.fields.addEventListener("focusin", (event) => this.reveal(event.target.parentElement), { signal });
    this.filter.addEventListener("input", () => {
      this.active = "";
      this.render();
    }, { signal });
    this.form.addEventListener("keydown", (event) => this.onKeydown(event), { signal, capture: true });
    document.addEventListener("keydown", (event) => this.onShortcut(event), { signal, capture: true });
    this.input.addEventListener("input", () => {
      if (!this.inserting) this.close();
    }, { signal });
    this.input.addEventListener("focus", () => {
      this.placed = true;
      this.prefetch();
    }, { signal });
    document.addEventListener("pointerdown", (event) => {
      if (this.shown && !this.panel.contains(event.target) && !this.button.contains(event.target)) this.close();
    }, { signal, capture: true });
    this.form.addEventListener("focusout", (event) => {
      const next = event.relatedTarget;
      if (this.shown && next && next !== this.input && !this.panel.contains(next)) this.close();
    }, { signal });
    window.visualViewport?.addEventListener("resize", () => this.place(), { signal });
    window.visualViewport?.addEventListener("scroll", () => this.place(), { signal });
    window.addEventListener("resize", () => this.place(), { signal });
  }

  disconnectedCallback() {
    this.close();
    this.ac?.abort();
    this.ac = null;
  }

  // A box that never held the focus shows no cursor, the text then goes at
  // its end rather than before a draft.
  open(typing) {
    if (!this.ac || this.shown || this.input.disabled) return;
    this.form.querySelector("dc-file-mention")?.close?.();
    this.form.querySelector("dc-skill-mention")?.close?.();
    const end = this.input.value.length;
    this.selection = this.placed ? [this.input.selectionStart, this.input.selectionEnd] : [end, end];
    this.typing = typing;
    this.shown = true;
    this.active = "";
    this.filter.value = "";
    this.panel.hidden = false;
    this.button.setAttribute("aria-expanded", "true");
    this.render();
    this.place();
    if (!this.loading) void this.refresh();
  }

  // back puts the focus into the box again, with the cursor where it stood,
  // when the picker held it or the box did.
  close(back = false) {
    if (!this.shown) return;
    const active = document.activeElement;
    const held = active === this.filter || active === this.input || this.fill.contains(active);
    this.shown = false;
    this.panel.hidden = true;
    this.leaveFill();
    this.list.replaceChildren();
    this.index = -1;
    this.button.setAttribute("aria-expanded", "false");
    this.input.removeAttribute("aria-activedescendant");
    this.filter.removeAttribute("aria-activedescendant");
    if (!back || !held) return;
    this.input.focus({ preventScroll: true });
    this.input.setSelectionRange(...this.selection);
  }

  place() {
    if (!this.shown) return;
    const bound = this.getAttribute("bound") ? this.closest(this.getAttribute("bound")) : null;
    placePopup(this.panel, { form: this.form, input: this.input, bound });
  }

  prefetch() {
    if (!this.templates && !this.loading) void this.refresh();
  }

  refresh() {
    if (this.loading) {
      this.stale = true;
      return this.loading;
    }
    this.loading = this.pull().finally(() => {
      this.loading = null;
      if (!this.stale) return;
      this.stale = false;
      void this.refresh();
    });
    return this.loading;
  }

  async pull() {
    let list;
    try {
      list = await getJSON(this.getAttribute("list-url"), { signal: this.ac?.signal });
    } catch (error) {
      if (!this.ac || this.ac.signal.aborted) return;
      this.failed = error.message || "The templates could not be loaded.";
      if (!this.templates) this.render();
      return;
    }
    this.failed = "";
    const fresh = Array.isArray(list) ? list : [];
    const same = this.templates && JSON.stringify(fresh) === JSON.stringify(this.templates);
    this.templates = fresh;
    if (!same) this.render();
  }

  rows() {
    return Array.from(this.list.querySelectorAll('[role="option"]'));
  }

  note(text) {
    const note = this.noteTemplate.content.firstElementChild.cloneNode(true);
    note.textContent = text;
    this.list.replaceChildren(note);
    this.mark(-1);
  }

  render() {
    if (!this.shown || this.filling) return;
    const query = this.filter.value;
    const all = this.templates;
    const total = all ? all.length : 0;
    const filtering = this.typing ? !all || total > 0 : total >= FILTER_FROM;
    this.saveButton.hidden = !this.input.value.trim();
    this.filterRow.hidden = !filtering;
    this.heading.hidden = filtering;
    if (this.typing) this.holdFocus(filtering);
    if (!all) {
      this.count.textContent = "";
      this.note(this.failed || "Loading templates…");
      return;
    }
    if (!total) {
      this.count.textContent = "";
      this.list.replaceChildren(this.emptyTemplate.content.firstElementChild.cloneNode(true));
      this.mark(-1);
      return;
    }
    const shown = hits(all, query);
    this.count.textContent = query.trim() ? `${shown.length} of ${total}` : String(total);
    if (!shown.length) {
      this.note(`No template matches “${query.trim()}”.`);
      return;
    }
    const rows = shown.map((template, i) => this.row(template, query, i));
    this.list.replaceChildren(...rows);
    const kept = rows.findIndex((row) => row.dataset.slug === this.active);
    this.mark(Math.max(kept, 0), true);
  }

  // Opened by a key or a mouse the filter holds the focus, and the box again
  // where there is nothing to filter.
  holdFocus(filtering) {
    const active = document.activeElement;
    if (filtering && (active === this.input || !active || active === document.body)) this.filter.focus({ preventScroll: true });
    else if (!filtering && active === this.filter) this.input.focus({ preventScroll: true });
  }

  row(template, query, index) {
    const row = this.rowTemplate.content.firstElementChild.cloneNode(true);
    row.id = `${this.list.id}-option-${index}`;
    row.dataset.slug = template.slug;
    row.title = template.title;
    row.querySelector("[data-template-row-icon]").className = template.recent ? "ti ti-history" : "ti ti-template";
    const title = row.querySelector("[data-template-row-title]");
    const text = row.querySelector("[data-template-row-text]");
    title.textContent = template.title;
    text.textContent = snippet(template.text, query);
    markText(title, query);
    markText(text, query);
    return row;
  }

  mark(index, reveal = false) {
    const rows = this.rows();
    this.index = rows.length && index >= 0 ? Math.min(index, rows.length - 1) : -1;
    rows.forEach((row, i) => {
      const on = i === this.index;
      row.classList.toggle("active", on);
      row.setAttribute("aria-selected", on ? "true" : "false");
    });
    const row = rows[this.index];
    this.active = row?.dataset.slug || this.active;
    for (const field of [this.input, this.filter]) {
      if (row) field.setAttribute("aria-activedescendant", row.id);
      else field.removeAttribute("aria-activedescendant");
    }
    if (!row || !reveal) return;
    const top = row.offsetTop - this.list.offsetTop;
    if (top < this.list.scrollTop) this.list.scrollTop = top;
    else if (top + row.offsetHeight > this.list.scrollTop + this.list.clientHeight) this.list.scrollTop = top + row.offsetHeight - this.list.clientHeight;
  }

  move(delta) {
    const rows = this.rows();
    if (!rows.length) return;
    const next = this.index < 0 ? (delta > 0 ? 0 : rows.length - 1) : (this.index + delta + rows.length) % rows.length;
    this.mark(next, true);
  }

  // Enter never reaches the box or the form while the picker is open, so it
  // neither sends the message nor submits it from the filter.
  onKeydown(event) {
    if (this.filling) {
      if (this.fill.contains(event.target)) this.onFillKeydown(event);
      return;
    }
    if (!this.shown || (event.target !== this.input && event.target !== this.filter)) return;
    if (event.isComposing || event.keyCode === 229 || event.altKey) return;
    const consume = () => {
      event.preventDefault();
      event.stopPropagation();
    };
    switch (event.key) {
      case "Escape":
        consume();
        this.close(true);
        return;
      case "ArrowDown":
      case "ArrowUp":
        if (event.ctrlKey || event.metaKey) return;
        consume();
        this.move(event.key === "ArrowDown" ? 1 : -1);
        return;
      case "Enter":
      case "Tab":
        if (event.shiftKey && (event.key === "Tab" || event.target === this.input)) return;
        consume();
        if (!event.shiftKey) this.pick(this.rows()[this.index] || this.rows()[0]);
        return;
      default:
    }
  }

  // The page's and the editor's key: only while this assistant hears the
  // keys (its page, or its tab in front of the focused group) and the focus
  // is not in a field or a dialog of something else.
  onShortcut(event) {
    if (event.code !== "KeyP" || !event.altKey || !(event.ctrlKey || event.metaKey) || event.shiftKey || event.repeat || event.isComposing) return;
    if (!this.reachable()) return;
    event.preventDefault();
    event.stopPropagation();
    if (this.shown) this.close(true);
    else this.open(true);
  }

  reachable() {
    const host = this.closest("dc-assistant");
    if (!host || typeof host.hearsKeys !== "function" || !host.hearsKeys()) return false;
    if (this.input.disabled || !this.input.getClientRects().length) return false;
    const active = document.activeElement;
    if (!active || active === document.body || host.contains(active)) return true;
    if (active.closest(".modal, .offcanvas, .dropdown-menu, .swal2-container, dialog, [role='dialog']")) return false;
    return !active.matches("input, textarea, select, [contenteditable]:not([contenteditable='false'])");
  }

  onClick(event) {
    if (event.target.closest("[data-template-back]")) {
      this.back();
      return;
    }
    if (event.target.closest("[data-template-insert]")) {
      this.insertFilled();
      return;
    }
    if (event.target.closest("[data-template-save]")) {
      this.fillSheet({ text: this.input.value });
      return;
    }
    if (event.target.closest("[data-template-add]")) {
      this.fillSheet({});
      return;
    }
    if (event.target.closest("[data-template-manage]")) {
      this.close();
      return;
    }
    const row = event.target.closest('[role="option"]');
    if (row && this.list.contains(row)) this.pick(row);
  }

  onPointer(event) {
    const row = event.target.closest('[role="option"]');
    if (!row) return;
    const at = this.rows().indexOf(row);
    if (at >= 0 && at !== this.index) this.mark(at);
  }

  // The sheet's own add form takes the text, the sheet's list owns it.
  fillSheet(values) {
    const list = document.querySelector(this.getAttribute("sheet"))?.querySelector("dc-assistant-list");
    this.close();
    list?.dispatchEvent(new CustomEvent("dc-list-fill", { detail: { form: "templates-new", values, focus: "title" } }));
  }

  pick(row) {
    const template = row && this.templates?.find((t) => t.slug === row.dataset.slug);
    if (!template) return;
    const fields = placeholderFields(template.text);
    if (fields.length) this.fillIn(template, fields);
    else this.insert(template, template.text);
  }

  // The focus goes into the box within the tap that picked, or iOS raises no
  // keyboard, and before the picker hides a focused field, or iOS drops it on
  // the way. A text that would stick to the word before the cursor gets a
  // space in between.
  insert(template, text) {
    this.releasePage();
    const length = this.input.value.length;
    const [start, end] = this.selection.map((at) => Math.min(at ?? length, length));
    const before = this.input.value.slice(0, start);
    const spaced = before && !/\s$/.test(before) && !/^\s/.test(text) ? ` ${text}` : text;
    this.inserting = true;
    try {
      this.input.focus({ preventScroll: true });
      this.close();
      this.input.setSelectionRange(start, end);
      if (!document.execCommand("insertText", false, spaced)) {
        this.input.setRangeText(spaced, start, end, "end");
        this.input.dispatchEvent(new Event("input", { bubbles: true }));
      }
    } finally {
      this.inserting = false;
    }
    void this.used(template.slug);
  }

  fillIn(template, fields) {
    const active = document.activeElement;
    this.returnTo = active === this.input || active === this.filter ? active : null;
    this.filling = template;
    this.names = fields.map((field) => field.name);
    this.fillTitle.textContent = template.title;
    this.fields.replaceChildren(...fields.map((field, i) => {
      const node = this.fieldTemplate.content.firstElementChild.cloneNode(true);
      const label = node.querySelector("[data-template-field-label]");
      const input = node.querySelector("[data-template-field-input]");
      input.id = `${this.fill.id}-${i}`;
      input.name = `value-${i}`;
      input.value = field.value;
      input.setAttribute("enterkeyhint", i < fields.length - 1 ? "next" : "done");
      label.htmlFor = input.id;
      label.textContent = field.name;
      return node;
    }));
    this.fields.scrollTop = 0;
    this.input.removeAttribute("aria-activedescendant");
    this.filter.removeAttribute("aria-activedescendant");
    this.fill.hidden = false;
    this.choose.hidden = true;
    this.focusField(this.fieldInputs()[0]);
    this.holdPage();
  }

  holdPage() {
    this.releasePage();
    this.form.setAttribute("data-template-filling", "");
    for (let node = this.fill; node.parentElement && node !== document.body; node = node.parentElement) {
      for (const other of node.parentElement.children) {
        if (other === node || other.inert) continue;
        other.inert = true;
        this.held.push(other);
      }
    }
  }

  releasePage() {
    this.form.removeAttribute("data-template-filling");
    for (const node of this.held) node.inert = false;
    this.held = [];
  }

  fieldInputs() {
    return Array.from(this.fields.querySelectorAll("[data-template-field-input]"));
  }

  focusField(input) {
    input.focus();
  }

  // The next field stands whole too, iOS greys the down arrow above its
  // keyboard while that field is cut.
  reveal(field) {
    if (!field || field.parentElement !== this.fields) return;
    const room = this.fields.getBoundingClientRect();
    const pad = parseFloat(window.getComputedStyle(this.fields).paddingTop) || 0;
    const above = room.top + pad - field.getBoundingClientRect().top;
    const below = (field.nextElementSibling || field).getBoundingClientRect().bottom - room.bottom + pad;
    if (above > 0) this.fields.scrollTop -= above;
    else if (below > 0) this.fields.scrollTop += Math.min(below, -above);
  }

  insertFilled() {
    if (!this.filling) return;
    const values = new Map(this.fieldInputs().map((input, i) => [this.names[i], input.value]));
    this.insert(this.filling, fillPlaceholders(this.filling.text, values));
  }

  // The list comes back with the focus where it stood before the form: the
  // box keeps a phone's keyboard up, nothing there lets it drop.
  back() {
    if (!this.filling) return;
    const held = this.fill.contains(document.activeElement);
    const before = this.returnTo;
    this.releasePage();
    this.filling = null;
    this.choose.hidden = false;
    this.render();
    const to = before?.getClientRects().length ? before : before && this.input;
    if (held && to) to.focus({ preventScroll: true });
    else if (held) document.activeElement.blur();
    this.leaveFill();
    this.place();
  }

  leaveFill() {
    this.releasePage();
    this.filling = null;
    this.names = [];
    this.returnTo = null;
    this.fill.hidden = true;
    this.choose.hidden = false;
    this.fields.replaceChildren();
  }

  // Enter in a field never reaches the form, which would send the message.
  onFillKeydown(event) {
    if (event.isComposing || event.keyCode === 229) return;
    const consume = () => {
      event.preventDefault();
      event.stopPropagation();
    };
    if (isModEnter(event)) {
      consume();
      this.insertFilled();
    } else if (event.key === "Escape") {
      consume();
      this.back();
    } else if (event.key === "Tab") {
      consume();
      const stops = [this.backButton, ...this.fieldInputs(), this.insertButton];
      const next = stops[(stops.indexOf(event.target) + (event.shiftKey ? stops.length - 1 : 1)) % stops.length];
      if (next.matches("[data-template-field-input]")) this.focusField(next);
      else next.focus();
    } else if (event.key === "Enter" && event.target.matches("[data-template-field-input]")) {
      consume();
      const inputs = this.fieldInputs();
      const next = inputs[inputs.indexOf(event.target) + 1];
      if (next) this.focusField(next);
      else this.insertFilled();
    }
  }

  async used(slug) {
    try {
      const response = await postForm(this.getAttribute("list-url"), { form: "use", slug });
      if (!response.ok) return;
    } catch {
      return;
    }
    if (this.ac) void this.refresh();
  }
}

customElements.define("dc-template-picker", TemplatePicker);
