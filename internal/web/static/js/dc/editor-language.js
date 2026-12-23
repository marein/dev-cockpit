import { LANGS, STREAM_LANGS, STREAM_NAMES, langUrl, modeUrl } from "@dc/editor-filetypes";

// A file without a known extension still says what it is on its first line.
// Only the shells are read that way, their shebang is unambiguous.
function shebangMode(firstLine) {
  const m = /^#!\s*(\S+)(?:\s+(\S+))?/.exec(firstLine || "");
  if (!m) return null;
  const interpreter = (m[1].endsWith("/env") ? m[2] || "" : m[1]).split("/").pop();
  return /^(sh|bash|zsh|ksh|dash|ash|fish)$/.test(interpreter || "") ? "shell" : null;
}

// language is the @codemirror/language module.
export async function languageFor(language, filename, firstLine) {
  const name = (filename || "").toLowerCase();
  const ext = name.includes(".") ? name.split(".").pop() : STREAM_NAMES[name] || "";
  // Dockerfile.dev and friends keep the type in front of the dot.
  const byName = STREAM_NAMES[name] || (name.startsWith("dockerfile.") ? "dockerfile" : "");
  const known = STREAM_LANGS[byName || ext];
  const shebang = !known && !LANGS[ext] ? shebangMode(firstLine) : null;
  const stream = known || (shebang ? [shebang, shebang] : null);
  try {
    if (stream) {
      const [mode, fn] = stream;
      const mod = await import(modeUrl(mode));
      return language.StreamLanguage.define(mod[fn]);
    }
    const spec = LANGS[ext];
    if (!spec) return [];
    const [pkg, fn, arg] = spec;
    const mod = await import(langUrl(pkg));
    return arg ? mod[fn](arg) : mod[fn]();
  } catch (err) {
    console.warn("language load failed", err);
    return [];
  }
}
