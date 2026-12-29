// commitDate is how a commit's time reads next to it: the device's own format,
// because that is the one its owner reads without translating.
export function commitDate(seconds) {
  if (!seconds) return "";
  return new Date(seconds * 1000).toLocaleString();
}

// isoDate is the compact form for a gutter, the local day as 2026-09-25. The
// whole date stands in the tooltip through commitDate.
export function isoDate(seconds) {
  if (!seconds) return "";
  const d = new Date(seconds * 1000);
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// shortName keeps a gutter narrow. The full name is in the tooltip.
export function shortName(name) {
  const first = String(name || "").split(/\s+/)[0] || "";
  return first.length > 12 ? `${first.slice(0, 11)}…` : first;
}

// shortRev cuts a hash to seven digits and a long name in its middle.
export function shortRev(name) {
  if (/^[0-9a-f]{7,40}$/i.test(name)) return name.slice(0, 7);
  if (name.length > 28) return `${name.slice(0, 13)}…${name.slice(-13)}`;
  return name;
}

// compareSummary is the line over the files of a compare: how many changed,
// or how many of them (shown) a filter found, null without one.
export function compareSummary(answer, { added, removed }, total, shown) {
  if (!answer) return "";
  let text = total === 1 ? "1 change" : `${total} changes`;
  if (shown !== null) text = `${shown} of ${total} ${total === 1 ? "match" : "matches"}`;
  else if (total > 0 && (added || removed)) text += ` · +${added} −${removed}`;
  if (answer.truncated) text += " · the list is cut off";
  if (answer.gone) text += ` · the picked base ${answer.gone} is gone, the suggested base stands`;
  return text;
}

export function formatSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
}

// The two measures the diff limits are read against.
export function countLines(text) {
  if (!text) return 0;
  let lines = 1;
  for (let i = 0; i < text.length; i += 1) {
    if (text.charCodeAt(i) === 10) lines += 1;
  }
  return lines;
}

const utf8 = new TextEncoder();

export function byteLength(text) {
  return text ? utf8.encode(text).length : 0;
}

export const baseName = (path) => path.split("/").pop();

export function parentDir(path) {
  const i = path.lastIndexOf("/");
  return i >= 0 ? path.slice(0, i) : "";
}

// externalHint cuts the folder of an absolute path from the front, never from
// the end: what says which file this is, the module and its version, stands
// at the end of it, and that is exactly what an ellipsis on the right would
// eat. The whole path stays in the tooltip.
export function externalHint(path) {
  const parts = parentDir(path).split("/").filter(Boolean);
  const tail = parts.slice(-2).join("/");
  return parts.length > 2 ? `…/${tail}` : `/${tail}`;
}
