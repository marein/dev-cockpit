// A secondary region is a part of a page that its task goes on without and
// that costs more than the rest, or is not on the screen at first. The server
// renders it as a placeholder carrying `deferred` and the address of its
// fragment, the one it pulls again on its signals. Its element hands its pull
// over here when it connects, and every region of a page pulls once the page
// stands: after the swap put them in and the address moved, in one go, so their
// requests run side by side and none holds up another or the page.
//
// That first pull comes after every signal the stream brought before the
// region stood (missedServerEvent), so a region that deferred asks nothing
// more. Once it settled the region loses `deferred`, and a region that
// connects again, moved along with its surface, keeps what it shows. One that
// failed keeps its placeholder until its next signal pulls.
const waiting = [];
const filling = new WeakMap();

// deferred queues the first pull of a region the server rendered as a
// placeholder and answers whether it did; a region that came filled pulls only
// on its signals.
export function deferred(region, pull) {
  if (!region.hasAttribute("deferred")) return false;
  if (filling.has(region)) return true;
  let settle;
  filling.set(region, new Promise((resolve) => { settle = resolve; }));
  if (!waiting.length) queueMicrotask(flush);
  waiting.push({ region, pull, settle });
  return true;
}

// filled answers once the first pull of a region settled, at once for a region
// that came filled.
export function filled(region) {
  return filling.get(region) ?? Promise.resolve();
}

function flush() {
  for (const { region, pull, settle } of waiting.splice(0)) {
    const done = () => {
      filling.delete(region);
      settle();
    };
    // Gone before the page stood: a region that comes back queues again.
    if (!region.isConnected) {
      done();
      continue;
    }
    Promise.resolve()
      .then(pull)
      .catch(() => {})
      .finally(() => {
        region.removeAttribute("deferred");
        done();
      });
  }
}
