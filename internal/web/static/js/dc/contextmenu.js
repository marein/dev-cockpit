import { el } from "@dc/dom";

export const LONG_PRESS = 500;

let current = null;
let closedAt = 0;
let touchOpenAt = 0;
let keyboardInput = false;

document.addEventListener("keydown", () => { keyboardInput = true; }, { capture: true, passive: true });
document.addEventListener("pointerdown", () => { keyboardInput = false; }, { capture: true, passive: true });

export function openedByKeyboard() {
  return keyboardInput;
}

export function menuJustClosed() {
  return Date.now() - closedAt < 350;
}

// noteTouchOpen marks the menu about to open as opened by a resting finger, so
// it survives that finger's wobble (see the touchmove listener in openMenu).
export function noteTouchOpen() {
  touchOpenAt = Date.now();
}

export function closeMenu() {
  if (!current) return;
  const menu = current;
  current = null;
  closedAt = Date.now();
  menu.ac.abort();
  menu.node.remove();
  if (menu.prevFocus?.isConnected) menu.prevFocus.focus({ preventScroll: true });
}

// labelNodes renders an item's label. A plain string is the usual case; a
// {head, tail} label is one that must not lose its end when it does not fit,
// an address being the example: what tells two of them apart is the tail. The
// head shrinks and ellipsizes, the tail never does, so the ellipsis lands in
// the middle without anything measuring text. Menus that render items
// themselves (the editor's docker sheet) do the same two spans.
export function labelNodes(label) {
  const head = label && typeof label === "object" ? label.head : label;
  const nodes = [el("span", { class: "dc-menu-label-head" }, head ?? "")];
  if (label && typeof label === "object" && label.tail) {
    nodes.push(el("span", { class: "dc-menu-label-tail" }, label.tail));
  }
  return nodes;
}

// What the arrow keys walk in a menu. The editor's sheets pass a selector of
// their own, the movement below is the same one.
const MENU_ROW = ".dropdown-item";
const MENU_CHIP = ".dc-menu-chip";
const MENU_SPLIT = ".dc-menu-split";

// rowsOf answers a container's rows in document order, the disabled ones and
// the hidden ones left out, and stepRowFocus is one step down or up over them: both ends wrap.
export function rowsOf(container, selector = MENU_ROW) {
  return Array.from(container.querySelectorAll(selector)).filter((row) => !row.disabled && !row.closest("[hidden]"));
}

// focusRow is the one way a row is reached with the keyboard: the browser is
// told not to scroll anything (it would move the page under a menu that is
// scrolled inside itself), and the container is then scrolled by exactly the
// amount that brings the row back inside it. A container that does not scroll
// stays where it is, because there is nothing to move.
export function focusRow(container, row) {
  row.focus({ preventScroll: true });
  return revealRow(container, row);
}

// revealRow is the scrolling half of focusRow on its own, for a list whose
// keyboard focus stays in a field while a marked row moves: the container is
// scrolled by exactly what brings the row inside it, and not at all when it
// already is.
export function revealRow(container, row) {
  const box = container.getBoundingClientRect();
  const rect = row.getBoundingClientRect();
  if (rect.top < box.top) container.scrollTop -= box.top - rect.top;
  else if (rect.bottom > box.bottom) container.scrollTop += rect.bottom - box.bottom;
  return row;
}

export function stepRowFocus(container, step, selector = MENU_ROW) {
  const rows = rowsOf(container, selector);
  if (!rows.length) return null;
  const index = rows.indexOf(document.activeElement);
  const next = index === -1
    ? (step > 0 ? rows[0] : rows[rows.length - 1])
    : rows[(index + step + rows.length) % rows.length];
  return focusRow(container, next);
}

export function followPointer(container, { selector = MENU_ROW, signal, enter, leave }) {
  container.addEventListener("pointermove", (event) => {
    if (event.pointerType === "touch" || !(event.target instanceof Element)) return;
    const row = event.target.closest(selector);
    if (row && !row.disabled) enter(row);
  }, { signal });
  container.addEventListener("pointerleave", (event) => {
    if (event.pointerType !== "touch") leave();
  }, { signal });
}

