import { confirmView, formView, promptView } from "@dc/prompt-view";

// SweetAlert2 wrappers. Falls back to native confirm/prompt when SweetAlert
// is unavailable, so flows still work. Theming happens in dialog.css through
// the --swal2-* custom properties, so open popups follow live theme flips.
export function available() {
  return Boolean(window.Swal);
}

export function isVisible() {
  return Boolean(window.Swal && window.Swal.isVisible());
}

function nativeMessage({ title, text } = {}) {
  return [title, text].filter(Boolean).join("\n\n");
}

// popupHost is where a popup has to open: inside the modal or the sheet that
// stands, if one does. Bootstrap holds the focus inside an open modal and an
// open sheet, so a popup that hangs elsewhere in the document loses the focus
// again the moment it takes it, its field cannot be typed into (the git
// passphrase question above all) and its buttons take no key. Inside it the
// focus trap is satisfied: the popup keeps the focus while it stands and the
// modal or sheet has it back when it closes. The topmost one wins, and a
// caller that names its own target keeps it.
export function popupHost() {
  const hosts = document.querySelectorAll(".modal.show, .offcanvas.show, .offcanvas-xl.show");
  return hosts.length ? hosts[hosts.length - 1] : undefined;
}

// A popup leaves its modal or sheet before that hides. SweetAlert removes a
// closed popup only when its close animation ends, and a hidden modal stops
// that animation, so an answered popup would stay in the hidden modal, still
// counted as open, and stand again the next time the modal shows. Out where it
// stands without a modal, it closes to the end whatever hides the modal, and
// one still unanswered goes with the modal it asked about.
for (const type of ["hide.bs.modal", "hide.bs.offcanvas"]) {
  document.addEventListener(type, (event) => {
    const container = window.Swal?.getContainer();
    if (event.defaultPrevented || !container || !event.target.contains(container)) return;
    document.body.append(container);
    window.Swal.close();
  });
}

export const CLOSED_EVENT = "dc:dialog-closed";
export const DEFER_CONFIRM_MS = 500;

// SweetAlert gives the focus back with a scroll to it, which threw a list back to
// its top when the focus stood on a tab above it. fire gives it back without one,
// to what had it before the first popup of a chain.
let focusBefore = null;

function announcingClose(options) {
  const own = options.didClose;
  return {
    ...options,
    returnFocus: false,
    didClose() {
      if (isVisible()) return;
      const back = focusBefore;
      focusBefore = null;
      back?.focus({ preventScroll: true });
      if (typeof own === "function") own.call(this);
      document.dispatchEvent(new CustomEvent(CLOSED_EVENT));
    },
  };
}

// SweetAlert reads a title as HTML, so a name in it would lose text or run as
// markup. A title is text, markup goes in html.
function plainTitle({ title, ...options }) {
  return { ...options, titleText: title };
}

function labelPopup(options) {
  return {
    ...options,
    didRender(popup) {
      options.didRender?.call(this, popup);
      const heading = popup.querySelector(".dc-ask-title");
      const title = popup.querySelector(".swal2-title");
      if (heading && (!title || !title.textContent.trim())) {
        if (!heading.id) heading.id = "dc-ask-title";
        popup.setAttribute("aria-labelledby", heading.id);
      }
    },
  };
}

function deferringConfirm(options, delay) {
  let timer = null;
  function cancelTimer() {
    clearTimeout(timer);
    timer = null;
  }
  return {
    ...options,
    focusConfirm: false,
    inputAutoFocus: false,
    didRender(popup) {
      options.didRender?.call(this, popup);
      const button = popup.querySelector(".swal2-confirm");
      if (!button) return;
      button.disabled = true;
      cancelTimer();
      timer = setTimeout(() => {
        timer = null;
        if (!popup.isConnected) return;
        button.disabled = false;
        if (document.activeElement === popup) {
          button.focus({ preventScroll: true });
        }
      }, delay);
    },
    willClose(popup) {
      cancelTimer();
      options.willClose?.call(this, popup);
    },
    didClose() {
      cancelTimer();
      options.didClose?.call(this);
    },
    didDestroy() {
      cancelTimer();
      options.didDestroy?.call(this);
    },
  };
}

export function fire({ native, deferConfirm, ...options } = {}) {
  if (!window.Swal) {
    const message = nativeMessage(native || options);
    if (options.showCancelButton) {
      return Promise.resolve({ isConfirmed: window.confirm(message) });
    }
    if (message) window.alert(message);
    return Promise.resolve({ isConfirmed: true });
  }
  const delay = Number(deferConfirm) > 0 ? Number(deferConfirm) : 0;
  let settings = labelPopup(announcingClose(plainTitle(options)));
  if (delay > 0) settings = deferringConfirm(settings, delay);
  const host = options.target || popupHost();
  if (host) {
    settings.target = host;
    if (settings.heightAuto === undefined) settings.heightAuto = false;
  }
  focusBefore ||= document.activeElement;
  const promise = window.Swal.fire(settings);
  // SweetAlert otherwise gives Enter to the first link or Cancel.
  if (delay > 0 && !options.focusCancel && !options.focusDeny) {
    window.Swal.getPopup()?.focus({ preventScroll: true });
  }
  return promise;
}

export async function confirm({
  title,
  text,
  warning,
  details,
  kind,
  confirmText,
  cancelText,
  target,
  heightAuto,
} = {}) {
  if (!window.Swal) {
    return window.confirm(title || text || "Are you sure?");
  }
  const view = confirmView({ title, text, warning, details, kind, confirmText, cancelText });
  const result = await fire({ ...view, target, heightAuto });
  return result.isConfirmed;
}

export function confirmForm(form, options = {}) {
  const ask = form.dataset;
  return confirm({
    title: ask.confirm,
    text: ask.confirmText,
    warning: ask.confirmWarning,
    kind: ask.confirmKind,
    confirmText: ask.confirmButton || "Confirm",
    ...options,
  });
}

export function notice({ title, text, details, kind = "info", confirmText = "OK", timer } = {}) {
  return fire({
    ...confirmView({ title, text, details, kind, confirmText }),
    showCancelButton: false,
    ...(timer && { timer, showConfirmButton: false }),
  });
}

// The loader starts in didRender: didOpen waits a task, and an answer that came
// quicker would already stand in the popup and get the loader instead.
export function loading({ title, text, icon } = {}) {
  if (!window.Swal) return Promise.resolve({ isConfirmed: false });
  return fire({
    ...formView({ title, text, icon, confirmText: "" }),
    showCancelButton: false,
    allowOutsideClick: false,
    allowEscapeKey: false,
    didRender: () => window.Swal.showLoading(),
  });
}

export async function promptText({
  title,
  text,
  details,
  icon,
  tone,
  placeholder,
  value,
  confirmText = "Create",
  validatorMessage = "Please enter a value.",
  allowEmpty = false,
} = {}) {
  if (!window.Swal) {
    const answer = window.prompt(title || "", value || "");
    if (answer === null) return null;
    const trimmed = answer.trim();
    return trimmed || allowEmpty ? trimmed : null;
  }
  const required = allowEmpty ? "" : validatorMessage;
  const result = await fire(promptView({ title, text, details, icon, tone, placeholder, value, required, confirmText }));
  if (!result.isConfirmed) return null;
  const trimmed = (result.value || "").trim();
  return trimmed || allowEmpty ? trimmed : null;
}
