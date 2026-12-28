import { FILE_GONE, rawUrl, writeRefused } from "@dc/assistant-files";
import { jumpToPassage } from "@dc/chat-quote-spot";
import { codeView } from "@dc/code-view";
import { confirm } from "@dc/dialog";
import { moveFocus, takeOver } from "@dc/dom";
import { fileIcon } from "@dc/editor-filetypes";
import { diagramsDrawn, projectPath, showPreview, wirePreview } from "@dc/editor-preview";
import { ASSISTANT_WRITERS, rootOf } from "@dc/editor-root";
import { fileQuotes } from "@dc/file-quotes";
import { askRecreateFile, askReloadOverBuffer, writeFile } from "@dc/file-save";
import { htmlPreview } from "@dc/html-preview";
import { getText } from "@dc/http";
import { notifyError, notifyInfo } from "@dc/toast";
import { trustOf } from "@dc/trust";
import "dc-time";

const DIAGRAMS_WAIT_MS = 5000;
const CHANGED = "This file changed on disk. Your text is kept.";

export function parseView(html) {
  const holder = document.createElement("template");
  holder.innerHTML = html;
  return holder.content.querySelector("dc-file-view");
}

// this.text and data-file-version belong together, always change both. spot is an
// object the caller keeps with the file. It holds whether an HTML file shows its
// source, where its page is scrolled, and the page and the zoom of a PDF.
// dc-file-moved says that spot changed. hash is the anchor an HTML page starts at.
// The element moves with its aside into a fresh page body, so it ends only when it
// is still off the page a microtask later.
class FileView extends HTMLElement {
  connectedCallback() {
    if (this.ac) {
      this.quotes?.paint();
      return;
    }
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.files = this.closest("dc-assistant-list").getAttribute("list-url");
    this.text = readText(this);
    this.spot ??= {};
    this.code = null;
    this.page = null;
    this.trust = null;
    this.dirty = false;
    this.saving = false;
    this.loading = false;
    this.refreshing = null;
    this.late = null;
    this.seatPdf(this);
    this.ready = this.draw();
    this.addEventListener("click", (event) => this.onClick(event), { signal });
    this.addEventListener("keydown", (event) => this.onKeydown(event), { signal });
    this.guard(signal);
    this.quotes = fileQuotes(this, signal);
  }

  disconnectedCallback() {
    queueMicrotask(() => {
      if (this.isConnected) return;
      this.ac?.abort();
      this.ac = null;
      this.code?.destroy();
      this.code = null;
    });
  }

  get path() {
    return this.dataset.filePath;
  }

  get editing() {
    return this.hasAttribute("data-file-editing");
  }

  // shows is what stands in the body. For an HTML file that is "html", its page, or
  // "text", its source.
  get shows() {
    return this.dataset.fileShows === "html" && this.spot.source ? "text" : this.dataset.fileShows;
  }

  q(name) {
    return this.querySelector(`[data-file-${name}]`);
  }

  scroller() {
    const inCode = this.code && (this.editing || this.shows === "text");
    return inCode ? this.code.scroller : this.q("body");
  }

  place() {
    const scroller = this.scroller();
    return scroller === this.code?.scroller ? this.code.topLine() : Math.round(scroller.scrollTop);
  }

  async toPlace(at) {
    if (this.shows === "pdf") return void this.q("pdf").land();
    const scroller = this.scroller();
    if (scroller === this.code?.scroller) await this.code.toLine(at);
    else scroller.scrollTop = at;
  }

  // toPassage jumps to a quoted passage of the rendered file. It ends an edit first,
  // an edit shows the source.
  async toPassage(text, before) {
    if (this.editing) {
      if (!(await this.mayLeave())) return;
      await this.stopEditing();
    }
    await this.ready;
    const shown = () => this.ac && !this.editing && this.dataset.fileShows === "markdown";
    if (!shown()) return;
    // A quote can hold the text of a drawn diagram. The jump waits a limited time for
    // the diagrams, but it says the passage is gone only once the drawing is over.
    const drawn = diagramsDrawn(this.q("markdown"));
    this.setLoading(true);
    await Promise.race([drawn, new Promise((resolve) => { window.setTimeout(resolve, DIAGRAMS_WAIT_MS); })]);
    this.setLoading(false);
    const leads = () => jumpToPassage({ box: this.q("markdown"), scroller: this.q("body"), text, before, signal: this.ac.signal });
    if (!shown() || leads()) return;
    await drawn;
    if (shown() && !leads()) notifyInfo("The quoted passage is no longer in this file.");
  }

