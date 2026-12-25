/**
 * Command-line adapter: parses argv, wires the service to the file store and
 * renders results. `run` takes its environment (cwd, env, streams, clock) as
 * arguments instead of reading process globals, so it can be tested in-process.
 */

import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { parseArgs } from 'node:util';

import { AdrError, InvariantError, UsageError } from './errors.js';
import { CONFIG_FILE, DEFAULT_DIRECTORY, loadConfig, loadTemplate } from './config.js';
import { FileStore } from './store.js';
import { AdrRepository } from './repository.js';
import { AdrService } from './service.js';
import { INDEX_FILE, renderIndex } from './indexer.js';
import { checkRecords } from './checks.js';

export const USAGE = `Usage: adr <command> [options]

Commands:
  init [--dir <path>]                 Create ${CONFIG_FILE} and ADR 1 "Record architecture decisions"
  new <title...>                      Create a record (status Proposed by default)
      [--status <s>] [-s <n>]... [-l <Verb:n:Reverse verb>]...
  link <source> <verb> <target> <reverse verb>
                                      Link two records in both directions
  supersede <new> <old>               Mark <old> as superseded by <new>
  status <n> <status>                 Change a record's status
  list [--status <s>] [--json]        List records
  index                               Write ${INDEX_FILE} (table + Mermaid graph) in the ADR directory
  check                               Validate links and statuses; exits 1 on problems
  help                                Show this message

Statuses: Proposed, Accepted, Rejected, Deprecated, Superseded`;

const INIT_BODY = `## Context

We need to record the architectural decisions made on this project.

## Decision

We will use Architecture Decision Records, as described by Michael Nygard in
"Documenting Architecture Decisions", managed with the \`adr\` command-line tool.

## Consequences

Decisions, and the reasons behind them, are kept next to the code and reviewed
like code. Superseded decisions stay in the log, so the history is never lost.`;

/** Parse a record number argument, rejecting anything that is not a positive integer. */
function toNumber(value, name) {
  if (value === undefined) throw new UsageError(`Missing ${name}`);
  if (!/^\d+$/.test(value) || Number(value) < 1) throw new UsageError(`${name} must be a positive integer, got "${value}"`);
  return Number(value);
}

/** Parse "Amends:3:Amended by" into a link request. */
function toLinkSpec(spec) {
  const parts = spec.split(':');
  if (parts.length !== 3) throw new UsageError(`Link must look like "Verb:number:Reverse verb", got "${spec}"`);
  return { verb: parts[0], target: toNumber(parts[1], 'link target'), reverseVerb: parts[2] };
}

function parse(args, options) {
  try {
    return parseArgs({ args, options, allowPositionals: true, strict: true });
  } catch (err) {
    throw new UsageError(err.message);
  }
}

/** Build the object graph for one invocation (the composition root). */
async function buildService({ cwd, env, clock }) {
  const config = await loadConfig({ cwd, env });
  const repository = new AdrRepository(new FileStore(config.directory));
  const template = await loadTemplate(config.templateFile);
  return { config, repository, service: new AdrService({ repository, template, clock }) };
}

const relative = (cwd, file) => path.relative(cwd, file) || '.';

