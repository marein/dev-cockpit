import { postForm } from "@dc/http";
import { closeMenu } from "@dc/contextmenu";
import { notifySuccess, refusal } from "@dc/toast";

// One dialog for the forms that make something and for the tags, so starting
// a coder or adding a trigger never leaves the page you are on. It
// fetches the very page a link points at, with modal=1, and the server answers
// the same form alone; the marker rides the form's action back out through the
// POST, so the path a form posts to is still the path that rendered it. The
// pages stay pages: a deep link, a login with a return and a browser without
// JS all still get them, and so does this dialog whenever anything about the
// fetch is not what it expects.
//
// A Bootstrap modal, deliberately not SweetAlert, like the editor's line
// comment dialog: this is server rendered markup with selects, custom elements
// and a POST target of its own, and the app's pe.js glue already closes open
// modals and drops their backdrop on every boosted navigation.
const PATHS = ["/coders/new", "/shells/new", "/projects/new", "/assistants/new", "/terminals/new", "/settings/plugins/new"];
// The bare address is something else, form names one of its forms.
const FORM_PATHS = ["/assistants/triggers", "/triggers"];
const PATTERNS = [/^\/projects\/[^/]+\/(tags|forge|forge\/change)$/, /^\/settings\/(sharing|forges)\/[^/]+$/, /^\/settings\/forges\/[^/]+\/token$/];

// A touch keyboard must not jump up over the dialog the moment it opens, so
// only a fine pointer gets the field focused, the same rule the editor's
// filters and palettes use.
const POINTER = window.matchMedia("(hover: hover) and (pointer: fine)");

// opensAsModal reports whether a URL is one of the create forms, which is what
// every JS driven way to one asks before it navigates.
export function opensAsModal(url) {
  if (!url) return false;
  let target;
  try {
    target = new URL(url, window.location.href);
  } catch {
    return false;
  }
  return target.origin === window.location.origin
    && (PATHS.includes(target.pathname) || (FORM_PATHS.includes(target.pathname) && target.searchParams.has("form")) || PATTERNS.some((pattern) => pattern.test(target.pathname)));
}

// openFormModal opens the create dialog for a URL and reports whether it took
// it. False means this URL is not a create form, or there is no dialog on this
// page, and the caller navigates the way it always did.
export function openFormModal(url, trigger = null) {
  if (!opensAsModal(url)) return false;
  const host = document.querySelector("dc-form-modal");
  if (!host || !host.openForm) return false;
  host.openForm(url, trigger);
  return true;
}

function withMarker(url) {
  const target = new URL(url, window.location.href);
  target.searchParams.set("modal", "1");
  return target.pathname + target.search;
}

// A dialog over an open menu reads as two surfaces at once, and the menu would
// sit under the backdrop anyway.
function closeMenus() {
  closeMenu();
  if (!window.bootstrap) return;
  for (const menu of document.querySelectorAll(".dropdown-menu.show")) {
    const toggle = menu.parentElement?.querySelector('[data-bs-toggle="dropdown"]');
    if (toggle) window.bootstrap.Dropdown.getOrCreateInstance(toggle).hide();
  }
}

// A page between the cockpit and the browser, a proxy's error above all, is
// HTML too, and must not take the place of the form.
async function refusedView(response) {
  if (!(response.headers.get("Content-Type") || "").startsWith("text/html")) return "";
  const html = await response.text();
  const probe = document.createElement("template");
  probe.innerHTML = html;
  return probe.content.querySelector("form, [data-form-view]") ? html : "";
}

function navigate(url) {
  if (window.app?.navigate) Promise.resolve(window.app.navigate(url)).catch(() => {});
  else window.location.href = url;
}

