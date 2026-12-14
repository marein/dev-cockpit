import { confirm, isVisible } from "@dc/dialog";
import { notifyError } from "@dc/toast";
import { encodePicture, freeCanvas, loadPicture, makeCanvas } from "@dc/picture";
import { caretIn, paintMark, TEXT_LINE, TEXT_WEIGHT } from "@dc/picture-marks";
import { grabCrop, paintCrop, pullCrop } from "@dc/picture-crop";

const ZOOM_STEPS = 8;
const ZOOM_PIXEL = 4;
const WHEEL_ZOOM = 0.01;
const WHEEL_REACH = 50;
const WHEEL_LINE = 16;
const POINT_GAP = 0.75;
const TAP_REACH = 8;
const SHAPE_LEAST = 4;
const CROP_REACH = 22;
const CROP_LEAST = 16;
const BAR_GAP = 8;

const clamp = (value, low, high) => Math.min(high, Math.max(low, value));

// The editor of a picture: a full screen dialog that draws and writes on it
// and crops it. Whoever wants one edited asks through dc:edit-picture with
// the picture (a URL or a blob), its name, the most bytes the result may
// have and a save that takes the edited file. The dialog stays until that
// save went through.
//
// Every edit keeps the picture's own pixels as its coordinates, a crop too,
// so what was drawn before a crop stays where it is and comes back with it.
class ImageEditor extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const signal = this.ac.signal;
    this.modal = this.querySelector("[data-image-editor]");
    this.stage = this.querySelector("[data-image-stage]");
    this.canvas = this.querySelector("[data-image-canvas]");
    this.loading = this.querySelector("[data-image-loading]");
    this.undoButton = this.querySelector("[data-image-undo]");
    this.redoButton = this.querySelector("[data-image-redo]");
    this.saveButton = this.querySelector("[data-image-save]");
    this.picksRow = this.querySelector("[data-image-picks]");
    this.cropRow = this.querySelector("[data-image-crop]");
    this.applyButton = this.querySelector("[data-image-crop-apply]");
    this.box = this.querySelector("[data-image-text]");
    this.bar = this.querySelector("[data-image-text-bar]");
    this.field = this.querySelector("[data-image-text-field]");
    if (!this.modal || !this.stage || !this.canvas || !this.box || !this.bar || !this.field) return;
    Object.assign(this.box.style, { fontWeight: TEXT_WEIGHT, lineHeight: TEXT_LINE });
    this.reset();
    document.addEventListener("dc:edit-picture", (event) => {
      if (this.job || !window.bootstrap) return;
      event.preventDefault();
      void this.open(event.detail);
    }, { signal });
    this.modal.addEventListener("hidden.bs.modal", () => this.clear(), { signal });
    // On the document, not the dialog: the focus falls back to the body
    // when a focused button turns disabled and while a question closes, and
    // Escape and undo have to work there too.
    document.addEventListener("keydown", (event) => this.onKey(event), { capture: true, signal });
    this.querySelector("[data-image-close]")?.addEventListener("click", () => void this.close(), { signal });
    this.undoButton?.addEventListener("click", () => this.undo(), { signal });
    this.redoButton?.addEventListener("click", () => this.redo(), { signal });
    this.saveButton?.addEventListener("click", () => void this.save(), { signal });
    this.applyButton?.addEventListener("click", () => this.onApply(), { signal });
    this.modal.addEventListener("change", (event) => this.onPick(event), { signal });
    // A lift does not always arrive: iOS drops one now and then, and whoever
    // waits for it alone counts every later finger as a second one. A first
    // pointer down says no other is, so what stands from before ends here.
    this.modal.addEventListener("pointerdown", (event) => { if (event.isPrimary) this.letGo(); }, { capture: true, signal });
    this.stage.addEventListener("pointerdown", (event) => this.onDown(event), { signal });
    this.stage.addEventListener("pointermove", (event) => this.onMove(event), { signal });
    this.stage.addEventListener("pointerup", (event) => this.onUp(event, true), { signal });
    this.stage.addEventListener("pointercancel", (event) => this.onUp(event, false), { signal });
    // Taken, a touch on the stage starts no gesture of the browser's own: a
    // quick stroke would end in a fling, and the tap that follows a fling is
    // swallowed, the tool one reaches for stays untouched. The text's box
    // answers its own touches.
    for (const type of ["touchstart", "touchmove"]) {
      this.stage.addEventListener(type, (event) => {
        if (event.cancelable && !this.box.contains(event.target)) event.preventDefault();
      }, { passive: false, signal });
    }
    for (const type of ["touchstart", "touchmove", "touchend", "touchcancel"]) {
      this.box.addEventListener(type, (event) => this.onFinger(event), { passive: false, signal });
    }
    this.box.addEventListener("pointerdown", (event) => this.onGrip(event), { signal });
    window.addEventListener("pointermove", (event) => this.onDrag(event), { signal });
    for (const type of ["pointerup", "pointercancel"]) {
      window.addEventListener(type, (event) => { if (this.grip?.id === event.pointerId && !this.grip.finger) this.grip = null; }, { capture: true, signal });
    }
    this.field.addEventListener("input", () => this.grown(), { signal });
    this.querySelector("[data-image-text-delete]")?.addEventListener("click", () => this.dropText(), { signal });
    this.querySelector("[data-image-text-done]")?.addEventListener("click", () => this.placeText(), { signal });
    // A pick takes the focus with it where the engine focuses what a label
    // names, and the phone's keyboard would close on every color: the field
    // of a text being typed takes it back.
    this.picksRow?.addEventListener("pointerdown", () => { this.typing = Boolean(this.text) && document.activeElement === this.field; }, { signal });
    this.picksRow?.addEventListener("click", (event) => {
      if (!event.target.matches("input")) return;
      if (this.typing && this.text) this.field.focus({ preventScroll: true });
      this.typing = false;
    }, { signal });
    this.modal.addEventListener("wheel", (event) => this.onWheel(event), { passive: false, signal });
    for (const type of ["resize", "scroll"]) window.visualViewport?.addEventListener(type, () => this.fitScreen(), { signal });
    this.sizes = new ResizeObserver(() => this.resize());
    this.sizes.observe(this.stage);
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
    this.sizes?.disconnect();
    this.clear();
  }

  reset() {
    this.job = null;
    this.picture = null;
    this.inked = null;
    this.area = null;
    this.edits = [];
    this.undone = [];
    this.draft = null;
    this.text = null;
    this.grip = null;
    this.crop = null;
    this.touches = new Map();
    this.pinch = null;
    this.pinched = false;
    this.view = null;
    this.saving = false;
  }

  async open({ source, name, maxBytes, save }) {
    const job = { name, maxBytes, save };
    this.job = job;
    this.opener = document.activeElement;
    this.loading.hidden = false;
    this.pickTool("pen");
    this.fitScreen();
    window.bootstrap.Modal.getOrCreateInstance(this.modal).show();
    let picture;
    try {
      picture = await loadPicture(source);
    } catch {
      if (this.job !== job) return;
      notifyError("The picture could not be opened.");
      this.hide();
      return;
    }
    if (this.job !== job) {
      freeCanvas(picture);
      return;
    }
    this.picture = picture;
    this.inked = makeCanvas(1, 1);
    this.rebuild();
    this.loading.hidden = true;
    this.sync();
    this.resize();
  }

  hide() {
    window.bootstrap?.Modal.getInstance(this.modal)?.hide();
  }

  clear() {
    window.cancelAnimationFrame(this.frame);
    this.frame = 0;
    freeCanvas(this.picture);
    freeCanvas(this.inked);
    freeCanvas(this.canvas);
    const opener = this.opener;
    this.opener = null;
    this.dropText();
    this.reset();
    this.sync();
    if (this.modal) Object.assign(this.modal.style, { top: "", height: "" });
    if (opener?.isConnected) opener.focus();
  }

  // The phone's keyboard takes its room from the visual viewport alone, the
  // dialog would keep its foot and the text being typed behind it.
  fitScreen() {
    const viewport = window.visualViewport;
    if (!this.job || !viewport) return;
    Object.assign(this.modal.style, { top: `${viewport.offsetTop}px`, height: `${viewport.height}px` });
  }

  dirty() {
    return this.edits.length > 0 || Boolean(this.text && this.field.value.trim()) || Boolean(this.cropped());
  }

  async close() {
    if (!this.job || this.saving) return;
    if (this.dirty() && !(await confirm({ title: "Discard your edits?", text: "The picture stays as it was.", kind: "danger", confirmText: "Discard" }))) return;
    this.hide();
  }

  async save() {
    const job = this.job;
    if (!job || !this.inked || this.saving) return;
    this.dropDraft();
    this.placeText();
    this.applyCrop();
    if (!this.edits.length) {
      this.hide();
      return;
    }
    this.saving = true;
    this.sync();
    try {
      await job.save(await encodePicture(this.inked, job.name, job.maxBytes));
    } catch (error) {
      if (this.job !== job) return;
      this.saving = false;
      this.sync();
      notifyError(`The picture was not saved. ${error.message || ""}`.trim());
      return;
    }
    if (this.job !== job) return;
    this.saving = false;
    this.hide();
  }

  sync() {
    const ready = Boolean(this.inked) && !this.saving;
    const cropped = ready && Boolean(this.cropped());
    if (this.undoButton) this.undoButton.disabled = !ready || !(this.edits.length || this.text || cropped);
    if (this.redoButton) this.redoButton.disabled = !ready || !this.undone.length;
    if (this.applyButton) this.applyButton.disabled = !cropped;
    if (this.saveButton) {
      this.saveButton.disabled = !ready;
      this.saveButton.classList.toggle("btn-loading", this.saving);
    }
  }

  onKey(event) {
    if (!this.job || isVisible() || event.isComposing) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      if (this.text) this.placeText();
      else if (this.cropped()) this.resetCrop();
      else void this.close();
      return;
    }
    if (event.target === this.field) return;
    if (!(event.ctrlKey || event.metaKey) || event.altKey || event.key.toLowerCase() !== "z") return;
    event.preventDefault();
    event.stopPropagation();
    if (event.shiftKey) this.redo();
    else this.undo();
  }

  tool() {
    return this.querySelector("[data-image-tools] input:checked")?.value || "pen";
  }

  pickTool(value) {
    const input = this.querySelector(`[data-image-tools] input[value="${value}"]`);
    if (input) input.checked = true;
    this.onTool();
  }

  onTool() {
    const tool = this.tool();
    this.placeText();
    if (tool !== "crop") this.drawing = tool;
    this.crop = tool === "crop" && this.area ? this.whole() : null;
    this.stage.dataset.tool = tool;
    if (this.picksRow) this.picksRow.hidden = tool === "crop";
    if (this.cropRow) this.cropRow.hidden = tool !== "crop";
    this.sync();
    this.render();
  }

  onPick(event) {
    if (event.target.name === "dc-image-tool") {
      this.onTool();
      return;
    }
    if (!this.text) return;
    const { color, size } = this.picks();
    Object.assign(this.text, { color, size });
    this.grown();
  }

  picks() {
    const color = this.querySelector("[data-image-colors] input:checked + span");
    const size = this.querySelector("[data-image-sizes] input:checked");
    return {
      color: color ? getComputedStyle(color).backgroundColor : "#000",
      width: Math.max(1, (Number(size?.value) || 1) * this.unit),
      size: Math.max(1, (Number(size?.dataset.text) || 1) * this.unit),
    };
  }

  rebuild() {
    const area = this.edits.findLast((edit) => edit.kind === "crop") || { x: 0, y: 0, width: this.picture.width, height: this.picture.height };
    this.area = area;
    this.inked.width = area.width;
    this.inked.height = area.height;
    const ctx = this.inked.getContext("2d");
    ctx.setTransform(1, 0, 0, 1, -area.x, -area.y);
    ctx.drawImage(this.picture, 0, 0);
    this.edits.forEach((edit) => paintMark(ctx, edit));
  }

  shown(edit) {
    if (edit.kind === "crop") {
      this.view = null;
      if (this.crop) this.crop = this.whole();
      this.resize();
    }
    this.sync();
    this.render();
  }

  add(edit) {
    this.edits.push(edit);
    if (edit.kind === "crop") {
      this.rebuild();
    } else {
      const ctx = this.inked.getContext("2d");
      ctx.setTransform(1, 0, 0, 1, -this.area.x, -this.area.y);
      paintMark(ctx, edit);
    }
    this.shown(edit);
  }

  commit(edit) {
    this.undone = [];
    this.add(edit);
  }

  undo() {
    if (!this.inked || this.saving || this.draft) return;
    if (this.text) {
      if (!this.placeText()) return;
    } else if (this.cropped()) {
      this.resetCrop();
      return;
    }
    const edit = this.edits.pop();
    if (!edit) return;
    this.undone.push(edit);
    this.rebuild();
    this.shown(edit);
  }

  redo() {
    if (!this.inked || this.saving || this.draft) return;
    this.placeText();
    const edit = this.undone.pop();
    if (edit) this.add(edit);
  }

  resize() {
    const width = this.stage.clientWidth;
    const height = this.stage.clientHeight;
    if (!this.job || !width || !height) return;
    const ratio = window.devicePixelRatio || 1;
    this.canvas.width = Math.round(width * ratio);
    this.canvas.height = Math.round(height * ratio);
    this.size = { width, height, ratio };
    if (!this.inked) return;
    // While a text is typed the stage shrinks for the keyboard and grows
    // back: the picture keeps its scale, and so do the sizes of the picks.
    const fitted = !this.view || (this.view.scale <= this.fit && !this.text);
    this.fit = Math.min(1, width / this.inked.width, height / this.inked.height);
    this.most = Math.max(this.fit * ZOOM_STEPS, ZOOM_PIXEL);
    if (!this.text) this.unit = 1 / this.fit;
    if (fitted) this.view = { scale: this.fit, x: 0, y: 0 };
    this.zoom(1, { x: width / 2, y: height / 2 });
    this.draw();
    this.reveal();
  }

  zoom(factor, at) {
    const scale = clamp(this.view.scale * factor, this.fit, this.most);
    const change = scale / this.view.scale;
    this.view.x = at.x - (at.x - this.view.x) * change;
    this.view.y = at.y - (at.y - this.view.y) * change;
    this.view.scale = scale;
    this.pan(0, 0);
  }

  pan(dx, dy) {
    const { width, height } = this.size;
    const w = this.inked.width * this.view.scale;
    const h = this.inked.height * this.view.scale;
    this.view.x = w <= width ? (width - w) / 2 : clamp(this.view.x + dx, width - w, 0);
    this.view.y = h <= height ? (height - h) / 2 : clamp(this.view.y + dy, height - h, 0);
  }

  render() {
    if (this.frame) return;
    this.frame = window.requestAnimationFrame(() => {
      this.frame = 0;
      this.draw();
    });
  }

  draw() {
    if (!this.inked || !this.view) return;
    const ctx = this.canvas.getContext("2d");
    const { ratio } = this.size;
    const { scale, x, y } = this.view;
    const { area, crop } = this;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, this.canvas.width, this.canvas.height);
    ctx.setTransform(ratio * scale, 0, 0, ratio * scale, ratio * x, ratio * y);
    ctx.imageSmoothingQuality = "high";
    ctx.drawImage(this.inked, 0, 0);
    if (this.draft) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(0, 0, area.width, area.height);
      ctx.clip();
      ctx.translate(-area.x, -area.y);
      paintMark(ctx, this.draft);
      ctx.restore();
    }
    if (crop) {
      const across = (at) => ratio * (x + (at - area.x) * scale);
      const down = (at) => ratio * (y + (at - area.y) * scale);
      paintCrop(ctx,
        { left: across(area.x), top: down(area.y), right: across(area.x + area.width), bottom: down(area.y + area.height) },
        { left: across(crop.x0), top: down(crop.y0), right: across(crop.x1), bottom: down(crop.y1) },
        ratio);
    }
    this.layText();
  }

  at(event) {
    const box = this.stage.getBoundingClientRect();
    return { x: event.clientX - box.left, y: event.clientY - box.top };
  }

  inPicture(event, margin) {
    const { x, y } = this.at(event);
    const { area, view } = this;
    const point = { x: (x - view.x) / view.scale + area.x, y: (y - view.y) / view.scale + area.y };
    if (margin === undefined) return point;
    return {
      x: clamp(point.x, area.x + margin, area.x + area.width - margin),
      y: clamp(point.y, area.y + margin, area.y + area.height - margin),
    };
  }

  span() {
    const [a, b] = [...this.touches.values()];
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, far: Math.hypot(a.x - b.x, a.y - b.y) || 1 };
  }

  dropDraft() {
    const draft = this.draft;
    if (!draft) return;
    this.draft = null;
    if (draft.kind === "crop") this.crop = draft.before;
    this.render();
  }

  begin(event) {
    const tool = this.tool();
    if (tool === "text") return { kind: "tap", from: this.at(event) };
    if (tool === "crop") {
      const grab = grabCrop(this.crop, this.inPicture(event), CROP_REACH / this.view.scale, !this.cropped());
      return { kind: "crop", before: this.crop, grab };
    }
    const { color, width } = this.picks();
    if (tool === "pen") return { kind: "pen", color, width, points: [this.inPicture(event)] };
    const margin = tool === "rect" ? width / 2 : 0;
    const from = this.inPicture(event, margin);
    return { kind: tool, color, width, margin, start: this.inPicture(event), from, to: from };
  }

  onDown(event) {
    if (!this.inked || !this.view || this.saving || this.box.contains(event.target)) return;
    const touch = event.pointerType === "touch";
    if (touch && (!this.draft || this.draft.touch)) {
      this.touches.set(event.pointerId, this.at(event));
      if (this.touches.size > 1) {
        // A second finger means zoom and pan, and what the first one drew on
        // its way down was never meant as an edit.
        this.dropDraft();
        this.pinched = true;
        this.pinch = this.span();
        return;
      }
    }
    if (this.draft || this.pinched || (!touch && event.button !== 0)) return;
    event.preventDefault();
    this.stage.setPointerCapture(event.pointerId);
    this.draft = { ...this.begin(event), id: event.pointerId, touch };
    this.render();
  }

  onMove(event) {
    if (this.touches.has(event.pointerId)) {
      this.touches.set(event.pointerId, this.at(event));
      if (this.pinch && this.touches.size > 1) {
        const now = this.span();
        this.zoom(now.far / this.pinch.far, this.pinch);
        this.pan(now.x - this.pinch.x, now.y - this.pinch.y);
        this.pinch = now;
        this.render();
        return;
      }
    }
    const draft = this.draft;
    if (!draft || draft.id !== event.pointerId) return;
    if (draft.kind === "tap") {
      const now = this.at(event);
      if (Math.hypot(now.x - draft.from.x, now.y - draft.from.y) > TAP_REACH) draft.moved = true;
      return;
    }
    if (draft.kind === "crop") {
      this.crop = pullCrop(draft.grab, this.inPicture(event), this.whole());
    } else if (draft.kind === "pen") {
      const points = draft.points;
      const gap = POINT_GAP / this.view.scale;
      const events = event.getCoalescedEvents?.() || [];
      for (const one of events.length ? events : [event]) {
        const point = this.inPicture(one);
        const last = points[points.length - 1];
        if (Math.hypot(point.x - last.x, point.y - last.y) >= gap) points.push(point);
      }
    } else {
      draft.to = this.inPicture(event, draft.margin);
    }
    this.render();
  }

  onUp(event, done) {
    if (this.touches.delete(event.pointerId)) {
      this.pinch = this.touches.size > 1 ? this.span() : null;
      if (!this.touches.size) this.pinched = false;
    }
    const draft = this.draft;
    if (!draft || draft.id !== event.pointerId) return;
    if (!done) {
      this.dropDraft();
      return;
    }
    this.draft = null;
    const { id, touch, margin, start, ...mark } = draft;
    const { area } = this;
    const { scale } = this.view;
    if (draft.kind === "tap") {
      if (!draft.moved) this.tapText(event);
    } else if (draft.kind === "crop") {
      if (Math.min(this.crop.x1 - this.crop.x0, this.crop.y1 - this.crop.y0) * scale < CROP_LEAST) this.crop = draft.before;
      this.sync();
    } else if (draft.kind === "pen") {
      const reach = mark.width / 2;
      const inside = mark.points.some((p) => p.x > area.x - reach && p.y > area.y - reach && p.x < area.x + area.width + reach && p.y < area.y + area.height + reach);
      if (inside) this.commit(mark);
    } else if (Math.hypot(mark.to.x - mark.from.x, mark.to.y - mark.from.y) * scale >= SHAPE_LEAST && !this.beside(start, this.inPicture(event))) {
      this.commit(mark);
    }
    this.render();
  }

  // A drag that stayed beside the picture would leave a shape flat on its
  // edge.
  beside(from, to) {
    const { x, y, width, height } = this.area;
    const off = (low, high, a, b) => (a < low && b < low) || (a > high && b > high);
    return off(x, x + width, from.x, to.x) || off(y, y + height, from.y, to.y);
  }

  whole() {
    const { x, y, width, height } = this.area;
    return { x0: x, y0: y, x1: x + width, y1: y + height };
  }

  cropped() {
    const { crop, area } = this;
    if (!crop || !area) return null;
    const x = Math.round(crop.x0);
    const y = Math.round(crop.y0);
    const width = Math.max(1, Math.round(crop.x1) - x);
    const height = Math.max(1, Math.round(crop.y1) - y);
    if (x === area.x && y === area.y && width === area.width && height === area.height) return null;
    return { x, y, width, height };
  }

  resetCrop() {
    this.crop = this.whole();
    this.sync();
    this.render();
  }

  applyCrop() {
    const frame = this.cropped();
    if (frame) this.commit({ kind: "crop", ...frame });
  }

  onApply() {
    if (this.saving) return;
    this.applyCrop();
    this.pickTool(this.drawing || "pen");
  }

  // A text stays inside the picture as far as it fits: what runs past the
  // edge would be cut once it is placed.
  hold(x, y) {
    const { area, field } = this;
    const { scale } = this.view;
    return {
      x: clamp(x, area.x, Math.max(area.x, area.x + area.width - field.offsetWidth / scale)),
      y: clamp(y, area.y, Math.max(area.y, area.y + area.height - field.offsetHeight / scale)),
    };
  }

  tapText(event) {
    if (this.text && this.field.value.trim()) {
      this.placeText();
      return;
    }
    const { color, size } = this.picks();
    const point = this.inPicture(event);
    this.text = { color, size, x: point.x, y: point.y - (size * TEXT_LINE) / 2 };
    this.family = getComputedStyle(this.field).fontFamily;
    this.box.hidden = false;
    this.layText();
    this.field.focus({ preventScroll: true });
    this.reveal();
    this.sync();
  }

  baseline() {
    const line = document.createElement("div");
    const foot = document.createElement("span");
    line.style.cssText = "position: absolute; visibility: hidden;";
    foot.style.display = "inline-block";
    line.append("x", foot);
    this.box.append(line);
    const base = foot.getBoundingClientRect().bottom - line.getBoundingClientRect().top;
    line.remove();
    return base;
  }

  placeText() {
    const text = this.text;
    if (!text) return false;
    const lines = this.field.value.replace(/\s+$/, "").split("\n");
    const base = this.baseline() / this.view.scale;
    this.dropText();
    if (!lines.some((line) => line.trim())) return false;
    this.commit({ kind: "text", ...text, lines, base, family: this.family });
    return true;
  }

  dropText() {
    if (!this.text) return;
    this.text = null;
    this.grip = null;
    this.field.blur();
    this.field.value = "";
    this.box.hidden = true;
    this.sync();
  }

  // A drag moves the box alone: the field a finger lies on keeps its size,
  // so the keyboard's field is not laid out anew under it on every move.
  layText(dragged) {
    const text = this.text;
    if (!text || !this.view) return;
    const { field, box, bar, area } = this;
    const { scale, x, y } = this.view;
    if (!dragged) {
      field.style.color = text.color;
      box.style.fontSize = `${text.size * scale}px`;
      field.style.width = "0";
      field.style.height = "0";
      field.style.width = `${field.scrollWidth + 2}px`;
      field.style.height = `${field.scrollHeight}px`;
    }
    Object.assign(text, this.hold(text.x, text.y));
    const left = x + (text.x - area.x) * scale;
    const top = y + (text.y - area.y) * scale;
    box.style.transform = `translate(${left}px, ${top}px)`;
    box.toggleAttribute("data-below", top < bar.offsetHeight + BAR_GAP);
    bar.style.transform = `translateX(${clamp(left, 0, Math.max(0, this.size.width - bar.offsetWidth)) - left}px)`;
  }

  grown() {
    this.layText();
    this.reveal();
  }

  reveal() {
    if (!this.text || !this.view) return;
    const { width, height } = this.size;
    const stage = this.stage.getBoundingClientRect();
    const box = this.box.getBoundingClientRect();
    const top = box.top - stage.top - this.bar.offsetHeight - BAR_GAP;
    const left = box.left - stage.left;
    const dy = top < 0 ? -top : Math.min(0, Math.max(height - BAR_GAP - (box.bottom - stage.top), -top));
    const dx = left < 0 ? -left : Math.min(0, Math.max(width - (box.right - stage.left), -left));
    if (!dx && !dy) return;
    this.pan(dx, dy);
    this.draw();
  }

  letGo() {
    this.grip = null;
    this.touches.clear();
    this.pinch = null;
    this.pinched = false;
    this.dropDraft();
  }

  // A finger on the text or on its move button drags the text, by touch
  // events and taken at its touchstart. iOS gives a touch that nobody took
  // there to its own gestures as soon as the field has the focus, the caret
  // that follows the finger, the loupe and the callout, and sends the page
  // no more moves and not always an end. A taken touch has its moves, its
  // end and its cancel sent to the element it began on wherever it goes, the
  // keyboard open or not. The tap the system no longer answers sets the
  // caret here. The two buttons beside keep their touch, it is their click.
  onFinger(event) {
    if (event.type === "touchstart") {
      if (!this.text || this.saving || event.target.closest("[data-image-text-delete], [data-image-text-done]")) return;
      if (event.cancelable) event.preventDefault();
      const touch = event.changedTouches[0];
      const handle = Boolean(event.target.closest("[data-image-text-move]"));
      this.grip = event.touches.length > 1 ? null : { finger: true, id: touch.identifier, from: this.at(touch), x: this.text.x, y: this.text.y, moved: handle, tap: !handle };
      return;
    }
    const grip = this.grip;
    const touch = grip?.finger && this.text && [...event.changedTouches].find((one) => one.identifier === grip.id);
    if (!touch) return;
    if (event.cancelable) event.preventDefault();
    if (event.type === "touchmove") {
      this.dragTo(grip, touch);
      return;
    }
    this.grip = null;
    if (event.type === "touchend" && grip.tap && !grip.moved) this.setCaret(touch);
  }

  setCaret(point) {
    const box = this.field.getBoundingClientRect();
    this.field.focus({ preventScroll: true });
    const at = caretIn(this.field.value, this.family, this.text.size * this.view.scale, point.clientX - box.left, point.clientY - box.top);
    this.field.setSelectionRange(at, at);
  }

  // A mouse sets the caret and selects in the text, it moves it by the move
  // button. Its moves and its lift are heard on the window, so they arrive
  // wherever the pointer went, and a move without a button ends a drag whose
  // lift was lost.
  onGrip(event) {
    if (!this.text || this.saving || event.pointerType === "touch" || !event.target.closest("[data-image-text-move]")) return;
    event.preventDefault();
    this.grip = { id: event.pointerId, from: this.at(event), x: this.text.x, y: this.text.y, moved: true };
  }

  onDrag(event) {
    const grip = this.grip;
    if (!grip || grip.finger || grip.id !== event.pointerId || !this.text) return;
    if (event.buttons) this.dragTo(grip, event);
    else this.grip = null;
  }

  dragTo(grip, point) {
    const now = this.at(point);
    if (!grip.moved && Math.hypot(now.x - grip.from.x, now.y - grip.from.y) <= TAP_REACH) return;
    grip.moved = true;
    const { scale } = this.view;
    Object.assign(this.text, { x: grip.x + (now.x - grip.from.x) / scale, y: grip.y + (now.y - grip.from.y) / scale });
    this.layText(true);
  }

  onWheel(event) {
    event.preventDefault();
    if (!this.inked || !this.view || this.saving || !this.stage.contains(event.target)) return;
    const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? WHEEL_LINE : 1;
    if (event.ctrlKey || event.metaKey) {
      this.zoom(Math.exp(-clamp(event.deltaY * unit, -WHEEL_REACH, WHEEL_REACH) * WHEEL_ZOOM), this.at(event));
    } else {
      this.pan(-event.deltaX * unit, -event.deltaY * unit);
    }
    this.render();
  }
}

if (!customElements.get("dc-image-editor")) {
  customElements.define("dc-image-editor", ImageEditor);
}
