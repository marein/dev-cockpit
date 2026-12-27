import { ensureOk, postJSON } from "@dc/http";
import { RowDrag } from "@dc/rowdrag";
import { notifyError } from "@dc/toast";

const GRIP = ".dc-row-grip";

// listOrder lets the user drag the rows of a list that refreshes itself, the
// server keeps the order. row is the data attribute that holds a row's id. url
// takes all ids, the top row first.
//
// The list asks held and moves before it swaps its rows. held is true while a
// drag runs or an order is being saved. A swap would then take the row from the
// pointer or show the old order. moves counts the drops, so the list knows
// whether it read its rows before the last one. settled runs once held is
// false, with true if an order was not saved.
export function listOrder(host, { row, url, scroller, settled, signal }) {
  let moves = 0;
  let open = 0;
  let refused = false;
  let sent = Promise.resolve();
  const rows = () => Array.from(host.querySelectorAll(`[${row}]`));

  const drag = new RowDrag(host, {
    rowSelector: `[${row}]`,
    gripSelector: GRIP,
    ignoreSelector: ".terminal-tab-menu",
    capture: "drag",
    classes: { list: "dc-rows-dragging", row: "dc-row-dragging" },
    rows,
    scroller,
    onDrop: () => save(rows().map((node) => node.getAttribute(row))),
    onEnd: () => settle(),
  });
  const held = () => drag.busy || open > 0;

  function settle() {
    if (held() || signal.aborted) return;
    const stale = refused;
    refused = false;
    settled(stale);
  }

  // The orders are sent one after the other, so the last drop wins.
  function save(ids) {
    moves += 1;
    open += 1;
    sent = sent
      .then(() => postJSON(url, { ids }))
      .then((response) => ensureOk(response, "Could not save the order."))
      .catch((error) => {
        refused = true;
        notifyError(error.message);
      })
      .then(() => {
        open -= 1;
        settle();
      });
  }

  drag.wire(signal);
  // A row is a link, a tap on its grip must not open it.
  host.addEventListener("click", (event) => {
    if (!event.target.closest(GRIP)) return;
    event.preventDefault();
    event.stopPropagation();
  }, { signal });
  signal.addEventListener("abort", () => drag.cancel());

  return { held, moves: () => moves, cancel: () => drag.cancel() };
}
