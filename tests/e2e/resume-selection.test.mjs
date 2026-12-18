// An ambiguous prefix must never append the next prompt to whichever file is newest.
import assert from 'node:assert/strict';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { test } from 'node:test';
import { BASE_FLAGS, e2eFixture, jsonLines, runGoon, sessionsDir } from './helpers.mjs';

const A = 'abcd1111-0000-4000-8000-000000000001';
const B = 'abcd2222-0000-4000-8000-000000000002';
async function seed(f, id, cwd) {
  const dir = sessionsDir(f);
  await mkdir(dir, { recursive: true });
  const file = join(dir, id + '.json');
  const updatedAt = '2025-01-01T12:00:00.000Z';
  const text = JSON.stringify({
    version: 1, id, cwd, title: 'Test session', createdAt: updatedAt, updatedAt,
    provider: 'stub', model: 'stub', baseUrl: 'http://localhost/v1',
    messages: [{ role: 'user', content: 'Seed' }], tokens: 0, compactions: 0,
  });
  await writeFile(file, text);
  return { file, text };
}

test('ambiguous resume prefixes fail without changing either session, with or without --cwd', async t => {
  const f = await e2eFixture(t);
  const sessions = [await seed(f, A, f.workspace), await seed(f, B, f.workspace)];
  for (const cwdArgs of [[], ['--cwd', f.workspace]]) {
    const run = await runGoon(t, f, [...BASE_FLAGS, ...cwdArgs, '--resume', 'ABCD', '-p', 'Hello']);
    assert.notEqual(run.code, 0);
    assert.match(run.stderr + run.stdout, /ambiguous/i);
    for (const { file, text } of sessions) assert.equal(await readFile(file, 'utf8'), text);
  }
});

test('resume prefers the one local prefix match, accepts a full uppercase ID and can switch projects', async t => {
  const f = await e2eFixture(t);
  const other = join(f.root, 'other');
  await mkdir(other);
  await seed(f, A, f.workspace);
  await seed(f, B, other);
  for (const [target, expected] of [['ABCD', A], [A.toUpperCase(), A], ['ABCD2', B]]) {
    const run = await runGoon(t, f, [...BASE_FLAGS, '--resume', target, '-p', 'Hello', '--json']);
    assert.equal(run.code, 0, run.stderr + run.stdout);
    assert.equal(jsonLines(run.stdout)[0].id, expected);
  }
});
