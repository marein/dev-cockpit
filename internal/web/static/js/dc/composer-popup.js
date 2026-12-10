import { hitRanges } from "@dc/filter";

const MIN_ROOM_PX = 168;
const WIDE_PX = 320;
const MAX_WIDTH_PX = 640;
const GAP_PX = 8;

// A popup over a message box (the @ list, the template picker) stands in the
// box's form above it. It starts at the box where the form is wide enough and
// takes the form's width inside its padding where not, and its height is the
// room above the form, below the bound or the top of the visual viewport, so a
// phone's keyboard, resizing the layout or panning it, never covers it.
export function placePopup(panel, { form, input, bound }) {
  const box = form.getBoundingClientRect();
  const field = input.getBoundingClientRect();
  const view = window.visualViewport;
  const top = Math.max(view ? view.offsetTop : 0, bound ? bound.getBoundingClientRect().top : 0);
  const pad = parseFloat(window.getComputedStyle(form).paddingLeft) || 0;
  const wide = box.right - pad - field.left;
  panel.style.setProperty("--dc-mention-room", `${Math.max(MIN_ROOM_PX, Math.floor(box.top - top - GAP_PX))}px`);
  panel.style.setProperty("--dc-mention-left", `${wide >= WIDE_PX ? field.left - box.left : pad}px`);
  panel.style.setProperty("--dc-mention-width", `${wide >= WIDE_PX ? Math.min(MAX_WIDTH_PX, wide) : box.width - 2 * pad}px`);
}

// markText wraps the hits of a query in the text under root in <mark>, text
// nodes only, so what it marks is never read as markup.
export function markText(root, query) {
  if (!root || !query.trim()) return;
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const nodes = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) nodes.push(node);
  for (const node of nodes) {
    const ranges = hitRanges(node.data, query);
    if (!ranges.length) continue;
    const parts = [];
    let at = 0;
    for (const [start, end] of ranges) {
      if (start > at) parts.push(document.createTextNode(node.data.slice(at, start)));
      const mark = document.createElement("mark");
      mark.textContent = node.data.slice(start, end);
      parts.push(mark);
      at = end;
    }
    if (at < node.data.length) parts.push(document.createTextNode(node.data.slice(at)));
    node.replaceWith(...parts);
  }
}
