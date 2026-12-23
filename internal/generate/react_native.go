package generate

import (
	"strings"

	"github.com/jonace-mpelule/fQL/internal/schema"
)

// ReactNative targets the native SDK while sharing the TypeScript models,
// validation, operations, and query semantics.
func ReactNative(s schema.Schema) []byte {
	runtime := strings.ReplaceAll(typescriptRuntime, "'firebase/firestore'", "'@react-native-firebase/firestore'")
	start := strings.Index(runtime, "import type {")
	end := strings.Index(runtime, "export { Timestamp };")
	runtime = runtime[:start] + `import type { FirebaseFirestoreTypes } from '@react-native-firebase/firestore';
type _Firestore = FirebaseFirestoreTypes.Module;
type _DocumentSnapshot = FirebaseFirestoreTypes.DocumentSnapshot;
type _QuerySnapshot = FirebaseFirestoreTypes.QuerySnapshot;
type _DocumentReference = FirebaseFirestoreTypes.DocumentReference;
type _Transaction = FirebaseFirestoreTypes.Transaction;
type _Unsubscribe = () => void;
type _QueryConstraint = ReturnType<typeof _where | typeof _orderBy | typeof _startAfter | typeof _limit>;
` + runtime[end:]
	runtime = strings.ReplaceAll(runtime, "onSnapshot as _onSnapshot, ", "")
	runtime = strings.ReplaceAll(runtime, "_onSnapshot(this.reference(id),", "this.reference(id).onSnapshot(")
	runtime = strings.ReplaceAll(runtime, "_onSnapshot(this.build(),", "this.build().onSnapshot(")
	runtime = strings.ReplaceAll(runtime, "doc.data({ serverTimestamps: 'none' })", "doc.data()!")
	runtime = strings.ReplaceAll(runtime, "private build() {", "private build(): FirebaseFirestoreTypes.Query {")
	runtime = strings.ReplaceAll(runtime, "...clauses);", "...clauses as Parameters<typeof _query> extends [unknown, ...infer C] ? C : never);")
	runtime = strings.ReplaceAll(runtime, "String(error.code) : ''", "String(error.code).replace(/^firestore\\//, '') : ''")
	return typescript(s, runtime)
}
