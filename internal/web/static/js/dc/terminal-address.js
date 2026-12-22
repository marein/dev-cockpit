// terminalAddress answers a terminal's own address, read from its stream, and
// the address of its page. A coder's terminal streams under its launch, so its
// page is named by session-id.
export function terminalAddress(host, { signal }) {
  const own = host.getAttribute("stream-url").replace(/\/stream$/, "");
  const session = host.getAttribute("session-id");
  const page = session ? own.replace(/[^/]+$/, session) : own;
  const addresses = [own, page];

  let userEndedAt = 0;
  const ended = (hit) => {
    if (hit) userEndedAt = Date.now();
  };
  window.addEventListener("pe:form", (event) => {
    const path = new URL(event.detail.form.action, window.location.origin).pathname;
    ended(addresses.some((at) => path === at + "/stop" || path === at + "/delete"));
  }, { signal });
  window.addEventListener("dc:terminal-closing", (event) => {
    ended(addresses.some((at) => at.endsWith("/" + event.detail.id)));
  }, { signal });

  const runs = async (at) => (await fetch(at + "/name", { cache: "no-store", signal })).ok;

  return {
    own,
    page,
    endedByUser: () => Date.now() - userEndedAt <= 15000,
    // A resumed coder has a new terminal, and the old launch does not lead there.
    resumedElsewhere: async () => page !== own && !(await runs(own)) && runs(page),
  };
}
