// The least width of a side while the divider is dragged or the box narrows,
// enough for the gutters and a few characters of code.
const MIN_SIDE_PX = 120;

// shareDivider shares the width of box between the two sides of divider. A mouse
// or a finger drags it, a double click makes the sides equal. The share is the
// left side's part of the room both have, so it fits every width of box. The
// caller keeps it and gets every move through onShare, because the end of a drag
// may never arrive: Chrome drops the pointer capture when the tab goes to the
// background. The pointer down stops here, so no swipe of the surface starts under
// it. place gets the share to show and the room in pixels and sizes the two sides.
// The returned function takes another share.
export function shareDivider(box, divider, { share: initial, place, onShare, signal }) {
  const valid = (value) => (value > 0 && value < 1 ? value : 0.5);
  let share = valid(initial);
  let dragging = false;
  divider.setAttribute("role", "separator");
  divider.setAttribute("aria-orientation", "vertical");
  divider.title = "Drag to resize, double click for equal widths";
  const apply = (want) => {
    const room = box.clientWidth - divider.offsetWidth;
    const min = room > 0 ? Math.min(MIN_SIDE_PX, room / 2) / room : 0;
    const used = Math.min(Math.max(want, min), 1 - min);
    divider.setAttribute("aria-valuenow", String(Math.round(used * 100)));
    place(used, room);
    return used;
  };
  const endDrag = () => {
    dragging = false;
    divider.classList.remove("active");
  };
  apply(share);
  divider.addEventListener("mousedown", (e) => e.preventDefault(), { signal });
  divider.addEventListener("pointerdown", (e) => {
    e.stopPropagation();
    if (e.pointerType === "mouse" && e.button !== 0) return;
    dragging = true;
    divider.classList.add("active");
    try {
      divider.setPointerCapture(e.pointerId);
    } catch (error) {
      void error;
    }
  }, { signal });
  divider.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    if (e.buttons === 0) {
      endDrag();
      return;
    }
    const rect = box.getBoundingClientRect();
    const room = rect.width - divider.offsetWidth;
    if (room <= 0) return;
    share = apply((e.clientX - rect.left - divider.offsetWidth / 2) / room);
    onShare(share);
  }, { signal });
  divider.addEventListener("pointerup", endDrag, { signal });
  divider.addEventListener("pointercancel", endDrag, { signal });
  divider.addEventListener("lostpointercapture", endDrag, { signal });
  divider.addEventListener("dblclick", () => {
    share = apply(0.5);
    onShare(share);
  }, { signal });
  const watch = new ResizeObserver(() => apply(share));
  watch.observe(box);
  signal.addEventListener("abort", () => watch.disconnect());
  return (value) => {
    share = valid(value);
    apply(share);
  };
}
