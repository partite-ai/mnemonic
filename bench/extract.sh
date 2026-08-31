#!/bin/sh
# Reads one batch of chunks out of a store into facts, and writes what the
# model answered. It writes nothing to the store.
#
# It is the tool for working on the extraction prompt and the answer schema: it
# builds the binary first, so a change to either is in the run, and it sends
# the request an ingest would send over real content.
#
# Usage:
#   bench/extract.sh -of-chunk 264 [more amb flags...]
#
#   -of-chunk N     the chunk whose batch to read. Required.
#   -unit u         the partition, which defaults to conv-26
#   -batch-tokens n what one call reads at most
#   -prompt         write the instructions and the input that were sent
#   -raw            write the answer as the service returned it
#
# The store defaults to the newest one a benchmark run left behind. DB names
# another:
#
#   DB=/tmp/x.db bench/extract.sh -of-chunk 1
#
# The model settings are the ones bench/run.sh uses, so what this answers is
# what a run would have written. Each one is an environment variable:
#
#   EFFORT=high bench/extract.sh -of-chunk 264
#   MODEL=gpt-5.6 bench/extract.sh -of-chunk 264
#
# The openai key is read from ~/.config/mnemonic/openai-key.

set -eu

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
	sed -n '2,29p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
fi

REPO=$(cd "$(dirname "$0")/.." && pwd)

# The settings of a run, which a caller replaces one at a time.
: "${PROVIDER:=openai}"
: "${MODEL:=gpt-5.6-luna}"
: "${EFFORT:=none}"
: "${UNIT:=conv-26}"

KEY_FILE=${OPENAI_KEY_FILE:-$HOME/.config/mnemonic/openai-key}
if [ ! -r "$KEY_FILE" ]; then
	echo "extract.sh: no openai key at $KEY_FILE" >&2
	exit 1
fi
OPENAI_API_KEY=$(cat "$KEY_FILE")
export OPENAI_API_KEY
export MNEMONIC_CACHE_BREAKPOINT=1

# The newest store a benchmark run left behind, unless the caller names one
# with DB or with a -db flag of its own.
case " $* " in
*" -db "*) ;;
*)
	if [ -z "${DB:-}" ]; then
		DB=$(ls -t "$REPO"/benchmark/outputs/*/*/_store/*/*/mnemonic.db 2>/dev/null | head -1)
	fi
	if [ -z "${DB:-}" ]; then
		echo "extract.sh: no store: name one with DB or -db" >&2
		exit 1
	fi
	set -- -db "$DB" "$@"
	;;
esac

# Always build. The prompt, the schema and the extractor are outside cmd/amb,
# so a check on that directory alone would run a stale binary against a changed
# library. The build is incremental and costs nothing when nothing changed.
( cd "$REPO" && go build -o bin/amb ./cmd/amb )

# The defaults go first, so a flag the caller repeats wins.
exec "$REPO/bin/amb" extract \
	-unit "$UNIT" \
	-extract-provider "$PROVIDER" \
	-extract-model "$MODEL" \
	-reasoning-effort "$EFFORT" \
	"$@"
