#!/usr/bin/env python3
"""Register the mnemonic provider with a checkout of the Agent Memory Benchmark.

The benchmark holds its providers in one package and names them in one table,
so a provider from outside has to be put in both. This links
`bench/mnemonic_provider.py` into that package and adds the name to the table.
It changes nothing that is already right, so it is safe to run again after the
checkout is updated.

    python3 bench/install.py                 the checkout in ./benchmark
    python3 bench/install.py path/to/amb     a checkout somewhere else
"""

import os
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
PROVIDER = REPO / "bench" / "mnemonic_provider.py"

IMPORT = "from .mnemonic import MnemonicMemoryProvider"
ENTRY = '    "mnemonic": MnemonicMemoryProvider,'


def install(checkout: Path) -> None:
    package = checkout / "src" / "memory_bench" / "memory"
    if not package.is_dir():
        raise SystemExit(f"{checkout} is not a checkout of the benchmark: no {package}")

    # The provider is linked rather than copied, so that a change to it in this
    # repository is a change to what the benchmark runs.
    target = package / "mnemonic.py"
    if target.is_symlink() or target.exists():
        target.unlink()
    try:
        target.symlink_to(os.path.relpath(PROVIDER, package))
    except OSError:
        target.write_bytes(PROVIDER.read_bytes())
        print(f"copied  {target}")
    else:
        print(f"linked  {target} -> {PROVIDER}")

    registry = package / "__init__.py"
    text = registry.read_text()
    changed = False

    if IMPORT not in text:
        lines = text.splitlines()
        last = max(i for i, line in enumerate(lines) if line.startswith("from ."))
        lines.insert(last + 1, IMPORT)
        text = "\n".join(lines) + "\n"
        changed = True

    if '"mnemonic"' not in text:
        # The table is a dict literal. The name goes in after its opening line.
        opened = text.index("REGISTRY: dict[str, type[MemoryProvider]] = {")
        after = text.index("\n", opened) + 1
        text = text[:after] + ENTRY + "\n" + text[after:]
        changed = True

    if changed:
        registry.write_text(text)
        print(f"registered mnemonic in {registry}")
    else:
        print(f"mnemonic is already registered in {registry}")

    repair_locomo(checkout)
    repair_viewer(checkout)
    repair_answer_cache(checkout)
    repair_answer_timeout(checkout)
    repair_judge_override(checkout)
    build(checkout)


def repair_locomo(checkout: Path) -> None:
    """Give LoComo's load_documents the `user_ids` argument the runner passes it.

    A dataset that isolates its units is loaded one unit at a time, and the
    runner states which units it needs. Every other such dataset takes the
    argument and LoComo does not, so `--query-limit` and `--unit` fail against
    it with a TypeError before anything is ingested.

    This adds the argument and the line that reads it, to that method alone. It
    does nothing when the argument is already there, so it stops as soon as
    upstream adds one.
    """
    locomo = checkout / "src" / "memory_bench" / "dataset" / "locomo.py"
    text = locomo.read_text()
    if "user_ids" in text:
        print("locomo: takes user_ids already")
        return

    # Only the body of load_documents is changed, so that the same lines
    # elsewhere in the file are left alone.
    at = text.find("    def load_documents(")
    if at < 0:
        print("locomo: left alone, it holds no load_documents")
        return
    head, body = text[:at], text[at:]

    taken = "        ids: set[str] | None = None,\n    ) -> list[Document]:"
    reads = '        sample_id = item["sample_id"]'
    if taken not in body or reads not in body:
        print("locomo: left alone, load_documents is not the shape this patch knows")
        return

    body = body.replace(
        taken,
        "        ids: set[str] | None = None,\n"
        "        user_ids: set[str] | None = None,\n"
        "    ) -> list[Document]:",
        1,
    )
    body = body.replace(
        reads,
        reads + "\n            if user_ids is not None and sample_id not in user_ids:\n"
        "                continue",
        1,
    )
    locomo.write_text(head + body)
    print(f"patched  {locomo}: load_documents now takes user_ids")


