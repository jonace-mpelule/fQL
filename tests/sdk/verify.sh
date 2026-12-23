#!/bin/sh
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
sdk="$repo/tests/sdk"
scratch=$(mktemp -d "$sdk/.verify.XXXXXX")
trap 'rm -rf "$scratch"' EXIT HUP INT TERM

cd "$repo"
make build
for target in react-native typescript-admin; do
    project="$scratch/$target"
    bin/fql init --target "$target" --project "$project"
    cp tests/typescript/fQL/schemas/*.fQL tests/typescript/fQL/schemas/*.fql "$project/fQL/schemas/"
    bin/fql generate --project "$project"
    bin/fql generate --project "$project" --check
    node_modules/.bin/tsc --strict --noUncheckedIndexedAccess --declaration --skipLibCheck \
      --module nodenext --target es2022 "$project/src/data/fql/fql.ts"
done

if [ "${1:-}" = "--emulator" ]; then
    export FQL_ADMIN_GENERATED="$scratch/typescript-admin/src/data/fql/fql.js"
    export FQL_VERIFICATION_ROOT="$repo"
    node_modules/.bin/firebase emulators:exec --project demo-fql --only firestore --config firebase.json \
      'node tests/sdk/admin-emulator.cjs "$FQL_ADMIN_GENERATED" && node tests/sdk/migration-emulator.cjs "$FQL_VERIFICATION_ROOT/bin/fql" examples/flutter'
fi
