import { growTextarea, keepGrown } from "@dc/dom";
import { getText } from "@dc/http";
import { notifyError } from "@dc/toast";

// The one form that makes a trigger and the one that changes it, in the create
// dialog and on the page behind it. Every field arrives on the stand the server
// rendered into it, a new one on the defaults and a changed one on what stands,
// so nothing fills a form here and there is one reading of a stand.
//
// What is left is the switching and the zone list: the picked event decides
// which target field shows, the jobs of the assistant, the running coders, the
// project of a pipeline or review event or a cron schedule, and only the shown one posts. Both target fields take several terminals, so the
// mode beside them shows wherever they do and nowhere else: any of them fires
// it, or every one has to, and a compose run has no terminal. The batch window goes the other way round and stands for everything
// but a schedule, which has no window to fold anything into. The expiry's unit
// switches the same way: No expiry stands among the units, and picked it
// leaves the number nothing to measure, so the number goes out with it. A
// global trigger's coder decides which models and levels stand under it. The
// kind of the condition shows its own fields and leaves what the others hold,
// and the example beside them is the picked event's.
class AssistantTrigger extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const { signal } = this.ac;
    this.event = this.querySelector("[data-trigger-event]");
    this.mode = this.querySelector("[data-trigger-mode]");
    this.batch = this.querySelector("[data-trigger-batch]");
    this.task = this.querySelector("[data-trigger-task]");
    this.unit = this.querySelector("[data-trigger-unit]");
    this.condition = this.querySelector("[data-trigger-condition-kind]");
    this.event?.addEventListener("change", () => this.syncFields(), { signal });
    this.condition?.addEventListener("change", () => this.syncCondition(), { signal });
    this.question = this.querySelector("[name=conditionQuestion]");
    this.addEventListener("input", (event) => this.clearRefusal(event.target.closest("[data-trigger-condition-box]")), { signal });
    this.question?.addEventListener("input", () => this.grow(), { signal });
    keepGrown(this.question, () => this.grow(), signal);
    this.unit?.addEventListener("change", () => this.syncExpiry(), { signal });
    this.runsOn = this.querySelector("[data-trigger-runs-on]");
    this.runsOn?.addEventListener("change", () => void this.syncPicks(), { signal });
    this.task?.addEventListener("input", () => this.grow(), { signal });
    keepGrown(this.task, () => this.grow(), signal);
    this.fillZones();
    this.syncFields();
    this.syncExpiry();
    this.syncCondition();
    [...this.querySelectorAll("[data-field-error]")].find((says) => says.textContent)?.scrollIntoView({ block: "center" });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }

  // The zone field is a plain text input the server rendered its stand into,
  // and this only hands the browser's own list of zone names to its datalist:
  // the browser is where that list already lives, so nobody has to curate one
  // and nothing here decides which zones exist. A browser without the call
  // leaves the field exactly as it is, which is a field somebody types into,
  // and the server refuses a name it cannot load either way.
  fillZones() {
    const list = this.querySelector("[data-trigger-zones]");
    if (!list || list.childElementCount || typeof Intl?.supportedValuesOf !== "function") return;
    let zones;
    try {
      zones = Intl.supportedValuesOf("timeZone");
    } catch {
      return;
    }
    const options = document.createDocumentFragment();
    for (const zone of zones) {
      const option = document.createElement("option");
      option.value = zone;
      options.append(option);
    }
    list.append(options);
  }

  source() {
    return this.event?.selectedOptions?.[0]?.dataset.source || "";
  }

  // One target field at a time: the others are hidden and disabled, so only
  // the shown one posts under its name. The mode goes with the two terminal
  // fields, the batch window stands for every event but a schedule.
  syncFields() {
    const source = this.source();
    for (const box of this.querySelectorAll("[data-trigger-target]")) {
      this.showBox(box, box.dataset.triggerTarget === source);
    }
    this.showBox(this.mode, source === "job" || source === "coder");
    this.showBox(this.batch, source !== "cron");
    for (const example of this.querySelectorAll("[data-trigger-example]")) {
      example.hidden = example.dataset.triggerExample !== this.event?.value;
    }
    this.grow();
  }

  syncCondition() {
    for (const box of this.querySelectorAll("[data-trigger-condition-box]")) {
      box.hidden = box.dataset.triggerConditionBox !== this.condition?.value;
    }
    this.grow();
  }

  // What a condition was refused for goes with the next change to it.
  clearRefusal(box) {
    if (!box) return;
    for (const field of box.querySelectorAll(".is-invalid")) {
      field.classList.remove("is-invalid");
      field.removeAttribute("aria-invalid");
    }
    for (const says of box.querySelectorAll("[data-field-error]")) says.textContent = "";
  }

  // No expiry greys the number out: there is nothing left for it to count, and
  // a disabled field whose reason stands in the select beside it explains
  // itself. It is switched here and not in the markup, because the select wins
  // on the server anyway and a page whose JS never ran has to be able to pick
  // a unit and type into a field that was never disabled.
  syncExpiry() {
    const number = this.querySelector("[data-trigger-span]");
    if (number) number.disabled = this.unit?.value === "never";
  }

  // Another coder has other models and levels. The server renders their selects
  // for it, the task's and the condition's, and the rest of the form stays as
  // typed. Until they are here
  // the ones of the coder before are off, so they are never sent for this one.
  async syncPicks() {
    const coder = this.runsOn.value;
    const picks = [...this.querySelectorAll("[data-trigger-picks]")];
    for (const field of picks.flatMap((box) => [...box.querySelectorAll("select, input")])) field.disabled = true;
    try {
      const html = await getText(`${this.runsOn.dataset.triggerRunsOn}&modal=1&coder=${encodeURIComponent(coder)}`, { signal: this.ac.signal });
      const fresh = new DOMParser().parseFromString(html, "text/html");
      if (this.runsOn.value !== coder) return;
      for (const box of picks) box.replaceChildren(...fresh.querySelector(`[data-trigger-picks="${box.dataset.triggerPicks}"]`).childNodes);
    } catch (err) {
      if (this.ac) notifyError(err?.message || "The models could not be read.");
    }
  }

  // A hidden field is disabled with it, so it posts nothing at all: a field
  // nobody named is one the server leaves alone, which on a change is what
  // keeps a bound this event has no use for from being written over it.
  showBox(box, on) {
    if (!box) return;
    box.hidden = !on;
    for (const field of box.querySelectorAll("select, input")) field.disabled = !on;
  }

  grow() {
    growTextarea(this.task, () => window.innerHeight);
    growTextarea(this.question, () => window.innerHeight);
  }
}

customElements.define("dc-assistant-trigger", AssistantTrigger);
