const net = require("net");
const L = require("./lib");

// Not a runner of its own. relay is a way to the cockpit a check can cut: a
// page that opens its origin talks to the cockpit through it, drop ends every
// connection for real and takes none until restore. Playwright's setOffline
// leaves an open stream standing.
async function relay() {
  const base = new URL(L.BASE);
  const sockets = new Set();
  let gone = false;
  const server = net.createServer((near) => {
    if (gone) return near.destroy();
    const far = net.connect(Number(base.port) || (base.protocol === "https:" ? 443 : 80), base.hostname);
    for (const [from, to] of [[near, far], [far, near]]) {
      sockets.add(from);
      from.pipe(to);
      from.on("error", () => {});
      from.on("close", () => { sockets.delete(from); to.destroy(); });
    }
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const drop = () => {
    gone = true;
    for (const socket of sockets) socket.destroy();
  };
  return {
    origin: `${base.protocol}//localhost:${server.address().port}`,
    drop,
    restore: () => { gone = false; },
    close: () => { drop(); server.close(); },
  };
}

module.exports = { relay };
