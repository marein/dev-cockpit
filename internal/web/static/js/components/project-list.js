import * as store from "@dc/store";
import * as projectSort from "@dc/project-sort";
import * as projectActions from "@dc/project-actions";
import { confirm, confirmForm } from "@dc/dialog";
import { flash, syncAnimations } from "@dc/dom";
import { heldProjects } from "@dc/editor-root";
import { missedServerEvent, onServerEvent } from "@dc/events";
import { matchesTokens } from "@dc/filter";
import { applyFold } from "@dc/fold";
import { PULL } from "@dc/http";
import { menuJustClosed, openMenu, wireRowMenus } from "@dc/contextmenu";
import { inactiveCoderRenameItem, renameCoder, renameShell } from "@dc/rename";
import { notifyError } from "@dc/toast";
import { releaseCoder, steerCoder, steeredByItem } from "@dc/steer";
import { narrow, swapBar, tagFilter } from "@dc/tags";

const FILTER_KEY = "dc-project-filter";
const TAGS_KEY = "dc-project-tag-filter";
const GROUPS_KEY = "dc-project-worktrees-open";
const CHIP_LIMIT = 8;
// tagLineShape is what a row's tag line shows, apart from what the page did to
// it since, the fold and the pressed tags.
function tagLineShape(line) {
  const chips = Array.from(line.querySelectorAll("[data-tag-toggle]"), (chip) => `${chip.dataset.tagToggle}:${chip.className.replace(/\s*d-none/, "")}:${chip.textContent}`);
  return `${chips.join("|")}|${line.querySelector("[data-project-tags-edit]")?.outerHTML}`;
}
function filterHaystack(card) {
  return [card.dataset.projectName, card.dataset.projectWorktreeOf, card.dataset.projectTags].filter(Boolean).join(" ");
}

// What each chip row calls the things it hides, for the fold toggle's label.
const CHIP_WORDS = {
  terminals: { more: (count) => `Show ${count} more sessions`, fewer: "Show fewer sessions" },
  docker: { more: (count) => `Show ${count} more containers`, fewer: "Show fewer containers" },
  tags: { more: (count) => `Show ${count} more tags`, fewer: "Show fewer tags" },
};
const FOLD_CLASS = { tags: "dc-tag dc-tag-add" };

