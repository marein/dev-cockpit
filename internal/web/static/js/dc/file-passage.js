export const BLOCK_TAGS = new Set([
  "ADDRESS", "ARTICLE", "ASIDE", "BLOCKQUOTE", "BR", "DD", "DETAILS",
  "DIALOG", "DIV", "DL", "DT", "FIELDSET", "FIGCAPTION", "FIGURE",
  "FOOTER", "FORM", "H1", "H2", "H3", "H4", "H5", "H6", "HEADER",
  "HGROUP", "HR", "LI", "MAIN", "NAV", "OL", "P", "PRE", "SECTION",
  "SUMMARY", "TABLE", "TBODY", "TD", "TFOOT", "TH", "THEAD", "TR", "UL",
]);

const LIST_MARK = "\u0001";
const BEFORE_WORDS = 12;
const BEFORE_CHARS = 200;

const UNREAD = "script, style, template, [hidden]";

// readable walks the elements and texts of a file that a reader sees. It skips the
// hidden source of a drawn diagram and the style sheet in its drawing.
function readable(root) {
  return document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT, (node) => (
    node.nodeType === Node.ELEMENT_NODE && node.matches(UNREAD) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
  ));
}

// rangeTexts yields the text nodes of a range with the part of each inside it. It
// leaves out blank parts unless blank is set.
export function* rangeTexts(range, blank = false) {
  const walk = readable(range.commonAncestorContainer);
  for (let node = walk.currentNode; node; node = walk.nextNode()) {
    if (node.nodeType !== Node.TEXT_NODE || !range.intersectsNode(node)) continue;
    const from = node === range.startContainer ? range.startOffset : 0;
    const to = node === range.endContainer ? range.endOffset : node.data.length;
    if (blank || node.data.slice(from, to).trim()) yield { node, from, to };
  }
}

function wordsBefore(box, node, at) {
  const walk = readable(box);
  walk.currentNode = node;
  let text = node.nodeType === Node.TEXT_NODE ? node.data.slice(0, at) : "";
  while (text.length < 2 * BEFORE_CHARS && walk.previousNode()) {
    const prev = walk.currentNode;
    if (prev.nodeType === Node.TEXT_NODE) text = prev.data + text;
    else if (BLOCK_TAGS.has(prev.tagName)) text = ` ${text}`;
  }
  return text.split(/\s+/).filter(Boolean).slice(-BEFORE_WORDS);
}

// passageBefore answers the last words in front of a selected range. If a file holds
// the passage more than once, findPassage picks the copy by these words.
export function passageBefore(box, range) {
  // A range can start at an element instead of a text.
  const { value: first } = rangeTexts(range).next();
  const start = first ? [first.node, first.from] : [range.startContainer, 0];
  return wordsBefore(box, ...start).join(" ").slice(-BEFORE_CHARS);
}

// fileIndex is the text of a rendered file without white space, with LIST_MARK at
// the start of each list item. A quote holds the item's number there, which changes
// when the item moves. A table head is in capitals if its style shows it so, a quote
// holds it that way.
function fileIndex(box, folded) {
  const chars = [];
  const map = [];
  const walk = (node, capitals) => {
    if (node.nodeType === Node.TEXT_NODE) {
      for (let i = 0; i < node.data.length; i += 1) {
        if (/\s/.test(node.data[i])) continue;
        for (const char of capitals ? node.data[i].toUpperCase() : node.data[i]) {
          chars.push(char);
          map.push({ node, start: i, end: i + 1 });
        }
      }
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE || node.matches(UNREAD)) return;
    if (node.tagName === "LI") {
      chars.push(LIST_MARK);
      map.push(null);
    }
    const shut = !folded && node.matches("details:not([open])");
    const upper = capitals || (node.tagName === "TH" && getComputedStyle(node).textTransform === "uppercase");
    for (const child of node.childNodes) if (!shut || child.nodeName === "SUMMARY") walk(child, upper);
  };
  walk(box, false);
  return { text: chars.join(""), map };
}

// passagePattern turns a quote into a pattern for fileIndex. A line that starts with
// a list marker matches a list item or the same characters in the text. A quote from
// inside a nested list has no markers, so marks may stand between its lines.
function passagePattern(text) {
  const literal = (words) => words.replace(/\s+/g, "").replace(/[\\^$.*+?()[\]{}|]/g, "\\$&");
  const lines = text.split("\n").filter((line) => line.trim()).map((line) => {
    const [, marker, rest] = line.match(/^\s*(-|\d+\.)(?=\s|$)(.*)$/) || [];
    return marker ? `(?:${LIST_MARK}|${literal(marker)})${literal(rest)}` : literal(line);
  });
  return lines.length ? new RegExp(lines.join(`${LIST_MARK}*`), "g") : null;
}

function passageRanges({ text, map }, pattern) {
  const ranges = [];
  pattern.lastIndex = 0;
  for (let hit = pattern.exec(text); hit; hit = pattern.exec(text)) {
    const spots = map.slice(hit.index, hit.index + hit[0].length).filter(Boolean);
    pattern.lastIndex = hit.index + 1;
    if (!spots.length) continue;
    const range = document.createRange();
    range.setStart(spots[0].node, spots[0].start);
    range.setEnd(spots.at(-1).node, spots.at(-1).end);
    ranges.push(range);
  }
  return ranges;
}

// passagePatterns are the patterns of a quote in the order to try them. The server
// ends a quote it cut with an ellipsis, the second pattern leaves it out. The cut can
// fall into the number of a list item, which is left out too.
function passagePatterns(text) {
  const cut = text.trimEnd().match(/^(.*?)(?:\n\s*\d+)?…$/s);
  return [text, ...(cut ? [cut[1]] : [])].map(passagePattern).filter(Boolean);
}

// findPassage answers the copy of the passage with the most matching words in front
// of it, the first copy on a tie. It searches folded parts only if the rest does not
// hold the passage.
export function findPassage(box, text, before) {
  const patterns = passagePatterns(text);
  let ranges = [];
  for (const folded of box.querySelector("details:not([open])") ? [false, true] : [false]) {
    const index = fileIndex(box, folded);
    for (const pattern of patterns) if (!ranges.length) ranges = passageRanges(index, pattern);
  }
  if (ranges.length < 2) return ranges[0] || null;
  const known = before.split(" ").filter(Boolean).reverse();
  let best = null;
  let most = -1;
  for (const range of ranges) {
    const words = wordsBefore(box, range.startContainer, range.startOffset).reverse();
    const off = known.findIndex((word, i) => word !== words[i]);
    const same = off < 0 ? known.length : off;
    if (same > most) [best, most] = [range, same];
  }
  return best;
}