export function focusFollowsPointer(container, home, { selector = MENU_ROW, signal } = {}) {
  followPointer(container, {
    selector,
    signal,
    enter: (row) => {
      if (row !== document.activeElement) row.focus({ preventScroll: true });
    },
    leave: () => {
      if (rowsOf(container, selector).includes(document.activeElement)) home.focus({ preventScroll: true });
    },
  });
}

export function openMenu({ x, y, items, signal }) {
  closeMenu();
  const openedAt = Date.now();
  const fromTouch = openedAt - touchOpenAt < 100;
  const node = el("div", {
    class: "dropdown-menu dc-context-menu show",
    role: "menu",
    tabindex: "-1",
  });
  for (const item of items) {
    if (!item) continue;
    if (item.divider) {
      if (node.lastElementChild && !node.lastElementChild.classList.contains("dropdown-divider")) {
        node.appendChild(el("div", { class: "dropdown-divider", role: "separator" }));
      }
      continue;
    }
    const row = el(
      item.href ? "a" : "button",
      {
        type: item.href ? null : "button",
        href: item.href || null,
        target: item.target || null,
        rel: item.target === "_blank" ? "noopener" : null,
        class: "dropdown-item" + (item.danger ? " text-danger" : "") + (item.warn ? " text-orange" : "") + (item.purple ? " text-purple" : ""),
        role: "menuitem",
        title: item.title || null,
      },
      item.icon ? el("i", { class: `ti ${item.icon}${item.iconClass ? ` ${item.iconClass}` : ""} me-2`, "aria-hidden": "true" }) : null,
      el("span", { class: "d-flex min-w-0" }, ...labelNodes(item.label)),
      item.hint ? el("span", { class: "dc-menu-hint ms-auto ps-3 small text-secondary text-nowrap" }, item.hint) : null,
    );
    if (item.disabled) row.disabled = true;
    row.addEventListener("click", (event) => {
      if (item.href && (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)) {
        closeMenu();
        return;
      }
      if (!item.href || item.action) {
        event.preventDefault();
        event.stopPropagation();
      }
      if (!item.keep) closeMenu();
      item.action?.(row);
    });
    const chip = item.chip && !item.disabled ? menuChip(item.chip) : null;
    node.appendChild(chip ? el("div", { class: "dc-menu-split d-flex align-items-center", role: "none" }, row, chip) : row);
  }
  if (node.lastElementChild?.classList.contains("dropdown-divider")) node.lastElementChild.remove();
  if (!node.childElementCount) return null;
  const ac = new AbortController();
  current = { node, ac, prevFocus: document.activeElement };
  document.body.appendChild(node);
  place(node, x, y);
  node.focus({ preventScroll: true });
  if (openedByKeyboard()) stepRowFocus(node, 1);
  const capture = { signal: ac.signal, capture: true };
  // The finger that opened the menu is still down and now rests over the menu,
  // so its lift would activate whatever landed under it. That one lift is
  // swallowed, together with the click a lift can synthesize; every later tap
  // works as usual.
  if (fromTouch) {
    let liftPending = true; // the finger that opened the menu is still down
    let swallowClickUntil = 0;
    document.addEventListener("touchend", (event) => {
      if (!liftPending) return;
      liftPending = false;
      swallowClickUntil = Date.now() + 500;
      event.preventDefault();
      event.stopPropagation();
    }, { signal: ac.signal, capture: true, passive: false });
    document.addEventListener("click", (event) => {
      if (Date.now() > swallowClickUntil) return;
      swallowClickUntil = 0;
      event.preventDefault();
      event.stopPropagation();
    }, capture);
  }
  document.addEventListener("pointerdown", (event) => {
    if (!node.contains(event.target)) closeMenu();
  }, capture);
  window.addEventListener("keydown", (event) => onKeydown(event, node), capture);
  focusFollowsPointer(node, node, { selector: `${MENU_ROW}, ${MENU_CHIP}`, signal: ac.signal });
  document.addEventListener("wheel", (event) => {
    if (!node.contains(event.target)) closeMenu();
  }, { signal: ac.signal, capture: true, passive: true });
  // Touch events keep targeting the touchstart element for the whole gesture, so
  // the finger still resting on the row after a long-press open reports its
  // wobble as touchmove outside the menu. Only a menu opened by that very finger
  // needs the grace; every other open closes on the first touchmove as before.
  document.addEventListener("touchmove", (event) => {
    if (fromTouch && Date.now() - openedAt < 700) return;
    if (!node.contains(event.target)) closeMenu();
  }, { signal: ac.signal, capture: true, passive: true });
  window.addEventListener("resize", closeMenu, { signal: ac.signal });
  window.addEventListener("blur", closeMenu, { signal: ac.signal });
  document.addEventListener("dc:navigated", closeMenu, { signal: ac.signal });
  signal?.addEventListener("abort", closeMenu, { signal: ac.signal });
  return node;
}

