import { InMemoryRecordStore, type RecordStore } from "../adapters/index.js";
import { JsonFileRecordStore } from "./persistence/json-file-record-store.js";

/** Pick the storage driver the configuration asks for. */
export function createStore(dataFile: string | null): RecordStore {
  return dataFile === null ? new InMemoryRecordStore() : new JsonFileRecordStore(dataFile);
}