  async draw() {
    this.q("icon")?.classList.add(fileIcon(this.dataset.fileName));
    const { shows } = this;
    this.q("body").classList.toggle("dc-file-body-fill", ["html", "pdf", "text"].includes(shows));
    this.paintSwitch();
    if (shows === "markdown") this.drawMarkdown();
    if (shows === "html") this.drawPage();
    if (shows === "text") await this.mountCode(this.q("code"));
  }

  drawMarkdown() {
    const pane = this.q("markdown");
    showPreview(pane, this.q("html").innerHTML, this.path, "", (path) => rawUrl(this.files, path));
    if (pane.dcWired) return;
    pane.dcWired = true;
    wirePreview(pane, () => this.path, (path, hash) => {
      if (path) this.dispatchEvent(new CustomEvent("dc-file-open", { bubbles: true, detail: { path, hash } }));
    }, { signal: this.ac.signal });
  }

  // The trust belongs to the root of the assistant's editor, so one yes counts in
  // the tab and in the editor.
  drawPage() {
    const { signal } = this.ac;
    if (!this.page) {
      const id = this.closest("[data-assistant-aside]").dataset.assistantAside;
      const home = rootOf(this.dataset.fileOwner, `assistant/${id}`);
      this.trust ??= trustOf({ home, fail: notifyError, signal });
      this.pageEnd = new AbortController();
      this.page = htmlPreview(this.q("page"), {
        base: home.base,
        trust: this.trust,
        link: (href) => this.followPage(href),
        close: () => void this.showSource(true),
        moved: () => this.moved(),
        fail: notifyError,
        signal: AbortSignal.any([signal, this.pageEnd.signal]),
      });
      this.pageKey = `${home.key}:`;
    }
    this.page.show({ key: this.pageKey + this.path, path: this.path, text: this.text, hash: this.hash, place: this.spot.page ??= {} });
    this.hash = "";
  }

