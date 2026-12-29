// drawHeld draws the bar above the composer: the headline of every held note,
// up to two of them as rows of their own, from three on one line with the
// count and an unfold. A tap on a headline opens the whole note there, as it
// will stand in the thread. It is not in the scroller, so the answer above
// keeps its place; only the scroller's box shrinks, and a follower is brought
// back to the end of it. It answers the bar, null without a note, and place
// puts a new one on the page.
export function drawHeld(bar, held, place) {
  if (!held.length) {
    bar?.remove();
    return null;
  }
  if (!bar) {
    bar = document.createElement("div");
    bar.className = "border-top bg-body px-3 py-2";
    bar.setAttribute("data-assistant-held", "");
    bar.setAttribute("role", "status");
    bar.setAttribute("aria-live", "polite");
    bar.addEventListener("click", (event) => {
      const row = event.target.closest("[data-assistant-held-note]");
      if (row) {
        event.preventDefault();
        const full = bar.querySelector(`[data-assistant-held-full="${CSS.escape(row.dataset.assistantHeldNote)}"]`);
        if (full) {
          full.hidden = !full.hidden;
          row.setAttribute("aria-expanded", full.hidden ? "false" : "true");
        }
        return;
      }
      const more = event.target.closest("[data-assistant-held-more]");
      if (more) {
        event.preventDefault();
        const list = bar.querySelector("[data-assistant-held-list]");
        if (list) {
          list.hidden = !list.hidden;
          more.setAttribute("aria-expanded", list.hidden ? "false" : "true");
        }
      }
    });
    place(bar);
  }
  const open = new Set(Array.from(bar.querySelectorAll("[data-assistant-held-full]:not([hidden])")).map((full) => full.dataset.assistantHeldFull));
  const listOpen = bar.querySelector("[data-assistant-held-list]")?.hidden === false;
  const rows = document.createElement("div");
  rows.className = "d-flex flex-column gap-1";
  rows.setAttribute("data-assistant-held-rows", "");
  for (const entry of held) {
    const head = entry.node.querySelector("[data-assistant-note], [data-assistant-origin]");
    const badge = head?.querySelector(".badge")?.cloneNode(true);
    const headline = head?.querySelector("[data-assistant-note-headline]")?.textContent || "";
    const row = document.createElement("button");
    row.type = "button";
    row.className = "btn btn-sm btn-ghost-secondary d-flex align-items-center gap-2 w-100 px-2 text-start";
    row.setAttribute("data-assistant-held-note", entry.id);
    row.setAttribute("aria-expanded", open.has(entry.id) ? "true" : "false");
    if (badge) row.append(badge);
    const text = document.createElement("span");
    text.className = "text-truncate flex-fill fw-medium";
    text.textContent = headline;
    row.append(text);
    const chevron = document.createElement("i");
    chevron.className = "ti ti-chevron-down flex-shrink-0";
    chevron.setAttribute("aria-hidden", "true");
    row.append(chevron);
    rows.append(row);
    // The whole text, and only the text: the row above is the headline.
    const wrap = document.createElement("div");
    wrap.className = "px-2 pb-1 text-secondary";
    wrap.setAttribute("data-assistant-held-full", entry.id);
    wrap.hidden = !open.has(entry.id);
    for (const part of entry.node.querySelectorAll("[data-assistant-text]")) {
      const copy = part.cloneNode(true);
      copy.removeAttribute("data-assistant-text");
      copy.classList.add("text-break");
      wrap.append(copy);
    }
    rows.append(wrap);
  }
  const fresh = document.createElement("div");
  if (held.length >= 3) {
    const more = document.createElement("button");
    more.type = "button";
    more.className = "btn btn-sm btn-ghost-secondary d-flex align-items-center gap-2 w-100 px-2 text-start";
    more.setAttribute("data-assistant-held-more", "");
    more.setAttribute("aria-expanded", listOpen ? "true" : "false");
    more.innerHTML = `<span class="badge bg-secondary-lt flex-shrink-0">${held.length}</span><span class="text-truncate flex-fill fw-medium">${held.length} notes arrived</span><i class="ti ti-chevron-down flex-shrink-0" aria-hidden="true"></i>`;
    rows.hidden = !listOpen;
    rows.setAttribute("data-assistant-held-list", "");
    fresh.append(more, rows);
  } else {
    fresh.append(rows);
  }
  bar.replaceChildren(...fresh.childNodes);
  window.app?.loadElements?.(bar);
  return bar;
}
