import { formatSize } from "@dc/editor-format";

export const ZOOM_STEP = 1.5;
export const SWIPE_PX = 60;
export const CLOSE_PX = 90;
const TAP_PX = 8;
const DOUBLE_MS = 300;
const DOUBLE_PX = 30;
const GLIDE_MS = 200;
const PICTURES = "img.dc-assistant-media";

export function fitScale(picture, box) {
  if (!picture.width || !picture.height || !box.width || !box.height) return 1;
  return Math.min(1, box.width / picture.width, box.height / picture.height);
}

export function maxScale(fit) {
  return Math.max(fit * 8, 4);
}

export function clampAxis(offset, content, box) {
  if (content <= box) return (box - content) / 2;
  return Math.min(0, Math.max(box - content, offset));
}

export function clampView(view, picture, box) {
  return {
    scale: view.scale,
    x: clampAxis(view.x, picture.width * view.scale, box.width),
    y: clampAxis(view.y, picture.height * view.scale, box.height),
  };
}

export function fitView(picture, box) {
  return clampView({ scale: fitScale(picture, box), x: 0, y: 0 }, picture, box);
}

export function zoomAt(view, scale, point, picture, box) {
  const fit = fitScale(picture, box);
  const next = Math.min(maxScale(fit), Math.max(fit, scale));
  const ratio = next / view.scale;
  return clampView({ scale: next, x: point.x - (point.x - view.x) * ratio, y: point.y - (point.y - view.y) * ratio }, picture, box);
}

export function isZoomed(view, picture, box) {
  return view.scale > fitScale(picture, box) * 1.001;
}

export function swipeOutcome(dx, dy) {
  if (Math.abs(dx) >= SWIPE_PX && Math.abs(dx) > Math.abs(dy) * 1.2) return dx < 0 ? "next" : "prev";
  if (dy >= CLOSE_PX && dy > Math.abs(dx) * 1.2) return "close";
  return "";
}

export function downloadURL(url) {
  const target = new URL(url, window.location.href);
  target.searchParams.set("download", "1");
  return target.origin === window.location.origin ? `${target.pathname}${target.search}` : target.href;
}

export function fileName(url) {
  const path = new URL(url, window.location.href).pathname;
  const last = path.slice(path.lastIndexOf("/") + 1);
  try {
    return decodeURIComponent(last);
  } catch {
    return last;
  }
}

export function contentLength(headers) {
  const length = Number(headers.get("Content-Length"));
  return Number.isFinite(length) && length > 0 ? length : 0;
}

export function pictureAt(target) {
  if (!(target instanceof Element)) return null;
  return target.closest(PICTURES) || target.closest("a")?.querySelector(`:scope > ${PICTURES}`) || null;
}

function itemOf(picture) {
  const url = picture.currentSrc || picture.src;
  return { url, name: fileName(url), alt: picture.alt || "", size: Number(picture.closest("a")?.dataset.size) || 0 };
}

const sizes = new Map();

function remoteSize(url) {
  if (!sizes.has(url)) {
    sizes.set(url, fetch(url, { method: "HEAD", credentials: "same-origin", cache: "no-store" })
      .then((response) => (response.ok ? contentLength(response.headers) : 0), () => 0));
  }
  return sizes.get(url);
}

class Viewer {
  constructor(dialog) {
    this.dialog = dialog;
    this.stage = dialog.querySelector("[data-viewer-stage]");
    this.picture = dialog.querySelector("[data-viewer-picture]");
    this.loading = dialog.querySelector("[data-viewer-loading]");
    this.name = dialog.querySelector("[data-viewer-name]");
    this.size = dialog.querySelector("[data-viewer-size]");
    this.count = dialog.querySelector("[data-viewer-count]");
    this.prev = dialog.querySelector("[data-viewer-prev]");
    this.next = dialog.querySelector("[data-viewer-next]");
    this.zoomOut = dialog.querySelector("[data-viewer-zoom-out]");
    this.zoomIn = dialog.querySelector("[data-viewer-zoom-in]");
    this.fit = dialog.querySelector("[data-viewer-fit]");
    this.download = dialog.querySelector("[data-viewer-download]");
    this.items = [];
    this.index = 0;
    this.root = null;
    this.opener = null;
    this.natural = { width: 0, height: 0 };
    this.view = { scale: 1, x: 0, y: 0 };
    this.drag = { x: 0, y: 0 };
    this.pointers = new Map();
    this.gesture = null;
    this.lastTap = null;
    this.seq = 0;
    this.keys = null;
    this.glideTimer = 0;
    this.wire();
  }

