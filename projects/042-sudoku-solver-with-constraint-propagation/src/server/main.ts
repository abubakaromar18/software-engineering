import { loadConfig } from "./config.js";
import { createStaticServer } from "./static-server.js";

const config = loadConfig(process.env);
const server = createStaticServer([
  { prefix: "/", dir: config.publicDir },
  { prefix: "/js/", dir: config.scriptDir },
]);

server.listen(config.port, config.host, () => {
  console.log(`Sudoku UI on http://${config.host}:${config.port}/`);
});

const shutdown = (): void => {
  server.close(() => process.exit(0));
};
process.on("SIGINT", shutdown);
process.on("SIGTERM", shutdown);
