\# Project Rules \& Token Optimization (ООО «БурСервис» — Drilling Dispatcher)



\## Role \& Architecture

\- Language: Go 1.22+

\- Architecture: Modular monolith (`cmd/`, `internal/`).

\- Author metadata: Кокорин Александр.



\## Strict Token \& Context Rules

1\. NEVER read the entire codebase. Read ONLY the files explicitly mentioned in the current task prompt and `internal/models/types.go`.

2\. Keep every `.go` file strictly under 250 lines. If a file grows larger, split it by responsibility.

3\. Write concise, idiomatic Go without redundant boilerplate comments.

4\. Before modifying any file, ensure changes stay strictly within the assigned package boundary.

5\. Always run `go build ./...` or `go test ./...` for the modified package before finishing a task.

