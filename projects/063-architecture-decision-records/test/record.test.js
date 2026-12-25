import { describe, it } from 'node:test';
import assert from 'node:assert/strict';

import {
  createRecord,
  fileNameFor,
  isRecordFileName,
  normalizeStatus,
  parseRecord,
  renderRecord,
  slugify,
  withLink,
  withStatus,
} from '../src/record.js';
import { RecordFormatError, UsageError } from '../src/errors.js';

const SAMPLE = `# 3. Use PostgreSQL for persistence

Date: 2026-12-25

## Status

Accepted

Supersedes [1. Use MySQL](0001-use-mysql.md)
Amended by [4. Add read replicas](0004-add-read-replicas.md)

## Context

We need transactions.

## Decision

Use PostgreSQL.
`;

describe('slugify / fileNameFor', () => {
  it('produces lowercase dash-separated ASCII', () => {
    assert.equal(slugify('Use PostgreSQL (v16) for Persistence!'), 'use-postgresql-v16-for-persistence');
    assert.equal(slugify('Café façade'), 'cafe-facade');
  });

  it('falls back to "untitled" when nothing is left', () => {
    assert.equal(slugify('!!!'), 'untitled');
  });

  it('zero-pads the number so files sort in order', () => {
    assert.equal(fileNameFor(7, 'Use Kafka'), '0007-use-kafka.md');
  });

  it('recognises record file names but not the index', () => {
    assert.ok(isRecordFileName('0001-record-architecture-decisions.md'));
    assert.ok(!isRecordFileName('README.md'));
    assert.ok(!isRecordFileName('1-short.md'));
  });
});

describe('normalizeStatus', () => {
  it('accepts any case', () => assert.equal(normalizeStatus('accepted'), 'Accepted'));
  it('rejects unknown statuses', () => assert.throws(() => normalizeStatus('Maybe'), UsageError));
});

describe('parseRecord', () => {
  it('reads title, date, status, links and body', () => {
    const r = parseRecord(SAMPLE, '0003-use-postgresql-for-persistence.md');
    assert.equal(r.number, 3);
    assert.equal(r.title, 'Use PostgreSQL for persistence');
    assert.equal(r.date, '2026-12-25');
    assert.equal(r.status, 'Accepted');
    assert.deepEqual(r.links, [
      { verb: 'Supersedes', target: 1, title: 'Use MySQL', file: '0001-use-mysql.md' },
      { verb: 'Amended by', target: 4, title: 'Add read replicas', file: '0004-add-read-replicas.md' },
    ]);
    assert.match(r.body, /^## Context\n\nWe need transactions\./);
  });

  it('round-trips through renderRecord unchanged', () => {
    const r = parseRecord(SAMPLE, '0003-use-postgresql-for-persistence.md');
    assert.equal(renderRecord(r), SAMPLE);
  });

  it('keeps unrecognised status lines instead of dropping them', () => {
    const text = SAMPLE.replace('Accepted\n', 'Accepted\n\nReviewed by the platform guild\n');
    const r = parseRecord(text, 'x.md');
    assert.deepEqual(r.statusNotes, ['Reviewed by the platform guild']);
    assert.match(renderRecord(r), /Reviewed by the platform guild/);
  });

  it('handles Windows line endings', () => {
    const r = parseRecord(SAMPLE.replace(/\n/g, '\r\n'), 'x.md');
    assert.equal(r.title, 'Use PostgreSQL for persistence');
  });

  for (const [why, text] of [
    ['missing title', 'Date: 2026-01-01\n\n## Status\n\nAccepted\n'],
    ['missing status section', '# 1. A\n\nDate: 2026-01-01\n'],
    ['missing date', '# 1. A\n\n## Status\n\nAccepted\n'],
    ['empty status', '# 1. A\n\nDate: 2026-01-01\n\n## Status\n\n## Context\n'],
  ]) {
    it(`rejects a record with ${why}, naming the file`, () => {
      assert.throws(() => parseRecord(text, 'bad.md'), (err) => err instanceof RecordFormatError && /^bad\.md: /.test(err.message));
    });
  }
});

describe('record values', () => {
  const base = createRecord({ number: 2, title: 'Use Kafka', date: '2026-12-25', status: 'Proposed' });
  const other = createRecord({ number: 1, title: 'Use RabbitMQ', date: '2026-12-01', status: 'Accepted' });

  it('are immutable', () => {
    assert.ok(Object.isFrozen(base));
    assert.throws(() => {
      base.links.push({});
    }, TypeError);
  });

  it('withStatus returns a new record', () => {
    const accepted = withStatus(base, 'accepted');
    assert.equal(accepted.status, 'Accepted');
    assert.equal(base.status, 'Proposed');
  });

  it('withLink is idempotent', () => {
    const once = withLink(base, 'Supersedes', other);
    const twice = withLink(once, 'Supersedes', other);
    assert.equal(twice, once);
    assert.equal(once.links.length, 1);
  });

  it('requires a title and a positive number', () => {
    assert.throws(() => createRecord({ number: 0, title: 'x', date: 'd', status: 'Proposed' }), UsageError);
    assert.throws(() => createRecord({ number: 1, title: '  ', date: 'd', status: 'Proposed' }), UsageError);
  });
});
