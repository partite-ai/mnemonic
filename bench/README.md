# Mnemonic on the Agent Memory Benchmark

[AMB](https://github.com/vectorize-io/agent-memory-benchmark) ingests the
documents of a dataset into a memory system, asks a question of each, and scores
what comes back. This folder holds what mnemonic needs to be one of the memory
systems it drives.

There are two parts:

- `cmd/amb` is a Go command. It exposes ingest and recall over its input and
  output as JSON, one object to a line.
- `bench/mnemonic_provider.py` is the AMB memory provider. It starts one
  `amb serve` process for a whole run and speaks to it.

`bench/install.py` puts the provider in the checkout and registers it.

## Setup

```sh
git clone https://github.com/vectorize-io/agent-memory-benchmark.git benchmark
python3 bench/install.py
```

The checkout goes in `benchmark/`, which git ignores. Run `install.py` again
after the checkout is updated: it links rather than copies, so a change to the
provider needs no second install, but an update replaces the table it registers
in.

## What `install.py` changes in the checkout

Five things, each idempotent, and each re-applied by running it again:

- It links the provider into `src/memory_bench/memory/` and names it in the
  table of providers.
- It makes the viewer read the last 4096 bytes of a result file as well as the
  first. The viewer takes the summary of a run from the head of its file, and
  the runner writes the two averages after the results, at the end. Without
  this, a run made here shows no context size and no retrieval time, where a
  published run shows both.
- It lets `AMB_PROMPT_CACHE=off` turn the prompt cache off for the answer and
  the judge. Their prompts hold a few words of instruction and then the whole
  retrieved context, which differs for every question, so each call writes a
  cache entry that no later call can read, and a written entry costs more than
  an unwritten one. The setting needs a model that takes it: GPT-5.6 and later.
- It gives the answer and the judge a deadline. The client is built with no
  timeout, so it takes the library default of ten minutes and tries a request
  again when it reaches that, which holds a whole run still for half an hour
  on one connection that stops responding. Nothing is reported while it waits:
  the log states a request when the answer arrives, so a request that never
  answers writes no line, and a run that waits looks the same as a run that has
  failed. `AMB_OPENAI_TIMEOUT` sets the seconds, and the default is 120. A call
  that works answers in about two.
- It gives LoComo's `load_documents` the `user_ids` argument. A dataset that
  isolates its units is loaded one unit at a time, and the runner states which
  units it needs. Every other such dataset takes that argument, so without this
  `--query-limit` and `--unit` fail against LoComo with a `TypeError` before
  anything is ingested. The patch stops applying itself once upstream takes the
  argument.

## Run

`bench/run.sh` holds the settings that every comparison in this project uses.
Use it rather than the environment below, which it sets for you.

```sh
bench/run.sh my-run                     # ingest and score
bench/run.sh my-run --skip-ingestion    # score the store my-run already built
BUDGET=16384 bench/run.sh wide-budget   # replace one setting
```

It reads the key from `~/.config/mnemonic/openai-key`, builds `bin/amb` when
`cmd/amb` is newer than it, writes `benchmark/<name>.log`, and prints the score
with the median size of a context at the end.

A setting left out of a run is not reported as an error. The run completes and
the score is wrong, so the script sets all of them. It also states which
settings a run used, and warns when a recall returned ten memories, which is
what a missing `MNEMONIC_K` gives.

## Run by hand

```sh
cd benchmark
export MNEMONIC_AMB=../bin/amb
export OPENAI_API_KEY=...

# mnemonic embeds and extracts
export MNEMONIC_EMBED_MODEL=text-embedding-3-small
export MNEMONIC_EXTRACT_PROVIDER=openai
export MNEMONIC_EXTRACT_MODEL=gpt-5.6-luna

# AMB answers and judges
export OMB_ANSWER_LLM=openai OMB_ANSWER_MODEL=gpt-5.6-luna
export OMB_JUDGE_LLM=openai  OMB_JUDGE_MODEL=gpt-5.6-luna

# The answer and the judge read a context that never repeats, so a cache entry
# written for them is only a cost.
export AMB_PROMPT_CACHE=off

# The AMB command reads this before it reads anything else, whatever answers
# and judges. Nothing calls Gemini when both settings above name openai, so any
# value satisfies it.
export GEMINI_API_KEY=unused

uv run amb run --dataset locomo --split locomo10 --memory mnemonic --query-limit 20
```

One OpenAI key covers all four calls: the embedding, the extraction, the answer
and the judge. AMB defaults to Gemini for the judge and Groq for the answer, and
`OMB_JUDGE_LLM` and `OMB_ANSWER_LLM` replace both.

The published leaderboard answers and judges with Gemini. A run that answers or
judges with another model is comparable only to runs configured the same way.

`--mode retrieval` on `precisionmembench` scores the identities that come back
and calls no model, which is the cheapest way to see whether a change to recall
helped.

## What each key changes

The engine runs the work that ingest queues, and it runs only the work it has a
provider for:

| Configuration | What a recall searches |
| --- | --- |
| no key | the words of the turns |
| `OPENAI_API_KEY` | the words and the meaning of the turns |
| and `MNEMONIC_EXTRACT_MODEL` | the facts distilled from the turns |

A run without an extractor leaves its extraction work in the queue. The drain
counts that work as parked and does not wait for it, so such a run finishes
rather than hangs.

## See the results

```sh
cd benchmark
uv run amb view          # http://localhost:7979
```

The viewer reads `outputs/`, so a run made here appears beside the published runs
of every other provider. It needs no key and no network. A dataset page ranks the
runs and holds a column for accuracy, context size and retrieval time; a run page
lists each question with the memories that answered it, which is what to read
when a question was scored wrong.

`install.py` repairs one thing for it. See the section above.

## Comparing recall settings on one store

To change a recall setting without paying for the ingest again, copy the store
and run against the copy:

```sh
cd benchmark
old=outputs/locomo/mnemonic/_store/locomo10/all
new=outputs/locomo/mnemonic-b12k/_store/locomo10/all
mkdir -p $new && cp $old/mnemonic.db $new/
MNEMONIC_BUDGET=12288 MNEMONIC_K=1000 uv run amb run --dataset locomo \
  --split locomo10 --memory mnemonic --query-limit 152 \
  --skip-ingestion --name mnemonic-b12k
```

The name of a run decides three paths: where the store is, which earlier results
`--skip-ingestion` reads, and where the results go. So a new name is a new store,
and `--skip-ingestion` under a new name skips the ingest of a store that holds
nothing. The copy above is what puts the store where the new name looks for it.

Such a run also reports no ingest: it reads the earlier results under its own
name to carry that number forward, and under a new name there are none.

## Settings

Every flag of `amb` has an environment variable behind it, named `MNEMONIC_` and
the flag in capitals. The ones a run usually sets:

| Variable | What it is |
| --- | --- |
| `MNEMONIC_AMB` | the `amb` binary. `install.py` builds one into `bin/`. |
| `MNEMONIC_BUDGET` | the token budget of a recall. Default 4000. |
| `MNEMONIC_K` | the largest number of memories a recall returns. It replaces the number the benchmark asked for. |
| `MNEMONIC_TYPES` | the kinds of record to search: `chunk`, `fact`, `observation`, `conclusion`, or several separated by commas. Default `fact,observation`. Empty searches every kind. |
| `MNEMONIC_TURNS` | `0` ingests each session whole. The default splits it into its turns. |
| `MNEMONIC_WORKERS` | how many pieces of work run at once. The provider sets 16, above mnemonic's own default of 4. Lower it when the prompt is large: the rate limit that binds is tokens a minute, not requests. |
| `MNEMONIC_WINDOW` | how many turns one extraction call reads, counting the turn it is reading. Default 3. |
| `MNEMONIC_WINDOW_TOKENS` | what the turns of a window may cost. Default 8000. |
| `MNEMONIC_REASONING_EFFORT` | how much the extraction model thinks before it answers: `none`, `low`, `medium`, `high`. |
| `MNEMONIC_CACHE_BREAKPOINT` | mark the end of the instructions for the cache. Needs GPT-5.6 or later. |
| `AMB_PROMPT_CACHE` | `off` stops the answer and the judge caching a context that never repeats. |
| `MNEMONIC_EXTRACT_MODEL` | the model that reads chunks into facts. |
| `MNEMONIC_EXTRACT_PROVIDER` | which API extraction calls: `anthropic` or `openai`. Default `anthropic`. |
| `MNEMONIC_CONSOLIDATE` | `0` leaves the facts of an ingest unconsolidated, so a run holds no observations. |
| `MNEMONIC_CONSOLIDATE_MODEL` | the model that folds facts into observations. It defaults to the extraction model. |
| `MNEMONIC_CONSOLIDATE_PROVIDER` | which API consolidation calls. It defaults to the extraction provider. |
| `MNEMONIC_CONSOLIDATE_BATCH` | how many facts one consolidation call reads. Default 8. |
| `MNEMONIC_EMBED_MODEL` | the embedding model. Default `text-embedding-3-small`. |
| `MNEMONIC_DRAIN` | how long an ingest waits for its work. Default 30m. |
| `MNEMONIC_VERBOSE` | write what each operation did to the error output. |

## How the benchmark maps onto mnemonic

| AMB | mnemonic |
| --- | --- |
| `user_id`, the isolation unit | a partition, which no operation crosses |
| one turn of a session | one document, holding its speaker and its place in the conversation |
| `Document.id` | the external identity, with the identity of the turn after it |
| `Document.tags` | tags under the key `label`, and the identity of the session |
| `retrieve(query, k)` | a recall of `k` records within the token budget |
| `Document.source_ids` of a result | the identities of the sessions the record came from |

A document of mnemonic is one turn, so the provider splits a session into its
turns and ingests each on its own. A dataset whose content is one text, such as
PrecisionMemBench, holds no turns and is ingested whole; `Document.context` then
goes at the head of that text so extraction reads it.

A recall returns every kind of record unless `MNEMONIC_TYPES` narrows it, and a
run reads `fact,observation` by default. Each carries the identity of the
documents it came from, which is what the benchmark scores a retrieval against:
a chunk names its document, a fact names the chunk it was extracted from, and an
observation names the documents of the facts under it, which is as many as it
has facts.

Each memory reaches the answer context with a mark for its kind at the head of
its text: `[t=f]` for a fact and `[t=o]` for an observation. It is there to be
read by a person — the run page shows which memories answered a question, and
this says which of them are observations without opening the store.

An ingest consolidates the facts it produced before it answers, so a recall that
follows it reads observations that cover the whole of what the documents said.
Consolidation runs one time for an ingest, and `MNEMONIC_CONSOLIDATE=0` turns it
off.

## Without the benchmark

`amb` runs one operation at a time from the command line, which is how to try a
change without Python:

```sh
go build -o bin/amb ./cmd/amb
echo '[{"id":"d1","content":"Ada works at Kestrel in Berlin.","timestamp":"2021-03-14T09:00:00Z"}]' \
  | bin/amb ingest -db /tmp/try.db -unit conv1
bin/amb recall -db /tmp/try.db -unit conv1 "where does Ada work"
bin/amb stats  -db /tmp/try.db
```
