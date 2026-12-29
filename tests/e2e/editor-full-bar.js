// Not a runner of its own: editor-terminal.js reads the editor's statusbar
// with these.

// The docker entry comes through the editor's own pull. Any container on the
// host brings that pull, its answer would hide an entry set by hand.
const DOCKER = /\/projects\/[^/]+\/editor\/docker$/;
const containers = Array.from({ length: 21 }, (_, i) => ({ id: `c${i}`, name: `c${i}`, running: i > 0 }));

// hostDocker gives a page the docker state of the host back, from its next
// load on.
const hostDocker = (page) => page.unroute(DOCKER);

// Every entry of the statusbar on at once, the way a project with a long
// branch, a change request with its pipeline, containers, an index running,
// a read only file and a diff shows them. The other entries are set in place,
// the fit that follows is the editor's own; read two frames later.
async function fullBar(page, { readOnly = false } = {}) {
  await page.route(DOCKER, (route) => route.fulfill({ json: { available: true, stacks: [], containers } }));
  await page.evaluate(() => document.dispatchEvent(new CustomEvent("dc:docker")));
  await page.waitForFunction(() => document.querySelector("[data-editor-docker-status-text]").textContent === "20/21", null, { timeout: 8000 });
  return page.evaluate(readBar, readOnly);
}

async function readBar(readOnly) {
  const q = (sel) => document.querySelector(sel);
  q("[data-editor-status]").textContent = "Diff against c2ea522ae1f0b9e4d3c2";
  q("[data-editor-lsp-index]").hidden = false;
  q("[data-editor-lsp-index-label]").textContent = "Indexing gopls…";
  q("[data-editor-git-status]").hidden = false;
  q("[data-editor-git-branch]").textContent = "replace-htmx-with-pe-and-a-long-branch-name";
  q("[data-editor-git-ab]").hidden = false;
  q("[data-editor-git-ab]").textContent = "↑3 ↓1";
  const forge = q("[data-editor-forge-status]");
  forge.hidden = false;
  forge.innerHTML = '<i class="ti ti-brand-github dc-ink-icon" aria-hidden="true"></i><span class="dc-ink-cap" data-statusbar-text>#316</span><i class="ti ti-circle-check text-green dc-ink-icon" aria-hidden="true"></i>';
  q("[data-editor-readonly]").hidden = !readOnly;
  q("[data-editor-readonly-path]").textContent = "/usr/local/go/src/net/http/server-with-a-long-name.go";
  q("[data-editor-pos]").hidden = false;
  q("[data-editor-pos]").textContent = "1:1";
  await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  const bar = q("[data-editor-statusbar]");
  const box = bar.getBoundingClientRect();
  const vis = (el) => { const r = el.getBoundingClientRect(); const c = getComputedStyle(el); return r.width > 0 && r.height > 0 && c.display !== "none" && c.visibility !== "hidden"; };
  const entries = [...bar.children].filter(vis).map((el) => { const r = el.getBoundingClientRect(); return { l: r.left, r: r.right, w: r.width, h: r.height, control: el.tagName === "BUTTON" }; });
  // The gaps between the entries stand between what each shows, the icons,
  // the bar, the texts and the position; the message is elastic and left out.
  const content = (entry) => {
    const parts = [...entry.querySelectorAll("i.ti, .progress, [data-statusbar-text]")].filter(vis).map((el) => el.getBoundingClientRect());
    if (!parts.length) {
      const range = document.createRange();
      range.selectNodeContents(entry);
      parts.push(range.getBoundingClientRect());
    }
    return { l: Math.min(...parts.map((r) => r.left)), r: Math.max(...parts.map((r) => r.right)) };
  };
  const entryEls = [...bar.children].filter(vis).filter((el) => !el.hasAttribute("data-editor-status"));
  const shown = entryEls.map(content);
  const gaps = shown.slice(1).map((c, i) => Math.round((c.l - shown[i].r) * 10) / 10);
  // No entry keeps room for a text it does not show: its box is what it
  // shows plus its own padding.
  const slack = entryEls.map((el, i) => {
    const c = getComputedStyle(el);
    return Math.round((el.getBoundingClientRect().width - (shown[i].r - shown[i].l) - parseFloat(c.paddingLeft) - parseFloat(c.paddingRight)) * 10) / 10;
  });
  const icons = [...bar.querySelectorAll("i.ti, .dc-term-icon, .progress")].filter(vis).map((el) => {
    const r = el.getBoundingClientRect();
    const e = el.closest("[data-editor-statusbar] > *").getBoundingClientRect();
    return { w: Math.round(r.width), whole: r.width >= 10 && r.left >= e.left - 0.5 && r.right <= e.right + 0.5 && r.left >= box.left && r.right <= box.right };
  });
  return {
    overlap: entries.some((a, i) => entries.some((b, j) => j > i && a.r > b.l + 0.5 && b.r > a.l + 0.5)),
    inside: entries.every((e) => e.l >= box.left - 0.5 && e.r <= box.right + 0.5) && bar.scrollWidth <= bar.clientWidth + 1,
    tappable: entries.filter((e) => e.control).every((e) => e.w >= 18 && e.h >= 18),
    icons,
    texts: [...bar.querySelectorAll("[data-statusbar-text]")].filter((el) => el.closest("[data-editor-readonly]") ? readOnly : true).map(vis),
    pos: vis(q("[data-editor-pos]")) && q("[data-editor-pos]").textContent === "1:1",
    gaps,
    slack,
    even: gaps.length >= 5 && Math.max(...gaps) - Math.min(...gaps) <= 1 && slack.every((v) => Math.abs(v) <= 1),
  };
}

module.exports = { fullBar, hostDocker };
