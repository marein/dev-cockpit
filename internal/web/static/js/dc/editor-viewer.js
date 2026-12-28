import { el } from "@dc/dom";
import { isArchive } from "@dc/editor-filetypes";
import { formatSize } from "@dc/editor-format";
import "dc-pdf-view";

// fileViewer fills the surface of one group for the tabs that hold no text. A PDF
// gets its viewer, every other file a card with its name, its size and a download.
// A picture, a clip or a sound shows in its card. extract unpacks an archive and is
// false where the reader may not. moved is called when the page or the zoom of a PDF
// changed.
export function fileViewer(box, { rawUrl, extract, moved }) {
  function picture(tab) {
    return el("img", { class: "editor-viewer-image", src: rawUrl(tab.path), alt: tab.name });
  }

  // The player streams from the raw address, so a large file loads neither into
  // the editor nor into memory before it starts.
  function player(tab) {
    return el(tab.kind, { class: `editor-viewer-${tab.kind}`, src: rawUrl(tab.path), controls: true, preload: "metadata" });
  }

  function pdf(tab) {
    const view = el("dc-pdf-view", { src: rawUrl(tab.path), name: tab.name, download: rawUrl(tab.path, true) });
    view.place = tab.place ??= {};
    view.addEventListener("dc:pdf-moved", moved);
    return view;
  }

  function card(tab) {
    const shown = tab.kind === "image" ? picture(tab)
      : tab.kind === "video" || tab.kind === "audio" ? player(tab)
        : el("i", { class: "ti ti-file-unknown fs-1 d-block text-secondary" });
    const download = el("a", { class: "btn btn-sm btn-outline-secondary", href: rawUrl(tab.path, true), download: tab.name, "data-no-pe": "" },
      el("i", { class: "ti ti-download me-1" }), "Download");
    let unpack = null;
    // An archive is more useful unpacked than downloaded.
    if (extract && isArchive(tab.name)) {
      unpack = el("button", { type: "button", class: "btn btn-sm btn-outline-primary", dataset: { editorExtract: "" } },
        el("i", { class: "ti ti-file-zip me-1" }), "Extract here");
      unpack.addEventListener("click", () => extract(tab.path));
    }
    return [
      shown,
      el("div", { class: "small text-secondary text-break" }, tab.size ? `${tab.name} · ${formatSize(tab.size)}` : tab.name),
      el("div", { class: "d-flex flex-wrap gap-2 justify-content-center" }, download, unpack),
    ];
  }

  return {
    show(tab) {
      box.replaceChildren(...[tab.kind === "pdf" ? pdf(tab) : card(tab)].flat());
      box.hidden = false;
    },
    hide() {
      box.hidden = true;
      box.querySelector("dc-pdf-view")?.remove();
    },
  };
}