  open(root, items, index, opener) {
    if (!items.length) return;
    this.root = root;
    this.items = items;
    this.opener = opener;
    if (!this.dialog.open) this.dialog.showModal();
    this.keys?.abort();
    this.keys = new AbortController();
    document.addEventListener("keydown", (event) => this.onKey(event), { signal: this.keys.signal });
    this.show(index);
    if (window.matchMedia("(pointer: fine)").matches) this.dialog.querySelector("[data-viewer-close]").focus();
    else this.dialog.focus();
  }

  close() {
    if (this.dialog.open) this.dialog.close();
  }

  closeFor(root) {
    if (this.root === root) this.close();
  }

  wire() {
    this.dialog.addEventListener("close", () => this.closed());
    this.dialog.addEventListener("cancel", (event) => {
      event.preventDefault();
      this.close();
    });
    this.dialog.addEventListener("click", (event) => {
      if (event.target === this.dialog || event.target.classList.contains("dc-image-viewer-bar")) this.close();
    });
    this.dialog.querySelector("[data-viewer-close]").addEventListener("click", () => this.close());
    this.prev.addEventListener("click", () => this.step(-1));
    this.next.addEventListener("click", () => this.step(1));
    this.zoomIn.addEventListener("click", () => this.zoomBy(ZOOM_STEP));
    this.zoomOut.addEventListener("click", () => this.zoomBy(1 / ZOOM_STEP));
    this.fit.addEventListener("click", () => this.reset(true));
    this.picture.addEventListener("load", () => this.loaded());
    this.picture.addEventListener("error", () => this.failed());
    this.stage.addEventListener("pointerdown", (event) => this.onDown(event));
    this.stage.addEventListener("pointermove", (event) => this.onMove(event));
    this.stage.addEventListener("pointerup", (event) => this.onUp(event));
    this.stage.addEventListener("pointercancel", (event) => this.onUp(event, true));
    this.stage.addEventListener("wheel", (event) => this.onWheel(event), { passive: false });
    this.stage.addEventListener("dragstart", (event) => event.preventDefault());
    new ResizeObserver(() => {
      if (!this.dialog.open || !this.natural.width) return;
      this.view = isZoomed(this.view, this.natural, this.box()) ? clampView(this.view, this.natural, this.box()) : fitView(this.natural, this.box());
      this.apply();
    }).observe(this.stage);
  }

  closed() {
    this.keys?.abort();
    this.keys = null;
    this.seq += 1;
    this.pointers.clear();
    this.gesture = null;
    this.picture.removeAttribute("src");
    this.natural = { width: 0, height: 0 };
    const opener = this.opener;
    this.opener = null;
    this.root = null;
    this.items = [];
    if (opener?.isConnected) opener.focus({ preventScroll: true });
  }

  show(index) {
    this.index = Math.min(this.items.length - 1, Math.max(0, index));
    const item = this.items[this.index];
    const seq = ++this.seq;
    this.natural = { width: 0, height: 0 };
    this.drag = { x: 0, y: 0 };
    this.dialog.style.removeProperty("--dc-viewer-fade");
    this.dialog.classList.add("dc-image-viewer-waiting");
    this.loading.hidden = false;
    this.picture.alt = item.alt || item.name;
    this.picture.src = item.url;
    this.name.textContent = item.name;
    this.name.title = item.name;
    this.download.href = downloadURL(item.url);
    this.download.setAttribute("download", item.name);
    const many = this.items.length > 1;
    this.count.hidden = !many;
    this.count.textContent = many ? `${this.index + 1} / ${this.items.length}` : "";
    this.prev.hidden = !many;
    this.next.hidden = !many;
    this.prev.disabled = this.index === 0;
    this.next.disabled = this.index === this.items.length - 1;
    this.showSize(item.size);
    if (!item.size) {
      void remoteSize(item.url).then((size) => {
        if (seq !== this.seq) return;
        item.size = size;
        this.showSize(size);
      });
    }
    if (this.picture.complete && this.picture.naturalWidth) this.loaded();
    this.keepFocus();
  }

  showSize(size) {
    this.size.hidden = !size;
    this.size.textContent = size ? formatSize(size) : "";
  }

  loaded() {
    if (!this.dialog.open || !this.picture.getAttribute("src")) return;
    this.natural = { width: this.picture.naturalWidth || 1024, height: this.picture.naturalHeight || 768 };
    this.loading.hidden = true;
    this.dialog.classList.remove("dc-image-viewer-waiting");
    this.view = fitView(this.natural, this.box());
    this.apply();
  }

  failed() {
    this.loading.hidden = true;
  }

