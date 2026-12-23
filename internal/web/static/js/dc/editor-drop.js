// A dropped folder arrives as a directory entry, not as files. webkitGetAsEntry
// walks it in every current browser; the File System Access API would only
// cover Chromium. More than MAX_DROP_FILES entries is refused, an archive is
// the better route for a tree that size (the tree menu unpacks it again).
const MAX_DROP_FILES = 1000;

function readEntries(reader) {
  return new Promise((resolve, reject) => reader.readEntries(resolve, reject));
}

async function walkEntry(entry, prefix, out) {
  if (out.length > MAX_DROP_FILES) return;
  if (entry.isFile) {
    const file = await new Promise((resolve, reject) => entry.file(resolve, reject));
    out.push({ file, rel: prefix });
    return;
  }
  const reader = entry.createReader();
  const here = prefix ? `${prefix}/${entry.name}` : entry.name;
  for (;;) {
    const batch = await readEntries(reader);
    if (!batch.length) return;
    for (const child of batch) await walkEntry(child, here, out);
  }
}

// The entries have to be read before the event handler returns, the items
// list is emptied afterwards. What this answers stays usable from the walk.
export function transferEntries(items) {
  return [...(items || [])]
    .map((item) => (item.kind === "file" && item.webkitGetAsEntry ? item.webkitGetAsEntry() : null))
    .filter(Boolean);
}

// collectDrop returns {file, rel} pairs for everything in the drop, or null
// when the browser hands over no directory entries (plain files then).
export async function collectDrop(entries) {
  if (!entries.some((entry) => entry.isDirectory)) return null;
  const out = [];
  for (const entry of entries) await walkEntry(entry, "", out);
  if (out.length > MAX_DROP_FILES) {
    throw new Error(`That folder holds more than ${MAX_DROP_FILES} files. Upload it as an archive and extract it here.`);
  }
  return out;
}
