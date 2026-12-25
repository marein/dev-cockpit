import { areaKey, keepCtxScroll } from "@dc/ctx";
import { syncAnimations } from "@dc/dom";
import { onServerEvent } from "@dc/events";
import { matchesTokens } from "@dc/filter";
import { appPath, getJSON, pagePath } from "@dc/http";
import * as projectSort from "@dc/project-sort";
import { get, set } from "@dc/store";
import { narrow, swapBar, tagFilter } from "@dc/tags";

const TITLES = { projects: "Projects", terminals: "Terminals", settings: "Settings", docs: "Docs", assistants: "Assistants", triggers: "Global triggers", cockpit: "Cockpit", news: "Notifications" };
const SORT_LABELS = { alpha: "Name", active: "Active first", recent: "Recently used" };
// A list's filter text is remembered per area, like the column's width and
// scroll: on a phone the filter is the only way to shorten a list, and the
// assistants' filter also searches on a desktop. Under a key of its own: the
// projects page filters its cards through a field of its own, the column's
// index and the page's board are two lists on one screen, and one writing the
// other's memory would move a filter nobody typed there.

class CtxSheet extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.panel = this.querySelector("[data-ctx-sheet-panel]");
    this.area = "";
    this.addEventListener("click", (event) => {
      if (event.target === this) {
        this.close();
        return;
      }
      if (event.defaultPrevented) return;
      const target = event.target instanceof Element ? event.target : null;
      if (!target) return;
      if (target.closest("[data-ctx-sheet-retry]")) {
        event.preventDefault();
        void this.load(this.area, true);
        return;
      }
      if (target.closest("[data-dc-focus='work']") || target.closest("a[href]")) {
        window.setTimeout(() => this.close(), 0);
      }
    }, { signal });
    document.addEventListener("pointerdown", () => { this.byKey = false; }, { signal, capture: true });
    document.addEventListener("keydown", () => { this.byKey = true; }, { signal, capture: true });
    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && !this.hidden) this.close();
    }, { signal });
    window.addEventListener("dc:navigated", () => this.close(), { signal });
    document.addEventListener("show.bs.modal", () => this.close(), { signal });
    document.addEventListener("show.bs.offcanvas", () => this.close(), { signal });
    onServerEvent("projects", () => this.refreshIf("projects"), { signal });
    onServerEvent("terminals", () => this.refreshIf("projects"), { signal });
    onServerEvent("docker", () => this.refreshIf("projects"), { signal });
    const column = document.querySelector(".dc-app > .dc-ctx");
    if (column?.querySelector(".dc-ctx-filter:not(.d-lg-none) [data-ctx-filter]")) filterRows(column, column.parentElement.dataset.area, signal);
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.filterAc?.abort();
  }

  refreshIf(area) {
    if (!this.hidden && this.area === area) void this.load(area, false);
  }

  // open shows the area's column. The dialog takes the area's name and the
  // focus, so a screen reader hears what opened and the keys act inside it;
  // the control that opened it gets the focus back on close. A sheet opened
  // from inside the sheet (Cockpit's Show all) keeps the first opener.
  async open(area, opener) {
    if (!area) return;
    if (this.hidden) {
      const active = opener || document.activeElement;
      this.opener = active instanceof HTMLElement && active !== document.body ? active : null;
    }
    this.area = area;
    this.dataset.area = area;
    this.panel.setAttribute("aria-label", TITLES[area] || "List");
    this.panel.tabIndex = -1;
    this.hidden = false;
    document.body.classList.add("dc-sheet-open");
    this.panel.focus({ preventScroll: true });
    await this.load(area, true);
  }

  close() {
    if (this.hidden) return;
    const inside = this.contains(document.activeElement) || document.activeElement === document.body;
    this.hidden = true;
    this.area = "";
    delete this.dataset.area;
    this.applyFilter = null;
    this.panel.replaceChildren();
    document.body.classList.remove("dc-sheet-open");
    const opener = this.opener;
    this.opener = null;
    if (inside && opener && opener.isConnected) {
      // Focus a script gives back reads as keyboard focus in WebKit after a
      // touch, so the ring waits for a key.
      if (!this.byKey) {
        opener.dataset.dcQuietFocus = "";
        opener.addEventListener("blur", () => delete opener.dataset.dcQuietFocus, { once: true });
      }
      opener.focus({ preventScroll: true });
    }
  }

  async load(area, fresh) {
    const path = pagePath() + window.location.search;
    const token = (this.loadToken = (this.loadToken || 0) + 1);
    const live = () => this.loadToken === token && this.area === area && !this.hidden;
    const spinner = fresh ? window.setTimeout(() => { if (live()) this.panel.replaceChildren(this.placeholder(area, "loading")); }, 150) : 0;
    let doc = null;
    try {
      const response = await fetch(appPath(`/ctx/${encodeURIComponent(area)}?path=${encodeURIComponent(path)}`), { credentials: "same-origin", headers: { Accept: "text/html" } });
      if (!response.ok) throw new Error(`The list answered ${response.status}`);
      doc = new DOMParser().parseFromString(await response.text(), "text/html");
      // A list that fills in after the open would push the rows below it, so
      // its data comes with the column and fails with it.
      const wait = doc.querySelector(".dc-ctx [data-ctx-sheet-wait]");
      if (wait) wait.seed = await getJSON(wait.getAttribute("list-url"));
    } catch (error) {
      void error;
      window.clearTimeout(spinner);
      if (live() && (fresh || !this.panel.querySelector(".dc-ctx:not([data-ctx-sheet-placeholder])"))) {
        this.panel.replaceChildren(this.placeholder(area, "error"));
      }
      return;
    }
    window.clearTimeout(spinner);
    const column = doc.querySelector(".dc-ctx");
    if (!column || !live()) return;
    const back = column.querySelector(".dc-work-toggle");
    if (back) {
      back.classList.add("dc-sheet-close");
      back.setAttribute("aria-label", "Close");
      back.setAttribute("title", "Close");
      const icon = back.querySelector(".ti");
      if (icon) icon.className = "ti ti-x";
    }
    const current = this.panel.querySelector(".dc-ctx:not([data-ctx-sheet-placeholder])");
    let upgraded = Promise.resolve();
    if (fresh || !current) {
      this.panel.replaceChildren(document.adoptNode(column));
      upgraded = window.app?.loadElements?.(this.panel) ?? upgraded;
    } else {
      const body = current.querySelector(".dc-ctx-body");
      const freshBody = column.querySelector(".dc-ctx-body");
      if (body && freshBody && body.innerHTML !== freshBody.innerHTML) {
        const top = body.scrollTop;
        body.replaceChildren(...freshBody.childNodes);
        body.scrollTop = top;
        window.app?.loadElements?.(body);
      }
      if (swapBar(current.querySelector("[data-tag-bar]"), column.querySelector("[data-tag-bar]"))) this.tags?.observe();
    }
    this.decorate();
    if (fresh || !current) {
      this.panel.querySelector("terminal-tabs")?.revealActive?.(true);
      this.panel.querySelector("dc-assistant-list")?.revealActive?.(true);
      const row = this.panel.querySelector("[data-cockpit-section=settings] .list-group-item.active");
      if (row) void upgraded.then(() => row.scrollIntoView({ block: "center" }));
      const body = column.hasAttribute("data-ctx-keep-scroll") ? column.querySelector(".dc-ctx-body") : null;
      if (body) keepCtxScroll(body, area);
    }
    if (fresh && !this.panel.contains(document.activeElement)) this.panel.focus({ preventScroll: true });
    document.dispatchEvent(new CustomEvent("dc:rendered", { detail: { root: this.panel } }));
    syncAnimations(this.panel);
  }

  placeholder(area, kind) {
    const column = document.createElement("div");
    column.className = "dc-ctx";
    column.dataset.ctxSheetPlaceholder = kind;
    const body = kind === "loading"
      ? '<div class="spinner-border text-secondary" role="status" aria-label="Loading the list"></div>'
      : '<div class="text-secondary" data-ctx-sheet-error>The list could not be loaded.</div><button type="button" class="btn" data-ctx-sheet-retry><i class="ti ti-refresh me-1" aria-hidden="true"></i>Try again</button>';
    column.innerHTML = '<div class="dc-ctx-head"><button type="button" class="btn btn-icon btn-ghost-secondary dc-work-toggle dc-sheet-close" data-dc-focus="work" aria-label="Close" title="Close"><i class="ti ti-x" aria-hidden="true"></i></button><h1 class="dc-ctx-title">'
      + (TITLES[area] || "List") + '</h1></div><div class="dc-ctx-body d-flex flex-column align-items-center justify-content-center gap-3 p-4">' + body + "</div>";
    return column;
  }

  decorate() {
    const column = this.panel.querySelector(".dc-ctx:not([data-ctx-sheet-placeholder])");
    if (!column) return;
    const index = column.querySelector("[data-project-index]");
    if (index) {
      projectSort.sort(index, projectSort.mode(), projectSort.INDEX);
      const options = Array.from(column.querySelectorAll("[data-ctx-sort-option]"));
      const mark = (mode) => options.forEach((opt) => opt.classList.toggle("active", opt.dataset.ctxSortOption === mode));
      mark(projectSort.mode());
      if (!column.dataset.ctxSortWired) {
        column.dataset.ctxSortWired = "1";
        for (const opt of options) {
          opt.addEventListener("click", () => {
            const mode = opt.dataset.ctxSortOption;
            projectSort.setMode(mode);
            const list = this.panel.querySelector("[data-project-index]");
            if (list) projectSort.sort(list, mode, projectSort.INDEX);
            mark(mode);
            const toggle = column.querySelector("[data-ctx-sort-toggle]");
            if (toggle) toggle.setAttribute("title", `Sort projects: ${SORT_LABELS[mode] || mode}`);
          });
        }
      }
    }
    const input = column.querySelector("[data-ctx-filter]");
    if (!input) this.applyFilter = null;
    if (input && !column.dataset.ctxFilterWired) {
      column.dataset.ctxFilterWired = "1";
      this.filterAc?.abort();
      this.filterAc = new AbortController();
      ({ apply: this.applyFilter, tags: this.tags } = filterRows(column, this.area, this.filterAc.signal));
    }
    if (this.applyFilter) this.applyFilter();
  }
}

