package generate

import (
	"fmt"
	"strings"

	"github.com/jonace-mpelule/fQL/internal/schema"
)

// Field identifiers contain no underscores, so path methods cannot collide
// with each other or with the existing setters.
func writeUpdateMethods(b *strings.Builder, fields []schema.Field, name string, ts bool) {
	method := func(operation, path, kind, typ, value string) {
		methodName := operation + "_" + strings.ReplaceAll(path, ".", "_")
		arg := ""
		if typ != "" {
			if ts {
				arg = "value: " + typ
			} else {
				arg = typ + " value"
			}
		}
		if kind != "" {
			if ts {
				value = "new _Transform(" + quoted(kind) + ", " + value + ")"
			} else {
				value = "_Transform(" + dartString(kind) + ", " + value + ")"
			}
		}
		if ts {
			fmt.Fprintf(b, "  %s(%s): this { this.values[%s] = %s; return this; }\n", methodName, arg, quoted(path), value)
		} else {
			fmt.Fprintf(b, "  %s %s(%s) { _values[%s] = %s; return this; }\n", name, methodName, arg, dartString(path), value)
		}
	}
	var visit func([]schema.Field, string)
	visit = func(fields []schema.Field, prefix string) {
		for _, f := range fields {
			if f.Immutable || f.Server != "" {
				continue
			}
			path := prefix + f.Name
			typ := dartType(f)
			if ts {
				typ = tsType(f)
			}
			if prefix != "" {
				scalar := typ
				if f.Nullable {
					if ts {
						scalar += " | null"
					} else {
						scalar += "?"
					}
				}
				method("set", path, "", scalar, "value")
				if f.Optional {
					method("remove", path, "", "", "_removed")
				}
			} else {
				switch f.Type {
				case "int", "float":
					method("increment", path, "increment", typ, "value")
				case "list":
					method("arrayUnion", path, "union", typ, "value")
					method("arrayRemove", path, "remove", typ, "value")
				}
			}
			if len(f.ObjectFields) > 0 {
				visit(f.ObjectFields, path+".")
			}
		}
	}
	visit(fields, "")
}