def repair_viewer(checkout: Path) -> None:
    """Make the result viewer read the averages of a run it ran itself.

    The viewer reads the summary of each run from the first 4096 bytes of its
    file. The runner writes the two averages after the results, so they sit at
    the end of the file and the viewer finds neither: a run made here shows no
    context size and no retrieval time, where a published run shows both.

    This reads the last 4096 bytes as well. Both ends are already in memory, so
    it costs nothing, and the head is searched first, so a key that appears at
    both ends keeps the value the summary gave it.
    """
    server = checkout / "src" / "memory_bench" / "server.py"
    text = server.read_text()

    taken = ("            snippet_bytes = _gzip.decompress(raw)[:4096] "
             "if is_gz else raw[:4096]")
    if taken not in text:
        if "full[-4096:]" in text:
            print("viewer: reads both ends already")
        else:
            print("viewer: left alone, it is not the shape this patch knows")
        return

    text = text.replace(taken, (
        "            full = _gzip.decompress(raw) if is_gz else raw\n"
        "            # The averages are written after the results, so the end of\n"
        "            # the file holds what the head does not.\n"
        "            snippet_bytes = full[:4096] + b\"\\n\" + full[-4096:]"
    ), 1)
    server.write_text(text)
    print(f"patched  {server}: the viewer now reads both ends of a result file")


def repair_answer_cache(checkout: Path) -> None:
    """Let a run turn the prompt cache off for the answer and the judge.

    Their prompts hold a few words of instruction and then the whole retrieved
    context, which is different for every question. Nothing above the length a
    cache needs ever repeats, so each call writes an entry that no later call
    can read, and a written entry costs more than an unwritten one.

    A request that names explicit breakpoints and gives none is cached nowhere,
    which is how a call says it wants no cache. Only a model that takes the
    setting can be sent it, and an older one refuses the request outright, so
    this reads an environment variable and does nothing unless a run sets it.
    """
    llm = checkout / "src" / "memory_bench" / "llm" / "openai.py"
    text = llm.read_text()
    if "AMB_PROMPT_CACHE" in text:
        print("openai llm: reads AMB_PROMPT_CACHE already")
        return

    taken = """                response = self._client.chat.completions.create(
                    model=self._model,
                    messages=[{"role": "user", "content": prompt}],
                    response_format={
                        "type": "json_schema",
                        "json_schema": {"name": "response", "schema": schema_json, "strict": True},
                    },
                )"""
    if taken not in text:
        print("openai llm: left alone, it is not the shape this patch knows")
        return

    text = text.replace(taken, """                extra = {}
                if os.environ.get("AMB_PROMPT_CACHE") == "off":
                    # Explicit breakpoints, and none given, so nothing is
                    # cached. The answer and the judge read a context that
                    # never repeats, so an entry written for them is only a
                    # cost. Needs a model that takes the setting.
                    extra["prompt_cache_options"] = {"mode": "explicit"}
                response = self._client.chat.completions.create(
                    model=self._model,
                    messages=[{"role": "user", "content": prompt}],
                    response_format={
                        "type": "json_schema",
                        "json_schema": {"name": "response", "schema": schema_json, "strict": True},
                    },
                    extra_body=extra or None,
                )""", 1)
    llm.write_text(text)
    print(f"patched  {llm}: AMB_PROMPT_CACHE=off turns the cache off for the answer and the judge")


