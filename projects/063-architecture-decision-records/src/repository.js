/**
 * Repository: translates between stored Markdown files and AdrRecord values.
 * It knows which files are records, how to find one by number and how to pick
 * the next free number, but nothing about linking rules (that is the service's job).
 */

import { isRecordFileName, parseRecord, renderRecord } from './record.js';
import { NotFoundError } from './errors.js';

export class AdrRepository {
  /** @param {import('./store.js').RecordStore} store */
  constructor(store) {
    this.store = store;
  }

  /** All records, ordered by number. Non-record files (such as the index) are ignored. */
  async all() {
    const names = (await this.store.listNames()).filter(isRecordFileName);
    const records = await Promise.all(names.map(async (n) => parseRecord(await this.store.read(n), n)));
    return records.sort((a, b) => a.number - b.number);
  }

  /** @param {number} number */
  async get(number) {
    const record = (await this.all()).find((r) => r.number === number);
    if (!record) throw new NotFoundError(`No ADR with number ${number}`);
    return record;
  }

  async nextNumber() {
    const records = await this.all();
    return records.reduce((max, r) => Math.max(max, r.number), 0) + 1;
  }

  /** @param {import('./record.js').AdrRecord} record */
  async save(record) {
    await this.store.write(record.fileName, renderRecord(record));
    return this.store.location(record.fileName);
  }

  /** Write an arbitrary non-record file next to the records (used for the index). */
  async writeFile(name, text) {
    await this.store.write(name, text);
    return this.store.location(name);
  }
}
