import { TodoHttpController } from "../../adapters/index.js";
import { loadConfig } from "../config.js";
import { composeUseCases } from "../container.js";
import { createStore } from "../stores.js";
import { createHttpServer } from "./server.js";

const config = loadConfig(process.env);
const controller = new TodoHttpController(composeUseCases({ store: createStore(config.dataFile) }));
const server = createHttpServer(controller);

server.listen(config.port, config.host, () => {
  console.log(`todo API listening on http://${config.host}:${config.port} (data: ${config.dataFile ?? "in memory"})`);
});

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.once(signal, () => server.close(() => process.exit(0)));
}
