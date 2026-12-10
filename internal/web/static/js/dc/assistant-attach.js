import { csrfHeaders } from "@dc/http";
import { longerThan, pastedTextFile } from "@dc/paste-file";

const ICONS = { image: "ti-photo", video: "ti-video", audio: "ti-microphone", file: "ti-paperclip" };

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
