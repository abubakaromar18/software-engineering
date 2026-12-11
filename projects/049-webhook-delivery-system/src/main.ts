/** Process entry point: load config, start the API and worker, shut down cleanly. */
import { createApp } from "./app.js";
import { loadConfig } from "./config.js";
import { jsonLogger } from "./logger.js";

const config = loadConfig();
const { server, worker } = createApp(config);

server.listen(config.port, config.host, () => {
  jsonLogger.info("webhook delivery system listening", {
    url: `http://${config.host}:${config.port}`,
    auth: config.adminToken ? "bearer" : "none (development)",
  });
  worker.start();
});

let shuttingDown = false;
async function shutdown(signal: string): Promise<void> {
  if (shuttingDown) return;
  shuttingDown = true;
  jsonLogger.info("shutting down", { signal });
  // Stop taking new HTTP work, then let the in-flight delivery batch finish
  // so attempts are recorded rather than abandoned to lease expiry.
  server.close();
  await worker.stop();
  process.exit(0);
}

process.on("SIGINT", () => void shutdown("SIGINT"));
process.on("SIGTERM", () => void shutdown("SIGTERM"));