// wireRowMenus gives a container's rows a context menu on right click and on
// touch long press. `openFor(row, x, y)` opens the menu and returns truthy when
// it handled the row.
//
// Three paths, because no single one covers every device:
//   - `contextmenu`, for the mouse and for browsers that raise it on a long
//     press. iOS Safari's carries no coordinates, so a row's rect is the anchor
//     whenever clientX/clientY are 0; anchored at 0,0 the menu would sit in the
//     screen corner and read as "not opening".
//   - touch events, wherever they exist. They are the only reliable path over a
//     row holding a link: iOS hands a long press on a link to its own gesture
//     recognizer, which fires `pointercancel` (killing a pointer-based timer)
//     and, with the callout suppressed, raises no `contextmenu` either. Touch
//     events survive that, and `preventDefault` on `touchend` is what stops the
//     lift from following the link.
//   - pointer events, as the timer path on non-touch pointers.
// The click after an opened menu is swallowed so the row does not also activate.
export function wireRowMenus(container, rowSelector, openFor, { signal } = {}) {
  let press = null;
  let suppressClick = false;
  let pressMenuAt = 0;
  let openedByTouch = false;
  const cancelAny = () => {
    if (!press) return;
    clearTimeout(press.timer);
    press = null;
  };
  // A press is cancelled only by the event family that armed it. That is the
  // whole point over a link: iOS fires pointercancel when its own gesture
  // recognizer claims the long press, and that must not kill the touch timer.
  const cancelPress = (fromTouch) => {
    if (press && press.fromTouch === fromTouch) cancelAny();
  };
  // startPress arms the long-press timer for one gesture. Both event families
  // fire for one finger and pointerdown comes BEFORE touchstart, so the pointer
  // arms first and the touchstart that follows claims the press for the touch
  // family; without that claim the press stays pointer-owned and iOS's
  // pointercancel kills it. The timer therefore reads the owning family at fire
  // time, not the value it was armed with. A touch-owned open goes through
  // noteTouchOpen so the menu tolerates the resting finger's wobble.
  const startPress = (row, x, y, fromTouch) => {
    if (press) {
      if (fromTouch) press.fromTouch = true;
      return;
    }
    const armed = {
      x,
      y,
      fromTouch,
      timer: setTimeout(() => {
        press = null;
        if (armed.fromTouch) noteTouchOpen();
        if (openFor(row, x, y)) {
          suppressClick = true;
          pressMenuAt = Date.now();
          openedByTouch = armed.fromTouch;
        }
      }, LONG_PRESS),
    };
    press = armed;
  };
  const movedTooFar = (x, y) => press && Math.hypot(x - press.x, y - press.y) > 10;

  container.addEventListener("contextmenu", (e) => {
    const row = e.target.closest(rowSelector);
    if (press) {
      cancelAny();
      suppressClick = true;
    }
    if (Date.now() - pressMenuAt < 600) {
      e.preventDefault();
      return;
    }
    let handled;
    if (e.clientX || e.clientY) {
      handled = openFor(row, e.clientX, e.clientY);
    } else if (row) {
      const rect = row.getBoundingClientRect();
      handled = openFor(row, rect.left, rect.bottom + 4);
    }
    if (handled) e.preventDefault();
  }, { signal });

  container.addEventListener("touchstart", (e) => {
    suppressClick = false;
    openedByTouch = false;
    if (e.touches.length !== 1) {
      cancelAny();
      return;
    }
    const touch = e.touches[0];
    startPress(e.target.closest(rowSelector), touch.clientX, touch.clientY, true);
  }, { signal, passive: true });
  container.addEventListener("touchmove", (e) => {
    const touch = e.touches[0];
    if (touch && movedTooFar(touch.clientX, touch.clientY)) cancelPress(true);
  }, { signal, passive: true });
  // Not passive: preventDefault here is what keeps the lift from following the
  // row's link and from synthesizing the click underneath the open menu.
  container.addEventListener("touchend", (e) => {
    cancelPress(true);
    if (!openedByTouch) return;
    openedByTouch = false;
    e.preventDefault();
  }, { signal, passive: false });
  // touchcancel deliberately does NOT cancel the press. iOS ends the touch
  // stream when one of its own recognizers claims the hold (the link drag lift
  // among them), which is precisely the moment the user is long-pressing; a
  // real scroll delivers touchmove past the threshold first. If the stream was
  // cancelled the lift never fires touchend, so the suppressed click below
  // keeps the row's link from being followed.
  // Rows holding links also need the native drag killed at the source: iOS
  // ignores draggable="false" on links, preventing dragstart is the way.
  container.addEventListener("dragstart", (e) => {
    const row = e.target.closest?.(rowSelector);
    // A row that carries draggable itself (the editor tree) wants the native
    // drag; only the link-bearing rows need it killed.
    if (row && !row.draggable) e.preventDefault();
  }, { signal });

  container.addEventListener("pointerdown", (e) => {
    if (e.pointerType !== "touch") {
      suppressClick = false;
      return;
    }
    startPress(e.target.closest(rowSelector), e.clientX, e.clientY, false);
  }, { signal });
  container.addEventListener("pointermove", (e) => {
    if (press && !press.fromTouch && movedTooFar(e.clientX, e.clientY)) cancelPress(false);
  }, { signal });
  container.addEventListener("pointerup", () => cancelPress(false), { signal });
  container.addEventListener("pointercancel", () => cancelPress(false), { signal });

  container.addEventListener("click", (e) => {
    if (!suppressClick) return;
    suppressClick = false;
    e.preventDefault();
    e.stopPropagation();
  }, { signal, capture: true });
}

