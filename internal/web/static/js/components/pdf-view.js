import { el } from "@dc/dom";
import { openPdf, pdfViewer } from "@dc/pdf-lib";
import { paneAsk } from "@dc/pane-ask";

const STOPS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4, 6, 8];
// The smallest factor one press zooms by.
const STEP = 1.1;
const MAX_SCALE = STOPS[STOPS.length - 1];
// The space left and right of the pages together, set in pdf-view.css.
const MARGIN = 16;
// How long a zoomed page is only stretched before it is drawn sharp.
const DRAW_MS = 300;
const RESIZE_MS = 100;
const WHEEL_MAX = 25;

const between = (value, low, high) => Math.min(Math.max(value, low), high);
const iconOf = (name) => el("i", { class: `ti ${name}`, "aria-hidden": "true" });

const FAILURES = {
  PasswordException: "The PDF has a password, the viewer cannot open it.",
  InvalidPDFException: "The PDF is broken, the viewer cannot open it.",
  LibraryError: "The PDF viewer could not be loaded.",
};

// dc-pdf-view shows the PDF at src, name and download are for its Download. place
// is an object the caller keeps with the file, it holds the page and the zoom.
// dc:pdf-moved says that it changed.
class PdfView extends HTMLElement {
  connectedCallback() {
    // A move within the page resets the scroller.
    if (this.ac) return void this.land();
    this.ac = new AbortController();
    this.place ??= {};
    this.classList.add("dc-pdf");
    this.setAttribute("data-no-pe", "");
    void this.open();
  }

  disconnectedCallback() {
    queueMicrotask(() => {
      if (!this.isConnected) this.close();
    });
  }

  close() {
    this.ac?.abort();
    this.ac = null;
    clearTimeout(this.resizeTimer);
    cancelAnimationFrame(this.pinchFrame);
    this.view?.close();
    this.view = null;
    this.replaceChildren();
  }

  async open() {
    const { signal } = this.ac;
    const failed = (err) => { if (!signal.aborted) this.fail(err); };
    this.build(signal);
    try {
      const { lib, doc } = await openPdf(this.getAttribute("src"), { signal, failed });
      if (!signal.aborted) this.show(lib, doc, signal);
    } catch (err) {
      failed(err);
    }
  }

  build(signal) {
    const button = (label, icon, press) => {
      const node = el("button", { type: "button", class: "btn btn-icon btn-sm btn-ghost-secondary", title: label, ariaLabel: label, disabled: true }, iconOf(icon));
      node.addEventListener("click", press, { signal });
      return node;
    };
    this.pageEl = el("input", { type: "text", inputMode: "numeric", autocomplete: "off", class: "form-control form-control-sm dc-pdf-page", ariaLabel: "Page", value: "1", disabled: true });
    this.countEl = el("span", { class: "text-secondary text-nowrap" });
    this.scaleEl = el("span", { class: "text-secondary dc-pdf-scale", ariaLabel: "Zoom" });
    this.outEl = button("Zoom out", "ti-zoom-out", () => this.step(-1));
    this.inEl = button("Zoom in", "ti-zoom-in", () => this.step(1));
    this.fitEl = button("Fit to width", "ti-arrow-autofit-width", () => this.fit());
    this.barEl = el("div", { class: "dc-pdf-bar" },
      this.pageEl, this.countEl,
      el("div", { class: "d-flex align-items-center gap-1 mx-auto dc-pdf-zoom" }, this.outEl, this.scaleEl, this.inEl, this.fitEl),
      el("a", { class: "btn btn-icon btn-sm btn-ghost-secondary", href: this.getAttribute("download"), download: this.getAttribute("name"), title: "Download", ariaLabel: "Download" }, iconOf("ti-download")));
    this.pagesEl = el("div", { class: "pdfViewer" });
    this.scrollEl = el("div", { class: "dc-pdf-scroll", tabIndex: 0 }, this.pagesEl);
    this.waitEl = el("div", { class: "dc-pdf-wait", role: "status", ariaLabel: "Loading" }, el("span", { class: "spinner-border text-secondary" }));
    this.bodyEl = el("div", { class: "dc-pdf-body" }, this.scrollEl, this.waitEl);
    this.replaceChildren(this.barEl, this.bodyEl);
  }

