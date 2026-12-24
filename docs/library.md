# Go library

`pkg/traverse` runs the same offline assessment as the command. `pkg/contract` contains the types of all documents. Everything under `internal` can change at any time.

```go
target, err := os.ReadFile("target.json")
if err != nil {
	return err
}
report, err := traverse.Assess(ctx, manifests, traverse.Options{
	Targets:   [][]byte{target},
	Namespace: "demo",
})
if err != nil {
	return err
}
for _, f := range report.Findings {
	if f.Outcome == contract.OutcomeFail {
		fmt.Println(f.RuleID, f.Severity, f.Resource)
	}
}
```

| Function | Result |
|---|---|
| `Assess` | A report for one stream of YAML or JSON and one or more profiles |
| `Profile` | A profile that was checked against its schema and digest |
| `Diff` | The comparison of two reports |
| `Text`, `Markdown`, `SARIF` | A rendered report |

- The library reads only the bytes that you pass. It opens no files and no connections.
- A failed policy is not an error. Look at `report.Policy.Passed`.
- `Options.Now` fixes the clock, which makes the output repeatable.
- Configuration files, declarations and baselines are available only in the command so far.

The API is experimental until 1.0. If you do not write Go, use the JSON output and its [schemas](schemas.md). They are the main interface for other tools.
