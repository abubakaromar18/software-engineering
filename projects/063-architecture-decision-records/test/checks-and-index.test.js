import { describe, it } from 'node:test';
import assert from 'node:assert/strict';

import { checkRecords } from '../src/checks.js';
import { renderIndex } from '../src/indexer.js';
import { createRecord } from '../src/record.js';

const rec = (number, title, status, links = [], extra = {}) =>
  createRecord({ number, title, date: '2026-12-25', status, links, ...extra });
const link = (verb, target, title) => ({ verb, target, title, file: `000${target}-${title.toLowerCase().replace(/ /g, '-')}.md` });

const healthy = [
  rec(1, 'Use MySQL', 'Superseded', [link('Superseded by', 2, 'Use PostgreSQL')]),
  rec(2, 'Use PostgreSQL', 'Accepted', [link('Supersedes', 1, 'Use MySQL'), link('Amended by', 3, 'Add replicas')]),
  rec(3, 'Add replicas', 'Proposed', [link('Amends', 2, 'Use PostgreSQL')]),
];

describe('checkRecords', () => {
  it('finds nothing wrong with a consistent log', () => {
    assert.deepEqual(checkRecords(healthy), []);
  });

  it('reports each kind of inconsistency', () => {
    const broken = [
      rec(1, 'Use MySQL', 'Superseded'),
      rec(2, 'Use PostgreSQL', 'Accepted', [link('Supersedes', 1, 'Use MySQL'), link('Relates to', 9, 'Ghost')]),
      rec(3, 'Odd', 'Maybe', [link('Superseded by', 2, 'Use PostgreSQL')], { date: '2026-13-45' }),
      rec(3, 'Dup', 'Accepted', [], { fileName: '0004-dup.md' }),
    ];
    const messages = checkRecords(broken).map((p) => `${p.number}: ${p.message}`);
    assert.deepEqual(messages, [
      '1: status is Superseded but no "Superseded by" link',
      '2: "Relates to" points to missing ADR 9',
      '2: ADR 1 has no link back for "Supersedes"',
      '3: number also used by 0003-odd.md',
      '3: file 0004-dup.md does not start with its number',
      '3: unknown status "Maybe"',
      '3: invalid date "2026-13-45"',
      '3: ADR 2 has no link back for "Superseded by"',
      '3: has "Superseded by" link but status is Maybe',
    ]);
  });

  it('reports a link whose file name is stale after a rename', () => {
    const records = [
      rec(1, 'A', 'Accepted', [{ verb: 'Relates to', target: 2, title: 'B', file: '0002-old-name.md' }]),
      rec(2, 'B', 'Accepted', [link('Related to', 1, 'A')]),
    ];
    assert.deepEqual(checkRecords(records), [{ number: 1, message: '"Relates to" link file 0002-old-name.md should be 0002-b.md' }]);
  });
});

describe('renderIndex', () => {
  it('renders a table, a Mermaid graph of newer->older edges and a summary', () => {
    const md = renderIndex(healthy);
    assert.match(md, /\| 1 \| \[Use MySQL\]\(0001-use-mysql\.md\) \| Superseded \| 2026-12-25 \|/);
    assert.match(md, /adr2 -->\|Supersedes\| adr1/);
    assert.match(md, /adr3 -->\|Amends\| adr2/);
    assert.doesNotMatch(md, /Superseded by\|/, 'reverse edges are not drawn twice');
    assert.match(md, /style adr1 stroke-dasharray/);
    assert.match(md, /3 decisions: 1 superseded, 1 accepted, 1 proposed\./);
  });

  it('escapes characters that would break Markdown tables or Mermaid labels', () => {
    const md = renderIndex([rec(1, 'Pick "A | B"', 'Accepted'), rec(2, 'X', 'Accepted', [link('Relates to', 1, 'Pick')])]);
    assert.match(md, /\[Pick "A \\\| B"\]/);
    assert.match(md, /adr1\["1\. Pick #quot;A \| B#quot;"\]/);
  });

  it('says so when there are no records', () => {
    assert.match(renderIndex([]), /No decisions recorded yet/);
  });

  it('is deterministic', () => {
    assert.equal(renderIndex(healthy), renderIndex(healthy));
  });
});
