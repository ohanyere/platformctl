# Changelog

## Unreleased

- Added namespaced database requests, offline preview and phase polling.
- Reject unknown configuration keys, multiple YAML documents and invalid resolved namespaces. Improve missing API guidance for db list.
- Added rotation, preview and access commands, a service generator adapter, owner status, shell completion and a demo script. External integrations await verification.
- Discover Kubernetes resource names and scopes, and block requests when configured and discovered scopes conflict.
- Added regression coverage for interrupted waits, owner isolation and API discovery failures.
- Split CI into independent lint, race test, offline build and vulnerability checks. Added a local verification guide.
