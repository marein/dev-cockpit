import { el, moveFocus } from "@dc/dom";
import { isArchive, isImage } from "@dc/editor-filetypes";
import { formatSize } from "@dc/editor-format";
import { isUnread } from "@dc/editor-unread";
import { notifyError } from "@dc/toast";
import "dc-pdf-view";

export const unreadWords = (tab) =>
  `The ${tab.compare ? "comparison" : isImage(tab.name) ? "picture" : "file"} could not be loaded.`;

// fileViewer fills the surface of one group for the tabs that hold no text. A PDF
// gets its viewer, every other file a card with its name, its size and a download.
// A picture, a clip or a sound shows in its card. A tab that was not read says so and
// offers to read it again through load, as does media whose bytes do not come.
// extract unpacks an archive and is false where the reader may not. moved is called
// when the page or the zoom of a PDF changed.
export function fileViewer(box, { rawUrl, extract, moved, load }) {
  function unreadNote(tab, again) {
    const button = el("button", { type: "button", class: "btn", dataset: { editorLoadAgain: "" } },
      el("i", { class: "ti ti-refresh me-1", "aria-hidden": "true" }), "Try again");
    button.classList.toggle("btn-loading", !!tab.reading);
    button.addEventListener("click", () => tab.reading || again());
    return [el("div", { class: "text-secondary", dataset: { editorUnread: "" } }, unreadWords(tab)), button];
  }

  function picture(tab) {
    return el("img", { class: "editor-viewer-image", src: rawUrl(tab.path), alt: tab.name });
  }

  // The player streams from the raw address, so a large file loads neither into
  // the editor nor into memory before it starts.
  function player(tab) {
    return el(tab.kind, { class: `editor-viewer-${tab.kind}`, src: rawUrl(tab.path), controls: true, preload: "metadata" });
  }

  // asked says that the user pressed the button of the note.
  function media(tab, asked) {
    const shown = tab.kind === "image" ? picture(tab) : player(tab);
    shown.addEventListener("error", () => {
      if (!shown.isConnected) return;
      const [note, button] = unreadNote(tab, () => show(tab, true));
      shown.replaceWith(note, button);
      if (!asked) return;
      notifyError(unreadWords(tab));
      if (document.activeElement === document.body) moveFocus(button);
    });
    return shown;
  }

  function pdf(tab) {
    const view = el("dc-pdf-view", { src: rawUrl(tab.path), name: tab.name, download: rawUrl(tab.path, true) });
    view.place = tab.place ??= {};
    view.addEventListener("dc:pdf-moved", moved);
    return view;
  }

  function card(tab, asked) {
    const shown = ["image", "video", "audio"].includes(tab.kind) ? media(tab, asked)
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

  function show(tab, asked = false) {
    const content = isUnread(tab) ? unreadNote(tab, () => load(tab)) : tab.kind === "pdf" ? [pdf(tab)] : card(tab, asked);
    box.replaceChildren(...content);
    box.hidden = false;
  }

  return {
    show: (tab) => show(tab),
    // focusNote moves the focus to the button of the note.
    focusNote: () => moveFocus(box.querySelector("button")),
    hide() {
      box.hidden = true;
      box.querySelector("dc-pdf-view")?.remove();
    },
  };
}