  fail(err) {
    // A part of an open document can fail too, then its pages and controls go.
    this.close();
    this.ac = new AbortController();
    this.build(this.ac.signal);
    const broken = err.name === "PasswordException" || err.name === "InvalidPDFException";
    this.barEl.hidden = broken;
    this.bodyEl.replaceChildren(paneAsk({
      icon: "ti-file-type-pdf",
      name: this.getAttribute("name"),
      text: err.status === 401 ? "The session has expired." : FAILURES[err.name] || "The file could not be loaded.",
      action: broken ? "Download" : "Try again",
      actionIcon: broken ? "ti-download" : "ti-refresh",
      press: () => {
        if (broken) return void this.querySelector("a[download]").click();
        this.close();
        this.connectedCallback();
      },
    }));
  }

  show(lib, doc, signal) {
    this.view = pdfViewer(lib, { scroller: this.scrollEl, pages: this.pagesEl, signal });
    this.viewer = this.view.viewer;
    // Every page counts as large as the first until all are read, so the place is
    // set again then, unless the reader moved.
    this.target = this.place.page ? { ...this.place } : null;
    this.settled = false;
    this.view.on("pagesinit", () => {
      this.waitEl.remove();
      this.countEl.textContent = `/ ${doc.numPages}`;
      for (const node of [this.pageEl, this.outEl, this.inEl, this.fitEl]) node.disabled = false;
      if (this.place.scale) this.viewer.currentScale = this.place.scale;
      else this.fit();
      this.land();
    });
    this.view.on("pagesloaded", () => {
      this.settled = true;
      if (!this.place.scale) this.fit();
      if (this.target) this.land();
      this.target = null;
    });
    this.view.on("updateviewarea", ({ location }) => {
      if (this.target || !this.isConnected) return;
      Object.assign(this.place, { page: location.pageNumber, left: location.left, top: location.top });
      this.dispatchEvent(new CustomEvent("dc:pdf-moved"));
    });
    this.view.on("pagechanging", ({ pageNumber }) => {
      if (document.activeElement !== this.pageEl) this.pageEl.value = pageNumber;
    });
    this.view.on("scalechanging", ({ scale }) => { this.scaleEl.textContent = `${Math.round(scale * 100)}%`; });
    this.wire(signal);
    this.view.show(doc);
  }

