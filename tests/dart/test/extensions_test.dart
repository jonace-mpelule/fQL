import 'package:cloud_firestore/cloud_firestore.dart';
import 'package:fake_cloud_firestore/fake_cloud_firestore.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:fql_example/data/fql/fql.dart';

void main() {
  Map<String, dynamic> stored() => {
    'ownerId': 'alice',
    'info': {'title': 'Room'},
    'state': 'open',
    'tags': ['one'],
    'history': [
      {'title': 'Earlier'},
    ],
    'count': 0,
    'createdAt': Timestamp(0, 0),
    'updatedAt': Timestamp(0, 0),
  };
  test(
    'enums, objects and typed lists decode strictly and retain immutable values',
    () {
      final value = Conversation.decode('c', stored());
      expect(value.state, ConversationState.open);
      expect(value.info.title, 'Room');
      expect(value.history!.single.title, 'Earlier');
      expect(() => value.tags!.add('mutate'), throwsUnsupportedError);
      expect(value.toMap()['state'], 'open');
      final object = ConversationInfo.create()
          .setTitle('Typed')
          .setDescription(null)
          .build();
      expect(object.hasDescription, true);
      expect(
        () => ConversationInfo.create().setTitle('').build(),
        throwsA(isA<FqlError>()),
      );
      for (final extra in [
        <String, dynamic>{'state': 'unknown'},
        {
          'info': {'title': 'Room', 'extra': true},
        },
        {
          'tags': [1],
        },
        {'tags': List.filled(9, 'too many')},
        {
          'history': [
            {'title': 1},
          ],
        },
      ]) {
        expect(
          () => Conversation.decode('c', {...stored(), ...extra}),
          throwsA(isA<FqlError>()),
        );
      }
    },
  );
  test(
    'pending server timestamps are explicit and cannot masquerade as confirmed data',
    () {
      final data = {...stored(), 'createdAt': null, 'updatedAt': null};
      expect(() => Conversation.decode('c', data), throwsA(isA<FqlError>()));
      final pending = Conversation.decode('c', data, hasPendingWrites: true);
      expect(pending.createdAt.isPending, true);
      expect(pending.createdAt.value, null);
      expect(() => pending.toMap(), throwsA(isA<FqlError>()));
      expect(Conversation.decode('c', stored()).createdAt.isPending, false);
    },
  );
  test('nested updates and transforms preserve sibling fields', () async {
    final db = FqlClient(FakeFirebaseFirestore());
    final created = await db.conversations
        .create()
        .setOwnerId('alice')
        .setInfo(ConversationInfo.create().setTitle('Keep').build())
        .save();
    final update = db.conversations.update(created.id);
    await update.set_info_description(null).increment_count(2).arrayUnion_tags([
      'one',
    ]).save();
    final snapshot = await db.conversations.get(created.id);
    expect(snapshot.data.info.title, 'Keep');
    expect(snapshot.data.info.hasDescription, true);
    expect(snapshot.data.info.description, null);
    expect(snapshot.data.count, 2);
    expect(snapshot.data.tags, ['one']);
    expect(
      () => db.conversations
          .update(created.id)
          .setInfo(ConversationInfo.create().setTitle('Other').build())
          .remove_info_description()
          .operation(),
      throwsA(isA<FqlError>()),
    );
  });

  test('subcollection repositories isolate parents and group paths', () async {
    final db = FqlClient(FakeFirebaseFirestore());
    await db.users.create(id: 'alice').setName('Alice').save();
    for (final parent in ['first', 'second']) {
      await db
          .replies(parent)
          .create(id: 'same')
          .setOwnerId('alice')
          .setBody(parent)
          .setAuthor(db.users.ref('alice'))
          .save();
    }
    final first = await db.replies('first').get('same');
    expect(first.data.body, 'first');
    expect((await db.users.resolve(first.data.author!)).data.name, 'Alice');
    expect(first.documentPaths, ['messages/first/replies/same']);
    final group = await db
        .replies_group()
        .where(ReplyFields.ownerId.eq('alice'))
        .all();
    expect(group.documentPaths.toSet(), {
      'messages/first/replies/same',
      'messages/second/replies/same',
    });
  });

  test('prepared batches validate, capture IDs and cannot be reused', () async {
    final db = FqlClient(FakeFirebaseFirestore());
    final first = db.users.create().setName('First').operation();
    final second = db.users.create().setName('Second').operation();
    final batch = db.batch();
    batch.add(first);
    batch.add(second);
    await batch.commit();
    expect((await db.users.get(first.id)).data.name, 'First');
    await expectLater(batch.commit(), throwsA(isA<FqlError>()));
    expect(() => db.batch().add(first), throwsA(isA<FqlError>()));
    expect(
      () => db.batch().add(
        db.users.create(id: 'fixed').setName('Fixed').operation(),
      ),
      throwsA(isA<FqlError>()),
    );
    expect(() => db.users.create().operation(), throwsA(isA<FqlError>()));
  });
  test(
    'typed transaction reads, updates and create-only checks share one atomic unit',
    () async {
      final db = FqlClient(FakeFirebaseFirestore());
      await db.users.create(id: 'alice').setName('Before').save();
      final result = await db.transaction((tx) async {
        final before = await tx.get(db.users, 'alice');
        tx.add(db.users.update('alice').setName('After').operation());
        tx.add(db.users.create(id: 'bob').setName('Bob').operation());
        return before.data.name;
      });
      expect(result, 'Before');
      expect((await db.users.get('alice')).data.name, 'After');
      await expectLater(
        db.transaction((tx) async {
          tx.add(db.users.create(id: 'bob').setName('Duplicate').operation());
        }),
        throwsA(
          isA<FqlError>().having((e) => e.code, 'code', 'already-exists'),
        ),
      );
    },
  );
  test(
    'post-commit timestamp resolution errors identify an already committed write',
    () async {
      final sdk = FakeFirebaseFirestore(
        securityRules:
            "rules_version = '2'; service cloud.firestore { match /databases/{database}/documents { match /{document=**} { allow write: if true; allow read: if false; } } }",
      );
      final db = FqlClient(sdk);
      await expectLater(
        db.conversations
            .create()
            .setOwnerId('alice')
            .setInfo(ConversationInfo.create().setTitle('Committed').build())
            .save(),
        throwsA(
          isA<FqlError>()
              .having((e) => e.code, 'code', 'read-after-write')
              .having((e) => e.documentId, 'documentId', isNotNull),
        ),
      );
    },
  );
}
