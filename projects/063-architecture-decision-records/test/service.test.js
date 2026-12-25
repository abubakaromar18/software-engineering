import { beforeEach, describe, it } from 'node:test';
import assert from 'node:assert/strict';

import { AdrService, formatDate } from '../src/service.js';
import { AdrRepository } from '../src/repository.js';
import { MemoryStore } from '../src/store.js';
import { parseRecord } from '../src/record.js';
import { InvariantError, NotFoundError } from '../src/errors.js';

const fixedClock = () => new Date(2026, 11, 25, 9, 30);

describe('AdrService', () => {
  /** @type {MemoryStore} */ let store;
  /** @type {AdrService} */ let service;

  beforeEach(() => {
    store = new MemoryStore();
    service = new AdrService({ repository: new AdrRepository(store), template: '## Context\n\nTBD\n', clock: fixedClock });
  });

  const read = async (name) => parseRecord(await store.read(name), name);

  it('creates numbered records from the template with the clock date', async () => {
    const { record } = await service.create('Use PostgreSQL');
    assert.equal(record.number, 1);
    assert.equal(record.fileName, '0001-use-postgresql.md');
    assert.equal(record.date, '2026-12-25');
    assert.equal(record.status, 'Proposed');
    assert.equal(record.body, '## Context\n\nTBD');

    const { record: second } = await service.create('Use Redis', { status: 'accepted' });
    assert.equal(second.number, 2);
    assert.equal(second.status, 'Accepted');
  });

  it('numbers after the highest existing record, even with gaps', async () => {
    await store.write('0007-old.md', '# 7. Old\n\nDate: 2026-01-01\n\n## Status\n\nAccepted\n');
    await store.write('README.md', 'index, not a record');
    const { record } = await service.create('Next');
    assert.equal(record.number, 8);
  });

  it('supersedes in both directions and marks the old record', async () => {
    await service.create('Use MySQL', { status: 'Accepted' });
    const { record } = await service.create('Use PostgreSQL', { supersedes: [1] });

    assert.deepEqual(record.links.map((l) => [l.verb, l.target]), [['Supersedes', 1]]);
    const old = await read('0001-use-mysql.md');
    assert.equal(old.status, 'Superseded');
    assert.deepEqual(old.links, [{ verb: 'Superseded by', target: 2, title: 'Use PostgreSQL', file: '0002-use-postgresql.md' }]);
  });

  it('refuses to supersede a record twice', async () => {
    await service.create('A');
    await service.create('B', { supersedes: [1] });
    await assert.rejects(service.supersede(3, 1), NotFoundError);
    await service.create('C');
    await assert.rejects(service.supersede(3, 1), /already superseded by ADR 2/);
  });

  it('re-running the same supersession is harmless', async () => {
    await service.create('A');
    await service.create('B', { supersedes: [1] });
    await service.supersede(2, 1);
    assert.equal((await read('0002-b.md')).links.length, 1);
  });

  it('refuses cycles and self-supersession', async () => {
    await service.create('A');
    await service.create('B', { supersedes: [1] });
    await assert.rejects(service.supersede(1, 2), /cycle/);
    await assert.rejects(service.supersede(2, 2), InvariantError);
  });

  it('validates every reference before writing anything', async () => {
    await service.create('A');
    await service.create('B', { supersedes: [1] });
    await assert.rejects(service.create('C', { supersedes: [1] }), /already superseded/);
    await assert.rejects(service.create('D', { supersedes: [99] }), NotFoundError);
    assert.deepEqual(await store.listNames(), ['0001-a.md', '0002-b.md']);
  });

  it('links records with custom verbs in both directions', async () => {
    await service.create('Use PostgreSQL');
    await service.create('Add read replicas', { links: [{ verb: 'Amends', target: 1, reverseVerb: 'Amended by' }] });
    assert.deepEqual((await read('0002-add-read-replicas.md')).links.map((l) => l.verb), ['Amends']);
    assert.deepEqual((await read('0001-use-postgresql.md')).links.map((l) => l.verb), ['Amended by']);
    await assert.rejects(service.link(1, 'Relates to', 1, 'Relates to'), /itself/);
  });

  it('changes status but routes Superseded through supersede()', async () => {
    await service.create('A');
    assert.equal((await service.setStatus(1, 'Accepted')).status, 'Accepted');
    await assert.rejects(service.setStatus(1, 'Superseded'), /adr supersede/);
    await service.create('B', { supersedes: [1] });
    await assert.rejects(service.setStatus(1, 'Accepted'), /is superseded/);
  });

  it('filters the list by status', async () => {
    await service.create('A', { status: 'Accepted' });
    await service.create('B');
    assert.deepEqual((await service.list({ status: 'proposed' })).map((r) => r.title), ['B']);
    assert.equal((await service.list()).length, 2);
  });

  it('formats dates as local YYYY-MM-DD', () => {
    assert.equal(formatDate(new Date(2027, 0, 5)), '2027-01-05');
  });
});
