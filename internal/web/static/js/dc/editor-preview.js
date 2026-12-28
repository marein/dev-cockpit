import { el, swapKeepingFolds } from "@dc/dom";
import { parentDir } from "@dc/editor-format";
import { shareDivider } from "@dc/editor-divider";
import { isHtml, isSvg, mermaidUrl } from "@dc/editor-filetypes";
import { htmlPreview } from "@dc/html-preview";
import { ensureOk, postForm } from "@dc/http";
import { isDark } from "@dc/theme";

// A narrower editor group has no room for both, so the preview covers the code
// there.
const MIN_SPLIT_PX = 600;

const external = (href) => /^([a-z][a-z\d+.-]*:|\/\/)/i.test(href);
const fullAddress = (href) => /^([a-z][a-z\d+.-]*:)?\/\/[^/]/i.test(href);
const linkOf = (a) => a?.getAttribute("href") ?? a?.getAttribute("xlink:href");

// projectPath reads a link of the file at path the way GitHub reads one in a
// README, a leading / from the project root. A link that climbs above the
// root, or does not decode, answers null.
export function projectPath(href, path) {
  let target;
  try {
    target = decodeURIComponent(href.replace(/[?#].*$/s, ""));
  } catch {
    return null;
  }
  const parts = target.startsWith("/") ? [] : parentDir(path).split("/").filter(Boolean);
  for (const part of target.split("/")) {
    if (part === "..") {
      if (!parts.length) return null;
      parts.pop();
    } else if (part && part !== ".") {
      parts.push(part);
    }
  }
  return parts.join("/");
}

function scrollToHeading(pane, hash) {
  try {
    pane.querySelector(`#${CSS.escape(decodeURIComponent(hash).replace(/^(user-content-)?/, "user-content-"))}`)?.scrollIntoView();
  } catch {}
}

// The images point into the project before the HTML reaches a live node, a
// browser fetches a src the moment it parses one.
function pointImages(root, path, rawUrl) {
  for (const img of root.querySelectorAll("img[src]")) {
    const src = img.getAttribute("src");
    if (external(src)) continue;
    const target = projectPath(src, path);
    if (target) img.setAttribute("src", rawUrl(target));
    else img.removeAttribute("src");
  }
}

let mermaidMod;
function loadMermaid() {
  return (mermaidMod ??= import(mermaidUrl()).then((m) => m.default));
}

let mermaidSeq = 0;
const drawGen = new WeakMap();
const drawPass = new WeakMap();
const paneDoc = new WeakMap();
const drawnFrom = new WeakMap();

// A block keeps its source as a hidden <pre> right before its drawing, so a
// redraw always reads what the file says.
const blocksOf = (pane) => [...pane.querySelectorAll("pre > code.language-mermaid")].map((code) => code.parentElement);
const drawingOf = (pre) => (drawnFrom.has(pre.nextElementSibling) ? pre.nextElementSibling : null);
const fits = (drawing, source, dark) => drawnFrom.get(drawing)?.source === source && drawnFrom.get(drawing)?.dark === dark;

function place(pre, drawing) {
  pre.after(drawing);
  pre.hidden = true;
}

async function draw(mermaid, source, { path, rawUrl }) {
  const dark = isDark();
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    suppressErrorRendering: true,
    theme: dark ? "dark" : "default",
  });
  let drawing;
  try {
    const { svg } = await mermaid.render(`dc-mermaid-${++mermaidSeq}`, source);
    const t = document.createElement("template");
    t.innerHTML = svg;
    pointImages(t.content, path, rawUrl);
    // Strict mode drops a link's target, a link to a full address gets the new
    // tab the server gives one in the markdown.
    for (const a of t.content.querySelectorAll("a")) {
      if (!fullAddress(linkOf(a) || "")) continue;
      a.setAttribute("target", "_blank");
      a.setAttribute("rel", "nofollow noopener");
    }
    drawing = document.createElement("div");
    drawing.className = "dc-mermaid";
    drawing.append(t.content);
    // Mermaid fits the drawing into the box up to its own width, which shrinks
    // a wide one past reading on a phone; at its own width the box scrolls.
    const el = drawing.querySelector("svg");
    if (el) el.style.width = el.style.maxWidth;
  } catch (err) {
    drawing = document.createElement("pre");
    drawing.className = "dc-mermaid-error text-danger";
    drawing.textContent = err?.message || String(err);
  }
  drawnFrom.set(drawing, { source, dark });
  return drawing;
}

function drawDiagrams(pane) {
  const pass = drawPending(pane);
  drawPass.set(pane, pass);
  return pass;
}

// diagramsDrawn waits until the diagrams of a pane are drawn, also by a pass that
// starts while it waits.
export async function diagramsDrawn(pane) {
  let pass;
  do {
    pass = drawPass.get(pane);
    await pass;
  } while (pass !== drawPass.get(pane));
}

// The generation drops a pass that a newer swap or theme switch already moved
// on from, so two passes never both land.
async function drawPending(pane) {
  const gen = (drawGen.get(pane) || 0) + 1;
  drawGen.set(pane, gen);
  const todo = blocksOf(pane).filter((pre) => !fits(drawingOf(pre), pre.textContent, isDark()));
  if (!todo.length) return;
  let mermaid;
  try {
    mermaid = await loadMermaid();
  } catch (err) {
    console.warn("mermaid load failed", err);
    return;
  }
  for (const pre of todo) {
    if (drawGen.get(pane) !== gen) return;
    const drawing = await draw(mermaid, pre.textContent, paneDoc.get(pane));
    if (drawGen.get(pane) !== gen || !pre.isConnected) return;
    drawingOf(pre)?.remove();
    place(pre, drawing);
  }
}

// Typing swaps the whole pane. A drawing whose source did not change goes back
// at once, a changed block keeps its old drawing until the new one is drawn,
// so the pane neither flashes the source nor changes its height.
function keepDrawings(pane, old) {
  const dark = isDark();
  const blocks = blocksOf(pane);
  const free = new Set(old.filter(Boolean));
  for (const pre of blocks) {
    const same = [...free].find((drawing) => fits(drawing, pre.textContent, dark));
    if (!same) continue;
    free.delete(same);
    place(pre, same);
  }
  blocks.forEach((pre, i) => {
    if (drawingOf(pre) || !free.has(old[i])) return;
    free.delete(old[i]);
    place(pre, old[i]);
  });
}

export function showPreview(pane, html, path, hash, rawUrl) {
  const t = document.createElement("template");
  t.innerHTML = html;
  pointImages(t.content, path, rawUrl);
  const old = paneDoc.get(pane)?.path === path ? blocksOf(pane).map(drawingOf) : [];
  swapKeepingFolds(pane, t.innerHTML, path);
  paneDoc.set(pane, { path, rawUrl });
  keepDrawings(pane, old);
  if (hash) scrollToHeading(pane, hash);
  void drawDiagrams(pane);
}

// keptPlace keeps the scroll position of a Markdown preview with its tab. Pictures
// and diagrams that load late move the text, so the pane is scrolled there again
// until they stand or the reader scrolls.
function keptPlace(pane, { moved, signal }) {
  let tab = null;
  let held = false;
  let drawing = 0;
  const loads = () => [...pane.querySelectorAll("img")].some((img) => !img.complete && img.loading !== "lazy");

  function take() {
    if (!held) return;
    const { top, left } = tab.previewPlace || {};
    pane.scrollTo({ top: top || 0, left: left || 0, behavior: "instant" });
    held = drawing > 0 || loads();
  }

  for (const type of ["load", "error"]) pane.addEventListener(type, take, { capture: true, signal });
  for (const type of ["wheel", "touchstart", "pointerdown", "keydown"]) {
    pane.addEventListener(type, () => { held = false; }, { capture: true, passive: true, signal });
  }
  pane.addEventListener("scroll", () => {
    if (!tab || held) return;
    tab.previewPlace = { top: Math.round(pane.scrollTop), left: Math.round(pane.scrollLeft) };
    moved();
  }, { passive: true, signal });

  return {
    leave() {
      tab = null;
      held = false;
    },
    // shows is called each time the pane got the text of the tab shown. jumped says
    // that the pane already scrolled to a heading.
    async shows(shown, jumped) {
      tab = shown;
      held = !jumped;
      drawing += 1;
      take();
      await diagramsDrawn(pane);
      drawing -= 1;
      take();
    },
  };
}

// previewPane renders one group's preview from the unsaved text of a tab. home is
// the editor's root, follow opens a link into it, close is called for the shortcut
// pressed inside an HTML page, moved when the handle was moved or the preview scrolled.
export function previewPane(pane, { home, trust, rawUrl, follow, close, moved, fail, signal }) {
  const surface = pane.parentElement;
  let front = null;
  let timer = 0;
  let svgUrl = null;
  let asked = 0;
  let landed = 0;
  const page = htmlPreview(pane, {
    base: home.base,
    trust,
    signal,
    close,
    moved,
    fail,
    link(href) {
      const [, hash = ""] = href.split(/#(.*)/s);
      follow(projectPath(href, page.path()), hash, true);
    },
  });

  const takeShare = shareDivider(surface, surface.querySelector("[data-editor-preview-handle]"), {
    place(used) {
      surface.style.setProperty("--editor-preview-share", String(used));
      surface.classList.toggle("editor-preview-split", !!front && surface.clientWidth >= MIN_SPLIT_PX);
    },
    onShare(value) {
      if (!front) return;
      front.previewShare = Math.round(value * 10000) / 10000;
      moved();
    },
    signal,
  });

  const kept = keptPlace(pane, { moved, signal });

  // stand shows the pane for tab, null hides it.
  function stand(tab) {
    if (tab !== front) kept.leave();
    front = tab;
    pane.hidden = !tab;
    takeShare(tab?.previewShare);
  }

  // An <img> runs no script inside the SVG.
  function showSvg(tab, text) {
    if (svgUrl) URL.revokeObjectURL(svgUrl);
    svgUrl = URL.createObjectURL(new Blob([text], { type: "image/svg+xml" }));
    pane.replaceChildren(el("img", { src: svgUrl, alt: tab.name }));
  }

  async function render(shown, textOf) {
    const tab = shown();
    if (!tab) return;
    const text = textOf(tab);
    pane.classList.toggle("editor-preview-image", isSvg(tab.name));
    pane.classList.toggle("editor-preview-page", isHtml(tab.name));
    pane.classList.toggle("markdown", !isHtml(tab.name));
    if (isHtml(tab.name)) {
      tab.previewPlace ??= {};
      page.show({ key: `${home.key}:${tab.path}`, path: tab.path, text, hash: tab.previewHash, place: tab.previewPlace });
      tab.previewHash = "";
      return;
    }
    page.clear();
    if (isSvg(tab.name)) return void showSvg(tab, text);
    const ask = ++asked;
    try {
      const res = await postForm(`${home.base}/preview`, { content: text });
      await ensureOk(res, "Failed to render the preview.");
      const data = await res.json();
      // The pane may show another tab by now, or a newer text of this one.
      if (shown() !== tab || ask < landed) return;
      landed = ask;
      showPreview(pane, data.html || "", tab.path, tab.previewHash, rawUrl);
      void kept.shows(tab, !!tab.previewHash);
      tab.previewHash = "";
    } catch (err) {
      if (shown() === tab) fail(err.message);
    }
  }

  function leave() {
    clearTimeout(timer);
    page.clear();
  }

  signal.addEventListener("abort", () => {
    leave();
    if (svgUrl) URL.revokeObjectURL(svgUrl);
  });

  return {
    leave,
    stand,
    // shown answers the tab whose preview is visible, or null.
    schedule(delay, shown, textOf) {
      clearTimeout(timer);
      timer = setTimeout(() => void render(shown, textOf), delay);
    },
  };
}

// previewEntry is what a tab's stored entry holds of its preview, restorePreview
// puts it back. A diff takes the same surface, so an entry that carries both opens
// the diff without the preview.
export function previewEntry(tab) {
  const entry = {};
  if (tab.previewShare) entry.previewShare = tab.previewShare;
  if (tab.previewOn) entry.preview = true;
  if (tab.previewOn && tab.previewPlace) entry.previewPlace = tab.previewPlace;
  return entry;
}

export function restorePreview(tab, entry) {
  if (entry.type !== "file" || tab.kind) return;
  tab.previewShare = entry.previewShare;
  if (!entry.preview || tab.diffRev) return;
  tab.previewOn = true;
  tab.previewPlace = entry.previewPlace;
}

// A heading link must not touch the page's address or history, a link with a
// scheme is left to the browser. A diagram's links are SVG ones, their address
// stands in xlink:href.
export function wirePreview(pane, pathOf, follow, opts) {
  pane.addEventListener("click", (e) => {
    const href = linkOf(e.target.closest("a"));
    if (!href || external(href)) return;
    e.preventDefault();
    const [, hash = ""] = href.split(/#(.*)/s);
    if (href.startsWith("#")) scrollToHeading(pane, hash);
    else follow(projectPath(href, pathOf()), hash);
  }, opts);
  document.addEventListener("dc:theme", () => void drawDiagrams(pane), opts);
}
