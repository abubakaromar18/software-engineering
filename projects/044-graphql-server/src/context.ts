import type { Config } from "./config.js";
import { QueryLog, type DataStore, type DataStoreConnection } from "./data/store.js";
import { createLoaders, type Loaders } from "./loaders.js";

/**
 * Everything a resolver may touch for one request. Built fresh per request by
 * `createContext`, so loaders' caches and the query log never leak between
 * requests.
 */
export interface GraphQLContext {
  readonly config: Config;
  readonly db: DataStoreConnection;
  readonly loaders: Loaders;
  readonly queryLog: QueryLog;
}

export function createContext(store: DataStore, config: Config): GraphQLContext {
  const queryLog = new QueryLog();
  const db = store.connect(queryLog);
  return { config, db, queryLog, loaders: createLoaders(db, { batching: config.batching }) };
}
