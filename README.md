# platformctl

Manage platform requests and generate services from a Go CLI.

## Motivation

Developers filed tickets for a database. Checking progress meant kubectl spelunking across unfamiliar resources.

## Features

One command per need. Preview a request offline with `platformctl db create orders --team pay --namespace dev --owner-type agent --owner-id bot --dry-run`. The [captured output](docs/evidence/preview.yaml) matches the golden fixture. This example demonstrates local output. The current [db-provisioner schema](https://github.com/ohanyere/db-provisioner/blob/main/config/crd/bases/platform.ohanyere.cv_databaserequests.yaml) also requires spec.name, version and backup. This CLI does not emit those fields, so use the provisioner’s sample manifest for live creation until the contracts match.

```yaml
apiVersion: platform.ohanyere.cv/v1alpha1
kind: DatabaseRequest
metadata:
    name: orders
    namespace: dev
spec:
    owner:
        id: bot
        type: agent
    size: small
    team: pay
```

## Architecture and trade-offs

Cobra parses requests and configuration. A dynamic client discovers Kubernetes resource names and scopes before live calls. Commands project responses into table, YAML or JSON output. Dry runs skip discovery, so previews are useful offline but cannot validate installed schemas. Service generation is a separate adapter for a trusted local executable.

## Quick start

Install Go 1.25.5 or newer and Make. From the repository root run

```sh
make build
./platformctl db create orders --team pay --namespace dev --dry-run
```

## Usage

With a compatible DatabaseRequest controller installed, grant create, get, list and delete on namespaced databaserequests.platform.ohanyere.cv. Set ~/.config/platformctl/config.yaml to

```yaml
team: pay
namespace: dev
```

Use a single YAML document. Unknown top-level keys cause a startup error. Optional idpEndpoint names a trusted local service generator executable. PLATFORMCTL_TEAM, PLATFORMCTL_NAMESPACE, PLATFORMCTL_CONTEXT and PLATFORMCTL_IDP_ENDPOINT override config. Flags take precedence. Live commands use kubeconfig defaults. Offline previews use default when namespace is unset, so specify the namespace to match a non-default context.

```sh
./platformctl db create orders --size small --wait --timeout 5m
./platformctl db status orders -o json
./platformctl db list -o yaml
```

Use --context to select a cluster. Ownership defaults to the current OS user. Automation supplies --owner-type agent --owner-id ID. Output includes public request fields only. Phase updates go to stderr. Use db delete NAME to submit a deletion under controller policy.

### Additional commands

Confirm the installed controller schemas before using these commands. The [test configuration](cmd/testdata/fields.yaml) illustrates the mapping format for offline previews. Merge a verified `fields` section into the config above. Input mappings select top-level spec fields. For offline rotation and access previews, set the corresponding `scope` to `Namespaced` or `Cluster` from the controller CRD. Decision values map the three access verbs to the controller’s expected strings. Missing mappings block those writes. Use distinct field names and distinct access decision values. The owner field is reserved. The fixture is for local tests only.

The adapter expects a string Secret reference, an integer PR, a boolean database switch and Go duration strings. Access decisions patch a spec field and require server-side authorization. Use only with a controller enforcing those permissions. Preview environments are cluster scoped. Live commands discover resource names and scopes from the Kubernetes API. A configured scope that disagrees with discovery blocks the request. Discovery must be available for platform.ohanyere.cv/v1alpha1. The CLI rejects a cluster-scoped database or namespaced preview. Generated names appear in create responses. Rotation uses the supplied name for both objects, so another rotation of the same name requires the prior request to have been retired.

```sh
./platformctl secret rotate orders --dry-run
./platformctl secret status orders
./platformctl env create --pr 42 --repo team/orders --image orders:demo --db --dry-run
./platformctl env list
./platformctl access request --target ns/payments --role view --for 2h --reason debug --dry-run
./platformctl access list
./platformctl new service orders --template go-http --owner pay --dry-run
./platformctl status
./platformctl completion bash > platformctl.bash
./platformctl completion zsh > _platformctl
```

Use `env delete NAME` or `access approve NAME`, `access reject NAME` and `access revoke NAME` with names from the corresponding list. Aggregate status needs list permissions on all four kinds and matches both owner type and ID. Service generation invokes the configured executable with `NAME --template TEMPLATE --owner TEAM` in the working directory. Its output is suppressed. Check the wrapper contract before removing dry run.

### Global options

| Option | Behavior |
| --- | --- |
| `--context`, `--namespace` | Select the kubeconfig context and namespace. Cluster-scoped previews omit namespace. |
| `-o`, `--output` | Choose `table`, `json` or `yaml`. Normal output defaults to a table. Offline previews default to YAML. |
| `--wait`, `--timeout` | Poll a newly created request once a second. The default wait limit is five minutes. Use a positive duration such as `30s`. |
| `--dry-run` | Print the creation request locally without contacting Kubernetes or invoking the generator. |
| `--owner-type`, `--owner-id` | Set the request owner or filter aggregate status. Agent IDs are required. |

## How it behaves when things fail

Success exits 0. Invalid arguments, configuration or cluster errors exit 1. Missing API groups, resource kinds and individual requests exit 2. Try `db status missing`. Wait expiry (3) leaves the request intact. Check db status NAME later. Failed (4) warrants checking quota and db list.

Try the validation failure offline. An agent must provide an ID. The [first command](docs/evidence/invalid-owner.txt) exits 1 before opening a Kubernetes connection. The second prints the request.

```sh
./platformctl db create orders --team pay --owner-type agent --dry-run
./platformctl db create orders --team pay --owner-type agent --owner-id bot --dry-run
```

For a live demo, see [scripts/demo.sh](scripts/demo.sh) and the [isolated kind prerequisites](docs/verification.md). The script leaves the database request in place.

## Results

On Linux amd64 with Go 1.25.5, `GOMAXPROCS=2 go test -p 1 -count=1 -v ./...` passed 26 tests across cmd, internal/kube and internal/output. See [raw output](docs/evidence/spec-audit.txt). The [verification guide](docs/verification.md) covers local checks, CI, isolated acceptance runs and demo recording.

## Limitations

No TUI, plugins, server, authentication service or controller logic.

## Testing

Use `make lint test build` for formatting, static analysis and the race suite. Run `make smoke check-integration` for the offline CLI and integration compilation. A full live demo requires compatible controllers, verified mappings and a disposable cluster. Live compatibility and demo recording remain unverified.
