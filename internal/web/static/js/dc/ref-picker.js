import { ensureOk, getJSON, postJSON } from "@dc/http";
import { revealRow } from "@dc/contextmenu";
import { commitDate } from "@dc/editor-format";

const KIND_ICON = { branch: "ti-git-branch", remote: "ti-cloud", tag: "ti-tag" };
const finePointer = window.matchMedia("(hover: hover) and (pointer: fine)");

// refPicker is the one autocomplete over what a repository can be asked
// about, built into the body of a sheet. The editor's branch switch lists
// branches with the remotes fetched fresh; its revision diff and compare, and
// the base of an assistant's Changes, list the names plus the commits and let
// a raw name or hash through as typed.
//
// The search is the server's (`git/refs?q=&kinds=`) and never a filter over
// a list this page happens to hold. It used to be one, and that made the
// list the whole world: a name outside the first page of each kind could not
// be found by typing it, and a commit was not in the list at all, so the one
// revision somebody usually wants to diff against was the one thing the
// revision picker could not offer.
//
// Three things hang together for that to read as an autocomplete and not as
// a request per keystroke: the typing is debounced, a round in flight says
// so on the sheet, and every answer carries the number of the round it
// belongs to, so a slow one that comes back after a newer one is dropped
// instead of painting an older query's list, the same guard the editor's
// git status uses. Typing voids the rounds in flight at once and not only
// when the next one goes out: an answer to what stood there two letters ago
// is not this list's answer any more.
// pinned rows stand on top of the list the sheet opens with and leave as
// soon as something is typed, so Enter on a typed name never picks one.
export async function refPicker(body, { title, refsUrl, fetchUrl, kinds, raw, placeholder, hint, pinned = [], onPick, close, signal }) {
  const wrap = document.createElement("div");
  wrap.className = "p-2 border-bottom";
  const input = document.createElement("input");
  input.type = "text";
  input.className = "form-control form-control-sm";
  input.placeholder = placeholder;
  input.autocomplete = "off";
  input.spellcheck = false;
  input.setAttribute("aria-label", title);
  wrap.appendChild(input);
  if (hint) {
    const hintEl = document.createElement("div");
    hintEl.className = "small text-secondary mt-1";
    hintEl.dataset.pickerHint = "";
    hintEl.textContent = hint;
    wrap.appendChild(hintEl);
  }
  const listEl = document.createElement("div");
  // The round in flight is visible, and it is one element for both cases:
  // the list this sheet opens with is a round like any other.
  const loading = document.createElement("div");
  loading.className = "text-secondary small px-3 py-2 d-flex align-items-center gap-2";
  loading.setAttribute("data-picker-loading", "");
  loading.innerHTML = `<span class="spinner-border spinner-border-sm" aria-hidden="true"></span><span data-picker-loading-text>Loading…</span>`;
  const note = document.createElement("div");
  note.className = "text-secondary small px-3 py-2";
  note.hidden = true;
  body.append(wrap, loading, listEl, note);
  if (finePointer.matches) input.focus();

  // One row model for both halves of the answer, so the list renders one
  // thing. A name is a place the repository keeps: picking a remote branch
  // means checking out its local name, which git creates as the tracking
  // branch when it is not there yet. A revision is the remote's own name,
  // the local one may be missing or stand somewhere else.
  const checksOut = (ref) => !raw && ref.kind === "remote" && !!ref.branch;
  const refEntry = (ref) => ({
    value: checksOut(ref) ? ref.branch : ref.name,
    name: ref.name,
    sub: ref.head ? "current branch" : checksOut(ref) ? `remote, checks out ${ref.branch}` : ref.kind,
    icon: KIND_ICON[ref.kind] || "ti-git-branch",
    // Switching to where you already stand does nothing, so the row says so
    // instead of doing it; for a diff the current branch is as good a
    // revision as any.
    disabled: !!ref.head && !raw,
  });
  // A commit is a point in the history, and a row of them has to be told
  // apart from the next one: the short hash and the subject on the first
  // line, the author and the date under it. The value is the full hash, so
  // the diff is against exactly this commit and not against whatever a
  // prefix might grow into.
  const commitEntry = (commit) => ({
    value: commit.sha,
    name: `${commit.short} ${commit.summary}`,
    sub: [commit.author, commitDate(commit.time)].filter(Boolean).join(" · "),
    icon: "ti-git-commit",
    disabled: false,
  });

  let entries = [];
  let active = 0;
  let searchSeq = 0;
  let searching = false;
  let searchTimer = 0;
  let fetchError = "";

  const setSearching = (on, text) => {
    searching = on;
    loading.hidden = !on;
    if (on) loading.querySelector("[data-picker-loading-text]").textContent = text || "Searching…";
  };
  // Picking awaits the action with the picked row carrying the spinner;
  // only a success closes the sheet, a refusal leaves the list standing for
  // the next try, with the field focused again where it was: disabling it
  // for the wait dropped the focus. Quick picks close themselves inside
  // onPick, and the second close is a no-op.
  let picking = false;
  let busyValue = null;
  const pick = async (value) => {
    if (picking || !value) return;
    const typing = document.activeElement === input;
    picking = true;
    busyValue = value;
    input.disabled = true;
    renderList();
    const ok = await onPick(value);
    if (signal.aborted || !listEl.isConnected) return;
    if (ok === false) {
      picking = false;
      busyValue = null;
      input.disabled = false;
      renderList();
      if (typing) input.focus();
      return;
    }
    close();
  };
  const renderList = () => {
    if (active >= entries.length) active = Math.max(0, entries.length - 1);
    listEl.replaceChildren(...entries.map((entry, i) => {
      const row = document.createElement("div");
      row.className = "editor-sheet-row";
      if (i === active) row.classList.add("active");
      const open = document.createElement("button");
      open.type = "button";
      open.className = "editor-sheet-open";
      let icon;
      if (busyValue === entry.value) {
        icon = document.createElement("span");
        icon.className = "spinner-border spinner-border-sm flex-shrink-0";
        icon.style.width = "1em";
        icon.style.height = "1em";
      } else {
        icon = document.createElement("i");
        icon.className = `ti ${entry.icon} flex-shrink-0`;
      }
      icon.setAttribute("aria-hidden", "true");
      const col = document.createElement("span");
      col.className = "d-flex flex-column min-w-0";
      const nameEl = document.createElement("span");
      nameEl.className = "editor-sheet-name text-truncate";
      nameEl.textContent = entry.name;
      const subEl = document.createElement("span");
      subEl.className = "editor-sheet-dir text-truncate";
      subEl.textContent = entry.sub;
      col.append(nameEl, subEl);
      open.append(icon, col);
      if (entry.disabled) {
        open.disabled = true;
        open.style.opacity = "0.55";
      } else if (picking) {
        open.disabled = true;
      } else {
        open.addEventListener("click", () => void pick(entry.value), { signal });
      }
      row.appendChild(open);
      return row;
    }));
    if (!entries.length && !searching) {
      const empty = document.createElement("div");
      empty.className = "text-secondary small px-3 py-2";
      empty.textContent = raw ? "Nothing matches; Enter uses what you typed." : "No matching branch.";
      listEl.appendChild(empty);
    }
  };
  // runSearch is one round. An empty text is the list the sheet opens with,
  // the recently moved names and no commits, which is what the server
  // answers for it.
  const runSearch = async (text) => {
    if (signal.aborted || !listEl.isConnected) return;
    const seq = ++searchSeq;
    setSearching(true, text ? "Searching…" : "Loading…");
    const params = new URLSearchParams({ kinds: kinds.join(",") });
    if (text) params.set("q", text);
    let data;
    try {
      data = await getJSON(`${refsUrl}?${params.toString()}`, { signal });
    } catch (err) {
      if (seq !== searchSeq || signal.aborted || !listEl.isConnected) return;
      setSearching(false);
      entries = text ? [] : [...pinned];
      note.textContent = err.message || "The refs could not be read.";
      note.hidden = false;
      renderList();
      return;
    }
    if (seq !== searchSeq || !listEl.isConnected) return;
    setSearching(false);
    entries = [...(text ? [] : pinned), ...(data.refs || []).map(refEntry), ...(data.commits || []).map(commitEntry)];
    active = 0;
    note.textContent = fetchError ? `The remotes could not be fetched: ${fetchError}` : "";
    note.hidden = !fetchError;
    renderList();
  };
  // The listeners go on before the first answer arrives: typing a raw name
  // and pressing Enter must work however slow the round is, and with raw off
  // an early Enter simply has nothing to pick yet.
  input.addEventListener("input", () => {
    searchSeq += 1;
    setSearching(true, input.value.trim() ? "Searching…" : "Loading…");
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void runSearch(input.value.trim()), 200);
  }, { signal });
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!entries.length) return;
      active = (active + (e.key === "ArrowDown" ? 1 : -1) + entries.length) % entries.length;
      renderList();
      const marked = listEl.querySelector(".editor-sheet-row.active");
      if (marked) revealRow(body, marked);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const typed = input.value.trim();
      // While a round is out the list belongs to an older text, so a row of
      // it is not what Enter means any more. A typed name still is, and that
      // is the path that must keep working however slow the search is.
      if (searching) {
        if (raw && typed) void pick(typed);
        return;
      }
      const chosen = entries[active];
      if (chosen && !chosen.disabled) void pick(chosen.value);
      else if (raw && typed) void pick(typed);
    }
  }, { signal });

  setSearching(true, "Loading…");
  if (fetchUrl) {
    try {
      await ensureOk(await postJSON(fetchUrl, { auto: true }), "The remotes could not be fetched.");
    } catch (err) {
      fetchError = err.message || "The remotes could not be fetched.";
    }
    if (signal.aborted || !listEl.isConnected) return;
  }
  // The fetch can take long enough for somebody to type, and the round after
  // it answers what stands in the field by then, not the list it opened with.
  clearTimeout(searchTimer);
  await runSearch(input.value.trim());
}

