import { popupHost } from "@dc/dialog";

const PICTURE = "img.dc-assistant-media";
const CLIP = "video.dc-assistant-media";
const MEDIA = `${PICTURE}, ${CLIP}`;
const CLIP_VIEW = "[data-lightbox-clip]";
const ZOOM = 4;
// The strip at the foot of a clip where its player draws the seek bar and
// the volume: a finger that lands there is the player's, not a swipe.
const PLAYER_BAR = 56;
const DOWNLOAD = '<path d="M23 13h-4V7h-6v6H9l7 7 7-7zM9 22v2h14v-2H9z" id="dc-lightbox-download"/>';

// PhotoSwipe comes from the CDN on demand, so nothing that waits for the
// thread's elements to load waits for it.
let PhotoSwipe = null;
let loading = null;
function load() {
  loading ??= import("photoswipe").then((module) => {
    PhotoSwipe = module.default;
  }, () => {
    loading = null;
  });
  return loading;
}

// The open viewer stands on a history entry of its own, so back closes it,
// and the pop of that entry never reaches pe.js, which would load the page
// again. A forward onto the entry of a closed viewer steps back off it.
// PhotoSwipe ignores a close while it opens, so that one waits for the end.
let entry = null;
window.addEventListener("pe:popstate", (event) => {
  if (!entry) {
    if (!event.detail.state?.lightbox) return;
    event.preventDefault();
    entry = { url: window.location.href, viewer: null };
    window.history.back();
    return;
  }
  const { url, viewer } = entry;
  entry = null;
  if (window.location.href === url) event.preventDefault();
  if (viewer?.opener.isOpen) viewer.close();
  else viewer?.on("openingAnimationEnd", () => viewer.close());
});

// A vector, and a picture whose size is not known yet, fills the screen and
// zooms on from there like a picture four times as large.
function fill(ratio) {
  const width = window.innerWidth * ZOOM;
  const height = window.innerHeight * ZOOM;
  return ratio > width / height ? [width, Math.round(width / ratio)] : [Math.round(height * ratio), height];
}

// A picture smaller than the screen opens at its own size, a click or a
// double tap shows it as large as the screen holds.
function contain(zoom) {
  return Math.min(zoom.panAreaSize.x / zoom.elementSize.x, zoom.panAreaSize.y / zoom.elementSize.y);
}

function fileOf(element, url) {
  const download = new URL(url);
  download.searchParams.set("download", "1");
  return {
    name: element.closest("[data-assistant-file]")?.dataset.assistantFile || decodeURIComponent(url.pathname.split("/").pop()),
    download: download.href,
  };
}

function controlOf(clip) {
  const next = clip.nextElementSibling;
  return next?.matches(CLIP_VIEW) ? next : null;
}

// A clip fills the screen as far as its shape allows, larger than its own
// size too. One whose size is not known yet takes it once the player read it.
function clipOf(video) {
  const url = new URL(video.currentSrc || video.src, window.location.href);
  const width = video.videoWidth || Number(video.getAttribute("width")) || 0;
  const height = video.videoHeight || Number(video.getAttribute("height")) || 0;
  const [w, h] = fill(width && height ? width / height : 16 / 9);
  return { type: "clip", src: url.href, width: w, height: h, sized: Boolean(width && height), element: video, ...fileOf(video, url) };
}

function slideOf(element) {
  if (element.matches(CLIP)) return clipOf(element);
  const img = element;
  const url = new URL(img.currentSrc || img.src, window.location.href);
  const vector = url.pathname.toLowerCase().endsWith(".svg");
  const natural = img.naturalWidth > 0 && img.naturalHeight > 0;
  let width = natural ? img.naturalWidth : Number(img.getAttribute("width")) || 0;
  let height = natural ? img.naturalHeight : Number(img.getAttribute("height")) || 0;
  if (vector || !width || !height) {
    const box = img.getBoundingClientRect();
    const ratio = width && height ? width / height : box.width && box.height ? box.width / box.height : window.innerWidth / window.innerHeight;
    [width, height] = fill(ratio);
  }
  return { src: url.href, msrc: url.href, width, height, vector, alt: img.alt, element: img, ...fileOf(img, url) };
}