class FormModal extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const signal = this.ac.signal;
    this.modal = this.querySelector("[data-form-modal]");
    this.content = this.querySelector("[data-form-modal-content]");
    this.titleEl = this.querySelector("[data-form-modal-title]");
    this.subEl = this.querySelector("[data-form-modal-sub]");
    if (!this.modal || !this.content) return;
    // Capture, because pe.js boosts the same click on the way up and cancelling
    // its pe:click would hand the link back to the browser as a full load.
    document.addEventListener("click", (e) => this.intercept(e), { capture: true, signal });
    // The form's submit is stopped here, so pe.js never swaps the page under an
    // open dialog; what the server answers decides whether it stays.
    this.modal.addEventListener("submit", (e) => void this.send(e), { signal });
    this.modal.addEventListener("hidden.bs.modal", () => this.clear(), { signal });
    // A navigation that closes the dialog goes where it goes, a view's own
    // way out (data-form-leave) must not overtake it.
    for (const type of ["pe:navigate", "pe:form"]) {
      window.addEventListener(type, () => {
        if (this.modal.classList.contains("show")) this.leaving = true;
      }, { signal });
    }
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  intercept(e) {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const link = e.target instanceof Element ? e.target.closest("a[href]") : null;
    if (!link || link.hasAttribute("target") || link.hasAttribute("download") || link.closest("[data-no-pe]")) return;
    if (!opensAsModal(link.href)) return;
    e.preventDefault();
    e.stopPropagation();
    this.openForm(link.href, link);
  }

  // openForm fetches a create form and shows it. Called again while the dialog
  // stands (the project form's choice select reshapes the form and asks the
  // server for the new shape) it swaps the form in place and the dialog keeps
  // the trigger it was opened from. A form that changes its own content while
  // it stands keeps one height (data-form-fixed), so the dialog never jumps.
  async openForm(url, trigger = null) {
    if (!window.bootstrap || this.loading) return;
    this.loading = true;
    const standing = this.modal.classList.contains("show");
    if (trigger || !standing) this.trigger = trigger;
    closeMenus();
    const done = window.app?.showProgress ? window.app.showProgress() : null;
    let html = "";
    try {
      const response = await fetch(withMarker(url), { headers: { Accept: "text/html" }, cache: "no-store" });
      // Anything but the form itself, a login with a return above all, is the
      // page's answer and not the dialog's, so the browser follows it.
      if (response.redirected || !response.ok) {
        this.leave(response.url || url);
        return;
      }
      html = await response.text();
    } catch {
      navigate(url);
      return;
    } finally {
      this.loading = false;
      done?.();
    }
    const form = await this.place(html);
    if (!form) {
      this.leave(url);
      return;
    }
    if (standing) {
      this.focusFirst(form);
      return;
    }
    this.modal.addEventListener("shown.bs.modal", () => this.focusFirst(form), { once: true });
    window.bootstrap.Modal.getOrCreateInstance(this.modal).show();
  }

  // place shows a view the server rendered, a form or what a form led to
  // (data-form-view), under the title and the sub line it names, and answers
  // it, or nothing when the answer holds neither. A view that follows
  // something already made names the page that shows it (data-form-leave),
  // closing the dialog over it leads there, since the page behind still
  // shows what stood before.
  async place(html) {
    this.reset();
    this.content.insertAdjacentHTML("beforeend", html);
    const view = this.content.querySelector("form, [data-form-view]");
    this.after = view?.dataset.formLeave || "";
    if (!view) return null;
    if (this.titleEl) this.titleEl.textContent = view.dataset.formTitle || "";
    const sub = view.querySelector("template[data-form-sub]");
    if (this.subEl) {
      this.subEl.replaceChildren(...(sub ? [sub.content.cloneNode(true)] : []));
      this.subEl.hidden = !sub;
    }
    const dialog = this.modal.querySelector(".modal-dialog");
    dialog?.classList.toggle("modal-dialog-scrollable", "formScrollable" in view.dataset);
    dialog?.classList.toggle("dc-form-modal-fixed", "formFixed" in view.dataset);
    await window.app?.loadElements?.(this.modal);
    return view;
  }

  // The field the form asks for takes the focus, and nothing scrolls doing
  // it. A form that names one (autofocus) means it: on the trigger form every
  // other field stands on a value already and the task is what is typed.
  focusFirst(form) {
    if (!POINTER.matches || !form) return;
    (form.querySelector("[autofocus]:not([disabled])")
      || form.querySelector("input:not([type=hidden]):not([disabled]), select:not([disabled]), textarea:not([disabled])"))
      ?.focus({ preventScroll: true });
  }

  // While a create runs the form gives way to a spinner and one line saying
  // what runs (data-form-wait). The form is hidden, not thrown away: a refusal
  // brings it back with everything that was typed. A view with several forms
  // is hidden as a whole.
  wait(form) {
    const standing = form.closest("[data-form-view]") || form;
    const view = document.createElement("div");
    view.className = "modal-body text-center py-5";
    view.dataset.formModalWait = "";
    const spinner = document.createElement("div");
    spinner.className = "spinner-border text-primary";
    spinner.setAttribute("role", "status");
    const line = document.createElement("div");
    line.className = "mt-3 text-secondary";
    line.textContent = form.dataset.formWait || "Working…";
    view.append(spinner, line);
    standing.hidden = true;
    this.content.append(view);
    // The hidden form takes the focus with it, and Bootstrap listens for Escape
    // on the dialog itself.
    this.modal.focus({ preventScroll: true });
    return () => {
      view.remove();
      standing.hidden = false;
    };
  }

  async send(e) {
    const form = e.target;
    if (!(form instanceof HTMLFormElement) || !this.content.contains(form)) return;
    e.preventDefault();
    e.stopPropagation();
    if (this.busy) return;
    this.busy = true;
    const focused = document.activeElement;
    this.showError("");
    const restore = this.wait(form);
    try {
      const response = await postForm(form.action, new FormData(form));
      if (response.redirected) {
        this.leave(response.url);
        return;
      }
      if (!response.ok) {
        // A refusal keeps the dialog standing over what was typed, unless the
        // post changed what the view shows, then the server answers it again.
        const view = await refusedView(response);
        if (view) {
          this.focusFirst(await this.place(view));
          return;
        }
        restore();
        const { text, field } = await refusal(response, "The form could not be sent.");
        if (!this.showFieldError(form, field, text)) this.showError(text);
        return;
      }
      // A form that leads to a next view in the dialog answers it as HTML.
      if ((response.headers.get("Content-Type") || "").startsWith("text/html")) {
        this.focusFirst(await this.place(await response.text()));
        return;
      }
      const data = await response.json().catch(() => null);
      // A form whose result is on the page it stands on has nowhere to go: the
      // dialog closes and says what happened, and the lists behind it update
      // themselves on the event the action published.
      if (data?.message) {
        window.bootstrap?.Modal.getInstance(this.modal)?.hide();
        notifySuccess(data.message);
        return;
      }
      this.leave(data?.location || response.url);
    } catch (error) {
      restore();
      this.showError(error.message || "The form could not be sent.");
    } finally {
      this.busy = false;
      if (!this.leaving && !this.modal.contains(document.activeElement)) {
        const back = this.modal.contains(focused) && focused.isConnected && !focused.hidden ? focused : this.modal;
        back.focus({ preventScroll: true });
      }
    }
  }

  // A form that holds a place for the refusal of a field (data-field-error)
  // gets it there, in view.
  showFieldError(form, name, text) {
    const box = name && form.querySelector(`[data-field-error="${CSS.escape(name)}"]`);
    const field = box && [...form.elements].find((el) => el.name === name && !el.disabled);
    if (!field) return false;
    box.textContent = text;
    field.classList.add("is-invalid");
    field.setAttribute("aria-invalid", "true");
    if (POINTER.matches) field.focus({ preventScroll: true });
    box.scrollIntoView({ block: "center" });
    return true;
  }

  showError(text) {
    let box = this.content.querySelector("[data-form-modal-error]");
    if (!text) {
      box?.remove();
      return;
    }
    if (!box) {
      box = document.createElement("div");
      box.className = "alert alert-danger";
      box.setAttribute("role", "alert");
      box.dataset.formModalError = "";
      (this.content.querySelector(".modal-body") || this.content).prepend(box);
    }
    box.textContent = text;
    box.scrollIntoView({ block: "nearest" });
  }

  // leave closes the dialog and follows the create where the form page would
  // have gone. The focus does not travel back to the trigger here, the page it
  // sat on is being replaced. The focus leaves the dialog at once, otherwise a
  // page that arrives during the fade takes it for somebody typing there.
  leave(url) {
    this.leaving = true;
    if (this.modal.contains(document.activeElement)) document.activeElement.blur();
    window.bootstrap?.Modal.getInstance(this.modal)?.hide();
    navigate(url);
  }

  // The head stays, everything the server sent goes: a form may arrive wrapped
  // in an element of its own (the project form does, its custom element is the
  // wrapper), so this cannot pick the form out by name.
  reset() {
    for (const node of [...this.content.children]) {
      if (!node.classList.contains("modal-header")) node.remove();
    }
    this.showError("");
  }

  clear() {
    this.reset();
    const trigger = this.trigger;
    const after = this.leaving ? "" : this.after;
    this.trigger = null;
    this.after = "";
    if (after) navigate(after);
    else if (!this.leaving && trigger?.isConnected) trigger.focus({ preventScroll: true });
    this.leaving = false;
  }
}

customElements.define("dc-form-modal", FormModal);
