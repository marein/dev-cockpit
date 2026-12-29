import { savedRow } from "@dc/editor-scroll";

// The open tabs, their order, the active one, the revision each one is
// compared against, the left side's share of its side by side view and
// whether the blame gutter is on. Every entry carries a type; a bare string
// is an older saved state and reads as type "file", so nothing has to be
// migrated. A comparison is its two paths: the content comes from the disk
// on restore, unsaved changes fall away like they do for every other tab.
export function savedLines(lines) {
  if (!Array.isArray(lines)) return [];
  return [...new Set(lines.filter((n) => Number.isInteger(n) && n > 0))].slice(0, 500);
}

export function savedView(v) {
  const place = (p) => !!p && typeof p.line === "number" && typeof p.column === "number";
  if (!v || !place(v.anchor) || !place(v.head)) return null;
  const out = {
    anchor: { line: v.anchor.line, column: v.anchor.column },
    head: { line: v.head.line, column: v.head.column },
    scrollTop: Math.max(0, Math.round(Number(v.scrollTop) || 0)),
    scrollLeft: Math.max(0, Math.round(Number(v.scrollLeft) || 0)),
  };
  const row = savedRow(v.row);
  if (row) out.row = row;
  const expanded = savedLines(v.expanded);
  if (expanded.length) out.expanded = expanded;
  return out;
}

export function savedShare(v) {
  return typeof v === "number" && v > 0 && v < 1 ? v : 0;
}

export function savedScroll(s) {
  if (!s || typeof s !== "object") return null;
  return {
    top: Math.max(0, Math.round(Number(s.top) || 0)),
    left: Math.max(0, Math.round(Number(s.left) || 0)),
  };
}

// savedPlace is the page and the zoom of a PDF.
export function savedPlace(p) {
  if (!Number.isInteger(p?.page) || p.page < 1) return null;
  const [scale, left, top] = [p.scale, p.left, p.top].map((n) => (Number.isFinite(n) ? n : 0));
  return { page: p.page, scale: Math.max(0, scale), left, top };
}

// The page of an HTML file reports its scroll positions as one text
// (@dc/html-preview), a Markdown preview has top and left.
function savedPreviewPlace(p) {
  if (typeof p?.at === "string") return { at: p.at };
  return typeof p?.top === "number" ? savedScroll(p) : null;
}

// savedEntries reads a stored set, whatever age it is: bare strings are file
// paths, and the legacy diff map marks which of them had a comparison open.
// An entry it cannot read stays as null, the groups count positions.
export function savedEntries(saved, headRev) {
  const legacy = saved.diff && typeof saved.diff === "object" ? saved.diff : {};
  return saved.open.map((e) => {
    if (typeof e === "string" && e) {
      const old = legacy[e];
      return { type: "file", path: e, diff: old && old.mode && old.mode !== "off" ? headRev : "", blame: false, preview: false };
    }
    if (e && typeof e === "object" && e.type === "compare" && typeof e.left === "string" && typeof e.right === "string") return e;
    if (e && typeof e === "object" && e.type === "revdiff" && typeof e.left === "string" && typeof e.right === "string"
      && typeof e.leftRev === "string" && typeof e.rightRev === "string") {
      const label = (text, rev) => (typeof text === "string" ? text : rev.slice(0, 7));
      return { ...e, leftLabel: label(e.leftLabel, e.leftRev), rightLabel: label(e.rightLabel, e.rightRev) };
    }
    if (e && typeof e === "object" && (e.type === "terminal" || e.type === "assistant") && typeof e.id === "string" && e.id) {
      return { type: e.type, id: e.id, launch: typeof e.launch === "string" ? e.launch : undefined };
    }
    if (e && typeof e === "object" && e.type === "external" && typeof e.path === "string" && e.path) {
      return { type: "external", path: e.path, view: savedView(e.view) };
    }
    if (e && typeof e === "object" && e.type === "revision" && typeof e.path === "string" && e.path
      && typeof e.rev === "string" && e.rev && typeof e.label === "string") {
      return { type: "revision", path: e.path, rev: e.rev, label: e.label, view: savedView(e.view) };
    }
    if (e && typeof e === "object" && typeof e.path === "string" && e.path) {
      return {
        type: "file",
        path: e.path,
        diff: typeof e.diff === "string" ? e.diff : "",
        diffFrom: typeof e.diffFrom === "string" ? e.diffFrom : "",
        diffSplit: e.diffSplit === true,
        diffShare: savedShare(e.diffShare),
        blame: e.blame === true,
        preview: e.preview === true,
        previewShare: savedShare(e.previewShare),
        previewPlace: savedPreviewPlace(e.previewPlace),
        place: savedPlace(e.place),
        view: savedView(e.view),
      };
    }
    return null;
  });
}

export const LAYOUT_SAVE_MS = 300;
