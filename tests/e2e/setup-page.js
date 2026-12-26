// The Setup page as the runners read and change it, which runs nowhere on its
// own. hideSetup hides every open item, so a blue dot of a fresh instance comes
// only from what a runner makes. showSetup shows them again. Both work from any
// page of a signed in browser.

const save = (page, fields) => page.evaluate(async (values) => {
  const csrf = document.querySelector('meta[name="csrf-token"]').content;
  const res = await fetch("/setup", { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": csrf }, body: new URLSearchParams(values) });
  return { status: res.status, body: await res.json() };
}, fields);

const stored = (page) => page.evaluate(async () => {
  const html = await (await fetch("/setup/items")).text();
  return [...new DOMParser().parseFromString(html, "text/html").querySelectorAll("[data-setup-item]")].map((row) => [row.dataset.setupItem, row.dataset.setupState]);
});

async function hideSetup(page) {
  for (const [id, state] of await stored(page)) if (state === "open") await save(page, { form: "hide", id });
}

async function showSetup(page) {
  for (const [id, state] of await stored(page)) if (state === "hidden") await save(page, { form: "show", id });
}

module.exports = { save, stored, hideSetup, showSetup };
