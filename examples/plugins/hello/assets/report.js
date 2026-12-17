// Hello's line under each job report in the assistant chat, markup in
// report.html. The cockpit names the report in the data attributes of the
// slot's wrapper, the button unfolds all of them.
export default class HelloReport extends HTMLElement {
  connectedCallback() {
    if (this.ac) return;
    this.ac = new AbortController();
    const report = this.closest("[data-report-message]")?.dataset || {};
    const values = {
      message: report.reportMessage,
      assistant: report.reportAssistant,
      terminal: report.reportTerminal,
      project: report.reportProject,
      verdict: report.reportVerdict,
    };
    for (const field of this.querySelectorAll("[data-hello-report]")) field.textContent = values[field.dataset.helloReport] || "none";
    const toggle = this.querySelector("[data-hello-report-toggle]");
    const details = this.querySelector("[data-hello-report-details]");
    toggle.addEventListener("click", () => {
      details.hidden = !details.hidden;
      toggle.setAttribute("aria-expanded", String(!details.hidden));
    }, { signal: this.ac.signal });
  }

  disconnectedCallback() {
    this.ac?.abort();
    this.ac = null;
  }
}
