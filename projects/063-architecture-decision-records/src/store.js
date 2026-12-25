/**
 * Storage port and its two adapters. The service only ever sees this tiny
 * interface, so tests use the in-memory store and the CLI uses the file store.
 *
 * @typedef {{
 *   listNames(): Promise<string[]>,
 *   read(name: string): Promise<string>,
 *   write(name: string, text: string): Promise<void>,
 *   exists(name: string): Promise<boolean>,
 *   location(name: string): string
 * }} RecordStore
 */

import { mkdir, readdir, readFile, writeFile, access } from 'node:fs/promises';
import path from 'node:path';

/** Stores records as files in one directory, created on first write. */
export class FileStore {
  /** @param {string} directory absolute path */
  constructor(directory) {
    this.directory = directory;
  }

  async listNames() {
    try {
      return (await readdir(this.directory)).sort();
    } catch (err) {
      if (err.code === 'ENOENT') return []; // no directory yet simply means no records yet
      throw err;
    }
  }

  async read(name) {
    return readFile(this.location(name), 'utf8');
  }

  async write(name, text) {
    await mkdir(this.directory, { recursive: true });
    await writeFile(this.location(name), text, 'utf8');
  }

  async exists(name) {
    try {
      await access(this.location(name));
      return true;
    } catch {
      return false;
    }
  }

  location(name) {
    return path.join(this.directory, name);
  }
}

/** A Map-backed store for tests and dry runs. */
export class MemoryStore {
  /** @param {Record<string, string>} [files] */
  constructor(files = {}) {
    this.files = new Map(Object.entries(files));
  }

  async listNames() {
    return [...this.files.keys()].sort();
  }

  async read(name) {
    if (!this.files.has(name)) throw new Error(`ENOENT: ${name}`);
    return this.files.get(name);
  }

  async write(name, text) {
    this.files.set(name, text);
  }

  async exists(name) {
    return this.files.has(name);
  }

  location(name) {
    return `memory:${name}`;
  }
}
