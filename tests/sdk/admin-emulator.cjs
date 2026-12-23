const assert = require('node:assert/strict');
const { initializeApp, deleteApp } = require('firebase-admin/app');
const { getFirestore, Timestamp } = require('firebase-admin/firestore');
const { FqlClient, Message, User } = require(process.argv[2]);

async function main() {
  assert.ok(process.env.FIRESTORE_EMULATOR_HOST, 'Firestore emulator is required');
  const app = initializeApp({ projectId: 'demo-fql' });
  try {
    const firestore = getFirestore(app);
    const client = new FqlClient(firestore, ({ actor, path }) =>
      actor === 'allowed' && path !== 'users/blocked');
    const first = User.decode('admin-test', { name: 'First', active: true, status: 'active' });
    const blocked = User.decode('blocked', { name: 'Blocked', active: true, status: 'active' });
    await assert.rejects(client.commit('allowed', client.users.create(first), client.users.create(blocked)),
      e => e.code === 'permission');
    assert.equal((await firestore.doc('users/admin-test').get()).exists, false);
    await client.commit('allowed', client.users.create(first));
    assert.equal((await client.users.get('allowed', first.id)).name, 'First');
    await assert.rejects(client.users.get('denied', first.id), e => e.code === 'permission');
    const message = Message.decode('cascade-test', {
      ownerId: 'admin-test', body: 'Parent', createdAt: new Timestamp(1700000000, 0), priority: 0,
    });
    await client.commit('allowed', client.messages.create(message));
    const childRef = firestore.doc('messages/cascade-test/replies/child');
    await childRef.set({ ownerId: 'admin-test', body: 'Child' });
    await client.delete_messages_with_children('allowed', message.id);
    assert.equal((await childRef.get()).exists, false);
    assert.equal(await client.messages.get('allowed', message.id), undefined);
    await client.commit('allowed', client.users.delete(first.id));
    console.log('Admin authorization, transaction rollback, and cascade passed');
  } finally {
    await deleteApp(app);
  }
}

main().catch(err => { console.error(err); process.exitCode = 1; });
