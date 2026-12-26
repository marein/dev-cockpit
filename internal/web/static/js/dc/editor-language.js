import { LANGS, STREAM_LANGS, STREAM_NAMES, langUrl, modeUrl } from "@dc/editor-filetypes";

const INTERPRETERS = [
  [/^(sh|bash|zsh|ksh|dash|ash|fish)$/, "sh"],
  [/^(python|pypy)[\d.]*$/, "py"],
  [/^node(js)?$/, "mjs"],
  [/^php[\d.]*$/, "php"],
  [/^ruby[\d.]*$/, "rb"],
  [/^perl[\d.]*$/, "pl"],
];

function shebangExt(firstLine) {
  const [program = "", ...words] = (/^#!\s*(.*)/.exec(firstLine || "")?.[1] || "").split(/\s+/);
  const named = /(^|\/)env$/.test(program) ? words.find((word) => !word.startsWith("-") && !word.includes("=")) || "" : program;
  return INTERPRETERS.find(([pattern]) => pattern.test(named.split("/").pop()))?.[1] || "";
}

// languageKey names the language of a file, "" for plain text. A file without a
// known extension says what it is on its first line.
export function languageKey(filename, firstLine) {
  const name = (filename || "").toLowerCase();
  const ext = name.includes(".") ? name.split(".").pop() : STREAM_NAMES[name] || "";
  // Dockerfile.dev and friends keep the type in front of the dot.
  const key = STREAM_NAMES[name] || (name.startsWith("dockerfile.") ? "dockerfile" : ext);
  return STREAM_LANGS[key] || LANGS[key] ? key : shebangExt(firstLine);
}

// language is the @codemirror/language module.
export async function languageFor(language, filename, firstLine) {
  const key = languageKey(filename, firstLine);
  const stream = STREAM_LANGS[key];
  try {
    if (stream) {
      const [mode, fn] = stream;
      const mod = await import(modeUrl(mode));
      return language.StreamLanguage.define(mod[fn]);
    }
    const spec = LANGS[key];
    if (!spec) return [];
    const [pkg, fn, arg] = spec;
    const mod = await import(langUrl(pkg));
    return arg ? mod[fn](arg) : mod[fn]();
  } catch (err) {
    console.warn("language load failed", err);
    return [];
  }
}
