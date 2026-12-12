import { csrfHeaders } from "@dc/http";
import { longerThan, pastedTextFile } from "@dc/paste-file";

const ICONS = { image: "ti-photo", video: "ti-video", audio: "ti-microphone", file: "ti-paperclip" };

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
    return player;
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
    const chip = document.createElement("span");
    chip.className = "badge bg-secondary-lt d-inline-flex align-items-center gap-1";
    chip.setAttribute("data-assistant-attachment", file.name);
    const icon = document.createElement("i");
    icon.className = `ti ${ICONS[file.media] || "ti-paperclip"}`;
    const label = document.createElement("span");
    label.className = "text-truncate";
    label.style.maxWidth = "10rem";
    label.textContent = file.progress < 1 ? `${file.name} ${Math.round(file.progress * 100)}%` : file.name;
    chip.append(icon, label);
    if (file.progress >= 1) {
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