function playerOf(content) {
  return content?.type === "clip" ? content.element : null;
}

// The scroller of a thread whose pictures and clips open in the viewer: a tap
// or a click on a picture or on the control under a clip shows it over the
// page, and the gallery is every picture and clip the thread shows at that
// moment, in reading order. It keeps no node beyond an open viewer. A click
// with a modifier keeps the link to the file. A clip plays inline as before.
class Lightbox extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    this.addEventListener("click", (event) => this.onClick(event), { signal: this.ac.signal });
    void load();
  }

  disconnectedCallback() {
    queueMicrotask(() => {
      if (this.isConnected) return;
      this.ac?.abort();
      this.ac = null;
      this.viewer?.destroy();
    });
  }

  onClick(event) {
    if (event.defaultPrevented || event.button !== 0) return;
    const media = this.mediaOf(event);
    if (!media || !this.contains(media) || !this.claims(media)) return;
    if (!PhotoSwipe && !loading) {
      void load();
      return;
    }
    event.preventDefault();
    if (PhotoSwipe) this.open(media);
    else void loading.then(() => PhotoSwipe && this.open(media));
  }

  mediaOf(event) {
    const control = event.target.closest(CLIP_VIEW);
    if (control) return control.previousElementSibling?.matches(CLIP) ? control.previousElementSibling : null;
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return null;
    const link = event.target.closest("a");
    return event.target.closest(PICTURE) || link?.querySelector(`:scope > ${PICTURE}`);
  }

  claims(media) {
    if (!media.getClientRects().length) return false;
    if (media.matches(CLIP)) return Boolean(controlOf(media));
    const link = media.closest("a");
    return !link || link.href === media.src;
  }

  inView(img) {
    if (!img?.isConnected || !this.contains(img)) return false;
    const box = img.getBoundingClientRect();
    const view = this.getBoundingClientRect();
    return box.width > 0 && box.bottom > view.top && box.top < view.bottom;
  }

  open(media) {
    if (this.viewer || entry) return;
    const items = [...this.querySelectorAll(MEDIA)].filter((item) => this.claims(item));
    const index = items.indexOf(media);
    if (index < 0) return;
    const viewer = new PhotoSwipe({
      dataSource: items.map(slideOf),
      index,
      appendToEl: popupHost() || document.body,
      loop: false,
      bgOpacity: 1,
      paddingFn: () => ({ top: viewer.topBar?.getBoundingClientRect().bottom || 0 }),
      wheelToZoom: true,
      secondaryZoomLevel: (zoom) => (contain(zoom) > 1 ? contain(zoom) : 0),
      maxZoomLevel: (zoom) => Math.max(1, zoom.fit * 4, contain(zoom)),
      tapAction: "close",
      returnFocus: false,
      closeTitle: "Close",
      zoomTitle: "Zoom",
      arrowPrevTitle: "Previous",
      arrowNextTitle: "Next",
      errorMsg: "The picture could not be loaded.",
    });
    viewer.addFilter("thumbEl", (thumb, data) => (data.type !== "clip" && this.inView(data.element) ? data.element : undefined));
    viewer.on("uiRegister", () => this.addControls(viewer));
    viewer.on("loadComplete", ({ content }) => this.sizeLoaded(viewer, content));
    this.playClips(viewer);
    let last = null;
    viewer.on("close", () => {
      playerOf(viewer.currSlide?.content)?.pause();
      last = viewer.currSlide?.data.element;
      if (entry?.viewer !== viewer) return;
      entry.viewer = null;
      window.history.back();
    });
    viewer.on("destroy", () => {
      this.viewer = null;
      const back = this.inView(last) ? last : media;
      if (back.isConnected) (back.matches(CLIP) ? controlOf(back) : back.closest("a"))?.focus({ preventScroll: true });
    });
    this.viewer = viewer;
    window.history.pushState({ lightbox: true }, "");
    entry = { url: window.location.href, viewer };
    viewer.init();
    // Escape would also close the sheet around the viewer.
    viewer.element.addEventListener("keydown", (event) => {
      if (event.key !== "Escape") return;
      event.stopPropagation();
      viewer.close();
    });
  }

  // A clip in the viewer is a player of its own that takes over from the
  // inline one where it stood, plays while it is the current slide and pauses
  // once it is not. Its player keeps its own input: a click, a tap and a
  // finger on its bar are not the viewer's, a swipe over the rest of it is.
  playClips(viewer) {
    viewer.on("contentLoad", (event) => {
      const { content } = event;
      if (content.type !== "clip") return;
      event.preventDefault();
      const video = document.createElement("video");
      video.className = "position-absolute top-0 start-0";
      video.controls = true;
      video.playsInline = true;
      video.preload = "metadata";
      video.src = content.data.src;
      const inline = content.data.element;
      if (inline.currentTime > 0 && !inline.ended) video.currentTime = inline.currentTime;
      if (!content.data.sized) video.addEventListener("loadedmetadata", () => this.sizeClip(content, video), { once: true });
      // A key the player's own controls hold never reaches the page, so the
      // viewer takes the focus back and its keys keep working.
      video.addEventListener("focusin", () => requestAnimationFrame(() => {
        if (document.activeElement === video) viewer.element?.focus({ preventScroll: true });
      }));
      content.element = video;
    });
    viewer.on("contentActivate", ({ content }) => {
      const player = playerOf(content);
      if (!player) return;
      content.data.element.pause();
      player.play().catch(() => {});
    });
    viewer.on("contentDeactivate", ({ content }) => playerOf(content)?.pause());
    viewer.on("pointerDown", (event) => {
      const player = playerOf(viewer.currSlide?.content);
      const e = event.originalEvent;
      if (!player || e.target !== player) return;
      if (e.pointerType === "mouse" || e.clientY > player.getBoundingClientRect().bottom - PLAYER_BAR) event.preventDefault();
    });
    viewer.on("tapAction", (event) => {
      const player = playerOf(viewer.currSlide?.content);
      if (player && event.originalEvent.target === player) event.preventDefault();
    });
    viewer.on("keydown", (event) => {
      const key = event.originalEvent;
      const player = playerOf(viewer.currSlide?.content);
      if (!player || key.key !== " " || key.ctrlKey || key.metaKey || key.altKey) return;
      event.preventDefault();
      key.preventDefault();
      if (player.paused) player.play().catch(() => {});
      else player.pause();
    });
  }

  sizeClip(content, video) {
    const slide = content.slide;
    if (!slide || !video.videoWidth || !video.videoHeight) return;
    [content.data.width, content.data.height] = fill(video.videoWidth / video.videoHeight);
    slide.width = content.width = content.data.width;
    slide.height = content.height = content.data.height;
    slide.resize();
  }

  addControls(viewer) {
    viewer.ui.registerElement({
      name: "name",
      order: 6,
      onInit: (element) => viewer.on("change", () => {
        element.textContent = viewer.currSlide?.data.name || "";
      }),
    });
    viewer.ui.registerElement({
      name: "download",
      order: 9,
      isButton: true,
      tagName: "a",
      title: "Download",
      html: { isCustomSVG: true, inner: DOWNLOAD, outlineID: "dc-lightbox-download" },
      onInit: (element) => {
        element.setAttribute("download", "");
        viewer.on("change", () => {
          element.href = viewer.currSlide?.data.download || "";
        });
      },
    });
  }

  // A picture is shown at the size it has: one whose size was guessed, or
  // whose file turns out another size than the server read, takes its own
  // once it arrived.
  sizeLoaded(viewer, content) {
    const img = content.element;
    const data = content.data;
    if (data.vector || !(img instanceof HTMLImageElement) || !img.naturalWidth) return;
    if (img.naturalWidth === data.width && img.naturalHeight === data.height) return;
    data.width = img.naturalWidth;
    data.height = img.naturalHeight;
    viewer.refreshSlideContent(content.index);
  }
}

customElements.define("dc-lightbox", Lightbox);
