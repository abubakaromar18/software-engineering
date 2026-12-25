/**
 * The ADR domain model: a pure, immutable representation of one decision record
 * plus its Markdown parser and renderer. Nothing in this module touches the
 * file system, so it is trivially unit-testable.
 *
 * On-disk format (compatible with the widely used adr-tools layout):
 *
 *   # 3. Use PostgreSQL for persistence
 *
 *   Date: 2026-12-25
 *
 *   ## Status
 *
 *   Accepted
 *
 *   Supersedes [1. Use MySQL](0001-use-mysql.md)
 *
 *   ## Context
 *   ...
 *
 * Everything after the Status section is the free-form body and is preserved
 * byte-for-byte, so the tool never rewrites the prose people wrote.
 */

import { RecordFormatError, UsageError } from './errors.js';

export const STATUSES = Object.freeze(['Proposed', 'Accepted', 'Rejected', 'Deprecated', 'Superseded']);

export const SUPERSEDES = 'Supersedes';
export const SUPERSEDED_BY = 'Superseded by';

const TITLE_LINE = /^#\s+(\d+)\.\s+(.+?)\s*$/;
const DATE_LINE = /^Date:\s*(\S+)\s*$/;
const STATUS_HEADING = /^##\s+Status\s*$/;
const ANY_H2 = /^##\s+/;
const LINK_LINE = /^(.+?)\s+\[(\d+)\.\s+(.+?)\]\((.+?)\)\s*$/;
const FILE_NAME = /^(\d{4})-[a-z0-9-]+\.md$/;

/**
 * Turn a title into a file-system-safe slug: lowercase ASCII words joined by dashes.
 * @param {string} title
 */
export function slugify(title) {
  const slug = title
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '') // strip combining accents: "Café" -> "Cafe"
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'untitled';
}

/** @param {number} number */
export function padNumber(number) {
  return String(number).padStart(4, '0');
}

/** @param {number} number @param {string} title */
export function fileNameFor(number, title) {
  return `${padNumber(number)}-${slugify(title)}.md`;
}

/** True when a directory entry looks like an ADR file (and not, say, the generated index). */
export function isRecordFileName(name) {
  return FILE_NAME.test(name);
}

/** The number encoded in a record file name's prefix, or null. */
export function numberFromFileName(name) {
  const match = FILE_NAME.exec(name);
  return match ? Number(match[1]) : null;
}

/**
 * Validate and normalise a status, case-insensitively ("accepted" -> "Accepted").
 * @param {string} status
 */
export function normalizeStatus(status) {
  const found = STATUSES.find((s) => s.toLowerCase() === String(status).trim().toLowerCase());
  if (!found) {
    throw new UsageError(`Unknown status "${status}". Expected one of: ${STATUSES.join(', ')}`);
  }
  return found;
}

/**
 * @typedef {{ verb: string, target: number, title: string, file: string }} Link
 * @typedef {{
 *   number: number, title: string, date: string, status: string,
 *   links: readonly Link[], statusNotes: readonly string[], body: string, fileName: string
 * }} AdrRecord
 */

/**
 * Create a record value. Links and notes are frozen so a record can be shared safely.
 * @param {Omit<AdrRecord, 'fileName'|'links'|'statusNotes'> & Partial<AdrRecord>} fields
 * @returns {AdrRecord}
 */
export function createRecord({ number, title, date, status, links = [], statusNotes = [], body = '', fileName }) {
  if (!Number.isInteger(number) || number < 1) throw new UsageError(`Invalid ADR number: ${number}`);
  if (!title || !title.trim()) throw new UsageError('An ADR needs a title');
  return Object.freeze({
    number,
    title: title.trim(),
    date,
    status,
    links: Object.freeze(links.map((l) => Object.freeze({ ...l }))),
    statusNotes: Object.freeze([...statusNotes]),
    body,
    fileName: fileName ?? fileNameFor(number, title),
  });
}

/** Return a copy of the record with a new status. */
export function withStatus(record, status) {
  return createRecord({ ...record, status: normalizeStatus(status) });
}

/**
 * Return a copy of the record with an extra link to `target`.
 * Adding an identical link twice is a no-op, which makes link commands idempotent.
 * @param {AdrRecord} record @param {string} verb @param {AdrRecord} target
 */
export function withLink(record, verb, target) {
  const link = { verb: verb.trim(), target: target.number, title: target.title, file: target.fileName };
  const duplicate = record.links.some((l) => l.verb === link.verb && l.target === link.target);
  if (duplicate) return record;
  return createRecord({ ...record, links: [...record.links, link] });
}

/**
 * Parse an ADR Markdown document.
 * @param {string} text
 * @param {string} fileName used for error messages and to keep the original name on save
 * @returns {AdrRecord}
 */
export function parseRecord(text, fileName) {
  const lines = text.replace(/\r\n/g, '\n').split('\n');
  const fail = (why) => {
    throw new RecordFormatError(`${fileName}: ${why}`);
  };

  const titleIndex = lines.findIndex((l) => l.trim() !== '');
  const titleMatch = titleIndex >= 0 ? TITLE_LINE.exec(lines[titleIndex]) : null;
  if (!titleMatch) fail('first line must be a heading like "# 1. Title"');

  const statusIndex = lines.findIndex((l) => STATUS_HEADING.test(l));
  if (statusIndex < 0) fail('missing "## Status" section');

  const header = lines.slice(titleIndex + 1, statusIndex);
  const dateLine = header.map((l) => DATE_LINE.exec(l)).find(Boolean);
  if (!dateLine) fail('missing "Date: YYYY-MM-DD" line before the Status section');

  let bodyIndex = lines.findIndex((l, i) => i > statusIndex && ANY_H2.test(l));
  if (bodyIndex < 0) bodyIndex = lines.length;
  const statusLines = lines.slice(statusIndex + 1, bodyIndex).map((l) => l.trim()).filter(Boolean);
  if (statusLines.length === 0) fail('Status section is empty');

  const [statusText, ...rest] = statusLines;
  const links = [];
  const statusNotes = [];
  for (const line of rest) {
    const m = LINK_LINE.exec(line);
    if (m) links.push({ verb: m[1], target: Number(m[2]), title: m[3], file: m[4] });
    else statusNotes.push(line); // unrecognised lines are kept, never silently dropped
  }

  return createRecord({
    number: Number(titleMatch[1]),
    title: titleMatch[2],
    date: dateLine[1],
    status: statusText,
    links,
    statusNotes,
    body: lines.slice(bodyIndex).join('\n').trimEnd(),
    fileName,
  });
}

/**
 * Render a record back to Markdown. parseRecord(renderRecord(r)) is equivalent to r.
 * @param {AdrRecord} record
 */
export function renderRecord(record) {
  const parts = [
    `# ${record.number}. ${record.title}`,
    `Date: ${record.date}`,
    '## Status',
    record.status,
  ];
  if (record.links.length > 0) {
    parts.push(record.links.map((l) => `${l.verb} [${l.target}. ${l.title}](${l.file})`).join('\n'));
  }
  if (record.statusNotes.length > 0) parts.push(record.statusNotes.join('\n'));
  if (record.body) parts.push(record.body);
  return `${parts.join('\n\n')}\n`;
}
