package clientgents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const typedIDsSDL = `
interface Node { id: ID! }
type User implements Node { id: ID! name: String! }
type Todo implements Node { id: ID! ownerId: ID! tagIds: [ID!]! reviewerId: ID externalId: String! ref: ID! }
input TodoFilter { ownerId: ID tagIds: [ID!] text: String }
type Query {
  todo(id: ID!): Todo!
  todos(ids: [ID!]!, filter: TodoFilter): [Todo!]!
  user(id: ID!): User!
  node(id: ID!): Node
  latestTodoId: ID
}
type Mutation { assign(todoId: ID!, ownerId: ID, version: Int!): Todo! }
`

const typedIDsConfig = `{
  "typedIds": {
    "strict": true,
    "types": {
      "TodoId": ["Todo.id", "todoId", "Query.todo.id", "Query.todos.ids", "Query.latestTodoId"],
      "UserId": ["User.id", "Query.user.id", "ownerId", "reviewerId"],
      "TagId": ["tagIds"],
      "ExternalId": ["Todo.externalId"],
      "Version": ["Mutation.assign.version"],
    },
    "untyped": ["Node.id", "Query.node.id", "ref"],
  },
}`

// TestGenerateTypedIDs pins what each kind of position renders: a field, a
// list, a nullable, an argument, an input field, a scalar return, and a
// scalar other than ID. The SDK must compile under every module setup.
func TestGenerateTypedIDs(t *testing.T) {
	sdk := generateSDK(t, typedIDsSDL, typedIDsConfig)

	mustContain(t, read(t, sdk, "scalars/index.ts"), "scalars",
		`export type TodoId = string & { readonly "id type": "TodoId" };`,
		`export const TodoId = (value: string): TodoId => value as TodoId;`,
		`export type Version = number & { readonly "id type": "Version" };`,
		"export type ID = string;")
	types := read(t, sdk, "types/index.ts")
	mustContain(t, types, "types",
		`import type { ExternalId, TagId, TodoId, UserId } from "../scalars/index.js";`,
		"export interface Node {\n  id: string;",
		"  id: TodoId;\n  ownerId: UserId;\n  tagIds: TagId[];\n  reviewerId?: UserId | null;\n  externalId: ExternalId;\n  ref: string;")
	mustContain(t, read(t, sdk, "fields/todo.ts"), "selector",
		"id(): TodoFields<T & { id: TodoId }>",
		"tagIds(): TodoFields<T & { tagIds: TagId[] }>",
		"reviewerId(): TodoFields<T & { reviewerId: UserId | null }>")
	mustContain(t, read(t, sdk, "inputs/index.ts"), "input",
		"ownerId?: UserId | null;", "tagIds?: TagId[] | null;", "text?: string | null;")
	mustContain(t, read(t, sdk, "queries/todos.ts"), "list argument", "ids(v: TodoId[]): this", `"[ID!]!"`)
	mustContain(t, read(t, sdk, "queries/latest-todo-id.ts"), "scalar return", "Promise<TodoId | null>")
	mustContain(t, read(t, sdk, "mutations/assign.ts"), "mutation arguments",
		"todoId(v: TodoId): this", "ownerId(v: UserId | null): this", "version(v: Version): this")
	mustContain(t, read(t, sdk, "queries/node.ts"), "untyped argument", "id(v: string): this")

	for _, mode := range tsModuleModes {
		t.Run(mode.name, func(t *testing.T) {
			if out, err := runTSCMode(t, sdk, nil, mode); err != nil {
				t.Fatalf("tsc: %v\n%s", err, out)
			}
		})
	}
}

const typedIDsUse = `
import { QueryRoot } from "./sdk/queries";
import { MutationRoot } from "./sdk/mutations";
import { TodoId } from "./sdk/scalars";
import { GraphQLClient } from "gqlkit-ts";
const client = new GraphQLClient("http://localhost");
export async function use() {
  const todo = await new QueryRoot(client).todo().id(TodoId("t1")).select((t) => t.id().ownerId().tagIds()).execute();
  const plain: string = todo.id;
  `

// TestTypedIDsAtTheCallSite pins the point of the feature: an answer's id
// goes where it belongs and anywhere a string goes, and the compiler refuses
// another type's id and a plain string.
func TestTypedIDsAtTheCallSite(t *testing.T) {
	sdk := generateSDK(t, typedIDsSDL, typedIDsConfig)
	use := func(line string) map[string]string {
		return map[string]string{"use.ts": typedIDsUse + line + "\n  return plain;\n}\n"}
	}
	good := `await new MutationRoot(client).assign().todoId(todo.id).ownerId(todo.ownerId).select((t) => t.id()).execute();`
	typecheckSDK(t, sdk, use(good))
	for name, line := range map[string]string{
		"another type's id": strings.Replace(good, "todoId(todo.id)", "todoId(todo.ownerId)", 1),
		"a plain string":    strings.Replace(good, "todoId(todo.id)", `todoId("t1")`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			typecheckSDKFails(t, sdk, use(line), "TS2345")
		})
	}
}

// TestTypedIDsAreSharedByTwoSDKs pins that an id type of the same name in two
// SDKs is one type: an API with a second schema (an admin one) gives two, and
// an app hands ids from one to the other.
func TestTypedIDsAreSharedByTwoSDKs(t *testing.T) {
	first := read(t, generateSDK(t, typedIDsSDL, typedIDsConfig), "scalars/index.ts")
	sdk := generateSDK(t, typedIDsSDL, typedIDsConfig)
	typecheckSDK(t, sdk, map[string]string{
		"other.ts": first,
		"use.ts":   "import { TodoId } from \"./sdk/scalars\";\nimport { TodoId as Other } from \"./other\";\nexport const id: Other = TodoId(\"t1\");\n",
	})
}