  step(delta) {
    const target = this.index + delta;
    if (target < 0 || target >= this.items.length) {
      this.springBack();
      return;
    }
    this.show(target);
  }

  box() {
    return { width: this.stage.clientWidth, height: this.stage.clientHeight };
  }

  center() {
    const box = this.box();
    return { x: box.width / 2, y: box.height / 2 };
  }

  zoomed() {
    return Boolean(this.natural.width) && isZoomed(this.view, this.natural, this.box());
  }

  zoomBy(factor, point = this.center()) {
    this.zoomTo(this.view.scale * factor, point, true);
  }

  zoomTo(scale, point, glide = false) {
    if (!this.natural.width) return;
    this.view = zoomAt(this.view, scale, point, this.natural, this.box());
    this.apply(glide);
  }

  reset(glide = false) {
    if (!this.natural.width) return;
    this.view = fitView(this.natural, this.box());
    this.apply(glide);
  }

  toggleZoom(point) {
    if (this.zoomed()) {
      this.reset(true);
      return;
    }
    const fit = fitScale(this.natural, this.box());
    this.zoomTo(Math.min(maxScale(fit), Math.max(fit * 2.5, 1)), point, true);
  }

  apply(glide = false) {
    this.dialog.classList.toggle("dc-image-viewer-glide", glide);
    clearTimeout(this.glideTimer);
    if (glide) this.glideTimer = setTimeout(() => this.dialog.classList.remove("dc-image-viewer-glide"), GLIDE_MS + 50);
    const { width, height } = this.natural;
    const { scale, x, y } = this.view;
    this.picture.style.width = `${width}px`;
    this.picture.style.height = `${height}px`;
    this.picture.style.transform = `translate(${x + this.drag.x}px, ${y + this.drag.y}px) scale(${scale})`;
    const zoomed = this.zoomed();
    const fit = fitScale(this.natural, this.box());
    this.dialog.classList.toggle("dc-image-viewer-zoomed", zoomed);
    this.zoomOut.disabled = !zoomed;
    this.fit.disabled = !zoomed;
    this.zoomIn.disabled = !width || scale >= maxScale(fit) * 0.999;
    this.dialog.dataset.zoom = width ? (scale / fit).toFixed(2) : "";
    this.keepFocus();
  }

  springBack() {
    this.drag = { x: 0, y: 0 };
    this.dialog.style.removeProperty("--dc-viewer-fade");
    this.apply(true);
  }

  keepFocus() {
    if (this.dialog.open && !this.dialog.contains(document.activeElement)) this.dialog.focus({ preventScroll: true });
  }

  point(event) {
    const rect = this.stage.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  pinchOf() {
    const [a, b] = [...this.pointers.values()];
    return { distance: Math.hypot(a.x - b.x, a.y - b.y) || 1, mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 } };
  }

  begin(point, kind) {
    this.gesture = { kind, start: point, view: { ...this.view }, moved: false };
  }

  onDown(event) {
    if (event.pointerType === "mouse" && event.button !== 0) return;
    if (event.target.closest("button, a")) return;
    this.stage.setPointerCapture?.(event.pointerId);
    this.pointers.set(event.pointerId, this.point(event));
    if (this.pointers.size === 1) {
      this.begin(this.point(event), this.zoomed() ? "pan" : "swipe");
      this.gesture.target = event.target;
      return;
    }
    if (this.pointers.size === 2 && this.natural.width) {
      const { distance, mid } = this.pinchOf();
      this.drag = { x: 0, y: 0 };
      this.dialog.style.removeProperty("--dc-viewer-fade");
      this.gesture = { kind: "pinch", distance, mid, view: { ...this.view }, moved: true };
    }
  }

  onMove(event) {
    if (!this.pointers.has(event.pointerId) || !this.gesture) return;
    const point = this.point(event);
    this.pointers.set(event.pointerId, point);
    const gesture = this.gesture;
    if (gesture.kind === "pinch") {
      if (this.pointers.size < 2) return;
      const { distance, mid } = this.pinchOf();
      const fit = fitScale(this.natural, this.box());
      const scale = Math.min(maxScale(fit), Math.max(fit, gesture.view.scale * (distance / gesture.distance)));
      const ratio = scale / gesture.view.scale;
      this.view = clampView({
        scale,
        x: mid.x - (gesture.mid.x - gesture.view.x) * ratio,
        y: mid.y - (gesture.mid.y - gesture.view.y) * ratio,
      }, this.natural, this.box());
      this.apply();
      return;
    }
    const dx = point.x - gesture.start.x;
    const dy = point.y - gesture.start.y;
    if (!gesture.moved && Math.hypot(dx, dy) < TAP_PX) return;
    gesture.moved = true;
    if (gesture.kind === "pan") {
      this.view = clampView({ scale: gesture.view.scale, x: gesture.view.x + dx, y: gesture.view.y + dy }, this.natural, this.box());
      this.apply();
      return;
    }
    if (!this.natural.width) return;
    const down = Math.abs(dy) > Math.abs(dx);
    this.drag = down ? { x: 0, y: Math.max(0, dy) } : { x: dx, y: 0 };
    if (down) this.dialog.style.setProperty("--dc-viewer-fade", String(Math.max(0.4, 1 - Math.max(0, dy) / 400)));
    else this.dialog.style.removeProperty("--dc-viewer-fade");
    this.apply();
  }