// Owns the projects page interactivity: a frontend-only filter over names and
// tag names plus the tag filter (@dc/tags), which a link to /projects?tag=<id>
// sets to that one tag, the sort switcher, the chip fold,
// the chip context menu, and the in place Stop/Delete on the session chips.
// Filter and sort persist to localStorage so they survive reloads, tabs and
// restarts. Filtering only hides rows; sorting reorders them; the two are
// orthogonal. The sort order is shared with the quick nav through
// @dc/project-sort (same key and comparator). The text filter unfolds the
// worktrees it matches, a worktree matching its main's tag names too. The tag
// filter picks main projects and leaves their worktrees folded as they are:
// a worktree carries no tags and stays with its main.
class ProjectList extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.inFlight = false;
    this.dirty = false;
    this.chipsShown = new WeakMap();
    this.refreshWhole = false;
    this.tags = tagFilter(this, TAGS_KEY, () => this.applyFilter?.(), this.ac.signal);
    this.setupSort();
    this.setupFilter();
    this.revealAlerts();
    this.querySelectorAll("[data-sessions-body]").forEach((body) => this.showChips(body));
    this.rows().forEach((row) => this.foldTags(row));
    this.setupReveal();
    this.addEventListener("submit", (event) => this.onAjaxSubmit(event), { signal: this.ac.signal });
    this.addEventListener("click", (event) => {
      const groupToggle = event.target.closest("[data-worktrees-toggle]");
      if (groupToggle && this.contains(groupToggle)) {
        event.preventDefault();
        const row = groupToggle.closest("[data-project-name]");
        if (row) this.setGroupOpen(row.dataset.projectName, !row.hasAttribute("data-worktrees-open"));
        return;
      }
      const logsBtn = event.target.closest("[data-docker-logs]");
      if (logsBtn && this.contains(logsBtn)) {
        const chip = logsBtn.closest("[data-chip]");
        if (!chip) return;
        event.preventDefault();
        void this.openLogTerminal(chip.dataset.chipId, chip.dataset.chipName || "");
        return;
      }
      const composeBtn = event.target.closest("[data-docker-project-menu]");
      if (composeBtn && this.contains(composeBtn)) {
        event.preventDefault();
        if (menuJustClosed()) return;
        this.openComposeMenu(composeBtn);
        return;
      }
      const gitBtn = event.target.closest("[data-git-project-menu]");
      if (gitBtn && this.contains(gitBtn)) {
        event.preventDefault();
        if (menuJustClosed()) return;
        this.openGitMenu(gitBtn);
        return;
      }
      const main = event.target.closest("[data-chip-main-menu]");
      if (!main || !this.contains(main)) return;
      const chip = main.closest("[data-chip]");
      if (!chip) return;
      event.preventDefault();
      if (menuJustClosed()) return;
      if (chip.dataset.chipKind === "docker" && chip.dataset.dockerRunning === "1") {
        void this.openContainerShell({ id: chip.dataset.chipId, name: chip.dataset.chipName || "" }, "shell");
        return;
      }
      const rect = main.getBoundingClientRect();
      this.openChipMenu(chip, Math.round(rect.left), Math.round(rect.bottom));
    }, { signal: this.ac.signal });
    wireRowMenus(this, "[data-chip]", (chip, x, y) => {
      if (!chip) return false;
      this.openChipMenu(chip, x, y);
      return true;
    }, { signal: this.ac.signal });
    // A coder or shell started, stopped, was renamed or reordered somewhere: pull
    // a fresh /projects render and swap the affected chip lists in place, so the
    // start page tracks the tab strip live without disturbing unfolded chips, the
    // filter or the scroll. A project-less event (reorder, connect snapshot)
    // touches every project.
    onServerEvent("terminals", (event) => this.applyTerminals(event.detail), { signal: this.ac.signal });
    // Projects are also created and removed through the assistant's local API
    // path. The server only signals the change; this client pulls its own
    // server-rendered list, preserving its local filter and sort preferences.
    onServerEvent("projects", () => this.refreshProjectList(), { signal: this.ac.signal });
    document.addEventListener("dc:rendered", (event) => {
      const index = event.detail?.root?.querySelector?.("[data-project-index]");
      if (index) projectSort.sort(index, projectSort.mode(), projectSort.INDEX);
      if (index) syncAnimations(index);
    }, { signal: this.ac.signal });
    onServerEvent("docker", () => this.refreshProjects(null), { signal: this.ac.signal });
    // The forge badge stands in the row's title line, which the section swap
    // carries.
    onServerEvent("forge", (event) => this.refreshProjects(event.detail?.project ? [event.detail.project] : null), { signal: this.ac.signal });
    // Only Getting started depends on the assistants, and they signal often.
    const gettingStarted = () => this.querySelector("[data-getting-started]");
    onServerEvent("assistant", () => { if (gettingStarted()) this.refreshProjects(null); }, { signal: this.ac.signal });
    // This module often loads after the connect snapshot and after a project
    // made meanwhile, signals no listener heard. A deleted project the device
    // still keeps something of pulls too, only the pulled list forgets it.
    if (missedServerEvent("projects") || heldProjects()(this.dataset.projectEntries).length) this.refreshProjectList();
    else if (missedServerEvent("terminals") || missedServerEvent("docker") || missedServerEvent("forge") || (gettingStarted() && missedServerEvent("assistant"))) this.refreshProjects(null);
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  setupReveal() {
    const reveal = () => this.revealHashTarget();
    reveal();
    window.addEventListener("dc:navigated", reveal, { signal: this.ac.signal });
    window.addEventListener("hashchange", reveal, { signal: this.ac.signal });
    this.followTagLink();
    window.addEventListener("dc:navigated", () => this.followTagLink(), { signal: this.ac.signal });
  }

  // A link to /projects?tag=<id> shows the projects carrying that tag: the
  // pick replaces the filters, and the address loses the query, so a reload
  // keeps whatever the filter is by then.
  followTagLink() {
    const url = new URL(window.location.href);
    const tags = url.searchParams.getAll("tag").filter(Boolean);
    if (tags.length === 0 || !this.clearFilters) return;
    this.clearFilters();
    store.setJSON(TAGS_KEY, tags);
    this.applyFilter();
    url.searchParams.delete("tag");
    history.replaceState(history.state, "", url.pathname + url.search + url.hash);
  }

  revealHashTarget() {
    if (!location.hash.startsWith("#project-")) return;
    const row = document.getElementById(location.hash.slice(1));
    if (!row || !this.contains(row)) return;
    if (row.classList.contains("d-none")) this.clearFilters?.();
    const main = this.mainRowOf(row);
    if (main && row.hidden) this.setGroupOpen(main.dataset.projectName, true);
    this.reveal(row);
  }

  rows() {
    return Array.from(this.querySelectorAll(".projects-card [data-project-name]"));
  }

  mainRowOf(row) {
    const of = row.dataset.projectWorktreeOf;
    if (!of || of === row.dataset.projectName) return null;
    const main = this.querySelector(`.projects-card #${CSS.escape("project-" + of)}`);
    if (!main || main.dataset.projectWorktreeOf) return null;
    return main;
  }

  openGroups() {
    const stored = store.getJSON(GROUPS_KEY, []);
    return new Set(Array.isArray(stored) ? stored.filter((name) => typeof name === "string") : []);
  }

  setGroupOpen(name, open) {
    const groups = this.openGroups();
    if (open) groups.add(name);
    else groups.delete(name);
    store.setJSON(GROUPS_KEY, Array.from(groups));
    this.applyGroups();
  }

  applyGroups() {
    const open = this.openGroups();
    const filtering = this.filterActive === true;
    this.rows().forEach((row) => {
      const main = this.mainRowOf(row);
      if (main) row.hidden = !(filtering || open.has(main.dataset.projectName));
      const toggle = row.querySelector("[data-worktrees-toggle]");
      if (!toggle) return;
      const isOpen = open.has(row.dataset.projectName);
      row.toggleAttribute("data-worktrees-open", isOpen);
      toggle.setAttribute("aria-expanded", isOpen ? "true" : "false");
      const label = `${isOpen ? "Hide" : "Show"} its ${toggle.dataset.worktreesToggle}`;
      toggle.setAttribute("title", label);
      toggle.setAttribute("aria-label", label);
    });
  }

  revealAlerts(rows = this.rows()) {
    rows.forEach((row) => {
      if (!row.querySelector(":scope > .alert, :scope > [data-project-delete-failed] > .alert")) return;
      const main = this.mainRowOf(row);
      if (main && !this.openGroups().has(main.dataset.projectName)) this.setGroupOpen(main.dataset.projectName, true);
    });
  }

  staticMeta(meta) {
    const clone = meta.cloneNode(true);
    const toggle = clone.querySelector("[data-worktrees-toggle]");
    if (toggle) {
      toggle.setAttribute("aria-expanded", "false");
      toggle.setAttribute("title", `Show its ${toggle.dataset.worktreesToggle}`);
      toggle.setAttribute("aria-label", `Show its ${toggle.dataset.worktreesToggle}`);
    }
    return clone.outerHTML;
  }

  reveal(row) {
    row.scrollIntoView({ block: "center" });
    flash(row, this.ac?.signal);
  }

  // Stop/Delete chip forms and project deletion act in place.
  async onAjaxSubmit(event) {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    const deleteProject = form.dataset.projectDelete !== undefined;
    if (!deleteProject && form.dataset.ajaxRefresh === undefined) return;
    event.preventDefault();
    event.stopPropagation();
    const chip = form.closest("[data-chip]");
    if (form.dataset.inactiveCoder) {
      const button = form.querySelector("button");
      await projectActions.deleteInactiveCoder(form.dataset.inactiveCoder, form.dataset.inactiveCoderName || "", (on) => this.markChipBusy(chip, button, on));
      return;
    }
    if (form.dataset.confirm && !(await confirmForm(form))) return;
    if (deleteProject) {
      await this.deleteProject(form);
      return;
    }
    if (chip) await this.actOnChip(chip, form.action, form.querySelector("button"));
  }

  // The deletion itself is @dc/project-actions', shared with the index row's
  // menu; the toast says what was started or done.
  async deleteProject(form) {
    const name = new FormData(form).get("project");
    if (typeof name !== "string" || !name) {
      notifyError("Could not delete the project.");
      return;
    }
    if (await projectActions.deleteProject(name)) this.refreshProjectList();
  }

  // The chip actions, offered on right click and on touch long press through
  // the shared wireRowMenus gesture, plus rename.
  openChipMenu(chip, x, y) {
    if (chip.dataset.chipKind === "docker") {
      this.openDockerMenu(chip, x, y);
      return;
    }
    const main = chip.querySelector("[data-chip-main]");
    const mainForm = chip.querySelector("[data-chip-main-form]");
    const xForm = chip.querySelector("[data-chip-x]");
    const items = [];
    if (main) items.push({ label: "Attach", icon: "ti-plug-connected", href: main.getAttribute("href") });
    if (mainForm) items.push({ label: "Resume", icon: "ti-player-play", action: () => mainForm.requestSubmit() });
    if (chip.dataset.chipKind === "shell" && chip.dataset.chipId) {
      items.push({ label: "Rename", icon: "ti-pencil", action: () => void this.renameShellChip(chip) });
    }
    if (chip.dataset.chipKind === "coder" && chip.dataset.chipRenames) {
      items.push(main
        ? {
          label: "Rename",
          icon: "ti-pencil",
          action: () => void renameCoder(chip.dataset.chipId, chip.dataset.chipName || "", {
            mode: chip.dataset.chipRenames,
            label: chip.dataset.chipCoderLabel,
          }),
        }
        : inactiveCoderRenameItem);
    }
    if (chip.dataset.chipKind === "coder" && chip.dataset.chipId && main) {
      items.push(steeredByItem(chip), chip.dataset.chipSteered
        ? {
          label: "Release",
          icon: "ti-steering-wheel-off",
          purple: true,
          action: () => void releaseCoder({ terminal: chip.dataset.chipId, name: chip.dataset.chipName || "" }),
        }
        : {
          label: "Steer",
          icon: "ti-steering-wheel",
          purple: true,
          action: () => void steerCoder({
            terminal: chip.dataset.chipId,
            name: chip.dataset.chipName || "",
            prefill: chip.dataset.chipSteerPrefill || "",
          }),
        });
    }
    if (xForm) {
      items.push({ divider: true });
      const stop = xForm.action.endsWith("/stop");
      items.push({
        label: xForm.dataset.confirmButton || "Delete",
        icon: stop ? "ti-player-stop" : "ti-trash",
        danger: !stop,
        warn: stop,
        action: () => xForm.requestSubmit(),
      });
      // A running coder only offers stop on its chip, delete lives here.
      if (stop && chip.dataset.chipKind === "coder" && chip.dataset.chipId) {
        items.push({
          label: "Delete",
          icon: "ti-trash",
          danger: true,
          action: () => void this.deleteCoder(chip),
        });
      }
    }
    openMenu({ x, y, items, signal: this.ac.signal });
  }

  openDockerMenu(chip, x, y) {
    projectActions.openDockerMenu(chip, x, y, { signal: this.ac.signal });
  }

  // The project's menu says which container to reach, so one is reachable
  // without finding its chip first, plus the logs of the whole stack and the
  // compose actions. A container with several addresses drills in: the same
  // menu, at the same place, with that container's addresses and a way back.
  openComposeMenu(button) {
    projectActions.openComposeMenu(button, { section: button.closest("[id^='project-']"), signal: this.ac.signal });
  }

  openGitMenu(button) {
    projectActions.openGitMenu(button, { signal: this.ac.signal });
  }

  async openContainerShell(info, kind, filter) {
    await projectActions.openContainerShell(info, kind, filter);
  }

  async openLogTerminal(id, name) {
    await projectActions.openLogTerminal(id, name);
  }

  // The server stops the coder before it drops the conversation, so the chip
  // goes away in one request.
  async deleteCoder(chip) {
    const ok = await confirm({
      title: `Delete coder "${chip.dataset.chipName || ""}"?`,
      warning: "It is stopped first, its conversation cannot be resumed afterwards.",
      kind: "delete",
      confirmText: "Delete",
    });
    if (ok) await this.actOnChip(chip, `/coders/${chip.dataset.chipId}/delete`);
  }

  // A chip's Stop or Delete acts in place through @dc/project-actions. The row
  // itself is never replaced, which is what keeps the chip list unfolded.
  // Until the terminals event lands the chip wears the working ring and its
  // button is dead, so it does not read as a chip that ignored the click. A
  // refusal shows as a toast and leaves the chip as it was.
  async actOnChip(chip, action, button) {
    this.markChipBusy(chip, button, true);
    const done = await projectActions.actOnSession(action, { shell: chip.dataset.chipKind === "shell", name: chip.dataset.chipName || "" });
    if (!done) this.markChipBusy(chip, button, false);
  }

  markChipBusy(chip, button, on) {
    if (button) button.disabled = on;
    chip?.querySelector(".dc-term-icon")?.classList.toggle("working", on);
  }

  async renameShellChip(chip) {
    const name = await renameShell(chip.dataset.chipId, chip.dataset.chipName || "");
    if (!name) return;
    chip.dataset.chipName = name;
    const label = chip.querySelector(".project-chip-name");
    if (label) label.textContent = name;
  }

  // A project's chips stand in three rows, tags, terminals and containers, and
  // each one folds on its own: a project with a dozen containers must not push
  // its coders behind a "+N", and the other way round.
  foldChips(body) {
    body.querySelectorAll("[data-chip-fold]").forEach((fold) => this.foldRow(body, fold));
  }

  // The tag line stands outside the sessions body, its unfold flag on the row,
  // which no refresh replaces.
  foldTags(row) {
    const fold = row.querySelector(":scope > [data-tag-line] [data-chip-fold]");
    if (fold) this.foldRow(row, fold);
  }

  // Collapses one row to the first few entries behind a "+N" chip. The expanded
  // flag lives on the holder, the persistent [data-sessions-body] container or
  // the row, so it survives the live swaps that replace what is inside it. A running
  // terminal is never folded: the server renders the running ones first, so the
  // limit grows to their count and only inactive coders go behind the chip.
  foldRow(holder, fold) {
    const kind = fold.dataset.chipFold || "terminals";
    const words = CHIP_WORDS[kind] || CHIP_WORDS.terminals;
    const flag = `${kind}Expanded`;
    const expanded = holder.dataset[flag] === "1";
    const chips = Array.from(fold.querySelectorAll(":scope > [data-chip], :scope > [data-tag-toggle]"));
    const running = kind === "terminals" ? chips.filter((chip) => !chip.classList.contains("is-idle")).length : 0;
    const limit = Math.max(CHIP_LIMIT, running);
    applyFold(fold, {
      limit,
      items: chips,
      expanded,
      toggleAttr: "data-chips-toggle",
      toggleClass: FOLD_CLASS[kind] || "project-chip project-chip-more",
      label: (count) => `+${count}`,
      collapsedLabel: "Show less",
      signal: this.ac?.signal,
      onToggle: (event, next) => {
        holder.dataset[flag] = next ? "1" : "";
        this.foldRow(holder, fold);
      },
    });
    syncAnimations(fold);
    const toggle = fold.querySelector("[data-chips-toggle]");
    if (toggle) {
      const hidden = chips.length - limit;
      const label = expanded ? words.fewer : words.more(hidden);
      toggle.setAttribute("aria-label", label);
      toggle.setAttribute("title", label);
    }
  }

  // applyTerminals refreshes the affected project's chips, or every project when
  // the event names none (the connect snapshot).
  applyTerminals(detail) {
    this.refreshProjects(detail && detail.project ? [detail.project] : null);
  }

  // refreshProjects pulls a fresh /projects render and swaps the chip lists of
  // the named projects in place (all of them when names is null). The fetch is
  // this client's own, so the swapped-in forms already carry the right CSRF
  // token, and each chip list keeps its unfold: the flag sits on the container
  // that stays in the DOM.
  refreshProjects(names) {
    // Coalesce an event that lands during an in-flight fetch: re-run once it
    // settles (refreshing every project, a safe superset of any dropped scope).
    if (this.inFlight) {
      this.dirty = true;
      return;
    }
    this.dirty = false;
    this.inFlight = true;
    // A worktree's main wears its worktrees' state on the badge, so the main's
    // row refreshes along with the worktree the event names.
    const wanted = names && new Set(names.flatMap((n) => {
      const row = this.querySelector(`.projects-card #${CSS.escape("project-" + n)}`);
      const main = row && this.mainRowOf(row);
      return main ? [`project-${n}`, main.id] : [`project-${n}`];
    }));
    fetch("/projects", { credentials: "same-origin", headers: PULL })
      .then((response) => (response.ok ? response.text() : Promise.reject(new Error("refresh failed"))))
      .then((html) => this.applySections(new DOMParser().parseFromString(html, "text/html"), wanted))
      .catch(() => {})
      .finally(() => {
        this.inFlight = false;
        if (this.dirty) {
          const whole = this.refreshWhole;
          this.dirty = false;
          this.refreshWhole = false;
          if (whole) this.refreshProjectList();
          else this.refreshProjects(null);
        }
      });
  }

  // applySections swaps what a row carries without rebuilding the list: its chip
  // list, why its delete failed, its actions and its title line, for the named
  // rows or for all of them. The row itself stays in the DOM, which is what keeps
  // the unfold flag, the filter and the scroll where they were.
  applySections(doc, wanted) {
    // A navigation may have swapped this list away while the pull was in
    // flight; the fold wiring listens on a torn down element's gone signal.
    if (!this.ac || !this.isConnected) return;
    if (!doc.querySelector("[data-getting-started]")) this.querySelector("[data-getting-started]")?.remove();
    this.querySelectorAll("[data-sessions-body]").forEach((body) => {
      const section = body.closest("[id^='project-']");
      if (!section || (wanted && !wanted.has(section.id))) return;
      const fresh = doc.getElementById(section.id);
      const freshBody = fresh && fresh.querySelector("[data-sessions-body]");
      if (freshBody) this.swapChips(body, freshBody.innerHTML);
      if (!fresh) return;
      const freshFailed = fresh.querySelector(":scope > [data-project-delete-failed]");
      const failed = section.querySelector(":scope > [data-project-delete-failed]");
      if (freshFailed && failed && freshFailed.outerHTML !== failed.outerHTML) {
        failed.replaceWith(freshFailed);
        this.revealAlerts([section]);
      }
      // The row's actions are swapped whole: the compose button comes and goes
      // with the stacks, the delete form's confirm names the containers only
      // while there are any, and a deletion under way stands in their place.
      // Only when they really moved, though: a chip refresh is frequent, and
      // replacing the buttons under a finger that is already on one is churn
      // for nothing.
      const freshActions = fresh.querySelector(".btn-list");
      const actions = section.querySelector(".btn-list");
      if (freshActions && actions && freshActions.outerHTML !== actions.outerHTML) {
        actions.replaceWith(freshActions);
        syncAnimations(freshActions);
      }
      const freshMeta = fresh.querySelector("[data-project-meta]");
      const meta = section.querySelector("[data-project-meta]");
      if (freshMeta && meta && freshMeta.outerHTML !== this.staticMeta(meta)) {
        meta.replaceWith(freshMeta);
        syncAnimations(freshMeta);
      }
      // The tag line only when its tags changed, so a tag stays put under a
      // finger through the frequent chip refreshes.
      const freshLine = fresh.querySelector(":scope > [data-tag-line]");
      const line = section.querySelector(":scope > [data-tag-line]");
      if (freshLine && line && tagLineShape(freshLine) !== tagLineShape(line)) {
        line.replaceWith(freshLine);
        this.foldTags(section);
      }
    });
    if (swapBar(this.querySelector("[data-tag-bar]"), doc.querySelector("dc-project-list [data-tag-bar]"))) this.tags.observe();
    if (this.applyFilter) this.applyFilter();
    else this.applyGroups();
  }

  // sameRows reports whether a fresh render carries exactly the rows this list
  // shows, in the same order.
  sameRows(doc) {
    const ids = (root) => Array.from(root.querySelectorAll(".projects-card [id^='project-']")).map((row) => row.id).join(",");
    return ids(this) === ids(doc);
  }

  // A project create or delete changes the rows themselves, rather than merely a
  // row's sessions. Keep this element mounted so its one SSE subscription and
  // delegated chip actions survive while its inner server-rendered content swaps.
  refreshProjectList() {
    if (this.inFlight) {
      this.dirty = true;
      this.refreshWhole = true;
      return;
    }
    this.inFlight = true;
    const gone = heldProjects();
    fetch("/projects", { credentials: "same-origin", headers: PULL })
      .then((response) => (response.ok ? response.text() : Promise.reject(new Error("refresh failed"))))
      .then((html) => {
        // A navigation may have swapped this list away while the pull was in
        // flight; rebuilding a torn down element throws on its gone signal.
        if (!this.ac || !this.isConnected) return;
        const doc = new DOMParser().parseFromString(html, "text/html");
        const fresh = doc.querySelector("dc-project-list");
        if (!fresh) throw new Error("project list not found");
        for (const key of gone(fresh.dataset.projectEntries)) store.remove(key);
        // Every connect asks for this as well, the snapshot names the project
        // set so a row that came or went while the socket was down is not
        // missed. When the rows are the same, rebuilding them would throw away
        // the filter focus and the unfolded chips for nothing, so the rows keep
        // standing and only what they carry is swapped.
        if (this.sameRows(doc)) {
          this.applySections(doc, null);
          return;
        }
        const scroller = this.querySelector(".dc-work-body");
        const top = scroller ? scroller.scrollTop : 0;
        this.replaceChildren(...fresh.childNodes);
        const next = this.querySelector(".dc-work-body");
        if (next) next.scrollTop = top;
        window.app.loadElements(this);
        syncAnimations(this);
        this.querySelectorAll("[data-sessions-body]").forEach((body) => this.showChips(body));
        this.rows().forEach((row) => this.foldTags(row));
        this.tags.observe();
        this.setupSort();
        this.setupFilter();
        this.revealAlerts();
      })
      // A pull that did not land says nothing: it is a background sync like the
      // section refresh above, every connect asks for it again, and the next one
      // carries whatever this one missed.
      .catch(() => {})
      .finally(() => {
        this.inFlight = false;
        if (this.dirty) {
          const whole = this.refreshWhole;
          this.dirty = false;
          this.refreshWhole = false;
          if (whole) this.refreshProjectList();
          else this.refreshProjects(null);
        }
      });
  }

  // showChips takes a row's chips as the server rendered them, so the next
  // refresh knows whether they changed, and folds them.
  showChips(body) {
    this.chipsShown.set(body, body.innerHTML);
    this.foldChips(body);
  }

  // swapChips puts a fresh render's chips in place, only when the server's
  // markup for them changed since the last swap: a terminals event comes for
  // every session on the host, and replacing a row's chips, its +N among them,
  // under a finger for nothing is churn.
  swapChips(body, html) {
    if (this.chipsShown.get(body) === html) return;
    this.chipsShown.set(body, html);
    const template = document.createElement("template");
    template.innerHTML = html;
    body.replaceChildren(...template.content.childNodes);
    window.app.loadElements(body);
    syncAnimations(body);
    this.foldChips(body);
  }

  setupSort() {
    const options = Array.from(this.querySelectorAll("[data-project-sort-option]"));
    const list = this.querySelector(".projects-card .list-group");
    if (options.length === 0 || !list) {
      return;
    }
    const current = this.querySelector("[data-project-sort-current]");

    const apply = (mode) => {
      projectSort.sort(list, mode);
      const index = document.querySelector("[data-project-index]");
      if (index) projectSort.sort(index, mode, projectSort.INDEX);
      syncAnimations(list);
      if (index) syncAnimations(index);
      options.forEach((opt) => opt.classList.toggle("active", opt.dataset.projectSortOption === mode));
      const active = options.find((opt) => opt.dataset.projectSortOption === mode);
      if (current && active) current.textContent = active.textContent.trim();
    };

    apply(projectSort.mode());
    options.forEach((opt) => {
      opt.addEventListener("click", () => {
        const mode = opt.dataset.projectSortOption;
        projectSort.setMode(mode);
        apply(mode);
      }, { signal: this.ac.signal });
    });
  }

  setupFilter() {
    const input = this.querySelector("[data-project-filter]");
    if (!input) {
      return;
    }
    const empty = this.querySelector("[data-project-filter-empty]");
    const xBtn = this.querySelector(".dc-filter [data-project-filter-clear]");

    const apply = () => {
      const needle = input.value.trim();
      const keys = this.tags.picked();
      const cards = this.rows();
      const { hits, counts, left, total } = narrow(cards, {
        mainOf: (card) => this.mainRowOf(card),
        matches: (card) => needle === "" || matchesTokens(filterHaystack(card), needle),
        keys,
      });
      cards.forEach((card) => card.classList.toggle("d-none", !hits.has(card)));
      const filtering = needle !== "" || keys.length > 0;
      this.filterActive = needle !== "";
      // Groups before the bar: its measuring styles every row, a later open turns the arrow.
      this.applyGroups();
      this.tags.show({ keys, counts, left, total, filtering });
      if (empty) empty.classList.toggle("d-none", hits.size !== 0);
      if (xBtn) xBtn.classList.toggle("d-none", !filtering);
    };
    this.applyFilter = apply;

    const set = (value) => {
      input.value = value;
      store.set(FILTER_KEY, value);
      apply();
    };
    this.clearFilters = () => {
      this.tags.clear();
      set("");
    };

    // Words typed before this module loaded win over the remembered ones.
    set(input.value || store.get(FILTER_KEY, ""));

    const signal = this.ac.signal;
    input.addEventListener("input", () => set(input.value), { signal });
    input.addEventListener("keydown", (event) => {
      if (event.key === "Escape") set("");
    }, { signal });
    this.querySelectorAll("[data-project-filter-clear]").forEach((node) => {
      node.addEventListener("click", (event) => {
        event.preventDefault();
        this.clearFilters();
        input.focus();
      }, { signal });
    });
    this.querySelector("[data-project-filter-reset]")?.addEventListener("click", () => this.clearFilters(), { signal });
  }
}

customElements.define("dc-project-list", ProjectList);
