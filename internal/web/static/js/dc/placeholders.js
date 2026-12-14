const TOKEN = /\{\{([\p{L}\p{N} _-]+)(?::([^}\r\n]*))?\}\}/gu;
const NAME_MAX = 40;

function nameOf(raw) {
  const name = raw.trim();
  return name && [...name].length <= NAME_MAX ? name : "";
}

export function placeholderFields(text) {
  const fields = new Map();
  for (const [, raw, fallback = ""] of text.matchAll(TOKEN)) {
    const name = nameOf(raw);
    if (!name) continue;
    const field = fields.get(name);
    if (!field) fields.set(name, { name, value: fallback.trim() });
    else if (!field.value) field.value = fallback.trim();
  }
  return [...fields.values()];
}

// A name left empty keeps its placeholder, so it can still be filled in the box.
export function fillPlaceholders(text, values) {
  return text.replace(TOKEN, (token, raw) => {
    const name = nameOf(raw);
    const value = name ? (values.get(name) || "").trim() : "";
    return value || token;
  });
}
