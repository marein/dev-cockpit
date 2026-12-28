import { shareDivider } from "@dc/editor-divider";

// tieMergeView wires what the editor adds to a side by side view of
// @codemirror/merge: the two sides scrolling together sideways and the
// divider between them. Aborting the controller it returns takes all of it
// down, the view's DOM goes with the view.
export function tieMergeView(view, { onMoved, share, onShare, onDivider }) {
  const ac = new AbortController();
  syncSideways(view, onMoved, ac.signal);
  wireDivider(view, share, onShare, onDivider, ac.signal);
  return ac;
}

// The two sides of a merge view already share the vertical axis: the outer
// .cm-mergeView is their scroller and the editors grow to their full height,
// see fillsTheBox in the editor. The horizontal axis is the one they do not
// share, every editor keeps its own .cm-scroller for it, so with wrapping off
// the left column stands at one place and the right one at another and the
// two halves of a line are no longer next to each other. This ties them
// together on that axis alone and leaves the vertical scroller exactly where
// the package put it.
//
// Writing scrollLeft raises a scroll event of its own, and answering that
// one would send the value straight back. Comparing the two values instead
// of guarding is not enough either: a side whose longest line is shorter
// clamps what it is given, keeps answering with its own end and pulls its
// neighbour back there, which is a comparison that refuses to scroll past
// the shorter file's width. So a write that really moved the other side
// marks it, and that one event is spent instead of answered.
function syncSideways(view, onMoved, signal) {
  const sides = [view.a.scrollDOM, view.b.scrollDOM];
  const echo = new Set();
  view.dom.addEventListener("scroll", () => onMoved(), { signal, passive: true });
  for (const [index, from] of sides.entries()) {
    const to = sides[index === 0 ? 1 : 0];
    from.addEventListener("scroll", () => {
      onMoved();
      if (echo.delete(from)) return;
      const was = to.scrollLeft;
      if (was === from.scrollLeft) return;
      to.scrollLeft = from.scrollLeft;
      if (to.scrollLeft !== was) echo.add(to);
    }, { signal, passive: true });
  }
}

// onDivider gets the distance of the divider's middle from the view's left edge in
// pixels, and 0 once the view is gone, so what stands above the two sides can
// follow it.
function wireDivider(view, share, onShare, onDivider, signal) {
  const left = view.a.dom.parentNode;
  const right = view.b.dom.parentNode;
  const divider = document.createElement("div");
  divider.className = "editor-merge-divider";
  divider.dataset.editorMergeDivider = "";
  right.before(divider);
  let placed = -1;
  shareDivider(left.parentNode, divider, {
    share,
    onShare,
    signal,
    place(used, room) {
      left.style.flexGrow = String(used);
      right.style.flexGrow = String(1 - used);
      const middle = room > 0 ? Math.round(used * room + divider.offsetWidth / 2) : 0;
      if (middle !== placed) onDivider(middle);
      placed = middle;
    },
  });
  signal.addEventListener("abort", () => onDivider(0));
}
