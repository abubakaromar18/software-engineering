#!/usr/bin/env node
import { TodoCliController } from "../../adapters/index.js";
import { loadConfig } from "../config.js";
import { composeUseCases } from "../container.js";
import { createStore } from "../stores.js";

const config = loadConfig(process.env);
const controller = new TodoCliController(composeUseCases({ store: createStore(config.dataFile) }));

const result = await controller.run(process.argv.slice(2));
(result.exitCode === 0 ? process.stdout : process.stderr).write(`${result.output}\n`);
process.exitCode = result.exitCode;
