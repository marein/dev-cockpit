// The one painter of the button at the end of a message box, the owner's and a
// guest's. Every call brings the whole state, so a face that ends gives back
// the one that is true then.
export function paintSendFace(button, { quote = false, off = false, hold = false, grown = false, locked = false, busy = false, mic = false, sends = true, title = "" }) {
  const release = sends ? "send" : "insert";
  let icon = busy ? "ti-send dc-icon-spinner" : "ti-send";
  let label = "Send message";
  if (quote) {
    icon = "ti-quote";
    label = title = "Quote";
  } else if (hold) {
    icon = "ti-microphone";
    label = `Recording, release to ${release}`;
  } else if (locked) {
    if (!sends) icon = "ti-check";
    label = `${sends ? "Send" : "Insert"} the recording`;
  } else if (mic) {
    icon = "ti-microphone";
    label = "Hold to record";
    title = `Hold to record and release to ${release}. Slide left to cancel, slide up to keep recording without holding. A click keeps recording too, and Alt Alt does from anywhere`;
  }
  button.querySelector("i").className = `ti ${icon}`;
  button.setAttribute("aria-label", label);
  if (title) button.title = title;
  else button.removeAttribute("title");
  if (hold || mic && !quote) button.setAttribute("aria-pressed", String(hold));
  else button.removeAttribute("aria-pressed");
  button.classList.toggle("btn-danger", hold);
  button.classList.toggle("btn-primary", !hold);
  button.style.transform = grown ? "scale(1.5)" : "";
  button.disabled = off && !quote;
}