// The sheet's column and a page's column that keeps its filter on a desktop
// filter alike. Restoring the remembered text and emptying the field dispatch
// an input event, so every listener of the field sees them as typing. Only an
// input writes the memory: on a phone the page's column stays out of sight
// with the text it loaded with, and redrawing its rows must not write that
// text back.
function filterRows(column, area, signal) {
  const input = column.querySelector("[data-ctx-filter]");
  const shared = Boolean(column.querySelector("[data-project-index]"));
  const key = areaKey("filter", area);
  const clear = column.querySelector("[data-ctx-filter-clear]");
  const tags = shared ? tagFilter(column, areaKey("tags", area), () => apply(), signal) : null;
  // A worktree carries no tags and stands with its main project, so a
  // picked tag hides it and the count takes it as part of its main.
  const mainOf = (row) => {
    const of = row.dataset.indexWorktreeOf;
    return of ? column.querySelector(`[data-project-index] [data-index-project="${CSS.escape(of)}"]`) : null;
  };
  const apply = () => {
    const query = input.value.trim();
    const keys = tags ? tags.picked() : [];
    if (clear) clear.classList.toggle("d-none", query === "" && keys.length === 0);
    const rows = Array.from(column.querySelectorAll("[data-project-index] .list-group-item, .terminal-tabs-strip .terminal-tab, .terminal-tabs-strip .terminal-tab-member, [data-assistant-body] [data-assistant-instance]"));
    const text = (row) => query === "" || matchesTokens(shared
      ? `${row.dataset.indexProject || ""} ${row.dataset.indexWorktreeOf || ""} ${row.dataset.indexTags || ""}`
      : (row.textContent || ""), query);
    const { hits, counts, left, total } = narrow(rows, {
      mainOf: shared ? mainOf : () => null,
      matches: (row) => text(row) && (keys.length === 0 || !row.dataset.indexWorktreeOf),
      keys,
    });
    for (const row of rows) row.classList.toggle("d-none", !hits.has(row));
    tags?.show({ keys, counts, left, total, filtering: query !== "" || keys.length > 0 });
    syncAnimations(column);
  };
  const typed = (value) => { input.value = value; input.dispatchEvent(new Event("input")); };
  input.addEventListener("input", () => { set(key, input.value); apply(); });
  clear?.addEventListener("click", () => { tags?.clear(); typed(""); input.focus(); });
  input.addEventListener("keydown", (event) => { if (event.key === "Escape" && input.value) { event.stopPropagation(); typed(""); } });
  const body = column.querySelector(".dc-ctx-body");
  if (body) new MutationObserver(() => { if (input.value || tags) apply(); }).observe(body, { childList: true, subtree: true });
  typed(get(key, ""));
  return { apply, tags };
}

customElements.define("dc-ctx-sheet", CtxSheet);
