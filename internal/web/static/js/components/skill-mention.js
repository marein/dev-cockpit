import { getJSON } from "@dc/http";
import { rankTokens } from "@dc/filter";
import { markText, placePopup } from "@dc/composer-popup";

const BUSY_DELAY_MS = 150;

function plural(n, one, many) {
  return `${n.toLocaleString()} ${n === 1 ? one : many}`;
}

function normalizeSkills(data) {
  const raw = Array.isArray(data?.skills) ? data.skills : [];
  return raw
    .filter((item) => item && typeof item.name === "string" && item.name)
    .map((item) => ({ name: item.name, description: typeof item.description === "string" ? item.description : "" }));
}

function rankSkills(skills, query) {
  if (!query) return skills;
  return skills
    .map((skill, index) => ({
      skill,
      index,
      rank: rankTokens(skill.name, `${skill.name} ${skill.description || ""}`, query),
    }))
    .filter(({ rank }) => rank >= 0)
    .sort((a, b) => a.rank - b.rank || a.index - b.index)
    .map(({ skill }) => skill);
}

class SkillMention extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.form = this.closest("form");
    this.input = this.form?.querySelector(this.getAttribute("input") || "textarea");
    this.panel = this.querySelector("[data-skill-panel]");
    this.list = this.querySelector("[data-skill-list]");
    this.rowTemplate = this.querySelector("[data-skill-row-template]");
    this.noteTemplate = this.querySelector("[data-skill-note-template]");
    this.count = this.querySelector("[data-skill-count]");
    this.busy = this.querySelector("[data-skill-busy]");
    if (!this.form || !this.input || !this.panel || !this.list || !this.rowTemplate || !this.noteTemplate) return;
    this.ac = new AbortController();
    const signal = this.ac.signal;
    this.shown = false;
    this.skills = null;
    this.failed = "";
    this.query = null;
    this.index = -1;
    this.pendingPick = false;
    this.loading = null;
    this.stale = false;
    this.busyTimer = 0;
    this.applying = false;
    this.form.addEventListener("keydown", (event) => this.onKeydown(event), { signal, capture: true });
    this.input.addEventListener("input", (event) => this.onInput(event), { signal });
    this.input.addEventListener("focus", () => void this.prefetch(), { signal });
    this.input.addEventListener("blur", () => {
      if (document.hasFocus()) this.close();
    }, { signal });
    document.addEventListener("selectionchange", () => {
      if (document.activeElement === this.input) this.sync();
    }, { signal });
    this.input.addEventListener("keyup", () => this.sync(), { signal });
    this.input.addEventListener("click", () => this.sync(), { signal });
    this.panel.addEventListener("mousedown", (event) => event.preventDefault(), { signal });
    this.panel.addEventListener("click", (event) => this.onClick(event), { signal });
    this.list.addEventListener("mousemove", (event) => this.onPointer(event), { signal });
    window.visualViewport?.addEventListener("resize", () => this.place(), { signal });
    window.visualViewport?.addEventListener("scroll", () => this.place(), { signal });
    window.addEventListener("resize", () => this.place(), { signal });
    if (document.activeElement === this.input) void this.prefetch();
  }

  disconnectedCallback() {
    this.close();
    window.clearTimeout(this.busyTimer);
    this.ac?.abort();
    this.ac = null;
  }

  onInput(event) {
    if (this.applying) return;
    if (this.shown) {
      this.sync();
      return;
    }
    if (event.inputType !== "insertText" && event.inputType !== "insertCompositionText") return;
    const { value, selectionStart: caret, selectionEnd } = this.input;
    if (caret !== 1 || selectionEnd !== 1 || value[0] !== "/") return;
    if (value.length > 1 && !/\s/.test(value[1])) return;
    this.open();
  }

  open() {
    if (!this.ac || this.shown || this.input.disabled) return;
    this.form.querySelector("dc-file-mention")?.close?.();
    this.form.querySelector("dc-template-picker")?.close?.();
    this.shown = true;
    this.query = null;
    this.pendingPick = false;
    if (this.skills === null) this.failed = "";
    this.panel.hidden = false;
    this.input.setAttribute("aria-controls", this.list.id);
    this.input.setAttribute("aria-autocomplete", "list");
    void this.pullSkills(true);
    this.sync(true);
  }

  close() {
    if (!this.ac || !this.shown) return;
    this.shown = false;
    this.query = null;
    this.index = -1;
    this.pendingPick = false;
    this.settle();
    this.panel.hidden = true;
    this.list.replaceChildren();
    this.input.removeAttribute("aria-activedescendant");
    this.input.removeAttribute("aria-controls");
    this.input.removeAttribute("aria-autocomplete");
  }

  token() {
    const { value, selectionStart: caret, selectionEnd } = this.input;
    if (caret !== selectionEnd || caret < 1 || value[0] !== "/") return null;
    const query = value.slice(1, caret);
    return /[\s/]/.test(query) ? null : query;
  }

  tokenEnd() {
    const value = this.input.value;
    const space = value.search(/\s/);
    return space < 0 ? value.length : space;
  }

  rows() {
    return Array.from(this.list.querySelectorAll('[role="option"]'));
  }

  sync(force = false, keep = "") {
    if (!this.shown) return;
    const query = this.token();
    if (query === null) {
      this.close();
      return;
    }
    this.place();
    if (!force && query === this.query) return;
    if (query !== this.query) this.pendingPick = false;
    this.query = query;
    this.render(keep);
  }

  note(text) {
    const note = this.noteTemplate.content.firstElementChild.cloneNode(true);
    note.textContent = text;
    this.list.replaceChildren(note);
    this.mark(-1);
  }

  render(keep = "") {
    if (!this.shown) return;
    if (this.skills === null) {
      this.count.textContent = "";
      this.note(this.failed || "Loading skills…");
      return;
    }
    if (!this.skills.length) {
      this.pendingPick = false;
      this.count.textContent = plural(0, "skill", "skills");
      this.note("No skills for this coder.");
      return;
    }
    const query = this.query || "";
    const shown = rankSkills(this.skills, query);
    this.count.textContent = plural(shown.length, "skill", "skills");
    if (!shown.length) {
      this.pendingPick = false;
      this.note(`No skill matches “${query}”.`);
      return;
    }
    const rows = shown.map((skill, i) => this.skillRow(skill, query, i));
    this.list.replaceChildren(...rows);
    const at = keep ? rows.findIndex((row) => row.dataset.skillName === keep) : -1;
    this.mark(Math.max(at, 0), true);
    if (this.pendingPick) {
      this.pendingPick = false;
      this.pick(rows[this.index] || rows[0]);
    }
  }

  skillRow(skill, query, index) {
    const row = this.rowTemplate.content.firstElementChild.cloneNode(true);
    row.id = `${this.list.id}-option-${index}`;
    row.dataset.skillName = skill.name;
    row.title = skill.description ? `/${skill.name}: ${skill.description}` : `/${skill.name}`;
    const nameEl = row.querySelector("[data-skill-name]");
    const descEl = row.querySelector("[data-skill-desc]");
    nameEl.textContent = `/${skill.name}`;
    descEl.textContent = skill.description;
    descEl.hidden = !skill.description;
    if (query) {
      markText(nameEl, query);
      if (skill.description) markText(descEl, query);
    }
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
    if (!row) {
      this.input.removeAttribute("aria-activedescendant");
      return;
    }
    this.input.setAttribute("aria-activedescendant", row.id);
    if (!reveal) return;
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

  waiting() {
    return this.skills === null && !!this.loading;
  }

  onKeydown(event) {
    if (!this.shown || event.target !== this.input) return;
    if (event.isComposing || event.keyCode === 229 || event.altKey || event.ctrlKey || event.metaKey) return;
    const consume = () => {
      event.preventDefault();
      event.stopPropagation();
    };
    switch (event.key) {
      case "Escape":
        consume();
        this.close();
        return;
      case "ArrowDown":
      case "ArrowUp":
        if (!this.rows().length) return;
        consume();
        this.move(event.key === "ArrowDown" ? 1 : -1);
        return;
      case "Enter":
      case "Tab":
        if (event.shiftKey) return;
        if (this.waiting()) {
          consume();
          this.pendingPick = true;
          return;
        }
        if (!this.rows().length) {
          if (event.key === "Tab") consume();
          return;
        }
        consume();
        this.pick(this.rows()[this.index] || this.rows()[0]);
        return;
      default:
    }
  }

  onClick(event) {
    const row = event.target.closest('[role="option"]');
    if (row && this.list.contains(row)) this.pick(row);
  }

  onPointer(event) {
    const row = event.target.closest('[role="option"]');
    if (!row) return;
    const at = this.rows().indexOf(row);
    if (at >= 0 && at !== this.index) this.mark(at);
  }

  pick(row) {
    if (!row || !this.shown) return;
    const name = row.dataset.skillName;
    if (!name) return;
    const end = this.tokenEnd();
    const next = this.input.value.charAt(end);
    const insertion = next && /\s/.test(next) ? `/${name}` : `/${name} `;
    this.close();
    this.replace(0, end, insertion);
  }

  replace(start, end, text) {
    this.applying = true;
    try {
      if (document.activeElement !== this.input) this.input.focus({ preventScroll: true });
      this.input.setSelectionRange(start, end);
      if (!document.execCommand("insertText", false, text)) {
        this.input.setRangeText(text, start, end, "end");
        this.input.dispatchEvent(new Event("input", { bubbles: true }));
      }
    } finally {
      this.applying = false;
    }
  }

  place() {
    if (!this.shown) return;
    const bound = this.getAttribute("bound") ? this.closest(this.getAttribute("bound")) : null;
    placePopup(this.panel, { form: this.form, input: this.input, bound });
  }

  armBusy() {
    if (!this.shown || !this.busy) return;
    this.list.setAttribute("aria-busy", "true");
    window.clearTimeout(this.busyTimer);
    this.busyTimer = window.setTimeout(() => {
      if (this.shown && this.list.getAttribute("aria-busy") === "true") this.busy.hidden = false;
    }, BUSY_DELAY_MS);
  }

  settle() {
    window.clearTimeout(this.busyTimer);
    this.busyTimer = 0;
    if (this.busy) this.busy.hidden = true;
    this.list.removeAttribute("aria-busy");
  }

  prefetch() {
    if (this.skills !== null || this.loading) return this.loading || Promise.resolve();
    return this.pullSkills(false);
  }

  pullSkills(fromOpen = false) {
    if (fromOpen && this.shown) this.armBusy();
    if (this.loading) {
      this.stale = true;
      return this.loading;
    }
    this.loading = this.fetchSkills().finally(() => {
      this.loading = null;
      if (!this.ac) return;
      if (!this.stale) {
        this.settle();
        return;
      }
      this.stale = false;
      if (this.shown) void this.pullSkills(true);
      else this.settle();
    });
    return this.loading;
  }

  async fetchSkills() {
    const url = this.getAttribute("skills-url");
    if (!url) return;
    let data;
    try {
      data = await getJSON(url, { signal: this.ac?.signal });
    } catch (error) {
      if (!this.ac || this.ac.signal.aborted) return;
      this.pendingPick = false;
      this.failed = error?.status && error.status !== 404 && error.message && error.message !== "Request failed."
        ? error.message
        : "The skills could not be loaded.";
      if (error.status === 403 || error.status === 404) this.skills = null;
      if (this.shown && this.skills === null) this.render("");
      return;
    }
    if (!this.ac || this.ac.signal.aborted) return;
    this.failed = "";
    const fresh = normalizeSkills(data);
    const same = this.skills !== null && JSON.stringify(fresh) === JSON.stringify(this.skills);
    const selected = this.shown ? this.rows()[this.index]?.dataset.skillName || "" : "";
    this.skills = fresh;
    if (this.shown && !same) this.render(selected);
  }
}

customElements.define("dc-skill-mention", SkillMention);
