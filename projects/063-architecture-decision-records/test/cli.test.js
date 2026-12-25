// End-to-end tests: the real CLI against a real temporary directory.
import { afterEach, beforeEach, describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

import { run } from '../src/cli.js';

const BIN = fileURLToPath(new URL('../bin/adr.js', import.meta.url));
const clock = () => new Date(2026, 11, 25);

describe('adr CLI', () => {
  let dir;
  beforeEach(async () => {
    dir = await mkdtemp(path.join(tmpdir(), 'adr-cli-'));
  });
  afterEach(() => rm(dir, { recursive: true, force: true }));

  /** Run in-process, capturing output. */
  async function adr(args, { cwd = dir, env = {} } = {}) {
    let stdout = '';
    let stderr = '';
    const code = await run(args, {
      cwd,
      env,
      clock,
      stdout: { write: (s) => (stdout += s) },
      stderr: { write: (s) => (stderr += s) },
    });
    return { code, stdout, stderr };
  }

  const adrDir = () => path.join(dir, 'docs', 'adr');
  const readAdr = (name) => readFile(path.join(adrDir(), name), 'utf8');

  it('init writes the config and the first record', async () => {
    const { code, stdout } = await adr(['init']);
    assert.equal(code, 0);
    assert.match(stdout, /Created docs\/adr\/0001-record-architecture-decisions\.md/);
    assert.deepEqual(JSON.parse(await readFile(path.join(dir, '.adr.json'), 'utf8')), { directory: 'docs/adr' });
    assert.match(await readAdr('0001-record-architecture-decisions.md'), /## Status\n\nAccepted/);

    const again = await adr(['init']);
    assert.equal(again.code, 1);
    assert.match(again.stderr, /Already initialised/);
  });

  it('runs a full decision lifecycle', async () => {
    await adr(['init']);
    assert.equal((await adr(['new', 'Use', 'MySQL', '--status', 'accepted'])).code, 0);
    const created = await adr(['new', '-s', '2', '-l', 'Relates to:1:Related to', 'Use PostgreSQL']);
    assert.match(created.stdout, /Created ADR 3: docs\/adr\/0003-use-postgresql\.md/);
    assert.equal((await adr(['new', 'Add read replicas'])).code, 0);
    assert.equal((await adr(['link', '4', 'Amends', '3', 'Amended by'])).code, 0);
    assert.equal((await adr(['status', '4', 'Accepted'])).code, 0);

    const mysql = await readAdr('0002-use-mysql.md');
    assert.match(mysql, /Superseded\n\nSuperseded by \[3\. Use PostgreSQL\]\(0003-use-postgresql\.md\)/);

    const list = await adr(['list']);
    assert.equal(
      list.stdout,
      [
        '   1  Accepted    2026-12-25  Record architecture decisions',
        '   2  Superseded  2026-12-25  Use MySQL',
        '   3  Proposed    2026-12-25  Use PostgreSQL',
        '   4  Accepted    2026-12-25  Add read replicas',
        '',
      ].join('\n'),
    );
    const json = JSON.parse((await adr(['list', '--json', '--status', 'superseded'])).stdout);
    assert.deepEqual(json.map((r) => r.number), [2]);

    assert.deepEqual(await adr(['check']), { code: 0, stdout: 'OK: 4 records, no problems\n', stderr: '' });

    assert.equal((await adr(['index'])).code, 0);
    const index = await readAdr('README.md');
    assert.match(index, /adr3 -->\|Supersedes\| adr2/);
    assert.match(index, /adr4 -->\|Amends\| adr3/);
    assert.equal((await adr(['new', 'After index'])).stdout.includes('ADR 5'), true, 'index is not mistaken for a record');
  });

  it('check fails with a list of problems after a bad hand edit', async () => {
    await adr(['init']);
    await adr(['new', 'A']);
    await adr(['supersede', '2', '1']);
    const file = path.join(adrDir(), '0001-record-architecture-decisions.md');
    await writeFile(file, (await readFile(file, 'utf8')).replace(/Superseded by .*\n/, ''));
    const { code, stderr, stdout } = await adr(['check']);
    assert.equal(code, 1);
    assert.match(stderr, /ADR 1: status is Superseded but no "Superseded by" link/);
    assert.match(stderr, /ADR 2: ADR 1 has no link back for "Supersedes"/);
    assert.match(stdout, /2 problem\(s\) found/);
  });

  it('finds the config from a subdirectory and honours a custom directory and template', async () => {
    await writeFile(path.join(dir, '.adr.json'), JSON.stringify({ directory: 'decisions', template: 'tpl.md' }));
    await writeFile(path.join(dir, 'tpl.md'), '## Why\n\nBecause.\n');
    await mkdir(path.join(dir, 'src', 'deep'), { recursive: true });
    await adr(['new', 'Custom'], { cwd: path.join(dir, 'src', 'deep') });
    const text = await readFile(path.join(dir, 'decisions', '0001-custom.md'), 'utf8');
    assert.match(text, /## Why\n\nBecause\.\n$/);
  });

  it('ADR_DIR overrides the configured directory', async () => {
    await adr(['new', 'From env'], { env: { ADR_DIR: 'elsewhere' } });
    assert.deepEqual(await readdir(path.join(dir, 'elsewhere')), ['0001-from-env.md']);
  });

  it('reports usage errors with exit code 2 and domain errors with exit code 1', async () => {
    assert.equal((await adr(['frobnicate'])).code, 2);
    assert.equal((await adr(['new'])).code, 2);
    assert.equal((await adr(['new', '--bogus', 'x'])).code, 2);
    assert.equal((await adr(['status', 'one', 'Accepted'])).code, 2);
    assert.equal((await adr(['new', '-l', 'bad-spec', 'x'])).code, 2);
    assert.equal((await adr(['new', '--status', 'Maybe', 'x'])).code, 2);

    const missing = await adr(['supersede', '2', '1']);
    assert.equal(missing.code, 1);
    assert.match(missing.stderr, /No ADR with number 2/);

    await writeFile(path.join(dir, '.adr.json'), '{not json');
    assert.match((await adr(['list'])).stderr, /not valid JSON/);
  });

  it('the bin script works as a real process', async () => {
    const { stdout } = await promisify(execFile)(process.execPath, [BIN, 'help'], { cwd: dir });
    assert.match(stdout, /^Usage: adr <command>/);
  });
});
