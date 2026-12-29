import { baseName } from "@dc/editor-format";
import { previewEntry, restorePreview } from "@dc/editor-preview";
import { savedLines, savedScroll, savedShare } from "@dc/editor-saved";

// The paths of the tabs that stand for no file of the tree. They start with a
// double slash, which no project relative path does, and their parts are encoded,
// so they stay usable in a selector.
export const comparePath = (left, right) => `//compare/${encodeURIComponent(left)}/${encodeURIComponent(right)}`;
export const revdiffPath = (leftRev, rightRev, path) =>
  `//revdiff/${encodeURIComponent(leftRev)}/${encodeURIComponent(rightRev)}/${encodeURIComponent(path)}`;
export const revisionPath = (rev, path) => `//rev/${encodeURIComponent(rev)}/${encodeURIComponent(path)}`;
export const compareName = (left, right) => `${baseName(left)} ⇄ ${baseName(right)}`;

// noAnswer tells a read that says nothing about the file from one the server
// refused: the connection broke, the server failed or the session ended.
export const noAnswer = (err) => err instanceof TypeError || err instanceof SyntaxError || err?.status >= 500 || err?.status === 401;

export const isUnread = (tab) => tab?.kind === "unread";

// askedDiff is the revision of the diff a tab shows or still loads, empty without one.
export const askedDiff = (tab) => (tab?.diffWish || tab)?.diffRev || "";

// lostDiff says the revision a tab's diff reads got no answer. The file stands
// without it, the diff stays on and stored.
export const lostDiff = (tab) => !!tab?.diffLost && tab.diffLost === askedDiff(tab);

// unbuiltDiff says the tab carries a diff that does not stand on its file yet.
export const unbuiltDiff = (tab) => !!tab.diffRev && tab.diffOriginal == null;

// The diff a tab asked for is its wish until it stands. A save of the tabs stores
// it, and a tab that is left or read again takes it back.
export const takeDiffWish = (tab) => Object.assign(tab, tab.diffWish, { diffWish: null, diffOriginal: null });

// wearDiff gives a tab another diff to build, or none.
export const wearDiff = (tab, diffRev = "", diffFrom = "", diffSplit = false) =>
  Object.assign(tab, { diffRev, diffFrom, diffSplit, diffOriginal: null, diffWish: null, diffLost: "" });

const SHAPES = {
  file: (e) => ({ path: e.path, name: baseName(e.path) }),
  external: (e) => ({ path: e.path, name: baseName(e.path), external: true }),
  revision: (e) => ({
    path: revisionPath(e.rev, e.path), name: baseName(e.path), external: true, revision: { rev: e.rev, path: e.path, label: e.label },
  }),
  compare: (e) => ({ path: comparePath(e.left, e.right), name: compareName(e.left, e.right), compare: { left: e.left, right: e.right } }),
  revdiff: ({ left, right, leftRev, rightRev, leftLabel, rightLabel }) => ({
    path: revdiffPath(leftRev, rightRev, right),
    name: baseName(right),
    compare: { left, right, leftRev, rightRev, leftLabel, rightLabel, readOnly: true },
  }),
};

// unreadTab holds the place of a stored tab whose read got no answer. It has no
// text and its kind keeps every save off it. It is stored as it was.
export function unreadTab(entry, group) {
  const tab = { ...SHAPES[entry.type](entry), kind: "unread", group, dirty: false, view: entry.view || null };
  wearEntry(tab, entry);
  return tab;
}

// entryOf is what a tab is stored as, view its cursor and place, null without one.
export function entryOf(t, view) {
  if (t.terminal) return { type: "terminal", id: t.terminal.id, launch: t.terminal.launch };
  if (t.assistant) return { type: "assistant", id: t.assistant.id };
  const compared = t.compare ? t.group.editor.compareState(t) : {};
  const scroll = savedScroll(compared.scroll);
  const expanded = savedLines(compared.expanded);
  if (t.compare && t.compare.readOnly) {
    const entry = {
      type: "revdiff",
      left: t.compare.left,
      right: t.compare.right,
      leftRev: t.compare.leftRev,
      rightRev: t.compare.rightRev,
      leftLabel: t.compare.leftLabel,
      rightLabel: t.compare.rightLabel,
    };
    if (scroll) entry.scroll = scroll;
    if (expanded.length) entry.expanded = expanded;
    if (t.diffShare) entry.diffShare = t.diffShare;
    return entry;
  }
  if (t.compare) {
    const entry = { type: "compare", left: t.compare.left, right: t.compare.right };
    if (scroll) entry.scroll = scroll;
    if (expanded.length) entry.expanded = expanded;
    if (t.diffShare) entry.diffShare = t.diffShare;
    return entry;
  }
  if (t.revision) {
    const entry = { type: "revision", path: t.revision.path, rev: t.revision.rev, label: t.revision.label };
    if (view) entry.view = view;
    return entry;
  }
  if (t.external) return view ? { type: "external", path: t.path, view } : { type: "external", path: t.path };
  const { diffRev, diffFrom, diffSplit } = t.diffWish || t;
  if (!diffRev && !t.diffShare && !t.blameOn && !t.previewOn && !t.previewShare && !t.place && !view) return t.path;
  const entry = { type: "file", path: t.path };
  if (diffRev) entry.diff = diffRev;
  if (diffRev && diffFrom) entry.diffFrom = diffFrom;
  if (diffRev && diffSplit) entry.diffSplit = true;
  if (t.diffShare) entry.diffShare = t.diffShare;
  if (t.blameOn) entry.blame = true;
  Object.assign(entry, previewEntry(t));
  if (t.place) entry.place = t.place;
  if (view) entry.view = view;
  return entry;
}

// wearEntry gives a tab what its entry was stored with.
export function wearEntry(tab, entry) {
  const { diff: diffRev, diffFrom, diffSplit } = entry;
  if (diffRev) Object.assign(tab, { diffRev, diffFrom, diffSplit });
  if (entry.type === "file" && (!tab.kind || isUnread(tab))) {
    if (entry.blame) tab.blameOn = true;
    restorePreview(tab, entry);
  }
  if (entry.view && tab.handle && !tab.kind) tab.group.editor.restoreView(tab, entry.view);
  if (tab.kind && entry.place) tab.place = entry.place;
  tab.diffShare = savedShare(entry.diffShare);
  if (tab.compare) Object.assign(tab.compare, { scroll: savedScroll(entry.scroll), expanded: savedLines(entry.expanded) });
}

// takeOver lets a stored tab take the place of the one its file was opened in
// while the tabs were still read. It answers what the stored tab wears, null where
// the opened one stays: text was typed in it, or the file moved. now is the entry
// of the opened one, a diff, a preview or a blame turned on there is the newer wish.
export function takeOver(tab, early, entry, now) {
  if (entry.type !== "file" || early.dirty) return null;
  if (isUnread(tab)) {
    if (early.handle && early.group !== tab.group) tab.group.editor.adoptDoc(early.handle, early.group.editor);
    Object.assign(tab, { kind: "", view: null }, early, { group: tab.group });
  }
  if (early.version !== tab.version) return null;
  const { diffShare, previewShare } = entry;
  return { diffShare, previewShare, ...(now.diff || now.preview ? now : entry), type: "file", blame: !!(now.blame || entry.blame) };
}
