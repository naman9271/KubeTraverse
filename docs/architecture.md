# Architecture

KubeTraverse has two halves that share only file formats. One half talks to clusters. The other half never does.

```text
 live, explicit context                         offline
+-----------+    +-----------+    profile   +-----------+    +---------+    +--------+
| cluster   | -> | discovery | -----------> | facts     | -> | rules   | -> | report |
| + guard   |    +-----------+    (JSON)    +-----------+    +---------+    +--------+
|           |    +-----------+    result    +-----------+         ^
|           | -> | validate  | -----------> | input     | -> graph
+-----------+    +-----------+    (JSON)    +-----------+
                                            manifests
```

## Packages

| Package | Responsibility |
|---|---|
| `cmd/kubetraverse` | Entry point |
| `internal/cli` | Commands, options and exit codes |
| `internal/input` | Bounded reading, parsing, sanitising, scope and identity of objects |
| `internal/graph` | Objects, references and paths |
| `internal/facts` | Answers questions about a profile: present, absent, planned or unknown |
| `internal/rules/...` | The rules, one package for each category |
| `internal/assess` | Runs the rules, applies the policy, groups root causes and builds the report |
| `internal/compare` | Differences between profiles or reports |
| `internal/report` | Text, Markdown, SARIF, HTML and badges |
| `internal/simulate`, `internal/patch`, `internal/remediate` | Apply changes in memory, assess again and suggest changes |
| `internal/drift`, `internal/matrix`, `internal/impact`, `internal/plan`, `internal/lockin`, `internal/passport` | Views of one or more assessments. They add no compatibility decisions of their own |
| `internal/packs`, `internal/rules/external` | Rule packs and imported test results |
| `internal/batch` | Runs a fixed number of assessments at a time |
| `internal/registry` | Asks image registries, only for `images` |
| `internal/sandbox`, `internal/run` | Temporary cluster, and the only place that starts other programs |
| `internal/controllers` | Recognises controllers by their image |
| `internal/profile`, `internal/schema`, `internal/evidence` | Reading and merging profiles, schema checks, digests and safe text |
| `internal/safety` | Transport guard, limits and retries |
| `internal/cluster` | The only place that reads a kubeconfig and creates a client |
| `internal/discovery` | Collects a profile |
| `internal/validate` | Sends dry runs and compares the answers |
| `pkg/contract` | Types of all documents |
| `pkg/traverse` | Public functions for other Go programs |

## Path of an assessment

1. **Read.** Files are opened in a fixed order. Duplicate keys, malformed documents and exceeded limits are errors. Values that are not needed are dropped here.
2. **Identify.** Each object gets a key from group, kind, namespace and name. The version is not part of it, so the same object in two versions counts as a duplicate. Unknown custom kinds have an unknown scope.
3. **Connect.** References become typed edges with the field they came from.
4. **Ask.** Rules ask `facts` about the target. The answer always contains its evidence, or names what is missing.
5. **Judge.** Each check becomes a finding. A pass or failure without evidence is an internal error, and so is an unknown without a gap.
6. **Group.** Findings with the same requirement share a root cause.
7. **Write.** A JSON report is checked against its schema. Files are written atomically.

## Rules that the code must keep

- Packages for the offline half must not import `net/http`, `os/exec` or a Kubernetes client. A test checks the imports.
- Only `internal/cluster` opens a connection to a cluster, and it always installs the guard. `internal/registry` is the only other package that opens connections. A test limits which packages may import HTTP or client code.
- Rules are pure functions. They read no files, clocks or environment variables. The time is passed in.
- Output has a fixed order. Two runs with the same input, evidence and time give the same bytes.
- Text from outside is escaped before it is printed.

## Limits of a snapshot

One client, at most four requests at a time, 250 items for each page and 40 pages for each kind. Only `GET` requests are retried, at most twice, and only after status 429, 502, 503 or 504. `Retry-After` is respected. A response can have at most 64 MiB.

## Add a rule

1. Define it in the package of its category, with documentation, evidence, limits and references.
2. Write cases for pass, fail and unknown, including forbidden and partial coverage.
3. Run `make docs` to update the [rule reference](rules.md).
4. If you change the meaning of an existing rule, increase its version and add a changelog entry.

The [decision records](decisions/README.md) explain why things are this way.
