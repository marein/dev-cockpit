// Counts code points, an emoji is one character. length counts UTF-16 units,
// one or two per code point, which settles most texts without a walk.
export function longerThan(text, chars) {
  if (text.length <= chars) return false;
  if (text.length > chars * 2) return true;
  let count = 0;
  for (const _ of text) {
    count += 1;
    if (count > chars) return true;
  }
  return false;
}

export function pastedTextFile(text, now = new Date()) {
  const two = (n) => String(n).padStart(2, "0");
  const day = `${now.getFullYear()}${two(now.getMonth() + 1)}${two(now.getDate())}`;
  const time = `${two(now.getHours())}${two(now.getMinutes())}${two(now.getSeconds())}`;
  return new File([text], `pasted-text-${day}-${time}.txt`, { type: "text/plain" });
}
