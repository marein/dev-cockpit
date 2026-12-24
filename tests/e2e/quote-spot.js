// spotOf reads the passage of box a jump marked: its words, how many copies of it
// stand before it and whether it is on the screen of view. A passage that fits has
// to show every line from its first to its last letter.
const spotOf = (page, box, view) => page.evaluate(([boxSel, viewSel]) => {
  const root = document.querySelector(boxSel);
  const marks = root ? [...document.querySelectorAll(".dc-quote-mark > div")].map((each) => each.getBoundingClientRect()) : [];
  if (!marks.length) return null;
  const letter = document.createRange();
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, (node) => (node.parentElement.closest("style, script, template, [hidden]") ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT));
  const range = document.createRange();
  let found = false;
  for (let node = walk.nextNode(); node; node = walk.nextNode()) {
    for (let i = 0; i < node.data.length; i += 1) {
      if (!node.data[i].trim()) continue;
      letter.setStart(node, i);
      letter.setEnd(node, i + 1);
      const at = letter.getBoundingClientRect();
      const [x, y] = [at.left + at.width / 2, at.top + at.height / 2];
      if (!at.width || !marks.some((mark) => x > mark.left && x < mark.right && y > mark.top && y < mark.bottom)) continue;
      if (!found) range.setStart(node, i);
      range.setEnd(node, i + 1);
      found = true;
    }
  }
  if (!found) return null;
  const words = range.toString();
  const before = document.createRange();
  before.setStart(root, 0);
  before.setEnd(range.startContainer, range.startOffset);
  const rects = [...range.getClientRects()].filter((each) => each.width);
  const [rect] = rects;
  const [left, right] = [Math.min(...rects.map((each) => each.left)), Math.max(...rects.map((each) => each.right))];
  const shown = range.cloneContents();
  for (const each of shown.querySelectorAll("style, [hidden]")) each.remove();
  const body = document.querySelector(viewSel).getBoundingClientRect();
  const seen = rect.top >= body.top && rect.bottom <= body.bottom && rect.left >= body.left - 1 && rect.left < body.right - 8;
  const hit = seen && document.elementFromPoint(rect.left + 2, rect.top + rect.height / 2);
  const whole = right - left > body.width || (left >= body.left - 1 && right <= body.right + 1);
  return { words: shown.textContent.replace(/\s+/g, " ").trim(), nth: before.toString().split(words).length - 1, seen: Boolean(hit && root.contains(hit) && whole), left: Math.round(left - body.left), top: Math.round(rect.top - body.top) };
}, [box, view]);

module.exports = { spotOf };
