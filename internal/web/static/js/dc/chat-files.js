import { FILE_GONE } from "@dc/assistant-files";
import { toggleAsideFold } from "@dc/ctx";
import { notifyError } from "@dc/toast";

const WAIT_MS = 300;

let last = null;
const status = document.createElement("div");
status.className = "visually-hidden";
status.setAttribute("role", "status");
document.body.append(status);

// The last tap wins. The link shows the wait (aria-busy) until the aside does. A
// link rendered while its file was missing looks for the file first and leaves
// the aside alone when it is still missing.
export async function openChatFile(link) {
  const mine = {};
  last = mine;
  const host = link.closest("dc-assistant, dc-share-chat");
  const aside = host?.querySelector("[data-assistant-aside]");
  if (!aside) {
    notifyError(FILE_GONE);
    return;
  }
  const { chatFileOpen, chatFileGone } = link.dataset;
  await customElements.whenDefined("dc-assistant-list");
  const list = aside.querySelector('dc-assistant-list[pane="files"]');
  if (chatFileGone && !(await lookFor(list, chatFileGone))) return;
  if (last !== mine) return;
  const shown = reveal(aside, host, link);
  link.removeAttribute("aria-busy");
  const tab = aside.querySelector("[data-assistant-files-tab]");
  window.bootstrap.Tab.getOrCreateInstance(tab).show();
  // A question asked before the sheet is open would stand outside its focus trap.
  if (list.querySelector("dc-file-view")?.dirty) await shown;
  const opened = await list.openFile(chatFileOpen || chatFileGone);
  await shown;
  if (last !== mine) return;
  // The sheet takes the focus itself once it is open.
  if (aside.contains(document.activeElement) && document.activeElement !== aside) return;
  (opened ? aside.querySelector("[data-file-back]") : tab).focus({ preventScroll: true });
}

async function lookFor(list, path) {
  const timer = window.setTimeout(() => { status.textContent = `Loading ${path.split("/").pop()}`; }, WAIT_MS);
  try {
    return await list.hasFile(path);
  } finally {
    window.clearTimeout(timer);
    status.textContent = "";
  }
}

function reveal(aside, host, link) {
  if (aside.closest("[data-assistant-aside-home]")) {
    host.querySelector("[data-assistant-watching-button]").click();
    return null;
  }
  const opening = aside.classList.contains("showing");
  if (!opening && aside.checkVisibility({ visibilityProperty: true })) return null;
  if (!opening && getComputedStyle(aside).position !== "fixed") {
    toggleAsideFold();
    return null;
  }
  const shown = new Promise((resolve) => { aside.addEventListener("shown.bs.offcanvas", resolve, { once: true }); });
  if (opening) return shown;
  aside.addEventListener("hidden.bs.offcanvas", () => link.focus({ preventScroll: true }), { once: true });
  window.bootstrap.Offcanvas.getOrCreateInstance(aside).show();
  return shown;
}
