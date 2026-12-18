const waiting = [];
const filling = new WeakSet();

export function deferred(region, pull) {
  if (!region.hasAttribute("deferred")) return false;
  if (filling.has(region)) return true;
  filling.add(region);
  if (!waiting.length) queueMicrotask(flush);
  waiting.push({ region, pull });
  return true;
}

function flush() {
  for (const { region, pull } of waiting.splice(0)) {
    if (!region.isConnected) {
      filling.delete(region);
      continue;
    }
    Promise.resolve()
      .then(pull)
      .catch(() => {})
      .finally(() => {
        region.removeAttribute("deferred");
        filling.delete(region);
      });
  }
}
