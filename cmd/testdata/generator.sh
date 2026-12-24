#!/bin/sh
echo private-fixture >&2
printf '%s\n' "$@" > "$ARGUMENTS"
test "$1" = orders
