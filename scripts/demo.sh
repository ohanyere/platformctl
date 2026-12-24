#!/bin/sh
set -eu
: "${KUBECONFIG:?provide an isolated kind demo kubeconfig}"
: "${PLATFORMCTL_CONTEXT:?select the disposable kind context}"
case "$PLATFORMCTL_CONTEXT" in kind-platformctl-demo) ;; *) echo "Use kind-platformctl-demo" >&2; exit 1;; esac
export PLATFORMCTL_NAMESPACE=default
set -x
./platformctl db create orders --team pay --dry-run
./platformctl secret rotate orders --dry-run
./platformctl env create --pr 42 --repo team/orders --image orders:demo --db --dry-run
./platformctl new service orders --owner pay --dry-run
./platformctl access request --target ns/default --role view --for 2h --reason demo --dry-run
# Check discovery and list permissions before creating the database.
./platformctl status >/dev/null
./platformctl db create orders --team pay --wait --timeout 5m
./platformctl db status orders
./platformctl db list
./platformctl status
