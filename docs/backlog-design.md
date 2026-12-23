# FQL backlog implementation report

| Feature | Implemented scope |
| --- | --- |
| Subcollections | One declared root parent, parent-scoped repositories and policies, parent-bound cursors, and scoped audit |
| Collection-group queries | Opt-in owner-filtered list access, group indexes, and full result paths |
| Nested updates and transforms | Typed nested assignment and removal, overlap detection, native increment and array transforms |
| Relationships | Typed root references, explicit resolution, document-ID uniqueness, atomic required-target checks, and explicit Admin cascade for declared children |
| Backfills and repair | Bounded JSON plans with preview, full resulting-document validation, and atomic apply with update-time preconditions |
| Native Firebase | `react-native` target using the React Native Firebase SDK |
| Trusted backend | `typescript-admin` target with strict codecs, explicit authorization, immutable-field checks, and Admin transactions |
| Editor tooling | VS Code grammar and `fql lsp` with completion, live syntax diagnostics, and saved-project diagnostics |

The [feature contracts](extensions.md) and [TypeScript target guide](typescript.md)
describe each supported subset. In particular, collection-group IDs must be
reserved across the database. Parent references support one level. Uniqueness
uses document identity. Required targets cannot grant client deletes. Admin
cascades are explicit, bounded to 100 documents, and require coordination
with other writers. The backfill runner applies reviewed plans without
inferring migrations.

## Verification

- `make check` covers compiler, CLI, LSP, migration HTTP contracts, build,
  formatting, and generated artifact freshness.
- `make dart-check` analyzes both Dart projects and runs 16 tests with a fake
  Firestore implementation. `npm run test:typescript` compiles generated
  TypeScript and exercises codecs and prepared operations.
- The Firestore emulator exercised scoped CRUD, collection groups, overlapping
  child IDs, denied queries, transforms and post-write constraints, concurrent
  uniqueness, and atomic references. The existing 18 Rules tests passed.
- `tests/sdk/verify.sh --emulator` verifies generated declarations against
  React Native Firebase 23.8.6 and Firebase Admin 13.6.0, plus real emulator
  execution of Admin authorization, rollback, cascade, and guarded migration.

Run the SDK verification locally with the root npm dependencies installed
and Java 21 selected for the emulator:

```sh
npm ci --prefix tests/sdk --legacy-peer-deps --ignore-scripts
sh tests/sdk/verify.sh --emulator
```

Native Android/iOS runtime behavior and the VS Code extension host still
require manual acceptance. Hosted and production behavior remain unverified.
General joins, arbitrary uniqueness keys, recursive hierarchy, automatic
migration planning, custom validators, unbounded containers, plugins,
and visual tooling remain outside this implementation.
