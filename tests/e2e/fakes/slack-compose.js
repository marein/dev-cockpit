// What Slack makes of a typed message, for the fake Slack (fakes/slack): its
// text, with &, < and > escaped, a name behind @ as a mention, an address as a
// link and an emoji as its shortcode, and its rich_text blocks, whose emoji
// elements carry the code points
// (https://docs.slack.dev/reference/block-kit/block-elements/emoji-element).
// In code none of these is replaced, only the text is escaped. An emoji is
// typed as its shortcode or its character, :party-cockpit: is a custom one
// without code points. A line behind "> " is a quote, one behind "• " a list
// item, *bold*, _italic_ and ~strike~ are styles.

const EMOJI = {
  smile: "1f604",
  heart: "2764-fe0f",
  tada: "1f389",
  "+1": "1f44d",
  wave: "1f44b",
  "flag-de": "1f1e9-1f1ea",
  "woman-technologist": "1f469-200d-1f4bb",
  "party-cockpit": "",
};
const TONED = ["+1", "wave", "woman-technologist"];
const TONES = { 2: "1f3fb", 3: "1f3fc", 4: "1f3fd", 5: "1f3fe", 6: "1f3ff" };
const STYLES = { "*": "bold", _: "italic", "~": "strike" };

const quoted = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const escaped = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const characters = (points) => points.split("-").map((p) => String.fromCodePoint(parseInt(p, 16))).join("");

// CODES maps a shortcode to its code points, a skin tone follows the first.
const CODES = new Map();
for (const [name, points] of Object.entries(EMOJI)) {
  CODES.set(name, points);
  if (TONED.includes(name)) for (const [n, tone] of Object.entries(TONES)) CODES.set(`${name}::skin-tone-${n}`, points.replace(/^[^-]+/, `$&-${tone}`));
}
const TYPED = new Map([...CODES].filter(([, points]) => points).map(([name, points]) => [characters(points), name]));
const longest = (list) => [...list].sort((a, b) => b.length - a.length).map(quoted).join("|");

const composer = (ids) => {
  const token = new RegExp([
    "`(?<code>[^`\\n]+)`",
    `(?<![\\w@-])@(?<who>${longest(Object.keys(ids))})\\b`,
    "(?<url>https?:\\/\\/[^\\s<>()`]+)",
    `:(?<name>${longest(CODES.keys())}):`,
    `(?<character>${longest(TYPED.keys())})`,
    "(?<![\\w*~])(?<mark>[*_~])(?<styled>[^\\s*_~](?:[^\\n*_~]*[^\\s*_~])?)\\k<mark>(?![\\w*~])",
  ].join("|"), "gu");

  // inline turns typed text into block elements and the text Slack sends.
  function inline(typed, style) {
    const elements = [];
    let text = "";
    const styled = (e) => (style ? { ...e, style } : e);
    const plain = (s) => {
      if (s) elements.push(styled({ type: "text", text: s }));
      text += escaped(s);
    };
    let at = 0;
    for (const m of typed.matchAll(token)) {
      plain(typed.slice(at, m.index));
      at = m.index + m[0].length;
      const { code, who, url, name, character, mark, styled: words } = m.groups;
      if (code) {
        elements.push({ type: "text", text: code, style: { ...style, code: true } });
        text += `\`${escaped(code)}\``;
      } else if (who) {
        elements.push(styled({ type: "user", user_id: ids[who] }));
        text += `<@${ids[who]}>`;
      } else if (url) {
        elements.push(styled({ type: "link", url }));
        text += `<${escaped(url)}>`;
      } else if (mark) {
        const inner = inline(words, { ...style, [STYLES[mark]]: true });
        elements.push(...inner.elements);
        text += mark + inner.text + mark;
      } else {
        const emoji = name || TYPED.get(character);
        const points = CODES.get(emoji);
        elements.push(styled({ type: "emoji", name: emoji, ...(points ? { unicode: points } : {}) }));
        text += `:${emoji}:`;
      }
    }
    plain(typed.slice(at));
    return { elements, text };
  }

  const kindOf = (line) => (line.startsWith("> ") ? "rich_text_quote" : line.startsWith("• ") ? "rich_text_list" : "rich_text_section");

  return function compose(typed) {
    const elements = [];
    let text = "";
    typed.split(/```([\s\S]+?)```/).forEach((stretch, i) => {
      if (i % 2) {
        elements.push({ type: "rich_text_preformatted", elements: [{ type: "text", text: stretch }] });
        text += `\`\`\`${escaped(stretch)}\`\`\``;
        return;
      }
      if (!stretch) return;
      const groups = [];
      for (const line of stretch.split("\n")) {
        const kind = kindOf(line);
        const last = groups[groups.length - 1];
        if (last && last.kind === kind) last.lines.push(line);
        else groups.push({ kind, lines: [line] });
      }
      text += groups.map(({ kind, lines }) => {
        if (kind === "rich_text_section") {
          const read = inline(lines.join("\n"));
          if (read.elements.length) elements.push({ type: kind, elements: read.elements });
          return read.text;
        }
        const read = lines.map((l) => inline(l.slice(2)));
        if (kind === "rich_text_list") {
          elements.push({ type: kind, style: "bullet", indent: 0, elements: read.map((r) => ({ type: "rich_text_section", elements: r.elements })) });
          return read.map((r) => `• ${r.text}`).join("\n");
        }
        elements.push({ type: kind, elements: read.flatMap((r, n) => (n ? [{ type: "text", text: "\n" }, ...r.elements] : r.elements)) });
        return read.map((r) => `&gt; ${r.text}`).join("\n");
      }).join("\n");
    });
    return { text, blocks: elements.length ? [{ type: "rich_text", elements }] : null };
  };
};

module.exports = { composer };
