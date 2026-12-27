// A finger's fling runs on after its last event, and iOS takes a scroll the
// page sets back until it has come to rest.
const REST_MS = 400;

// rising answers for each place the length of the longest rising run that ends
// there.
function rising(places) {
  const ends = [];
  return places.map((place) => {
    let low = 0;
    let high = ends.length;
    while (low < high) {
      const mid = (low + high) >> 1;
      if (ends[mid] < place) low = mid + 1;
      else high = mid;
    }
    ends[low] = place;
    return low + 1;
  });
}

// keptPlaces answers for each place whether it is part of every longest rising
// run. After two neighbors swapped, the order does not tell which one was
// moved, so neither counts as kept.
function keptPlaces(places) {
  const before = rising(places);
  const after = rising(places.map((place) => -place).reverse()).reverse();
  const longest = Math.max(...before);
  const seats = places.map((_, i) => (before[i] + after[i] - 1 === longest ? before[i] : 0));
  const taken = new Map();
  for (const seat of seats) taken.set(seat, (taken.get(seat) || 0) + 1);
  return seats.map((seat) => seat > 0 && taken.get(seat) === 1);
}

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

  // hold notes where the rows stand and answers a function that scrolls one of
  // them back there after the refresh. It takes the first row from the top of
  // the view on that kept its place in the order, else the nearest one above
  // the view that did, else the first one from the top on that is still listed.
  function hold() {
    const top = scroller.getBoundingClientRect().top;
    const stood = rows().map(([key, node]) => [key, node.getBoundingClientRect()]);
    return () => {
      const now = new Map(rows());
      const order = new Map(Array.from(now.keys(), (key, i) => [key, i]));
      const left = stood.filter(([key]) => now.has(key));
      const kept = keptPlaces(left.map(([key]) => order.get(key)));
      const still = left.filter((_, i) => kept[i]);
      const below = ([, box]) => box.bottom > top;
      const held = still.find(below) || still.at(-1) || left.find(below);
      if (held) scroller.scrollTop += now.get(held[0]).getBoundingClientRect().top - held[1].top;
    };
  }

  return { rested, hold };
}