// The sheet of ref_sheet.gohtml stands inside the surface's own box, so an
// open offcanvas keeps the focus it traps. Escape stops at the sheet, the
// surface around stays open, and one that reaches the page with the focus
// nowhere is the sheet's too, as in the editor.
const openSheets = new WeakMap();

export function openRefSheet(frame, { signal, ...options }) {
  openSheets.get(frame)?.();
  const ac = new AbortController();
  const back = document.activeElement;
  const body = frame.querySelector("[data-ref-sheet-body]");
  const close = () => {
    if (ac.signal.aborted) return;
    ac.abort();
    openSheets.delete(frame);
    frame.hidden = true;
    body.replaceChildren();
    if (finePointer.matches && back instanceof HTMLElement && back.isConnected) back.focus({ preventScroll: true });
  };
  openSheets.set(frame, close);
  signal?.addEventListener("abort", close, { signal: ac.signal });
  frame.querySelector("[data-ref-sheet-title]").textContent = options.title;
  frame.querySelector("[data-ref-sheet-panel]").setAttribute("aria-label", options.title);
  body.replaceChildren();
  frame.hidden = false;
  body.scrollTop = 0;
  frame.addEventListener("click", (e) => {
    if (e.target === frame || e.target.closest("[data-ref-sheet-close]")) close();
  }, { signal: ac.signal });
  const escape = (e) => {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    e.preventDefault();
    e.stopPropagation();
    close();
  };
  frame.addEventListener("keydown", escape, { signal: ac.signal });
  document.addEventListener("keydown", (e) => {
    if (e.target === document.body) escape(e);
  }, { signal: ac.signal });
  void refPicker(body, { ...options, close, signal: ac.signal });
}