  followPage(href) {
    const [, hash = ""] = href.split(/#(.*)/s);
    const path = projectPath(href, this.path);
    if (path === null) notifyError("That link leads out of the workspace.");
    else this.dispatchEvent(new CustomEvent("dc-file-open", { bubbles: true, detail: { path, hash } }));
  }

  // A PDF needs its place before it enters the page.
  seatPdf(root) {
    const pdf = root.querySelector("[data-file-pdf]");
    if (!pdf) return;
    pdf.place = this.spot.pdf ??= {};
    pdf.addEventListener("dc:pdf-moved", () => this.moved(), { signal: this.ac.signal });
  }

  // now saves at once, for a choice of the reader. A scroll fires many times and
  // waits.
  moved(now = false) {
    this.dispatchEvent(new CustomEvent("dc-file-moved", { bubbles: true, detail: { now } }));
  }

  // The page of an HTML file ends when its source shows. It starts again where it
  // was scrolled.
  async showSource(on) {
    if (this.editing || this.dataset.fileShows !== "html") return;
    this.spot.source = on;
    this.moved(true);
    await this.next(async () => {
      this.line = this.code?.topLine() || this.line;
      this.code?.destroy();
      this.code = null;
      this.page?.clear();
      await this.draw();
      if (this.shows === "text" && this.line) await this.code?.toLine(this.line);
    });
    if (this.ac && !this.editing) moveFocus(this.q("source"));
  }

  paintSwitch() {
    const html = this.dataset.fileShows === "html";
    const control = this.q("source");
    control.hidden = !html || this.editing;
    if (!html) return;
    const { source } = this.spot;
    control.title = source ? "Show preview" : "Show source";
    control.ariaLabel = control.title;
    control.firstElementChild.className = `ti ${source ? "ti-eye" : "ti-file-code"}`;
    this.q("page").hidden = !!source;
    this.q("code").hidden = !source;
  }

  async mountCode(host) {
    this.setLoading(true);
    try {
      await this.loadCode(host);
    } finally {
      this.setLoading(false);
    }
  }

  setLoading(on) {
    this.loading = on;
    this.dispatchEvent(new CustomEvent("dc-file-wait", { bubbles: true }));
  }

  // While CodeMirror loads, the text may change and the host may leave the page.
  async loadCode(host) {
    const { ac } = this;
    let text;
    let code;
    do {
      code?.destroy();
      text = this.text;
      code = await codeView(text, { name: this.dataset.fileName, onChange: () => this.syncDirty() });
    } while (text !== this.text && !ac.signal.aborted);
    if (ac.signal.aborted || !host.isConnected || host.hidden) {
      code.destroy();
      return;
    }
    this.code = code;
    host.replaceChildren(code.dom);
    await code.measure();
  }

  onClick(event) {
    const on = (name) => event.target.closest(`[data-file-${name}]`);
    if (on("back")) this.dispatchEvent(new CustomEvent("dc-file-back", { bubbles: true }));
    else if (on("edit") && !on("edit-box")) void this.edit();
    else if (on("cancel")) void this.leave();
    else if (on("save")) void this.save({ leave: true });
    else if (on("reload")) void this.reload();
    else if (on("source")) void this.showSource(!this.spot.source);
  }

  onKeydown(event) {
    if (!this.editing) return;
    if ((event.ctrlKey || event.metaKey) && !event.shiftKey && !event.altKey && event.key.toLowerCase() === "s") {
      event.preventDefault();
      event.stopPropagation();
      void this.save();
      return;
    }
    // Escape would close the sheet around the aside.
    if (event.key === "Escape") event.stopPropagation();
  }

  // A rendered file shows its source for the edit, scrolled to about the same
  // place.
  async edit() {
    if (this.editing || !this.q("save")) return;
    const body = this.q("body");
    const share = body.scrollTop / Math.max(1, body.scrollHeight - body.clientHeight);
    this.toggleAttribute("data-file-editing", true);
    this.quotes?.read();
    await this.ready;
    if (!this.ac || !this.editing) return;
    if (!this.code) {
      const box = this.q("edit-box");
      body.hidden = true;
      box.hidden = false;
      await this.next(() => this.mountCode(box));
      if (!this.code || !this.editing) return;
      const { scroller } = this.code;
      scroller.scrollTop = share * (scroller.scrollHeight - scroller.clientHeight);
      await this.code.measure();
    }
    this.code?.setEditable(true);
    this.paintHead();
    this.code?.focus();
  }

  paintHead() {
    const { editing } = this;
    for (const name of ["back", "edit", "editor", "menu"]) {
      const control = this.q("head").querySelector(`[data-file-${name}]`);
      if (control) control.hidden = editing;
    }
    this.paintSwitch();
    const cancel = this.q("cancel");
    cancel.hidden = !editing;
    cancel.title = this.dirty ? "Cancel" : "Done";
    cancel.ariaLabel = cancel.title;
    const save = this.q("save");
    save.hidden = !editing;
    save.disabled = !this.dirty || this.saving;
    this.toggleAttribute("dirty", this.dirty);
  }

  syncDirty() {
    const dirty = this.editing && !!this.code?.isDirty();
    if (dirty === this.dirty) return;
    this.dirty = dirty;
    if (dirty) this.at = window.location.href;
    this.paintHead();
  }

  async mayLeave() {
    return !this.dirty || confirm({ title: `Discard changes in "${this.dataset.fileName}"?`, kind: "danger", confirmText: "Discard" });
  }

  async leave() {
    if (!(await this.mayLeave())) return;
    await this.stopEditing();
  }

  async stopEditing() {
    if (!this.editing) return;
    this.toggleAttribute("data-file-editing", false);
    const { late } = this;
    this.late = null;
    const body = this.q("body");
    const box = this.q("edit-box");
    let share = -1;
    if (!box.hidden) {
      const scroller = this.code?.scroller;
      share = scroller ? scroller.scrollTop / Math.max(1, scroller.scrollHeight - scroller.clientHeight) : 0;
      this.code?.destroy();
      this.code = null;
      box.replaceChildren();
      box.hidden = true;
      body.hidden = false;
    } else {
      this.code?.setText(this.text);
      this.code?.setEditable(false);
    }
    this.dirty = false;
    this.paintHead();
    if (this.notice === CHANGED) this.say("");
    if (late) await this.show(late);
    if (share >= 0) body.scrollTop = share * (body.scrollHeight - body.clientHeight);
    if (this.q("edit")) moveFocus(this.q("edit"));
  }

  // What is typed while the write runs stays unsaved.
  async save({ leave = false } = {}) {
    if (this.saving || !this.dirty) return;
    this.saving = true;
    this.paintHead();
    try {
      const written = this.code.snapshot();
      const text = this.code.text();
      let version = "";
      try {
        version = await writeFile(this.dataset.fileWrite, this.path, text, this.dataset.fileVersion);
      } catch (err) {
        if (err.conflict === "changed") {
          if (await askReloadOverBuffer(this.path, ASSISTANT_WRITERS)) await this.refresh({ over: true });
          return;
        }
        if (err.conflict !== "deleted") throw err;
        if (!(await askRecreateFile(this.path, ASSISTANT_WRITERS))) return;
        version = await writeFile(this.dataset.fileWrite, this.path, text, "");
      }
      if (!this.ac) return;
      this.dataset.fileVersion = version;
      this.text = text;
      this.late = null;
      delete this.dataset.fileStamp;
      this.code?.markSaved(written);
      this.say("");
      this.syncDirty();
      await this.refresh();
      if (leave && !this.dirty) await this.stopEditing();
    } catch (err) {
      notifyError(writeRefused(err, "The file could not be saved."));
    } finally {
      this.saving = false;
      if (this.ac) this.paintHead();
    }
  }

  async reload() {
    if (this.dirty && !(await askReloadOverBuffer(this.path, ASSISTANT_WRITERS))) return;
    await this.refresh({ over: true });
  }

  moveTo(path) {
    this.dataset.filePath = path;
    delete this.dataset.fileStamp;
    return this.refresh();
  }

  // over replaces unsaved text with the text on disk. A refresh during a pull
  // runs after it. An answer from before a save or a move is dropped and pulled
  // again.
  refresh({ over = false } = {}) {
    this.again = this.refreshing ? { over: over || this.again?.over } : null;
    if (this.refreshing) return this.refreshing;
    this.refreshing = this.pull(over).finally(() => {
      this.refreshing = null;
      if (this.again && this.ac) return this.refresh(this.again);
    });
    return this.refreshing;
  }

  async pull(over) {
    const { path } = this;
    const { fileVersion } = this.dataset;
    const have = over ? "" : this.dataset.fileStamp || "";
    let fresh;
    try {
      fresh = parseView(await getText(`${this.files}/view?path=${encodeURIComponent(path)}&have=${encodeURIComponent(have)}`));
    } catch {
      return;
    }
    if (!this.ac) return;
    if (this.path !== path || this.dataset.fileVersion !== fileVersion) {
      this.again ||= { over };
      return;
    }
    if (fresh?.hasAttribute("data-file-gone")) {
      this.say(FILE_GONE);
      return;
    }
    if (!fresh) {
      if (this.notice === FILE_GONE) this.say("");
      return;
    }
    await this.take(fresh, over);
  }

  // Every pulled file enters the page here. An open edit takes the text on disk
  // only while it holds nothing unsaved. The view itself waits for the end of the
  // edit.
  async take(fresh, over) {
    takeOver(this.q("title"), fresh.querySelector("[data-file-title]"));
    for (const name of ["fileName", "fileStamp"]) this.dataset[name] = fresh.dataset[name];
    if (fresh.dataset.fileQuote) this.dataset.fileQuote = fresh.dataset.fileQuote;
    else delete this.dataset.fileQuote;
    for (const name of ["editor", "download"]) {
      const link = fresh.querySelector(`[data-file-head] [data-file-${name}]`);
      if (link) this.q("head").querySelector(`[data-file-${name}]`)?.setAttribute("href", link.getAttribute("href"));
    }
    if (!this.editing) {
      this.say("");
      await this.show(fresh);
      return;
    }
    this.late = fresh;
    const version = fresh.dataset.fileVersion || "";
    const same = version && version === this.dataset.fileVersion;
    if (this.dirty && !over && !same) {
      this.say(CHANGED, true);
      return;
    }
    this.say("");
    if (!version) {
      await this.stopEditing();
      return;
    }
    if (same && !over) return;
    this.dataset.fileVersion = version;
    this.text = readText(fresh);
    this.code?.setText(this.text);
    this.syncDirty();
  }

  async show(fresh) {
    const version = fresh.dataset.fileVersion || "";
    if (!version || version !== this.dataset.fileVersion) {
      this.dataset.fileVersion = version;
      this.text = readText(fresh);
    }
    await this.next(() => this.replaceShown(fresh));
  }

  // next runs the draws one after the other, so none finds another half done.
  next(step) {
    this.ready = this.ready.catch(() => {}).then(() => this.ac && step());
    return this.ready;
  }

  // A text and a rendered file change in place, so the reader's scroll stays. A
  // PDF opens again at its page and zoom.
  async replaceShown(fresh) {
    const shows = fresh.dataset.fileShows;
    const kept = shows === this.dataset.fileShows;
    if (kept && this.shows === "text") {
      this.code?.setText(this.text);
      return;
    }
    if (kept && shows === "html") {
      this.drawPage();
      return;
    }
    const html = fresh.querySelector("[data-file-html]");
    if (kept && shows === "markdown" && html) {
      this.q("html").replaceWith(html);
      this.drawMarkdown();
      return;
    }
    this.code?.destroy();
    this.code = null;
    this.pageEnd?.abort();
    this.page = null;
    this.dataset.fileShows = shows;
    const body = this.q("body");
    await window.app?.loadElements?.(fresh);
    if (!this.ac) return;
    this.seatPdf(fresh);
    body.replaceChildren(...fresh.querySelector("[data-file-body]").childNodes);
    await this.draw();
  }

  say(text, reload = false) {
    this.notice = text;
    this.q("notice").hidden = !text;
    this.q("notice-text").textContent = text;
    this.q("reload").hidden = !reload;
  }

  // Unsaved text asks before the page goes. A boosted request is aborted. On
  // back the address already changed, so the page's own is pushed again.
  guard(signal) {
    let asked = false;
    const stays = () => this.dirty && !asked && !window.confirm("Discard unsaved changes?");
    const cancel = (event) => {
      if (!stays()) return;
      event.detail.fetchOptions.signal = AbortSignal.abort();
      window.addEventListener("unhandledrejection", (rejected) => {
        if (rejected.reason?.name === "AbortError") rejected.preventDefault();
      }, { once: true });
    };
    window.addEventListener("pe:navigate", cancel, { signal });
    window.addEventListener("pe:form", cancel, { signal });
    window.addEventListener("pe:popstate", (event) => {
      if (!this.dirty || event.defaultPrevented || window.location.href === this.at) return;
      if (stays()) {
        event.preventDefault();
        window.history.pushState(null, "", this.at);
      } else {
        asked = true;
      }
    }, { signal });
    window.addEventListener("beforeunload", (event) => {
      if (!this.dirty) return;
      event.preventDefault();
      event.returnValue = "";
    }, { signal });
  }
}

function readText(view) {
  const script = view.querySelector("[data-file-text]");
  if (!script) return "";
  script.remove();
  return JSON.parse(script.textContent);
}

customElements.define("dc-file-view", FileView);
