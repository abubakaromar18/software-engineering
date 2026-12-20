import { InMemoryRecordStore, RecordStoreTodoRepository } from "../../src/adapters/index.js";
import type { Clock, IdGenerator } from "../../src/application/index.js";
import { todoId, type TodoId } from "../../src/domain/index.js";
import { composeUseCases } from "../../src/frameworks/container.js";

/** A clock the test controls. */
export class FakeClock implements Clock {
  constructor(private current: Date) {}

  now(): Date {
    return new Date(this.current);
  }

  set(iso: string): void {
    this.current = new Date(iso);
  }
}

/** Ids t1, t2, t3, ... so assertions can name them. */
export class SequentialIds implements IdGenerator {
  private counter = 0;

  next(): TodoId {
    this.counter += 1;
    return todoId(`t${this.counter}`);
  }
}

export function day(iso: string): Date {
  return new Date(`${iso}T00:00:00.000Z`);
}

/** Fully wired use cases over an in-memory store, with deterministic time and ids. */
export function testApp(startAt = "2026-12-20T09:00:00.000Z") {
  const clock = new FakeClock(new Date(startAt));
  const ids = new SequentialIds();
  const store = new InMemoryRecordStore();
  const useCases = composeUseCases({ store, clock, ids });
  return { clock, ids, store, useCases, repository: new RecordStoreTodoRepository(store) };
}
