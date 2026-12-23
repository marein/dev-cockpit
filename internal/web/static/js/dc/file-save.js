import { confirm, notice } from "@dc/dialog";
import { ensureOk, onLink, postForm } from "@dc/http";

// writeFile sends the version the file was loaded with. The server writes only
// while the disk still holds that version, so a save never overwrites what
// somebody else wrote. It returns the version it wrote, the next save sends that
// one. err.conflict is "changed" or "deleted" when the server refused, the caller
// then asks the user.
export async function writeFile(base, path, content, version) {
  const res = await postForm(`${base}/file`, { path, content, version: version || "" });
  if (res.status === 409) {
    const data = await res.json().catch(() => null);
    const err = new Error((data && data.error) || "Failed to save file.");
    err.status = 409;
    if (data && (data.conflict === "changed" || data.conflict === "deleted")) err.conflict = data.conflict;
    throw err;
  }
  await ensureOk(res, "Failed to save file.");
  const data = await res.json().catch(() => null);
  return (data && data.version) || "";
}

// The two questions after a refused save. Neither offers to overwrite. Cancel
// keeps the typed text and writes nothing. writers names who else writes there
// and follows "by".
export function askReloadOverBuffer(path, writers) {
  return confirm({
    title: `"${path}" changed on disk.`,
    text: `The file was changed after you opened it, by ${writers}. Nothing was saved.`,
    warning: "Reload replaces your unsaved changes with the text on disk. Cancel keeps them.",
    kind: "danger", confirmText: "Reload",
  });
}

// A guest's save makes no file, the server refuses it. So a guest gets a notice
// that says how to keep the text, and the caller gets false.
export async function askRecreateFile(path, writers) {
  const title = `"${path}" no longer exists on the server.`;
  const text = `The file was deleted after you opened it, by ${writers}. Nothing was saved.`;
  if (onLink()) {
    await notice({ kind: "error", title, text: `${text} Your text stays here. To keep it as a file, send it with a message.` });
    return false;
  }
  return confirm({
    title,
    text: `${text} Create again writes your text as a new file. Cancel keeps your text.`,
    confirmText: "Create again",
  });
}
