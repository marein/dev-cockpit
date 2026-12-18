import { csrfHeaders } from "@dc/http";
import { longerThan, pastedTextFile } from "@dc/paste-file";
import { thumbnail } from "@dc/picture";

const ICONS = { image: "ti-photo", video: "ti-video", audio: "ti-microphone", file: "ti-paperclip" };
const THUMB_EDGE = 96;
// A path in a box that is its ink's: a glyph of the icon font sits off the
// middle of its own box, by another amount in every engine.
const PENCIL = '<svg viewBox="3 3.67 17.33 17.33" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4l10.5 -10.5a2.828 2.828 0 1 0 -4 -4l-10.5 10.5v4"/><path d="M13.5 6.5l4 4"/></svg>';

// The tray is drawn again on every step of an upload and the media route is
// never cached, so a picture's thumbnail is made once and kept, from the
// file the browser still holds where it does.
const thumbs = new Map();

function thumbOf(file) {
  const image = document.createElement("img");
  image.alt = "";
  if (!thumbs.has(file.url)) thumbs.set(file.url, thumbnail(file.local || file.url, THUMB_EDGE));
  thumbs.get(file.url).then((src) => { image.src = src; }, () => {});
  return image;
}

const MEDIA_EXT = {
  image: ["png", "jpg", "jpeg", "gif", "webp", "avif", "bmp", "svg"],
  video: ["mp4", "webm", "ogv", "mov", "m4v"],
  audio: ["mp3", "m4a", "aac", "wav", "ogg", "oga", "opus", "flac"],
};

export function mediaKind(name) {
  const ext = name.split(".").pop().toLowerCase();
  for (const [kind, list] of Object.entries(MEDIA_EXT)) {
    if (list.includes(ext)) return kind;
  }
  return "file";
}

function sizeMedia(node, file) {
  if (!file.width || !file.height) return;
  node.setAttribute("width", file.width);
  node.setAttribute("height", file.height);
  node.style.setProperty("--dc-media-ratio", `${file.width}/${file.height}`);
}

// The server renders the same control after a clip (markdown.ClipViewControl),
// so a message just sent stands as tall as it does after a load.
function clipView() {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "btn btn-sm align-self-start mt-1";
  button.setAttribute("data-lightbox-clip", "");
  button.innerHTML = '<i class="ti ti-arrows-maximize me-1" aria-hidden="true"></i>View';
  return button;
}

export function renderAttachment(file) {
  if (file.media === "image") {
    const link = document.createElement("a");
    link.href = file.url;
    link.target = "_blank";
    link.rel = "noopener";
    link.setAttribute("data-assistant-file", file.name);
    const image = document.createElement("img");
    image.src = file.url;
    image.alt = file.name;
    image.loading = "lazy";
    image.className = "dc-assistant-media";
    sizeMedia(image, file);
    link.append(image);
    return link;
  }
  if (file.media === "video" || file.media === "audio") {
    const player = document.createElement(file.media);
    player.src = file.url;
    player.controls = true;
    player.preload = "none";
    player.className = file.media === "video" ? "dc-assistant-media" : "dc-assistant-audio";
    if (file.media === "video") player.playsInline = true;
    sizeMedia(player, file);
    if (file.media === "audio") return player;
    const clip = document.createDocumentFragment();
    clip.append(player, clipView());
    return clip;
  }
  const link = document.createElement("a");
  link.href = `${file.url}?download=1`;
  link.setAttribute("download", "");
  link.setAttribute("data-assistant-file", file.name);
  link.className = "d-inline-flex align-items-center gap-1 text-break";
  link.textContent = file.name;
  return link;
}

// A paste that would push the message over its limit becomes a file under
// the threshold too, so no paste ends in a refused message.
export function pastedFile(box, text, chars, maxBytes) {
  if (!chars || !text) return null;
  if (!longerThan(text, chars)) {
    const after = box.value.slice(0, box.selectionStart) + text + box.value.slice(box.selectionEnd);
    if (new TextEncoder().encode(after).length <= maxBytes) return null;
  }
  return pastedTextFile(text);
}

