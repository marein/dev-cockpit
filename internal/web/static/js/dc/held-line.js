// A finger's fling runs on after its last event, and iOS takes a scroll the
// page sets back until it has come to rest.
const REST_MS = 400;

// heldLine keeps what a reader looks at in scroller where it stands on the
// screen while a refresh changes what is around it. rows answers the rows in
// order, each as its key and its element. A row keeps its key over a refresh,
// its element may be another one then.
export function heldLine(scroller, rows, { signal }) {
  let movedAt = -Infinity;
  let touched = false;
  const passive = { signal, passive: true };
  scroller.addEventListener("scroll", () => { movedAt = performance.now(); }, passive);
  scroller.addEventListener("touchstart", () => { touched = true; }, passive);
  // A menu a long press opened stops the lift at the document (@dc/contextmenu),
  // so it never comes down to the scroller.
  for (const type of ["touchend", "touchcancel"]) {
    window.addEventListener(type, (event) => { touched &&= Array.from(event.touches).some((touch) => scroller.contains(touch.target)); }, { ...passive, capture: true });
  }

  // rested answers once no finger lies on the scroller and it moves no more,
  // with whether that took a wait.
  async function rested() {
    for (let waited = false; ; waited = true) {
      const wait = touched ? REST_MS : movedAt + REST_MS - performance.now();
      if (signal.aborted || wait <= 0) return waited;
      await new Promise((resolve) => setTimeout(resolve, wait));
    }
  }

  // hold notes where the rows from the first one on the screen on stand and
  // answers the function that brings the first of them still there back.
  function hold() {
    const top = scroller.getBoundingClientRect().top;
    const stood = rows().map(([key, node]) => [key, node.getBoundingClientRect()]).filter(([, box]) => box.bottom > top);
    return () => {
      const now = new Map(rows());
      const held = stood.find(([key]) => now.has(key));
      if (held) scroller.scrollTop += now.get(held[0]).getBoundingClientRect().top - held[1].top;
    };
  }

  return { rested, hold };
}
