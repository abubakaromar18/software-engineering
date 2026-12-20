import type { TodoRepository } from "../../application/index.js";
import type { Todo, TodoId } from "../../domain/index.js";
import type { RecordStore } from "./record-store.js";
import { fromRecord, toRecord, type TodoRecord } from "./todo-record.js";

/**
 * Implements the application's TodoRepository port on top of a RecordStore.
 *
 * Writes are serialised through a promise chain so two concurrent requests
 * can't interleave their read-modify-write cycles and lose an update.
 */
export class RecordStoreTodoRepository implements TodoRepository {
  private queue: Promise<unknown> = Promise.resolve();

  constructor(private readonly store: RecordStore) {}

  async findById(id: TodoId): Promise<Todo | null> {
    const record = (await this.store.load()).find((r) => r.id === id);
    return record === undefined ? null : fromRecord(record);
  }

  async findAll(): Promise<Todo[]> {
    return (await this.store.load()).map(fromRecord);
  }

  save(todo: Todo): Promise<void> {
    const record = toRecord(todo);
    return this.mutate((records) => {
      const index = records.findIndex((r) => r.id === record.id);
      if (index === -1) {
        records.push(record);
      } else {
        records[index] = record;
      }
      return undefined;
    });
  }

  delete(id: TodoId): Promise<boolean> {
    return this.mutate((records) => {
      const index = records.findIndex((r) => r.id === id);
      if (index === -1) {
        return false;
      }
      records.splice(index, 1);
      return true;
    });
  }

  private mutate<T>(change: (records: TodoRecord[]) => T): Promise<T> {
    const run = async (): Promise<T> => {
      const records = await this.store.load();
      const result = change(records);
      await this.store.replaceAll(records);
      return result;
    };
    const next = this.queue.then(run, run);
    // Keep the chain alive even if this mutation fails.
    this.queue = next.catch(() => undefined);
    return next;
  }
}
