import type { TodoRecord } from "./todo-record.js";

/**
 * A minimal storage driver: load and replace the whole collection.
 *
 * The repository (an interface adapter) speaks this interface; the concrete
 * driver that touches the file system lives in the frameworks layer. Whole-
 * collection reads and writes are fine for a personal todo list and keep the
 * driver trivially simple; a SQL driver would implement TodoRepository
 * directly instead.
 */
export interface RecordStore {
  load(): Promise<TodoRecord[]>;
  replaceAll(records: TodoRecord[]): Promise<void>;
}

/** Volatile store for tests and throwaway runs. Copies on the way in and out. */
export class InMemoryRecordStore implements RecordStore {
  private records: TodoRecord[];

  constructor(initial: TodoRecord[] = []) {
    this.records = structuredClone(initial);
  }

  async load(): Promise<TodoRecord[]> {
    return structuredClone(this.records);
  }

  async replaceAll(records: TodoRecord[]): Promise<void> {
    this.records = structuredClone(records);
  }
}
