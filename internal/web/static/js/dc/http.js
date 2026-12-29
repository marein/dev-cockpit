import { errorText } from "@dc/toast";

// The per-session CSRF token, rendered once into <meta name="csrf-token"> in the
// page head. The server accepts it via the X-CSRF-Token header or the form field;
// JS POSTs go through the header, so callers never thread the token themselves.
let cachedToken;

export function csrfToken() {
  if (cachedToken === undefined) {
    const meta = document.querySelector('meta[name="csrf-token"]');
    cachedToken = meta ? meta.getAttribute("content") || "" : "";
  }
  return cachedToken;
}

// The address every path of the cockpit stands under on this page: empty for
// the owner, the link's own for a guest of a shared project. Read once from
// the head like the token, a page never moves from one to the other.
let cachedBase;

function appBase() {
  if (cachedBase === undefined) {
    cachedBase = document.querySelector('meta[name="dc-base"]')?.getAttribute("content") || "";
  }
  return cachedBase;
}

// onLink tells a guest's page of a shared link from the owner's.
export const onLink = () => appBase() !== "";

export function appPath(path) {
  return appBase() + path;
}

// pagePath is the path of this page below that address, the way a request
// names the page it stands on: the access log writes a query out, and a
// guest's address carries the link's token.
export function pagePath() {
  const base = appBase();
  const path = window.location.pathname;
  return base && (path === base || path.startsWith(base + "/")) ? path.slice(base.length) || "/" : path;
}

export function csrfHeaders(extra = {}) {
  const token = csrfToken();
  if (token) {
    extra["X-CSRF-Token"] = token;
  }
  return extra;
}

// Reject with the server's message (JSON {error} or text body) whenever a
// response is not ok. Always call this before reading res.json(): error
// responses may be plain text (e.g. a 401 "session expired") and would
// otherwise throw a raw SyntaxError.
export async function ensureOk(response, fallback) {
  if (response.ok) {
    return response;
  }
  const error = new Error(await errorText(response, fallback));
  // The status rides along, because "the server said no" and "the request never
  // arrived" are two different answers and a caller that acts on one of them
  // must not act on the other. A rejection without it came from the transport.
  error.status = response.status;
  throw error;
}

// conversationRefused words why an assistant's conversation refused a write. An
// address of a link that opens nothing anymore answers a guest a bare 404.
export function conversationRefused(error, lost) {
  if (onLink() && error?.status === 404) return "This conversation is no longer shared.";
  return error instanceof TypeError ? lost : error?.message || lost;
}

export function postForm(url, fields, { accept = "application/json", signal } = {}) {
  return fetch(url, {
    method: "POST",
    headers: csrfHeaders({ "Content-Type": "application/x-www-form-urlencoded", Accept: accept }),
    body: new URLSearchParams(fields).toString(),
    signal,
  });
}

export async function landingURL(response) {
  if (response.redirected) {
    return response.url;
  }
  if (!/application\/json/i.test(response.headers.get("Content-Type") || "")) {
    return "";
  }
  const data = await response.json().catch(() => null);
  return data && typeof data.url === "string" ? data.url : "";
}

export function postJSON(url, body) {
  return fetch(url, {
    method: "POST",
    headers: csrfHeaders({ "Content-Type": "application/json", Accept: "application/json" }),
    body: JSON.stringify(body),
  });
}

// PULL marks a page pulling itself or a part of it again. Nobody navigated, so
// the server leaves the flash of the last action to the page it leads to.
export const PULL = { "X-DC-Pull": "1" };

// headers is for the one value a caller may not put in the URL: the access log
// writes the query out, so anything that names a running action of one browser
// travels as a header instead.
export function getJSON(url, { signal, headers } = {}) {
  return fetch(url, { headers: { Accept: "application/json", ...headers }, cache: "no-store", signal })
    .then((response) => ensureOk(response, "Request failed."))
    .then((response) => response.json());
}

export function getText(url, { signal, headers } = {}) {
  return fetch(url, { headers: { Accept: "text/html", ...headers }, cache: "no-store", signal })
    .then((response) => ensureOk(response, "Request failed."))
    .then((response) => response.text());
}
