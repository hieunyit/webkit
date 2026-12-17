#!/usr/bin/env bash
# The one command of core-api-bench: tools/core-api-bench/run.sh small|standard|large [--save] [--keep] [-- runner flags]
exec "$(dirname "$0")/runner/run.sh" "$@"
