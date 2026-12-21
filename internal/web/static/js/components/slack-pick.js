import { getJSON } from "@dc/http";

const DELAY = 250;
const ROLES = { owner: "Owner", invited: "Invited" };

// A search over the members of the bot's workspace, the way dc-repo-search
// searches repositories: the server answers from the member list it read
// from Slack, a pause in the typing asks it, one request at a time. A pick
// fills the form's user, a hit of the owner's form while an owner stands
// asks first, naming both.
class SlackPick extends HTMLElement {
  connectedCallback() {
    if (this.abort) return;
    const value = this.querySelector("[data-slack-pick-value]");
    const input = this.querySelector("[data-slack-pick-search]");
    const menu = this.querySelector("[data-slack-pick-menu]");
    const listEl = this.querySelector("[data-slack-pick-list]");
    const form = this.closest("form");
    const button = form?.querySelector("[data-slack-pick-button]");
    if (!value || !input || !menu || !listEl || !button) return;
    this.abort = new AbortController();
    const signal = this.abort.signal;
    const state = { entries: [], failure: "", searching: false, seq: 0, timer: 0, blurTimer: 0, request: null };
    let open = false;
    let active = "";
    let picked = "";

    const row = (entry) => {
      const item = document.createElement("button");
      item.type = "button";
      item.className = "dropdown-item d-flex align-items-center gap-2";
      item.dataset.slackPickOption = entry.user;
      item.title = entry.handle ? `${entry.name} (@${entry.handle})` : entry.name;
      if (entry.user === active) item.classList.add("active");
      const picture = document.createElement("span");
      picture.className = "avatar avatar-xs rounded flex-shrink-0";
      picture.setAttribute("aria-hidden", "true");
      if (entry.image) {
        const image = document.createElement("img");
        image.src = entry.image;
        image.alt = "";
        image.className = "w-100 h-100 rounded";
        picture.append(image);
      } else {
        picture.textContent = [...entry.name][0]?.toUpperCase() || "?";
      }
      const label = document.createElement("span");
      label.className = "d-flex flex-column min-w-0";
      const name = document.createElement("span");
      name.className = "text-truncate";
      name.dataset.slackPickName = "";
      name.textContent = entry.real || entry.name;
      label.append(name);
      if (entry.handle) {
        const handle = document.createElement("span");
        handle.className = "text-secondary small text-truncate";
        handle.dataset.slackPickHandle = "";
        handle.textContent = `@${entry.handle}`;
        label.append(handle);
      }
      item.append(picture, label);
      if (ROLES[entry.role]) {
        const hint = document.createElement("span");
        hint.className = "text-secondary small ms-auto flex-shrink-0";
        hint.dataset.slackPickRole = entry.role;
        hint.textContent = ROLES[entry.role];
        item.append(hint);
      }
      item.addEventListener("mousedown", (e) => e.preventDefault(), { signal });
      item.addEventListener("click", () => choose(entry), { signal });
      return item;
    };

    const note = (text, tone) => {
      const el = document.createElement("div");
      el.className = `dropdown-item-text small ${tone}`;
      el.dataset.slackPickNote = "";
      el.textContent = text;
      return el;
    };

    const busy = () => {
      const el = document.createElement("div");
      el.className = "dropdown-item-text small text-secondary d-flex align-items-center gap-2";
      el.dataset.slackPickSearching = "";
      const spinner = document.createElement("span");
      spinner.className = "spinner-border spinner-border-sm";
      spinner.setAttribute("aria-hidden", "true");
      const label = document.createElement("span");
      label.textContent = "Searching…";
      el.append(spinner, label);
      return el;
    };

    const render = () => {
      const nodes = [];
      if (state.searching) nodes.push(busy());
      nodes.push(...state.entries.map(row));
      if (state.failure) nodes.push(note(state.failure, "text-danger"));
      else if (!state.searching && !state.entries.length) nodes.push(note("No member matches.", "text-secondary"));
      listEl.replaceChildren(...nodes);
    };

    const show = () => {
      open = true;
      menu.classList.add("show");
      input.setAttribute("aria-expanded", "true");
    };
    const cancel = () => {
      clearTimeout(state.timer);
      state.timer = 0;
      state.seq += 1;
      state.request?.abort();
      state.request = null;
      state.searching = false;
    };
    const hide = () => {
      clearTimeout(state.blurTimer);
      state.blurTimer = 0;
      cancel();
      open = false;
      active = "";
      menu.classList.remove("show");
      input.setAttribute("aria-expanded", "false");
    };

    const run = async () => {
      const seq = ++state.seq;
      state.request?.abort();
      const request = new AbortController();
      state.request = request;
      state.searching = true;
      render();
      let data;
      try {
        data = await getJSON(`${this.getAttribute("members-url")}?${new URLSearchParams({ q: input.value.trim() })}`, { signal: request.signal });
      } catch (err) {
        if (seq !== state.seq || signal.aborted) return;
        state.searching = false;
        state.entries = [];
        state.failure = err.message || "The members could not be searched.";
        render();
        return;
      }
      if (seq !== state.seq || signal.aborted) return;
      state.searching = false;
      state.entries = data.members || [];
      state.failure = data.failure || "";
      if (!state.entries.some((e) => e.user === active)) active = state.entries[0]?.user || "";
      render();
    };

    const schedule = (now) => {
      cancel();
      state.searching = true;
      state.timer = setTimeout(() => void run(), now ? 0 : DELAY);
      render();
    };

    const step = (direction) => {
      const all = state.entries;
      if (!all.length) return;
      const at = all.findIndex((e) => e.user === active);
      active = all[at < 0 ? (direction > 0 ? 0 : all.length - 1) : (at + direction + all.length) % all.length].user;
      render();
      listEl.querySelector(".dropdown-item.active")?.scrollIntoView({ block: "nearest" });
    };

    const choose = (entry) => {
      value.value = entry.user;
      picked = entry.real || entry.name;
      input.value = picked;
      button.disabled = false;
      const now = form.dataset.slackOwnerNow;
      if (now) {
        form.dataset.confirm = `Make ${picked} the owner?`;
        form.dataset.confirmWarning = `${now} no longer owns the bot. The threads in their direct message with the bot get untied. The invited people keep their rights.`;
        form.dataset.confirmButton = "Change";
      }
      hide();
    };

    const clear = () => {
      if (input.value === picked) return;
      value.value = "";
      picked = "";
      button.disabled = true;
    };

    input.addEventListener("focus", () => {
      clearTimeout(state.blurTimer);
      state.blurTimer = 0;
      input.select();
      show();
      schedule(true);
    }, { signal });
    input.addEventListener("input", () => {
      clear();
      show();
      schedule(false);
    }, { signal });
    input.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (!open) {
          show();
          schedule(true);
          return;
        }
        step(e.key === "ArrowDown" ? 1 : -1);
      } else if (e.key === "Enter") {
        if (!open) return;
        e.preventDefault();
        const chosen = state.entries.find((entry) => entry.user === active);
        if (chosen && !state.searching) choose(chosen);
      } else if (e.key === "Escape") {
        if (!open) return;
        e.preventDefault();
        e.stopPropagation();
        input.value = picked;
        hide();
      }
    }, { signal });
    this.addEventListener("focusout", () => {
      clearTimeout(state.blurTimer);
      state.blurTimer = setTimeout(() => {
        state.blurTimer = 0;
        if (signal.aborted || this.contains(document.activeElement)) return;
        input.value = picked;
        hide();
      }, 0);
    }, { signal });
    signal.addEventListener("abort", () => {
      clearTimeout(state.blurTimer);
      state.blurTimer = 0;
      cancel();
    });
    if (document.activeElement === input) {
      show();
      schedule(true);
    }
  }

  disconnectedCallback() {
    this.abort?.abort();
    this.abort = null;
  }
}

customElements.define("dc-slack-pick", SlackPick);
