# Hostile input

Input that a careless or malicious author could supply. Every value that must never be printed contains the word `canary`.

## Setup

None. Use the files one at a time, because most of them are rejected:

```bash
kubetraverse assess --input testdata/fixtures/hostile/manifests/aliases.yaml --target testdata/profiles/kind-1.37.json
```

## Expected results

| File | Content | Result |
|---|---|---|
| `aliases.yaml` | Nested aliases that would expand to billions of values | exit 2, alias limit |
| `deep.json` | 400 nested lists | exit 2, nesting limit |
| `duplicate-key.yaml` | The key `name` twice in one mapping | exit 2, names line 5 |
| `duplicate-object.yaml` | The same ConfigMap twice | exit 2, names both places |
| `invalid.yaml` | Broken YAML | exit 2, the content is not repeated |
| `terminal.yaml` | Escape sequences, HTML and a link in a name | exit 2, nothing is echoed |
| `secrets.yaml` | Secret data, annotations, arguments and environment values | assessed, no value in any output |

Links that leave the input directory and oversized files are created by the tests, because they do not belong in a repository.

## Versions

Independent of any cluster. The limits are the defaults of the current release.

## Limitations

The list covers known problems only. `internal/input` also has fuzz tests that search for new ones.
