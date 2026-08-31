#!/bin/sh
# Runs the Agent Memory Benchmark against mnemonic with the settings that every
# comparison in this project uses.
#
# A run that changes one of these settings cannot be compared with the runs
# before it. They are held here rather than typed again for each run, because a
# forgotten one is not reported as an error: the run completes and the score is
# wrong. MNEMONIC_K is the one to watch. Without it a recall returns the ten
# memories the benchmark asks for, the token budget never binds, and the score
# drops by twelve points for a reason that has nothing to do with the change
# under test.
#
# Usage:
#   bench/run.sh [WHAT] [extra amb flags...]
#
#   WHAT            a word or two saying what the run is for, added after the
#                   stamp. Optional.
#   --skip-ingestion   score the store an earlier run built; name that run with
#                   RUN_NAME, because the stamp of this one names a new store
#
# A run is named for the moment it started, in UTC, so the runs of a day read
# in the order they ran:
#
#   bench/run.sh                     2026-09-06T00-42-13Z
#   bench/run.sh procedure           2026-09-06T00-42-13Z-procedure
#   RUN_NAME=old-run bench/run.sh --skip-ingestion
#
# Every setting can be replaced from the environment:
#   BUDGET=16384 bench/run.sh wide-budget
#   MODEL=gpt-5.6 bench/run.sh other-model
#   UNIT= bench/run.sh whole-split          every conversation, not one
#
# The openai key is read from ~/.config/mnemonic/openai-key.

set -eu

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
	sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
fi

# The name sorts by when the run started. RUN_NAME replaces the whole of it.
NAME=${RUN_NAME:-$(date -u +%Y-%m-%dT%H-%M-%SZ)}
if [ -z "${RUN_NAME:-}" ] && [ $# -gt 0 ] && [ "${1#-}" = "$1" ]; then
	NAME=$NAME-$1
	shift
fi

REPO=$(cd "$(dirname "$0")/.." && pwd)
BENCH=$REPO/benchmark

# What to run against.
: "${DATASET:=locomo}"
: "${SPLIT:=locomo10}"
# No colon: an empty UNIT is a choice to run every unit, and only an unset one
# takes the default.
: "${UNIT=conv-26}"

# The models. One model reads chunks into facts, one answers a question from
# the memories, and one scores that answer.
: "${MODEL:=gpt-5.6-luna}"

# How mnemonic is configured.
: "${BUDGET:=8192}"        # tokens of memory given to the answer model
: "${K:=200}"              # most memories a recall returns; the budget binds below this
: "${TYPES:=fact}"         # recall reads facts, not the chunks they came from
: "${EFFORT:=none}"        # reasoning effort of the extract model
: "${WORKERS:=16}"         # extractions that run at once
: "${DRAIN:=60m}"          # how long ingest waits for the queue to empty

KEY_FILE=${OPENAI_KEY_FILE:-$HOME/.config/mnemonic/openai-key}
if [ ! -r "$KEY_FILE" ]; then
	echo "run.sh: no openai key at $KEY_FILE" >&2
	exit 1
fi
OPENAI_API_KEY=$(cat "$KEY_FILE")
export OPENAI_API_KEY

# The benchmark's own command line demands this key before it reads which model
# a run asked for. Nothing calls gemini when the answer and the judge are both
# openai, so a value that is not a key satisfies the check.
export GEMINI_API_KEY="${GEMINI_API_KEY:-unused-this-run-is-all-openai}"

export MNEMONIC_AMB=$REPO/bin/amb
export MNEMONIC_EXTRACT_PROVIDER=openai
export MNEMONIC_EXTRACT_MODEL=$MODEL
export MNEMONIC_REASONING_EFFORT=$EFFORT
export MNEMONIC_CACHE_BREAKPOINT=1
export MNEMONIC_TYPES=$TYPES
export MNEMONIC_K=$K
export MNEMONIC_BUDGET=$BUDGET
export MNEMONIC_WORKERS=$WORKERS
export MNEMONIC_DRAIN=$DRAIN

export OMB_ANSWER_LLM=openai OMB_ANSWER_MODEL=$MODEL
export OMB_JUDGE_LLM=openai OMB_JUDGE_MODEL=$MODEL

# A cache write costs more than an uncached token, and an answer prompt holds a
# different set of memories every time, so it is never read back.
export AMB_PROMPT_CACHE=off

# Always build. The extractor, the prompt and the store are all outside
# cmd/amb, so a check on that directory alone would run a stale binary against
# a changed library and report the score of the old one. The build is
# incremental and costs nothing when nothing changed.
echo "run.sh: building $MNEMONIC_AMB"
( cd "$REPO" && go build -o bin/amb ./cmd/amb )

LOG=$BENCH/$NAME.log
echo "run.sh: $NAME  $DATASET/$SPLIT unit=${UNIT:-<every unit>} model=$MODEL"
echo "run.sh: budget=$BUDGET k=$K types=$TYPES effort=$EFFORT"
echo "run.sh: log $LOG"

cd "$BENCH"
# An empty UNIT runs every unit of the split.
if [ -n "$UNIT" ]; then
	set -- --unit "$UNIT" "$@"
fi
uv run amb run \
	--dataset "$DATASET" --split "$SPLIT" --memory mnemonic --llm openai \
	--name "$NAME" "$@" 2>&1 | tee "$LOG"

python3 - "$NAME" <<'PY'
import json, sys, statistics, pathlib
name = sys.argv[1]
p = pathlib.Path("outputs/locomo") / name / "rag" / "locomo10.json"
if not p.exists():
    sys.exit(0)
d = json.load(p.open())
t = [r["context_tokens"] for r in d["results"]]
m = [r["context"].count("## Memory") for r in d["results"]]
print(f"\n{name}: {d['correct']}/{d['total_queries']} = {d['accuracy']*100:.1f}%")
print(f"  context  median {statistics.median(t):.0f} tokens, {statistics.median(m):.0f} memories")
if statistics.median(m) <= 10:
    print("  WARNING: ten memories a query means MNEMONIC_K did not reach the provider")
PY