/** Each handler receives parsed args and the context, writes output and returns an exit code. */
const COMMANDS = {
  async init(args, ctx) {
    const { values } = parse(args, { dir: { type: 'string' } });
    const configFile = path.join(ctx.cwd, CONFIG_FILE);
    const directory = values.dir ?? DEFAULT_DIRECTORY;
    try {
      // 'wx' fails if the file exists, so two concurrent inits cannot both win.
      await writeFile(configFile, `${JSON.stringify({ directory }, null, 2)}\n`, { flag: 'wx' });
    } catch (err) {
      if (err.code === 'EEXIST') throw new InvariantError(`Already initialised: ${CONFIG_FILE} exists`);
      throw err;
    }
    const { service } = await buildService(ctx);
    const { location } = await service.create('Record architecture decisions', { status: 'Accepted', body: INIT_BODY });
    ctx.out(`Created ${CONFIG_FILE}`);
    ctx.out(`Created ${relative(ctx.cwd, location)}`);
    return 0;
  },

  async new(args, ctx) {
    const { values, positionals } = parse(args, {
      status: { type: 'string' },
      supersedes: { type: 'string', short: 's', multiple: true },
      link: { type: 'string', short: 'l', multiple: true },
    });
    const title = positionals.join(' ').trim();
    if (!title) throw new UsageError('Missing title: adr new <title...>');
    const { service } = await buildService(ctx);
    const { record, location } = await service.create(title, {
      status: values.status,
      supersedes: (values.supersedes ?? []).map((n) => toNumber(n, '--supersedes')),
      links: (values.link ?? []).map(toLinkSpec),
    });
    ctx.out(`Created ADR ${record.number}: ${relative(ctx.cwd, location)}`);
    return 0;
  },

  async link(args, ctx) {
    const { positionals } = parse(args, {});
    if (positionals.length !== 4) throw new UsageError('Usage: adr link <source> <verb> <target> <reverse verb>');
    const [source, verb, target, reverseVerb] = positionals;
    const { service } = await buildService(ctx);
    const result = await service.link(toNumber(source, 'source'), verb, toNumber(target, 'target'), reverseVerb);
    ctx.out(`Linked ADR ${result.source.number} "${verb}" ADR ${result.target.number}`);
    return 0;
  },

  async supersede(args, ctx) {
    const { positionals } = parse(args, {});
    if (positionals.length !== 2) throw new UsageError('Usage: adr supersede <new> <old>');
    const { service } = await buildService(ctx);
    const { newer, older } = await service.supersede(toNumber(positionals[0], 'new'), toNumber(positionals[1], 'old'));
    ctx.out(`ADR ${older.number} is now superseded by ADR ${newer.number}`);
    return 0;
  },

  async status(args, ctx) {
    const { positionals } = parse(args, {});
    if (positionals.length !== 2) throw new UsageError('Usage: adr status <n> <status>');
    const { service } = await buildService(ctx);
    const record = await service.setStatus(toNumber(positionals[0], 'number'), positionals[1]);
    ctx.out(`ADR ${record.number} is now ${record.status}`);
    return 0;
  },

  async list(args, ctx) {
    const { values } = parse(args, { status: { type: 'string' }, json: { type: 'boolean' } });
    const { service } = await buildService(ctx);
    const records = await service.list({ status: values.status });
    if (values.json) {
      ctx.out(JSON.stringify(records.map(({ number, title, status, date, fileName, links }) => ({ number, title, status, date, fileName, links })), null, 2));
      return 0;
    }
    if (records.length === 0) {
      ctx.out('No decisions recorded.');
      return 0;
    }
    const width = Math.max(...records.map((r) => r.status.length));
    for (const r of records) ctx.out(`${String(r.number).padStart(4)}  ${r.status.padEnd(width)}  ${r.date}  ${r.title}`);
    return 0;
  },

  async index(args, ctx) {
    parse(args, {});
    const { repository } = await buildService(ctx);
    const location = await repository.writeFile(INDEX_FILE, renderIndex(await repository.all()));
    ctx.out(`Wrote ${relative(ctx.cwd, location)}`);
    return 0;
  },

  async check(args, ctx) {
    parse(args, {});
    const { repository } = await buildService(ctx);
    const records = await repository.all();
    const problems = checkRecords(records);
    for (const p of problems) ctx.err(`ADR ${p.number}: ${p.message}`);
    ctx.out(problems.length === 0 ? `OK: ${records.length} records, no problems` : `${problems.length} problem(s) found`);
    return problems.length === 0 ? 0 : 1;
  },

  async help(_args, ctx) {
    ctx.out(USAGE);
    return 0;
  },
};

/**
 * Run the CLI.
 * @param {string[]} argv arguments after the program name
 * @param {{ cwd: string, env?: object, stdout?: {write(s: string): void}, stderr?: {write(s: string): void}, clock?: () => Date }} io
 * @returns {Promise<number>} exit code: 0 ok, 1 domain error / check failed, 2 usage error
 */
export async function run(argv, { cwd, env = {}, stdout = process.stdout, stderr = process.stderr, clock } = {}) {
  const ctx = {
    cwd,
    env,
    clock,
    out: (line) => stdout.write(`${line}\n`),
    err: (line) => stderr.write(`${line}\n`),
  };
  const [command = 'help', ...rest] = argv;
  const handler = Object.hasOwn(COMMANDS, command) ? COMMANDS[command] : null;
  try {
    if (!handler) throw new UsageError(`Unknown command "${command}"`);
    return await handler(rest, ctx);
  } catch (err) {
    if (err instanceof UsageError) {
      ctx.err(`adr: ${err.message}`);
      ctx.err('Run "adr help" for usage.');
      return 2;
    }
    if (err instanceof AdrError) {
      ctx.err(`adr: ${err.message}`);
      return 1;
    }
    throw err; // a genuine bug: let the entry point print the stack trace
  }
}