export function transferFile(url, file, onProgress) {
  return new Promise((resolve, reject) => {
    const data = new FormData();
    data.append("file", file, file.name);
    const xhr = new XMLHttpRequest();
    xhr.open("POST", url);
    const headers = csrfHeaders({ Accept: "application/json" });
    Object.keys(headers).forEach((key) => xhr.setRequestHeader(key, headers[key]));
    xhr.upload.addEventListener("progress", (event) => {
      if (event.lengthComputable) onProgress(event.loaded / event.total);
    });
    xhr.addEventListener("load", () => {
      let payload = {};
      try {
        payload = JSON.parse(xhr.responseText || "{}");
      } catch {
        payload = {};
      }
      if (xhr.status >= 200 && xhr.status < 300 && payload.files?.length) {
        resolve(payload.files[0]);
        return;
      }
      reject(new Error(payload.error || "The file could not be attached."));
    });
    xhr.addEventListener("error", () => reject(new Error("The file could not be attached.")));
    xhr.send(data);
  });
}

export function renderTray(tray, files) {
  tray.classList.toggle("d-none", files.length === 0);
  tray.replaceChildren(...files.map((file) => {
    const done = file.progress >= 1;
    const chip = document.createElement("span");
    chip.className = "badge bg-secondary-lt d-inline-flex align-items-center gap-1";
    chip.setAttribute("data-assistant-attachment", file.name);
    // The line of a name holds the font's whole height, and its box reaches
    // a quarter rem past the name on both sides, taken back by the margin:
    // a glyph that hangs over the edge of its own box, a g at the start, is
    // not cut, and the name stands where it stood.
    const label = document.createElement("span");
    label.className = "text-truncate lh-base px-1 mx-n1";
    label.style.maxWidth = "10.5rem";
    label.textContent = done ? file.name : `${file.name} ${Math.round(file.progress * 100)}%`;
    if (done && file.media === "image" && file.url) {
      const edit = document.createElement("button");
      edit.type = "button";
      edit.className = "dc-attachment-edit border-0 bg-transparent p-0 text-reset d-inline-flex align-items-center gap-2";
      edit.title = "Edit the picture";
      edit.setAttribute("aria-label", `Edit ${file.name}`);
      edit.setAttribute("data-assistant-attachment-edit", file.name);
      const thumb = document.createElement("span");
      thumb.className = "dc-attachment-thumb";
      const pencil = document.createElement("span");
      pencil.className = "dc-attachment-pencil bg-primary text-primary-fg";
      pencil.setAttribute("aria-hidden", "true");
      pencil.innerHTML = PENCIL;
      thumb.append(thumbOf(file), pencil);
      edit.append(thumb, label);
      chip.append(edit);
    } else {
      const icon = document.createElement("i");
      icon.className = `ti ${ICONS[file.media] || "ti-paperclip"}`;
      chip.append(icon, label);
    }
    if (done) {
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "btn-close btn-close-sm";
      remove.setAttribute("aria-label", `Remove ${file.name}`);
      remove.setAttribute("data-assistant-attachment-remove", file.name);
      chip.append(remove);
    }
    return chip;
  }));
}

// files answers the composer's list and change takes the new one. What the
// editor saves is uploaded before the list changes, so a refused upload
// leaves the picture's chip as it was.
export function watchTray(tray, { files, change, uploadUrl, maxBytes, signal }) {
  tray.addEventListener("click", (event) => {
    const remove = event.target.closest("[data-assistant-attachment-remove]");
    if (remove) {
      change(files().filter((file) => file.name !== remove.dataset.assistantAttachmentRemove));
      return;
    }
    const edit = event.target.closest("[data-assistant-attachment-edit]");
    const picture = edit && files().find((file) => file.name === edit.dataset.assistantAttachmentEdit);
    if (!picture) return;
    document.dispatchEvent(new CustomEvent("dc:edit-picture", {
      cancelable: true,
      detail: {
        source: picture.local || picture.url,
        name: picture.name,
        maxBytes,
        save: async (edited) => {
          const saved = { ...(await transferFile(uploadUrl, edited, () => {})), progress: 1, local: edited };
          const list = files();
          const stands = list.some((file) => file.name === picture.name);
          change(stands ? list.map((file) => (file.name === picture.name ? saved : file)) : [...list, saved]);
        },
      },
    }));
  }, { signal });
}