def repair_answer_timeout(checkout: Path) -> None:
    """Give the answer and the judge a deadline.

    The client is built with no timeout, so it takes the library default of ten
    minutes, and the library tries a request again when it reaches that. One
    connection that stops responding therefore holds a run still for half an
    hour, and it reports nothing while it waits: the log states a request when
    the answer to it arrives, so a request that never answers writes no line at
    all. A run that waits and a run that has failed look the same.

    A call that works answers in about two seconds, so a request still open
    after two minutes is not going to answer. The retry loop below reads the
    text of an error and tries again only for a rate limit, so a request that
    reaches the deadline fails its own question and holds up nothing else.

    AMB_OPENAI_TIMEOUT sets the number of seconds.
    """
    llm = checkout / "src" / "memory_bench" / "llm" / "openai.py"
    text = llm.read_text()
    if "AMB_OPENAI_TIMEOUT" in text:
        print("openai llm: reads AMB_OPENAI_TIMEOUT already")
        return

    taken = '        self._client = OpenAI(api_key=os.environ.get("OPENAI_API_KEY"))'
    if taken not in text:
        print("openai llm: left alone, the client is not the shape this patch knows")
        return

    given = (
        "        # A call that works answers in about two seconds. A request still\n"
        "        # open after the deadline has stopped responding, and waiting for it\n"
        "        # holds up every question behind it.\n"
        '        timeout = float(os.environ.get("AMB_OPENAI_TIMEOUT", "120"))\n'
        "        self._client = OpenAI(\n"
        '            api_key=os.environ.get("OPENAI_API_KEY"),\n'
        "            timeout=timeout,\n"
        "        )"
    )
    llm.write_text(text.replace(taken, given, 1))
    print(f"patched  {llm}: a request gives up after AMB_OPENAI_TIMEOUT seconds")


def repair_judge_override(checkout: Path) -> None:
    """Let a run choose the judge for every dataset.

    A dataset states the model it prefers to be judged by, and the base class
    calls that a default: "or None to use the global default". The runner takes
    it whenever it is given, so for BEAM, which names gemini-3.5-flash in code,
    the preference always wins and OMB_JUDGE_LLM does nothing.

    Nothing reports this. The rubric scorer turns a failed call into a score of
    zero, so a judge that cannot run looks the same as an answer that is wrong,
    and a whole run scores zero for a reason no line of the log states.

    A run that names a judge means it, so the dataset's preference applies only
    when no run asked for one. A run that names none is unchanged, and BEAM is
    still judged by gemini-3.5-flash.
    """
    runner = checkout / "src" / "memory_bench" / "runner.py"
    text = runner.read_text()
    if "OMB_JUDGE_LLM" in text:
        print("runner: the judge of a run already wins")
        return

    taken = (
        "    def _get_judge(self, dataset: Dataset) -> \"GeminiJudge\":\n"
        "        dataset_llm = dataset.default_judge_llm() if hasattr(dataset, \"default_judge_llm\") else None\n"
    )
    if taken not in text:
        print("runner: left alone, it is not the shape this patch knows")
        return

    given = (
        "    def _get_judge(self, dataset: Dataset) -> \"GeminiJudge\":\n"
        "        # A dataset states the model it prefers, which its own base class calls a\n"
        "        # default. A run that names one has asked for it, so that wins.\n"
        "        if os.environ.get(\"OMB_JUDGE_LLM\"):\n"
        "            return self._judge\n"
        "        dataset_llm = dataset.default_judge_llm() if hasattr(dataset, \"default_judge_llm\") else None\n"
    )
    text = text.replace(taken, given, 1)
    if "\nimport os\n" not in text:
        text = text.replace("import asyncio\n", "import asyncio\nimport os\n", 1)
    runner.write_text(text)
    print(f"patched  {runner}: OMB_JUDGE_LLM chooses the judge for every dataset")


def build(checkout: Path) -> None:
    """Build the engine, and say how to run it."""
    binary = REPO / "bin" / "amb"
    binary.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(["go", "build", "-o", str(binary), "./cmd/amb"], cwd=REPO, check=True)
    print(f"built   {binary}")
    print(f"""
Run it with:

    cd {checkout}
    MNEMONIC_AMB={binary} \\
    MNEMONIC_EXTRACT_PROVIDER=openai MNEMONIC_EXTRACT_MODEL=gpt-5.6-luna \\
    OMB_ANSWER_LLM=openai OMB_JUDGE_LLM=openai \\
    uv run amb run --dataset locomo --split locomo10 --memory mnemonic --query-limit 20

The engine needs OPENAI_API_KEY to embed, and a model named in
MNEMONIC_EXTRACT_MODEL to distil facts. A run without either searches words
alone, over the turns rather than over facts. See bench/README.md.""")


if __name__ == "__main__":
    where = Path(sys.argv[1]) if len(sys.argv) > 1 else REPO / "benchmark"
    install(where.resolve())