// TestTypedIDsAreThePlainValue pins that the types leave nothing at runtime.
func TestTypedIDsAreThePlainValue(t *testing.T) {
	sdk := generateSDK(t, typedIDsSDL, typedIDsConfig)
	typecheckSDK(t, sdk, nil) // writes the tsconfig the script runs with
	out := runSDKScript(t, sdk, "run.ts", `import { TodoId } from "./sdk/scalars";
console.log(JSON.stringify([TodoId("t1"), TodoId("t1") === "t1" as TodoId]));`)
	// tsx may add a deprecation warning of its own.
	if !strings.HasPrefix(out, `["t1",true]`+"\n") {
		t.Errorf("got %s", out)
	}
}

// TestTypedIDsOffChangesNothing pins that a config without typedIds, and an
// empty one, generate the same scalars file.
func TestTypedIDsOffChangesNothing(t *testing.T) {
	want := read(t, generateSDK(t, typedIDsSDL, ""), "scalars/index.ts")
	if got := read(t, generateSDK(t, typedIDsSDL, `{ "typedIds": { "types": {} } }`), "scalars/index.ts"); got != want {
		t.Errorf("an empty typedIds changed the output:\n%s", got)
	}
	assertAbsent(t, want, "id type")
}

// TestTypedIDsConfigErrors pins every refusal, and that strict names each
// position it misses.
func TestTypedIDsConfigErrors(t *testing.T) {
	cases := []struct {
		name, config string
		want         error
		text         string
	}{
		{"unknown bare name", `"types": { "TodoId": ["todoID"] }`, ErrTypedIDUnknown, `"todoID"`},
		{"unknown field", `"types": { "TodoId": ["Todo.idd"] }`, ErrTypedIDUnknown, `"Todo.idd"`},
		{"unknown argument", `"types": { "TodoId": ["Query.todo.key"] }`, ErrTypedIDUnknown, `"Query.todo.key"`},
		{"bare name of a String", `"types": { "ExternalId": ["externalId"] }`, ErrTypedIDUnknown, `"externalId"`},
		{"unknown untyped", `"types": {}, "untyped": ["nope"]`, ErrTypedIDUnknown, `"untyped"`},
		{"listed twice", `"types": { "A": ["Todo.id"], "B": ["Todo.id"] }`, ErrTypedIDDuplicate, "A and B"},
		{"typed and untyped", `"types": { "A": ["Todo.id"] }, "untyped": ["Todo.id"]`, ErrTypedIDDuplicate, "untyped"},
		{"no positions", `"types": { "TodoId": [] }`, ErrTypedIDUnused, `"TodoId"`},
		{"every position has its own key", `"types": { "A": ["ref"], "B": ["Todo.ref"] }`, ErrTypedIDUnused, `A: "ref"`},
		{"lower case", `"types": { "todoId": ["Todo.id"] }`, ErrTypedIDNameInvalid, `"todoId"`},
		{"not an identifier", `"types": { "Todo-Id": ["Todo.id"] }`, ErrTypedIDNameInvalid, `"Todo-Id"`},
		{"a schema type", `"types": { "Todo": ["Todo.id"] }`, ErrTypedIDNameTaken, `"Todo"`},
		{"a selector", `"types": { "TodoFields": ["Todo.id"] }`, ErrTypedIDNameTaken, `"TodoFields"`},
		{"a builder", `"types": { "AssignMutationBuilder": ["Todo.id"] }`, ErrTypedIDNameTaken, "AssignMutationBuilder"},
		{"a generic", `"types": { "T": ["Todo.id"] }`, ErrTypedIDNameTaken, `"T"`},
		{"two scalars", `"types": { "A": ["Todo.id", "Mutation.assign.version"] }`, ErrTypedIDBase, "Mutation.assign.version"},
		{"strict", `"strict": true, "types": { "TodoId": ["Todo.id"] }`, ErrTypedIDMissing, "Query.user.id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := typedIDsNewError(t, `{ "typedIds": { `+c.config+` } }`)
			if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
				t.Errorf("New() = %v, want %v naming %s", err, c.want, c.text)
			}
		})
	}
}

// TestTypedIDsRefuseAnObjectBinding pins that an ID bound to more than plain
// text has no id types: the brand would not describe the value.
func TestTypedIDsRefuseAnObjectBinding(t *testing.T) {
	for name, binding := range map[string]string{
		"a union": `"string | number"`,
		"a codec": `{ "type": "string", "decode": "fromWire", "codecImport": "./codec.js" }`,
	} {
		t.Run(name, func(t *testing.T) {
			err := typedIDsNewError(t, `{ "bindings": { "ID": `+binding+` }, "typedIds": { "types": { "TodoId": ["Todo.id"] } } }`)
			if !errors.Is(err, ErrTypedIDBase) {
				t.Errorf("New() = %v, want %v", err, ErrTypedIDBase)
			}
		})
	}
}

// typedIDsNewError runs New on typedIDsSDL with config and returns its error.
func typedIDsNewError(t *testing.T, config string) error {
	t.Helper()
	dir := t.TempDir()
	schema, cfg := filepath.Join(dir, "schema.graphql"), filepath.Join(dir, "config.jsonc")
	for path, text := range map[string]string{schema: typedIDsSDL, cfg: config} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := New(&Config{SchemaPath: schema, OutputDir: filepath.Join(dir, "out"), ConfigPath: cfg})
	return err
}
