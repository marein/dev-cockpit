import { asideFileList } from "@dc/aside-file-list";
import { openMenu, wireRowMenus } from "@dc/contextmenu";
import { confirm, promptText } from "@dc/dialog";
import { el, flash, moveFocus } from "@dc/dom";
import { fileIcon } from "@dc/editor-filetypes";
import { onServerEvent } from "@dc/events";
import { ensureOk, getJSON, getText, onLink, postForm } from "@dc/http";
import { notifyError } from "@dc/toast";
import "dc-time";

const WAIT_MS = 300;
const MOST_FLASHED = 50;

export const FILE_GONE = "This file was moved or deleted.";
const ENDED = "This assistant is no longer shared. Nothing was changed.";

// A guest's write answers 404 only once the link no longer opens the assistant.
export const writeRefused = (err, lost) => (onLink() && err?.status === 404 ? ENDED : err?.message || lost);

export const rawUrl = (files, path) => `${files}/raw/${path.split("/").map(encodeURIComponent).join("/")}`;

// assistantFiles is the Files tab of an assistant's aside. save stores the
// aside's place at once, moved stores it once a scroll rests. The tab keeps its
// own scroll, its rows load only once it shows. kept and the rows
// (@dc/aside-file-list) live on the elements, which move with their aside into a
// fresh page body.
export function assistantFiles(list, { signal, save, moved }) {
  const files = list.getAttribute("list-url");
  const editor = list.getAttribute("editor-url") || "";
  const writes = list.getAttribute("write-url") || "";
  const id = list.closest("[data-assistant-aside]")?.dataset.assistantAside || "";
  const home = list.querySelector("[data-files-list]");
  const cut = home.querySelector("[data-files-cut]");
  const box = list.querySelector("[data-file-view-box]");
  const wait = list.querySelector("[data-file-wait]");
  const outer = list.scroller();
  const kept = (list.dcFiles ||= { path: "", top: 0, at: 0, spot: {}, sum: "", landed: false });
  let opening = null;
  let looking = null;
  let waitTimer = 0;
  let snapped = { at: 0, by: 0 };

  const view = () => box.querySelector(":scope > dc-file-view");
  const shows = () => list.classList.contains("active");

  const rows = asideFileList(home, {
    filter: "files",
    rows: "listed",
    signal,
    scroller: () => outer,
    moved: save,
    nouns: ["file", "files"],
    none: () => el("div", { class: "text-secondary small px-2 py-1", "data-files-empty": "" }, "Files the assistant writes and files sent to it show here."),
    draw(row, { path, modified }) {
      row.querySelector("[data-file-icon]").classList.add(fileIcon(path.split("/").pop()));
      row.querySelector("dc-time").setAttribute("datetime", modified);
    },
    open: ({ path }) => open(path),
    active: () => box.hidden,
  });

  function land() {
    if (!shows()) return;
    if (box.hidden) outer.scrollTop = kept.top;
    else void view()?.toPlace(kept.at);
  }

  // The scroll waits until the rows it needs stand.
  async function landRows() {
    await rows.ready(() => !shows() || outer.scrollHeight - outer.clientHeight >= kept.top);
    if (signal.aborted) return;
    kept.landed = true;
    if (box.hidden) land();
  }

  const viewUrl = (path) => `${files}/view?path=${encodeURIComponent(path)}`;

  function sayFailed(err) {
    notifyError(err?.status === 404 ? FILE_GONE : err?.message || "The file could not be opened.");
  }

  // A file the place kept open comes first, so the rows never show before it.
  async function pull() {
    if (kept.path && !view()) await open(kept.path, { quiet: true });
    void view()?.refresh();
    let answer;
    try {
      answer = await getJSON(`${files}?have=${kept.sum}`);
    } catch {
      return;
    }
    if (signal.aborted) return;
    if (answer.files) take(answer);
    if (!kept.landed) await landRows();
  }

  // take keeps the first row on the screen where it stands, WebKit anchors no
  // scroll itself. The newest files that came or changed flash.
  function take({ files: fresh, total, sum }) {
    const old = home.dcFiles && new Map(home.dcFiles.map(({ path, modified }) => [path, modified]));
    const stay = anchor();
    kept.sum = sum;
    rows.set(fresh);
    cut.hidden = total <= fresh.length;
    cut.textContent = `Only the ${fresh.length} newest of ${total} files are listed.`;
    stay?.();
    if (!old) return;
    for (const { path } of fresh.filter((file) => old.get(file.path) !== file.modified).slice(0, MOST_FLASHED)) {
      const row = rows.rowOf(path);
      if (row) flash(row, signal);
    }
  }

  // The browser snaps a scroll to whole pixels. The next pull makes up for what it
  // cut, else the rows creep.
  function anchor() {
    if (!box.hidden || !shows() || outer.scrollTop <= 0) return null;
    const { top, bottom } = outer.getBoundingClientRect();
    const inView = (node) => {
      const at = node.getBoundingClientRect();
      return at.bottom > top && at.top < bottom;
    };
    const seen = [...rows.listEl.children].filter(inView).flatMap((block) => [...block.children].filter(inView)).map((row) => [row, row.getBoundingClientRect().top]);
    const off = snapped.at === outer.scrollTop ? snapped.by : 0;
    return () => {
      const [row, was] = seen.find(([each]) => each.isConnected) || [];
      if (!row) return;
      const left = () => row.getBoundingClientRect().top - was + off;
      outer.scrollTop += left();
      snapped = { at: outer.scrollTop, by: left() };
    };
  }

  // The file that loads is named once it takes longer than WAIT_MS, from the tap
  // until its view stands.
  function paintWait() {
    if (signal.aborted) return;
    const name = opening ? opening.path.split("/").pop() : view()?.loading ? view().dataset.fileName : "";
    if (name && wait.firstElementChild.hidden) {
      waitTimer ||= window.setTimeout(() => {
        waitTimer = 0;
        wait.firstElementChild.hidden = false;
        paintWait();
      }, WAIT_MS);
      return;
    }
    window.clearTimeout(waitTimer);
    waitTimer = 0;
    wait.firstElementChild.hidden = !name;
    wait.querySelector("[data-file-wait-text]").textContent = name && `Loading ${name}`;
  }

  function drop() {
    looking?.abort();
    opening?.ac.abort();
    looking = null;
    opening = null;
  }

  // The last tap wins, also over the file the place brings back (quiet). Another
  // tap on the same file does not start it over.
  async function open(path, { quiet = false, hash = "" } = {}) {
    if (!path || (quiet && opening)) return false;
    if (!quiet) {
      if (opening?.path === path && !opening.quiet) {
        opening.hash = hash;
        return opening.done;
      }
      drop();
      if (view()?.dirty) {
        paintWait();
        if (!(await view().mayLeave())) return false;
        drop();
      }
    }
    const mine = { path, quiet, hash, ac: new AbortController() };
    opening = mine;
    paintWait();
    mine.done = load(mine);
    return mine.done;
  }

  async function load(mine) {
    const { path, quiet } = mine;
    let fresh;
    try {
      const { parseView } = await import("dc-file-view");
      fresh = parseView(await getText(viewUrl(path), { signal: mine.ac.signal }));
      await window.app?.loadElements?.(fresh);
    } catch (err) {
      if (opening !== mine || signal.aborted) return false;
      opening = null;
      paintWait();
      if (!quiet) sayFailed(err);
      if (!view() && (!quiet || kept.path === path)) kept.path = "";
      return false;
    }
    if (opening !== mine || signal.aborted) return false;
    if (!quiet) Object.assign(kept, { at: 0, spot: {} });
    Object.assign(fresh, { spot: kept.spot, hash: mine.hash });
    kept.path = path;
    home.hidden = true;
    box.hidden = false;
    box.replaceChildren(document.adoptNode(fresh));
    opening = null;
    paintWait();
    if (!quiet) moveFocus(fresh.querySelector("[data-file-back]"));
    save();
    await fresh.ready;
    if (opening || view() !== fresh) return false;
    if (quiet) land();
    if (mine.hash) jumpTo(fresh, mine.hash);
    return true;
  }

  function jumpTo(fresh, hash) {
    fresh.querySelector(`#${CSS.escape(`user-content-${hash.replace(/^user-content-/, "")}`)}`)?.scrollIntoView();
  }

  async function back() {
    drop();
    paintWait();
    if (view() && !(await view().mayLeave())) return;
    close();
  }

  function close() {
    const path = kept.path;
    kept.path = "";
    box.replaceChildren();
    paintWait();
    box.hidden = true;
    home.hidden = false;
    land();
    const row = rows.rowOf(path)?.querySelector("[data-file-open]");
    if (row) moveFocus(row);
    save();
  }

  function download(path) {
    const link = document.createElement("a");
    link.href = `${rawUrl(files, path)}?download=1`;
    link.download = "";
    document.body.append(link);
    link.click();
    link.remove();
  }

  function menuItems(path, opened, write) {
    const name = path.split("/").pop();
    return [
      !opened && { label: "Open", icon: "ti-file", action: () => void open(path) },
      !opened && editor && { label: "Open in the editor", icon: "ti-code", href: `${editor}?file=${encodeURIComponent(path)}` },
      { label: "Download", icon: "ti-download", action: () => download(path) },
      write && { divider: true },
      write && { label: "Rename", icon: "ti-pencil", action: () => void rename(write, path, name) },
      write && { label: "Delete", icon: "ti-trash", danger: true, action: () => void remove(write, path, name) },
    ];
  }

  function openFor(holder, x, y) {
    if (!holder) return null;
    const { filePath, fileWrite, assistantListedFile } = holder.dataset;
    return openMenu({ x, y, signal, items: menuItems(filePath || assistantListedFile, !!filePath, fileWrite || writes) });
  }

  async function rename(write, path, name) {
    const next = await promptText({ title: `Rename "${name}"`, value: name, confirmText: "Rename", validatorMessage: "Please enter a name." });
    if (!next || next === name) return;
    try {
      const response = await postForm(`${write}/rename`, { path, newName: next });
      await ensureOk(response, "The file could not be renamed.");
      follow(path, (await response.json()).entry?.path);
      await list.refresh();
    } catch (err) {
      notifyError(writeRefused(err, "The file could not be renamed."));
    }
  }

  async function remove(write, path, name) {
    const ok = await confirm({ title: `Delete "${name}"?`, warning: "Links to it in the conversation stop working. This cannot be undone.", kind: "delete", confirmText: "Delete" });
    if (!ok) return;
    try {
      await ensureOk(await postForm(`${write}/delete`, { path }), "The file could not be deleted.");
      if (kept.path === path) close();
      await list.refresh();
    } catch (err) {
      notifyError(writeRefused(err, "The file could not be deleted."));
    }
  }

  // follow moves the open file to its new path after a rename or a move of it or
  // of a folder above it.
  function follow(from, to) {
    if (!to || !kept.path || (kept.path !== from && !kept.path.startsWith(`${from}/`))) return;
    kept.path = to + kept.path.slice(from.length);
    void view()?.moveTo(kept.path);
    save();
  }

  list.addEventListener("click", (event) => {
    const menu = event.target.closest("[data-file-menu]");
    if (menu) {
      const rect = menu.getBoundingClientRect();
      openFor(menu.closest("dc-file-view"), rect.left, rect.bottom + 4);
      return;
    }
    const row = event.target.closest("[data-file-open]")?.parentElement;
    if (row) void open(row.dataset.assistantListedFile);
  }, { signal });
  wireRowMenus(list, "[data-assistant-listed-file]", openFor, { signal });
  list.addEventListener("dc-file-wait", paintWait, { signal });
  list.addEventListener("dc-file-moved", (event) => (event.detail.now ? save : moved)(), { signal });
  list.addEventListener("dc-file-back", () => void back(), { signal });
  list.addEventListener("dc-file-open", (event) => void open(event.detail.path, { hash: event.detail.hash }), { signal });
  outer.addEventListener("scroll", () => {
    if (kept.landed && box.hidden && shows()) kept.top = Math.round(outer.scrollTop);
  }, { signal, passive: true });
  box.addEventListener("scroll", (event) => {
    if (event.target !== view()?.scroller() || !shows()) return;
    kept.at = view().place();
    moved();
  }, { signal, capture: true, passive: true });
  document.addEventListener("shown.bs.tab", (event) => {
    if (event.target.getAttribute("aria-controls") === list.id) land();
  }, { signal });
  onServerEvent("assistantfiles", (event) => {
    const { assistant, from, to } = event.detail || {};
    if (assistant && assistant !== id) return;
    if (from) follow(from, to);
    void list.refresh();
  }, { signal });

  signal.addEventListener("abort", () => window.clearTimeout(waitTimer));

  paintWait();
  if (home.dcFiles) {
    rows.set(home.dcFiles);
    kept.landed = false;
    void landRows();
  }

  return {
    pull,
    // A later tap ends the look, it answers false then and says nothing.
    async has(path) {
      looking?.abort();
      if (!opening?.quiet) drop();
      paintWait();
      const mine = new AbortController();
      looking = mine;
      try {
        await getText(viewUrl(path), { signal: mine.signal });
      } catch (err) {
        if (looking === mine) sayFailed(err);
        return false;
      }
      return looking === mine;
    },
    // A file that is already open keeps its scroll and its edit.
    async show(path) {
      if (view()?.path !== path) return open(path);
      drop();
      paintWait();
      await view().refresh();
      return true;
    },
    seen(sum) {
      if (sum !== kept.sum) void list.refresh();
    },
    scroller: () => (box.hidden ? null : view()?.scroller()),
    state: () => ({ list: rows.snapshot(), path: kept.path, top: kept.top, at: kept.at, spot: kept.spot }),
    restore({ list: saved, ...place }) {
      Object.assign(kept, place, { landed: false });
      rows.restore(saved);
      return list.refresh();
    },
  };
}
