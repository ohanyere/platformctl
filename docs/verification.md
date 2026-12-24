# Verifying platformctl

Run commands from the checkout root with Go 1.25.5 or newer, Make, a POSIX shell, Bash and diff. Use a writable module cache containing the versions in go.mod and go.sum for offline work. The race detector needs a supported Go target and C toolchain. Make sets GOMAXPROCS to 2 and Go package parallelism to 1.

## Local checks

| Command | What it checks |
| --- | --- |
| `make check-fmt` | Lists unformatted Go files and fails if any are found. Use `make fmt` to reformat. |
| `make lint` | Checks formatting and runs go vet and golangci-lint with errcheck, staticcheck, gosec and revive. Install golangci-lint v2 first. |
| `GOMAXPROCS=2 go test -p 1 -count=1 -v ./...` | Runs the unit suite once with test names in the output. |
| `make test` | Runs the Go suite with the race detector. |
| `make check-integration` | Compiles the integration suite with no tests selected. |
| `make smoke` | Builds the executable, checks demo syntax and verifies offline YAML, validation failure and shell completions. |
| `make run ARGS='db create orders --team pay --dry-run'` | Runs a local preview from source. |

The smoke test uses an empty temporary home and an unused kubeconfig path. It checks Bash syntax, verifies Zsh output and checks Zsh syntax when Zsh is installed. Set `BINARY` to a temporary executable path to keep build output outside the checkout.

The golden files under cmd/testdata cover table, JSON and YAML output. Review differences against the documented interface before updating a fixture. The test field mappings and local generator executable are test doubles. They establish CLI behavior only. Never use them to infer what a controller accepts.

## Continuous integration

[The workflow](../.github/workflows/ci.yml) runs on pushes and pull requests with read-only repository access. Each matrix job verifies module checksums. The lint job runs formatting, vet and the configured linters. The test job runs race tests and compiles the integration tests. The build job runs the offline smoke test. The vulnerabilities job runs `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` and requires network access. CI uses stable Go and needs no cluster credentials.

## Isolated acceptance runs

Reserve the following commands for a separate integration pass with real dependencies. Use fresh, dedicated clusters and explicit kubeconfigs. These runs create resources that remain in the cluster.

1. For the status test, install the real DatabaseRequest CRD with its status subresource on kind-platformctl-test. Leave the controller stopped so it cannot race the test. Grant discovery, create and get on requests and patch on their status. The test creates orders-ready and orders-failed and checks exit codes 0 and 4.

   ```sh
   KUBECONFIG="$PWD/kind-test.yaml" PLATFORMCTL_TEST_CONTEXT=kind-platformctl-test make e2e
   ```

2. For the demo, prepare kind-platformctl-demo with all four CRDs, a working database provisioner and its dependencies. Configure verified field mappings and scopes as described in the README. Grant discovery, list on all four resources and create/get on database requests in default. The demo makes a real database request. Other creates use offline previews. The test checks terminal output and reads back the Ready phase.

   ```sh
   KUBECONFIG="$PWD/demo.yaml" PLATFORMCTL_CONTEXT=kind-platformctl-demo make demo-test
   ```

3. For the recording, use another fresh demo installation with synthetic identities and no unrelated resources. Build the CLI and record the actual script. Review the recording for personal identifiers and credentials before linking it in README.md.

   ```sh
   make build
   KUBECONFIG="$PWD/demo.yaml" PLATFORMCTL_CONTEXT=kind-platformctl-demo \
     asciinema rec -c 'sh scripts/demo.sh' docs/evidence/demo.cast
   ```

The recording and live verification remain pending. Confirm the required schema fields before using the live commands.
