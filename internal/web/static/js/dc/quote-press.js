// A press that moves less far is a click, whatever letters it selected.
const MOVED_PX = 6;
const CONTROL = "a, button, input, textarea, select, summary";

const elementOf = (target) => (target instanceof Element ? target : target.parentElement);

// watchCardPress makes the whole card of a quote the target of a click, except its
// controls. head is the control that leads to the source. The answered function
// takes a click and answers the card to jump from, or null.
//
// Text dragged over in the card is selected and does not jump. The second click of
// a fast pair does not count on a card that came under the pointer in between.
export function watchCardPress(host, cards, head, signal) {
  const cardOf = (target) => elementOf(target)?.closest(cards);
  const onControl = (target) => {
    const control = elementOf(target)?.closest(CONTROL);
    return Boolean(control && !control.matches(head));
  };
  let press = null;
  let last = null;

  host.addEventListener("pointerdown", (event) => {
    const { target, clientX, clientY } = event;
    const selection = document.getSelection();
    const onSelected = Boolean(cardOf(target) && !selection.isCollapsed && selection.getRangeAt(0).intersectsNode(target));
    press = { x: clientX, y: clientY, control: onControl(target), onSelected };
    // On selected text the browser would drag that text, not select anew.
    const plain = event.pointerType === "mouse" && !event.button && !event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey;
    if (onSelected && plain && !press.control) selection.removeAllRanges();
  }, { signal, capture: true, passive: true });
  // A link or selected text dragged a little would take the click with it.
  host.addEventListener("dragstart", (event) => {
    if (cardOf(event.target) && !onControl(event.target)) event.preventDefault();
  }, { signal });

  function leads(event, card) {
    if (!event.detail) return true;
    if (press?.control || (event.detail > 1 && card !== last)) return false;
    const selection = document.getSelection();
    const selected = selection.rangeCount && !selection.isCollapsed && card.contains(selection.getRangeAt(0).commonAncestorContainer);
    if (!selected && !press?.onSelected) return true;
    if (press && Math.hypot(event.clientX - press.x, event.clientY - press.y) >= MOVED_PX) return false;
    selection.removeAllRanges();
    return true;
  }

  return (event) => {
    const card = cardOf(event.target);
    if (!card || onControl(event.target)) return null;
    if (!leads(event, card)) {
      event.preventDefault();
      return null;
    }
    last = card;
    return card;
  };
}

// watchPress answers a function that runs a change after the press under way, else at
// once. A change that moves the cards during a press would take its click.
export function watchPress(signal) {
  let held = false;
  const waiting = [];
  window.addEventListener("mousedown", () => { held = true; }, { signal, capture: true });
  window.addEventListener("mouseup", () => {
    held = false;
    window.setTimeout(() => {
      for (const change of waiting.splice(0)) change();
    });
  }, { signal, capture: true });
  return (change) => {
    if (held) waiting.push(change);
    else change();
  };
}