function onKeydown(event, node) {
  if (event.key === "Escape") {
    event.preventDefault();
    event.stopPropagation();
    closeMenu();
    return;
  }
  if (event.key === "Tab") {
    closeMenu();
    return;
  }
  if (event.key === " " && document.activeElement instanceof HTMLAnchorElement && node.contains(document.activeElement)) {
    event.preventDefault();
    document.activeElement.click();
    return;
  }
  const split = node.contains(document.activeElement) ? document.activeElement.closest(MENU_SPLIT) : null;
  if (split && (event.key === "ArrowRight" || event.key === "ArrowLeft")) {
    event.preventDefault();
    event.stopPropagation();
    split.querySelector(event.key === "ArrowRight" ? MENU_CHIP : MENU_ROW).focus({ preventScroll: true });
    return;
  }
  const step = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
  if (!step) return;
  event.preventDefault();
  event.stopPropagation();
  if (split) split.querySelector(MENU_ROW).focus({ preventScroll: true });
  stepRowFocus(node, step);
}

// menuChip is a second target on a row, where a hint would stand. The arrow
// keys up and down walk the rows only, so a chip never costs a step there.
function menuChip(chip) {
  const button = el(
    "button",
    {
      type: "button",
      class: "btn btn-sm btn-outline-secondary rounded-pill dc-menu-chip flex-shrink-0 me-2",
      role: "menuitem",
      title: chip.title || null,
      "aria-label": chip.title || null,
    },
    chip.icon ? el("i", { class: `ti ${chip.icon} me-1`, "aria-hidden": "true" }) : null,
    chip.label,
  );
  button.addEventListener("click", (event) => {
    event.preventDefault();
    event.stopPropagation();
    closeMenu();
    chip.action();
  });
  return button;
}

function place(node, x, y) {
  const margin = 6;
  const rect = node.getBoundingClientRect();
  const left = Math.max(margin, Math.min(x, window.innerWidth - rect.width - margin));
  const top = Math.max(margin, Math.min(y, window.innerHeight - rect.height - margin));
  node.style.left = `${left}px`;
  node.style.top = `${top}px`;
}
