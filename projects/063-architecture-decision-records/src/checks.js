/**
 * Consistency checks over the whole decision log, for `adr check` (suitable
 * as a pre-commit hook or CI step). Each check is a small pure function that
 * returns problems; adding a rule means adding one function to CHECKS.
 *
 * @typedef {{ number: number, message: string }} Problem
 * @typedef {(records: readonly import('./record.js').AdrRecord[]) => Problem[]} Check
 */

import { STATUSES, SUPERSEDED_BY, numberFromFileName } from './record.js';

/** @type {Check} */
const uniqueNumbers = (records) => {
  const seen = new Map();
  const problems = [];
  for (const r of records) {
    if (seen.has(r.number)) {
      problems.push({ number: r.number, message: `number also used by ${seen.get(r.number)}` });
    } else {
      seen.set(r.number, r.fileName);
    }
  }
  return problems;
};

/** @type {Check} */
const fileNameMatchesNumber = (records) =>
  records
    .filter((r) => numberFromFileName(r.fileName) !== r.number)
    .map((r) => ({ number: r.number, message: `file ${r.fileName} does not start with its number` }));

/** @type {Check} */
const knownStatus = (records) =>
  records
    .filter((r) => !STATUSES.includes(r.status))
    .map((r) => ({ number: r.number, message: `unknown status "${r.status}"` }));

/** @type {Check} */
const validDate = (records) =>
  records
    .filter((r) => !/^\d{4}-\d{2}-\d{2}$/.test(r.date) || Number.isNaN(Date.parse(r.date)))
    .map((r) => ({ number: r.number, message: `invalid date "${r.date}"` }));

/** @type {Check} */
const linksResolve = (records) => {
  const byNumber = new Map(records.map((r) => [r.number, r]));
  return records.flatMap((r) =>
    r.links.flatMap((l) => {
      const target = byNumber.get(l.target);
      if (!target) return [{ number: r.number, message: `"${l.verb}" points to missing ADR ${l.target}` }];
      if (target.fileName !== l.file) {
        return [{ number: r.number, message: `"${l.verb}" link file ${l.file} should be ${target.fileName}` }];
      }
      return [];
    }),
  );
};

/** @type {Check} */
const linksAreReciprocal = (records) => {
  const byNumber = new Map(records.map((r) => [r.number, r]));
  return records.flatMap((r) =>
    r.links
      .filter((l) => byNumber.has(l.target))
      .filter((l) => !byNumber.get(l.target).links.some((back) => back.target === r.number))
      .map((l) => ({ number: r.number, message: `ADR ${l.target} has no link back for "${l.verb}"` })),
  );
};

/** @type {Check} */
const supersededHasSuccessor = (records) =>
  records.flatMap((r) => {
    const successors = r.links.filter((l) => l.verb === SUPERSEDED_BY);
    if (r.status === 'Superseded' && successors.length === 0) {
      return [{ number: r.number, message: 'status is Superseded but no "Superseded by" link' }];
    }
    if (r.status !== 'Superseded' && successors.length > 0) {
      return [{ number: r.number, message: `has "Superseded by" link but status is ${r.status}` }];
    }
    if (successors.length > 1) {
      return [{ number: r.number, message: 'superseded by more than one record' }];
    }
    return [];
  });

export const CHECKS = Object.freeze([
  uniqueNumbers,
  fileNameMatchesNumber,
  knownStatus,
  validDate,
  linksResolve,
  linksAreReciprocal,
  supersededHasSuccessor,
]);

/** Run every check and return problems ordered by record number. */
export function checkRecords(records, checks = CHECKS) {
  return checks.flatMap((check) => check(records)).sort((a, b) => a.number - b.number);
}