  onUp(event, cancelled = false) {
    if (!this.pointers.has(event.pointerId)) return;
    const point = this.pointers.get(event.pointerId);
    this.pointers.delete(event.pointerId);
    const gesture = this.gesture;
    if (!gesture) return;
    if (gesture.kind === "pinch") {
      if (this.pointers.size === 1) {
        const [rest] = this.pointers.values();
        this.begin(rest, "pan");
        this.gesture.moved = true;
      } else if (this.pointers.size === 0) {
        this.gesture = null;
      }
      return;
    }
    if (this.pointers.size) return;
    this.gesture = null;
    if (cancelled) {
      this.springBack();
      return;
    }
    if (!gesture.moved) {
      this.tap(point, gesture.target, event.timeStamp);
      return;
    }
    if (gesture.kind !== "swipe") return;
    const outcome = swipeOutcome(point.x - gesture.start.x, point.y - gesture.start.y);
    if (outcome === "close") this.close();
    else if (outcome === "next" && this.index < this.items.length - 1) this.show(this.index + 1);
    else if (outcome === "prev" && this.index > 0) this.show(this.index - 1);
    else this.springBack();
  }

  tap(point, target, time) {
    if (target !== this.picture) {
      this.lastTap = null;
      this.close();
      return;
    }
    const last = this.lastTap;
    if (last && time - last.time < DOUBLE_MS && Math.hypot(point.x - last.x, point.y - last.y) < DOUBLE_PX) {
      this.lastTap = null;
      this.toggleZoom(point);
      return;
    }
    this.lastTap = { ...point, time };
  }

  onWheel(event) {
    event.preventDefault();
    if (!this.natural.width) return;
    const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? this.box().height : 1;
    this.zoomTo(this.view.scale * Math.exp(-event.deltaY * unit * 0.002), this.point(event));
  }

  onKey(event) {
    if (!this.dialog.open || event.ctrlKey || event.metaKey || event.altKey) return;
    switch (event.key) {
      case "ArrowLeft":
        event.preventDefault();
        this.step(-1);
        return;
      case "ArrowRight":
        event.preventDefault();
        this.step(1);
        return;
      case "+":
      case "=":
        event.preventDefault();
        this.zoomBy(ZOOM_STEP);
        return;
      case "-":
        event.preventDefault();
        this.zoomBy(1 / ZOOM_STEP);
        return;
      case "0":
        event.preventDefault();
        this.reset(true);
        return;
      case "Tab":
        event.preventDefault();
        this.cycleFocus(event.shiftKey ? -1 : 1);
    }
  }

  cycleFocus(direction) {
    const controls = [...this.dialog.querySelectorAll("button, a[href]")].filter((node) => !node.disabled && node.getClientRects().length);
    if (!controls.length) return;
    const at = controls.indexOf(document.activeElement);
    const next = at < 0 ? (direction > 0 ? 0 : controls.length - 1) : (at + direction + controls.length) % controls.length;
    controls[next].focus();
  }
}

let viewer = null;

function theViewer() {
  const dialog = document.querySelector("[data-image-viewer]");
  if (!dialog) return null;
  if (viewer?.dialog !== dialog) viewer = new Viewer(dialog);
  return viewer;
}

export function watchPictures(root, { signal }) {
  if (!root) return;
  root.addEventListener("click", (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const picture = pictureAt(event.target);
    if (!picture || !root.contains(picture)) return;
    const view = theViewer();
    if (!view) return;
    event.preventDefault();
    const pictures = [...root.querySelectorAll(PICTURES)].filter((node) => node.getAttribute("src"));
    view.open(root, pictures.map(itemOf), Math.max(0, pictures.indexOf(picture)), picture.closest("a") || picture);
  }, { signal });
  signal.addEventListener("abort", () => viewer?.closeFor(root), { once: true });
}
