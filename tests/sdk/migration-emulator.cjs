const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { mkdtemp, rm, writeFile } = require('node:fs/promises');
const { tmpdir } = require('node:os');
const { join } = require('node:path');
const { initializeApp, deleteApp } = require('firebase-admin/app');
const { getFirestore } = require('firebase-admin/firestore');

async function main() {
  const emulator = process.env.FIRESTORE_EMULATOR_HOST;
  assert.ok(emulator, 'Firestore emulator is required');
  const [binary, project] = process.argv.slice(2);
  const app = initializeApp({ projectId: 'demo-fql' });
  const temp = await mkdtemp(join(tmpdir(), 'fql-migrate-'));
  try {
    const ref = getFirestore(app).doc('users/migration-test');
    await ref.set({ name: 'Before', active: true, status: 'active', obsolete: true });
    const doc = await ref.get();
    const time = doc.updateTime;
    const version = new Date(time.seconds * 1000).toISOString().slice(0, -5) +
      '.' + String(time.nanoseconds).padStart(9, '0') + 'Z';
    const plan = join(temp, 'plan.json');
    await writeFile(plan, JSON.stringify({ project: 'demo-fql', edits: [{
      model: 'User', id: ref.id, updateTime: version,
      set: { name: { stringValue: 'After' } }, remove: ['obsolete'],
    }] }));
    const run = (...flags) => new Promise((resolve, reject) => {
      const child = spawn(binary, ['migrate', '--project', project, '--emulator', emulator,
        '--plan', plan, '--json', ...flags]);
      let out = '', err = '';
      child.stdout.on('data', data => out += data);
      child.stderr.on('data', data => err += data);
      child.on('error', reject);
      child.on('close', code => {
        try { resolve({ code, report: JSON.parse(out) }); }
        catch { reject(new Error('Missing CLI report: ' + err)); }
      });
    });
    const preview = await run();
    assert.equal(preview.code, 0, JSON.stringify(preview.report));
    assert.equal(preview.report.stats.documents_validated, 1);
    assert.equal((await ref.get()).data().name, 'Before');
    const apply = await run('--apply');
    assert.equal(apply.code, 0, JSON.stringify(apply.report));
    assert.equal(apply.report.stats.documents_applied, 1);
    assert.deepEqual((await ref.get()).data(), { name: 'After', active: true, status: 'active' });
    assert.equal((await run('--apply')).code, 1);
    await ref.delete();
    console.log('Migration preview, guarded apply, and stale retry passed');
  } finally {
    await rm(temp, { recursive: true, force: true });
    await deleteApp(app);
  }
}

main().catch(err => { console.error(err); process.exitCode = 1; });
