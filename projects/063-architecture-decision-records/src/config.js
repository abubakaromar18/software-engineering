/**
 * Configuration lookup. Like git, the tool walks up from the working directory
 * to find the project's `.adr.json`, so commands work from any subfolder.
 *
 * Precedence (highest first): ADR_DIR environment variable, `.adr.json`,
 * built-in default (`docs/adr` under the working directory).
 */

import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ConfigError } from './errors.js';

export const CONFIG_FILE = '.adr.json';
export const DEFAULT_DIRECTORY = 'docs/adr';
export const DEFAULT_TEMPLATE = fileURLToPath(new URL('../templates/default.md', import.meta.url));

async function readIfExists(file) {
  try {
    return await readFile(file, 'utf8');
  } catch (err) {
    if (err.code === 'ENOENT') return null;
    throw err;
  }
}

/** Find the nearest config file at or above `startDir`. */
async function findConfigFile(startDir) {
  let dir = path.resolve(startDir);
  for (;;) {
    const candidate = path.join(dir, CONFIG_FILE);
    const text = await readIfExists(candidate);
    if (text !== null) return { file: candidate, text };
    const parent = path.dirname(dir);
    if (parent === dir) return null;
    dir = parent;
  }
}

function parseConfig(file, text) {
  let data;
  try {
    data = JSON.parse(text);
  } catch (err) {
    throw new ConfigError(`${file} is not valid JSON: ${err.message}`);
  }
  if (data === null || typeof data !== 'object' || Array.isArray(data)) {
    throw new ConfigError(`${file} must contain a JSON object`);
  }
  for (const key of ['directory', 'template']) {
    if (data[key] !== undefined && typeof data[key] !== 'string') {
      throw new ConfigError(`${file}: "${key}" must be a string`);
    }
  }
  return data;
}

/**
 * Resolve the effective configuration.
 * @param {{ cwd: string, env?: Record<string, string|undefined> }} options
 * @returns {Promise<{ directory: string, templateFile: string, configFile: string|null }>}
 */
export async function loadConfig({ cwd, env = {} }) {
  const found = await findConfigFile(cwd);
  const data = found ? parseConfig(found.file, found.text) : {};
  const base = found ? path.dirname(found.file) : cwd;

  const directory = env.ADR_DIR
    ? path.resolve(cwd, env.ADR_DIR)
    : path.resolve(base, data.directory ?? DEFAULT_DIRECTORY);
  const templateFile = data.template ? path.resolve(base, data.template) : DEFAULT_TEMPLATE;

  return { directory, templateFile, configFile: found?.file ?? null };
}

/** Read the template body for new records. */
export async function loadTemplate(templateFile) {
  const text = await readIfExists(templateFile);
  if (text === null) throw new ConfigError(`Template not found: ${templateFile}`);
  return text;
}
