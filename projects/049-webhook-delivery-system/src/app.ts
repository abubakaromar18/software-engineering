/**
 * Composition root: the one place where concrete implementations are chosen
 * and wired together. Tests and the demo call this with their own fakes.
 */
import type { Server } from "node:http";
import type { RandomSource } from "./backoff.js";
import { type Clock, systemClock } from "./clock.js";
import type { Config } from "./config.js";
import { createApi } from "./http/api.js";
import { jsonLogger, type Logger } from "./logger.js";
import { WebhookService } from "./service.js";
import { InMemoryStore, type Store } from "./store.js";
import { FetchTransport, type Transport } from "./transport.js";
import { DeliveryWorker } from "./worker.js";

export interface Dependencies {
  store?: Store;
  transport?: Transport;
  clock?: Clock;
  logger?: Logger;
  random?: RandomSource;
}

export interface App {
  service: WebhookService;
  worker: DeliveryWorker;
  server: Server;
  store: Store;
}

export function createApp(config: Config, deps: Dependencies = {}): App {
  const store = deps.store ?? new InMemoryStore();
  const transport = deps.transport ?? new FetchTransport();
  const clock = deps.clock ?? systemClock;
  const logger = deps.logger ?? jsonLogger;

  const service = new WebhookService(store, clock, config.delivery);
  const worker = new DeliveryWorker(store, transport, clock, config.delivery, logger, deps.random);
  const server = createApi(service, {
    logger,
    ...(config.adminToken !== undefined ? { adminToken: config.adminToken } : {}),
  });
  return { service, worker, server, store };
}