  wire(signal) {
    const mine = () => { this.target = null; };
    for (const type of ["wheel", "touchstart", "pointerdown", "keydown"]) this.scrollEl.addEventListener(type, mine, { signal, passive: true });
    // Safari drops a selection made on focus, so a typed number would mix with the
    // old one.
    this.pageEl.addEventListener("focus", () => {
      this.pageEl.placeholder = this.pageEl.value;
      this.pageEl.value = "";
    }, { signal });
    // The number pad of a phone may have no Enter, so leaving the field jumps too.
    this.pageEl.addEventListener("blur", () => {
      this.goTo(parseInt(this.pageEl.value, 10));
      this.pageEl.value = this.viewer.currentPageNumber;
    }, { signal });
    this.pageEl.addEventListener("keydown", (e) => {
      if (e.key === "Escape") {
        // Escape would also close the sheet around the viewer.
        e.stopPropagation();
        this.pageEl.value = "";
      }
      if (e.key === "Enter" || e.key === "Escape") this.scrollEl.focus({ preventScroll: true });
    }, { signal });
    this.scrollEl.addEventListener("wheel", (e) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      this.zoom(this.viewer.currentScale * Math.exp(-between(e.deltaY, -WHEEL_MAX, WHEEL_MAX) / 100), this.pointAt(e.clientX, e.clientY));
    }, { signal, passive: false });
    this.scrollEl.addEventListener("touchstart", (e) => this.pinch(e), { signal, passive: false });
    const resized = new ResizeObserver(() => {
      clearTimeout(this.resizeTimer);
      this.resizeTimer = setTimeout(() => { if (!this.place.scale) this.fit(); }, RESIZE_MS);
    });
    resized.observe(this.scrollEl);
    signal.addEventListener("abort", () => resized.disconnect());
  }

  land() {
    const { page, left, top } = this.target || this.place;
    if (!page || !this.offsetParent || !this.viewer?.pdfDocument) return;
    this.viewer.scrollPageIntoView({
      pageNumber: Math.min(page, this.viewer.pagesCount),
      destArray: [null, { name: "XYZ" }, left, top, null],
      allowNegativeOffset: true,
      ignoreDestinationZoom: true,
    });
  }

  goTo(page) {
    if (!page) return;
    const target = { page: between(page, 1, this.viewer.pagesCount), left: null, top: null };
    this.target = this.settled ? null : target;
    this.viewer.currentPageNumber = target.page;
    // A zoom right after the jump starts from the place pdf.js noted last.
    this.viewer.update();
  }

  // The widest page sets the zoom, so none is cut off.
  fitScale() {
    let widest = 0;
    for (let i = 0; i < this.viewer.pagesCount; i += 1) {
      const page = this.viewer.getPageView(i);
      widest = Math.max(widest, page.width / page.scale);
    }
    return between((this.scrollEl.clientWidth - MARGIN) / widest, 0.1, MAX_SCALE);
  }

  fit() {
    if (!this.viewer?.pdfDocument || !this.scrollEl.clientWidth) return;
    this.place.scale = 0;
    this.viewer.currentScale = this.fitScale();
  }

  step(way) {
    const now = this.viewer.currentScale;
    const next = way > 0 ? STOPS.find((stop) => stop > now * STEP) : STOPS.findLast((stop) => stop < now / STEP);
    if (next) this.zoom(next, [this.scrollEl.clientWidth / 2, this.scrollEl.clientHeight / 2]);
  }

  // zoom keeps the point under origin in place, then moves it by pan.
  zoom(scale, origin, pan = null) {
    const { viewer } = this;
    const next = between(scale, Math.min(STOPS[0], this.fitScale()), MAX_SCALE);
    this.target = null;
    viewer.updateScale({ scaleFactor: next / viewer.currentScale, origin, pan, drawingDelay: DRAW_MS });
    this.place.scale = viewer.currentScale;
  }

  pointAt(x, y) {
    const box = this.scrollEl.getBoundingClientRect();
    return [x - box.left, y - box.top];
  }

  pinch(start) {
    if (start.touches.length !== 2) return;
    start.preventDefault();
    const read = ({ touches: [a, b] }) => ({
      span: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY) || 1,
      at: this.pointAt((a.clientX + b.clientX) / 2, (a.clientY + b.clientY) / 2),
    });
    const from = read(start);
    const scale = this.viewer.currentScale;
    let last = from.at;
    let now = null;
    const ac = new AbortController();
    const opts = { signal: AbortSignal.any([ac.signal, this.ac.signal]), passive: false };
    const apply = () => {
      this.pinchFrame = 0;
      if (!now) return;
      this.zoom((scale * now.span) / from.span, last, [now.at[0] - last[0], now.at[1] - last[1]]);
      last = now.at;
      now = null;
    };
    this.scrollEl.addEventListener("touchmove", (e) => {
      if (e.touches.length !== 2) return;
      if (e.cancelable) e.preventDefault();
      now = read(e);
      this.pinchFrame ||= requestAnimationFrame(apply);
    }, opts);
    const end = () => {
      ac.abort();
      cancelAnimationFrame(this.pinchFrame);
      apply();
    };
    for (const type of ["touchend", "touchcancel"]) this.scrollEl.addEventListener(type, end, opts);
  }
}

customElements.define("dc-pdf-view", PdfView);
