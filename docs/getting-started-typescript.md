# GQLKit — TypeScript SDK Getting Started Guide

GQLKit generates fully typed TypeScript GraphQL client SDKs from a GraphQL schema. The generated SDK uses a **builder pattern** with type-safe field selection — only selected fields appear in the return type. Accessing unselected fields is a compile-time error.


## Prerequisites

- Go 1.25+ (required for code generation)
- Node.js 18+
- A GraphQL API endpoint or `.graphql` schema file


## Table of Contents

- [Step 1: Install the CLI tools](#step-1-install-the-cli-tools)
- [Step 2: Get your GraphQL schema](#step-2-get-your-graphql-schema)
- [Step 3: Install the runtime library](#step-3-install-the-runtime-library)
- [Step 4: Configure scalar type mappings](#step-4-configure-scalar-type-mappings)
- [Step 5: Generate the SDK](#step-5-generate-the-sdk)
- [Step 6: Use the generated SDK](#step-6-use-the-generated-sdk)
- [Examples](#examples)
- [Error Handling](#error-handling)
- [Client Options](#client-options)
- [Guides](#guides)


## Step 1: Install the CLI tools

**Option A — Quick install (macOS / Linux):**

```bash
# Install gqlkit (SDK generator)
curl -sL https://raw.githubusercontent.com/ubgo/gqlkit/main/gqlkit/install.sh | sh

# Install gqlkit-sdl (schema fetcher)
curl -sL https://raw.githubusercontent.com/ubgo/gqlkit/main/gqlkit-sdl/install.sh | sh
```

**Option B — Download from GitHub Releases:**

Go to [Releases](https://github.com/ubgo/gqlkit/releases) and download the binary for your platform.


## Step 2: Get your GraphQL schema

If you already have a `.graphql` schema file, skip this step.

To fetch a schema from a running GraphQL endpoint via introspection:

```bash
gqlkit-sdl fetch \
  --url https://your-api.example.com/graphql \
  --output schema.graphql
```

With authentication:

```bash
gqlkit-sdl fetch \
  --url https://your-api.example.com/graphql \
  --output schema.graphql \
  -H "Authorization: Bearer YOUR_TOKEN"
```


## Step 3: Install the runtime library

```bash
npm install gqlkit-ts
```

This provides the runtime the generated SDK imports: `GraphQLClient`, `batch`, the error classes `GraphQLErrors` and `GraphQLHTTPError`, and the low-level `BaseBuilder` and `FieldSelection`.


## Step 4: Configure scalar type mappings

Create a `config.jsonc` file to map custom GraphQL scalars to TypeScript types:

```jsonc
{
  "bindings": {
    "Time": "string",
    "JSON": "Record<string, unknown>",
    "Cursor": "string"
  }
}
```

Built-in scalars (`String`, `Int`, `Float`, `Boolean`, `ID`) are mapped automatically. Unmapped custom scalars default to `any`, which turns type-checking off for those fields, so bind every custom scalar (to `unknown` if nothing else fits). A plain binding changes the TypeScript type only, so a date scalar bound to a date class is still a string at run time; add a `decode`/`encode` codec to convert values. See [Types, scalars and enums](typescript/types-scalars-enums.md).


## Step 5: Generate the SDK

> **Note:** The generator itself is written in Go even for the TypeScript SDK. You need Go installed to run the code generation step.

There are two ways to generate the SDK:

### Option A — CLI (recommended)

```bash
gqlkit generate-ts \
  --schema schema.graphql \
  --output ./sdk \
  --config config.jsonc
```

**CLI flags:**

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--schema` | `-s` | *(required)* | Path to `.graphql` schema file |
| `--output` | `-o` | `./sdk` | Output directory for generated SDK |
| `--config` | `-c` | *(optional)* | Path to `config.jsonc` file |
| `--prune` | | `false` | Delete files in the output directory that carry gqlkit's generated-code banner but were not written by this run (types or operations removed from the schema). Files without the banner are never touched |
| `--dry-run` | | `false` | With `--prune`: list what would be deleted, delete nothing |

The generated files use explicit `.js` extensions on relative imports (`../builder/index.js`), so the SDK compiles under Node ESM (`"moduleResolution": "nodenext"`) as well as under `bundler` and CommonJS. Import paths you write yourself in `config.jsonc` are emitted as written, so under Node ESM give them the `.js` extension too. More detail: [Generate a TypeScript SDK from the command line](cli/generate-ts.md).

### Option B — Go script (for more control)

Create a Go file (e.g., `cmd/generate/main.go`):

```go
package main

import (
    "fmt"

    "github.com/ubgo/gqlkit/gqlkit/pkg/clientgents"
)

func main() {
    config := &clientgents.Config{
        SchemaPath: "cmd/generate/schema.graphql",
        OutputDir:  "./sdk",
        ConfigPath: "cmd/generate/config.jsonc",
    }

    gen, err := clientgents.New(config)
    if err != nil {
        fmt.Printf("failed to create generator: %v\n", err)
        return
    }

    if err := gen.Generate(); err != nil {
        fmt.Printf("failed to generate SDK: %v\n", err)
        return
    }

    fmt.Println("TypeScript SDK generation completed.")
}
```

Then run it:

```bash
go run cmd/generate/main.go
```


Either option creates the `sdk/` directory:

```
sdk/
├── builder/index.ts       # Re-exports from gqlkit-ts
├── enums/index.ts         # TypeScript enums
├── fields/                # Field selector classes (one per type)
│   ├── index.ts
│   ├── todo.ts
│   ├── user.ts
│   └── ...
├── inputs/index.ts        # Input type interfaces
├── mutations/             # Mutation builders + MutationRoot
│   ├── index.ts
│   ├── root.ts
│   └── ...
├── queries/               # Query builders + QueryRoot
│   ├── index.ts
│   ├── root.ts
│   └── ...
├── scalars/index.ts       # Scalar type aliases
└── types/index.ts         # TypeScript interfaces
```


## Step 6: Use the generated SDK

```typescript
import { GraphQLClient } from "gqlkit-ts";
import { QueryRoot } from "./sdk/queries";
import { MutationRoot } from "./sdk/mutations";

// 1. Create the client
const client = new GraphQLClient("https://your-api.example.com/graphql", {
  authToken: "YOUR_TOKEN",
  headers: { "X-Custom-Header": "value" },
});

// 2. Create query/mutation root
const qr = new QueryRoot(client);
const mr = new MutationRoot(client);

// 3. Execute queries
const todos = await qr
  .todos()
  .filter({ done: false })
  .pagination({ limit: 10, offset: 0 })
  .select((t) =>
    t.id().text().done().user((u) => u.id().name())
  )
  .execute();

console.log(todos);
// Only selected fields are available — accessing unselected fields is a compile-time error
```

Every builder for a field that returns an object needs `.select()`; calling `.execute()` without it is a compile error. Fields that return a union or interface are selected per member with `on<Type>()`; see [Unions and interfaces](typescript/unions.md).


## Examples

### Simple scalar queries

```typescript
const pingResult = await qr.ping().execute();

const echoResult = await qr.echo().message("Hello from SDK!").execute();

const sumResult = await qr.sum().a(10).b(20).execute();
```

### Query with nested field selection

```typescript
const users = await qr
  .users()
  .select((u) => u.id().name().email().role())
  .execute();
```

### Single item query

```typescript
const todo = await qr
  .todo()
  .id("1")
  .select((t) => t.id().text().done().user((u) => u.id().name()))
  .execute();
```

### Pagination with cursor-based connections

```typescript
const result = await qr
  .todosConnection()
  .filter({ done: false })
  .pagination({ limit: 10, offset: 0 })
  .select((conn) =>
    conn
      .totalCount()
      .edges((e) =>
        e.cursor().node((t) =>
          t.id().text().done().priority().user((u) => u.id().name().email())
        )
      )
      .pageInfo((p) =>
        p.hasNextPage().hasPreviousPage().startCursor().endCursor()
      )
  )
  .execute();
```

### Mutations

```typescript
// Create
const created = await mr
  .createTodo()
  .input({ text: "Buy milk", userId: "1" })
  .select((t) => t.id().text().done())
  .execute();

// Delete
const deleted = await mr.deleteTodo().id("todo-1").execute();

// Scalar mutation
const completedCount = await mr.completeAllTodos().execute();
```

### Raw JSON access

```typescript
const rawData = await qr.ping().executeRaw();
// rawData is Record<string, unknown>
```

### Batching multiple queries in one request

Send several builders as a single GraphQL operation with aliases. Useful for dashboards, side-by-side filtered lists, or any screen that loads multiple root fields at once.

```typescript
import { batch } from "gqlkit-ts";

const { open, completed } = await batch(client, {
  open:      qr.todos().filter({ done: false }).select((t) => t.id().text()),
  completed: qr.todos().filter({ done: true  }).select((t) => t.id().text()),
});
// One HTTP POST. open / completed typed independently from their selections.
```

The keys in the input map become GraphQL aliases in the resulting operation:

```graphql
query Batch($open_filter: TodoFilter, $completed_filter: TodoFilter) {
  open:      todos(filter: $open_filter)      { id text }
  completed: todos(filter: $completed_filter) { id text }
}
```

Rules:
- All builders must share the same operation type — mixing `query` and `mutation` throws.
- Argument names are namespaced with the alias to avoid collisions.
- Pass `{ opName: "DashboardLoad" }` as a third argument to override the default `Batch` operation name.


## Error Handling

`execute()` throws `GraphQLErrors` when the server reports errors (with any partial data on `err.data`), `GraphQLHTTPError` when the URL does not answer with GraphQL, and the platform's own error when there is no response at all. A nullable result that is missing resolves to `null` and is not an error. The full walkthrough, with real output for each case, is in [Errors](typescript/errors.md).

```typescript
import { GraphQLErrors, GraphQLHTTPError } from "gqlkit-ts";

try {
  const result = await qr.todos().select(/* ... */).execute();
} catch (err) {
  if (err instanceof GraphQLErrors) {
    // Structured GraphQL errors
    for (const e of err.errors) {
      console.error("GraphQL error:", e.message);
      console.error("  Path:", e.path);
      console.error("  Extensions:", e.extensions);
    }
  } else if (err instanceof GraphQLHTTPError) {
    // The endpoint answered, but not with GraphQL (HTML error page, proxy error)
    console.error("HTTP", err.status, err.body.slice(0, 200));
  } else {
    // Network failure, abort or timeout
    console.error("Error:", err);
  }
}
```


## Client Options

`authToken` is sent as `Authorization: Bearer <token>` and wins over an `Authorization` entry in `headers`. The client reads the options object on every request, so changing `authToken` on it later rotates the token. There is no client-wide timeout option: pass `{ signal: AbortSignal.timeout(ms) }` to any `execute()`, `client.execute` or `batch`, or wrap `fetch` to time out every request a client sends. [Client options](typescript/client.md) walks through each of these, plus using a fake `fetch` in tests.

```typescript
const client = new GraphQLClient("https://your-api.example.com/graphql", {
  // Bearer token authentication
  authToken: "YOUR_TOKEN",

  // Custom headers
  headers: {
    "X-Request-ID": "abc123",
    "X-Custom": "value",
  },

  // Custom fetch implementation (e.g., for Node.js < 18 or custom middleware)
  fetch: customFetchFunction,
});
```


## Guides

Task-focused pages, each with a runnable sample in [examples/ts/cmd/samples](../examples/ts/cmd/samples):

- [Client options](typescript/client.md) — auth token, headers, token rotation, per-call cancellation and timeouts, fake fetch for tests.
- [Selecting fields](typescript/selecting-fields.md) — narrowed result types, nested objects, lists and nullable results.
- [Arguments and input types](typescript/arguments-and-inputs.md) — setters, input objects, partial updates.
- [Types, scalars and enums](typescript/types-scalars-enums.md) — scalar bindings and codecs, enums, nullable typing.
- [Errors](typescript/errors.md) — `GraphQLErrors`, `GraphQLHTTPError`, network failures, partial data.
- [Batching](typescript/batching.md) — several queries or mutations in one request.
- [Unions and interfaces](typescript/unions.md) — `on<Type>()` selectors and discriminated results.
- [Low-level API](typescript/low-level.md) — `client.execute`, `BaseBuilder`, `FieldSelection`.
