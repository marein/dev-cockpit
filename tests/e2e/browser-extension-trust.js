const crypto = require("crypto");
const tls = require("tls");

// Chromium's arguments to trust the certificate of origin by its key alone,
// under every address, as a browser whose user trusted it, and no other
// certificate. They count from the browser's start on, for the extension's
// worker, its panel and every tab. Playwright's ignoreHTTPSErrors acts only
// where Playwright attached, never in the panel, which then reaches the
// cockpit just as long as a connection another page made stands.
async function trustArgs(origin) {
  if (!origin.startsWith("https:")) return [];
  const url = new URL(origin);
  const key = await new Promise((resolve, reject) => {
    const socket = tls.connect({ host: url.hostname, port: Number(url.port || 443), servername: url.hostname, rejectUnauthorized: false }, () => {
      const der = socket.getPeerX509Certificate().publicKey.export({ type: "spki", format: "der" });
      socket.end();
      resolve(crypto.createHash("sha256").update(der).digest("base64"));
    });
    socket.on("error", reject);
  });
  return [`--ignore-certificate-errors-spki-list=${key}`];
}

module.exports = { trustArgs };
