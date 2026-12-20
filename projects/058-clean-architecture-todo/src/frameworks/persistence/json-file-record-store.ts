import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import type { RecordStore, TodoRecord } from "../../adapters/index.js";

interface FileFormat {
  version: 1;
  todos: TodoRecord[];
}

/**
 * Stores todos in a single JSON file.
 *
 * Writes go to a temporary file that is then renamed over the original, so a
 * crash mid-write leaves the previous version intact rather than a truncated
 * file. The format carries a version number so it can be migrated later.
 */
export class JsonFileRecordStore implements RecordStore {
  constructor(private readonly path: string) {}

  async load(): Promise<TodoRecord[]> {
    let text: string;
    try {
      text = await readFile(this.path, "utf8");
    } catch (err) {
      if (isNotFound(err)) {
        return [];
      }
      throw err;
    }
    return parse(text, this.path);
  }

  async replaceAll(records: TodoRecord[]): Promise<void> {
    const content: FileFormat = { version: 1, todos: records };
    await mkdir(dirname(this.path), { recursive: true });
    const temp = `${this.path}.${process.pid}.tmp`;
    await writeFile(temp, `${JSON.stringify(content, null, 2)}\n`, "utf8");
    await rename(temp, this.path);
  }
}

function parse(text: string, path: string): TodoRecord[] {
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    throw new Error(`${path} is not valid JSON; fix or remove it`);
  }
  if (
    typeof data !== "object" ||
    data === null ||
    (data as Partial<FileFormat>).version !== 1 ||
    !Array.isArray((data as Partial<FileFormat>).todos)
  ) {
    throw new Error(`${path} is not a version 1 todo file`);
  }
  return (data as FileFormat).todos;
}

function isNotFound(err: unknown): boolean {
  return typeof err === "object" && err !== null && (err as { code?: unknown }).code === "ENOENT";
}
