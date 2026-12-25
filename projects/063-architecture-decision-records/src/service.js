/**
 * Application service: the use cases (create, link, supersede, change status,
 * list) expressed over the repository. All rules about how records relate to
 * each other live here; the CLI is a thin translation layer on top.
 */

import {
  SUPERSEDED_BY,
  SUPERSEDES,
  createRecord,
  normalizeStatus,
  withLink,
  withStatus,
} from './record.js';
import { InvariantError, UsageError } from './errors.js';

/** @param {Date} date */
export function formatDate(date) {
  const pad = (n) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** A record may be superseded once; re-applying the same supersession is allowed (idempotent). */
function assertNotSuperseded(older, byNumber) {
  const existing = older.links.find((l) => l.verb === SUPERSEDED_BY);
  if (existing && existing.target !== byNumber) {
    throw new InvariantError(`ADR ${older.number} is already superseded by ADR ${existing.target}`);
  }
}

export class AdrService {
  /**
   * @param {{ repository: import('./repository.js').AdrRepository, template: string, clock?: () => Date }} deps
   */
  constructor({ repository, template, clock = () => new Date() }) {
    this.repository = repository;
    this.template = template;
    this.clock = clock;
  }

  /**
   * Create a new record, optionally superseding and linking to existing ones.
   * Every referenced record is loaded before anything is written, so a bad
   * number fails the whole command instead of leaving a half-linked record.
   *
   * @param {string} title
   * @param {{ status?: string, supersedes?: number[], links?: {verb: string, target: number, reverseVerb: string}[], body?: string }} [options]
   */
  async create(title, { status = 'Proposed', supersedes = [], links = [], body } = {}) {
    const normalizedStatus = normalizeStatus(status);
    const [superseded] = await Promise.all([
      Promise.all(supersedes.map((n) => this.repository.get(n))),
      Promise.all(links.map((l) => this.repository.get(l.target))),
    ]);
    for (const older of superseded) assertNotSuperseded(older);

    const record = createRecord({
      number: await this.repository.nextNumber(),
      title,
      date: formatDate(this.clock()),
      status: normalizedStatus,
      body: (body ?? this.template).trimEnd(),
    });
    const location = await this.repository.save(record);

    for (const old of supersedes) await this.supersede(record.number, old);
    for (const l of links) await this.link(record.number, l.verb, l.target, l.reverseVerb);
    return { record: await this.repository.get(record.number), location };
  }

  /**
   * Add a link in both directions, e.g. 5 "Amends" 2 / 2 "Amended by" 5.
   * Links are stored on both records so each file is readable on its own.
   */
  async link(sourceNumber, verb, targetNumber, reverseVerb) {
    if (!verb?.trim() || !reverseVerb?.trim()) throw new UsageError('A link needs a verb and a reverse verb');
    if (sourceNumber === targetNumber) throw new InvariantError(`ADR ${sourceNumber} cannot link to itself`);
    const [source, target] = await Promise.all([
      this.repository.get(sourceNumber),
      this.repository.get(targetNumber),
    ]);
    const updatedSource = withLink(source, verb, target);
    const updatedTarget = withLink(target, reverseVerb, updatedSource);
    await this.repository.save(updatedSource);
    await this.repository.save(updatedTarget);
    return { source: updatedSource, target: updatedTarget };
  }

  /**
   * Mark `oldNumber` as superseded by `newNumber`. A record can only be
   * superseded once (the decision history must stay a chain, not a fork) and
   * a decision cannot supersede one that already superseded it.
   */
  async supersede(newNumber, oldNumber) {
    if (newNumber === oldNumber) throw new InvariantError(`ADR ${newNumber} cannot supersede itself`);
    const [newer, older] = await Promise.all([this.repository.get(newNumber), this.repository.get(oldNumber)]);

    assertNotSuperseded(older, newNumber);
    if (newer.links.some((l) => l.verb === SUPERSEDED_BY && l.target === oldNumber)) {
      throw new InvariantError(`ADR ${oldNumber} supersedes ADR ${newNumber}; the reverse would create a cycle`);
    }

    const updatedNewer = withLink(newer, SUPERSEDES, older);
    const updatedOlder = withLink(withStatus(older, 'Superseded'), SUPERSEDED_BY, updatedNewer);
    await this.repository.save(updatedNewer);
    await this.repository.save(updatedOlder);
    return { newer: updatedNewer, older: updatedOlder };
  }

  /**
   * Change a record's status. "Superseded" is refused here because it only
   * makes sense together with the record that replaces it: use supersede().
   */
  async setStatus(number, status) {
    const normalized = normalizeStatus(status);
    if (normalized === 'Superseded') {
      throw new InvariantError('Use "adr supersede <new> <old>" so the replacing record is linked');
    }
    const record = await this.repository.get(number);
    if (record.status === 'Superseded') {
      throw new InvariantError(`ADR ${number} is superseded; create a new record instead of reviving it`);
    }
    const updated = withStatus(record, normalized);
    await this.repository.save(updated);
    return updated;
  }

  /** @param {{ status?: string }} [filter] */
  async list({ status } = {}) {
    const records = await this.repository.all();
    if (!status) return records;
    const wanted = normalizeStatus(status);
    return records.filter((r) => r.status === wanted);
  }
}
